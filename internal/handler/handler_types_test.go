package handler

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
)

// TestAllTypesFlow covers YAML import of new types, the per-node YAML
// editor endpoints and base64 output skipping YAML-only types.
func TestAllTypesFlow(t *testing.T) {
	e := newEnv(t)
	e.login()

	var types []struct {
		Type    string   `json:"type"`
		Schemes []string `json:"schemes"`
		Base64  bool     `json:"base64"`
	}
	e.do("GET", "/api/nodes/types", nil).json(t, &types)
	if len(types) != 25 {
		t.Fatalf("types: %d", len(types))
	}

	text := `proxies:
  - {name: "🇺🇸 美国 AnyTLS", type: anytls, server: a.example.com, port: 443, password: pw, idle-session-timeout: 30}
  - {name: TS, type: tailscale, auth-key: k, udp: true}
  - {name: OV, type: openvpn, server: v.example.com, port: 1194, ca: "x"}
  - {name: rm, type: rematch, target-sub-rule: x}
`
	var imp struct {
		OK     []struct{ ID int64 }
		Failed []struct {
			Line int
			Code string
		}
	}
	r := e.do("POST", "/api/nodes/import", map[string]any{"text": text})
	r.json(t, &imp)
	if len(imp.OK) != 3 || len(imp.Failed) != 1 || imp.Failed[0].Line != 5 || imp.Failed[0].Code != "pseudo_type" {
		t.Fatalf("import: %s", r.body)
	}
	r = e.do("POST", "/api/nodes/import", map[string]any{"text": "wg://w.example.com:51820?pk=a&peer_pk=b&local_address=10.0.0.2#WG\nmierus://u:p@m.example.com?port=7000&protocol=TCP#MI\nsnell://psk@s.example.com:443?version=4#SN"})
	r.json(t, &imp)
	if len(imp.OK) != 3 || len(imp.Failed) != 0 {
		t.Fatalf("link import: %s", r.body)
	}

	var list struct {
		Items []struct {
			ID     int64
			Name   string
			Type   string
			Server string
			Port   int
			Tags   []string
			Raw    string
		}
	}
	e.do("GET", "/api/nodes", nil).json(t, &list)
	ids := map[string]int64{}
	for _, n := range list.Items {
		ids[n.Type] = n.ID
		if n.Type == "anytls" && (len(n.Tags) != 1 || n.Tags[0] != "US") {
			t.Fatalf("region tag: %+v", n)
		}
		if n.Type == "tailscale" && (n.Server != "" || n.Port != 0) {
			t.Fatalf("tailscale server: %+v", n)
		}
	}

	// YAML editor: read, edit, save; unknown fields round-trip.
	var y struct{ YAML string }
	e.do("GET", fmt.Sprintf("/api/nodes/%d/yaml", ids["openvpn"]), nil).json(t, &y)
	if !strings.Contains(y.YAML, "type: openvpn") || !strings.Contains(y.YAML, "ca: x") {
		t.Fatalf("yaml: %s", y.YAML)
	}
	edited := strings.Replace(y.YAML, "port: 1194", "port: 443\nproto: tcp\nfuture-option: {a: 1}", 1)
	r = e.do("PATCH", fmt.Sprintf("/api/nodes/%d", ids["openvpn"]), map[string]any{"yaml": edited})
	if r.code != 200 || !strings.Contains(string(r.body), `"future-option":{"a":1}`) || !strings.Contains(string(r.body), `"port":443`) {
		t.Fatalf("yaml patch: %d %s", r.code, r.body)
	}
	r = e.do("PATCH", fmt.Sprintf("/api/nodes/%d", ids["openvpn"]), map[string]any{"yaml": "name: OV\ntype: openvpn\nserver: v.example.com\nport: 1\n"})
	if r.code != 400 || !strings.Contains(string(r.body), "missing_ca") || !strings.Contains(string(r.body), "第 1 行") {
		t.Fatalf("invalid yaml patch: %d %s", r.code, r.body)
	}
	r = e.do("POST", "/api/nodes", map[string]any{"yaml": "name: New ZT\ntype: zerotier\nnetwork: \"0123456789abcdef\"\n", "tags": []string{"overlay"}})
	if r.code != 201 || !strings.Contains(string(r.body), `"type":"zerotier"`) {
		t.Fatalf("yaml create: %d %s", r.code, r.body)
	}
	// Form create of a serverless type needs no server/port.
	r = e.do("POST", "/api/nodes", map[string]any{"type": "easytier", "params": map[string]any{"network-name": "n"}})
	if r.code != 201 {
		t.Fatalf("easytier create: %d %s", r.code, r.body)
	}
	// Latency test classifies UDP / not-applicable nodes.
	var lat struct {
		Results []struct {
			ID     int64
			Error  string
			Detail string
		}
	}
	e.do("POST", "/api/nodes/test", map[string]any{"ids": []int64{ids["wireguard"], ids["tailscale"]}}).json(t, &lat)
	got := map[int64]string{}
	for _, l := range lat.Results {
		got[l.ID] = l.Error
	}
	// WireGuard is now really tested through Mihomo (UDP protocols are no
	// longer skipped); the fixture uses dummy keys/addresses, so any error
	// except "na" is acceptable here.
	if got[ids["wireguard"]] == "" || got[ids["wireguard"]] == "na" || got[ids["tailscale"]] != "na" {
		t.Fatalf("latency: %+v", lat)
	}
	if testing.Verbose() {
		t.Logf("latency: %+v", lat)
	}

	// Subscription output: YAML has every node, base64 only link types.
	r = e.do("POST", "/api/subs", map[string]any{"name": "all"})
	var sub struct{ Token string }
	r.json(t, &sub)
	body := string(e.do("GET", "/s/"+sub.Token+"?target=clash", nil).body)
	for _, typ := range []string{"anytls", "tailscale", "openvpn", "wireguard", "mieru", "snell", "zerotier", "easytier"} {
		if !strings.Contains(body, "type: "+typ) {
			t.Errorf("clash output lacks %s", typ)
		}
	}
	dec, _ := base64.StdEncoding.DecodeString(string(e.do("GET", "/s/"+sub.Token+"?target=base64", nil).body))
	out := string(dec)
	if !strings.Contains(out, "anytls://") || !strings.Contains(out, "wireguard://") || !strings.Contains(out, "mierus://") {
		t.Fatalf("base64 missing link types:\n%s", out)
	}
	if strings.Contains(out, "snell://") || strings.Contains(out, "openvpn") || strings.Contains(out, "tailscale") || strings.Count(out, "\n") != 3 {
		t.Fatalf("base64 should skip YAML-only/non-standard types:\n%s", out)
	}
}
