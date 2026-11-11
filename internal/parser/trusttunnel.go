package parser

import (
	"bytes"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/pem"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/clash-sub/clash-sub/internal/model"
)

// TrustTunnel deep links: tt://?<base64url(TLV payload)> as specified in
// TrustTunnel/TrustTunnel DEEP_LINK.md (format version 2). Tag and length
// are QUIC variable-length integers (RFC 9000 §16).
const (
	ttVersion        = 0x00
	ttHostname       = 0x01
	ttAddresses      = 0x02
	ttCustomSNI      = 0x03
	ttUsername       = 0x05
	ttPassword       = 0x06
	ttSkipVerify     = 0x07
	ttCertificate    = 0x08
	ttUpstream       = 0x09
	ttName           = 0x0C
	ttSubscription   = 0x0E
	ttMaxVersion     = 2
	ttUpstreamHTTP3  = 2
	ttDefaultPortTLS = 443
)

func readVarint(b []byte) (uint64, int, bool) {
	if len(b) == 0 {
		return 0, 0, false
	}
	n := 1 << (b[0] >> 6)
	if len(b) < n {
		return 0, 0, false
	}
	v := uint64(b[0] & 0x3f)
	for i := 1; i < n; i++ {
		v = v<<8 | uint64(b[i])
	}
	return v, n, true
}

func appendVarint(dst []byte, v uint64) []byte {
	switch {
	case v < 1<<6:
		return append(dst, byte(v))
	case v < 1<<14:
		return binary.BigEndian.AppendUint16(dst, uint16(v)|0x4000)
	case v < 1<<30:
		return binary.BigEndian.AppendUint32(dst, uint32(v)|0x80000000)
	}
	return binary.BigEndian.AppendUint64(dst, v|0xC000000000000000)
}

func parseTrustTunnel(link string) (*model.Node, error) {
	body := strings.TrimSpace(link[len("tt://"):])
	frag := ""
	if i := strings.IndexByte(body, '#'); i >= 0 {
		frag, body = body[i+1:], body[:i]
	}
	body = strings.TrimPrefix(strings.TrimPrefix(body, "/"), "?")
	raw, err := decodeBase64(body)
	if err != nil || len(raw) == 0 {
		return nil, errf("bad_base64", "tt:// 链接的 base64url 内容无法解码")
	}
	var (
		version              uint64
		hostname, sni, name  string
		user, pass           string
		addrs                []string
		skip, http3, hasSubs bool
		certs                []byte
	)
	for len(raw) > 0 {
		tag, n1, ok := readVarint(raw)
		if !ok {
			return nil, errf("bad_payload", "tt:// 载荷格式错误（标签截断）")
		}
		l, n2, ok := readVarint(raw[n1:])
		if !ok || uint64(len(raw)-n1-n2) < l {
			return nil, errf("bad_payload", "tt:// 载荷格式错误（长度越界）")
		}
		val := raw[n1+n2 : n1+n2+int(l)]
		raw = raw[n1+n2+int(l):]
		switch tag {
		case ttVersion:
			version, _, _ = readVarint(val)
		case ttHostname:
			hostname = string(val)
		case ttAddresses:
			addrs = append(addrs, string(val))
		case ttCustomSNI:
			sni = string(val)
		case ttUsername:
			user = string(val)
		case ttPassword:
			pass = string(val)
		case ttSkipVerify:
			skip = len(val) == 1 && val[0] == 1
		case ttCertificate:
			certs = val
		case ttUpstream:
			v, _, _ := readVarint(val)
			http3 = v == ttUpstreamHTTP3
		case ttName:
			name = string(val)
		case ttSubscription:
			hasSubs = true
		}
		// Unknown tags (and has_ipv6, anti_dpi, client_random_*, dns
		// upstreams, which Mihomo has no option for) are ignored as the
		// spec requires.
	}
	if version > ttMaxVersion {
		return nil, errf("bad_version", "tt:// 链接版本 %d 过新（最高支持 %d）", version, ttMaxVersion)
	}
	if len(addrs) == 0 || hostname == "" {
		if hasSubs {
			return nil, errf("subscription_only", "该 tt:// 链接只包含订阅地址，没有可用的服务器参数")
		}
		return nil, errf("missing_fields", "tt:// 链接缺少 hostname 或 addresses")
	}
	host, port, err := hostPortDefault(addrs[0], ttDefaultPortTLS)
	if err != nil {
		return nil, err
	}
	p := map[string]any{"udp": true}
	if user != "" {
		p["username"] = user
	}
	if pass != "" {
		p["password"] = pass
	}
	if sni == "" {
		sni = hostname
	}
	if sni != host {
		p["sni"] = sni
	}
	if skip {
		p["skip-cert-verify"] = true
	}
	if http3 {
		p["quic"] = true
	}
	if len(certs) > 0 {
		pemText, err := derChainToPEM(certs)
		if err != nil {
			return nil, err
		}
		p["certificate"] = pemText
	}
	if name == "" && frag != "" {
		if f, err := url.PathUnescape(frag); err == nil {
			name = f
		}
	}
	if name == "" {
		name = hostname
	}
	return &model.Node{Name: name, Type: model.TypeTrustTunnel, Server: host, Port: port, Params: p}, nil
}

func derChainToPEM(der []byte) (string, error) {
	certs, err := x509.ParseCertificates(der)
	if err != nil || len(certs) == 0 {
		return "", errf("bad_certificate", "tt:// 链接中的证书无法解析")
	}
	var buf bytes.Buffer
	for _, c := range certs {
		_ = pem.Encode(&buf, &pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})
	}
	return buf.String(), nil
}

func pemToDER(s string) []byte {
	var out []byte
	rest := []byte(s)
	for {
		var b *pem.Block
		b, rest = pem.Decode(rest)
		if b == nil {
			break
		}
		if b.Type == "CERTIFICATE" {
			out = append(out, b.Bytes...)
		}
	}
	return out
}

func encodeTrustTunnel(n *model.Node) (string, error) {
	p := n.Params
	var buf []byte
	put := func(tag uint64, val []byte) {
		buf = appendVarint(buf, tag)
		buf = appendVarint(buf, uint64(len(val)))
		buf = append(buf, val...)
	}
	put(ttVersion, appendVarint(nil, ttMaxVersion))
	host := pstr(p, "sni")
	if host == "" {
		host = n.Server
	}
	put(ttHostname, []byte(host))
	put(ttAddresses, []byte(net.JoinHostPort(n.Server, strconv.Itoa(n.Port))))
	if u := pstr(p, "username"); u != "" {
		put(ttUsername, []byte(u))
	}
	if pw := pstr(p, "password"); pw != "" {
		put(ttPassword, []byte(pw))
	}
	if pbool(p, "skip-cert-verify") {
		put(ttSkipVerify, []byte{1})
	}
	if c := pstr(p, "certificate"); c != "" {
		if der := pemToDER(c); len(der) > 0 {
			put(ttCertificate, der)
		}
	}
	if pbool(p, "quic") {
		put(ttUpstream, appendVarint(nil, ttUpstreamHTTP3))
	}
	if n.Name != "" {
		put(ttName, []byte(n.Name))
	}
	return "tt://?" + base64.RawURLEncoding.EncodeToString(buf), nil
}
