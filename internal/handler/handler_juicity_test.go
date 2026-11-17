package handler

import (
	"encoding/base64"
	"net/http"
	"strings"
	"testing"
)

// Juicity is kept out of Mihomo YAML but served to Stash and in base64.
func TestJuicitySub(t *testing.T) {
	e := newEnv(t)
	e.login()
	links := "juicity://c1d2e3f4-0000-4000-8000-000000000001:jpw@jp.example.com:443?congestion_control=bbr&sni=jp.example.com#JU\n" +
		"trojan://pw@sg.example.com:443?sni=sg.example.com#TR"
	if r := e.do("POST", "/api/nodes/import", map[string]any{"text": links}); !strings.Contains(string(r.body), "JU") {
		t.Fatalf("import: %s", r.body)
	}
	var sub struct{ Token string }
	e.do("POST", "/api/subs", map[string]any{"name": "s"}).json(t, &sub)
	get := func(ua, q string) string {
		return string(e.do("GET", "/s/"+sub.Token+q, nil, func(r *http.Request) { r.Header.Set("User-Agent", ua) }).body)
	}
	if b := get("clash-verge/v2", ""); strings.Contains(b, "juicity") || !strings.Contains(b, "TR") {
		t.Fatalf("mihomo yaml:\n%s", b)
	}
	if b := get("Stash/2.4", ""); !strings.Contains(b, "type: juicity") || !strings.Contains(b, "uuid: c1d2e3f4") {
		t.Fatalf("stash yaml:\n%s", b)
	}
	dec, _ := base64.StdEncoding.DecodeString(get("v2rayN", ""))
	if !strings.Contains(string(dec), "juicity://c1d2e3f4") {
		t.Fatalf("base64: %s", dec)
	}
	var lat struct{ Results []struct{ Error string } }
	var nodes struct {
		Items []struct {
			ID   int64
			Type string
		}
	}
	e.do("GET", "/api/nodes", nil).json(t, &nodes)
	for _, n := range nodes.Items {
		if n.Type == "juicity" {
			e.do("POST", "/api/nodes/test", map[string]any{"ids": []int64{n.ID}}).json(t, &lat)
		}
	}
	if len(lat.Results) != 1 || lat.Results[0].Error != "na" {
		t.Fatalf("latency: %+v", lat)
	}
}
