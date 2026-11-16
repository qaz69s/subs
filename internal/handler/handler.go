// Package handler wires HTTP routes, middleware and JSON encoding to the
// service layer.
package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/clash-sub/clash-sub/internal/config"
	"github.com/clash-sub/clash-sub/internal/security"
	"github.com/clash-sub/clash-sub/internal/service"
)

// CSRFHeader must accompany every state-changing /api request. Browsers
// cannot add custom headers cross-origin without a CORS preflight, which
// this server never approves.
const CSRFHeader = "X-Requested-With"

// CSRFValue is the expected header value.
const CSRFValue = "clash-sub"

const sessionCookie = "cs_session"

// Server holds handler dependencies.
type Server struct {
	app      *service.App
	cfg      *config.Config
	log      *slog.Logger
	ips      *security.ClientIP
	login    *security.LoginGuard
	subLimit *security.RateLimiter
	static   fs.FS
}

// New builds the HTTP handler. static is the built frontend (may be nil).
func New(app *service.App, cfg *config.Config, log *slog.Logger, static fs.FS) *Server {
	return &Server{
		app:      app,
		cfg:      cfg,
		log:      log,
		ips:      &security.ClientIP{Trusted: cfg.TrustedProxies},
		login:    security.NewLoginGuard(5, 10, 15*time.Minute),
		subLimit: security.NewRateLimiter(60, time.Minute),
		static:   static,
	}
}

// GC prunes rate limiter state; call periodically.
func (s *Server) GC() {
	s.login.GC()
	s.subLimit.GC()
}

type ctxKey int

const (
	ctxIP ctxKey = iota
	ctxHTTPS
	ctxSession
)

func clientIP(r *http.Request) string {
	v, _ := r.Context().Value(ctxIP).(string)
	return v
}

// Routes returns the root handler.
func (s *Server) Routes() http.Handler {
	r := chi.NewRouter()
	r.Use(s.recoverer, s.realIP, s.securityHeaders, s.accessLog)

	r.Get("/healthz", s.healthz)
	r.Head("/healthz", s.healthz)
	r.Get("/robots.txt", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("User-agent: *\nDisallow: /\n"))
	})
	r.Get("/s/{token}", s.serveSub)
	r.Head("/s/{token}", s.serveSub)
	r.Get("/c/{token}", s.serveConfig)
	r.Head("/c/{token}", s.serveConfig)

	r.Route("/api", func(r chi.Router) {
		r.Use(s.csrf, noStore)
		r.Get("/auth/meta", s.meta)
		r.Get("/auth/session", s.sessionInfo)
		r.With(limitBody(4<<10)).Post("/auth/login", s.handleLogin)
		r.Group(func(r chi.Router) {
			r.Use(s.requireAuth)
			r.Get("/auth/me", s.me)
			r.Post("/auth/logout", s.handleLogout)
			r.With(limitBody(4<<10)).Post("/auth/password", s.changePassword)

			r.Get("/nodes", s.listNodes)
			r.With(limitBody(192<<10)).Post("/nodes", s.createNode)
			r.Get("/nodes/types", s.nodeTypes)
			r.Get("/nodes/{id}/yaml", s.nodeYAML)
			r.With(limitBody(service.MaxImportBytes+64<<10)).Post("/nodes/import", s.importNodes)
			r.With(limitBody(1<<20)).Post("/nodes/batch", s.batchNodes)
			r.With(limitBody(1<<20)).Post("/nodes/reorder", s.reorderNodes)
			r.With(limitBody(64<<10)).Post("/nodes/test", s.testNodes)
			r.With(limitBody(192<<10)).Patch("/nodes/{id}", s.updateNode)
			r.Delete("/nodes/{id}", s.deleteNode)

			r.Get("/subs", s.listSubs)
			r.Get("/subs/{id}", s.getSub)
			r.With(limitBody(1<<20)).Post("/subs", s.createSub)
			r.With(limitBody(1<<20)).Patch("/subs/{id}", s.updateSub)
			r.Delete("/subs/{id}", s.deleteSub)
			r.Post("/subs/{id}/reset-token", s.resetToken)
			r.Get("/subs/{id}/preview", s.previewSub)

			r.Get("/templates", s.listTemplates)
			r.With(limitBody(300<<10)).Post("/templates", s.createTemplate)
			r.With(limitBody(300<<10)).Post("/templates/validate", s.validateTemplate)
			r.Post("/templates/{id}/reset-token", s.resetTemplateToken)
			r.Get("/templates/{id}", s.getTemplate)
			r.With(limitBody(300<<10)).Patch("/templates/{id}", s.updateTemplate)
			r.Delete("/templates/{id}", s.deleteTemplate)

			r.Get("/sources", s.listSources)
			r.With(limitBody(16<<10)).Post("/sources", s.createSource)
			r.With(limitBody(16<<10)).Patch("/sources/{id}", s.updateSource)
			r.Delete("/sources/{id}", s.deleteSource)
			r.Post("/sources/{id}/sync", s.syncSource)

			r.Get("/stats", s.stats)
			r.Get("/logs", s.logs)
			r.Get("/settings", s.getSettings)
			r.With(limitBody(16<<10)).Patch("/settings", s.patchSettings)
			r.Get("/update", s.updateStatus)
			r.Post("/update/apply", s.updateApply)
			r.Get("/export", s.export)
			r.With(limitBody(64<<20)).Post("/import", s.importBackup)
		})
		r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusNotFound, apiError{Error: "接口不存在", Code: "not_found"})
		})
		r.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusMethodNotAllowed, apiError{Error: "方法不允许", Code: "method_not_allowed"})
		})
	})
	r.NotFound(s.serveStatic)
	return r
}

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.app.Store().DB.PingContext(ctx); err != nil {
		http.Error(w, "db unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok\n"))
}

// ---------- JSON helpers ----------

type apiError struct {
	Error  string `json:"error"`
	Code   string `json:"code"`
	Issues any    `json:"issues,omitempty"`
	Retry  int    `json:"retry_after,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(true)
	_ = enc.Encode(v)
}

func (s *Server) writeErr(w http.ResponseWriter, r *http.Request, err error) {
	var se *service.Error
	var te *service.TemplateError
	var mb *http.MaxBytesError
	switch {
	case errors.As(err, &te):
		writeJSON(w, te.Err.Status, apiError{Error: te.Err.Message, Code: te.Err.Code, Issues: te.Issues})
	case errors.As(err, &se):
		writeJSON(w, se.Status, apiError{Error: se.Message, Code: se.Code})
	case errors.As(err, &mb):
		writeJSON(w, http.StatusRequestEntityTooLarge, apiError{Error: "请求体过大", Code: "too_large"})
	case service.IsNotImplemented(err):
		writeJSON(w, http.StatusNotImplemented, apiError{Error: "该格式尚未实现", Code: "not_implemented"})
	default:
		s.log.Error("internal error", "path", maskPath(r.URL.Path), "err", err)
		writeJSON(w, http.StatusInternalServerError, apiError{Error: "服务器内部错误", Code: "internal"})
	}
}

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		var mb *http.MaxBytesError
		if errors.As(err, &mb) {
			return err
		}
		return &service.Error{Status: 400, Code: "invalid_json", Message: "请求体不是有效的 JSON：" + err.Error()}
	}
	return nil
}

func idParam(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, &service.Error{Status: 400, Code: "invalid_id", Message: "ID 无效"}
	}
	return id, nil
}

// maskPath hides subscription tokens in logs (first 6 chars only).
func maskPath(p string) string {
	if strings.HasPrefix(p, "/s/") {
		return "/s/" + security.MaskToken(strings.TrimPrefix(p, "/s/"))
	}
	return p
}
