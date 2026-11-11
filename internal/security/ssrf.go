package security

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"syscall"
	"time"
)

// ErrBlockedAddress is returned when a fetch would reach a forbidden address.
var ErrBlockedAddress = errors.New("目标地址属于内网/回环/链路本地等受限范围，已拒绝")

var blockedPrefixes = func() []netip.Prefix {
	var out []netip.Prefix
	for _, s := range []string{
		"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16",
		"172.16.0.0/12", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "192.168.0.0/16",
		"198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4",
		"255.255.255.255/32",
		"::/128", "::1/128", "::ffff:0:0/96", "64:ff9b::/96", "64:ff9b:1::/48", "100::/64",
		"2001::/32", "2001:db8::/32", "2002::/16", "fc00::/7", "fe80::/10", "fec0::/10", "ff00::/8",
	} {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}()

// IsPublicAddr reports whether a is a globally routable unicast address.
func IsPublicAddr(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsValid() || a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() ||
		a.IsMulticast() || a.IsUnspecified() || a.IsInterfaceLocalMulticast() {
		return false
	}
	for _, p := range blockedPrefixes {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

// Fetcher downloads remote subscriptions with SSRF protection: every
// connection (including those made for redirects, and after DNS
// resolution) is checked in the dialer's Control hook, so DNS rebinding
// cannot bypass it.
type Fetcher struct {
	Client   *http.Client
	MaxBytes int64
	// AllowPrivate disables the address check (tests only).
	AllowPrivate bool
}

// NewFetcher returns a fetcher with the given timeout and body cap.
func NewFetcher(timeout time.Duration, maxBytes int64) *Fetcher {
	f := &Fetcher{MaxBytes: maxBytes}
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
		Control: func(network, address string, _ syscall.RawConn) error {
			if f.AllowPrivate {
				return nil
			}
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			a, err := netip.ParseAddr(host)
			if err != nil || !IsPublicAddr(a) {
				return fmt.Errorf("%w (%s)", ErrBlockedAddress, host)
			}
			return nil
		},
	}
	tr := &http.Transport{
		Proxy:                 nil, // never route through env proxies: the check must see the real target
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          4,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: timeout,
	}
	f.Client = &http.Client{
		Transport: tr,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("重定向次数过多")
			}
			return checkURL(req.URL)
		},
	}
	return f
}

func checkURL(u *url.URL) error {
	if u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("只允许 http/https 协议")
	}
	if u.User != nil {
		return errors.New("URL 不允许包含用户名密码")
	}
	if u.Hostname() == "" {
		return errors.New("URL 缺少主机名")
	}
	return nil
}

// ValidateURL checks that raw is an acceptable remote subscription URL.
func ValidateURL(raw string) (*url.URL, error) {
	if len(raw) > 2048 {
		return nil, errors.New("URL 过长")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, errors.New("URL 格式错误")
	}
	if err := checkURL(u); err != nil {
		return nil, err
	}
	if a, err := netip.ParseAddr(u.Hostname()); err == nil && !IsPublicAddr(a) {
		return nil, ErrBlockedAddress
	}
	return u, nil
}

// Fetch GETs raw and returns at most MaxBytes of the body.
func (f *Fetcher) Fetch(ctx context.Context, raw, userAgent string) ([]byte, error) {
	u, err := ValidateURL(raw)
	if err != nil && !(f.AllowPrivate && errors.Is(err, ErrBlockedAddress)) {
		return nil, err
	}
	if u == nil {
		u, _ = url.Parse(raw)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "*/*")
	resp, err := f.Client.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) && errors.Is(ue.Err, ErrBlockedAddress) {
			return nil, ErrBlockedAddress
		}
		if errors.Is(err, ErrBlockedAddress) {
			return nil, ErrBlockedAddress
		}
		return nil, fmt.Errorf("请求失败：%w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("远程返回 HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > f.MaxBytes {
		return nil, fmt.Errorf("响应过大（超过 %d MB）", f.MaxBytes>>20)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, f.MaxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("读取响应失败：%w", err)
	}
	if int64(len(b)) > f.MaxBytes {
		return nil, fmt.Errorf("响应过大（超过 %d MB）", f.MaxBytes>>20)
	}
	return b, nil
}
