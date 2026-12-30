package parser

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/clash-sub/clash-sub/internal/model"
)

// Encode converts a node into a share link. It is used for the base64
// output format; it is generated from structured fields (not n.Raw) so that
// edits made in the admin UI are reflected.
func Encode(n *model.Node) (string, error) {
	switch n.Type {
	case model.TypeVmess:
		return encodeVmess(n)
	case model.TypeVless:
		return encodeStd(n, "vless", url.User(pstr(n.Params, "uuid")), "servername")
	case model.TypeTrojan:
		return encodeStd(n, "trojan", url.User(pstr(n.Params, "password")), "sni")
	case model.TypeSS:
		return encodeSS(n)
	case model.TypeHysteria2:
		return encodeHy2(n)
	case model.TypeTUIC:
		return encodeTUIC(n)
	case model.TypeJuicity:
		return encodeJuicity(n)
	case model.TypeTsubasa:
		return encodeTsubasa(n)
	case model.TypeTidal:
		return encodeTidal(n)
	case model.TypeAnyTLS:
		return encodeAnyTLS(n)
	case model.TypeSSR:
		return encodeSSR(n)
	case model.TypeHysteria:
		return encodeHysteria(n)
	case model.TypeWireGuard:
		return encodeWireGuard(n)
	case model.TypeSocks5:
		return encodeSocks(n)
	case model.TypeHTTP:
		return encodeHTTPProxy(n)
	case model.TypeSnell:
		return encodeSnell(n)
	case model.TypeMieru:
		return encodeMieru(n)
	case model.TypeSSH:
		return encodeSSH(n)
	case model.TypeSudoku:
		return encodeSudoku(n)
	case model.TypeTrustTunnel:
		return encodeTrustTunnel(n)
	}
	return "", ErrNoLinkFormat
}

// ErrNoLinkFormat is returned by Encode for types without a share-link
// format (they are YAML-only).
var ErrNoLinkFormat = errors.New("no share-link format for this type")

// LinkSchemes maps each type to the share-link schemes accepted on import.
// Types missing here are YAML-only.
var LinkSchemes = map[string][]string{
	model.TypeVmess: {"vmess"}, model.TypeVless: {"vless"}, model.TypeTrojan: {"trojan"},
	model.TypeSS: {"ss"}, model.TypeSSR: {"ssr"}, model.TypeHysteria: {"hysteria", "hy"},
	model.TypeHysteria2: {"hysteria2", "hy2"}, model.TypeTUIC: {"tuic"}, model.TypeJuicity: {"juicity"}, model.TypeTsubasa: {"tsubasa"}, model.TypeTidal: {"tidal"}, model.TypeAnyTLS: {"anytls"},
	model.TypeWireGuard: {"wireguard", "wg"}, model.TypeSocks5: {"socks5", "socks", "socks5h"},
	model.TypeHTTP: {"http", "https"}, model.TypeSnell: {"snell"}, model.TypeMieru: {"mierus"},
	model.TypeSSH: {"ssh"}, model.TypeSudoku: {"sudoku"}, model.TypeTrustTunnel: {"tt"},
}

// nonStandardLink lists types whose link form is only this project's
// convention; they are importable but left out of base64 subscriptions,
// where other clients could not read them.
var nonStandardLink = map[string]bool{model.TypeSnell: true, model.TypeSSH: true}

// InBase64 reports whether nodes of type t are emitted in base64 output.
func InBase64(t string) bool {
	_, ok := LinkSchemes[t]
	return ok && !nonStandardLink[t]
}

func pstr(m map[string]any, k string) string {
	if m == nil {
		return ""
	}
	switch v := m[k].(type) {
	case string:
		return v
	case int, int64, uint64, float64:
		return fmt.Sprint(v)
	}
	return ""
}

func pbool(m map[string]any, k string) bool {
	b, _ := m[k].(bool)
	return b
}

func pmap(m map[string]any, k string) map[string]any {
	v, _ := m[k].(map[string]any)
	return v
}

func plist(m map[string]any, k string) []string {
	switch v := m[k].(type) {
	case []any:
		out := make([]string, 0, len(v))
		for _, x := range v {
			out = append(out, fmt.Sprint(x))
		}
		return out
	case []string:
		return v
	case string:
		if v != "" {
			return []string{v}
		}
	}
	return nil
}

func hostPort(n *model.Node) string {
	return net.JoinHostPort(n.Server, strconv.Itoa(n.Port))
}

// transportQuery writes type/host/path/serviceName for v2ray-style links.
func transportQuery(q url.Values, p map[string]any) (netw, host, path string) {
	netw = pstr(p, "network")
	switch netw {
	case "", "tcp":
		netw = "tcp"
	case "ws":
		o := pmap(p, "ws-opts")
		path = pstr(o, "path")
		if h := pmap(o, "headers"); h != nil {
			host = pstr(h, "Host")
		}
		if pbool(o, "v2ray-http-upgrade") {
			netw = "httpupgrade"
		}
	case "grpc":
		path = pstr(pmap(p, "grpc-opts"), "grpc-service-name")
		q.Set("serviceName", path)
	case "h2":
		o := pmap(p, "h2-opts")
		path = pstr(o, "path")
		host = strings.Join(plist(o, "host"), ",")
	case "http":
		o := pmap(p, "http-opts")
		if ps := plist(o, "path"); len(ps) > 0 {
			path = ps[0]
		}
		if h := pmap(o, "headers"); h != nil {
			host = strings.Join(plist(h, "Host"), ",")
		}
		netw = "tcp"
		q.Set("headerType", "http")
	case "xhttp":
		o := pmap(p, "xhttp-opts")
		path, host = pstr(o, "path"), pstr(o, "host")
	}
	q.Set("type", netw)
	if host != "" {
		q.Set("host", host)
	}
	if path != "" && netw != "grpc" {
		q.Set("path", path)
	}
	return
}

func encodeStd(n *model.Node, scheme string, user *url.Userinfo, sniKey string) (string, error) {
	p := n.Params
	q := url.Values{}
	if scheme == "vless" {
		q.Set("encryption", "none")
		if f := pstr(p, "flow"); f != "" {
			q.Set("flow", f)
		}
	}
	tls := pbool(p, "tls") || scheme == "trojan"
	if ro := pmap(p, "reality-opts"); ro != nil {
		q.Set("security", "reality")
		q.Set("pbk", pstr(ro, "public-key"))
		if sid := pstr(ro, "short-id"); sid != "" {
			q.Set("sid", sid)
		}
	} else if tls {
		q.Set("security", "tls")
	} else {
		q.Set("security", "none")
	}
	if tls {
		if s := pstr(p, sniKey); s != "" {
			q.Set("sni", s)
		} else if s := WSHostSNI(n.Type, p); s != "" {
			q.Set("sni", s)
		}
		if fp := pstr(p, "client-fingerprint"); fp != "" {
			q.Set("fp", fp)
		}
		if a := plist(p, "alpn"); len(a) > 0 {
			q.Set("alpn", strings.Join(a, ","))
		}
		if pbool(p, "skip-cert-verify") {
			q.Set("allowInsecure", "1")
		}
	}
	transportQuery(q, p)
	u := url.URL{Scheme: scheme, User: user, Host: hostPort(n), RawQuery: q.Encode(), Fragment: n.Name}
	return u.String(), nil
}

func encodeVmess(n *model.Node) (string, error) {
	p := n.Params
	q := url.Values{}
	netw, host, path := transportQuery(q, p)
	j := map[string]any{
		"v": "2", "ps": n.Name, "add": n.Server, "port": strconv.Itoa(n.Port),
		"id": pstr(p, "uuid"), "aid": pstr(p, "alterId"), "scy": pstr(p, "cipher"),
		"net": netw, "type": "none", "host": host, "path": path, "tls": "",
	}
	if j["aid"] == "" {
		j["aid"] = "0"
	}
	if q.Get("headerType") == "http" {
		j["type"] = "http"
	}
	if pbool(p, "tls") {
		j["tls"] = "tls"
		j["sni"] = pstr(p, "servername")
		if j["sni"] == "" {
			j["sni"] = WSHostSNI(n.Type, p)
		}
		if fp := pstr(p, "client-fingerprint"); fp != "" {
			j["fp"] = fp
		}
		if a := plist(p, "alpn"); len(a) > 0 {
			j["alpn"] = strings.Join(a, ",")
		}
	}
	b, err := json.Marshal(j)
	if err != nil {
		return "", err
	}
	return "vmess://" + base64.StdEncoding.EncodeToString(b), nil
}

func encodeSS(n *model.Node) (string, error) {
	p := n.Params
	method, pw := pstr(p, "cipher"), pstr(p, "password")
	var userinfo string
	if strings.HasPrefix(method, "2022-") {
		userinfo = url.PathEscape(method) + ":" + url.PathEscape(pw)
	} else {
		userinfo = base64.RawURLEncoding.EncodeToString([]byte(method + ":" + pw))
	}
	s := "ss://" + userinfo + "@" + hostPort(n)
	if pl := pstr(p, "plugin"); pl != "" {
		o := pmap(p, "plugin-opts")
		var parts []string
		switch pl {
		case "obfs":
			parts = []string{"obfs-local", "obfs=" + pstr(o, "mode")}
			if h := pstr(o, "host"); h != "" {
				parts = append(parts, "obfs-host="+h)
			}
		case "v2ray-plugin":
			parts = []string{"v2ray-plugin", "mode=websocket"}
			if pbool(o, "tls") {
				parts = append(parts, "tls")
			}
			if h := pstr(o, "host"); h != "" {
				parts = append(parts, "host="+h)
			}
			if pa := pstr(o, "path"); pa != "" {
				parts = append(parts, "path="+pa)
			}
		}
		if len(parts) > 0 {
			s += "/?plugin=" + url.QueryEscape(strings.Join(parts, ";"))
		}
	}
	return s + "#" + url.PathEscape(n.Name), nil
}

func encodeHy2(n *model.Node) (string, error) {
	p := n.Params
	q := url.Values{}
	if s := pstr(p, "sni"); s != "" {
		q.Set("sni", s)
	}
	if pbool(p, "skip-cert-verify") {
		q.Set("insecure", "1")
	}
	if o := pstr(p, "obfs"); o != "" {
		q.Set("obfs", o)
		q.Set("obfs-password", pstr(p, "obfs-password"))
	}
	if f := pstr(p, "fingerprint"); f != "" {
		q.Set("pinSHA256", f)
	}
	if ports := pstr(p, "ports"); ports != "" {
		q.Set("mport", ports)
	}
	if a := plist(p, "alpn"); len(a) > 0 {
		q.Set("alpn", strings.Join(a, ","))
	}
	u := url.URL{Scheme: "hysteria2", User: url.User(pstr(p, "password")), Host: hostPort(n), RawQuery: q.Encode(), Fragment: n.Name}
	return u.String(), nil
}

func encodeTUIC(n *model.Node) (string, error) {
	p := n.Params
	q := url.Values{}
	var user *url.Userinfo
	if t := pstr(p, "token"); t != "" {
		user = url.User(t)
	} else {
		user = url.UserPassword(pstr(p, "uuid"), pstr(p, "password"))
	}
	if cc := pstr(p, "congestion-controller"); cc != "" {
		q.Set("congestion_control", cc)
	}
	if m := pstr(p, "udp-relay-mode"); m != "" {
		q.Set("udp_relay_mode", m)
	}
	if a := plist(p, "alpn"); len(a) > 0 {
		q.Set("alpn", strings.Join(a, ","))
	}
	if s := pstr(p, "sni"); s != "" {
		q.Set("sni", s)
	}
	if pbool(p, "skip-cert-verify") {
		q.Set("allow_insecure", "1")
	}
	if pbool(p, "disable-sni") {
		q.Set("disable_sni", "1")
	}
	u := url.URL{Scheme: "tuic", User: user, Host: hostPort(n), RawQuery: q.Encode(), Fragment: n.Name}
	return u.String(), nil
}
