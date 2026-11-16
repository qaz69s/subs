// Package service implements the business logic between HTTP handlers and
// the store: validation, name de-duplication, cache invalidation,
// subscription rendering, remote sync and authentication.
package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/clash-sub/clash-sub/internal/config"
	"github.com/clash-sub/clash-sub/internal/model"
	"github.com/clash-sub/clash-sub/internal/security"
	"github.com/clash-sub/clash-sub/internal/store"
	"github.com/clash-sub/clash-sub/internal/updater"
)

// Error is a client-facing error with an HTTP status and stable code.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Message }

func badRequest(code, format string, a ...any) *Error {
	return &Error{Status: 400, Code: code, Message: fmt.Sprintf(format, a...)}
}

// ErrNotFound is returned for missing resources (and invalid tokens).
var ErrNotFound = &Error{Status: 404, Code: "not_found", Message: "资源不存在"}

func conflict(code, msg string) *Error { return &Error{Status: 409, Code: code, Message: msg} }

func mapStoreErr(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return ErrNotFound
	}
	return err
}

// App is the service facade.
type App struct {
	st      *store.Store
	cfg     *config.Config
	log     *slog.Logger
	fetcher *security.Fetcher

	sessionKey []byte

	version atomic.Uint64

	cacheMu  sync.RWMutex
	outCache map[string][]byte
	tokenMap map[[32]byte]*model.Sub
	tokenVer uint64

	flightMu sync.Mutex
	flights  map[string]*flight

	logCh   chan model.AccessLog
	syncMu  sync.Mutex
	stopped chan struct{}
	wg      sync.WaitGroup

	settingsMu sync.RWMutex
	settings   Settings
}

// New constructs the service and runs first-start initialisation.
func New(ctx context.Context, st *store.Store, cfg *config.Config, log *slog.Logger) (*App, error) {
	a := &App{
		st:       st,
		cfg:      cfg,
		log:      log,
		fetcher:  security.NewFetcher(20*time.Second, 5<<20),
		outCache: map[string][]byte{},
		logCh:    make(chan model.AccessLog, 2048),
		stopped:  make(chan struct{}),
	}
	if err := a.init(ctx); err != nil {
		return nil, err
	}
	if rm := updater.PruneBackups(updater.DBBackupGlob(cfg.DataDir), updater.KeepBackups); len(rm) > 0 {
		log.Info("removed old update backups", "count", len(rm))
	}
	// Older versions left deleted nodes' ids in manual selections.
	if n, err := st.PruneSubNodeIDs(ctx, st.DB); err != nil {
		return nil, err
	} else if n > 0 {
		log.Info("removed deleted nodes from subscriptions", "subs", n)
	}
	return a, nil
}

// Store exposes the store (used by tests and the CLI).
func (a *App) Store() *store.Store { return a.st }

// Fetcher exposes the remote fetcher (tests toggle AllowPrivate).
func (a *App) Fetcher() *security.Fetcher { return a.fetcher }

func (a *App) init(ctx context.Context) error {
	// Admin account.
	if _, err := a.st.GetAdmin(ctx); errors.Is(err, store.ErrNotFound) {
		if err := CheckInitialPassword(a.cfg.AdminPass); err != nil {
			return err
		}
		if err := validUsername(a.cfg.AdminUser); err != nil {
			return err
		}
		h, err := security.HashPassword(a.cfg.AdminPass)
		if err != nil {
			return err
		}
		if err := a.st.UpsertAdmin(ctx, a.cfg.AdminUser, h); err != nil {
			return err
		}
		a.log.Info("admin account initialised", "username", a.cfg.AdminUser)
	} else if err != nil {
		return err
	}
	// Configs get share tokens (rows from before 1.8.0 have none).
	if err := a.EnsureTemplateTokens(ctx); err != nil {
		return err
	}
	// Session key: SESSION_SECRET, or a random key persisted in settings.
	kv, err := a.st.GetSettings(ctx)
	if err != nil {
		return err
	}
	switch {
	case a.cfg.SessionSecret != "":
		a.sessionKey = []byte(a.cfg.SessionSecret)
	case kv["session_secret"] != "":
		a.sessionKey = []byte(kv["session_secret"])
	default:
		tok, err := security.NewToken(32)
		if err != nil {
			return err
		}
		if err := a.st.SetSettings(ctx, nil, map[string]string{"session_secret": tok}); err != nil {
			return err
		}
		a.sessionKey = []byte(tok)
		a.log.Warn("SESSION_SECRET not set; generated a random key and stored it in the database")
	}
	return a.reloadSettings(ctx)
}

// CheckInitialPassword enforces a minimum policy on ADMIN_PASS.
func CheckInitialPassword(pw string) error {
	if pw == "" {
		return errors.New("首次启动需要设置环境变量 ADMIN_PASS")
	}
	if pw == "change-me" {
		return errors.New("ADMIN_PASS 仍是示例值 change-me，请改成强密码")
	}
	if utf8.RuneCountInString(pw) < 8 || len(pw) > 128 {
		return errors.New("ADMIN_PASS 长度需在 8~128 个字符之间")
	}
	return nil
}

func validUsername(u string) error {
	if u == "" || len(u) > 64 {
		return errors.New("ADMIN_USER 长度需在 1~64 之间")
	}
	for _, r := range u {
		if r <= ' ' || r == 0x7f {
			return errors.New("ADMIN_USER 不能包含空白或控制字符")
		}
	}
	return nil
}

// ResetAdmin re-applies ADMIN_USER/ADMIN_PASS (CLI recovery path).
func ResetAdmin(ctx context.Context, st *store.Store, user, pass string) error {
	if err := CheckInitialPassword(pass); err != nil {
		return err
	}
	if err := validUsername(user); err != nil {
		return err
	}
	h, err := security.HashPassword(pass)
	if err != nil {
		return err
	}
	return st.UpsertAdmin(ctx, user, h)
}

// Bump invalidates every cached subscription output. It is called after
// any change to nodes, subscriptions, templates or settings.
func (a *App) Bump() {
	a.version.Add(1)
	a.cacheMu.Lock()
	a.outCache = map[string][]byte{}
	a.cacheMu.Unlock()
}

// Version returns the current global data version.
func (a *App) Version() uint64 { return a.version.Load() }

// Start launches background workers (access log writer, sync scheduler,
// housekeeping). Stop waits for them.
func (a *App) Start() {
	a.wg.Add(3)
	go a.logWorker()
	go a.scheduler()
	go a.updateWatcher()
}

// Stop flushes logs and stops workers.
func (a *App) Stop() {
	close(a.stopped)
	a.wg.Wait()
}

// ---------- settings ----------

// Settings are admin-editable runtime settings.
type Settings struct {
	SiteName            string `json:"site_name"`
	PublicBaseURL       string `json:"public_base_url"`
	LogRetention        int    `json:"log_retention"`
	SyncIntervalMinutes int    `json:"sync_interval_minutes"`
	UpdateIntervalHours int    `json:"update_interval_hours"`
	// Read-only, derived.
	EffectiveBaseURL string `json:"effective_base_url"`
	EnvBaseURL       string `json:"env_base_url"`
}

func (a *App) reloadSettings(ctx context.Context) error {
	kv, err := a.st.GetSettings(ctx)
	if err != nil {
		return err
	}
	s := Settings{SiteName: "Clash 订阅管理", LogRetention: 1000, SyncIntervalMinutes: 360, UpdateIntervalHours: 24}
	if v := kv["site_name"]; v != "" {
		s.SiteName = v
	}
	s.PublicBaseURL = kv["public_base_url"]
	if v, err := strconv.Atoi(kv["log_retention"]); err == nil {
		s.LogRetention = v
	}
	if v, err := strconv.Atoi(kv["sync_interval_minutes"]); err == nil {
		s.SyncIntervalMinutes = v
	}
	if v, err := strconv.Atoi(kv["update_interval_hours"]); err == nil {
		s.UpdateIntervalHours = v
	}
	s.EnvBaseURL = a.cfg.PublicBaseURL
	s.EffectiveBaseURL = s.PublicBaseURL
	if s.EffectiveBaseURL == "" {
		s.EffectiveBaseURL = a.cfg.PublicBaseURL
	}
	a.settingsMu.Lock()
	a.settings = s
	a.settingsMu.Unlock()
	return nil
}

// GetSettings returns current settings.
func (a *App) GetSettings() Settings {
	a.settingsMu.RLock()
	defer a.settingsMu.RUnlock()
	return a.settings
}

// SettingsPatch is a partial update.
type SettingsPatch struct {
	SiteName            *string `json:"site_name"`
	PublicBaseURL       *string `json:"public_base_url"`
	LogRetention        *int    `json:"log_retention"`
	SyncIntervalMinutes *int    `json:"sync_interval_minutes"`
	UpdateIntervalHours *int    `json:"update_interval_hours"`
}

// UpdateSettings validates and saves a patch.
func (a *App) UpdateSettings(ctx context.Context, p SettingsPatch) (Settings, error) {
	kv := map[string]string{}
	if p.SiteName != nil {
		v := strings.TrimSpace(*p.SiteName)
		if v == "" || utf8.RuneCountInString(v) > 64 {
			return Settings{}, badRequest("invalid_site_name", "站点名称长度需在 1~64 个字符之间")
		}
		kv["site_name"] = v
	}
	if p.PublicBaseURL != nil {
		v := strings.TrimRight(strings.TrimSpace(*p.PublicBaseURL), "/")
		if v != "" {
			if err := config.ValidateBaseURL(v); err != nil {
				return Settings{}, badRequest("invalid_base_url", "订阅域名%v", err)
			}
		}
		kv["public_base_url"] = v
	}
	if p.LogRetention != nil {
		if *p.LogRetention < 100 || *p.LogRetention > 100000 {
			return Settings{}, badRequest("invalid_log_retention", "日志保留条数需在 100~100000 之间")
		}
		kv["log_retention"] = strconv.Itoa(*p.LogRetention)
	}
	if p.SyncIntervalMinutes != nil {
		v := *p.SyncIntervalMinutes
		if v != 0 && (v < 5 || v > 10080) {
			return Settings{}, badRequest("invalid_sync_interval", "同步间隔需为 0（关闭）或 5~10080 分钟")
		}
		kv["sync_interval_minutes"] = strconv.Itoa(v)
	}
	if p.UpdateIntervalHours != nil {
		if *p.UpdateIntervalHours < 1 || *p.UpdateIntervalHours > 168 {
			return Settings{}, badRequest("invalid_update_interval", "客户端更新间隔需在 1~168 小时之间")
		}
		kv["update_interval_hours"] = strconv.Itoa(*p.UpdateIntervalHours)
	}
	if err := a.st.SetSettings(ctx, nil, kv); err != nil {
		return Settings{}, err
	}
	if err := a.reloadSettings(ctx); err != nil {
		return Settings{}, err
	}
	a.Bump()
	return a.GetSettings(), nil
}

// SubURL builds the public subscription URL. It never uses the request
// Host header; an empty string means no base URL is configured.
func (a *App) SubURL(token string) string {
	base := a.GetSettings().EffectiveBaseURL
	if base == "" {
		return ""
	}
	return base + "/s/" + token
}

// ---------- helpers ----------

func normTags(in []string) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for _, t := range in {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		if utf8.RuneCountInString(t) > 32 {
			return nil, badRequest("invalid_tag", "标签“%s”过长（最多 32 个字符）", t)
		}
		if strings.ContainsAny(t, ",\n\r\x00") {
			return nil, badRequest("invalid_tag", "标签不能包含逗号或换行")
		}
		k := strings.ToLower(t)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, t)
	}
	if len(out) > 16 {
		return nil, badRequest("too_many_tags", "标签最多 16 个")
	}
	return out, nil
}

// uniqueName appends " 2", " 3", ... until name is not taken.
func uniqueName(name string, taken map[string]int64, self int64) string {
	if id, ok := taken[name]; !ok || id == self {
		return name
	}
	for i := 2; ; i++ {
		c := name + " " + strconv.Itoa(i)
		if id, ok := taken[c]; !ok || id == self {
			return c
		}
	}
}

func tokenKey(t string) [32]byte { return sha256.Sum256([]byte(t)) }

func jsonSize(v any) int {
	b, _ := json.Marshal(v)
	return len(b)
}
