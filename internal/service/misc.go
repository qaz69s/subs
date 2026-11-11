package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/clash-sub/clash-sub/internal/generator"
	"github.com/clash-sub/clash-sub/internal/model"
	"github.com/clash-sub/clash-sub/internal/parser"
	"github.com/clash-sub/clash-sub/internal/security"
	"github.com/clash-sub/clash-sub/internal/store"
)

// ---------- stats & logs ----------

// Stats is the dashboard payload.
type Stats struct {
	NodesTotal   int               `json:"nodes_total"`
	NodesEnabled int               `json:"nodes_enabled"`
	SubsTotal    int               `json:"subs_total"`
	SubsEnabled  int               `json:"subs_enabled"`
	Pulls24h     int               `json:"pulls_24h"`
	Hourly       []HourCount       `json:"hourly"`
	Recent       []model.AccessLog `json:"recent"`
	Expiring     []SubView         `json:"expiring"`
	BaseURLSet   bool              `json:"base_url_set"`
}

// HourCount is one bar of the 24h chart.
type HourCount struct {
	Hour  time.Time `json:"hour"`
	Count int       `json:"count"`
}

// GetStats builds dashboard numbers.
func (a *App) GetStats(ctx context.Context) (*Stats, error) {
	st := &Stats{BaseURLSet: a.GetSettings().EffectiveBaseURL != ""}
	var err error
	if st.NodesTotal, st.NodesEnabled, err = a.st.CountNodes(ctx); err != nil {
		return nil, err
	}
	subs, err := a.ListSubs(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	st.Expiring = []SubView{}
	for _, s := range subs {
		st.SubsTotal++
		if s.Enabled {
			st.SubsEnabled++
		}
		if s.ExpireAt != nil && s.Enabled && s.ExpireAt.Before(now.Add(7*24*time.Hour)) && s.ExpireAt.After(now.Add(-7*24*time.Hour)) {
			st.Expiring = append(st.Expiring, s)
		}
	}
	cur := now.Unix() - now.Unix()%3600
	start := cur - 23*3600
	hours, err := a.st.HourlyPulls(ctx, time.Unix(start, 0))
	if err != nil {
		return nil, err
	}
	for h := start; h <= cur; h += 3600 {
		c := hours[h]
		st.Pulls24h += c
		st.Hourly = append(st.Hourly, HourCount{Hour: time.Unix(h, 0).UTC(), Count: c})
	}
	if st.Recent, err = a.st.ListAccessLogs(ctx, 0, 10); err != nil {
		return nil, err
	}
	return st, nil
}

// ListLogs returns access logs.
func (a *App) ListLogs(ctx context.Context, subID int64, limit int) ([]model.AccessLog, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	return a.st.ListAccessLogs(ctx, subID, limit)
}

// ---------- background workers ----------

func (a *App) logWorker() {
	defer a.wg.Done()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	var buf []model.AccessLog
	inserted := 0
	flush := func() {
		if len(buf) == 0 {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := a.st.InsertAccessLogs(ctx, buf); err != nil {
			a.log.Error("write access logs", "err", err)
		}
		inserted += len(buf)
		buf = buf[:0]
		if inserted >= 200 {
			inserted = 0
			if err := a.st.TrimAccessLogs(ctx, a.GetSettings().LogRetention); err != nil {
				a.log.Error("trim access logs", "err", err)
			}
		}
	}
	for {
		select {
		case l := <-a.logCh:
			buf = append(buf, l)
			if len(buf) >= 200 {
				flush()
			}
		case <-ticker.C:
			flush()
		case <-a.stopped:
			for {
				select {
				case l := <-a.logCh:
					buf = append(buf, l)
				default:
					flush()
					return
				}
			}
		}
	}
}

// FlushLogs is used by tests to wait for queued logs.
func (a *App) FlushLogs() {
	deadline := time.Now().Add(5 * time.Second)
	for len(a.logCh) > 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(2500 * time.Millisecond)
}

func (a *App) scheduler() {
	defer a.wg.Done()
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	housekeep := time.NewTicker(10 * time.Minute)
	defer housekeep.Stop()
	for {
		select {
		case <-a.stopped:
			return
		case <-housekeep.C:
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			_ = a.st.PurgeSessions(ctx)
			_ = a.st.TrimAccessLogs(ctx, a.GetSettings().LogRetention)
			cancel()
		case <-t.C:
			a.syncDue()
		}
	}
}

func (a *App) syncDue() {
	iv := a.GetSettings().SyncIntervalMinutes
	if iv <= 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	srcs, err := a.st.ListSources(ctx, nil)
	if err != nil {
		return
	}
	for _, s := range srcs {
		if !s.Enabled {
			continue
		}
		if s.LastSyncAt != nil && time.Since(*s.LastSyncAt) < time.Duration(iv)*time.Minute {
			continue
		}
		select {
		case <-a.stopped:
			return
		default:
		}
		_, _ = a.SyncSource(ctx, s.ID)
	}
}

// ---------- auth ----------

// SessionTTL is the admin session lifetime.
const SessionTTL = 7 * 24 * time.Hour

// ErrBadCredentials is returned for a failed login.
var ErrBadCredentials = &Error{Status: 401, Code: "bad_credentials", Message: "用户名或密码错误"}

// Login verifies credentials and returns a new session token.
func (a *App) Login(ctx context.Context, username, password string) (string, error) {
	if len(username) > 64 || len(password) > 128 {
		security.DummyVerify(password)
		return "", ErrBadCredentials
	}
	adm, err := a.st.GetAdmin(ctx)
	if err != nil {
		return "", err
	}
	if !security.TokenEqual(adm.Username, username) {
		security.DummyVerify(password)
		return "", ErrBadCredentials
	}
	ok, err := security.VerifyPassword(password, adm.PasswordHash)
	if err != nil || !ok {
		return "", ErrBadCredentials
	}
	tok, err := security.NewToken(32)
	if err != nil {
		return "", err
	}
	if err := a.st.CreateSession(ctx, a.sessionHash(tok), adm.ID, SessionTTL); err != nil {
		return "", err
	}
	return tok, nil
}

func (a *App) sessionHash(tok string) string { return security.HMACHex(a.sessionKey, tok) }

// Authenticate returns the admin username for a session token.
func (a *App) Authenticate(ctx context.Context, tok string) (string, error) {
	if tok == "" || len(tok) > 128 {
		return "", ErrNotFound
	}
	adm, err := a.st.SessionAdmin(ctx, a.sessionHash(tok))
	if err != nil {
		return "", mapStoreErr(err)
	}
	return adm.Username, nil
}

// Logout deletes a session.
func (a *App) Logout(ctx context.Context, tok string) error {
	return a.st.DeleteSession(ctx, a.sessionHash(tok))
}

// ChangePassword verifies the old password, stores the new one and revokes
// every other session.
func (a *App) ChangePassword(ctx context.Context, sessionTok, oldPw, newPw string) error {
	if utf8.RuneCountInString(newPw) < 8 || len(newPw) > 128 {
		return badRequest("weak_password", "新密码长度需在 8~128 个字符之间")
	}
	if oldPw == newPw {
		return badRequest("same_password", "新密码不能与旧密码相同")
	}
	adm, err := a.st.GetAdmin(ctx)
	if err != nil {
		return err
	}
	ok, err := security.VerifyPassword(oldPw, adm.PasswordHash)
	if err != nil || !ok {
		return &Error{Status: 400, Code: "bad_old_password", Message: "当前密码不正确"}
	}
	h, err := security.HashPassword(newPw)
	if err != nil {
		return err
	}
	if err := a.st.UpdateAdminPassword(ctx, adm.ID, h, a.sessionHash(sessionTok)); err != nil {
		return err
	}
	a.log.Info("admin password changed")
	return nil
}

// ---------- backup ----------

// BackupVersion is the export format version.
const BackupVersion = 1

// Backup is the JSON export/import document.
type Backup struct {
	App        string            `json:"app"`
	Version    int               `json:"version"`
	ExportedAt time.Time         `json:"exported_at"`
	Settings   map[string]string `json:"settings"`
	Templates  []*model.Template `json:"templates"`
	Sources    []*model.Source   `json:"sources"`
	Nodes      []*model.Node     `json:"nodes"`
	Subs       []*model.Sub      `json:"subs"`
}

var exportableSettings = []string{"site_name", "public_base_url", "log_retention", "sync_interval_minutes", "update_interval_hours"}

// Export returns a full backup (nodes, subscriptions with tokens,
// templates, sources, settings). Admin credentials are not included.
func (a *App) Export(ctx context.Context) (*Backup, error) {
	b := &Backup{App: "clash-sub", Version: BackupVersion, ExportedAt: time.Now().UTC(), Settings: map[string]string{}}
	kv, err := a.st.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	for _, k := range exportableSettings {
		if v, ok := kv[k]; ok {
			b.Settings[k] = v
		}
	}
	if b.Templates, err = a.st.ListTemplates(ctx, nil); err != nil {
		return nil, err
	}
	if b.Sources, err = a.st.ListSources(ctx, nil); err != nil {
		return nil, err
	}
	if b.Nodes, err = a.st.ListNodes(ctx, nil, store.NodeFilter{}); err != nil {
		return nil, err
	}
	if b.Subs, err = a.st.ListSubs(ctx, nil); err != nil {
		return nil, err
	}
	return b, nil
}

// ImportSummary reports an import.
type ImportSummary struct {
	Templates int `json:"templates"`
	Sources   int `json:"sources"`
	Nodes     int `json:"nodes"`
	Subs      int `json:"subs"`
}

// Import replaces all nodes, subscriptions, templates and sources with the
// backup contents in a single transaction (all-or-nothing).
func (a *App) Import(ctx context.Context, raw []byte) (*ImportSummary, error) {
	var b Backup
	if err := json.Unmarshal(raw, &b); err != nil {
		return nil, badRequest("invalid_backup", "备份文件不是有效的 JSON：%v", err)
	}
	if b.App != "clash-sub" || b.Version < 1 || b.Version > BackupVersion {
		return nil, badRequest("invalid_backup", "不是本系统导出的备份，或版本不兼容")
	}
	if len(b.Nodes) > MaxNodes || len(b.Subs) > 10000 || len(b.Templates) > 1000 || len(b.Sources) > 1000 {
		return nil, badRequest("invalid_backup", "备份数据量超出限制")
	}
	tplIDs := map[int64]bool{}
	// Backups from 1.5.x may carry sing-box templates; drop them.
	kept := b.Templates[:0]
	for _, t := range b.Templates {
		if t.Kind != "singbox" {
			kept = append(kept, t)
		}
	}
	b.Templates = kept
	tplIDs[0] = true // nodes only
	tplTokens := map[string]bool{}
	for _, t := range b.Templates {
		if t.Format == "" { // backups made before 1.7.0
			t.Format = generator.CfgMihomo
		}
		if t.ID <= 0 || t.Name == "" || !generator.ValidateConfig(t.Format, t.Content).Valid {
			return nil, badRequest("invalid_backup", "模板“%s”无效", t.Name)
		}
		tplIDs[t.ID] = true
		if t.Token != "" && (len(t.Token) < 16 || tplTokens[t.Token]) {
			t.Token = "" // regenerated after import
		}
		tplTokens[t.Token] = true
	}
	srcIDs := map[int64]bool{}
	for _, s := range b.Sources {
		if s.ID <= 0 {
			return nil, badRequest("invalid_backup", "订阅源 ID 无效")
		}
		srcIDs[s.ID] = true
	}
	names := map[string]bool{}
	for _, n := range b.Nodes {
		if n.Params == nil {
			n.Params = map[string]any{}
		}
		n.Params = parser.NormalizeMap(n.Params)
		if err := parser.Validate(n); err != nil || n.ID <= 0 {
			return nil, badRequest("invalid_backup", "节点“%s”无效：%v", n.Name, err)
		}
		if names[n.Name] {
			return nil, badRequest("invalid_backup", "节点名称“%s”重复", n.Name)
		}
		names[n.Name] = true
		if n.SourceID != nil && !srcIDs[*n.SourceID] {
			n.SourceID = nil
		}
	}
	tokens := map[string]bool{}
	for _, s := range b.Subs {
		s.TemplateID = 0 // configs are independent of subscriptions
		if s.ID <= 0 || len(s.Token) < 32 || tokens[s.Token] || !tplIDs[s.TemplateID] || s.Name == "" {
			return nil, badRequest("invalid_backup", "订阅“%s”无效（token 过短/重复或模板缺失）", s.Name)
		}
		tokens[s.Token] = true
		switch s.NodeScope {
		case model.ScopeAll, model.ScopeGroups, model.ScopeManual:
		default:
			return nil, badRequest("invalid_backup", "订阅“%s”的节点范围无效", s.Name)
		}
		if s.DefaultFormat == "" { // backups made before 1.2.0
			s.DefaultFormat = model.SubFormatAuto
		}
		if !model.IsSubFormat(s.DefaultFormat) {
			return nil, badRequest("invalid_backup", "订阅“%s”的默认格式无效", s.Name)
		}
	}
	tx, err := a.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := replaceAll(ctx, tx, &b); err != nil {
		return nil, err
	}
	settings := map[string]string{}
	for _, k := range exportableSettings {
		if v, ok := b.Settings[k]; ok {
			settings[k] = v
		}
	}
	if err := a.st.SetSettings(ctx, tx, settings); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	_ = a.reloadSettings(ctx)
	a.Bump()
	if err := a.EnsureTemplateTokens(ctx); err != nil {
		return nil, err
	}
	a.log.Info("backup imported", "nodes", len(b.Nodes), "subs", len(b.Subs), "templates", len(b.Templates))
	return &ImportSummary{Templates: len(b.Templates), Sources: len(b.Sources), Nodes: len(b.Nodes), Subs: len(b.Subs)}, nil
}

func replaceAll(ctx context.Context, tx *sql.Tx, b *Backup) error {
	for _, q := range []string{`DELETE FROM access_logs`, `DELETE FROM subs`, `DELETE FROM nodes`, `DELETE FROM sources`, `DELETE FROM templates`} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	now := time.Now().Unix()
	ts := func(t time.Time) int64 {
		if t.IsZero() {
			return now
		}
		return t.Unix()
	}
	for _, t := range b.Templates {
		if _, err := tx.ExecContext(ctx, `INSERT INTO templates(id, name, format, content, token, builtin, created_at, updated_at) VALUES(?,?,?,?,?,?,?,?)`, t.ID, t.Name, t.Format, t.Content, t.Token, boolToInt(t.Builtin), ts(t.CreatedAt), ts(t.UpdatedAt)); err != nil {
			return fmt.Errorf("template %d: %w", t.ID, err)
		}
	}
	for _, s := range b.Sources {
		tags, _ := json.Marshal(nonNil(s.Tags))
		var last any
		if s.LastSyncAt != nil {
			last = s.LastSyncAt.Unix()
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO sources(id, name, url, tags, enabled, last_sync_at, last_error, last_count, created_at, updated_at) VALUES(?,?,?,?,?,?,?,?,?,?)`,
			s.ID, s.Name, s.URL, string(tags), boolToInt(s.Enabled), last, s.LastError, s.LastCount, ts(s.CreatedAt), ts(s.UpdatedAt)); err != nil {
			return fmt.Errorf("source %d: %w", s.ID, err)
		}
	}
	for _, n := range b.Nodes {
		params, _ := json.Marshal(n.Params)
		tags, _ := json.Marshal(nonNil(n.Tags))
		var src any
		if n.SourceID != nil {
			src = *n.SourceID
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO nodes(id, name, type, server, port, params_json, raw, tags, enabled, sort, source_id, created_at, updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			n.ID, n.Name, n.Type, n.Server, n.Port, string(params), n.Raw, string(tags), boolToInt(n.Enabled), n.Sort, src, ts(n.CreatedAt), ts(n.UpdatedAt)); err != nil {
			return fmt.Errorf("node %d: %w", n.ID, err)
		}
	}
	for _, s := range b.Subs {
		ids, _ := json.Marshal(nonNilIDs(s.NodeIDs))
		tags, _ := json.Marshal(nonNil(s.ScopeTags))
		var exp any
		if s.ExpireAt != nil {
			exp = s.ExpireAt.Unix()
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO subs(id, name, note, token, node_scope, node_ids_json, scope_tags_json, template_id, default_format, expire_at, traffic_total, traffic_used, enabled, created_at, updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			s.ID, s.Name, s.Note, s.Token, s.NodeScope, string(ids), string(tags), s.TemplateID, s.DefaultFormat, exp, s.TrafficTotal, s.TrafficUsed, boolToInt(s.Enabled), ts(s.CreatedAt), ts(s.UpdatedAt)); err != nil {
			return fmt.Errorf("sub %d: %w", s.ID, err)
		}
	}
	return nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func nonNilIDs(s []int64) []int64 {
	if s == nil {
		return []int64{}
	}
	return s
}

// IsNotImplemented reports whether err is the sing-box stub error.
func IsNotImplemented(err error) bool { return errors.Is(err, generator.ErrNotImplemented) }
