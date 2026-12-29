package parser

import (
	"fmt"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/clash-sub/clash-sub/internal/model"
)

// Tsubasa (github.com/AFK-in-RL/tsubasa), a UDP relay with FEC and multipath,
// as dae loads it (github.com/qaz69s/dae, component/outbound/tsubasa).
// Link: tsubasa://<urlencoded password>@host:port[,host2:port2]?obfs=tls&look=quic&sni=x&paths=2&fec=0#name
// IPv6 hosts are bracketed. Neither Mihomo nor Stash supports it, so it is
// left out of their YAML and only served as a share link (base64 for dae).
//
// Stored as: Server/Port = the first server, password, extra-servers (the
// other host:port entries, in order), and every query key as its own
// param with its value as given (a list when the key repeats), so keys this
// project does not know (ipv6=1, ...) survive and the link round-trips.

const tsubasaExtraServers = "extra-servers"

// tsubasaKeyOrder is the order query keys are written back in (tsubasa's own
// share-link keys first, then dae's tuning keys); other keys follow sorted.
var tsubasaKeyOrder = []string{
	"transport", "obfs", "obfs-prefix", "ipv6", "look", "look-name", "sni", "hello", "also", "ip", "via",
	"paths", "fec", "fec-gen", "fec-min", "fec-target", "harq", "cc", "hop", "keepalive", "mtu",
	"window", "policy", "calibrate", "pmtu", "reorder", "rests", "verbose",
}

// tsubasaReserved are param names that are not query keys.
var tsubasaReserved = map[string]bool{"password": true, tsubasaExtraServers: true}

func splitTsubasaServer(hp string) (string, int, error) {
	host, port, err := splitHostPort(strings.TrimSpace(hp))
	if err != nil {
		return "", 0, err
	}
	if err := validateHost(host); err != nil {
		return "", 0, err
	}
	if port < 1 || port > 65535 {
		return "", 0, errf("bad_port", "端口无效：%d（应为 1-65535）", port)
	}
	return host, port, nil
}

func parseTsubasa(link string) (*model.Node, error) {
	rest := link[len("tsubasa://"):]
	name := ""
	if i := strings.IndexByte(rest, '#'); i >= 0 {
		raw := rest[i+1:]
		if s, err := url.PathUnescape(raw); err == nil {
			name = s
		} else {
			name = raw
		}
		rest = rest[:i]
	}
	rawQuery := ""
	if i := strings.IndexByte(rest, '?'); i >= 0 {
		rest, rawQuery = rest[:i], rest[i+1:]
	}
	rest = strings.TrimSuffix(rest, "/")
	at := strings.LastIndexByte(rest, '@')
	if at < 0 {
		return nil, errf("missing_password", "Tsubasa 链接缺少密码（tsubasa://密码@host:port）")
	}
	pw, err := url.PathUnescape(rest[:at])
	if err != nil {
		return nil, errf("bad_password", "Tsubasa 链接的密码不是合法的 URL 编码")
	}
	if pw == "" {
		return nil, errf("missing_password", "Tsubasa 链接缺少密码（tsubasa://密码@host:port）")
	}
	hosts := strings.Split(rest[at+1:], ",")
	host, port, err := splitTsubasaServer(hosts[0])
	if err != nil {
		return nil, err
	}
	p := map[string]any{"password": pw}
	if len(hosts) > 1 {
		extra := make([]any, 0, len(hosts)-1)
		for _, h := range hosts[1:] {
			eh, ep, err := splitTsubasaServer(h)
			if err != nil {
				return nil, err
			}
			extra = append(extra, net.JoinHostPort(eh, strconv.Itoa(ep)))
		}
		p[tsubasaExtraServers] = extra
	}
	q, err := url.ParseQuery(rawQuery)
	if err != nil {
		return nil, errf("bad_url", "Tsubasa 链接的参数格式错误")
	}
	for k, vs := range q {
		if tsubasaReserved[k] {
			return nil, errf("bad_param", "Tsubasa 链接参数名 %q 与保留字段冲突", truncate(k, 20))
		}
		if len(vs) == 1 {
			p[k] = vs[0]
			continue
		}
		l := make([]any, len(vs))
		for i, v := range vs {
			l[i] = v
		}
		p[k] = l
	}
	return &model.Node{Name: strings.TrimSpace(name), Type: model.TypeTsubasa, Server: host, Port: port, Params: p}, nil
}

// tsubasaValue writes one param value as a query value (YAML/JSON editing
// may turn "1" into 1 or true).
func tsubasaValue(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case bool:
		if x {
			return "1"
		}
		return "0"
	case nil:
		return ""
	}
	return fmt.Sprint(v)
}

// tsubasaEscape is QueryEscape with %20 for spaces that keeps ',', ':', '[' and ']' readable
// (dae decodes either form; this keeps links like also=a,b as written).
func tsubasaEscape(s string) string {
	return strings.NewReplacer("+", "%20", "%2C", ",", "%3A", ":", "%5B", "[", "%5D", "]").Replace(url.QueryEscape(s))
}

func encodeTsubasa(n *model.Node) (string, error) {
	p := n.Params
	var b strings.Builder
	b.WriteString("tsubasa://")
	b.WriteString(strings.ReplaceAll(url.QueryEscape(pstr(p, "password")), "+", "%20"))
	b.WriteByte('@')
	b.WriteString(hostPortOf(n.Server, n.Port))
	for _, s := range plist(p, tsubasaExtraServers) {
		b.WriteByte(',')
		b.WriteString(strings.TrimSpace(s))
	}
	known := map[string]bool{}
	keys := make([]string, 0, len(p))
	for _, k := range tsubasaKeyOrder {
		known[k] = true
		if _, ok := p[k]; ok {
			keys = append(keys, k)
		}
	}
	var others []string
	for k := range p {
		if !known[k] && !tsubasaReserved[k] {
			others = append(others, k)
		}
	}
	sort.Strings(others)
	keys = append(keys, others...)
	sep := byte('?')
	for _, k := range keys {
		var vals []string
		switch l := p[k].(type) {
		case []any:
			for _, v := range l {
				vals = append(vals, tsubasaValue(v))
			}
		case []string:
			vals = l
		default:
			vals = []string{tsubasaValue(l)}
		}
		for _, v := range vals {
			b.WriteByte(sep)
			sep = '&'
			b.WriteString(url.QueryEscape(k))
			b.WriteByte('=')
			b.WriteString(tsubasaEscape(v))
		}
	}
	if n.Name != "" {
		b.WriteByte('#')
		b.WriteString((&url.URL{Fragment: n.Name}).EscapedFragment())
	}
	return b.String(), nil
}
