package service

import (
	"context"
	"os"
	"sync"
	"time"

	"github.com/clash-sub/clash-sub/internal/updater"
)

// UpdateInfo is the 版本与更新 panel state.
type UpdateInfo struct {
	Current   string           `json:"current"`
	Repo      string           `json:"repo"`
	Platform  string           `json:"platform"`
	Installed bool             `json:"updater_installed"`
	Latest    *updater.Release `json:"latest,omitempty"`
	Available bool             `json:"available"`
	CheckedAt *time.Time       `json:"checked_at,omitempty"`
	CheckErr  string           `json:"check_error,omitempty"`
	Pending   *updater.Ready   `json:"pending,omitempty"`
	Result    *updater.Result  `json:"last_result,omitempty"`
	Staging   bool             `json:"staging"`
	StageErr  string           `json:"stage_error,omitempty"`
}

type updateState struct {
	mu        sync.Mutex
	latest    *updater.Release
	checkedAt time.Time
	checkErr  string
	staging   bool
	stageErr  string
}

var upd updateState

func (a *App) updClient() *updater.Client {
	return &updater.Client{Repo: a.cfg.UpdateRepo, Token: a.cfg.UpdateToken}
}

// UpdateStatus returns cached state; force re-checks GitHub (cached 10 min otherwise).
func (a *App) UpdateStatus(ctx context.Context, force bool) UpdateInfo {
	upd.mu.Lock()
	stale := time.Since(upd.checkedAt) > 10*time.Minute
	upd.mu.Unlock()
	if force || stale {
		cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		r, err := a.updClient().Latest(cctx, "")
		cancel()
		upd.mu.Lock()
		upd.checkedAt = time.Now()
		if err != nil {
			upd.checkErr = err.Error()
		} else {
			upd.latest, upd.checkErr = r, ""
		}
		upd.mu.Unlock()
	}
	upd.mu.Lock()
	defer upd.mu.Unlock()
	info := UpdateInfo{
		Current: a.cfg.Version, Repo: a.cfg.UpdateRepo, Platform: updater.AssetName(),
		Installed: updater.Installed(), Latest: upd.latest, CheckErr: upd.checkErr,
		Pending: updater.Pending(a.cfg.DataDir), Result: updater.LastResult(a.cfg.DataDir),
		Staging: upd.staging, StageErr: upd.stageErr,
	}
	if !upd.checkedAt.IsZero() {
		t := upd.checkedAt.UTC()
		info.CheckedAt = &t
	}
	if upd.latest != nil {
		info.Available = updater.Newer(upd.latest.Version, a.cfg.Version) && upd.latest.HasAsset
	}
	return info
}

// StartUpdate downloads + verifies the latest release in the background and
// hands it to the root updater unit.
func (a *App) StartUpdate(ctx context.Context) error {
	if !updater.Installed() {
		return badRequest("updater_missing", "这台服务器还没安装更新服务，请先用 root 执行：%s -install-updater", exePath())
	}
	info := a.UpdateStatus(ctx, true)
	if info.CheckErr != "" {
		return badRequest("update_check_failed", "%s", info.CheckErr)
	}
	if !info.Available {
		return badRequest("no_update", "已经是最新版本")
	}
	upd.mu.Lock()
	if upd.staging {
		upd.mu.Unlock()
		return conflict("update_running", "正在下载更新，请稍候")
	}
	upd.staging, upd.stageErr = true, ""
	upd.mu.Unlock()
	rel := info.Latest
	go func() {
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		err := a.updClient().Stage(sctx, a.cfg.DataDir, a.cfg.Version, rel, func(dst string) error {
			_, err := a.st.DB.ExecContext(sctx, `VACUUM INTO ?`, dst)
			return err
		})
		upd.mu.Lock()
		upd.staging = false
		if err != nil {
			upd.stageErr = err.Error()
			a.log.Warn("update staging failed", "err", err)
		} else {
			a.log.Info("update staged", "to", rel.Version)
		}
		upd.mu.Unlock()
	}()
	return nil
}

func exePath() string {
	if p, err := os.Executable(); err == nil {
		return p
	}
	return "/usr/local/bin/clash-sub"
}
