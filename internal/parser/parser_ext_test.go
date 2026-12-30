package parser

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/clash-sub/clash-sub/internal/model"
)

const (
	tPriv = "lRmvHBx2rLor4ChE1pSkAWJ7qFUNHN5iULOLtPpKVVA="
	tPub  = "d8Hjx75S+/2uWitTUxkVUPXraNYLTHmtbJ8xD6dJqmo="
	tCert = `-----BEGIN CERTIFICATE-----
MIIBazCCARGgAwIBAgIBATAKBggqhkjOPQQDAjAcMRowGAYDVQQDExFjbGFzaC1z
dWIgdGVzdCBDQTAgFw0yMzExMTQyMjEzMjBaGA8yMDk5MTIwMzE2NTMyMFowHDEa
MBgGA1UEAxMRY2xhc2gtc3ViIHRlc3QgQ0EwWTATBgcqhkjOPQIBBggqhkjOPQMB
BwNCAAQZu64eht9KrEHJJLzpuabaW1ym3GNjv5igZq1ijvG5/bS47z5U5pNwHw9J
B2pCvSNLYflyvHAVSUqcHSBryCWWo0IwQDAOBgNVHQ8BAf8EBAMCAgQwDwYDVR0T
AQH/BAUwAwEB/zAdBgNVHQ4EFgQU6bz9CTQRvk4GS0bSQTWiZxCbVHYwCgYIKoZI
zj0EAwIDSAAwRQIgSg4oHfQ0psZggOlpGwCyxIkztTMKYkltvQ24spJR+QUCIQDF
BoyqVHrxcNAAB1zWJGOYQje6ZkqWfbv9H7GHwZiGcw==
-----END CERTIFICATE-----
`
)

var b64u = base64.RawURLEncoding.EncodeToString

func expectCode(t *testing.T, link, code string) {
	t.Helper()
	_, err := ParseLink(link)
	var pe *Error
	if !errors.As(err, &pe) || pe.Code != code {
		t.Errorf("%q: expected code %s, got %v", truncate(link, 80), code, err)
	}
}

func roundTrip(t *testing.T, n1 *model.Node) {
	t.Helper()
	enc, err := Encode(n1)
	if err != nil {
		t.Fatalf("encode %s: %v", n1.Name, err)
	}
	n2 := mustParse(t, enc)
	if n1.Name != n2.Name || n1.Server != n2.Server || n1.Port != n2.Port || n1.Type != n2.Type {
		t.Fatalf("round trip basic mismatch:\n%+v\n%+v\nenc=%s", n1, n2, enc)
	}
	if !reflect.DeepEqual(n1.Params, n2.Params) {
		t.Fatalf("round trip params mismatch:\n%v\n%v\nenc=%s", n1.Params, n2.Params, enc)
	}
}

func TestAnyTLS(t *testing.T) {
	n := mustParse(t, "anytls://letmein@example.com/?sni=real.example.com#my%20tag%20with%20spaces")
	if n.Type != "anytls" || n.Port != 443 || n.Params["password"] != "letmein" || n.Params["sni"] != "real.example.com" || n.Name != "my tag with spaces" {
		t.Fatalf("bad: %+v", n)
	}
	n = mustParse(t, "anytls://0fdf77d7-d4ba-455e-9ed9-a98dd6d5489a@[2409:8a71:6a00:1953::615]:8964/?insecure=1")
	if n.Server != "2409:8a71:6a00:1953::615" || n.Port != 8964 || n.Params["skip-cert-verify"] != true {
		t.Fatalf("bad v6: %+v", n)
	}
	roundTrip(t, mustParse(t, "anytls://p%40ss@a.com:8443/?sni=b.com&insecure=1&fp=chrome&alpn=h2,http/1.1#A"))
	expectCode(t, "anytls://a.com:443", "missing_password")
	expectCode(t, "anytls://pw@a.com:x", "bad_url")
}

func ssrLink(main string, q string) string {
	if q != "" {
		main += "/?" + q
	}
	return "ssr://" + b64u([]byte(main))
}

func TestSSR(t *testing.T) {
	link := ssrLink("1.2.3.4:8388:auth_aes128_md5:aes-256-cfb:tls1.2_ticket_auth:"+b64u([]byte("pw")), "obfsparam="+b64u([]byte("bing.com"))+"&protoparam="+b64u([]byte("32:abc"))+"&remarks="+b64u([]byte("🇯🇵 日本"))+"&group="+b64u([]byte("g")))
	n := mustParse(t, link)
	p := n.Params
	if n.Type != "ssr" || n.Server != "1.2.3.4" || n.Port != 8388 || n.Name != "🇯🇵 日本" {
		t.Fatalf("bad: %+v", n)
	}
	if p["cipher"] != "aes-256-cfb" || p["protocol"] != "auth_aes128_md5" || p["obfs"] != "tls1.2_ticket_auth" || p["password"] != "pw" || p["obfs-param"] != "bing.com" || p["protocol-param"] != "32:abc" {
		t.Fatalf("bad params: %v", p)
	}
	// IPv6 host, std alphabet with padding, no query.
	n = mustParse(t, "ssr://"+base64.StdEncoding.EncodeToString([]byte("2001:db8::1:443:origin:none:plain:"+b64u([]byte("x")))))
	if n.Server != "2001:db8::1" || n.Port != 443 || n.Params["cipher"] != "none" {
		t.Fatalf("bad v6: %+v", n)
	}
	roundTrip(t, mustParse(t, link))
	expectCode(t, "ssr://!!!", "bad_base64")
	expectCode(t, ssrLink("a.com:443:origin:none", ""), "bad_format")
	expectCode(t, ssrLink("a.com:x:origin:none:plain:"+b64u([]byte("p")), ""), "bad_port")
	expectCode(t, ssrLink("a.com:443:origin:aes-256-gcm:plain:"+b64u([]byte("p")), ""), "bad_cipher")
	expectCode(t, ssrLink("a.com:443:origin:none:nope:"+b64u([]byte("p")), ""), "bad_obfs")
	expectCode(t, ssrLink("a.com:443:nope:none:plain:"+b64u([]byte("p")), ""), "bad_protocol")
	expectCode(t, ssrLink("a.com:443:origin:none:plain:", ""), "missing_password")
}

func TestHysteriaV1(t *testing.T) {
	n := mustParse(t, "hysteria://host.com:443?protocol=faketcp&auth=123456&peer=sni.domain&insecure=1&upmbps=100&downmbps=200&alpn=hysteria&obfs=xplus&obfsParam=abc#Hy%201")
	p := n.Params
	if n.Type != "hysteria" || n.Name != "Hy 1" || p["auth-str"] != "123456" || p["sni"] != "sni.domain" || p["up"] != "100" || p["down"] != "200" || p["obfs"] != "abc" || p["protocol"] != "faketcp" || p["skip-cert-verify"] != true {
		t.Fatalf("bad: %+v", p)
	}
	n = mustParse(t, "hysteria://h.com:443,20000-30000?upmbps=10&downmbps=50")
	if n.Port != 443 || n.Params["ports"] != "443,20000-30000" {
		t.Fatalf("hop: %+v", n.Params)
	}
	roundTrip(t, mustParse(t, "hysteria://host.com:443?auth=a&peer=s.com&upmbps=10&downmbps=20&obfs=xplus&obfsParam=o&mport=1000-2000#R"))
	expectCode(t, "hysteria://h.com:443?upmbps=10", "missing_bandwidth")
	expectCode(t, "hysteria://h.com:443?upmbps=1&downmbps=1&protocol=tcp", "bad_protocol")
	expectCode(t, "hysteria://h.com:443?upmbps=1&downmbps=1&obfs=salamander", "bad_obfs")
	expectCode(t, "hysteria://h.com:443?upmbps=1&downmbps=1&obfs=xplus", "missing_obfs_password")
	expectCode(t, "hysteria://h.com?upmbps=1&downmbps=1", "missing_port")
	// Mihomo's bandwidth units survive encoding.
	if mbps("30 Mbps") != "30" || mbps("1 Gbps") != "1 Gbps" || mbps("100") != "100" {
		t.Fatal("mbps conversion")
	}
}

func TestWireGuard(t *testing.T) {
	link := "wireguard://" + url.PathEscape(tPriv) + "@162.159.192.1:2408/?publickey=" + url.QueryEscape(tPub) + "&address=172.16.0.2%2F32%2Cfd01%3A%3A2%2F128&reserved=1,2,3&mtu=1280&presharedkey=" + url.QueryEscape(tPub) + "#WG"
	n := mustParse(t, link)
	p := n.Params
	if n.Type != "wireguard" || p["private-key"] != tPriv || p["public-key"] != tPub || p["pre-shared-key"] != tPub || p["ip"] != "172.16.0.2/32" || p["ipv6"] != "fd01::2/128" || p["mtu"] != 1280 {
		t.Fatalf("bad: %v", p)
	}
	if !reflect.DeepEqual(p["reserved"], []any{1, 2, 3}) || !reflect.DeepEqual(p["allowed-ips"], []any{"0.0.0.0/0", "::/0"}) {
		t.Fatalf("bad lists: %v", p)
	}
	// Unescaped base64 key (with '/' and '+') in userinfo, '+' in query.
	n = mustParse(t, "wireguard://"+tPriv+"@a.com:51820?publickey="+tPub+"&address=10.0.0.2&reserved=U4An#raw")
	if n.Params["private-key"] != tPriv || n.Params["public-key"] != tPub || n.Params["reserved"] != "U4An" {
		t.Fatalf("raw keys: %v", n.Params)
	}
	// Hiddify wg:// with AmneziaWG parameters.
	n = mustParse(t, "wg://awg.com:51820?pk="+url.QueryEscape(tPriv)+"&peer_pk="+url.QueryEscape(tPub)+"&local_address=10.8.0.2/32,fd00::2/128&jc=4&jmin=40&jmax=70&s1=10&h1=1-5&i1=%3Cb%200xf6%3E")
	awg := pmap(n.Params, "amnezia-wg-option")
	if awg["jc"] != 4 || awg["jmax"] != 70 || awg["h1"] != "1-5" || awg["i1"] != "<b 0xf6>" || n.Name != "wireguard-awg.com:51820" {
		t.Fatalf("amnezia: %v %s", awg, n.Name)
	}
	roundTrip(t, mustParse(t, link))
	roundTrip(t, n)
	expectCode(t, "wireguard://a.com:1?publickey=x&address=10.0.0.1", "missing_private_key")
	expectCode(t, "wireguard://k@a.com:1?address=10.0.0.1", "missing_public_key")
	expectCode(t, "wireguard://k@a.com:1?publickey=x", "missing_address")
	expectCode(t, "wireguard://k@a.com:1?publickey=x&address=nope", "bad_address")
	expectCode(t, "wireguard://k@a.com:1?publickey=x&address=10.0.0.1&reserved=1,2,300", "bad_reserved")
	expectCode(t, "wireguard://k@a.com:1?publickey=x&address=10.0.0.1&reserved=1,2", "bad_reserved")
	expectCode(t, "wireguard://k@a.com:1?publickey=x&address=10.0.0.1&mtu=big", "bad_number")
	expectCode(t, "wireguard://k@a.com:1?publickey=x&address=10.0.0.1&jc=x", "bad_amnezia")
	expectCode(t, "wireguard://k@a.com?publickey=x&address=10.0.0.1", "missing_port")
}

func TestSocks(t *testing.T) {
	n := mustParse(t, "socks5://us%40r:p%3Ass@s.com:1080#S")
	if n.Type != "socks5" || n.Params["username"] != "us@r" || n.Params["password"] != "p:ss" || n.Name != "S" {
		t.Fatalf("bad: %+v", n)
	}
	n = mustParse(t, "socks://"+b64u([]byte("u:p"))+"@s.com:1081#v2rayN")
	if n.Params["username"] != "u" || n.Params["password"] != "p" || n.Port != 1081 {
		t.Fatalf("v2rayN: %+v", n)
	}
	n = mustParse(t, "socks://"+base64.StdEncoding.EncodeToString([]byte("u:p@s.com:1082"))+"#legacy")
	if n.Server != "s.com" || n.Port != 1082 || n.Params["username"] != "u" {
		t.Fatalf("legacy: %+v", n)
	}
	n = mustParse(t, "socks5h://s.com")
	if n.Port != 1080 || n.Params["username"] != nil {
		t.Fatalf("default port: %+v", n)
	}
	roundTrip(t, mustParse(t, "socks5://u:p@s.com:1080?tls=1&allowInsecure=1#T"))
	roundTrip(t, mustParse(t, "socks5://[2001:db8::1]:1080#v6"))
	expectCode(t, "socks5://u:p@:1080", "missing_server")
	expectCode(t, "socks5://u:p@s.com:x", "bad_port")
	expectCode(t, "socks4://s.com:1080", "unsupported_scheme")
}

func TestHTTPProxy(t *testing.T) {
	n := mustParse(t, "http://u:p@h.com:8080#H")
	if n.Type != "http" || n.Params["username"] != "u" || n.Params["tls"] != nil {
		t.Fatalf("bad: %+v", n)
	}
	n = mustParse(t, "https://h.com:443/?sni=s.com&insecure=1#HS")
	if n.Params["tls"] != true || n.Params["sni"] != "s.com" || n.Params["skip-cert-verify"] != true {
		t.Fatalf("https: %+v", n.Params)
	}
	roundTrip(t, n)
	roundTrip(t, mustParse(t, "http://h.com:3128"))
	expectCode(t, "https://example.com/some/page", "not_proxy")
	expectCode(t, "https://example.com", "missing_port")
	expectCode(t, "http://[::1]", "missing_port")
}

func TestSnell(t *testing.T) {
	n := mustParse(t, "snell://psk@s.com:443?version=4&obfs=tls&obfs-host=bing.com&reuse=1#Sn")
	p := n.Params
	if n.Type != "snell" || p["psk"] != "psk" || p["version"] != 4 || p["udp"] != true || get(t, p, "obfs-opts", "mode") != "tls" || p["reuse"] != true {
		t.Fatalf("bad: %v", p)
	}
	roundTrip(t, n)
	roundTrip(t, mustParse(t, "snell://k@s.com:1?version=2"))
	expectCode(t, "snell://s.com:443", "missing_psk")
	expectCode(t, "snell://k@s.com:443?version=9", "bad_version")
	expectCode(t, "snell://k@s.com:443?obfs=shadow-tls", "bad_obfs")
}

func TestMieru(t *testing.T) {
	n := mustParse(t, "mierus://baozi:manlianpenfen@1.2.3.4?handshake-mode=HANDSHAKE_NO_WAIT&mtu=1400&multiplexing=MULTIPLEXING_HIGH&port=6666&port=9998-9999&port=6489&port=4896&profile=default&protocol=TCP&protocol=TCP&protocol=UDP&protocol=UDP&traffic-pattern=CCoQARoECAEQCiIYCAMQASoIMDAwMTAyMDMqCDA0MDUwNjA3")
	p := n.Params
	if n.Type != "mieru" || n.Port != 6666 || n.Name != "default" || p["username"] != "baozi" || p["transport"] != "TCP" || p["handshake-mode"] != "HANDSHAKE_NO_WAIT" || p["traffic-pattern"] != "CCoQARoECAEQCiIYCAMQASoIMDAwMTAyMDMqCDA0MDUwNjA3" {
		t.Fatalf("bad: %+v", n)
	}
	n = mustParse(t, "mierus://u:p@a.com?port=2090-2099&protocol=udp#R")
	if n.Port != 0 || n.Params["port-range"] != "2090-2099" || n.Params["transport"] != "UDP" {
		t.Fatalf("range: %+v", n)
	}
	roundTrip(t, n)
	roundTrip(t, mustParse(t, "mierus://u:p@a.com?port=1&protocol=TCP&multiplexing=MULTIPLEXING_OFF#M"))
	expectCode(t, "mierus://u@a.com?port=1", "missing_password")
	expectCode(t, "mierus://u:p@a.com", "missing_port")
	expectCode(t, "mierus://u:p@a.com?port=9-1", "bad_port")
	expectCode(t, "mierus://u:p@a.com?port=x", "bad_port")
	expectCode(t, "mierus://u:p@a.com?port=1&protocol=QUIC", "bad_transport")
	expectCode(t, "mieru://AAAA", "unsupported_scheme")
}

func TestSSH(t *testing.T) {
	n := mustParse(t, "ssh://root:pw@h.com?host-key=ssh-rsa%20AAAA&host-key-algorithms=rsa,ed25519#SSH")
	if n.Type != "ssh" || n.Port != 22 || n.Params["username"] != "root" || n.Params["password"] != "pw" || !reflect.DeepEqual(n.Params["host-key"], []any{"ssh-rsa AAAA"}) {
		t.Fatalf("bad: %+v", n)
	}
	roundTrip(t, n)
	expectCode(t, "ssh://h.com:22", "missing_username")
}

func sudokuLinkOf(m map[string]any) string {
	b, _ := json.Marshal(m)
	return "sudoku://" + b64u(b)
}

func TestSudoku(t *testing.T) {
	// Example from the sudoku README.
	n := mustParse(t, "sudoku://eyJoIjoiZXhhbXBsZS5jb20iLCJwIjo4MDgwLCJrIjoiYWJjZCIsImEiOiJhc2NpaSIsIm0iOjEwODAsIm1wIjoyMDEyM30")
	p := n.Params
	if n.Type != "sudoku" || n.Server != "example.com" || n.Port != 8080 || p["key"] != "abcd" || p["table-type"] != "prefer_ascii" || p["aead-method"] != "none" || p["enable-pure-downlink"] != true {
		t.Fatalf("bad: %+v", n)
	}
	n = mustParse(t, sudokuLinkOf(map[string]any{"n": "S", "h": "s.com", "p": 443, "k": "key", "a": "up_ascii_down_entropy", "e": "aes-128-gcm", "x": true, "t": "xpxvvpvv", "hd": false, "hm": "ws", "ht": true, "hh": "cdn.com", "hx": "on", "hy": "/r"}))
	if n.Params["enable-pure-downlink"] != false || get(t, n.Params, "httpmask", "mode") != "ws" || get(t, n.Params, "httpmask", "multiplex") != "on" || n.Params["custom-table"] != "xpxvvpvv" {
		t.Fatalf("bad full: %v", n.Params)
	}
	roundTrip(t, n)
	expectCode(t, "sudoku://%%%", "bad_base64")
	expectCode(t, "sudoku://"+b64u([]byte("not json")), "bad_json")
	expectCode(t, sudokuLinkOf(map[string]any{"h": "s.com", "p": 443}), "missing_fields")
	expectCode(t, sudokuLinkOf(map[string]any{"h": "s.com", "p": "x", "k": "k"}), "bad_port")
	expectCode(t, sudokuLinkOf(map[string]any{"h": "s.com", "p": 1, "k": "k", "e": "rc4"}), "bad_cipher")
	expectCode(t, sudokuLinkOf(map[string]any{"h": "s.com", "p": 1, "k": "k", "a": "rot13"}), "bad_table")
}

func ttLink(tlv ...[]byte) string {
	var b []byte
	for i := 0; i+1 < len(tlv); i += 2 {
		b = appendVarint(b, uint64(tlv[i][0]))
		b = appendVarint(b, uint64(len(tlv[i+1])))
		b = append(b, tlv[i+1]...)
	}
	return "tt://?" + b64u(b)
}

func TestTrustTunnel(t *testing.T) {
	link := ttLink([]byte{ttVersion}, []byte{2}, []byte{ttHostname}, []byte("vpn.example.com"), []byte{ttAddresses}, []byte("1.2.3.4:443"),
		[]byte{ttAddresses}, []byte("5.6.7.8:443"), []byte{0x04}, []byte{1}, []byte{ttUsername}, []byte("premium"), []byte{ttPassword}, []byte("s3cretPass"),
		[]byte{ttSkipVerify}, []byte{1}, []byte{ttCertificate}, pemToDER(tCert), []byte{ttUpstream}, []byte{2}, []byte{0x0A}, []byte{1}, []byte{0x3f}, []byte("unknown tag"))
	n := mustParse(t, link)
	p := n.Params
	if n.Type != "trusttunnel" || n.Server != "1.2.3.4" || n.Port != 443 || n.Name != "vpn.example.com" || p["sni"] != "vpn.example.com" || p["username"] != "premium" || p["password"] != "s3cretPass" || p["quic"] != true || p["skip-cert-verify"] != true {
		t.Fatalf("bad: %+v", n)
	}
	if p["certificate"] != tCert {
		t.Fatalf("cert not converted to PEM: %q", p["certificate"])
	}
	roundTrip(t, n)
	// Long (2-byte) varint lengths.
	long := strings.Repeat("x", 100)
	n = mustParse(t, ttLink([]byte{ttHostname}, []byte("h.com"), []byte{ttAddresses}, []byte("h.com"), []byte{ttUsername}, []byte(long), []byte{ttName}, []byte("名字")))
	if n.Port != 443 || n.Params["username"] != long || n.Name != "名字" || n.Params["sni"] != nil {
		t.Fatalf("long: %+v", n)
	}
	expectCode(t, "tt://?", "bad_base64")
	expectCode(t, "tt://?"+b64u([]byte{0x01, 0x40}), "bad_payload")
	expectCode(t, "tt://?"+b64u([]byte{0x01, 0x10, 'a'}), "bad_payload")
	expectCode(t, ttLink([]byte{ttVersion}, []byte{9}, []byte{ttHostname}, []byte("h"), []byte{ttAddresses}, []byte("h:1")), "bad_version")
	expectCode(t, ttLink([]byte{ttVersion}, []byte{2}, []byte{ttSubscription}, []byte("https://x/y")), "subscription_only")
	expectCode(t, ttLink([]byte{ttHostname}, []byte("h")), "missing_fields")
	expectCode(t, ttLink([]byte{ttHostname}, []byte("h"), []byte{ttAddresses}, []byte("h:1"), []byte{ttCertificate}, []byte("junk")), "bad_certificate")
}

func TestVarint(t *testing.T) {
	for _, v := range []uint64{0, 63, 64, 16383, 16384, 1<<30 - 1, 1 << 30, 1 << 40} {
		b := appendVarint(nil, v)
		got, n, ok := readVarint(b)
		if !ok || got != v || n != len(b) {
			t.Fatalf("varint %d: %v %d %v", v, got, n, ok)
		}
	}
}

// TestExtTextLineNumbers: malformed lines of new schemes are reported with
// their 1-based line numbers while good lines still import.
func TestExtTextLineNumbers(t *testing.T) {
	text := strings.Join([]string{
		"anytls://pw@a.com:443#ok",
		"ssr://%%%",
		"",
		"hysteria://h.com:443?upmbps=1",
		"wireguard://k@a.com:1?publickey=x",
		"# comment",
		"socks5://u:p@s.com:1080#ok2",
		"https://example.com/page",
		"mierus://u:p@a.com",
		"sudoku://e30",
		"tt://?AQ",
	}, "\n")
	res := ParseText(text)
	if len(res.Nodes) != 2 {
		t.Fatalf("want 2 nodes, got %d", len(res.Nodes))
	}
	want := map[int]string{2: "bad_base64", 4: "missing_bandwidth", 5: "missing_address", 8: "not_proxy", 9: "missing_port", 10: "missing_fields", 11: "bad_payload"}
	if len(res.Failed) != len(want) {
		t.Fatalf("failures: %+v", res.Failed)
	}
	for _, f := range res.Failed {
		if want[f.Line] != f.Code {
			t.Errorf("line %d: got %s want %s (%s)", f.Line, f.Code, want[f.Line], f.Reason)
		}
	}
}

func TestParseImportYAML(t *testing.T) {
	y := `# pasted from a Mihomo config
proxies:
  - {name: tun, type: tailscale, auth-key: k, udp: true}
  - name: ovpn
    type: openvpn
    server: v.com
    port: 1194
    ca: |
      x
  - {name: bad-ovpn, type: openvpn, server: v.com, port: 1194}
  - {name: d, type: direct}
  - {name: r, type: rematch, target-sub-rule: x}
  - {name: wg, type: wireguard, ip: 10.0.0.2, private-key: k, peers: [{server: a.com, port: 1, public-key: p, allowed-ips: [0.0.0.0/0]}]}
  - {name: m, type: mieru, server: a.com, port: 1, port-range: 2-3, transport: TCP, username: u, password: p}
  - just a string
  - {name: z, type: zerotier, network: "0123456789abcdef", custom-future-field: {a: [1, 2]}}
`
	res := ParseImport(y)
	if len(res.Nodes) != 4 {
		t.Fatalf("nodes: %d %+v", len(res.Nodes), res.Failed)
	}
	want := map[int]string{10: "missing_ca", 11: "pseudo_type", 12: "pseudo_type", 14: "bad_port", 15: "bad_yaml"}
	if len(res.Failed) != len(want) {
		t.Fatalf("failed: %+v", res.Failed)
	}
	for _, f := range res.Failed {
		if want[f.Line] != f.Code {
			t.Errorf("line %d: got %s want %s", f.Line, f.Code, want[f.Line])
		}
	}
	ts := res.Nodes[0]
	if ts.Type != "tailscale" || ts.Server != "" || ts.Port != 0 || ts.Params["auth-key"] != "k" {
		t.Fatalf("tailscale: %+v", ts)
	}
	z := res.Nodes[3]
	if !reflect.DeepEqual(z.Params["custom-future-field"], map[string]any{"a": []any{1, 2}}) {
		t.Fatalf("unknown field not preserved: %v", z.Params)
	}
	if wg := res.Nodes[2]; wg.Server != "" || wg.Port != 0 {
		t.Fatalf("wg peers: %+v", wg)
	}
	// Bare list without `proxies:` and a single mapping.
	if r := ParseImport("- {name: a, type: socks5, server: s.com, port: 1080}\n"); len(r.Nodes) != 1 {
		t.Fatalf("bare list: %+v", r)
	}
	// Syntax errors report their line.
	r := ParseImport("proxies:\n  - name: a\n    type: ssh\n    server: [\n")
	if len(r.Failed) != 1 || r.Failed[0].Line < 2 || r.Failed[0].Code != "bad_yaml" {
		t.Fatalf("syntax: %+v", r.Failed)
	}
	// base64 subscription pasted into the import box.
	r = ParseImport(base64.StdEncoding.EncodeToString([]byte("anytls://pw@a.com:443#x\n")))
	if len(r.Nodes) != 1 || r.Nodes[0].Type != "anytls" {
		t.Fatalf("base64 import: %+v", r)
	}
}

func TestParseNodeYAML(t *testing.T) {
	n, err := ParseNodeYAML("name: x\ntype: masque\nserver: m.com\nport: 443\nprivate-key: a\npublic-key: b\nnetwork: h2\n")
	if err != nil || n.Type != "masque" || n.Params["network"] != "h2" {
		t.Fatalf("%v %+v", err, n)
	}
	for in, code := range map[string]string{
		"name: x\ntype: masque\nserver: m.com\nport: 443\n": "missing_key",
		"proxies:\n  - {name: a, type: ssh, server: a, port: 1, username: u}\n  - {name: b, type: ssh, server: a, port: 1, username: u}\n": "bad_yaml",
		"a: [":                     "bad_yaml",
		"name: x\ntype: rematch\n": "pseudo_type",
		"name: x\nserver: a\n":     "bad_yaml",
	} {
		_, err := ParseNodeYAML(in)
		var pe *Error
		if !errors.As(err, &pe) || pe.Code != code {
			t.Errorf("%q: want %s got %v", in, code, err)
		}
	}
	if _, err := ParseNodeYAML(strings.Repeat("#", MaxNodeYAML+1)); err == nil {
		t.Fatal("oversized YAML accepted")
	}
	_, err = ParseNodeYAML("name: x\ntype: ssh\nserver: s.com\nport: 22\n")
	if err == nil || !strings.Contains(err.Error(), "第 1 行") {
		t.Fatalf("line number missing: %v", err)
	}
}

func TestValidateExtTypes(t *testing.T) {
	cases := []struct {
		n    model.Node
		code string
	}{
		{model.Node{Type: "hysteria", Server: "a.com", Port: 1, Params: map[string]any{"up": "1"}}, "missing_bandwidth"},
		{model.Node{Type: "snell", Server: "a.com", Port: 1, Params: map[string]any{}}, "missing_psk"},
		{model.Node{Type: "snell", Server: "a.com", Port: 1, Params: map[string]any{"psk": 123456, "obfs-opts": map[string]any{"mode": "x"}}}, "bad_obfs"},
		{model.Node{Type: "wireguard", Server: "a.com", Port: 1, Params: map[string]any{"ip": "1.1.1.1"}}, "missing_private_key"},
		{model.Node{Type: "wireguard", Server: "a.com", Port: 1, Params: map[string]any{"ip": "1.1.1.1", "private-key": "k", "public-key": "p", "reserved": "!!"}}, "bad_reserved"},
		{model.Node{Type: "wireguard", Server: "", Port: 0, Params: map[string]any{"ip": "1.1.1.1", "private-key": "k", "public-key": "p"}}, "missing_server"},
		{model.Node{Type: "mieru", Server: "a.com", Port: 0, Params: map[string]any{"transport": "TCP", "username": "u", "password": "p"}}, "bad_port"},
		{model.Node{Type: "mieru", Server: "a.com", Port: 0, Params: map[string]any{"port-range": "5", "transport": "TCP", "username": "u", "password": "p"}}, "bad_port"},
		{model.Node{Type: "ssh", Server: "a.com", Port: 22, Params: map[string]any{}}, "missing_username"},
		{model.Node{Type: "sudoku", Server: "a.com", Port: 1, Params: map[string]any{}}, "missing_key"},
		{model.Node{Type: "shadowquic", Server: "a.com", Port: 1, Params: map[string]any{"username": "u"}}, "missing_password"},
		{model.Node{Type: "zerotier", Params: map[string]any{}}, "missing_network"},
		{model.Node{Type: "easytier", Params: map[string]any{}}, "missing_network"},
		{model.Node{Type: "anytls", Server: "a.com", Port: 1, Params: map[string]any{}}, "missing_password"},
		{model.Node{Type: "ss", Server: "a.com", Port: 1, Params: map[string]any{"cipher": "2022-blake3-aes-128-ccm", "password": tPub}}, "bad_key"},
		{model.Node{Type: "dns"}, "pseudo_type"},
	}
	for _, c := range cases {
		n := c.n
		err := Validate(&n)
		var pe *Error
		if !errors.As(err, &pe) || pe.Code != c.code {
			t.Errorf("%s %v: want %s got %v", c.n.Type, c.n.Params, c.code, err)
		}
	}
	// Numeric credentials from YAML are fine; serverless types drop server/port.
	n := model.Node{Type: "snell", Server: "a.com", Port: 1, Params: map[string]any{"psk": 123456}}
	if err := Validate(&n); err != nil {
		t.Fatal(err)
	}
	ts := model.Node{Type: "tailscale", Server: "x", Port: 5}
	if err := Validate(&ts); err != nil || ts.Server != "" || ts.Port != 0 || ts.Name != "tailscale" {
		t.Fatalf("tailscale: %v %+v", err, ts)
	}
}

func TestEncodeYAMLOnly(t *testing.T) {
	for _, typ := range []string{"masque", "openvpn", "tailscale", "zerotier", "easytier", "shadowquic", "gost-relay"} {
		if _, err := Encode(&model.Node{Type: typ}); !errors.Is(err, ErrNoLinkFormat) {
			t.Errorf("%s: %v", typ, err)
		}
		if InBase64(typ) {
			t.Errorf("%s should not be in base64", typ)
		}
	}
	if InBase64("snell") || InBase64("ssh") || !InBase64("anytls") || !InBase64("wireguard") {
		t.Fatal("InBase64")
	}
	// Multi-peer wireguard has no link.
	wg := &model.Node{Type: "wireguard", Params: map[string]any{"peers": []any{map[string]any{}, map[string]any{}}}}
	if _, err := Encode(wg); err == nil {
		t.Fatal("multi-peer wireguard encoded")
	}
	one := &model.Node{Name: "p", Type: "wireguard", Params: map[string]any{"private-key": tPriv, "ip": "10.0.0.2", "peers": []any{map[string]any{"server": "a.com", "port": 51820, "public-key": tPub, "allowed-ips": []any{"10.0.0.0/8"}}}}}
	l, err := Encode(one)
	if err != nil {
		t.Fatal(err)
	}
	back := mustParse(t, l)
	if back.Server != "a.com" || back.Port != 51820 || !reflect.DeepEqual(back.Params["allowed-ips"], []any{"10.0.0.0/8"}) {
		t.Fatalf("single-peer: %+v", back)
	}
}

func TestDetectRegionExt(t *testing.T) {
	cases := map[string]string{
		"🇻🇳 越南 01": "VN", "Vietnam-02": "VN", "泰国": "TH", "马来西亚 KL": "MY", "my node": "", "MY-01": "MY",
		"菲律宾": "PH", "印尼": "ID", "Indonesia": "ID", "UUID 5": "", "意大利 米兰": "IT", "it works": "",
		"西班牙": "ES", "瑞士": "CH", "瑞典": "SE", "巴西": "BR", "阿根廷": "AR", "阿联酋 迪拜": "AE", "以色列": "IL",
		"南非": "ZA", "墨西哥": "MX", "新西兰": "NZ", "爱尔兰": "IE", "波兰": "PL", "乌克兰": "UA",
	}
	for in, want := range cases {
		if got := DetectRegion(in); got != want {
			t.Errorf("DetectRegion(%q)=%q want %q", in, got, want)
		}
	}
}

func TestJuicityLink(t *testing.T) {
	link := "juicity://00000000-0000-0000-0000-000000000001:pw@example.com:443?congestion_control=bbr&sni=www.example.com&allow_insecure=1&pinned_certchain_sha256=abc#JP"
	n, err := ParseLink(link)
	if err != nil {
		t.Fatal(err)
	}
	if n.Type != "juicity" || n.Server != "example.com" || n.Port != 443 || n.Name != "JP" {
		t.Fatalf("node: %+v", n)
	}
	if n.Params["uuid"] != "00000000-0000-0000-0000-000000000001" || n.Params["password"] != "pw" || n.Params["sni"] != "www.example.com" || n.Params["skip-cert-verify"] != true || n.Params["congestion-controller"] != "bbr" || n.Params["pinned-certchain-sha256"] != "abc" {
		t.Fatalf("params: %v", n.Params)
	}
	if err := Validate(n); err != nil {
		t.Fatal(err)
	}
	out, err := Encode(n)
	if err != nil {
		t.Fatal(err)
	}
	n2, err := ParseLink(out)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(n2.Params, n.Params) || n2.Name != n.Name {
		t.Fatalf("round trip: %s → %v", out, n2.Params)
	}
	if _, err := ParseLink("juicity://only-uuid@example.com:443"); err == nil {
		t.Fatal("want error without password")
	}
}

func TestTsubasaLink(t *testing.T) {
	for _, tc := range []struct {
		link, server string
		port         int
		extra        []any
	}{
		{"tsubasa://lk1FakePassw0rdForTests@192.0.2.10:21720?obfs=tls&ipv6=1#tsubasa", "192.0.2.10", 21720, nil},
		{"tsubasa://lk1FakePassw0rdForTests@[2001:db8:2000:226::fd7b:68cc]:21720?obfs=tls&ipv6=1#tsubasa", "2001:db8:2000:226::fd7b:68cc", 21720, nil},
		{"tsubasa://lk1Fake%2Fpw%2B%3D%40x@a.example.com:443,[2001:db8::1]:8443,198.51.100.2:9000?ipv6=1&look=quic&sni=www.example.com&paths=2&fec=0&zz-unknown=a%20b#%F0%9F%87%AF%F0%9F%87%B5%20%E6%97%A5%E6%9C%AC%20TS", "a.example.com", 443, []any{"[2001:db8::1]:8443", "198.51.100.2:9000"}},
	} {
		n, err := ParseLink(tc.link)
		if err != nil {
			t.Fatalf("%s: %v", tc.link, err)
		}
		if n.Type != "tsubasa" || n.Server != tc.server || n.Port != tc.port {
			t.Fatalf("node: %+v", n)
		}
		if !reflect.DeepEqual(n.Params["extra-servers"], tc.extra) && !(tc.extra == nil && n.Params["extra-servers"] == nil) {
			t.Fatalf("extra: %v", n.Params["extra-servers"])
		}
		if n.Params["ipv6"] != "1" {
			t.Fatalf("params: %v", n.Params)
		}
		out, err := Encode(n)
		if err != nil {
			t.Fatal(err)
		}
		if out != tc.link {
			t.Fatalf("round trip:\n got %s\nwant %s", out, tc.link)
		}
		n2, err := ParseLink(out)
		if err != nil || !reflect.DeepEqual(n2.Params, n.Params) || n2.Name != n.Name {
			t.Fatalf("re-parse: %v %v", err, n2)
		}
	}
	n, _ := ParseLink("tsubasa://lk1Fake%2Fpw%2B%3D%40x@a.example.com:443#JP")
	if n.Params["password"] != "lk1Fake/pw+=@x" || n.Name != "JP" {
		t.Fatalf("decoded: %v %q", n.Params, n.Name)
	}
	if !InBase64("tsubasa") {
		t.Fatal("tsubasa should be in base64")
	}
	for _, bad := range []string{
		"tsubasa://example.com:443",
		"tsubasa://@example.com:443",
		"tsubasa://pw@example.com",
		"tsubasa://pw@example.com:0",
		"tsubasa://pw@example.com:443,bad",
	} {
		if _, err := ParseLink(bad); err == nil {
			t.Fatalf("want error: %s", bad)
		}
	}
	if n, _ := ParseLink("tsubasa://lk1FakePassw0rdForTests@192.0.2.10:21720#%F0%9F%87%AF%F0%9F%87%B5%20%E6%97%A5%E6%9C%AC%20TS"); DetectRegion(n.Name) != "JP" {
		t.Fatalf("region: %q", DetectRegion(n.Name))
	}
}

func TestTidalLink(t *testing.T) {
	pin := "33b44d5f1a22ea035372e77bcd3363a81813cf03658cb59daa00f1f319b8f124"
	for _, tc := range []struct {
		link, server string
		port         int
	}{
		{"tidal://FakeTidalPassw0rd@192.0.2.20:63731?sni=www.bing.com&pin=" + pin + "#Tidal", "192.0.2.20", 63731},
		{"tidal://FakeTidalPassw0rd@[2001:db8::20]:443?sni=www.bing.com&pin=" + pin + "&mode=quic&cc=brutal:200&pktfec=0#Tidal6", "2001:db8::20", 443},
		{"tidal://Fake%2Fpw%2B%3D%40x@a.example.com:443?sni=a.example.com&zz-unknown=a%20b#%F0%9F%87%AF%F0%9F%87%B5%20%E6%97%A5%E6%9C%AC%20%E6%BD%AE%E6%B1%90", "a.example.com", 443},
	} {
		n, err := ParseLink(tc.link)
		if err != nil {
			t.Fatalf("%s: %v", tc.link, err)
		}
		if n.Type != "tidal" || n.Server != tc.server || n.Port != tc.port {
			t.Fatalf("node: %+v", n)
		}
		out, err := Encode(n)
		if err != nil {
			t.Fatal(err)
		}
		if out != tc.link {
			t.Fatalf("round trip:\n got %s\nwant %s", out, tc.link)
		}
		n2, err := ParseLink(out)
		if err != nil || !reflect.DeepEqual(n2.Params, n.Params) || n2.Name != n.Name {
			t.Fatalf("re-parse: %v %v", err, n2)
		}
	}
	n, _ := ParseLink("tidal://Fake%2Fpw%2B%3D%40x@a.example.com:443#JP")
	if n.Params["password"] != "Fake/pw+=@x" || n.Name != "JP" {
		t.Fatalf("decoded: %v %q", n.Params, n.Name)
	}
	if !InBase64("tidal") {
		t.Fatal("tidal should be in base64")
	}
	for _, bad := range []string{
		"tidal://example.com:443",
		"tidal://@example.com:443",
		"tidal://pw@example.com",
		"tidal://pw@example.com:0",
		"tidal://pw@example.com:443?password=x",
	} {
		if _, err := ParseLink(bad); err == nil {
			t.Fatalf("want error: %s", bad)
		}
	}
}
