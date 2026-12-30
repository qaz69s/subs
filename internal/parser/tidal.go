package parser

import (
	"net/url"
	"sort"
	"strings"

	"github.com/clash-sub/clash-sub/internal/model"
)

// Tidal / 潮汐 (github.com/qaz69s/Tidal): QUIC with BBR and packet-level FEC,
// falling back to TCP/TLS, as dae loads it (github.com/qaz69s/dae tidal
// branch, component/outbound/tidal).
// Link: tidal://<urlencoded password>@host:port?sni=www.bing.com&pin=<sha256>&mode=auto&cc=bbr&pktfec=0#name
// Neither Mihomo nor Stash supports it, so it is only served as a share link
// (base64, for dae).
//
// Stored as Server/Port, password, and every query key as its own param
// with its value as given (a list when the key repeats), so keys this project
// does not know survive and the link round-trips.

// tidalKeyOrder is the order query keys are written back in; other keys follow sorted.
var tidalKeyOrder = []string{"sni", "pin", "insecure", "mode", "cc", "pktfec"}

func parseTidal(link string) (*model.Node, error) {
	rest := link[len("tidal://"):]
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
		return nil, errf("missing_password", "潮汐（Tidal）链接缺少密码（tidal://密码@host:port）")
	}
	pw, err := url.PathUnescape(rest[:at])
	if err != nil {
		return nil, errf("bad_password", "潮汐（Tidal）链接的密码不是合法的 URL 编码")
	}
	if pw == "" {
		return nil, errf("missing_password", "潮汐（Tidal）链接缺少密码（tidal://密码@host:port）")
	}
	host, port, err := splitTsubasaServer(rest[at+1:])
	if err != nil {
		return nil, err
	}
	p := map[string]any{"password": pw}
	q, err := url.ParseQuery(rawQuery)
	if err != nil {
		return nil, errf("bad_url", "潮汐（Tidal）链接的参数格式错误")
	}
	for k, vs := range q {
		if k == "password" {
			return nil, errf("bad_param", "潮汐（Tidal）链接参数名 %q 与保留字段冲突", truncate(k, 20))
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
	return &model.Node{Name: strings.TrimSpace(name), Type: model.TypeTidal, Server: host, Port: port, Params: p}, nil
}

func encodeTidal(n *model.Node) (string, error) {
	p := n.Params
	var b strings.Builder
	b.WriteString("tidal://")
	b.WriteString(strings.ReplaceAll(url.QueryEscape(pstr(p, "password")), "+", "%20"))
	b.WriteByte('@')
	b.WriteString(hostPortOf(n.Server, n.Port))
	known := map[string]bool{"password": true}
	keys := make([]string, 0, len(p))
	for _, k := range tidalKeyOrder {
		known[k] = true
		if _, ok := p[k]; ok {
			keys = append(keys, k)
		}
	}
	var others []string
	for k := range p {
		if !known[k] {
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
