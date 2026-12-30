// Package parser converts proxy share links (vmess://, vless://, trojan://,
// ss://, ssr://, hysteria://, hysteria2:// / hy2://, tuic://, anytls://,
// wireguard:// / wg://, socks5:// / socks://, http(s)://, snell://,
// mierus://, ssh://, sudoku://, tt://) and Clash/Mihomo YAML proxy lists
// into structured nodes, and encodes nodes back into share links.
package parser

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/clash-sub/clash-sub/internal/model"
)

// MaxLineLen bounds a single share link (tt:// links may embed a
// certificate chain, so this is above the 8 KiB the TrustTunnel spec asks
// implementations to handle).
const MaxLineLen = 16384

// MaxNameLen bounds a node name (in runes).
const MaxNameLen = 128

// Error is a parse failure with a stable code and a human readable reason.
type Error struct {
	Code   string `json:"code"`
	Reason string `json:"reason"`
}

func (e *Error) Error() string { return e.Reason }

func errf(code, format string, a ...any) *Error {
	return &Error{Code: code, Reason: fmt.Sprintf(format, a...)}
}

// LineError describes a failed line of a batch import.
type LineError struct {
	Line   int    `json:"line"`
	Code   string `json:"code"`
	Reason string `json:"reason"`
	Text   string `json:"text"`
}

// Result is the outcome of parsing a multi-line text.
type Result struct {
	Nodes  []*model.Node
	Failed []LineError
}

// ParseText parses one share link per line. Blank lines and lines starting
// with '#' or '//' are ignored. A failing line never aborts the batch.
func ParseText(text string) Result {
	var res Result
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		n, err := ParseLink(line)
		if err != nil {
			var pe *Error
			if !errors.As(err, &pe) {
				pe = &Error{Code: "invalid", Reason: err.Error()}
			}
			res.Failed = append(res.Failed, LineError{Line: i + 1, Code: pe.Code, Reason: pe.Reason, Text: truncate(line, 120)})
			continue
		}
		res.Nodes = append(res.Nodes, n)
	}
	return res
}

// ParseLink parses one share link.
func ParseLink(link string) (*model.Node, error) {
	link = strings.TrimSpace(link)
	if link == "" {
		return nil, errf("empty", "空行")
	}
	if len(link) > MaxLineLen {
		return nil, errf("too_long", "链接过长（超过 %d 字节）", MaxLineLen)
	}
	if !utf8.ValidString(link) {
		return nil, errf("invalid_utf8", "包含非法字符（非 UTF-8）")
	}
	idx := strings.Index(link, "://")
	if idx <= 0 {
		return nil, errf("no_scheme", "无法识别的链接格式（缺少协议前缀，如 vmess://）")
	}
	scheme := strings.ToLower(link[:idx])
	var (
		n   *model.Node
		err error
	)
	switch scheme {
	case "vmess":
		n, err = parseVmess(link)
	case "vless":
		n, err = parseVless(link)
	case "trojan":
		n, err = parseTrojan(link)
	case "ss":
		n, err = parseSS(link)
	case "hysteria2", "hy2":
		n, err = parseHysteria2(link)
	case "tuic":
		n, err = parseTUIC(link)
	case "juicity":
		n, err = parseJuicity(link)
	case "tsubasa":
		n, err = parseTsubasa(link)
	case "tidal":
		n, err = parseTidal(link)
	case "anytls":
		n, err = parseAnyTLS(link)
	case "ssr":
		n, err = parseSSR(link)
	case "hysteria", "hy":
		n, err = parseHysteria(link)
	case "wireguard", "wg":
		n, err = parseWireGuard(link)
	case "socks", "socks5", "socks5h":
		n, err = parseSocks(link)
	case "http", "https":
		n, err = parseHTTPProxy(link)
	case "snell":
		n, err = parseSnell(link)
	case "mierus":
		n, err = parseMieru(link)
	case "ssh":
		n, err = parseSSH(link)
	case "sudoku":
		n, err = parseSudoku(link)
	case "tt":
		n, err = parseTrustTunnel(link)
	case "mieru":
		return nil, errf("unsupported_scheme", "mieru:// 是 protobuf 二进制分享格式，暂不支持；请在 mieru 客户端导出 mierus:// 简单链接，或使用 Clash YAML 导入")
	case "vpn":
		return nil, errf("unsupported_scheme", "vpn://（AmneziaVPN）分享格式暂不支持；请导入 wireguard:// 链接或 Clash YAML（amnezia-wg-option）")
	case "socks4", "socks4a":
		return nil, errf("unsupported_scheme", "Mihomo 不支持 SOCKS4 出站，请使用 socks5")
	default:
		return nil, errf("unsupported_scheme", "不支持的协议：%s", truncate(scheme, 20))
	}
	if err != nil {
		return nil, err
	}
	n.Raw = link
	n.Enabled = true
	if n.Tags == nil {
		n.Tags = []string{}
	}
	if err := Validate(n); err != nil {
		return nil, err
	}
	return n, nil
}

func defaultName(n *model.Node) string {
	if n.Server == "" {
		return n.Type
	}
	return fmt.Sprintf("%s-%s:%d", n.Type, n.Server, n.Port)
}

func validateHost(h string) error {
	if h == "" {
		return errf("missing_server", "缺少服务器地址")
	}
	if len(h) > 253 {
		return errf("bad_server", "服务器地址过长")
	}
	if net.ParseIP(h) != nil {
		return nil
	}
	for _, r := range h {
		if !(r == '-' || r == '.' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r > 127) {
			return errf("bad_server", "服务器地址包含非法字符：%q", truncate(h, 60))
		}
	}
	return nil
}

// splitHostPort parses "host:port" including bracketed IPv6.
func splitHostPort(hp string) (string, int, error) {
	host, ps, err := net.SplitHostPort(hp)
	if err != nil {
		return "", 0, errf("bad_address", "服务器地址或端口格式错误：%s", truncate(hp, 60))
	}
	p, err := strconv.Atoi(ps)
	if err != nil {
		return "", 0, errf("bad_port", "端口不是数字：%s", truncate(ps, 20))
	}
	return host, p, nil
}

// parseURL parses a standard scheme://userinfo@host:port?query#fragment link.
func parseURL(link string) (*url.URL, string, int, error) { return parseURLDefault(link, 0) }

// parseURLDefault is parseURL with a default port (0 = port required).
func parseURLDefault(link string, defPort int) (*url.URL, string, int, error) {
	u, err := url.Parse(link)
	if err != nil {
		return nil, "", 0, errf("bad_url", "链接格式错误：%s", cleanURLErr(err))
	}
	if u.Host == "" {
		return nil, "", 0, errf("missing_server", "缺少服务器地址")
	}
	host := u.Hostname()
	ps := u.Port()
	if ps == "" {
		if defPort > 0 {
			return u, host, defPort, nil
		}
		return nil, "", 0, errf("missing_port", "缺少端口")
	}
	p, err := strconv.Atoi(ps)
	if err != nil {
		return nil, "", 0, errf("bad_port", "端口不是数字：%s", truncate(ps, 20))
	}
	return u, host, p, nil
}

func cleanURLErr(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err.Error()
	}
	return err.Error()
}

// fragmentName returns the decoded #fragment.
func fragmentName(u *url.URL) string {
	if u.Fragment != "" {
		return strings.TrimSpace(u.Fragment)
	}
	if u.RawFragment != "" {
		if s, err := url.PathUnescape(u.RawFragment); err == nil {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

// decodeBase64 accepts std/url alphabets with or without padding.
func decodeBase64(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	s = strings.NewReplacer("\n", "", "\r", "", " ", "").Replace(s)
	s = strings.TrimRight(s, "=")
	if b, err := base64.RawStdEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.RawURLEncoding.DecodeString(s)
}

func truthy(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

func splitList(s string) []any {
	var out []any
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// transportOpts fills network-specific options shared by vmess/vless/trojan.
// network is the v2ray "type"/"net" value.
func transportOpts(p map[string]any, network, host, path, serviceName, headerType string) error {
	switch network {
	case "", "tcp", "raw":
		if headerType == "http" {
			p["network"] = "http"
			o := map[string]any{"method": "GET"}
			if path != "" {
				o["path"] = []any{path}
			} else {
				o["path"] = []any{"/"}
			}
			if host != "" {
				o["headers"] = map[string]any{"Host": splitList(host)}
			}
			p["http-opts"] = o
		} else {
			p["network"] = "tcp"
		}
	case "ws", "httpupgrade":
		p["network"] = "ws"
		o := map[string]any{}
		if path != "" {
			o["path"] = path
		} else {
			o["path"] = "/"
		}
		if host != "" {
			o["headers"] = map[string]any{"Host": host}
		}
		if network == "httpupgrade" {
			o["v2ray-http-upgrade"] = true
		}
		p["ws-opts"] = o
	case "grpc":
		p["network"] = "grpc"
		sn := serviceName
		if sn == "" {
			sn = path
		}
		p["grpc-opts"] = map[string]any{"grpc-service-name": sn}
	case "h2", "http":
		p["network"] = "h2"
		o := map[string]any{}
		if path != "" {
			o["path"] = path
		} else {
			o["path"] = "/"
		}
		if host != "" {
			o["host"] = splitList(host)
		}
		p["h2-opts"] = o
	case "xhttp", "splithttp":
		p["network"] = "xhttp"
		o := map[string]any{}
		if path != "" {
			o["path"] = path
		}
		if host != "" {
			o["host"] = host
		}
		p["xhttp-opts"] = o
	case "quic", "kcp", "mkcp":
		return errf("unsupported_network", "不支持的传输方式：%s", network)
	default:
		return errf("unsupported_network", "未知的传输方式：%s", truncate(network, 20))
	}
	return nil
}
