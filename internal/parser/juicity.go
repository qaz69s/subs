package parser

import (
	"net/url"

	"github.com/clash-sub/clash-sub/internal/model"
)

// Juicity (github.com/juicity/juicity), a QUIC proxy by the author of TUIC.
// Link: juicity://uuid:password@host:port?congestion_control=bbr&sni=x&allow_insecure=0&pinned_certchain_sha256=H#name
// Stored with Stash's YAML keys (uuid, password, sni, skip-cert-verify, alpn).
// Mihomo does not support it, so it is left out of Mihomo YAML.

func parseJuicity(link string) (*model.Node, error) {
	u, host, port, err := parseURL(link)
	if err != nil {
		return nil, err
	}
	pw, ok := "", false
	if u.User != nil {
		pw, ok = u.User.Password()
	}
	if u.User == nil || u.User.Username() == "" || !ok || pw == "" {
		return nil, errf("missing_uuid", "Juicity 链接需要 uuid:password")
	}
	q := u.Query()
	p := map[string]any{"uuid": u.User.Username(), "password": pw, "udp": true}
	if cc := q.Get("congestion_control"); cc != "" {
		switch cc {
		case "bbr", "cubic", "new_reno":
		default:
			return nil, errf("bad_congestion", "未知的拥塞控制算法：%s", truncate(cc, 20))
		}
		p["congestion-controller"] = cc
	}
	if s := q.Get("sni"); s != "" {
		p["sni"] = s
	}
	if truthy(q.Get("allow_insecure")) || truthy(q.Get("insecure")) || truthy(q.Get("allowInsecure")) {
		p["skip-cert-verify"] = true
	}
	if h := q.Get("pinned_certchain_sha256"); h != "" {
		p["pinned-certchain-sha256"] = h
	}
	return &model.Node{Name: fragmentName(u), Type: model.TypeJuicity, Server: host, Port: port, Params: p}, nil
}

func encodeJuicity(n *model.Node) (string, error) {
	p := n.Params
	q := url.Values{}
	if cc := pstr(p, "congestion-controller"); cc != "" {
		q.Set("congestion_control", cc)
	}
	if s := pstr(p, "sni"); s != "" {
		q.Set("sni", s)
	}
	if pbool(p, "skip-cert-verify") {
		q.Set("allow_insecure", "1")
	}
	if h := pstr(p, "pinned-certchain-sha256"); h != "" {
		q.Set("pinned_certchain_sha256", h)
	}
	return linkURL("juicity", url.UserPassword(pstr(p, "uuid"), pstr(p, "password")), n, q), nil
}
