package security

import (
	"strings"
	"testing"
	"time"
)

func TestPassword(t *testing.T) {
	h, err := HashPassword("correct horse")
	if err != nil || !strings.HasPrefix(h, "$argon2id$v=19$") {
		t.Fatalf("hash: %v %s", err, h)
	}
	if ok, _ := VerifyPassword("correct horse", h); !ok {
		t.Fatal("verify failed")
	}
	if ok, _ := VerifyPassword("wrong", h); ok {
		t.Fatal("wrong password accepted")
	}
	if _, err := VerifyPassword("x", "$2a$10$bcrypt"); err == nil {
		t.Fatal("expected format error")
	}
}

func TestToken(t *testing.T) {
	a, _ := NewToken(32)
	b, _ := NewToken(32)
	if len(a) != 43 || a == b || strings.ContainsAny(a, "+/=") {
		t.Fatalf("token: %q", a)
	}
	if !TokenEqual(a, a) || TokenEqual(a, b) {
		t.Fatal("TokenEqual")
	}
	if MaskToken(a) != a[:6]+"…" || MaskToken("abc") != "***" {
		t.Fatal("mask")
	}
}

func TestRateLimiterWindow(t *testing.T) {
	now := time.Unix(0, 0)
	r := NewRateLimiter(2, time.Minute)
	r.now = func() time.Time { return now }
	if ok, _ := r.Allow("a"); !ok {
		t.Fatal()
	}
	r.Allow("a")
	if ok, _ := r.Allow("a"); ok {
		t.Fatal("3rd should be blocked")
	}
	now = now.Add(61 * time.Second)
	if ok, _ := r.Allow("a"); !ok {
		t.Fatal("window should reset")
	}
}
