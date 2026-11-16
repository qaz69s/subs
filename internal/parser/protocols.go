package parser

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"

	"github.com/clash-sub/clash-sub/internal/model"
)

// ---------- vmess ----------

type vmessJSON struct {
	V    any    `json:"v"`
	PS   string `json:"ps"`
	Add  string `json:"add"`
	Port any    `json:"port"`
	ID   string `json:"id"`
	Aid  any    `json:"aid"`
	Scy  string `json:"scy"`
	Net  string `json:"net"`
	Type string `json:"type"`
	Host string `json:"host"`
	Path string `json:"path"`
	TLS  string `json:"tls"`
	SNI  string `json:"sni"`
	ALPN string `json:"alpn"`
	FP   string `json:"fp"`
	// Some generators emit these.
	AllowInsecure any `json:"allowInsecure"`
	Skip          any `json:"skip-cert-verify"`
}

func anyToInt(v any) (int, bool) {
	switch t := v.(type) {
	case float64:
		if t != float64(int(t)) {
			return 0, false
		}
		return int(t), true
	case string:
		t = strings.TrimSpace(t)
		if t == "" {
			return 0, true
		}
		i, err := strconv.Atoi(t)
		return i, err == nil
	case nil:
		return 0, true
	}
	return 0, false
}

func anyTruthy(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case float64:
		return t != 0
	case string:
		return truthy(t)
	}
	return false
}

var vmessCiphers = map[string]bool{"auto": true, "aes-128-gcm": true, "chacha20-poly1305": true, "none": true, "zero": true}

func parseVmess(link string) (*model.Node, error) {
	body := link[len("vmess://"):]
	// v2rayN style: base64(JSON)
	if !strings.Contains(body, "@") {
		frag := ""
		if i := strings.IndexByte(body, '#'); i >= 0 {
			frag, body = body[i+1:], body[:i]
		}
		b, err := decodeBase64(body)
		if err != nil {
			return nil, errf("bad_base64", "vmess 链接的 base64 内容无法解码")
		}
		var j vmessJSON
		if err := json.Unmarshal(b, &j); err != nil {
			return nil, errf("bad_json", "vmess 链接的 JSON 内容格式错误")
		}
		port, ok := anyToInt(j.Port)
		if !ok {
			return nil, errf("bad_port", "端口不是数字")
		}
		aid, ok := anyToInt(j.Aid)
		if !ok || aid < 0 || aid > 65535 {
			return nil, errf("bad_alterid", "alterId 无效")
		}
		cipher := strings.ToLower(strings.TrimSpace(j.Scy))
		if cipher == "" {
			cipher = "auto"
		}
		if !vmessCiphers[cipher] {
			return nil, errf("bad_cipher", "不支持的 vmess 加密方式：%s", truncate(cipher, 30))
		}
		name := j.PS
		if name == "" && frag != "" {
			name, _ = url.PathUnescape(frag)
		}
		p := map[string]any{
			"uuid":    strings.TrimSpace(j.ID),
			"alterId": aid,
			"cipher":  cipher,
			"udp":     true,
		}
		tls := strings.ToLower(j.TLS)
		if tls == "tls" || tls == "reality" {
			p["tls"] = true
			sni := j.SNI
			if sni == "" && j.Net == "ws" {
				sni = j.Host
			}
			if sni != "" {
				p["servername"] = sni
			}
			if j.ALPN != "" {
				p["alpn"] = splitList(j.ALPN)
			}
			if j.FP != "" {
				p["client-fingerprint"] = j.FP
			}
			if anyTruthy(j.AllowInsecure) || anyTruthy(j.Skip) {
				p["skip-cert-verify"] = true
			}
		}
		if err := transportOpts(p, strings.ToLower(j.Net), j.Host, j.Path, "", strings.ToLower(j.Type)); err != nil {
			return nil, err
		}
		return &model.Node{Name: name, Type: model.TypeVmess, Server: strings.TrimSpace(j.Add), Port: port, Params: p}, nil
	}
	// Xray standard URI: vmess://uuid@host:port?type=ws&security=tls...
	u, host, port, err := parseURL(link)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	p := map[string]any{"uuid": u.User.Username(), "alterId": 0, "cipher": "auto", "udp": true}
	if e := q.Get("encryption"); e != "" {
		if !vmessCiphers[e] {
			return nil, errf("bad_cipher", "不支持的 vmess 加密方式：%s", truncate(e, 30))
		}
		p["cipher"] = e
	}
	if err := applyStdTLS(p, q, "servername"); err != nil {
		return nil, err
	}
	if err := transportOpts(p, strings.ToLower(q.Get("type")), q.Get("host"), q.Get("path"), q.Get("serviceName"), q.Get("headerType")); err != nil {
		return nil, err
	}
	fillWSSNI(model.TypeVmess, p)
	return &model.Node{Name: fragmentName(u), Type: model.TypeVmess, Server: host, Port: port, Params: p}, nil
}

// applyStdTLS handles security=tls|reality|none and related query params.
// sniKey is "servername" for vmess/vless, "sni" for trojan.
func applyStdTLS(p map[string]any, q url.Values, sniKey string) error {
	sec := strings.ToLower(q.Get("security"))
	switch sec {
	case "", "none":
		if sniKey == "sni" { // trojan is always TLS
			if s := q.Get("sni"); s != "" {
				p["sni"] = s
			}
			if truthy(q.Get("allowInsecure")) || truthy(q.Get("insecure")) {
				p["skip-cert-verify"] = true
			}
			if fp := q.Get("fp"); fp != "" {
				p["client-fingerprint"] = fp
			}
			if a := q.Get("alpn"); a != "" {
				p["alpn"] = splitList(a)
			}
		}
		return nil
	case "tls", "xtls", "reality":
	default:
		return errf("bad_security", "未知的 security 参数：%s", truncate(sec, 20))
	}
	if sniKey != "sni" {
		p["tls"] = true
	}
	sni := q.Get("sni")
	if sni == "" {
		sni = q.Get("peer")
	}
	if sni != "" {
		p[sniKey] = sni
	}
	if fp := q.Get("fp"); fp != "" {
		p["client-fingerprint"] = fp
	}
	if a := q.Get("alpn"); a != "" {
		p["alpn"] = splitList(a)
	}
	if truthy(q.Get("allowInsecure")) || truthy(q.Get("insecure")) {
		p["skip-cert-verify"] = true
	}
	if sec == "reality" {
		pbk := q.Get("pbk")
		if pbk == "" {
			return errf("missing_reality_pbk", "Reality 缺少公钥（pbk）")
		}
		ro := map[string]any{"public-key": pbk}
		if sid := q.Get("sid"); sid != "" {
			ro["short-id"] = sid
		}
		p["reality-opts"] = ro
		if _, ok := p["client-fingerprint"]; !ok {
			p["client-fingerprint"] = "chrome"
		}
	}
	return nil
}

// ---------- vless ----------

func parseVless(link string) (*model.Node, error) {
	u, host, port, err := parseURL(link)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	if e := q.Get("encryption"); e != "" && e != "none" {
		return nil, errf("bad_encryption", "vless encryption 仅支持 none，当前为：%s", truncate(e, 30))
	}
	p := map[string]any{"uuid": u.User.Username(), "udp": true}
	if f := q.Get("flow"); f != "" {
		if f != "xtls-rprx-vision" && f != "xtls-rprx-vision-udp443" {
			return nil, errf("bad_flow", "不支持的 flow：%s", truncate(f, 30))
		}
		p["flow"] = "xtls-rprx-vision"
	}
	if err := applyStdTLS(p, q, "servername"); err != nil {
		return nil, err
	}
	if err := transportOpts(p, strings.ToLower(q.Get("type")), q.Get("host"), q.Get("path"), q.Get("serviceName"), q.Get("headerType")); err != nil {
		return nil, err
	}
	fillWSSNI(model.TypeVless, p)
	return &model.Node{Name: fragmentName(u), Type: model.TypeVless, Server: host, Port: port, Params: p}, nil
}

// ---------- trojan ----------

func parseTrojan(link string) (*model.Node, error) {
	u, host, port, err := parseURL(link)
	if err != nil {
		return nil, err
	}
	if u.User == nil {
		return nil, errf("missing_password", "缺少密码")
	}
	pw := u.User.Username()
	if s, ok := u.User.Password(); ok {
		pw = pw + ":" + s
	}
	q := u.Query()
	p := map[string]any{"password": pw, "udp": true}
	if err := applyStdTLS(p, q, "sni"); err != nil {
		return nil, err
	}
	if err := transportOpts(p, strings.ToLower(q.Get("type")), q.Get("host"), q.Get("path"), q.Get("serviceName"), ""); err != nil {
		return nil, err
	}
	if p["network"] == "tcp" {
		delete(p, "network")
	}
	switch p["network"] {
	case nil, "ws", "grpc":
	default:
		return nil, errf("unsupported_network", "trojan 不支持的传输方式：%v", p["network"])
	}
	return &model.Node{Name: fragmentName(u), Type: model.TypeTrojan, Server: host, Port: port, Params: p}, nil
}

// ---------- shadowsocks ----------

// ssCiphers mirrors sing-shadowsocks2 (used by Mihomo v1.19.x): stream,
// AEAD (incl. non-standard) and SS2022 methods.
var ssCiphers = map[string]bool{
	"none": true, "rc4-md5": true,
	"aes-128-ctr": true, "aes-192-ctr": true, "aes-256-ctr": true,
	"aes-128-cfb": true, "aes-192-cfb": true, "aes-256-cfb": true,
	"chacha20-ietf": true, "xchacha20": true, "chacha20": true,
	"aes-128-gcm": true, "aes-192-gcm": true, "aes-256-gcm": true,
	"chacha20-ietf-poly1305": true, "xchacha20-ietf-poly1305": true,
	"chacha8-ietf-poly1305": true, "xchacha8-ietf-poly1305": true, "rabbit128-poly1305": true,
	"aes-128-ccm": true, "aes-192-ccm": true, "aes-256-ccm": true,
	"aes-128-gcm-siv": true, "aes-256-gcm-siv": true, "aegis-128l": true, "aegis-256": true,
	"aez-384": true, "deoxys-ii-256-128": true, "lea-128-gcm": true, "lea-192-gcm": true, "lea-256-gcm": true,
	"ascon128": true, "ascon128a": true,
	"2022-blake3-aes-128-gcm": true, "2022-blake3-aes-256-gcm": true, "2022-blake3-chacha20-poly1305": true,
	"2022-blake3-chacha8-poly1305": true, "2022-blake3-aes-128-ccm": true, "2022-blake3-aes-256-ccm": true,
}

func isSSCipher(c string) bool { return ssCiphers[c] }

func parseSS(link string) (*model.Node, error) {
	body := link[len("ss://"):]
	name := ""
	if i := strings.IndexByte(body, '#'); i >= 0 {
		frag := body[i+1:]
		body = body[:i]
		if s, err := url.PathUnescape(frag); err == nil {
			name = s
		} else {
			name = frag
		}
	}
	query := ""
	if i := strings.IndexByte(body, '?'); i >= 0 {
		query = body[i+1:]
		body = body[:i]
	}
	body = strings.TrimSuffix(body, "/")
	var method, password, hostport string
	if at := strings.LastIndexByte(body, '@'); at >= 0 {
		// SIP002: userinfo@host:port, userinfo is base64url(method:password)
		// or percent-encoded method:password (SS2022).
		userinfo, hp := body[:at], body[at+1:]
		hostport = hp
		if dec, err := decodeBase64(userinfo); err == nil && strings.Contains(string(dec), ":") {
			userinfo = string(dec)
		} else if s, err := url.PathUnescape(userinfo); err == nil {
			userinfo = s
		}
		c := strings.IndexByte(userinfo, ':')
		if c < 0 {
			return nil, errf("bad_userinfo", "ss 用户信息格式错误（应为 method:password）")
		}
		method, password = userinfo[:c], userinfo[c+1:]
	} else {
		// Legacy: base64(method:password@host:port)
		dec, err := decodeBase64(body)
		if err != nil {
			return nil, errf("bad_base64", "ss 链接的 base64 内容无法解码")
		}
		s := string(dec)
		at := strings.LastIndexByte(s, '@')
		if at < 0 {
			return nil, errf("bad_format", "ss 链接格式错误（缺少 @）")
		}
		c := strings.IndexByte(s[:at], ':')
		if c < 0 {
			return nil, errf("bad_userinfo", "ss 用户信息格式错误（应为 method:password）")
		}
		method, password, hostport = s[:c], s[c+1:at], s[at+1:]
	}
	host, port, err := splitHostPort(hostport)
	if err != nil {
		return nil, err
	}
	method = strings.ToLower(strings.TrimSpace(method))
	p := map[string]any{"cipher": method, "password": password, "udp": true}
	if query != "" {
		q, err := url.ParseQuery(query)
		if err != nil {
			return nil, errf("bad_query", "ss 链接参数格式错误")
		}
		if pl := q.Get("plugin"); pl != "" {
			if err := ssPlugin(p, pl); err != nil {
				return nil, err
			}
		}
	}
	return &model.Node{Name: strings.TrimSpace(name), Type: model.TypeSS, Server: host, Port: port, Params: p}, nil
}

func ssPlugin(p map[string]any, spec string) error {
	parts := strings.Split(spec, ";")
	kv := map[string]string{}
	for _, s := range parts[1:] {
		if s == "" {
			continue
		}
		if i := strings.IndexByte(s, '='); i >= 0 {
			kv[s[:i]] = s[i+1:]
		} else {
			kv[s] = "true"
		}
	}
	switch parts[0] {
	case "obfs-local", "simple-obfs", "obfs":
		mode := kv["obfs"]
		if mode != "http" && mode != "tls" {
			return errf("bad_plugin", "obfs 插件模式无效：%s", truncate(mode, 20))
		}
		o := map[string]any{"mode": mode}
		if h := kv["obfs-host"]; h != "" {
			o["host"] = h
		}
		p["plugin"] = "obfs"
		p["plugin-opts"] = o
	case "v2ray-plugin":
		o := map[string]any{"mode": "websocket"}
		if m := kv["mode"]; m != "" && m != "websocket" {
			return errf("bad_plugin", "v2ray-plugin 仅支持 websocket 模式")
		}
		if _, ok := kv["tls"]; ok {
			o["tls"] = true
		}
		if h := kv["host"]; h != "" {
			o["host"] = h
		}
		if pa := kv["path"]; pa != "" {
			o["path"] = pa
		}
		if _, ok := kv["mux"]; ok {
			o["mux"] = true
		}
		p["plugin"] = "v2ray-plugin"
		p["plugin-opts"] = o
	default:
		return errf("unsupported_plugin", "不支持的 ss 插件：%s", truncate(parts[0], 30))
	}
	return nil
}

// ---------- hysteria2 ----------

func parseHysteria2(link string) (*model.Node, error) {
	// Normalise scheme and support multi-port "host:443,20000-30000".
	i := strings.Index(link, "://")
	rest := link[i+3:]
	var ports string
	at := strings.LastIndexByte(rest, '@')
	end := len(rest)
	for _, c := range []byte{'/', '?', '#'} {
		if j := strings.IndexByte(rest[at+1:], c); j >= 0 && at+1+j < end {
			end = at + 1 + j
		}
	}
	hostport := rest[at+1 : end]
	if c := strings.LastIndexByte(hostport, ':'); c >= 0 && !strings.HasSuffix(hostport, "]") {
		pp := hostport[c+1:]
		if strings.ContainsAny(pp, ",-") {
			ports = pp
			first := strings.FieldsFunc(pp, func(r rune) bool { return r == ',' || r == '-' })
			if len(first) == 0 {
				return nil, errf("bad_port", "端口格式错误：%s", truncate(pp, 30))
			}
			hostport = hostport[:c+1] + first[0]
			rest = rest[:at+1] + hostport + rest[end:]
		}
	}
	u, host, port, err := parseURL("hysteria2://" + rest)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	pw := ""
	if u.User != nil {
		pw = u.User.Username()
		if s, ok := u.User.Password(); ok {
			pw += ":" + s
		}
	}
	if pw == "" {
		pw = q.Get("auth")
	}
	p := map[string]any{"password": pw, "udp": true}
	if s := q.Get("sni"); s != "" {
		p["sni"] = s
	}
	if truthy(q.Get("insecure")) || truthy(q.Get("allowInsecure")) {
		p["skip-cert-verify"] = true
	}
	if o := q.Get("obfs"); o != "" && o != "none" {
		if o != "salamander" {
			return nil, errf("bad_obfs", "hysteria2 仅支持 salamander 混淆，当前为：%s", truncate(o, 20))
		}
		p["obfs"] = o
		op := q.Get("obfs-password")
		if op == "" {
			return nil, errf("missing_obfs_password", "启用 salamander 混淆时缺少 obfs-password")
		}
		p["obfs-password"] = op
	}
	if pin := q.Get("pinSHA256"); pin != "" {
		p["fingerprint"] = strings.ReplaceAll(pin, ":", "")
	}
	if mp := q.Get("mport"); mp != "" {
		ports = mp
	}
	if ports != "" {
		for _, r := range ports {
			if !(r >= '0' && r <= '9' || r == ',' || r == '-') {
				return nil, errf("bad_port", "端口跳跃格式错误：%s", truncate(ports, 30))
			}
		}
		p["ports"] = ports
	}
	if a := q.Get("alpn"); a != "" {
		p["alpn"] = splitList(a)
	}
	if up := q.Get("up"); up != "" {
		p["up"] = up
	}
	if down := q.Get("down"); down != "" {
		p["down"] = down
	}
	return &model.Node{Name: fragmentName(u), Type: model.TypeHysteria2, Server: host, Port: port, Params: p}, nil
}

// ---------- tuic ----------

func parseTUIC(link string) (*model.Node, error) {
	u, host, port, err := parseURL(link)
	if err != nil {
		return nil, err
	}
	if u.User == nil || u.User.Username() == "" {
		return nil, errf("missing_uuid", "TUIC 缺少 UUID 或 token")
	}
	q := u.Query()
	p := map[string]any{"udp": true}
	if pw, ok := u.User.Password(); ok {
		p["uuid"] = u.User.Username()
		p["password"] = pw
	} else {
		p["token"] = u.User.Username()
	}
	if cc := q.Get("congestion_control"); cc != "" {
		switch cc {
		case "bbr", "cubic", "new_reno":
		default:
			return nil, errf("bad_congestion", "未知的拥塞控制算法：%s", truncate(cc, 20))
		}
		p["congestion-controller"] = cc
	}
	if m := q.Get("udp_relay_mode"); m != "" {
		if m != "native" && m != "quic" {
			return nil, errf("bad_udp_relay_mode", "udp_relay_mode 只能是 native 或 quic")
		}
		p["udp-relay-mode"] = m
	}
	if a := q.Get("alpn"); a != "" {
		p["alpn"] = splitList(a)
	} else {
		p["alpn"] = []any{"h3"}
	}
	if s := q.Get("sni"); s != "" {
		p["sni"] = s
	}
	if truthy(q.Get("allow_insecure")) || truthy(q.Get("insecure")) || truthy(q.Get("allowInsecure")) {
		p["skip-cert-verify"] = true
	}
	if truthy(q.Get("disable_sni")) {
		p["disable-sni"] = true
	}
	if truthy(q.Get("reduce_rtt")) {
		p["reduce-rtt"] = true
	}
	return &model.Node{Name: fragmentName(u), Type: model.TypeTUIC, Server: host, Port: port, Params: p}, nil
}
