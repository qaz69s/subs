package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/clash-sub/clash-sub/internal/generator"
	"github.com/clash-sub/clash-sub/internal/security"
	"github.com/clash-sub/clash-sub/internal/service"
	"github.com/clash-sub/clash-sub/internal/store"
)

// ---------- public subscription ----------

func (s *Server) serveSub(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ip := clientIP(r)
	if ok, d := s.subLimit.Allow(ip); !ok {
		retryAfter(w, d)
		http.Error(w, "too many requests", http.StatusTooManyRequests)
		return
	}
	q := r.URL.Query()
	if _, ok := generator.ParseTarget(q.Get("target")); !ok {
		http.Error(w, "invalid target (clash|nodes|base64)", http.StatusBadRequest)
		return
	}
	token := chi.URLParam(r, "token")
	out, err := s.app.Serve(r.Context(), token, service.FormatRequest{Target: q.Get("target"), Flag: q.Get("flag"), UA: r.UserAgent()})
	if err != nil {
		var se *service.Error
		switch {
		case errors.As(err, &se) && se.Status == http.StatusNotFound:
			http.Error(w, "404 page not found", http.StatusNotFound)
		default:
			s.log.Error("render subscription", "token", security.MaskToken(token), "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		}
		return
	}
	h := w.Header()
	h.Set("Content-Type", out.ContentType)
	h.Set("Content-Disposition", service.ContentDisposition(out.Filename))
	h.Set("Profile-Update-Interval", strconv.Itoa(out.Interval))
	if out.Userinfo != "" {
		h.Set("Subscription-Userinfo", out.Userinfo)
	}
	h.Set("Content-Length", strconv.Itoa(len(out.Body)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(out.Body) //nolint:gosec // G705: YAML/base64 served as text with nosniff and CSP, not HTML
	}
	s.app.RecordAccess(out.Sub.ID, ip, r.UserAgent())
}

// ---------- auth ----------

func (s *Server) meta(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"site_name": s.app.GetSettings().SiteName})
}

// sessionInfo reports whether the request carries a valid session without
// returning 401 (lets the SPA bootstrap without console errors).
func (s *Server) sessionInfo(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"authenticated": false, "site_name": s.app.GetSettings().SiteName}
	if c, err := r.Cookie(sessionCookie); err == nil {
		if user, err := s.app.Authenticate(r.Context(), c.Value); err == nil {
			out["authenticated"] = true
			out["username"] = user
			out["version"] = s.cfg.Version
			out["update_available"] = s.app.UpdateAvailable()
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if ok, d := s.login.Check(ip); !ok {
		sec := retryAfter(w, d)
		writeJSON(w, http.StatusTooManyRequests, apiError{Error: fmt.Sprintf("尝试次数过多，请 %d 秒后再试", sec), Code: "rate_limited", Retry: sec})
		return
	}
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decode(r, &in); err != nil {
		s.writeErr(w, r, err)
		return
	}
	tok, err := s.app.Login(r.Context(), in.Username, in.Password)
	if err != nil {
		if errors.Is(err, service.ErrBadCredentials) {
			locked := s.login.Fail(ip)
			s.log.Warn("login failed", "ip", ip, "locked", locked)
		}
		s.writeErr(w, r, err)
		return
	}
	s.login.Success(ip)
	s.setCookie(w, r, tok, service.SessionTTL)
	s.log.Info("login ok", "ip", ip)
	writeJSON(w, http.StatusOK, map[string]string{"username": in.Username})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	tok, _ := session(r)
	_ = s.app.Logout(r.Context(), tok)
	s.clearCookie(w, r)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	_, user := session(r)
	writeJSON(w, http.StatusOK, map[string]string{"username": user, "site_name": s.app.GetSettings().SiteName})
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Old string `json:"old_password"`
		New string `json:"new_password"`
	}
	if err := decode(r, &in); err != nil {
		s.writeErr(w, r, err)
		return
	}
	tok, _ := session(r)
	if err := s.app.ChangePassword(r.Context(), tok, in.Old, in.New); err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---------- nodes ----------

func (s *Server) listNodes(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.NodeFilter{Q: strings.TrimSpace(q.Get("q")), Group: strings.TrimSpace(q.Get("group"))}
	switch q.Get("enabled") {
	case "true", "1":
		v := true
		f.Enabled = &v
	case "false", "0":
		v := false
		f.Enabled = &v
	}
	nodes, err := s.app.ListNodes(r.Context(), f)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	tags, err := s.app.NodeTags(r.Context())
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": nodes, "tags": tags})
}

func (s *Server) createNode(w http.ResponseWriter, r *http.Request) {
	var in service.NodeInput
	if err := decode(r, &in); err != nil {
		s.writeErr(w, r, err)
		return
	}
	n, err := s.app.CreateNode(r.Context(), in)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, n)
}

func (s *Server) importNodes(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text string   `json:"text"`
		Tags []string `json:"tags"`
	}
	if err := decode(r, &in); err != nil {
		s.writeErr(w, r, err)
		return
	}
	res, err := s.app.ImportText(r.Context(), in.Text, in.Tags)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) updateNode(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	var in service.NodeInput
	if err := decode(r, &in); err != nil {
		s.writeErr(w, r, err)
		return
	}
	n, err := s.app.UpdateNode(r.Context(), id, in)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, n)
}

// nodeYAML returns one node as a Mihomo proxy mapping for the YAML editor.
func (s *Server) nodeYAML(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	y, err := s.app.NodeYAML(r.Context(), id)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"yaml": y})
}

// nodeTypes lists the supported node types and which share-link schemes
// each accepts (empty = YAML only).
func (s *Server) nodeTypes(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, service.NodeTypes())
}

func (s *Server) deleteNode(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	if err := s.app.DeleteNode(r.Context(), id); err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) batchNodes(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs    []int64 `json:"ids"`
		Action string  `json:"action"`
	}
	if err := decode(r, &in); err != nil {
		s.writeErr(w, r, err)
		return
	}
	c, err := s.app.BatchNodes(r.Context(), in.IDs, in.Action)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"affected": c})
}

func (s *Server) reorderNodes(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if err := decode(r, &in); err != nil {
		s.writeErr(w, r, err)
		return
	}
	if err := s.app.ReorderNodes(r.Context(), in.IDs); err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) testNodes(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if err := decode(r, &in); err != nil {
		s.writeErr(w, r, err)
		return
	}
	res, err := s.app.TestNodes(r.Context(), in.IDs)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": res})
}

// ---------- subs ----------

func (s *Server) listSubs(w http.ResponseWriter, r *http.Request) {
	subs, err := s.app.ListSubs(r.Context())
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": subs, "base_url": s.app.GetSettings().EffectiveBaseURL})
}

func (s *Server) getSub(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	v, err := s.app.GetSub(r.Context(), id)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) createSub(w http.ResponseWriter, r *http.Request) {
	var in service.SubInput
	if err := decode(r, &in); err != nil {
		s.writeErr(w, r, err)
		return
	}
	v, err := s.app.CreateSub(r.Context(), in)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, v)
}

func (s *Server) updateSub(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	var in service.SubInput
	if err := decode(r, &in); err != nil {
		s.writeErr(w, r, err)
		return
	}
	v, err := s.app.UpdateSub(r.Context(), id, in)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) deleteSub(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	if err := s.app.DeleteSub(r.Context(), id); err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) resetToken(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	v, err := s.app.ResetToken(r.Context(), id)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func previewFormat(t string) (generator.Format, error) {
	f, ok := generator.DetectFormat(t, "", "clash")
	if !ok {
		return "", &service.Error{Status: 400, Code: "invalid_target", Message: "target 只能是 clash、nodes 或 base64"}
	}
	return f, nil
}

func (s *Server) previewSub(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	f, err := previewFormat(r.URL.Query().Get("target"))
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	out, err := s.app.Preview(r.Context(), id, f)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"format": string(f), "content": string(out)})
}

// ---------- templates ----------

func (s *Server) listTemplates(w http.ResponseWriter, r *http.Request) {
	ts, err := s.app.ListTemplates(r.Context())
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": ts})
}

func (s *Server) getTemplate(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	t, err := s.app.GetTemplate(r.Context(), id)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) createTemplate(w http.ResponseWriter, r *http.Request) {
	var in service.TemplateInput
	if err := decode(r, &in); err != nil {
		s.writeErr(w, r, err)
		return
	}
	t, err := s.app.CreateTemplate(r.Context(), in)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

func (s *Server) updateTemplate(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	var in service.TemplateInput
	if err := decode(r, &in); err != nil {
		s.writeErr(w, r, err)
		return
	}
	t, err := s.app.UpdateTemplate(r.Context(), id, in)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) deleteTemplate(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	if err := s.app.DeleteTemplate(r.Context(), id); err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) validateTemplate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Format  string `json:"format"`
		Content string `json:"content"`
	}
	if err := decode(r, &in); err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, generator.ValidateConfig(in.Format, in.Content))
}

func (s *Server) resetTemplateToken(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	v, err := s.app.ResetTemplateToken(r.Context(), id)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// serveConfig serves a hosted config verbatim at /c/<token>.
func (s *Server) serveConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ip := clientIP(r)
	if ok, d := s.subLimit.Allow(ip); !ok {
		retryAfter(w, d)
		http.Error(w, "too many requests", http.StatusTooManyRequests)
		return
	}
	token := chi.URLParam(r, "token")
	t, err := s.app.ServeConfig(r.Context(), token)
	if err != nil {
		s.log.Error("serve config", "token", security.MaskToken(token), "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if t == nil {
		http.Error(w, "404 page not found", http.StatusNotFound)
		return
	}
	ext, ct := generator.ConfigExt(t.Format)
	h := w.Header()
	h.Set("Content-Type", ct)
	h.Set("Content-Disposition", service.ContentDisposition(t.Name+"."+ext))
	h.Set("Profile-Update-Interval", strconv.Itoa(s.app.GetSettings().UpdateIntervalHours))
	h.Set("Content-Length", strconv.Itoa(len(t.Content)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write([]byte(t.Content)) //nolint:gosec // served as text with nosniff and CSP, not HTML
	}
}

// ---------- sources ----------

func (s *Server) listSources(w http.ResponseWriter, r *http.Request) {
	src, err := s.app.ListSources(r.Context())
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": src})
}

func (s *Server) createSource(w http.ResponseWriter, r *http.Request) {
	var in service.SourceInput
	if err := decode(r, &in); err != nil {
		s.writeErr(w, r, err)
		return
	}
	src, err := s.app.CreateSource(r.Context(), in)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, src)
}

func (s *Server) updateSource(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	var in service.SourceInput
	if err := decode(r, &in); err != nil {
		s.writeErr(w, r, err)
		return
	}
	src, err := s.app.UpdateSource(r.Context(), id, in)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, src)
}

func (s *Server) deleteSource(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	if err := s.app.DeleteSource(r.Context(), id); err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) syncSource(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	res, err := s.app.SyncSource(r.Context(), id)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// ---------- misc ----------

func (s *Server) stats(w http.ResponseWriter, r *http.Request) {
	st, err := s.app.GetStats(r.Context())
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) logs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	subID, _ := strconv.ParseInt(q.Get("sub_id"), 10, 64)
	limit, _ := strconv.Atoi(q.Get("limit"))
	logs, err := s.app.ListLogs(r.Context(), subID, limit)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": logs})
}

func (s *Server) getSettings(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.app.GetSettings())
}

func (s *Server) patchSettings(w http.ResponseWriter, r *http.Request) {
	var in service.SettingsPatch
	if err := decode(r, &in); err != nil {
		s.writeErr(w, r, err)
		return
	}
	st, err := s.app.UpdateSettings(r.Context(), in)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) export(w http.ResponseWriter, r *http.Request) {
	b, err := s.app.Export(r.Context())
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", service.ContentDisposition("clash-sub-backup-"+time.Now().Format("20060102-150405")+".json"))
	_, _ = w.Write(data)
}

func (s *Server) importBackup(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(r.Body)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	sum, err := s.app.Import(r.Context(), data)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, sum)
}

// ---------- static SPA ----------

func (s *Server) serveStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/s/") || strings.HasPrefix(r.URL.Path, "/api/") {
		http.NotFound(w, r)
		return
	}
	if s.static == nil {
		http.Error(w, "frontend not built", http.StatusNotFound)
		return
	}
	p := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if p != "" && p != "index.html" {
		if st, err := fs.Stat(s.static, p); err == nil && !st.IsDir() {
			if strings.HasPrefix(p, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			} else {
				w.Header().Set("Cache-Control", "public, max-age=3600")
			}
			http.ServeFileFS(w, r, s.static, p) //nolint:gosec // G703: p is path.Clean()ed and read from the embedded FS only
			return
		}
		if strings.HasPrefix(p, "assets/") || path.Ext(p) != "" {
			http.NotFound(w, r)
			return
		}
	}
	b, err := fs.ReadFile(s.static, "index.html")
	if err != nil {
		http.Error(w, "frontend not built", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(b)
}

func (s *Server) updateStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.app.UpdateStatus(r.Context(), r.URL.Query().Get("check") == "1"))
}

func (s *Server) updateApply(w http.ResponseWriter, r *http.Request) {
	if err := s.app.StartUpdate(r.Context()); err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, s.app.UpdateStatus(r.Context(), false))
}
