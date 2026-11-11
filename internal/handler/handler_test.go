package handler

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/clash-sub/clash-sub/internal/config"
	"github.com/clash-sub/clash-sub/internal/security"
	"github.com/clash-sub/clash-sub/internal/service"
	"github.com/clash-sub/clash-sub/internal/store"
)

type env struct {
	t      *testing.T
	app    *service.App
	srv    *Server
	h      http.Handler
	cookie *http.Cookie
}

func newEnv(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	cfg := &config.Config{AdminUser: "admin", AdminPass: "s3cret-pass", PublicBaseURL: "https://sub.example.com", TrustedProxies: security.DefaultTrusted(), CookieSecure: "auto"}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	app, err := service.New(context.Background(), st, cfg, log)
	if err != nil {
		t.Fatal(err)
	}
	app.Start()
	t.Cleanup(app.Stop)
	srv := New(app, cfg, log, nil)
	return &env{t: t, app: app, srv: srv, h: srv.Routes()}
}

type resp struct {
	code int
	hdr  http.Header
	body []byte
}

func (r resp) json(t *testing.T, v any) {
	t.Helper()
	if err := json.Unmarshal(r.body, v); err != nil {
		t.Fatalf("decode %s: %v", r.body, err)
	}
}

func (e *env) do(method, path string, body any, mods ...func(*http.Request)) resp {
	e.t.Helper()
	var rd io.Reader
	if body != nil {
		if s, ok := body.(string); ok {
			rd = strings.NewReader(s)
		} else {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		}
	}
	req := httptest.NewRequest(method, path, rd)
	req.RemoteAddr = "203.0.113.9:5555"
	if method != http.MethodGet {
		req.Header.Set(CSRFHeader, CSRFValue)
	}
	if e.cookie != nil {
		req.AddCookie(e.cookie)
	}
	for _, m := range mods {
		m(req)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return resp{code: rec.Code, hdr: rec.Header(), body: rec.Body.Bytes()}
}

func (e *env) login() {
	e.t.Helper()
	r := e.do("POST", "/api/auth/login", map[string]string{"username": "admin", "password": "s3cret-pass"})
	if r.code != 200 {
		e.t.Fatalf("login: %d %s", r.code, r.body)
	}
	for _, c := range (&http.Response{Header: r.hdr}).Cookies() {
		if c.Name == sessionCookie {
			if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode {
				e.t.Fatalf("cookie attributes: %+v", c)
			}
			e.cookie = c
		}
	}
	if e.cookie == nil {
		e.t.Fatal("no session cookie")
	}
}

const links = `vless://b831381d-6324-4d53-ad4f-8cda48b30811@1.2.3.4:443?encryption=none&security=reality&sni=www.microsoft.com&fp=chrome&pbk=Z84J2IelR9ch3k8VtlVhhs5ycBUlXA7wHBWcBrjqnAw&sid=6b&type=tcp#🇯🇵 日本 Reality
trojan://password123@sg.example.com:443?sni=sg.example.com#🇸🇬 新加坡 Trojan
not-a-link
hy2://letmein@hk.example.com:443?sni=hk.example.com#🇭🇰 香港 Hy2
trojan://password123@sg.example.com:443?sni=sg.example.com#🇸🇬 新加坡 Trojan`

func TestFullFlow(t *testing.T) {
	e := newEnv(t)
	if r := e.do("GET", "/healthz", nil); r.code != 200 {
		t.Fatalf("healthz %d", r.code)
	}
	if r := e.do("GET", "/api/nodes", nil); r.code != 401 {
		t.Fatalf("unauthenticated should be 401, got %d", r.code)
	}
	e.login()

	// CSRF header required.
	r := e.do("POST", "/api/nodes/import", map[string]any{"text": links}, func(r *http.Request) { r.Header.Del(CSRFHeader) })
	if r.code != 403 {
		t.Fatalf("missing CSRF header should be 403, got %d", r.code)
	}

	// Import with per-line errors.
	r = e.do("POST", "/api/nodes/import", map[string]any{"text": links})
	var imp struct {
		OK []struct {
			ID   int64
			Name string
		}
		Failed []struct {
			Line   int
			Reason string
		}
	}
	r.json(t, &imp)
	if len(imp.OK) != 4 || len(imp.Failed) != 1 || imp.Failed[0].Line != 3 || imp.Failed[0].Reason == "" {
		t.Fatalf("import: %s", r.body)
	}
	if imp.OK[3].Name != "🇸🇬 新加坡 Trojan 2" {
		t.Fatalf("dedupe name: %q", imp.OK[3].Name)
	}

	// Create subscription.
	r = e.do("POST", "/api/subs", map[string]any{"name": "手机", "traffic_total": 107374182400, "traffic_used": 1073741824, "expire_at": "2099-01-01T00:00:00Z"})
	if r.code != 201 {
		t.Fatalf("create sub: %d %s", r.code, r.body)
	}
	var sub struct {
		ID    int64
		Token string
		URL   string
	}
	r.json(t, &sub)
	if len(sub.Token) < 32 || sub.URL != "https://sub.example.com/s/"+sub.Token {
		t.Fatalf("token/url: %+v", sub)
	}

	// Fetch subscription.
	r = e.do("GET", "/s/"+sub.Token, nil, func(r *http.Request) { r.Header.Set("User-Agent", "clash-verge/v2") })
	if r.code != 200 {
		t.Fatalf("fetch: %d", r.code)
	}
	for k, want := range map[string]string{
		"Content-Type":            "text/yaml; charset=utf-8",
		"Profile-Update-Interval": "24",
		"Cache-Control":           "no-store",
		"Subscription-Userinfo":   "upload=0; download=1073741824; total=107374182400; expire=4070908800",
		"Content-Disposition":     "attachment; filename*=UTF-8''%E6%89%8B%E6%9C%BA.yaml",
		"X-Robots-Tag":            "noindex, nofollow, noarchive",
		"X-Content-Type-Options":  "nosniff",
		"X-Frame-Options":         "DENY",
		"Referrer-Policy":         "no-referrer",
	} {
		if got := r.hdr.Get(k); got != want {
			t.Errorf("header %s = %q want %q", k, got, want)
		}
	}
	body1 := string(r.body)
	if !strings.Contains(body1, "日本 Reality") || !strings.Contains(body1, "public-key: Z84J2") {
		t.Fatalf("missing nodes:\n%s", body1)
	}

	// base64 override.
	r = e.do("GET", "/s/"+sub.Token+"?target=base64", nil)
	dec, err := base64.StdEncoding.DecodeString(string(r.body))
	if err != nil || strings.Count(string(dec), "\n") != 4 || r.hdr.Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatalf("base64: %v %q", err, dec)
	}
	if r := e.do("GET", "/s/"+sub.Token+"?target=evil", nil); r.code != 400 {
		t.Fatalf("bad target: %d", r.code)
	}
	if r := e.do("GET", "/s/"+sub.Token+"?target=singbox", nil); r.code != 400 {
		t.Fatalf("singbox target should be gone: %d", r.code)
	}

	// Modify a node -> content changes immediately (cache invalidated).
	r = e.do("PATCH", fmt.Sprintf("/api/nodes/%d", imp.OK[1].ID), map[string]any{"name": "Renamed SG", "port": 8443})
	if r.code != 200 {
		t.Fatalf("patch node: %d %s", r.code, r.body)
	}
	body2 := string(e.do("GET", "/s/"+sub.Token, nil).body)
	if body2 == body1 || !strings.Contains(body2, "Renamed SG") || !strings.Contains(body2, "port: 8443") {
		t.Fatal("content did not change after node update")
	}

	// Disable a node -> gone.
	e.do("POST", "/api/nodes/batch", map[string]any{"ids": []int64{imp.OK[2].ID}, "action": "disable"})
	if strings.Contains(string(e.do("GET", "/s/"+sub.Token, nil).body), "香港 Hy2") {
		t.Fatal("disabled node still present")
	}

	// Template change -> content changes.
	r = e.do("POST", "/api/templates", map[string]any{"name": "mine", "content": "mode: rule\nproxy-groups:\n  - name: PROXY\n    type: select\n    proxies: ['{{ALL}}']\nrules:\n  - MATCH,PROXY\n"})
	if r.code != 201 {
		t.Fatalf("create tpl: %d %s", r.code, r.body)
	}
	var tpl struct{ ID int64 }
	r.json(t, &tpl)
	// Configs are independent: the subscription keeps serving nodes only.
	e.do("PATCH", fmt.Sprintf("/api/subs/%d", sub.ID), map[string]any{"template_id": tpl.ID})
	if body3 := string(e.do("GET", "/s/"+sub.Token, nil).body); strings.Contains(body3, "name: PROXY") {
		t.Fatalf("subscription must not use configs:\n%s", body3)
	}
	e.do("PATCH", fmt.Sprintf("/api/templates/%d", tpl.ID), map[string]any{"content": "mode: global\nproxy-groups:\n  - name: PROXY2\n    type: select\n    proxies: ['{{ALL}}']\n"})
	// Invalid template is rejected with line numbers.
	r = e.do("PATCH", fmt.Sprintf("/api/templates/%d", tpl.ID), map[string]any{"content": "a: [\n"})
	var terr struct {
		Code   string
		Issues []struct{ Line int }
	}
	r.json(t, &terr)
	if r.code != 400 || terr.Code != "invalid_template" || len(terr.Issues) == 0 || terr.Issues[0].Line == 0 {
		t.Fatalf("invalid template: %d %s", r.code, r.body)
	}
	// Configs are not tied to subscriptions, so they delete freely.
	if r := e.do("DELETE", fmt.Sprintf("/api/templates/%d", tpl.ID), nil); r.code != 200 {
		t.Fatalf("delete config: %d", r.code)
	}

	// Preview.
	r = e.do("GET", fmt.Sprintf("/api/subs/%d/preview", sub.ID), nil)
	var pv struct{ Content string }
	r.json(t, &pv)
	if !strings.Contains(pv.Content, "proxies:") || strings.Contains(pv.Content, "PROXY2") {
		t.Fatal("preview mismatch")
	}

	// Reset token -> old link 404 immediately.
	old := sub.Token
	r = e.do("POST", fmt.Sprintf("/api/subs/%d/reset-token", sub.ID), nil)
	r.json(t, &sub)
	if sub.Token == old {
		t.Fatal("token unchanged")
	}
	if r := e.do("GET", "/s/"+old, nil); r.code != 404 {
		t.Fatalf("old token should 404, got %d", r.code)
	}
	if r := e.do("GET", "/s/"+sub.Token, nil); r.code != 200 {
		t.Fatalf("new token: %d", r.code)
	}

	// Disabled -> 404 (same as nonexistent).
	e.do("PATCH", fmt.Sprintf("/api/subs/%d", sub.ID), map[string]any{"enabled": false})
	if r := e.do("GET", "/s/"+sub.Token, nil); r.code != 404 {
		t.Fatalf("disabled should 404, got %d", r.code)
	}
	e.do("PATCH", fmt.Sprintf("/api/subs/%d", sub.ID), map[string]any{"enabled": true, "expire_at": "2001-01-01T00:00:00Z"})
	r = e.do("GET", "/s/"+sub.Token, nil)
	if r.code != 200 || !strings.Contains(string(r.body), "订阅已过期") || strings.Contains(string(r.body), "Reality") {
		t.Fatalf("expired: %d %s", r.code, r.body)
	}
	// expire_at null clears.
	e.do("PATCH", fmt.Sprintf("/api/subs/%d", sub.ID), map[string]any{"expire_at": nil})
	if r := e.do("GET", "/s/"+sub.Token, nil); strings.Contains(string(r.body), "订阅已过期") || strings.Contains(r.hdr.Get("Subscription-Userinfo"), "expire") {
		t.Fatal("expire_at null did not clear")
	}

	// Unknown token.
	if r := e.do("GET", "/s/"+strings.Repeat("A", 43), nil); r.code != 404 {
		t.Fatalf("unknown token: %d", r.code)
	}

	// Access logs & stats.
	e.app.FlushLogs()
	r = e.do("GET", "/api/stats", nil)
	var st struct {
		NodesTotal int `json:"nodes_total"`
		Pulls24h   int `json:"pulls_24h"`
		Recent     []struct{ IP string }
	}
	r.json(t, &st)
	if st.NodesTotal != 4 || st.Pulls24h < 5 || len(st.Recent) == 0 || st.Recent[0].IP != "203.0.113.9" {
		t.Fatalf("stats: %s", r.body)
	}

	// Backup round trip.
	r = e.do("GET", "/api/export", nil)
	backup := r.body
	e.do("POST", "/api/nodes/batch", map[string]any{"ids": []int64{imp.OK[0].ID}, "action": "delete"})
	r = e.do("POST", "/api/import", string(backup))
	if r.code != 200 {
		t.Fatalf("import: %d %s", r.code, r.body)
	}
	if r := e.do("GET", "/s/"+sub.Token, nil); r.code != 200 || !strings.Contains(string(r.body), "日本 Reality") {
		t.Fatalf("after restore: %d", r.code)
	}

	// Password change revokes other sessions.
	first := e.cookie
	e.login()
	second := e.cookie
	e.cookie = second
	if r := e.do("POST", "/api/auth/password", map[string]string{"old_password": "s3cret-pass", "new_password": "an0ther-pass"}); r.code != 200 {
		t.Fatalf("change pw: %d %s", r.code, r.body)
	}
	if r := e.do("GET", "/api/auth/me", nil); r.code != 200 {
		t.Fatal("current session should survive password change")
	}
	e.cookie = first
	if r := e.do("GET", "/api/auth/me", nil); r.code != 401 {
		t.Fatal("other session should be revoked")
	}
	e.cookie = second
	e.do("POST", "/api/auth/logout", nil)
	if r := e.do("GET", "/api/auth/me", nil); r.code != 401 {
		t.Fatal("logout should revoke session")
	}
}

func TestLoginRateLimitAndLockout(t *testing.T) {
	e := newEnv(t)
	bad := map[string]string{"username": "admin", "password": "wrong-password"}
	var codes []int
	for i := 0; i < 6; i++ {
		codes = append(codes, e.do("POST", "/api/auth/login", bad).code)
	}
	if codes[4] != 401 || codes[5] != 429 {
		t.Fatalf("per-minute limit: %v", codes)
	}
	// Lockout after 10 failures (simulate passing minutes by using the guard directly).
	g := security.NewLoginGuard(5, 10, 15*time.Minute)
	for i := 0; i < 9; i++ {
		if g.Fail("1.1.1.1") {
			t.Fatal("locked too early")
		}
	}
	if !g.Fail("1.1.1.1") {
		t.Fatal("should lock on 10th failure")
	}
	if ok, d := g.Check("1.1.1.1"); ok || d < 14*time.Minute {
		t.Fatalf("should be locked ~15m: %v %v", ok, d)
	}
}

func TestSubRateLimit(t *testing.T) {
	e := newEnv(t)
	var last int
	for i := 0; i < 61; i++ {
		last = e.do("GET", "/s/"+strings.Repeat("x", 43), nil).code
	}
	if last != 429 {
		t.Fatalf("61st request should be 429, got %d", last)
	}
	// Another IP is unaffected.
	r := e.do("GET", "/s/"+strings.Repeat("x", 43), nil, func(r *http.Request) { r.RemoteAddr = "198.51.100.7:1" })
	if r.code != 404 {
		t.Fatalf("other ip: %d", r.code)
	}
}

func TestClientIPTrust(t *testing.T) {
	c := &security.ClientIP{Trusted: security.DefaultTrusted()}
	mk := func(remote, xff, xri string) string {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = remote
		if xff != "" {
			r.Header.Set("X-Forwarded-For", xff)
		}
		if xri != "" {
			r.Header.Set("X-Real-IP", xri)
		}
		ip, _ := c.FromRequest(r)
		return ip
	}
	if got := mk("8.8.8.8:1", "1.2.3.4", "5.6.7.8"); got != "8.8.8.8" {
		t.Fatalf("untrusted peer must not be able to spoof: %s", got)
	}
	if got := mk("127.0.0.1:1", "", "5.6.7.8"); got != "5.6.7.8" {
		t.Fatalf("X-Real-IP from loopback: %s", got)
	}
	if got := mk("127.0.0.1:1", "6.6.6.6, 9.9.9.9", ""); got != "9.9.9.9" {
		t.Fatalf("right-most XFF from loopback: %s", got)
	}
	if got := mk("[::1]:1", "spoof, 9.9.9.9, 127.0.0.1", ""); got != "9.9.9.9" {
		t.Fatalf("skip trusted hops: %s", got)
	}
}

func TestSecurityHeadersAndCSP(t *testing.T) {
	e := newEnv(t)
	r := e.do("GET", "/", nil)
	if !strings.Contains(r.hdr.Get("Content-Security-Policy"), "default-src 'self'") || r.hdr.Get("X-Robots-Tag") == "" {
		t.Fatalf("headers: %v", r.hdr)
	}
	if r := e.do("GET", "/robots.txt", nil); !strings.Contains(string(r.body), "Disallow: /") {
		t.Fatal("robots")
	}
}

func TestSSRFAndSync(t *testing.T) {
	e := newEnv(t)
	e.login()
	// Private / loopback URLs are rejected at creation.
	for _, u := range []string{"http://127.0.0.1/sub", "http://10.0.0.1/x", "http://[::1]/x", "http://169.254.169.254/latest", "file:///etc/passwd", "http://user:pw@example.com/"} {
		if r := e.do("POST", "/api/sources", map[string]any{"name": "x", "url": u}); r.code != 400 {
			t.Errorf("%s should be rejected, got %d", u, r.code)
		}
	}
	// A hostname resolving to loopback is rejected at connect time.
	r := e.do("POST", "/api/sources", map[string]any{"name": "lh", "url": "http://localhost:1/sub"})
	if r.code != 201 {
		t.Fatalf("create: %d %s", r.code, r.body)
	}
	var src struct{ ID int64 }
	r.json(t, &src)
	r = e.do("POST", fmt.Sprintf("/api/sources/%d/sync", src.ID), nil)
	if r.code != 400 || !strings.Contains(string(r.body), "受限") {
		t.Fatalf("localhost should be blocked after DNS: %d %s", r.code, r.body)
	}
	// Redirect to a private address is blocked as well.
	f := security.NewFetcher(5*time.Second, 1<<20)
	if _, err := f.Fetch(context.Background(), "http://localhost:9/", "t"); err == nil {
		t.Fatal("expected block")
	}
	if !security.IsPublicAddr(netip.MustParseAddr("8.8.8.8")) || security.IsPublicAddr(netip.MustParseAddr("::ffff:127.0.0.1")) || security.IsPublicAddr(netip.MustParseAddr("100.64.1.1")) {
		t.Fatal("IsPublicAddr")
	}

	// With the check disabled (test only), sync works and reconciles by name.
	content := "trojan://pw@a.example.com:443#A\ntrojan://pw@b.example.com:443#B\n"
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(base64.StdEncoding.EncodeToString([]byte(content))))
	}))
	defer ts.Close()
	e.app.Fetcher().AllowPrivate = true
	_, err := e.app.Store().DB.Exec(`UPDATE sources SET url=? WHERE id=?`, ts.URL, src.ID)
	if err != nil {
		t.Fatal(err)
	}
	r = e.do("POST", fmt.Sprintf("/api/sources/%d/sync", src.ID), nil)
	var sr struct {
		Format                  string
		Added, Updated, Removed int
	}
	r.json(t, &sr)
	if r.code != 200 || sr.Format != "base64" || sr.Added != 2 {
		t.Fatalf("sync: %d %s", r.code, r.body)
	}
	var list struct {
		Items []struct {
			ID   int64
			Name string
			Port int
		}
	}
	e.do("GET", "/api/nodes", nil).json(t, &list)
	idA := list.Items[0].ID
	content = "trojan://pw@a.example.com:8443#A\ntrojan://pw@c.example.com:443#C\n"
	e.do("POST", fmt.Sprintf("/api/sources/%d/sync", src.ID), nil).json(t, &sr)
	if sr.Added != 1 || sr.Updated != 1 || sr.Removed != 1 {
		t.Fatalf("reconcile: %+v", sr)
	}
	e.do("GET", "/api/nodes", nil).json(t, &list)
	if list.Items[0].ID != idA || list.Items[0].Port != 8443 || len(list.Items) != 2 {
		t.Fatalf("ids should be stable: %+v", list.Items)
	}
	// Oversized response is rejected.
	big := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(bytes.Repeat([]byte("a"), 6<<20))
	}))
	defer big.Close()
	_, _ = e.app.Store().DB.Exec(`UPDATE sources SET url=? WHERE id=?`, big.URL, src.ID)
	if r := e.do("POST", fmt.Sprintf("/api/sources/%d/sync", src.ID), nil); r.code != 400 || !strings.Contains(string(r.body), "过大") {
		t.Fatalf("size cap: %d %s", r.code, r.body)
	}
}

func TestMaskPath(t *testing.T) {
	if got := maskPath("/s/abcdefghijklmnop"); got != "/s/abcdef…" {
		t.Fatal(got)
	}
}

func BenchmarkServeSub500(b *testing.B) {
	t := &testing.T{}
	e := newEnv(t)
	var sb strings.Builder
	for i := 0; i < 500; i++ {
		fmt.Fprintf(&sb, "trojan://pw%d@n%d.example.com:443?sni=n%d.example.com#Node %d\n", i, i, i, i)
	}
	_, _ = e.app.ImportText(context.Background(), sb.String(), nil)
	name := "bench"
	v, _ := e.app.CreateSub(context.Background(), service.SubInput{Name: &name})
	req := httptest.NewRequest("GET", "/s/"+v.Token, nil)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req.RemoteAddr = fmt.Sprintf("198.51.%d.%d:1", (i/250)%60, i%250)
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			b.Fatal(rec.Code)
		}
	}
}

func TestSessionInfo(t *testing.T) {
	e := newEnv(t)
	var s struct{ Authenticated bool }
	r := e.do("GET", "/api/auth/session", nil)
	r.json(t, &s)
	if r.code != 200 || s.Authenticated {
		t.Fatalf("anonymous: %d %s", r.code, r.body)
	}
	e.login()
	e.do("GET", "/api/auth/session", nil).json(t, &s)
	if !s.Authenticated {
		t.Fatal("should be authenticated")
	}
}

func TestConcurrentCacheMiss(t *testing.T) {
	e := newEnv(t)
	_, _ = e.app.ImportText(context.Background(), "trojan://pw@a.example.com:443#A\n", nil)
	name := "c"
	v, _ := e.app.CreateSub(context.Background(), service.SubInput{Name: &name})
	done := make(chan string, 16)
	for i := 0; i < 16; i++ {
		go func(i int) {
			req := httptest.NewRequest("GET", "/s/"+v.Token, nil)
			req.RemoteAddr = fmt.Sprintf("198.51.100.%d:1", i+1)
			rec := httptest.NewRecorder()
			e.h.ServeHTTP(rec, req)
			done <- rec.Body.String()
		}(i)
	}
	first := <-done
	for i := 1; i < 16; i++ {
		if b := <-done; b != first || !strings.Contains(b, "name: A") {
			t.Fatal("concurrent renders differ")
		}
	}
}

func TestSubDefaultFormat(t *testing.T) {
	e := newEnv(t)
	e.login()
	if r := e.do("POST", "/api/nodes/import", map[string]any{"text": links}); r.code != 200 {
		t.Fatalf("import: %d %s", r.code, r.body)
	}
	type subResp struct {
		ID            int64
		Token         string
		URLClash      string `json:"url_clash"`
		URLBase64     string `json:"url_base64"`
		DefaultFormat string `json:"default_format"`
	}

	// Validation on create and update.
	for _, bad := range []any{"singbox", "", "yaml", 1, true} {
		if r := e.do("POST", "/api/subs", map[string]any{"name": "x", "default_format": bad}); r.code != 400 {
			t.Fatalf("create default_format=%v: %d %s", bad, r.code, r.body)
		}
	}
	// Omitted -> auto.
	var s subResp
	r := e.do("POST", "/api/subs", map[string]any{"name": "默认"})
	r.json(t, &s)
	if r.code != 201 || s.DefaultFormat != "auto" {
		t.Fatalf("create default: %d %s", r.code, r.body)
	}
	if s.URLClash != "https://sub.example.com/s/"+s.Token+"?target=clash" || s.URLBase64 != "https://sub.example.com/s/"+s.Token+"?target=base64" {
		t.Fatalf("format urls: %+v", s)
	}
	// Explicit, case-insensitive.
	r = e.do("POST", "/api/subs", map[string]any{"name": "b64", "default_format": "Base64"})
	r.json(t, &s)
	if r.code != 201 || s.DefaultFormat != "base64" {
		t.Fatalf("create base64: %d %s", r.code, r.body)
	}
	// GET one.
	var got subResp
	r = e.do("GET", fmt.Sprintf("/api/subs/%d", s.ID), nil)
	r.json(t, &got)
	if r.code != 200 || got.DefaultFormat != "base64" || got.Token != s.Token {
		t.Fatalf("get: %d %s", r.code, r.body)
	}
	if r := e.do("GET", "/api/subs/99999", nil); r.code != 404 {
		t.Fatalf("get missing: %d", r.code)
	}
	// PATCH invalid keeps the stored value.
	if r := e.do("PATCH", fmt.Sprintf("/api/subs/%d", s.ID), map[string]any{"default_format": "evil"}); r.code != 400 {
		t.Fatalf("patch invalid: %d", r.code)
	}
	r = e.do("GET", "/api/subs", nil)
	if !strings.Contains(string(r.body), `"default_format":"base64"`) {
		t.Fatalf("list should include default_format: %s", r.body)
	}

	isB64 := func(r resp) bool {
		_, err := base64.StdEncoding.DecodeString(string(r.body))
		return r.code == 200 && err == nil && r.hdr.Get("Content-Type") == "text/plain; charset=utf-8" && strings.HasSuffix(r.hdr.Get("Content-Disposition"), ".txt")
	}
	isYAML := func(r resp) bool {
		return r.code == 200 && r.hdr.Get("Content-Type") == "text/yaml; charset=utf-8" && strings.Contains(string(r.body), "proxies:")
	}
	ua := func(v string) func(*http.Request) { return func(r *http.Request) { r.Header.Set("User-Agent", v) } }
	get := func(q, agent string) resp { return e.do("GET", "/s/"+s.Token+q, nil, ua(agent)) }

	// One link: the stored default_format (base64 here) is ignored and the
	// User-Agent decides; browsers and unknown clients get YAML.
	for i := 0; i < 2; i++ {
		if r := get("", "clash-verge/v2"); !isYAML(r) {
			t.Fatalf("clash UA (round %d): %d %s", i, r.code, r.hdr.Get("Content-Type"))
		}
		if r := get("", "Shadowrocket/2070"); !isB64(r) {
			t.Fatalf("Shadowrocket UA (round %d)", i)
		}
		if r := get("", "SFA/1.12.0 (sing-box 1.12.0)"); !isB64(r) {
			t.Fatalf("sing-box UA gets base64 (round %d)", i)
		}
	}
	if r := get("", "curl/8"); !isYAML(r) {
		t.Fatal("curl")
	}
	// ?target= and ?flag= still force a format.
	if r := get("?target=base64", "clash-verge/v2"); !isB64(r) {
		t.Fatal("target=base64")
	}
	if r := get("?flag=sing-box", ""); !isB64(r) {
		t.Fatal("flag=sing-box")
	}
	if r := get("?target=evil", ""); r.code != 400 {
		t.Fatalf("bad target: %d", r.code)
	}

	// Expired.
	past := time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC).Format(time.RFC3339)
	e.do("PATCH", fmt.Sprintf("/api/subs/%d", s.ID), map[string]any{"expire_at": past})
	if r := get("", "Shadowrocket/2070"); r.code != 200 || len(r.body) != 0 {
		t.Fatalf("expired base64: %d %q", r.code, r.body)
	}
	if r := get("?target=clash", ""); r.code != 200 || !strings.Contains(string(r.body), "订阅已过期") {
		t.Fatalf("expired target=clash: %d", r.code)
	}
	e.do("PATCH", fmt.Sprintf("/api/subs/%d", s.ID), map[string]any{"enabled": false, "expire_at": nil})
	if r := get("", ""); r.code != 404 {
		t.Fatalf("disabled: %d", r.code)
	}
	if r := get("?target=base64", ""); r.code != 404 {
		t.Fatalf("disabled + target: %d", r.code)
	}

	// Backup round trip keeps default_format; pre-1.2.0 backups import as auto.
	e.do("PATCH", fmt.Sprintf("/api/subs/%d", s.ID), map[string]any{"enabled": true})
	backup := e.do("GET", "/api/export", nil).body
	if r := e.do("POST", "/api/import", string(backup)); r.code != 200 {
		t.Fatalf("import: %d %s", r.code, r.body)
	}
	r = e.do("GET", fmt.Sprintf("/api/subs/%d", s.ID), nil)
	r.json(t, &got)
	if got.DefaultFormat != "base64" {
		t.Fatalf("after restore: %q", got.DefaultFormat)
	}
	var bm map[string]any
	if err := json.Unmarshal(backup, &bm); err != nil {
		t.Fatal(err)
	}
	for _, x := range bm["subs"].([]any) {
		delete(x.(map[string]any), "default_format")
	}
	oldB, _ := json.Marshal(bm)
	old := string(oldB)
	if strings.Contains(old, "default_format") {
		t.Fatal("test setup: failed to strip default_format")
	}
	if r := e.do("POST", "/api/import", old); r.code != 200 {
		t.Fatalf("import old backup: %d %s", r.code, r.body)
	}
	r = e.do("GET", fmt.Sprintf("/api/subs/%d", s.ID), nil)
	r.json(t, &got)
	if got.DefaultFormat != "auto" {
		t.Fatalf("old backup -> %q", got.DefaultFormat)
	}
	for _, x := range bm["subs"].([]any) {
		x.(map[string]any)["default_format"] = "evil"
	}
	badB, _ := json.Marshal(bm)
	bad := string(badB)
	if r := e.do("POST", "/api/import", bad); r.code != 400 {
		t.Fatalf("import invalid default_format: %d", r.code)
	}
}

func TestHostedConfigs(t *testing.T) {
	e := newEnv(t)
	e.login()
	if r := e.do("POST", "/api/nodes/import", map[string]any{"text": links}); r.code != 200 {
		t.Fatalf("import: %d %s", r.code, r.body)
	}
	var s struct {
		ID         int64
		Token      string
		TemplateID int64 `json:"template_id"`
	}
	// Subscriptions serve nodes only, whatever template_id says.
	r := e.do("POST", "/api/subs", map[string]any{"name": "n", "template_id": 5})
	r.json(t, &s)
	if r.code != 201 || s.TemplateID != 0 {
		t.Fatalf("create sub: %d %s", r.code, r.body)
	}
	ua := func(r *http.Request) { r.Header.Set("User-Agent", "clash-verge/v2") }
	if r := e.do("GET", "/s/"+s.Token, nil, ua); r.code != 200 || strings.Contains(string(r.body), "proxy-groups") || !strings.Contains(string(r.body), "server:") {
		t.Fatalf("nodes-only: %d %s", r.code, r.body)
	}
	// A config is served verbatim at its own link.
	mihomo := "mixed-port: 7890\nproxy-providers:\n  mine:\n    type: http\n    url: https://example.com/s/abc\n    interval: 3600\nproxy-groups:\n  - name: PROXY\n    type: select\n    use: [mine]\nrules:\n  - MATCH,PROXY\n"
	var c struct {
		ID    int64
		Token string
	}
	r = e.do("POST", "/api/templates", map[string]any{"name": "pv", "content": mihomo})
	r.json(t, &c)
	if r.code != 201 || len(c.Token) < 32 {
		t.Fatalf("create config: %d %s", r.code, r.body)
	}
	r = e.do("GET", "/c/"+c.Token, nil)
	if r.code != 200 || string(r.body) != mihomo || !strings.HasPrefix(r.hdr.Get("Content-Type"), "text/yaml") {
		t.Fatalf("serve config: %d %s", r.code, r.body)
	}
	dae := "subscription {\n  mine: 'https://example.com/s/abc?target=base64'\n}\n"
	var d struct {
		ID    int64
		Token string
	}
	r = e.do("POST", "/api/templates", map[string]any{"name": "dae", "format": "dae", "content": dae})
	r.json(t, &d)
	if r.code != 201 {
		t.Fatalf("create dae: %d %s", r.code, r.body)
	}
	r = e.do("GET", "/c/"+d.Token, nil)
	if r.code != 200 || string(r.body) != dae || !strings.HasSuffix(r.hdr.Get("Content-Disposition"), ".dae") {
		t.Fatalf("serve dae: %d %s", r.code, r.body)
	}
	// Reset token: old link 404, new link works.
	var nd struct{ Token string }
	r = e.do("POST", fmt.Sprintf("/api/templates/%d/reset-token", d.ID), nil)
	r.json(t, &nd)
	if r.code != 200 || nd.Token == d.Token {
		t.Fatalf("reset: %d %s", r.code, r.body)
	}
	if r := e.do("GET", "/c/"+d.Token, nil); r.code != 404 {
		t.Fatalf("old token: %d", r.code)
	}
	if r := e.do("GET", "/c/"+nd.Token, nil); r.code != 200 {
		t.Fatalf("new token: %d", r.code)
	}
	if r := e.do("GET", "/c/nope-nope-nope-nope-nope", nil); r.code != 404 {
		t.Fatalf("unknown token: %d", r.code)
	}
	// Mihomo configs no longer warn about proxies.
	r = e.do("POST", "/api/templates/validate", map[string]any{"content": "proxies: []"})
	if strings.Contains(string(r.body), "severity") {
		t.Fatalf("validate: %s", r.body)
	}
}
