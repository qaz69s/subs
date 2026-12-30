package parser

import (
	"encoding/base64"
	"strings"
	"unicode/utf8"

	"github.com/clash-sub/clash-sub/internal/model"
)

// Validate checks the structural invariants of a node. It only checks what
// Mihomo itself would refuse (missing credentials, unknown ciphers…); any
// other field is passed through untouched so no option is lost.
func Validate(n *model.Node) error {
	if !model.IsSupportedType(n.Type) {
		if model.IsPseudoType(n.Type) {
			return errf("pseudo_type", "“%s” 是 Mihomo 的路由动作类型，不是代理节点，已跳过", n.Type)
		}
		return errf("unsupported_type", "不支持的节点类型：%s", truncate(n.Type, 20))
	}
	if model.Serverless(n.Type) {
		// Overlay networks have no server/port of their own.
		n.Server, n.Port = "", 0
	}
	n.Name = strings.TrimSpace(n.Name)
	if n.Name == "" {
		n.Name = defaultName(n)
	}
	if utf8.RuneCountInString(n.Name) > MaxNameLen {
		n.Name = string([]rune(n.Name)[:MaxNameLen])
	}
	if strings.ContainsAny(n.Name, "\n\r\x00") {
		return errf("bad_name", "节点名称包含换行或控制字符")
	}
	if n.Params == nil {
		n.Params = map[string]any{}
	}
	p := n.Params
	str := func(k string) string { return strings.TrimSpace(pstr(p, k)) }
	has := func(k string) bool { return str(k) != "" }

	// Address checks.
	switch {
	case model.Serverless(n.Type):
	case n.Type == model.TypeWireGuard && peerCount(p) > 0:
		// Full syntax: top-level server/port are ignored by Mihomo.
		if n.Server != "" {
			if err := validateHost(n.Server); err != nil {
				return err
			}
		}
		if n.Port < 0 || n.Port > 65535 {
			return errf("bad_port", "端口无效：%d（应为 1-65535）", n.Port)
		}
	case n.Type == model.TypeMieru && has("port-range"):
		if err := validateHost(n.Server); err != nil {
			return err
		}
		if n.Port != 0 {
			return errf("bad_port", "mieru 的 port 与 port-range 不能同时设置")
		}
		if !validPortRange(str("port-range")) {
			return errf("bad_port", "port-range 格式错误：%s（应为 起-止，如 2090-2099）", truncate(str("port-range"), 30))
		}
	default:
		if err := validateHost(n.Server); err != nil {
			return err
		}
		if n.Port < 1 || n.Port > 65535 {
			return errf("bad_port", "端口无效：%d（应为 1-65535）", n.Port)
		}
	}

	switch n.Type {
	case model.TypeVmess, model.TypeVless:
		if !has("uuid") {
			return errf("missing_uuid", "缺少 UUID")
		}
	case model.TypeTrojan, model.TypeHysteria2, model.TypeAnyTLS:
		if !has("password") {
			return errf("missing_password", "缺少密码")
		}
	case model.TypeSS:
		if err := validateSS(str("cipher"), pstr(p, "password")); err != nil {
			return err
		}
	case model.TypeSSR:
		c := strings.ToLower(str("cipher"))
		if c == "" {
			return errf("missing_cipher", "缺少加密方式")
		}
		if !ssrCiphers[c] {
			return errf("bad_cipher", "SSR 不支持的加密方式：%s（仅支持流加密与 none）", truncate(c, 40))
		}
		if !has("password") {
			return errf("missing_password", "缺少密码")
		}
		if o := str("obfs"); !ssrObfs[o] {
			return errf("bad_obfs", "SSR 混淆无效：%q", truncate(o, 40))
		}
		if pr := str("protocol"); !ssrProtocols[pr] {
			return errf("bad_protocol", "SSR 协议无效：%q", truncate(pr, 40))
		}
	case model.TypeJuicity:
		if !has("uuid") || !has("password") {
			return errf("missing_uuid", "Juicity 需要 UUID 和密码")
		}
	case model.TypeTidal:
		if pstr(p, "password") == "" {
			return errf("missing_password", "缺少密码")
		}
	case model.TypeTsubasa:
		if pstr(p, "password") == "" {
			return errf("missing_password", "缺少密码")
		}
		for _, hp := range plist(p, tsubasaExtraServers) {
			if _, _, err := splitTsubasaServer(hp); err != nil {
				return err
			}
		}
	case model.TypeTUIC:
		if !has("token") && (!has("uuid") || !has("password")) {
			return errf("missing_uuid", "TUIC 需要 UUID 和密码（v5）或 token（v4）")
		}
	case model.TypeHysteria:
		if !has("up") || !has("down") {
			return errf("missing_bandwidth", "Hysteria (v1) 必须设置上行 up 与下行 down 带宽")
		}
		switch str("protocol") {
		case "", "udp", "wechat-video", "faketcp":
		default:
			return errf("bad_protocol", "Hysteria protocol 只能是 udp、wechat-video 或 faketcp")
		}
	case model.TypeSnell:
		if !has("psk") {
			return errf("missing_psk", "Snell 缺少 psk")
		}
		if v, ok := p["version"]; ok {
			if iv, ok := anyToIntLoose(v); !ok || iv < 1 || iv > 5 {
				return errf("bad_version", "Snell version 只能是 1-5")
			}
		}
		if mode := pstr(pmap(p, "obfs-opts"), "mode"); mode != "" {
			switch mode {
			case "http", "tls", "shadow-tls", "restls", "jls":
			default:
				return errf("bad_obfs", "Snell obfs 模式无效：%s", truncate(mode, 20))
			}
		}
	case model.TypeWireGuard:
		if !has("private-key") {
			return errf("missing_private_key", "WireGuard 缺少私钥 private-key")
		}
		if !has("ip") && !has("ipv6") {
			return errf("missing_address", "WireGuard 缺少本地地址 ip / ipv6")
		}
		if peerCount(p) == 0 {
			if !has("public-key") {
				return errf("missing_public_key", "WireGuard 缺少对端公钥 public-key")
			}
		}
		if err := checkReserved(p["reserved"]); err != nil {
			return err
		}
	case model.TypeMieru:
		switch str("transport") {
		case "TCP", "UDP":
		default:
			return errf("bad_transport", "mieru transport 只能是 TCP 或 UDP")
		}
		if !has("username") || !has("password") {
			return errf("missing_password", "mieru 缺少用户名或密码")
		}
	case model.TypeSSH:
		if !has("username") {
			return errf("missing_username", "SSH 缺少用户名")
		}
	case model.TypeSudoku:
		if !has("key") {
			return errf("missing_key", "Sudoku 缺少 key")
		}
	case model.TypeShadowQUIC:
		if !has("username") || !has("password") {
			return errf("missing_password", "ShadowQUIC 缺少用户名或密码")
		}
	case model.TypeMasque:
		if !has("private-key") || !has("public-key") {
			return errf("missing_key", "MASQUE 缺少 private-key 或 public-key")
		}
	case model.TypeOpenVPN:
		if !has("ca") {
			return errf("missing_ca", "OpenVPN 缺少 CA 证书（ca）")
		}
	case model.TypeZeroTier:
		if !has("network") {
			return errf("missing_network", "ZeroTier 缺少网络 ID（network）")
		}
	case model.TypeEasyTier:
		if !has("network-name") {
			return errf("missing_network", "EasyTier 缺少网络名称（network-name）")
		}
	}
	if ro, ok := p["reality-opts"].(map[string]any); ok {
		if pk, _ := ro["public-key"].(string); pk == "" {
			return errf("missing_reality_pbk", "Reality 缺少公钥（pbk）")
		}
	}
	return nil
}

func validateSS(c, password string) error {
	if c == "" {
		return errf("missing_cipher", "缺少加密方式")
	}
	if !isSSCipher(c) {
		return errf("bad_cipher", "不支持的 Shadowsocks 加密方式：%s", truncate(c, 40))
	}
	if strings.HasPrefix(c, "2022-") {
		want := 32
		if c == "2022-blake3-aes-128-gcm" || c == "2022-blake3-aes-128-ccm" {
			want = 16
		}
		for _, k := range strings.Split(password, ":") {
			b, err := base64.StdEncoding.DecodeString(k)
			if err != nil || len(b) != want {
				return errf("bad_key", "%s 的密钥必须是 %d 字节的 base64 编码", c, want)
			}
		}
	}
	if password == "" && c != "none" {
		return errf("missing_password", "缺少密码")
	}
	return nil
}

func peerCount(p map[string]any) int {
	l, _ := p["peers"].([]any)
	return len(l)
}

func validPortRange(s string) bool {
	a, b, ok := strings.Cut(s, "-")
	if !ok {
		return false
	}
	lo, ok1 := anyToInt(a)
	hi, ok2 := anyToInt(b)
	return ok1 && ok2 && lo >= 1 && hi <= 65535 && lo <= hi
}

// checkReserved accepts a 3-byte list or a base64 string (both forms are
// accepted by Mihomo).
func checkReserved(v any) error {
	switch t := v.(type) {
	case nil:
		return nil
	case string:
		if t == "" {
			return nil
		}
		if b, err := decodeBase64(t); err == nil && len(b) == 3 {
			return nil
		}
	case []any:
		if len(t) == 3 {
			ok := true
			for _, x := range t {
				if i, good := anyToIntLoose(x); !good || i < 0 || i > 255 {
					ok = false
				}
			}
			if ok {
				return nil
			}
		}
	}
	return errf("bad_reserved", "reserved 必须是 3 个 0-255 的数字，或其 base64 编码")
}

var ssrCiphers = map[string]bool{
	"none": true, "dummy": true, "rc4-md5": true,
	"aes-128-ctr": true, "aes-192-ctr": true, "aes-256-ctr": true,
	"aes-128-cfb": true, "aes-192-cfb": true, "aes-256-cfb": true,
	"chacha20": true, "chacha20-ietf": true, "xchacha20": true,
}

var ssrObfs = map[string]bool{
	"plain": true, "http_simple": true, "http_post": true, "random_head": true,
	"tls1.2_ticket_auth": true, "tls1.2_ticket_fastauth": true,
}

var ssrProtocols = map[string]bool{
	"origin": true, "auth_sha1_v4": true, "auth_aes128_md5": true, "auth_aes128_sha1": true,
	"auth_chain_a": true, "auth_chain_b": true,
}
