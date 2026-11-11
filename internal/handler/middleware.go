package handler

import (
	"context"
	"errors"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"time"
)

type statusWriter struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(b)
	w.bytes += n
	return n, err
}

func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				if e, ok := rec.(error); ok && errors.Is(e, http.ErrAbortHandler) {
					panic(rec)
				}
				s.log.Error("panic", "path", maskPath(r.URL.Path), "panic", rec, "stack", string(debug.Stack()))
				http.Error(w, "internal error", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// realIP resolves the client IP (trusting forwarding headers only from
// trusted proxies) and whether the original request was HTTPS.
func (s *Server) realIP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip, viaProxy := s.ips.FromRequest(r)
		https := r.TLS != nil
		if viaProxy && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			https = true
		}
		ctx := context.WithValue(r.Context(), ctxIP, ip)
		ctx = context.WithValue(ctx, ctxHTTPS, https)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

const csp = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Robots-Tag", "noindex, nofollow, noarchive")
		h.Set("Content-Security-Policy", csp)
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), interest-cohort=()")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) accessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		if sw.status == 0 {
			sw.status = http.StatusOK
		}
		lvl := s.log.Info
		if strings.HasPrefix(r.URL.Path, "/assets/") || r.URL.Path == "/healthz" {
			lvl = s.log.Debug
		}
		lvl("http",
			"method", r.Method,
			"path", maskPath(r.URL.Path),
			"status", sw.status,
			"bytes", sw.bytes,
			"dur_ms", float64(time.Since(start).Microseconds())/1000,
			"ip", clientIP(r),
		)
	})
}

// csrf requires the custom header on state-changing API requests.
func (s *Server) csrf(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if r.Header.Get(CSRFHeader) != CSRFValue {
				writeJSON(w, http.StatusForbidden, apiError{Error: "缺少 CSRF 校验头", Code: "csrf"})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func limitBody(n int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, n)
			next.ServeHTTP(w, r)
		})
	}
}

func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, apiError{Error: "请先登录", Code: "unauthorized"})
			return
		}
		user, err := s.app.Authenticate(r.Context(), c.Value)
		if err != nil {
			s.clearCookie(w, r)
			writeJSON(w, http.StatusUnauthorized, apiError{Error: "登录已过期，请重新登录", Code: "unauthorized"})
			return
		}
		ctx := context.WithValue(r.Context(), ctxSession, [2]string{c.Value, user})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func session(r *http.Request) (token, user string) {
	v, _ := r.Context().Value(ctxSession).([2]string)
	return v[0], v[1]
}

// cookieSecure decides the Secure attribute.
func (s *Server) cookieSecure(r *http.Request) bool {
	switch s.cfg.CookieSecure {
	case "true":
		return true
	case "false":
		return false
	}
	if https, _ := r.Context().Value(ctxHTTPS).(bool); https {
		return true
	}
	return strings.HasPrefix(s.app.GetSettings().EffectiveBaseURL, "https://")
}

func (s *Server) setCookie(w http.ResponseWriter, r *http.Request, tok string, maxAge time.Duration) {
	// Secure is decided per request (HTTPS behind Caddy, or COOKIE_SECURE).
	//nolint:gosec // G124: Secure is set dynamically; HttpOnly+SameSite=Lax always
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    tok,
		Path:     "/",
		MaxAge:   int(maxAge.Seconds()),
		HttpOnly: true,
		Secure:   s.cookieSecure(r),
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) clearCookie(w http.ResponseWriter, r *http.Request) {
	//nolint:gosec // G124: Secure is set dynamically, see setCookie
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: s.cookieSecure(r), SameSite: http.SameSiteLaxMode})
}

func retryAfter(w http.ResponseWriter, d time.Duration) int {
	sec := int(d.Seconds()) + 1
	w.Header().Set("Retry-After", strconv.Itoa(sec))
	return sec
}
