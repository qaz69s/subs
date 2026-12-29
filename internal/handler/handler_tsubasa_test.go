package handler

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Tsubasa is served only in base64 (for dae): neither Mihomo nor Stash YAML
// carries it.
func TestTsubasaSub(t *testing.T) {
	e := newEnv(t)
	e.login()
	v4 := "tsubasa://lk1FakePassw0rdForTests@192.0.2.10:21720?obfs=tls&ipv6=1#🇯🇵 日本 TS4"
	v6 := "tsubasa://lk1FakePassw0rdForTests@[2001:db8:2000:226::fd7b:68cc]:21720?obfs=tls&ipv6=1#TS6"
	links := v4 + "\n" + v6 + "\n" + "trojan://pw@sg.example.com:443?sni=sg.example.com#TR"
	if r := e.do("POST", "/api/nodes/import", map[string]any{"text": links}); !strings.Contains(string(r.body), "TS6") {
		t.Fatalf("import: %s", r.body)
	}
	var sub struct{ Token string }
	e.do("POST", "/api/subs", map[string]any{"name": "s"}).json(t, &sub)
	get := func(ua, q string) string {
		return string(e.do("GET", "/s/"+sub.Token+q, nil, func(r *http.Request) { r.Header.Set("User-Agent", ua) }).body)
	}
	if b := get("clash-verge/v2", ""); strings.Contains(b, "tsubasa") || !strings.Contains(b, "TR") {
		t.Fatalf("mihomo yaml:\n%s", b)
	}
	if b := get("Stash/2.4", ""); strings.Contains(b, "tsubasa") || !strings.Contains(b, "TR") {
		t.Fatalf("stash yaml:\n%s", b)
	}
	dec, _ := base64.StdEncoding.DecodeString(get("v2rayN", "?target=base64"))
	for _, want := range []string{
		"tsubasa://lk1FakePassw0rdForTests@192.0.2.10:21720?obfs=tls&ipv6=1#%F0%9F%87%AF%F0%9F%87%B5%20%E6%97%A5%E6%9C%AC%20TS4",
		"tsubasa://lk1FakePassw0rdForTests@[2001:db8:2000:226::fd7b:68cc]:21720?obfs=tls&ipv6=1#TS6",
	} {
		if !strings.Contains(string(dec), want+"\n") {
			t.Fatalf("base64 missing %s:\n%s", want, dec)
		}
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
	for _, n := range nodes.Items {
		if n.Type != "tsubasa" {
			continue
		}
		if n.Name == "🇯🇵 日本 TS4" && (len(n.Tags) != 1 || n.Tags[0] != "JP") {
			t.Fatalf("region tag: %+v", n)
		}
		var lat struct{ Results []struct{ Error string } }
		e.do("POST", "/api/nodes/test", map[string]any{"ids": []int64{n.ID}}).json(t, &lat)
		if len(lat.Results) != 1 || lat.Results[0].Error != "na" {
			t.Fatalf("latency: %+v", lat)
		}
		// YAML editor round-trip keeps every link param.
		var y struct{ YAML string }
		e.do("GET", fmt.Sprintf("/api/nodes/%d/yaml", n.ID), nil).json(t, &y)
		if !strings.Contains(y.YAML, "type: tsubasa") || !strings.Contains(y.YAML, "ipv6:") {
			t.Fatalf("yaml: %s", y.YAML)
		}
		if r := e.do("PATCH", fmt.Sprintf("/api/nodes/%d", n.ID), map[string]any{"yaml": y.YAML + "paths: 2\n"}); r.code != 200 {
			t.Fatalf("yaml save: %d %s", r.code, r.body)
		}
	}
	dec, _ = base64.StdEncoding.DecodeString(get("v2rayN", "?target=base64"))
	if !strings.Contains(string(dec), "obfs=tls&ipv6=1&paths=2#TS6") {
		t.Fatalf("base64 after edit:\n%s", dec)
	}
}
