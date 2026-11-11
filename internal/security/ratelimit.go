package security

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

// RateLimiter is a fixed-window per-key counter.
type RateLimiter struct {
	mu     sync.Mutex
	limit  int
	window time.Duration
	hits   map[string]*window
	now    func() time.Time
}

type window struct {
	start time.Time
	count int
}

// NewRateLimiter allows `limit` events per `window` per key.
func NewRateLimiter(limit int, win time.Duration) *RateLimiter {
	return &RateLimiter{limit: limit, window: win, hits: map[string]*window{}, now: time.Now}
}

// Allow records an event for key and reports whether it is within limits.
// The second value is the time until the window resets.
func (r *RateLimiter) Allow(key string) (bool, time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	w := r.hits[key]
	if w == nil || now.Sub(w.start) >= r.window {
		w = &window{start: now}
		r.hits[key] = w
	}
	w.count++
	if len(r.hits) > 100000 {
		r.gcLocked(now)
	}
	return w.count <= r.limit, r.window - now.Sub(w.start)
}

// GC drops expired windows.
func (r *RateLimiter) GC() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.gcLocked(r.now())
}

func (r *RateLimiter) gcLocked(now time.Time) {
	for k, w := range r.hits {
		if now.Sub(w.start) >= r.window {
			delete(r.hits, k)
		}
	}
}

// LoginGuard combines a per-minute attempt limit with a failure lockout.
type LoginGuard struct {
	attempts *RateLimiter
	mu       sync.Mutex
	fails    map[string]*failState
	maxFails int
	lockFor  time.Duration
	now      func() time.Time
}

type failState struct {
	count       int
	lockedUntil time.Time
	last        time.Time
}

// NewLoginGuard allows perMinute attempts per IP; after maxFails consecutive
// failures the IP is locked for lockFor.
func NewLoginGuard(perMinute, maxFails int, lockFor time.Duration) *LoginGuard {
	return &LoginGuard{attempts: NewRateLimiter(perMinute, time.Minute), fails: map[string]*failState{}, maxFails: maxFails, lockFor: lockFor, now: time.Now}
}

// Check reports whether ip may attempt a login now, and if not, how long
// until it may.
func (g *LoginGuard) Check(ip string) (bool, time.Duration) {
	g.mu.Lock()
	if f := g.fails[ip]; f != nil && g.now().Before(f.lockedUntil) {
		d := f.lockedUntil.Sub(g.now())
		g.mu.Unlock()
		return false, d
	}
	g.mu.Unlock()
	return g.attempts.Allow(ip)
}

// Fail records a failed attempt. Returns true when the IP became locked.
func (g *LoginGuard) Fail(ip string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	f := g.fails[ip]
	if f == nil || now.Sub(f.last) > g.lockFor {
		f = &failState{}
		g.fails[ip] = f
	}
	f.count++
	f.last = now
	if f.count >= g.maxFails {
		f.lockedUntil = now.Add(g.lockFor)
		f.count = 0
		return true
	}
	return false
}

// Success clears failures for ip.
func (g *LoginGuard) Success(ip string) {
	g.mu.Lock()
	delete(g.fails, ip)
	g.mu.Unlock()
}

// GC drops stale state.
func (g *LoginGuard) GC() {
	g.attempts.GC()
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	for k, f := range g.fails {
		if now.After(f.lockedUntil) && now.Sub(f.last) > g.lockFor {
			delete(g.fails, k)
		}
	}
}

// ClientIP resolves the real client address. Forwarding headers
// (X-Real-IP, then the right-most X-Forwarded-For entry) are honoured only
// when the TCP peer is a trusted proxy (loopback by default).
type ClientIP struct {
	Trusted []netip.Prefix
}

// DefaultTrusted is loopback only (Caddy on the same host).
func DefaultTrusted() []netip.Prefix {
	return []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128")}
}

// ParsePrefixes parses a comma separated CIDR/IP list.
func ParsePrefixes(s string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if !strings.Contains(p, "/") {
			a, err := netip.ParseAddr(p)
			if err != nil {
				return nil, err
			}
			out = append(out, netip.PrefixFrom(a, a.BitLen()))
			continue
		}
		pr, err := netip.ParsePrefix(p)
		if err != nil {
			return nil, err
		}
		out = append(out, pr)
	}
	return out, nil
}

func (c *ClientIP) trusted(a netip.Addr) bool {
	a = a.Unmap()
	for _, p := range c.Trusted {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// FromRequest returns the client IP and whether the peer is a trusted proxy.
func (c *ClientIP) FromRequest(r *http.Request) (string, bool) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil {
		return host, false
	}
	peer = peer.Unmap()
	if !c.trusted(peer) {
		return peer.String(), false
	}
	if v := strings.TrimSpace(r.Header.Get("X-Real-IP")); v != "" {
		if a, err := netip.ParseAddr(v); err == nil {
			return a.Unmap().String(), true
		}
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		// Walk from the right, skipping trusted proxies.
		for i := len(parts) - 1; i >= 0; i-- {
			a, err := netip.ParseAddr(strings.TrimSpace(parts[i]))
			if err != nil {
				break
			}
			a = a.Unmap()
			if !c.trusted(a) || i == 0 {
				return a.String(), true
			}
		}
	}
	return peer.String(), true
}
