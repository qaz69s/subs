package parser

import (
	"encoding/base64"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/clash-sub/clash-sub/internal/model"
)

func vmessLink(t *testing.T, m map[string]any) string {
	t.Helper()
	b, _ := json.Marshal(m)
	return "vmess://" + base64.StdEncoding.EncodeToString(b)
}

func mustParse(t *testing.T, link string) *model.Node {
	t.Helper()
	n, err := ParseLink(link)
	if err != nil {
		t.Fatalf("ParseLink(%q) error: %v", link, err)
	}
	return n
}

func get(t *testing.T, m map[string]any, path ...string) any {
	t.Helper()
	var cur any = m
	for _, p := range path {
		mm, ok := cur.(map[string]any)
		if !ok {
			t.Fatalf("path %v: %T is not a map", path, cur)
		}
		cur = mm[p]
	}
	return cur
}

func TestVmessJSON(t *testing.T) {
	link := vmessLink(t, map[string]any{
		"v": "2", "ps": "🇭🇰 香港 01", "add": "hk.example.com", "port": "443", "id": "b831381d-6324-4d53-ad4f-8cda48b30811",
		"aid": "0", "scy": "auto", "net": "ws", "type": "none", "host": "cdn.example.com", "path": "/ray", "tls": "tls", "sni": "hk.example.com", "fp": "chrome",
	})
	n := mustParse(t, link)
	if n.Type != "vmess" || n.Server != "hk.example.com" || n.Port != 443 || n.Name != "🇭🇰 香港 01" {
		t.Fatalf("bad basic fields: %+v", n)
	}
	p := n.Params
	if p["uuid"] != "b831381d-6324-4d53-ad4f-8cda48b30811" || p["alterId"] != 0 || p["cipher"] != "auto" || p["tls"] != true {
		t.Fatalf("bad params: %v", p)
	}
	if p["network"] != "ws" || get(t, p, "ws-opts", "path") != "/ray" || get(t, p, "ws-opts", "headers", "Host") != "cdn.example.com" {
		t.Fatalf("bad ws opts: %v", p)
	}
	if p["servername"] != "hk.example.com" || p["client-fingerprint"] != "chrome" {
		t.Fatalf("bad tls opts: %v", p)
	}
	if n.Raw != link {
		t.Fatal("raw not preserved")
	}
}

func TestVmessNumericPortAndGRPC(t *testing.T) {
	n := mustParse(t, vmessLink(t, map[string]any{"ps": "g", "add": "1.2.3.4", "port": 8443, "id": "u", "aid": 0, "net": "grpc", "path": "svc", "tls": ""}))
	if n.Port != 8443 || n.Params["network"] != "grpc" || get(t, n.Params, "grpc-opts", "grpc-service-name") != "svc" {
		t.Fatalf("bad: %+v", n)
	}
	if _, ok := n.Params["tls"]; ok {
		t.Fatal("tls should be absent")
	}
}

func TestVmessHTTPHeader(t *testing.T) {
	n := mustParse(t, vmessLink(t, map[string]any{"ps": "h", "add": "a.com", "port": "80", "id": "u", "net": "tcp", "type": "http", "host": "x.com", "path": "/p"}))
	if n.Params["network"] != "http" || !reflect.DeepEqual(get(t, n.Params, "http-opts", "path"), []any{"/p"}) {
		t.Fatalf("bad: %v", n.Params)
	}
}

func TestVmessURIFormat(t *testing.T) {
	n := mustParse(t, "vmess://uuid-1@example.com:443?type=ws&security=tls&path=%2Fws&host=h.com&sni=s.com#URI%20Node")
	if n.Name != "URI Node" || n.Params["network"] != "ws" || n.Params["servername"] != "s.com" || n.Params["tls"] != true {
		t.Fatalf("bad: %+v", n)
	}
}

func TestVlessReality(t *testing.T) {
	n := mustParse(t, "vless://b831381d-6324-4d53-ad4f-8cda48b30811@1.2.3.4:443?encryption=none&flow=xtls-rprx-vision&security=reality&sni=www.microsoft.com&fp=chrome&pbk=Z84J2IelR9ch3k8VtlVhhs5ycBUlXA7wHBWcBrjqnAw&sid=6ba85179e30d4fc2&type=tcp#🇯🇵%20Tokyo%20Reality")
	if n.Type != "vless" || n.Name != "🇯🇵 Tokyo Reality" {
		t.Fatalf("bad: %+v", n)
	}
	p := n.Params
	if p["tls"] != true || p["flow"] != "xtls-rprx-vision" || p["servername"] != "www.microsoft.com" || p["network"] != "tcp" {
		t.Fatalf("bad params: %v", p)
	}
	if get(t, p, "reality-opts", "public-key") != "Z84J2IelR9ch3k8VtlVhhs5ycBUlXA7wHBWcBrjqnAw" || get(t, p, "reality-opts", "short-id") != "6ba85179e30d4fc2" {
		t.Fatalf("bad reality: %v", p)
	}
}

func TestVlessWSTLS(t *testing.T) {
	n := mustParse(t, "vless://id@[2001:db8::1]:8443?security=tls&type=ws&path=%2Fv&host=cdn.com&allowInsecure=1&alpn=h2,http/1.1#v6")
	if n.Server != "2001:db8::1" || n.Port != 8443 || n.Params["skip-cert-verify"] != true {
		t.Fatalf("bad: %+v", n)
	}
	if !reflect.DeepEqual(n.Params["alpn"], []any{"h2", "http/1.1"}) {
		t.Fatalf("alpn: %v", n.Params["alpn"])
	}
}

func TestVlessRealityMissingPbk(t *testing.T) {
	_, err := ParseLink("vless://id@1.2.3.4:443?security=reality&sni=a.com#x")
	assertCode(t, err, "missing_reality_pbk")
}

func TestTrojan(t *testing.T) {
	n := mustParse(t, "trojan://p%40ss@t.example.com:443?sni=sni.example.com&type=ws&path=%2Ftj&host=h.example.com&allowInsecure=1#Trojan%20WS")
	if n.Type != "trojan" || n.Params["password"] != "p@ss" || n.Params["sni"] != "sni.example.com" || n.Params["network"] != "ws" || n.Params["skip-cert-verify"] != true {
		t.Fatalf("bad: %+v", n.Params)
	}
	n = mustParse(t, "trojan://pw@t.example.com:443")
	if _, ok := n.Params["network"]; ok {
		t.Fatal("tcp trojan should not set network")
	}
	if n.Name != "trojan-t.example.com:443" {
		t.Fatalf("default name: %q", n.Name)
	}
}

func TestSSSIP002(t *testing.T) {
	ui := base64.RawURLEncoding.EncodeToString([]byte("aes-256-gcm:pa:ss"))
	n := mustParse(t, "ss://"+ui+"@ss.example.com:8388#SS%20Node")
	if n.Params["cipher"] != "aes-256-gcm" || n.Params["password"] != "pa:ss" || n.Port != 8388 || n.Name != "SS Node" {
		t.Fatalf("bad: %+v", n)
	}
}

func TestSS2022Plain(t *testing.T) {
	n := mustParse(t, "ss://2022-blake3-aes-256-gcm:YctPZ6U7xPPcU%2Bgp3u%2B0tx%2FtRizJN9K8y%2BuKlW2qjlI%3D@1.2.3.4:8888#2022")
	if n.Params["cipher"] != "2022-blake3-aes-256-gcm" || n.Params["password"] != "YctPZ6U7xPPcU+gp3u+0tx/tRizJN9K8y+uKlW2qjlI=" {
		t.Fatalf("bad: %v", n.Params)
	}
}

func TestSSLegacy(t *testing.T) {
	b := base64.StdEncoding.EncodeToString([]byte("chacha20-ietf-poly1305:secret@10.0.0.1:443"))
	n := mustParse(t, "ss://"+b+"#Legacy")
	if n.Server != "10.0.0.1" || n.Params["password"] != "secret" || n.Params["cipher"] != "chacha20-ietf-poly1305" {
		t.Fatalf("bad: %+v", n)
	}
}

func TestSSPlugins(t *testing.T) {
	ui := base64.RawURLEncoding.EncodeToString([]byte("aes-128-gcm:pw"))
	n := mustParse(t, "ss://"+ui+"@a.com:80/?plugin=obfs-local%3Bobfs%3Dhttp%3Bobfs-host%3Dwww.bing.com#obfs")
	if n.Params["plugin"] != "obfs" || get(t, n.Params, "plugin-opts", "mode") != "http" || get(t, n.Params, "plugin-opts", "host") != "www.bing.com" {
		t.Fatalf("bad obfs: %v", n.Params)
	}
	n = mustParse(t, "ss://"+ui+"@a.com:443/?plugin=v2ray-plugin%3Bmode%3Dwebsocket%3Btls%3Bhost%3Da.com%3Bpath%3D%2Fws#v2")
	if n.Params["plugin"] != "v2ray-plugin" || get(t, n.Params, "plugin-opts", "tls") != true {
		t.Fatalf("bad v2ray: %v", n.Params)
	}
	_, err := ParseLink("ss://" + ui + "@a.com:443/?plugin=kcptun#x")
	assertCode(t, err, "unsupported_plugin")
}

func TestHysteria2(t *testing.T) {
	n := mustParse(t, "hysteria2://letmein@hy.example.com:443/?sni=hy.example.com&insecure=1&obfs=salamander&obfs-password=gawrgura#Hy2")
	p := n.Params
	if n.Type != "hysteria2" || p["password"] != "letmein" || p["obfs"] != "salamander" || p["obfs-password"] != "gawrgura" || p["skip-cert-verify"] != true {
		t.Fatalf("bad: %v", p)
	}
	n = mustParse(t, "hy2://user:pass@hy.example.com:443,20000-30000?sni=a.com#multi")
	if n.Port != 443 || n.Params["ports"] != "443,20000-30000" || n.Params["password"] != "user:pass" {
		t.Fatalf("bad multi: %+v", n)
	}
	n = mustParse(t, "hy2://pw@hy.example.com:443?mport=1000-2000#mport")
	if n.Params["ports"] != "1000-2000" {
		t.Fatalf("mport: %v", n.Params)
	}
	_, err := ParseLink("hy2://pw@hy.example.com:443?obfs=salamander#x")
	assertCode(t, err, "missing_obfs_password")
}

func TestTUIC(t *testing.T) {
	n := mustParse(t, "tuic://b831381d-6324-4d53-ad4f-8cda48b30811:pw@tuic.example.com:443?congestion_control=bbr&udp_relay_mode=native&alpn=h3&sni=tuic.example.com&allow_insecure=1#TUIC")
	p := n.Params
	if p["uuid"] != "b831381d-6324-4d53-ad4f-8cda48b30811" || p["password"] != "pw" || p["congestion-controller"] != "bbr" || p["udp-relay-mode"] != "native" || p["skip-cert-verify"] != true {
		t.Fatalf("bad: %v", p)
	}
	n = mustParse(t, "tuic://tokenvalue@tuic.example.com:443#v4")
	if n.Params["token"] != "tokenvalue" {
		t.Fatalf("v4: %v", n.Params)
	}
	_, err := ParseLink("tuic://u:p@a.com:443?congestion_control=foo")
	assertCode(t, err, "bad_congestion")
}

func assertCode(t *testing.T, err error, code string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error %s, got nil", code)
	}
	pe, ok := err.(*Error)
	if !ok {
		t.Fatalf("expected *Error, got %T %v", err, err)
	}
	if pe.Code != code {
		t.Fatalf("expected code %s, got %s (%s)", code, pe.Code, pe.Reason)
	}
	if pe.Reason == "" {
		t.Fatal("empty reason")
	}
}

func TestMalformed(t *testing.T) {
	cases := map[string]string{
		"":                        "empty",
		"hello world":             "no_scheme",
		"ftp://example.com":       "unsupported_scheme",
		"vmess://!!!notbase64!!!": "bad_base64",
		"vmess://" + base64.StdEncoding.EncodeToString([]byte("{not json")):   "bad_json",
		"vless://id@host.com?security=tls":                                    "missing_port",
		"vless://id@host.com:99999":                                           "bad_port",
		"vless://@host.com:443":                                               "missing_uuid",
		"vless://id@host.com:443?type=kcp":                                    "unsupported_network",
		"vless://id@host.com:443?security=foo":                                "bad_security",
		"vless://id@host.com:443?flow=bad":                                    "bad_flow",
		"trojan://@host.com:443":                                              "missing_password",
		"ss://bm90LWJhc2U2NA@host.com:443":                                    "bad_userinfo",
		"ss://" + base64.StdEncoding.EncodeToString([]byte("rc5:pw@a.com:1")): "bad_cipher",
		"ss://YWVzLTI1Ni1nY206cHc@host.com:abc":                               "bad_port",
		"hysteria2://pw@host.com:443?obfs=xor":                                "bad_obfs",
		"hysteria2://@host.com:443":                                           "missing_password",
		"tuic://@host.com:443":                                                "missing_uuid",
		"vless://id@ho st.com:443":                                            "bad_url",
		"vless://id@host$.com:443":                                            "bad_server",
		"vless://id@:443":                                                     "missing_server",
		"vmess://" + base64.StdEncoding.EncodeToString([]byte(`{"add":"a.com","port":"x","id":"u"}`)):               "bad_port",
		"vmess://" + base64.StdEncoding.EncodeToString([]byte(`{"add":"","port":"1","id":"u"}`)):                    "missing_server",
		"vmess://" + base64.StdEncoding.EncodeToString([]byte(`{"add":"a.com","port":"1","id":"u","scy":"rot13"}`)): "bad_cipher",
		"vless://" + strings.Repeat("a", MaxLineLen) + "@a.com:1":                                                   "too_long",
		"vless://id@a.com:1?x=\xff": "invalid_utf8",
	}
	for in, code := range cases {
		_, err := ParseLink(in)
		if err == nil {
			t.Errorf("%q: expected %s", in, code)
			continue
		}
		pe, _ := err.(*Error)
		if pe == nil || pe.Code != code {
			t.Errorf("%q: expected code %s, got %v", truncate(in, 60), code, err)
		}
	}
}

func TestParseTextLineNumbers(t *testing.T) {
	text := strings.Join([]string{
		"# comment",
		"trojan://pw@a.com:443#ok1",
		"",
		"garbage line",
		"vless://id@b.com:443?security=reality#bad",
		"hy2://pw@c.com:443#ok2",
	}, "\r\n")
	res := ParseText(text)
	if len(res.Nodes) != 2 {
		t.Fatalf("want 2 nodes, got %d", len(res.Nodes))
	}
	if len(res.Failed) != 2 || res.Failed[0].Line != 4 || res.Failed[1].Line != 5 {
		t.Fatalf("bad failures: %+v", res.Failed)
	}
	if res.Failed[0].Code != "no_scheme" || res.Failed[1].Code != "missing_reality_pbk" {
		t.Fatalf("bad codes: %+v", res.Failed)
	}
}

func TestRoundTrip(t *testing.T) {
	links := []string{
		vmessLink(t, map[string]any{"ps": "vm", "add": "a.com", "port": "443", "id": "u1", "aid": "0", "scy": "auto", "net": "ws", "host": "h.com", "path": "/p", "tls": "tls", "sni": "a.com"}),
		"vless://id@1.2.3.4:443?encryption=none&flow=xtls-rprx-vision&security=reality&sni=www.microsoft.com&fp=chrome&pbk=PBK&sid=ab&type=tcp#R",
		"vless://id@a.com:443?security=tls&type=grpc&serviceName=svc&sni=a.com#G",
		"trojan://pw@a.com:443?sni=a.com&type=ws&path=%2Fx#T",
		"ss://" + base64.RawURLEncoding.EncodeToString([]byte("aes-128-gcm:pw")) + "@a.com:80/?plugin=obfs-local%3Bobfs%3Dtls%3Bobfs-host%3Db.com#S",
		"ss://2022-blake3-aes-256-gcm:YctPZ6U7xPPcU%2Bgp3u%2B0tx%2FtRizJN9K8y%2BuKlW2qjlI%3D@1.2.3.4:8888#S2",
		"hysteria2://pw@a.com:443?sni=a.com&obfs=salamander&obfs-password=x&mport=1000-2000#H",
		"tuic://u:p@a.com:443?congestion_control=bbr&alpn=h3&sni=a.com#U",
	}
	for _, l := range links {
		n1 := mustParse(t, l)
		enc, err := Encode(n1)
		if err != nil {
			t.Fatalf("encode %s: %v", l, err)
		}
		n2 := mustParse(t, enc)
		if n1.Name != n2.Name || n1.Server != n2.Server || n1.Port != n2.Port || n1.Type != n2.Type {
			t.Fatalf("round trip basic mismatch:\n%+v\n%+v", n1, n2)
		}
		if !reflect.DeepEqual(n1.Params, n2.Params) {
			t.Fatalf("round trip params mismatch for %s:\n%v\n%v\nenc=%s", l, n1.Params, n2.Params, enc)
		}
	}
}

func TestParseClashYAML(t *testing.T) {
	y := `
proxies:
  - {name: a, type: ss, server: 1.1.1.1, port: 443, cipher: aes-128-gcm, password: pw}
  - name: b
    type: vless
    server: b.com
    port: 443
    uuid: id
    tls: true
    reality-opts: {public-key: k}
  - {name: c, type: nope, server: c.com, port: 51820}
  - {name: d, type: trojan, server: d.com, port: "x", password: p}
`
	res, err := ParseClashYAML([]byte(y))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Nodes) != 2 || len(res.Failed) != 2 {
		t.Fatalf("got %d nodes %d failed: %+v", len(res.Nodes), len(res.Failed), res.Failed)
	}
	if res.Failed[0].Code != "unsupported_type" || res.Failed[0].Line != 11 {
		t.Fatalf("bad failure: %+v", res.Failed[0])
	}
	if res.Nodes[0].Params["cipher"] != "aes-128-gcm" || res.Nodes[1].Port != 443 {
		t.Fatalf("bad nodes")
	}
}

func TestParseSubscriptionFormats(t *testing.T) {
	plain := "trojan://pw@a.com:443#a\nhy2://pw@b.com:443#b\n"
	b64 := base64.StdEncoding.EncodeToString([]byte(plain))
	for _, tc := range []struct {
		in, kind string
	}{{b64, "base64"}, {plain, "plain"}, {"proxies:\n  - {name: a, type: trojan, server: a.com, port: 443, password: p}\n", "clash"}} {
		res, kind, err := ParseSubscription([]byte(tc.in))
		if err != nil || kind != tc.kind || len(res.Nodes) == 0 {
			t.Fatalf("%s: kind=%s err=%v nodes=%d", tc.kind, kind, err, len(res.Nodes))
		}
	}
	if _, _, err := ParseSubscription([]byte("<html>nope</html>")); err == nil {
		t.Fatal("expected error for html")
	}
	if _, _, err := ParseSubscription([]byte("   ")); err == nil {
		t.Fatal("expected error for empty")
	}
}

func TestDetectRegion(t *testing.T) {
	cases := map[string]string{
		"🇭🇰 香港 01": "HK", "HK01 IPLC": "HK", "Japan Tokyo": "JP", "美国 洛杉矶": "US", "SG-2": "SG",
		"台湾": "TW", "Unknown node": "", "PUSH": "",
	}
	for in, want := range cases {
		if got := DetectRegion(in); got != want {
			t.Errorf("DetectRegion(%q)=%q want %q", in, got, want)
		}
	}
}

func FuzzParseLink(f *testing.F) {
	for _, s := range []string{"vmess://e30=", "vless://a@b:1", "ss://YTpi@c:1", "hy2://a@b:1,2-3", "tuic://a:b@c:1", "trojan://a@b:1",
		"anytls://p@h", "ssr://YTox Om9yaWdpbjpub25lOnBsYWluOmNB", "hysteria://h:1,2-3?upmbps=1&downmbps=2", "wg://h:1?pk=a&peer_pk=b&address=10.0.0.1&jc=1",
		"wireguard://k@h:1?publickey=p&address=fd00::1&reserved=1,2,3", "socks://dTpw@h:1", "https://u:p@h:1", "snell://k@h:1?version=4&obfs=http",
		"mierus://u:p@h?port=1-2&protocol=UDP", "ssh://u@h", "sudoku://eyJoIjoiaCIsInAiOjEsImsiOiJrIn0", "tt://?AQFoAgNoOjE"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		n, err := ParseLink(s)
		if err == nil {
			if _, err := Encode(n); err != nil {
				t.Fatalf("encode failed: %v", err)
			}
		}
	})
}

func TestSS2022KeyLength(t *testing.T) {
	_, err := ParseLink("ss://2022-blake3-aes-128-gcm:YctPZ6U7xPPcU%2Bgp3u%2B0tx%2FtRizJN9K8y%2BuKlW2qjlI%3D@1.2.3.4:8888#bad")
	assertCode(t, err, "bad_key")
	mustParse(t, "ss://2022-blake3-aes-128-gcm:AAECAwQFBgcICQoLDA0ODw%3D%3D@1.2.3.4:8888#ok")
}
