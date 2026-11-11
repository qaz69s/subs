package parser

import (
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/clash-sub/clash-sub/internal/model"
)

// rawParts is a tolerant split of scheme://userinfo@host:port/path?query#frag
// used where userinfo may contain unescaped base64 ('/', '+', '=').
type rawParts struct {
	user, hostport, path, query, frag string
	hasUser                           bool
}

func splitRaw(link string) rawParts {
	var r rawParts
	body := link[strings.Index(link, "://")+3:]
	if i := strings.IndexByte(body, '#'); i >= 0 {
		r.frag, body = body[i+1:], body[:i]
	}
	if i := strings.IndexByte(body, '?'); i >= 0 {
		r.query, body = body[i+1:], body[:i]
	}
	if at := strings.LastIndexByte(body, '@'); at >= 0 {
		r.user, body, r.hasUser = body[:at], body[at+1:], true
	}
	if i := strings.IndexByte(body, '/'); i >= 0 {
		r.path, body = body[i:], body[:i]
	}
	r.hostport = body
	return r
}

func (r rawParts) name() string {
	if r.frag == "" {
		return ""
	}
	if s, err := url.PathUnescape(r.frag); err == nil {
		return strings.TrimSpace(s)
	}
	return strings.TrimSpace(r.frag)
}

// hostPortDefault splits host[:port] (IPv6 in brackets), allowing a
// missing port when def > 0.
func hostPortDefault(hp string, def int) (string, int, error) {
	if hp == "" {
		return "", 0, errf("missing_server", "缺少服务器地址")
	}
	noPort := func(h string) (string, int, error) {
		if def == 0 {
			return "", 0, errf("missing_port", "缺少端口")
		}
		return h, def, nil
	}
	if strings.HasPrefix(hp, "[") {
		end := strings.IndexByte(hp, ']')
		if end < 0 {
			return "", 0, errf("bad_address", "服务器地址格式错误：%s", truncate(hp, 60))
		}
		if end == len(hp)-1 {
			return noPort(hp[1:end])
		}
		return splitHostPort(hp)
	}
	switch strings.Count(hp, ":") {
	case 0:
		return noPort(hp)
	case 1:
		return splitHostPort(hp)
	}
	return noPort(hp) // bare IPv6 literal
}

// keyParam reads a base64 key from a query: '+' is turned into ' ' by
// form decoding, so undo that.
func keyParam(q url.Values, names ...string) string {
	for _, n := range names {
		if v := q.Get(n); v != "" {
			return strings.ReplaceAll(strings.TrimSpace(v), " ", "+")
		}
	}
	return ""
}

func firstParam(q url.Values, names ...string) string {
	for _, n := range names {
		if v := q.Get(n); v != "" {
			return v
		}
	}
	return ""
}

func userPassword(u *url.URL) (string, string) {
	if u.User == nil {
		return "", ""
	}
	pw, _ := u.User.Password()
	return u.User.Username(), pw
}

// ---------- anytls ----------
// anytls://password@host[:port]/?sni=&insecure=1  (anytls-go docs/uri_scheme.md)

func parseAnyTLS(link string) (*model.Node, error) {
	u, host, port, err := parseURLDefault(link, 443)
	if err != nil {
		return nil, err
	}
	user, pw := userPassword(u)
	if pw != "" {
		user += ":" + pw
	}
	if user == "" {
		return nil, errf("missing_password", "anytls 缺少密码（应写在 @ 前）")
	}
	q := u.Query()
	p := map[string]any{"password": user, "udp": true}
	if s := firstParam(q, "sni", "peer"); s != "" {
		p["sni"] = s
	}
	if truthy(q.Get("insecure")) || truthy(q.Get("allowInsecure")) {
		p["skip-cert-verify"] = true
	}
	if fp := q.Get("fp"); fp != "" {
		p["client-fingerprint"] = fp
	}
	if a := q.Get("alpn"); a != "" {
		p["alpn"] = splitList(a)
	}
	return &model.Node{Name: fragmentName(u), Type: model.TypeAnyTLS, Server: host, Port: port, Params: p}, nil
}

// ---------- ssr ----------
// ssr://base64(host:port:protocol:method:obfs:base64(password)/?obfsparam=&protoparam=&remarks=&group=)

func parseSSR(link string) (*model.Node, error) {
	body := strings.TrimSpace(link[len("ssr://"):])
	if i := strings.IndexByte(body, '#'); i >= 0 {
		body = body[:i]
	}
	dec, err := decodeBase64(body)
	if err != nil {
		return nil, errf("bad_base64", "ssr 链接的 base64 内容无法解码")
	}
	s := string(dec)
	query := ""
	if i := strings.Index(s, "/?"); i >= 0 {
		s, query = s[:i], s[i+2:]
	} else if i := strings.IndexByte(s, '?'); i >= 0 {
		s, query = s[:i], s[i+1:]
	}
	s = strings.TrimSuffix(s, "/")
	parts := strings.Split(s, ":")
	if len(parts) < 6 {
		return nil, errf("bad_format", "ssr 链接格式错误（应为 host:port:protocol:method:obfs:password）")
	}
	k := len(parts)
	host := strings.Trim(strings.Join(parts[:k-5], ":"), "[]")
	port, err := strconv.Atoi(parts[k-5])
	if err != nil {
		return nil, errf("bad_port", "端口不是数字：%s", truncate(parts[k-5], 20))
	}
	pw, err := decodeBase64(parts[k-1])
	if err != nil {
		return nil, errf("bad_base64", "ssr 密码的 base64 无法解码")
	}
	p := map[string]any{
		"protocol": parts[k-4], "cipher": strings.ToLower(parts[k-3]), "obfs": parts[k-2],
		"password": string(pw), "udp": true,
	}
	name := ""
	if query != "" {
		q, err := url.ParseQuery(query)
		if err != nil {
			return nil, errf("bad_query", "ssr 链接参数格式错误")
		}
		b64 := func(k string) string {
			v := strings.ReplaceAll(q.Get(k), " ", "+")
			if v == "" {
				return ""
			}
			d, err := decodeBase64(v)
			if err != nil {
				return ""
			}
			return string(d)
		}
		if v := b64("obfsparam"); v != "" {
			p["obfs-param"] = v
		}
		if v := b64("protoparam"); v != "" {
			p["protocol-param"] = v
		}
		name = b64("remarks")
	}
	return &model.Node{Name: name, Type: model.TypeSSR, Server: host, Port: port, Params: p}, nil
}

// ---------- hysteria (v1) ----------
// hysteria://host:port?protocol=udp&auth=&peer=&insecure=1&upmbps=&downmbps=&alpn=&obfs=xplus&obfsParam=#name

func parseHysteria(link string) (*model.Node, error) {
	r := splitRaw(link)
	hp := r.hostport
	var ports string
	if c := strings.LastIndexByte(hp, ':'); c >= 0 && !strings.HasSuffix(hp, "]") && strings.ContainsAny(hp[c+1:], ",-") {
		ports = hp[c+1:]
		first := strings.FieldsFunc(ports, func(r rune) bool { return r == ',' || r == '-' })
		if len(first) == 0 {
			return nil, errf("bad_port", "端口格式错误：%s", truncate(ports, 30))
		}
		hp = hp[:c+1] + first[0]
	}
	host, port, err := hostPortDefault(hp, 0)
	if err != nil {
		return nil, err
	}
	q, err := url.ParseQuery(r.query)
	if err != nil {
		return nil, errf("bad_query", "hysteria 链接参数格式错误")
	}
	p := map[string]any{"udp": true}
	auth := q.Get("auth")
	if auth == "" && r.hasUser {
		auth, _ = url.PathUnescape(r.user)
	}
	if auth != "" {
		p["auth-str"] = auth
	}
	up, down := firstParam(q, "upmbps", "up"), firstParam(q, "downmbps", "down")
	if up == "" || down == "" {
		return nil, errf("missing_bandwidth", "hysteria 链接缺少 upmbps / downmbps")
	}
	p["up"], p["down"] = up, down
	switch pr := q.Get("protocol"); pr {
	case "", "udp":
	case "wechat-video", "faketcp":
		p["protocol"] = pr
	default:
		return nil, errf("bad_protocol", "hysteria protocol 只能是 udp、wechat-video 或 faketcp")
	}
	if s := firstParam(q, "peer", "sni"); s != "" {
		p["sni"] = s
	}
	if truthy(q.Get("insecure")) {
		p["skip-cert-verify"] = true
	}
	if a := q.Get("alpn"); a != "" {
		p["alpn"] = splitList(a)
	}
	if o := q.Get("obfs"); o != "" && o != "none" {
		if o != "xplus" {
			return nil, errf("bad_obfs", "hysteria 仅支持 xplus 混淆")
		}
		op := q.Get("obfsParam")
		if op == "" {
			return nil, errf("missing_obfs_password", "启用 xplus 混淆时缺少 obfsParam")
		}
		p["obfs"] = op
	}
	if mp := q.Get("mport"); mp != "" {
		ports = mp
	}
	if ports != "" {
		if !validPortList(ports) {
			return nil, errf("bad_port", "端口跳跃格式错误：%s", truncate(ports, 30))
		}
		p["ports"] = ports
	}
	return &model.Node{Name: r.name(), Type: model.TypeHysteria, Server: host, Port: port, Params: p}, nil
}

func validPortList(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !(r >= '0' && r <= '9' || r == ',' || r == '-') {
			return false
		}
	}
	return true
}

// ---------- wireguard ----------
// wireguard://<private-key>@host:port?publickey=&address=&reserved=&mtu=&presharedkey=#name   (v2rayN / NekoBox / sing-box)
// wg://host:port?pk=&local_address=&peer_pk=&pre_shared_key=&reserved=&mtu=#name              (Hiddify)

var amneziaInts = []string{"jc", "jmin", "jmax", "s1", "s2", "s3", "s4", "itime", "version"}
var amneziaStrs = []string{"h1", "h2", "h3", "h4", "i1", "i2", "i3", "i4", "i5", "j1", "j2", "j3"}

func parseWireGuard(link string) (*model.Node, error) {
	r := splitRaw(link)
	host, port, err := hostPortDefault(r.hostport, 0)
	if err != nil {
		return nil, err
	}
	q, err := url.ParseQuery(r.query)
	if err != nil {
		return nil, errf("bad_query", "wireguard 链接参数格式错误")
	}
	priv := ""
	if r.hasUser {
		if s, err := url.PathUnescape(r.user); err == nil {
			priv = s
		} else {
			priv = r.user
		}
	}
	if priv == "" {
		priv = keyParam(q, "privatekey", "private_key", "secretkey", "pk")
	}
	if priv == "" {
		return nil, errf("missing_private_key", "wireguard 链接缺少私钥")
	}
	pub := keyParam(q, "publickey", "public_key", "peer_pk", "peer_public_key", "pbk")
	if pub == "" {
		return nil, errf("missing_public_key", "wireguard 链接缺少对端公钥（publickey）")
	}
	p := map[string]any{"private-key": priv, "public-key": pub, "udp": true}
	if psk := keyParam(q, "presharedkey", "pre_shared_key", "psk", "preshared_key"); psk != "" {
		p["pre-shared-key"] = psk
	}
	addr := firstParam(q, "address", "ip", "local_address", "localaddress")
	for _, a := range strings.Split(addr, ",") {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		ipPart, _, _ := strings.Cut(a, "/")
		ip := net.ParseIP(ipPart)
		if ip == nil {
			return nil, errf("bad_address", "wireguard 本地地址无效：%s", truncate(a, 50))
		}
		if ip.To4() != nil {
			if _, ok := p["ip"]; !ok {
				p["ip"] = a
			}
		} else if _, ok := p["ipv6"]; !ok {
			p["ipv6"] = a
		}
	}
	if _, ok := p["ip"]; !ok {
		if _, ok6 := p["ipv6"]; !ok6 {
			return nil, errf("missing_address", "wireguard 链接缺少本地地址（address）")
		}
	}
	if rs := q.Get("reserved"); rs != "" {
		if strings.Contains(rs, ",") {
			var l []any
			for _, x := range strings.Split(rs, ",") {
				i, err := strconv.Atoi(strings.TrimSpace(x))
				if err != nil || i < 0 || i > 255 {
					return nil, errf("bad_reserved", "reserved 必须是 3 个 0-255 的数字")
				}
				l = append(l, i)
			}
			p["reserved"] = l
		} else {
			p["reserved"] = strings.ReplaceAll(rs, " ", "+")
		}
	}
	for _, kv := range [][2]string{{"mtu", "mtu"}, {"keepalive", "persistent-keepalive"}, {"persistent_keepalive", "persistent-keepalive"}, {"workers", "workers"}} {
		if v := q.Get(kv[0]); v != "" {
			i, err := strconv.Atoi(v)
			if err != nil || i < 0 {
				return nil, errf("bad_number", "%s 必须是非负整数", kv[0])
			}
			p[kv[1]] = i
		}
	}
	if a := firstParam(q, "allowedips", "allowed_ips"); a != "" {
		p["allowed-ips"] = splitList(a)
	} else {
		p["allowed-ips"] = []any{"0.0.0.0/0", "::/0"}
	}
	if d := q.Get("dns"); d != "" {
		p["dns"] = splitList(d)
	}
	// AmneziaWG obfuscation parameters (non-standard extension; the names
	// follow the AmneziaWG config keys).
	awg := map[string]any{}
	for _, k := range amneziaInts {
		if v := q.Get(k); v != "" {
			i, err := strconv.Atoi(v)
			if err != nil {
				return nil, errf("bad_amnezia", "AmneziaWG 参数 %s 必须是整数", k)
			}
			awg[k] = i
		}
	}
	for _, k := range amneziaStrs {
		if v := q.Get(k); v != "" {
			awg[k] = v
		}
	}
	if len(awg) > 0 {
		p["amnezia-wg-option"] = awg
	}
	return &model.Node{Name: r.name(), Type: model.TypeWireGuard, Server: host, Port: port, Params: p}, nil
}

// ---------- socks5 ----------
// socks5://user:pass@host:port#name, socks://base64(user:pass)@host:port#name (v2rayN),
// socks://base64(user:pass@host:port)#name (legacy)

func parseSocks(link string) (*model.Node, error) {
	r := splitRaw(link)
	if !r.hasUser && !strings.Contains(r.hostport, ":") {
		if dec, err := decodeBase64(r.hostport); err == nil && strings.Contains(string(dec), "@") {
			s := string(dec)
			at := strings.LastIndexByte(s, '@')
			r.user, r.hostport, r.hasUser = s[:at], s[at+1:], true
		}
	}
	host, port, err := hostPortDefault(r.hostport, 1080)
	if err != nil {
		return nil, err
	}
	p := map[string]any{"udp": true}
	if r.hasUser && r.user != "" {
		user, pass := decodeUserinfo(r.user)
		if user != "" {
			p["username"] = user
		}
		if pass != "" {
			p["password"] = pass
		}
	}
	q, err := url.ParseQuery(r.query)
	if err != nil {
		return nil, errf("bad_query", "socks 链接参数格式错误")
	}
	if truthy(q.Get("tls")) || q.Get("security") == "tls" {
		p["tls"] = true
		if truthy(q.Get("insecure")) || truthy(q.Get("allowInsecure")) {
			p["skip-cert-verify"] = true
		}
	}
	return &model.Node{Name: r.name(), Type: model.TypeSocks5, Server: host, Port: port, Params: p}, nil
}

// decodeUserinfo handles "user:pass" (percent-encoded) and base64("user:pass").
func decodeUserinfo(s string) (string, string) {
	if !strings.Contains(s, ":") {
		if dec, err := decodeBase64(s); err == nil && strings.Contains(string(dec), ":") && isPrintable(string(dec)) {
			s = string(dec)
			u, pw, _ := strings.Cut(s, ":")
			return u, pw
		}
	}
	u, pw, _ := strings.Cut(s, ":")
	if x, err := url.PathUnescape(u); err == nil {
		u = x
	}
	if x, err := url.PathUnescape(pw); err == nil {
		pw = x
	}
	return u, pw
}

func isPrintable(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// ---------- http(s) proxy ----------
// http://user:pass@host:port#name, https://… (TLS). An explicit port is
// required so that ordinary web URLs are not mistaken for proxies.

func parseHTTPProxy(link string) (*model.Node, error) {
	r := splitRaw(link)
	if r.path != "" && r.path != "/" {
		return nil, errf("not_proxy", "这看起来是普通网址而不是 HTTP 代理链接（代理链接不应包含路径）")
	}
	host, port, err := hostPortDefault(r.hostport, 0)
	if err != nil {
		var e *Error
		if errors.As(err, &e) && e.Code == "missing_port" {
			return nil, errf("missing_port", "HTTP 代理链接必须写明端口（如 http://host:8080）")
		}
		return nil, err
	}
	p := map[string]any{}
	if r.hasUser && r.user != "" {
		user, pass := decodeUserinfo(r.user)
		if user != "" {
			p["username"] = user
		}
		if pass != "" {
			p["password"] = pass
		}
	}
	q, err := url.ParseQuery(r.query)
	if err != nil {
		return nil, errf("bad_query", "http 链接参数格式错误")
	}
	if strings.HasPrefix(strings.ToLower(link), "https://") {
		p["tls"] = true
		if s := firstParam(q, "sni", "peer"); s != "" {
			p["sni"] = s
		}
		if truthy(q.Get("insecure")) || truthy(q.Get("allowInsecure")) || truthy(q.Get("skip-cert-verify")) {
			p["skip-cert-verify"] = true
		}
	}
	return &model.Node{Name: r.name(), Type: model.TypeHTTP, Server: host, Port: port, Params: p}, nil
}

// ---------- snell ----------
// snell://psk@host:port?version=4&obfs=http&obfs-host=bing.com&reuse=1#name
// There is no standard Snell URI (Surge uses its own config lines); this
// project accepts and emits the form above.

func parseSnell(link string) (*model.Node, error) {
	u, host, port, err := parseURL(link)
	if err != nil {
		return nil, err
	}
	user, pw := userPassword(u)
	psk := user
	if pw != "" {
		psk += ":" + pw
	}
	q := u.Query()
	if psk == "" {
		psk = q.Get("psk")
	}
	if psk == "" {
		return nil, errf("missing_psk", "snell 链接缺少 psk")
	}
	p := map[string]any{"psk": psk}
	if v := q.Get("version"); v != "" {
		i, err := strconv.Atoi(v)
		if err != nil || i < 1 || i > 5 {
			return nil, errf("bad_version", "snell version 只能是 1-5")
		}
		p["version"] = i
		if i >= 3 {
			p["udp"] = true
		}
	}
	if o := q.Get("obfs"); o != "" && o != "none" && o != "off" {
		if o != "http" && o != "tls" {
			return nil, errf("bad_obfs", "snell 链接仅支持 obfs=http 或 tls")
		}
		oo := map[string]any{"mode": o}
		if h := q.Get("obfs-host"); h != "" {
			oo["host"] = h
		}
		p["obfs-opts"] = oo
	}
	if truthy(q.Get("reuse")) {
		p["reuse"] = true
	}
	if q.Has("udp") {
		p["udp"] = truthy(q.Get("udp"))
	}
	return &model.Node{Name: fragmentName(u), Type: model.TypeSnell, Server: host, Port: port, Params: p}, nil
}

// ---------- mieru ----------
// mierus://user:pass@host?port=6666&protocol=TCP&multiplexing=&handshake-mode=&traffic-pattern=&profile=
// (mieru docs/client-install.md "simple sharing link"). port/protocol may be
// repeated; Mihomo models one endpoint, so the first pair is used.

func parseMieru(link string) (*model.Node, error) {
	u, err := url.Parse(link)
	if err != nil {
		return nil, errf("bad_url", "链接格式错误：%s", cleanURLErr(err))
	}
	host := u.Hostname()
	if host == "" {
		return nil, errf("missing_server", "缺少服务器地址")
	}
	user, pw := userPassword(u)
	if user == "" || pw == "" {
		return nil, errf("missing_password", "mierus 链接缺少用户名或密码")
	}
	q := u.Query()
	ports, protos := q["port"], q["protocol"]
	if u.Port() != "" {
		ports = append([]string{u.Port()}, ports...)
	}
	if len(ports) == 0 {
		return nil, errf("missing_port", "mierus 链接缺少 port 参数")
	}
	p := map[string]any{"username": user, "password": pw, "transport": "TCP", "udp": true}
	if len(protos) > 0 {
		t := strings.ToUpper(protos[0])
		if t != "TCP" && t != "UDP" {
			return nil, errf("bad_transport", "mieru protocol 只能是 TCP 或 UDP")
		}
		p["transport"] = t
	}
	port := 0
	if strings.Contains(ports[0], "-") {
		if !validPortRange(ports[0]) {
			return nil, errf("bad_port", "端口范围格式错误：%s", truncate(ports[0], 30))
		}
		p["port-range"] = ports[0]
	} else {
		i, err := strconv.Atoi(ports[0])
		if err != nil {
			return nil, errf("bad_port", "端口不是数字：%s", truncate(ports[0], 20))
		}
		port = i
	}
	if m := q.Get("multiplexing"); m != "" {
		p["multiplexing"] = m
	}
	if h := q.Get("handshake-mode"); h != "" {
		p["handshake-mode"] = h
	}
	if t := q.Get("traffic-pattern"); t != "" {
		p["traffic-pattern"] = strings.ReplaceAll(t, " ", "+")
	}
	name := fragmentName(u)
	if name == "" {
		name = q.Get("profile")
	}
	return &model.Node{Name: name, Type: model.TypeMieru, Server: host, Port: port, Params: p}, nil
}

// ---------- ssh ----------
// ssh://user[:password]@host[:22]?private-key=&private-key-passphrase=&host-key=&host-key-algorithms=#name
// No proxy-sharing standard exists for SSH; this form follows RFC 3986.

func parseSSH(link string) (*model.Node, error) {
	u, host, port, err := parseURLDefault(link, 22)
	if err != nil {
		return nil, err
	}
	user, pw := userPassword(u)
	if user == "" {
		return nil, errf("missing_username", "ssh 链接缺少用户名")
	}
	q := u.Query()
	p := map[string]any{"username": user}
	if pw != "" {
		p["password"] = pw
	}
	if k := firstParam(q, "private-key", "private_key", "pk"); k != "" {
		p["private-key"] = k
	}
	if k := firstParam(q, "private-key-passphrase", "passphrase"); k != "" {
		p["private-key-passphrase"] = k
	}
	if hk := q["host-key"]; len(hk) > 0 {
		l := make([]any, 0, len(hk))
		for _, x := range hk {
			l = append(l, x)
		}
		p["host-key"] = l
	} else if hk := q.Get("hk"); hk != "" {
		p["host-key"] = splitList(hk)
	}
	if a := q.Get("host-key-algorithms"); a != "" {
		p["host-key-algorithms"] = splitList(a)
	}
	return &model.Node{Name: fragmentName(u), Type: model.TypeSSH, Server: host, Port: port, Params: p}, nil
}

// ---------- sudoku ----------
// sudoku://base64url(json) (SUDOKU-ASCII/sudoku internal/config/shortlink.go)

type sudokuLink struct {
	Name         string   `json:"n,omitempty"`
	Host         string   `json:"h"`
	Port         any      `json:"p"`
	Key          string   `json:"k"`
	ASCII        string   `json:"a,omitempty"`
	AEAD         string   `json:"e,omitempty"`
	MixPort      any      `json:"m,omitempty"`
	Packed       bool     `json:"x,omitempty"`
	CustomTable  string   `json:"t,omitempty"`
	CustomTables []string `json:"ts,omitempty"`
	MaskDisable  bool     `json:"hd,omitempty"`
	MaskMode     string   `json:"hm,omitempty"`
	MaskTLS      bool     `json:"ht,omitempty"`
	MaskHost     string   `json:"hh,omitempty"`
	MaskMux      string   `json:"hx,omitempty"`
	MaskPath     string   `json:"hy,omitempty"`
}

func parseSudoku(link string) (*model.Node, error) {
	body := strings.TrimSpace(link[len("sudoku://"):])
	frag := ""
	if i := strings.IndexByte(body, '#'); i >= 0 {
		frag, body = body[i+1:], body[:i]
	}
	b, err := decodeBase64(body)
	if err != nil {
		return nil, errf("bad_base64", "sudoku 链接的 base64 内容无法解码")
	}
	var j sudokuLink
	if err := json.Unmarshal(b, &j); err != nil {
		return nil, errf("bad_json", "sudoku 链接的 JSON 内容格式错误")
	}
	port, ok := anyToInt(j.Port)
	if !ok {
		return nil, errf("bad_port", "端口不是数字")
	}
	if j.Host == "" || port == 0 || j.Key == "" {
		return nil, errf("missing_fields", "sudoku 链接缺少 h（地址）、p（端口）或 k（密钥）")
	}
	aead := j.AEAD
	if aead == "" {
		aead = "none" // same fallback as the reference parser
	}
	switch aead {
	case "chacha20-poly1305", "aes-128-gcm", "none":
	default:
		return nil, errf("bad_cipher", "sudoku 不支持的 AEAD：%s", truncate(aead, 30))
	}
	table := "prefer_entropy"
	switch strings.ToLower(j.ASCII) {
	case "ascii", "prefer_ascii":
		table = "prefer_ascii"
	case "", "entropy", "prefer_entropy":
	case "up_ascii_down_entropy", "up_entropy_down_ascii":
		table = strings.ToLower(j.ASCII)
	default:
		return nil, errf("bad_table", "sudoku 表类型无效：%s", truncate(j.ASCII, 30))
	}
	p := map[string]any{
		"key": j.Key, "aead-method": aead, "table-type": table,
		"padding-min": 5, "padding-max": 15, "enable-pure-downlink": !j.Packed,
	}
	if j.CustomTable != "" {
		p["custom-table"] = j.CustomTable
	}
	if len(j.CustomTables) > 0 {
		l := make([]any, 0, len(j.CustomTables))
		for _, t := range j.CustomTables {
			l = append(l, t)
		}
		p["custom-tables"] = l
	}
	hm := map[string]any{}
	if j.MaskDisable {
		hm["disable"] = true
	}
	if j.MaskMode != "" {
		hm["mode"] = j.MaskMode
	}
	if j.MaskTLS {
		hm["tls"] = true
	}
	if j.MaskHost != "" {
		hm["host"] = j.MaskHost
	}
	if j.MaskPath != "" {
		hm["path-root"] = j.MaskPath
	}
	if j.MaskMux != "" {
		hm["multiplex"] = j.MaskMux
	}
	if len(hm) > 0 {
		p["httpmask"] = hm
	}
	name := j.Name
	if name == "" && frag != "" {
		name, _ = url.PathUnescape(frag)
	}
	return &model.Node{Name: name, Type: model.TypeSudoku, Server: j.Host, Port: port, Params: p}, nil
}
