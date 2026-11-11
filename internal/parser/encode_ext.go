package parser

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/clash-sub/clash-sub/internal/model"
)

func linkURL(scheme string, user *url.Userinfo, n *model.Node, q url.Values) string {
	u := url.URL{Scheme: scheme, User: user, Host: hostPort(n), RawQuery: q.Encode(), Fragment: n.Name}
	return u.String()
}

func encodeAnyTLS(n *model.Node) (string, error) {
	p := n.Params
	q := url.Values{}
	if s := pstr(p, "sni"); s != "" {
		q.Set("sni", s)
	}
	if pbool(p, "skip-cert-verify") {
		q.Set("insecure", "1")
	}
	if fp := pstr(p, "client-fingerprint"); fp != "" {
		q.Set("fp", fp)
	}
	if a := plist(p, "alpn"); len(a) > 0 {
		q.Set("alpn", strings.Join(a, ","))
	}
	u := url.URL{Scheme: "anytls", User: url.User(pstr(p, "password")), Host: hostPort(n), Path: "/", RawQuery: q.Encode(), Fragment: n.Name}
	return u.String(), nil
}

func encodeSSR(n *model.Node) (string, error) {
	p := n.Params
	b64 := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	host := n.Server
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	main := strings.Join([]string{host, strconv.Itoa(n.Port), pstr(p, "protocol"), pstr(p, "cipher"), pstr(p, "obfs"), b64(pstr(p, "password"))}, ":")
	q := []string{"obfsparam=" + b64(pstr(p, "obfs-param")), "protoparam=" + b64(pstr(p, "protocol-param")), "remarks=" + b64(n.Name)}
	return "ssr://" + base64.RawURLEncoding.EncodeToString([]byte(main+"/?"+strings.Join(q, "&"))), nil
}

func encodeHysteria(n *model.Node) (string, error) {
	p := n.Params
	q := url.Values{}
	proto := pstr(p, "protocol")
	if proto == "" {
		proto = pstr(p, "obfs-protocol")
	}
	if proto == "" {
		proto = "udp"
	}
	q.Set("protocol", proto)
	auth := pstr(p, "auth-str")
	if auth == "" {
		if b, err := base64.StdEncoding.DecodeString(pstr(p, "auth")); err == nil {
			auth = string(b)
		}
	}
	if auth != "" {
		q.Set("auth", auth)
	}
	if s := pstr(p, "sni"); s != "" {
		q.Set("peer", s)
	}
	if pbool(p, "skip-cert-verify") {
		q.Set("insecure", "1")
	}
	q.Set("upmbps", mbps(pstr(p, "up")))
	q.Set("downmbps", mbps(pstr(p, "down")))
	if a := plist(p, "alpn"); len(a) > 0 {
		q.Set("alpn", strings.Join(a, ","))
	}
	if o := pstr(p, "obfs"); o != "" {
		q.Set("obfs", "xplus")
		q.Set("obfsParam", o)
	}
	if ports := pstr(p, "ports"); ports != "" {
		q.Set("mport", ports)
	}
	return linkURL("hysteria", nil, n, q), nil
}

// mbps turns Mihomo bandwidth strings ("30 Mbps", "100") into a bare Mbps
// number for the hysteria URI; other units are passed through unchanged.
func mbps(s string) string {
	t := strings.TrimSpace(s)
	l := strings.ToLower(t)
	for _, suf := range []string{"mbps", "m"} {
		if strings.HasSuffix(l, suf) {
			if num := strings.TrimSpace(t[:len(t)-len(suf)]); num != "" {
				if _, err := strconv.ParseFloat(num, 64); err == nil {
					return num
				}
			}
		}
	}
	return t
}

func encodeWireGuard(n *model.Node) (string, error) {
	p := n.Params
	server, port := n.Server, n.Port
	pub, psk, reserved, allowed := pstr(p, "public-key"), pstr(p, "pre-shared-key"), p["reserved"], plist(p, "allowed-ips")
	if peers, _ := p["peers"].([]any); len(peers) > 0 {
		if len(peers) != 1 {
			return "", fmt.Errorf("wireguard with %d peers has no share-link form", len(peers))
		}
		peer, _ := peers[0].(map[string]any)
		server, pub, psk, reserved, allowed = pstr(peer, "server"), pstr(peer, "public-key"), pstr(peer, "pre-shared-key"), peer["reserved"], plist(peer, "allowed-ips")
		port, _ = anyToIntLoose(peer["port"])
	}
	if server == "" || port == 0 {
		return "", fmt.Errorf("wireguard without server")
	}
	q := url.Values{}
	q.Set("publickey", pub)
	var addrs []string
	for _, k := range []string{"ip", "ipv6"} {
		if a := pstr(p, k); a != "" {
			addrs = append(addrs, a)
		}
	}
	q.Set("address", strings.Join(addrs, ","))
	if psk != "" {
		q.Set("presharedkey", psk)
	}
	switch r := reserved.(type) {
	case []any:
		parts := make([]string, len(r))
		for i, x := range r {
			parts[i] = fmt.Sprint(x)
		}
		q.Set("reserved", strings.Join(parts, ","))
	case string:
		if r != "" {
			q.Set("reserved", r)
		}
	}
	if m := pstr(p, "mtu"); m != "" {
		q.Set("mtu", m)
	}
	if k := pstr(p, "persistent-keepalive"); k != "" {
		q.Set("keepalive", k)
	}
	if len(allowed) > 0 && strings.Join(allowed, ",") != "0.0.0.0/0,::/0" {
		q.Set("allowedips", strings.Join(allowed, ","))
	}
	if awg := pmap(p, "amnezia-wg-option"); awg != nil {
		for _, k := range append(append([]string{}, amneziaInts...), amneziaStrs...) {
			if v := pstr(awg, k); v != "" {
				q.Set(k, v)
			}
		}
	}
	h := url.URL{Host: hostPortOf(server, port)}
	return "wireguard://" + url.PathEscape(pstr(p, "private-key")) + "@" + h.Host + "/?" + q.Encode() + "#" + url.PathEscape(n.Name), nil
}

func hostPortOf(host string, port int) string {
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return host + ":" + strconv.Itoa(port)
}

func encodeSocks(n *model.Node) (string, error) {
	p := n.Params
	s := "socks://"
	if u, pw := pstr(p, "username"), pstr(p, "password"); u != "" || pw != "" {
		s += base64.RawURLEncoding.EncodeToString([]byte(u+":"+pw)) + "@"
	}
	s += hostPort(n)
	if pbool(p, "tls") {
		q := url.Values{"tls": {"1"}}
		if pbool(p, "skip-cert-verify") {
			q.Set("allowInsecure", "1")
		}
		s += "/?" + q.Encode()
	}
	return s + "#" + url.PathEscape(n.Name), nil
}

func encodeHTTPProxy(n *model.Node) (string, error) {
	p := n.Params
	scheme := "http"
	q := url.Values{}
	if pbool(p, "tls") {
		scheme = "https"
		if s := pstr(p, "sni"); s != "" {
			q.Set("sni", s)
		}
		if pbool(p, "skip-cert-verify") {
			q.Set("insecure", "1")
		}
	}
	var user *url.Userinfo
	if u, pw := pstr(p, "username"), pstr(p, "password"); u != "" || pw != "" {
		user = url.UserPassword(u, pw)
	}
	return linkURL(scheme, user, n, q), nil
}

func encodeSnell(n *model.Node) (string, error) {
	p := n.Params
	q := url.Values{}
	if v := pstr(p, "version"); v != "" {
		q.Set("version", v)
	}
	if o := pmap(p, "obfs-opts"); o != nil {
		mode := pstr(o, "mode")
		if mode != "http" && mode != "tls" {
			return "", fmt.Errorf("snell obfs %q has no link form", mode)
		}
		q.Set("obfs", mode)
		if h := pstr(o, "host"); h != "" {
			q.Set("obfs-host", h)
		}
	}
	if pbool(p, "reuse") {
		q.Set("reuse", "1")
	}
	if pbool(p, "udp") {
		q.Set("udp", "1")
	}
	return linkURL("snell", url.User(pstr(p, "psk")), n, q), nil
}

func encodeMieru(n *model.Node) (string, error) {
	p := n.Params
	q := url.Values{}
	q.Set("profile", "default")
	port := pstr(p, "port-range")
	if port == "" {
		port = strconv.Itoa(n.Port)
	}
	q.Set("port", port)
	q.Set("protocol", pstr(p, "transport"))
	for _, k := range []string{"multiplexing", "handshake-mode", "traffic-pattern"} {
		if v := pstr(p, k); v != "" {
			q.Set(k, v)
		}
	}
	host := n.Server
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	u := url.URL{Scheme: "mierus", User: url.UserPassword(pstr(p, "username"), pstr(p, "password")), Host: host, RawQuery: q.Encode(), Fragment: n.Name}
	return u.String(), nil
}

func encodeSSH(n *model.Node) (string, error) {
	p := n.Params
	q := url.Values{}
	if k := pstr(p, "private-key"); k != "" {
		q.Set("private-key", k)
	}
	if k := pstr(p, "private-key-passphrase"); k != "" {
		q.Set("private-key-passphrase", k)
	}
	for _, hk := range plist(p, "host-key") {
		q.Add("host-key", hk)
	}
	if a := plist(p, "host-key-algorithms"); len(a) > 0 {
		q.Set("host-key-algorithms", strings.Join(a, ","))
	}
	user := url.User(pstr(p, "username"))
	if pw := pstr(p, "password"); pw != "" {
		user = url.UserPassword(pstr(p, "username"), pw)
	}
	return linkURL("ssh", user, n, q), nil
}

func encodeSudoku(n *model.Node) (string, error) {
	p := n.Params
	j := sudokuLink{Name: n.Name, Host: n.Server, Port: n.Port, Key: pstr(p, "key"), AEAD: pstr(p, "aead-method"), CustomTable: pstr(p, "custom-table"), CustomTables: plist(p, "custom-tables")}
	if j.AEAD == "" {
		j.AEAD = "chacha20-poly1305" // Mihomo's default
	}
	switch t := pstr(p, "table-type"); t {
	case "prefer_ascii":
		j.ASCII = "ascii"
	case "", "prefer_entropy": // empty means entropy in both Mihomo and sudoku
		j.ASCII = "entropy"
	default:
		j.ASCII = t
	}
	if v, ok := p["enable-pure-downlink"].(bool); ok && !v {
		j.Packed = true
	}
	if hm := pmap(p, "httpmask"); hm != nil {
		j.MaskDisable = pbool(hm, "disable")
		j.MaskMode, j.MaskTLS, j.MaskHost = pstr(hm, "mode"), pbool(hm, "tls"), pstr(hm, "host")
		j.MaskPath, j.MaskMux = pstr(hm, "path-root"), pstr(hm, "multiplex")
	}
	if j.MaskMux == "" {
		j.MaskMux = pstr(p, "multiplex")
	}
	b, err := json.Marshal(j)
	if err != nil {
		return "", err
	}
	return "sudoku://" + base64.RawURLEncoding.EncodeToString(b), nil
}
