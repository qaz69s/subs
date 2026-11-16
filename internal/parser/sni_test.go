package parser

import (
	"strings"
	"testing"

	"github.com/clash-sub/clash-sub/internal/model"
)

func TestWSSNIFromHost(t *testing.T) {
	n := mustParse(t, "vless://11111111-1111-1111-1111-111111111111@1.2.3.4:443?encryption=none&security=tls&type=ws&host=cdn.example.com&path=%2Fws#a")
	if got := pstr(n.Params, "servername"); got != "cdn.example.com" {
		t.Fatalf("vless servername = %q", got)
	}
	n = mustParse(t, "vless://11111111-1111-1111-1111-111111111111@1.2.3.4:443?encryption=none&security=tls&sni=real.example.com&type=ws&host=cdn.example.com#a")
	if got := pstr(n.Params, "servername"); got != "real.example.com" {
		t.Fatalf("explicit sni overridden: %q", got)
	}
	n = mustParse(t, "vless://11111111-1111-1111-1111-111111111111@1.2.3.4:80?encryption=none&security=none&type=ws&host=cdn.example.com#a")
	if _, ok := n.Params["servername"]; ok {
		t.Fatal("non-TLS ws got servername")
	}
	n = mustParse(t, "vmess://11111111-1111-1111-1111-111111111111@1.2.3.4:443?security=tls&type=ws&host=v.example.com#a")
	if got := pstr(n.Params, "servername"); got != "v.example.com" {
		t.Fatalf("vmess servername = %q", got)
	}

	// Stored node without servername (e.g. imported YAML): encoded link carries sni=host.
	old := &model.Node{Name: "b", Type: model.TypeVless, Server: "1.2.3.4", Port: 443, Params: map[string]any{
		"uuid": "11111111-1111-1111-1111-111111111111", "tls": true, "network": "ws",
		"ws-opts": map[string]any{"path": "/", "headers": map[string]any{"Host": "h.example.com"}},
	}}
	link, err := Encode(old)
	if err != nil || !strings.Contains(link, "sni=h.example.com") {
		t.Fatalf("encode: %v %s", err, link)
	}
}
