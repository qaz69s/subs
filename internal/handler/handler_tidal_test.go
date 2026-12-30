package handler

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Tidal (潮汐) is served only in base64 (for dae): neither Mihomo nor Stash
// YAML carries it.
func TestTidalSub(t *testing.T) {
	e := newEnv(t)
	e.login()
	pin := "33b44d5f1a22ea035372e77bcd3363a81813cf03658cb59daa00f1f319b8f124"
	tl := "tidal://FakeTidalPassw0rd@192.0.2.20:63731?sni=www.bing.com&pin=" + pin + "#🇩🇪 德国 潮汐"
	links := tl + "\n" + "trojan://pw@sg.example.com:443?sni=sg.example.com#TR"
	if r := e.do("POST", "/api/nodes/import", map[string]any{"text": links}); !strings.Contains(string(r.body), "潮汐") {
		t.Fatalf("import: %s", r.body)
	}
	var sub struct{ Token string }
	e.do("POST", "/api/subs", map[string]any{"name": "s"}).json(t, &sub)
	get := func(ua, q string) string {
		return string(e.do("GET", "/s/"+sub.Token+q, nil, func(r *http.Request) { r.Header.Set("User-Agent", ua) }).body)
	}
	if b := get("clash-verge/v2", ""); strings.Contains(b, "tidal") || !strings.Contains(b, "TR") {
		t.Fatalf("mihomo yaml:\n%s", b)
	}
	if b := get("Stash/2.4", ""); strings.Contains(b, "tidal") || !strings.Contains(b, "TR") {
		t.Fatalf("stash yaml:\n%s", b)
	}
	want := "tidal://FakeTidalPassw0rd@192.0.2.20:63731?sni=www.bing.com&pin=" + pin + "#%F0%9F%87%A9%F0%9F%87%AA%20%E5%BE%B7%E5%9B%BD%20%E6%BD%AE%E6%B1%90"
	dec, _ := base64.StdEncoding.DecodeString(get("v2rayN", "?target=base64"))
	if !strings.Contains(string(dec), want+"\n") {
		t.Fatalf("base64 missing %s:\n%s", want, dec)
	}

	var nodes struct {
		Items []struct {
			ID   int64
			Name string
			Type string
			Tags []string
		}
	}
	e.do("GET", "/api/nodes", nil).json(t, &nodes)
	found := false
	for _, n := range nodes.Items {
		if n.Type != "tidal" {
			continue
		}
		found = true
		if len(n.Tags) != 1 || n.Tags[0] != "DE" {
			t.Fatalf("region tag: %+v", n)
		}
		var lat struct{ Results []struct{ Error string } }
		e.do("POST", "/api/nodes/test", map[string]any{"ids": []int64{n.ID}}).json(t, &lat)
		if len(lat.Results) != 1 || lat.Results[0].Error != "na" {
			t.Fatalf("latency: %+v", lat)
		}
		var y struct{ YAML string }
		e.do("GET", fmt.Sprintf("/api/nodes/%d/yaml", n.ID), nil).json(t, &y)
		if !strings.Contains(y.YAML, "type: tidal") || !strings.Contains(y.YAML, "pin:") {
			t.Fatalf("yaml: %s", y.YAML)
		}
		if r := e.do("PATCH", fmt.Sprintf("/api/nodes/%d", n.ID), map[string]any{"yaml": y.YAML + "mode: quic\n"}); r.code != 200 {
			t.Fatalf("yaml save: %d %s", r.code, r.body)
		}
	}
	if !found {
		t.Fatal("no tidal node")
	}
	dec, _ = base64.StdEncoding.DecodeString(get("v2rayN", "?target=base64"))
	if !strings.Contains(string(dec), "&pin="+pin+"&mode=quic#") {
		t.Fatalf("base64 after edit:\n%s", dec)
	}
}
