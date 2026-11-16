// Package config loads settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/clash-sub/clash-sub/internal/security"
)

// Config is the process configuration.
type Config struct {
	Listen         string
	DataDir        string
	AdminUser      string
	AdminPass      string
	PublicBaseURL  string
	SessionSecret  string
	LogLevel       slog.Level
	LogFormat      string // json | text
	TrustedProxies []netip.Prefix
	CookieSecure   string // auto | true | false

	// Latency test (real delay through the proxy, like Mihomo url-test).
	LatencyURL     string        // LATENCY_TEST_URL
	LatencyTimeout time.Duration // LATENCY_TIMEOUT_MS
	UnifiedDelay   bool          // LATENCY_UNIFIED_DELAY

	// Self-update from GitHub Releases. Root-owned env only, never the UI:
	// the root updater trusts these, not the sandboxed service.
	UpdateRepo  string // UPDATE_REPO, owner/name
	UpdateToken string // UPDATE_GITHUB_TOKEN, only for private repos

	Version string // set by main, not from env
}

func env(k, def string) string {
	if v, ok := os.LookupEnv(k); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return def
}

// Load reads the environment.
func Load() (*Config, error) {
	c := &Config{
		Listen:        env("APP_LISTEN", "127.0.0.1:8080"),
		DataDir:       env("APP_DATA_DIR", "./data"),
		AdminUser:     env("ADMIN_USER", "admin"),
		AdminPass:     os.Getenv("ADMIN_PASS"),
		PublicBaseURL: strings.TrimRight(env("PUBLIC_BASE_URL", ""), "/"),
		SessionSecret: os.Getenv("SESSION_SECRET"),
		LogFormat:     strings.ToLower(env("LOG_FORMAT", "json")),
		CookieSecure:  strings.ToLower(env("COOKIE_SECURE", "auto")),
		LatencyURL:    env("LATENCY_TEST_URL", "https://www.gstatic.com/generate_204"),
		UnifiedDelay:  strings.EqualFold(env("LATENCY_UNIFIED_DELAY", "false"), "true"),
		UpdateRepo:    env("UPDATE_REPO", "qaz69s/subs"),
		UpdateToken:   strings.TrimSpace(os.Getenv("UPDATE_GITHUB_TOKEN")),
	}
	if u, err := url.Parse(c.LatencyURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("LATENCY_TEST_URL 必须是 http(s) 地址")
	}
	ms, err := strconv.Atoi(env("LATENCY_TIMEOUT_MS", "5000"))
	if err != nil || ms < 500 || ms > 20000 {
		return nil, errors.New("LATENCY_TIMEOUT_MS 必须是 500~20000 之间的整数")
	}
	c.LatencyTimeout = time.Duration(ms) * time.Millisecond
	switch strings.ToLower(env("LOG_LEVEL", "info")) {
	case "debug":
		c.LogLevel = slog.LevelDebug
	case "warn", "warning":
		c.LogLevel = slog.LevelWarn
	case "error":
		c.LogLevel = slog.LevelError
	default:
		c.LogLevel = slog.LevelInfo
	}
	if _, _, err := net.SplitHostPort(c.Listen); err != nil {
		return nil, fmt.Errorf("APP_LISTEN 无效: %w", err)
	}
	if c.PublicBaseURL != "" {
		if err := ValidateBaseURL(c.PublicBaseURL); err != nil {
			return nil, fmt.Errorf("PUBLIC_BASE_URL: %w", err)
		}
	}
	tp := env("TRUSTED_PROXIES", "127.0.0.1/8,::1/128")
	p, err := security.ParsePrefixes(tp)
	if err != nil {
		return nil, fmt.Errorf("TRUSTED_PROXIES 无效: %w", err)
	}
	c.TrustedProxies = p
	if c.SessionSecret != "" && len(c.SessionSecret) < 32 {
		return nil, errors.New("SESSION_SECRET 至少需要 32 个字符")
	}
	switch c.CookieSecure {
	case "auto", "true", "false":
	default:
		return nil, errors.New("COOKIE_SECURE 只能是 auto、true 或 false")
	}
	return c, nil
}

// ValidateBaseURL checks a public base URL (scheme + host, optional path).
func ValidateBaseURL(s string) error {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("必须是 http(s)://域名 形式")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("不能包含用户信息、查询参数或锚点")
	}
	return nil
}
