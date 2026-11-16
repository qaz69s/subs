package parser

import "github.com/clash-sub/clash-sub/internal/model"

// WSHostSNI returns the ws Host header to use as SNI for a vmess/vless node
// that runs TLS over WebSocket (wss) without its own servername, or "".
// The ws host is the TLS name in nearly every CDN/wss setup.
func WSHostSNI(typ string, p map[string]any) string {
	if typ != model.TypeVmess && typ != model.TypeVless {
		return ""
	}
	if !pbool(p, "tls") || pmap(p, "reality-opts") != nil || pstr(p, "servername") != "" {
		return ""
	}
	if pstr(p, "network") != "ws" {
		return ""
	}
	h := pmap(pmap(p, "ws-opts"), "headers")
	if s := pstr(h, "Host"); s != "" {
		return s
	}
	if l := plist(h, "Host"); len(l) > 0 {
		return l[0]
	}
	return ""
}

// fillWSSNI sets servername from the ws Host header when it is missing.
func fillWSSNI(typ string, p map[string]any) {
	if s := WSHostSNI(typ, p); s != "" {
		p["servername"] = s
	}
}
