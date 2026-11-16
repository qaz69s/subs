package generator

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/clash-sub/clash-sub/internal/model"
	"github.com/clash-sub/clash-sub/internal/parser"
)

// sampleLinks covers every supported protocol and the common transports.
func sampleLinks() []string {
	vm, _ := json.Marshal(map[string]any{"v": "2", "ps": "🇭🇰 香港 VMess WS", "add": "hk.example.com", "port": "443", "id": "b831381d-6324-4d53-ad4f-8cda48b30811", "aid": "0", "scy": "auto", "net": "ws", "host": "hk.example.com", "path": "/ray", "tls": "tls", "sni": "hk.example.com"})
	vmg, _ := json.Marshal(map[string]any{"v": "2", "ps": "🇭🇰 香港 VMess gRPC", "add": "hk2.example.com", "port": 443, "id": "b831381d-6324-4d53-ad4f-8cda48b30811", "aid": 0, "net": "grpc", "path": "grpcsvc", "tls": "tls"})
	vmh, _ := json.Marshal(map[string]any{"v": "2", "ps": "VMess HTTP", "add": "h.example.com", "port": 80, "id": "b831381d-6324-4d53-ad4f-8cda48b30811", "aid": 0, "net": "tcp", "type": "http", "host": "www.baidu.com", "path": "/"})
	return []string{
		"vmess://" + base64.StdEncoding.EncodeToString(vm),
		"vmess://" + base64.StdEncoding.EncodeToString(vmg),
		"vmess://" + base64.StdEncoding.EncodeToString(vmh),
		"vless://b831381d-6324-4d53-ad4f-8cda48b30811@1.2.3.4:443?encryption=none&flow=xtls-rprx-vision&security=reality&sni=www.microsoft.com&fp=chrome&pbk=Z84J2IelR9ch3k8VtlVhhs5ycBUlXA7wHBWcBrjqnAw&sid=6ba85179e30d4fc2&type=tcp#🇯🇵 日本 Reality",
		"vless://b831381d-6324-4d53-ad4f-8cda48b30811@jp.example.com:443?security=tls&type=ws&path=%2Fvl&host=jp.example.com&sni=jp.example.com#🇯🇵 日本 VLESS WS",
		"vless://b831381d-6324-4d53-ad4f-8cda48b30811@jp2.example.com:443?security=tls&type=grpc&serviceName=g&sni=jp2.example.com#JP VLESS gRPC",
		"vless://b831381d-6324-4d53-ad4f-8cda48b30811@x.example.com:443?security=tls&type=h2&path=%2Fh2&host=x.example.com#VLESS H2",
		"vless://b831381d-6324-4d53-ad4f-8cda48b30811@x2.example.com:443?security=tls&type=xhttp&path=%2Fxh&host=x2.example.com#VLESS XHTTP",
		"vless://b831381d-6324-4d53-ad4f-8cda48b30811@x3.example.com:443?security=tls&type=httpupgrade&path=%2Fhu&host=x3.example.com#VLESS HTTPUpgrade",
		"trojan://password123@sg.example.com:443?sni=sg.example.com#🇸🇬 新加坡 Trojan",
		"trojan://password123@sg2.example.com:443?sni=sg2.example.com&type=ws&path=%2Ftj#SG Trojan WS",
		"ss://" + base64.RawURLEncoding.EncodeToString([]byte("aes-256-gcm:sspassword")) + "@us.example.com:8388#🇺🇸 美国 SS",
		"ss://2022-blake3-aes-256-gcm:YctPZ6U7xPPcU%2Bgp3u%2B0tx%2FtRizJN9K8y%2BuKlW2qjlI%3D@1.2.3.5:8888#US SS2022",
		"ss://" + base64.RawURLEncoding.EncodeToString([]byte("chacha20-ietf-poly1305:pw")) + "@us2.example.com:80/?plugin=obfs-local%3Bobfs%3Dhttp%3Bobfs-host%3Dwww.bing.com#SS obfs",
		"ss://" + base64.RawURLEncoding.EncodeToString([]byte("aes-128-gcm:pw")) + "@us3.example.com:443/?plugin=v2ray-plugin%3Bmode%3Dwebsocket%3Btls%3Bhost%3Dus3.example.com%3Bpath%3D%2Fws#SS v2ray-plugin",
		"hysteria2://letmein@tw.example.com:443?sni=tw.example.com&obfs=salamander&obfs-password=gawrgura#🇹🇼 台湾 Hysteria2",
		"hy2://letmein@tw2.example.com:443,20000-30000?sni=tw2.example.com#TW Hy2 hop",
		"tuic://b831381d-6324-4d53-ad4f-8cda48b30811:tuicpw@kr.example.com:443?congestion_control=bbr&udp_relay_mode=native&alpn=h3&sni=kr.example.com#🇰🇷 韩国 TUIC",
	}
}

const (
	wgPriv = "lRmvHBx2rLor4ChE1pSkAWJ7qFUNHN5iULOLtPpKVVA="
	wgPub  = "d8Hjx75S+/2uWitTUxkVUPXraNYLTHmtbJ8xD6dJqmo="
)

// extLinks covers the share-link formats of the types added in 1.1.0.
func extLinks(t testing.TB) []string {
	t.Helper()
	b64 := base64.RawURLEncoding.EncodeToString
	ssr := "ssr://" + b64([]byte("ssr.example.com:8443:auth_aes128_md5:aes-256-cfb:tls1.2_ticket_auth:"+b64([]byte("ssrpw"))+"/?obfsparam="+b64([]byte("www.bing.com"))+"&protoparam="+b64([]byte("1:x"))+"&remarks="+b64([]byte("🇭🇰 香港 SSR"))))
	sudoku, _ := json.Marshal(map[string]any{"n": "Sudoku link", "h": "sudoku.example.com", "p": 8443, "k": "b831381d-6324-4d53-ad4f-8cda48b30811", "a": "ascii", "e": "chacha20-poly1305", "m": 1080, "hm": "stream", "ht": true, "hh": "cdn.example.com"})
	tt, err := parser.Encode(&model.Node{Name: "TrustTunnel link", Type: model.TypeTrustTunnel, Server: "5.6.7.8", Port: 443, Params: map[string]any{"username": "u", "password": "p", "sni": "vpn.example.com", "quic": true}})
	if err != nil {
		t.Fatal(err)
	}
	return []string{
		"anytls://anytlspw@any.example.com/?sni=real.example.com&insecure=1#AnyTLS link",
		"anytls://0fdf77d7-d4ba-455e-9ed9-a98dd6d5489a@[2409:8a71:6a00:1953::615]:8964/?insecure=1#AnyTLS v6",
		ssr,
		"hysteria://hy1.example.com:443?protocol=udp&auth=pw&peer=hy1.example.com&insecure=1&upmbps=100&downmbps=200&alpn=hysteria&obfs=xplus&obfsParam=abc#Hysteria v1 link",
		"wireguard://" + url.PathEscape(wgPriv) + "@162.159.192.1:2408/?publickey=" + url.QueryEscape(wgPub) + "&address=172.16.0.2%2F32%2Cfd01%3A%3A2%2F128&reserved=1%2C2%2C3&mtu=1280#WireGuard link",
		"wg://awg.example.com:51820?pk=" + url.QueryEscape(wgPriv) + "&peer_pk=" + url.QueryEscape(wgPub) + "&local_address=10.8.0.2/32&jc=4&jmin=40&jmax=70&s1=0&s2=0&h1=1&h2=2&h3=3&h4=4#AmneziaWG link",
		"socks5://user:pass@socks.example.com:1080#SOCKS5 link",
		"socks://" + b64([]byte("user:pass")) + "@socks2.example.com:1081#SOCKS v2rayN",
		"http://user:pass@http.example.com:8080#HTTP link",
		"https://https.example.com:443?sni=https.example.com#HTTPS link",
		"snell://yourpsk@snell.example.com:443?version=4&obfs=http&obfs-host=bing.com#Snell link",
		"mierus://user:pass@1.2.3.4?handshake-mode=HANDSHAKE_NO_WAIT&multiplexing=MULTIPLEXING_HIGH&port=6666&port=9998-9999&profile=default&protocol=TCP&protocol=UDP#Mieru link",
		"mierus://user:pass@5.6.7.9?port=2090-2099&profile=range&protocol=UDP",
		"ssh://root:password@ssh.example.com:2222#SSH link",
		"sudoku://" + b64(sudoku),
		tt,
	}
}

// yamlNodes imports testdata/all-types.yaml (one proxy of every type).
func yamlNodes(t testing.TB) []*model.Node {
	t.Helper()
	b, err := os.ReadFile("testdata/all-types.yaml")
	if err != nil {
		t.Fatal(err)
	}
	res, err := parser.ParseClashYAML(b)
	if err != nil || len(res.Failed) > 0 {
		t.Fatalf("all-types.yaml: %v %+v", err, res.Failed)
	}
	return res.Nodes
}

// allNodes is every sample: legacy links, new links and YAML of all types.
func allNodes(t testing.TB) []*model.Node {
	t.Helper()
	out := sampleNodes(t)
	for i, l := range extLinks(t) {
		n, err := parser.ParseLink(l)
		if err != nil {
			t.Fatalf("ext link %d (%s): %v", i, l, err)
		}
		out = append(out, n)
	}
	out = append(out, yamlNodes(t)...)
	seen := map[string]bool{}
	for i, n := range out {
		n.ID = int64(i + 1)
		seen[n.Type] = true
	}
	for _, typ := range model.SupportedTypes {
		if !seen[typ] {
			t.Fatalf("no sample node of type %s", typ)
		}
	}
	return out
}

func sampleNodes(t testing.TB) []*model.Node {
	t.Helper()
	var out []*model.Node
	for i, l := range sampleLinks() {
		n, err := parser.ParseLink(l)
		if err != nil {
			t.Fatalf("sample %d: %v", i, err)
		}
		n.ID = int64(i + 1)
		if r := parser.DetectRegion(n.Name); r != "" {
			n.Tags = append(n.Tags, r)
		}
		out = append(out, n)
	}
	return out
}

type cfg struct {
	Proxies []map[string]any `yaml:"proxies"`
	Groups  []struct {
		Name    string   `yaml:"name"`
		Type    string   `yaml:"type"`
		Proxies []string `yaml:"proxies"`
	} `yaml:"proxy-groups"`
	Rules []string `yaml:"rules"`
}

func gen(t *testing.T, tpl string, nodes []*model.Node) cfg {
	t.Helper()
	out, err := Clash(tpl, nodes)
	if err != nil {
		t.Fatal(err)
	}
	var c cfg
	if err := yaml.Unmarshal(out, &c); err != nil {
		t.Fatalf("generated YAML invalid: %v\n%s", err, out)
	}
	return c
}

func group(c cfg, name string) []string {
	for _, g := range c.Groups {
		if g.Name == name {
			return g.Proxies
		}
	}
	return nil
}

func TestPlaceholders(t *testing.T) {
	nodes := sampleNodes(t)
	tpl := `
mode: rule
proxies:
  - {name: stale, type: direct}
proxy-groups:
  - name: all
    type: select
    proxies: ["{{ALL}}", DIRECT]
  - name: hk
    type: select
    proxies: ["{{REGION:HK}}"]
  - name: hkjp
    type: select
    proxies: ["{{REGION:hk,JP}}"]
  - name: trojan
    type: select
    proxies: ["{{FILTER:(?i)trojan}}"]
  - name: empty
    type: url-test
    proxies: ["{{REGION:ZZ}}"]
  - name: refs-empty
    type: select
    proxies: [empty, hk]
  - name: used-empty
    type: select
    proxies: ["{{FILTER:^nomatch$}}"]
rules:
  - MATCH,used-empty
`
	c := gen(t, tpl, nodes)
	if len(c.Proxies) != len(nodes) {
		t.Fatalf("proxies: want %d got %d", len(nodes), len(c.Proxies))
	}
	for _, p := range c.Proxies {
		if p["name"] == "stale" {
			t.Fatal("template proxies should be replaced")
		}
	}
	if got := group(c, "all"); len(got) != len(nodes)+1 || got[len(got)-1] != "DIRECT" {
		t.Fatalf("all: %v", got)
	}
	if got := group(c, "hk"); len(got) != 2 {
		t.Fatalf("hk: %v", got)
	}
	if got := group(c, "hkjp"); len(got) != 5 {
		t.Fatalf("hkjp: %v", got)
	}
	if got := group(c, "trojan"); len(got) != 2 {
		t.Fatalf("trojan: %v", got)
	}
	if group(c, "empty") != nil {
		t.Fatal("empty unreferenced group should be pruned")
	}
	if got := group(c, "refs-empty"); len(got) != 1 || got[0] != "hk" {
		t.Fatalf("refs-empty should drop pruned ref: %v", got)
	}
	if got := group(c, "used-empty"); len(got) != 1 || got[0] != "DIRECT" {
		t.Fatalf("rule-referenced empty group should fall back to DIRECT: %v", got)
	}
}

func TestNoNodes(t *testing.T) {
	for _, b := range Builtins() {
		c := gen(t, b.Content, nil)
		if len(c.Proxies) != 0 {
			t.Fatal("expected no proxies")
		}
		for _, g := range c.Groups {
			if len(g.Proxies) == 0 {
				t.Fatalf("%s: group %s empty", b.Name, g.Name)
			}
		}
	}
}

func TestNameCollision(t *testing.T) {
	n := &model.Node{Name: "DIRECT", Type: "trojan", Server: "a.com", Port: 443, Params: map[string]any{"password": "p"}}
	n2 := &model.Node{Name: "g", Type: "trojan", Server: "b.com", Port: 443, Params: map[string]any{"password": "p"}}
	c := gen(t, "proxy-groups:\n  - {name: g, type: select, proxies: ['{{ALL}}']}\n", []*model.Node{n, n2})
	names := map[string]bool{}
	for _, p := range c.Proxies {
		names[p["name"].(string)] = true
	}
	if names["DIRECT"] || names["g"] || len(names) != 2 {
		t.Fatalf("collision not resolved: %v", names)
	}
}

func TestYAMLSafety(t *testing.T) {
	// Values that would be mis-typed or break naive string concatenation.
	n := &model.Node{Name: "a: b # c\n- d", Type: "trojan", Server: "a.com", Port: 443, Params: map[string]any{"password": "true", "sni": "123"}}
	n.Name = "a: b # c - 'd' \"e\""
	out, err := Clash("proxy-groups:\n  - {name: g, type: select, proxies: ['{{ALL}}']}\n", []*model.Node{n})
	if err != nil {
		t.Fatal(err)
	}
	var c cfg
	if err := yaml.Unmarshal(out, &c); err != nil {
		t.Fatal(err)
	}
	if c.Proxies[0]["name"] != n.Name || c.Proxies[0]["password"] != "true" || c.Proxies[0]["sni"] != "123" {
		t.Fatalf("type confusion: %#v\n%s", c.Proxies[0], out)
	}
}

func TestBadTemplates(t *testing.T) {
	for _, tpl := range []string{"- a\n- b\n", "a: [", "proxy-groups:\n  - {name: g, type: select, proxies: ['{{NOPE}}']}\n", "proxy-groups:\n  - {name: g, type: select, proxies: ['{{FILTER:(}}']}\n"} {
		if _, err := Clash(tpl, nil); err == nil {
			t.Errorf("expected error for %q", tpl)
		}
	}
}

func TestValidateTemplate(t *testing.T) {
	for _, b := range Builtins() {
		v := ValidateTemplate(b.Content)
		if !v.Valid || len(v.Issues) != 0 {
			t.Fatalf("builtin %s invalid: %+v", b.Name, v.Issues)
		}
	}
	v := ValidateTemplate("mode: rule\nproxy-groups:\n  - name: a\n    type: select\n    proxies:\n      - b\n  bad indent: x\n")
	if v.Valid || v.Issues[0].Line == 0 {
		t.Fatalf("expected syntax error with line: %+v", v)
	}
	v = ValidateTemplate("proxy-groups:\n  - name: a\n    type: nope\n    proxies: ['{{ALL}}']\n  - name: a\n    type: select\n    proxies: ['{{FILTER:[}}']\nrules:\n  - MATCH,missing\n")
	var errs, warns int
	for _, is := range v.Issues {
		if is.Severity == "error" {
			errs++
		} else {
			warns++
		}
		if is.Line == 0 {
			t.Fatalf("issue without line: %+v", is)
		}
	}
	if v.Valid || errs != 3 || warns != 1 {
		t.Fatalf("got %d errors %d warnings: %+v", errs, warns, v.Issues)
	}
	if ValidateTemplate("").Valid || ValidateTemplate(strings.Repeat("a", MaxTemplateSize+1)).Valid {
		t.Fatal("empty/oversized should be invalid")
	}
}

func TestBase64(t *testing.T) {
	nodes := allNodes(t)
	dec, err := base64.StdEncoding.DecodeString(string(Base64(nodes)))
	if err != nil {
		t.Fatal(err)
	}
	want := 0
	for _, n := range nodes {
		if !parser.InBase64(n.Type) {
			continue
		}
		if _, err := parser.Encode(n); err == nil {
			want++
		}
	}
	res := parser.ParseText(string(dec))
	if len(res.Failed) != 0 || len(res.Nodes) != want {
		t.Fatalf("base64 round trip: %d nodes (want %d), failed %+v", len(res.Nodes), want, res.Failed)
	}
	types := map[string]bool{}
	for _, n := range res.Nodes {
		types[n.Type] = true
	}
	for _, typ := range []string{"anytls", "ssr", "hysteria", "wireguard", "socks5", "http", "mieru", "sudoku", "trusttunnel"} {
		if !types[typ] {
			t.Errorf("base64 output lacks %s", typ)
		}
	}
	for _, typ := range []string{"snell", "ssh", "openvpn", "masque", "tailscale", "zerotier", "easytier", "shadowquic", "gost-relay"} {
		if types[typ] {
			t.Errorf("base64 output should skip %s", typ)
		}
	}
}

// TestAllTypesYAMLPassThrough checks that every field of the YAML fixture
// survives import + generation unchanged (generic pass-through).
func TestAllTypesYAMLPassThrough(t *testing.T) {
	b, err := os.ReadFile("testdata/all-types.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var src struct {
		Proxies []map[string]any `yaml:"proxies"`
	}
	if err := yaml.Unmarshal(b, &src); err != nil {
		t.Fatal(err)
	}
	c := gen(t, "proxy-groups:\n  - {name: g, type: select, proxies: ['{{ALL}}']}\n", yamlNodes(t))
	if len(c.Proxies) != len(src.Proxies) {
		t.Fatalf("want %d proxies, got %d", len(src.Proxies), len(c.Proxies))
	}
	for i := range src.Proxies {
		want, got := parser.NormalizeMap(src.Proxies[i]), parser.NormalizeMap(c.Proxies[i])
		// The only allowed addition: wss vmess/vless without servername gets the ws Host as SNI.
		if _, had := want["servername"]; !had && got["network"] == "ws" && got["tls"] == true {
			if want["type"] == "vmess" || want["type"] == "vless" {
				if h, _ := got["ws-opts"].(map[string]any)["headers"].(map[string]any)["Host"].(string); h != "" && got["servername"] == h {
					delete(got, "servername")
				}
			}
		}
		if !reflect.DeepEqual(want, got) {
			t.Errorf("proxy %d (%v) changed:\nwant %v\ngot  %v", i, want["name"], want, got)
		}
	}
}

func TestNodeYAML(t *testing.T) {
	for _, n := range allNodes(t) {
		y, err := NodeYAML(n)
		if err != nil {
			t.Fatal(err)
		}
		back, err := parser.ParseNodeYAML(string(y))
		if err != nil {
			t.Fatalf("%s: re-parse: %v\n%s", n.Name, err, y)
		}
		if back.Name != n.Name || back.Type != n.Type || back.Server != n.Server || back.Port != n.Port || !reflect.DeepEqual(back.Params, parser.NormalizeMap(n.Params)) {
			t.Fatalf("%s: YAML round trip mismatch\n%+v\n%+v", n.Name, n, back)
		}
	}
}

func TestDetectFormat(t *testing.T) {
	cases := []struct {
		target, flag, ua string
		want             Format
		ok               bool
	}{
		{"", "", "clash-verge/v1.7.7", FormatClash, true},
		{"", "", "mihomo/1.19", FormatClash, true},
		{"", "", "Stash/2.4 Clash/1.9", FormatClash, true},
		{"", "", "Shadowrocket/2070", FormatBase64, true},
		{"", "", "v2rayN/6.0", FormatBase64, true},
		{"", "", "SFA/1.9 (sing-box 1.9)", FormatBase64, true},
		{"singbox", "", "", "", false},
		{"", "", "Mozilla/5.0", FormatClash, true},
		{"", "v2ray", "clash", FormatBase64, true},
		{"base64", "", "clash", FormatBase64, true},
		{"clash", "", "Shadowrocket", FormatClash, true},
		{"evil", "", "", "", false},
	}
	for _, c := range cases {
		got, ok := DetectFormat(c.target, c.flag, c.ua)
		if got != c.want || ok != c.ok {
			t.Errorf("%+v: got %s %v", c, got, ok)
		}
	}
}

func TestSelectFormatPriority(t *testing.T) {
	cases := []struct {
		target, flag, def, ua string
		want                  Format
	}{
		// default_format applies when neither target nor flag is given,
		// and wins over the User-Agent.
		{"", "", "base64", "clash-verge/v2", FormatBase64},
		{"", "", "clash", "Shadowrocket/2070", FormatClash},
		{"", "", "base64", "", FormatBase64},
		{"", "", "clash", "SFA/1.9", FormatClash},
		// auto / unset fall through to the User-Agent.
		{"", "", "auto", "Shadowrocket/2070", FormatBase64},
		{"", "", "auto", "clash-verge/v2", FormatClash},
		{"", "", "", "v2rayN/6", FormatBase64},
		{"", "", "auto", "curl/8", FormatClash},
		// ?target= beats everything.
		{"clash", "v2ray", "base64", "Shadowrocket", FormatClash},
		{"base64", "clash", "clash", "clash-verge", FormatBase64},
		{"CLASH", "", "base64", "", FormatClash},
		// ?flag= beats the default.
		{"", "clash", "base64", "Shadowrocket", FormatClash},
		{"", "shadowrocket", "clash", "clash", FormatBase64},
	}
	for _, c := range cases {
		got, ok := SelectFormat(c.target, c.flag, c.def, c.ua)
		if !ok || got != c.want {
			t.Errorf("%+v: got %s %v", c, got, ok)
		}
	}
	if _, ok := SelectFormat("evil", "", "base64", ""); ok {
		t.Fatal("unknown target must be rejected even with a default")
	}
	if f, ok := ParseTarget(""); !ok || f != "" {
		t.Fatal("empty target")
	}
}

func TestExpiredClash(t *testing.T) {
	var c cfg
	if err := yaml.Unmarshal(ExpiredClash("x"), &c); err != nil {
		t.Fatal(err)
	}
	if len(c.Proxies) != 0 || len(c.Groups) != 1 || len(c.Rules) != 1 {
		t.Fatalf("bad expired config: %+v", c)
	}
}

// TestMihomoValidate runs `mihomo -t` on every builtin template rendered with
// at least one node of every supported type (allNodes fails otherwise).
// Set MIHOMO_BIN to enable.
func TestMihomoValidate(t *testing.T) {
	bin := os.Getenv("MIHOMO_BIN")
	if bin == "" {
		t.Skip("MIHOMO_BIN not set")
	}
	nodes := allNodes(t)
	outDir := os.Getenv("MIHOMO_OUT")
	if outDir == "" {
		outDir = t.TempDir()
	}
	cases := map[string][]byte{"expired": ExpiredClash("x")}
	for _, b := range Builtins() {
		out, err := Clash(b.Content, nodes)
		if err != nil {
			t.Fatal(err)
		}
		cases[b.Key] = out
		out0, _ := Clash(b.Content, nil)
		cases[b.Key+"-empty"] = out0
	}
	for key, out := range cases {
		dir := filepath.Join(outDir, key)
		_ = os.MkdirAll(dir, 0o755)
		f := filepath.Join(dir, "config.yaml")
		if err := os.WriteFile(f, out, 0o600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(bin, "-t", "-d", dir, "-f", f)
		res, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(res), "test is successful") {
			t.Errorf("mihomo rejected %s: %v\n%s", key, err, res)
		} else {
			var c cfg
			_ = yaml.Unmarshal(out, &c)
			types := map[string]bool{}
			for _, p := range c.Proxies {
				types[fmt.Sprint(p["type"])] = true
			}
			fmt.Printf("mihomo -t %s: OK (%d proxies, %d types)\n", key, len(c.Proxies), len(types))
		}
	}
}

func BenchmarkClash500(b *testing.B) {
	base := sampleNodes(b)
	var nodes []*model.Node
	for i := 0; i < 500; i++ {
		n := *base[i%len(base)]
		n.Name = fmt.Sprintf("%s %d", n.Name, i)
		nodes = append(nodes, &n)
	}
	tpl := Builtins()[0].Content
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Clash(tpl, nodes); err != nil {
			b.Fatal(err)
		}
	}
}

func TestEmojiNotEscaped(t *testing.T) {
	n := &model.Node{Name: "🇭🇰 香港 🚀", Type: "trojan", Server: "a.com", Port: 443, Params: map[string]any{"password": "p"}}
	out, err := Clash("proxy-groups:\n  - {name: 🚀 选择, type: select, proxies: ['{{ALL}}']}\n", []*model.Node{n})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), `\U`) || !strings.Contains(string(out), "🇭🇰 香港 🚀") {
		t.Fatalf("emoji escaped:\n%s", out)
	}
	var c cfg
	if err := yaml.Unmarshal(out, &c); err != nil || c.Proxies[0]["name"] != n.Name {
		t.Fatalf("round trip: %v", err)
	}
}
