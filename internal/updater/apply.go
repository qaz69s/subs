package updater

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

const serviceName = "clash-sub"

var verRe = regexp.MustCompile(`^[0-9A-Za-z.+-]{1,32}$`)

// Apply runs as root from clash-sub-update.service. It re-verifies the staged
// binary against the release's SHA256SUMS fetched by itself (repo and token
// come from root-owned config, never from the sandboxed service), installs
// it over target, restarts the service, and rolls back on failure.
func Apply(ctx context.Context, c *Client, dataDir, target string, logf func(string, ...any)) error {
	dir := Dir(dataDir)
	rd := Pending(dataDir)
	if rd == nil {
		logf("nothing to apply")
		return nil
	}
	_ = os.Remove(filepath.Join(dir, readyFile)) // one attempt per request
	res := Result{From: rd.From, To: rd.To}
	finish := func(ok bool, msg string) error {
		res.OK, res.Message, res.At = ok, msg, time.Now().UTC()
		writeResult(dataDir, res)
		_ = os.Remove(filepath.Join(dir, stagedFile))
		logf("%s", msg)
		if ok {
			return nil
		}
		return errors.New(msg)
	}
	if !verRe.MatchString(rd.To) || !verRe.MatchString(rd.From) || ("v"+rd.To != rd.Tag && rd.To != rd.Tag) {
		return finish(false, "更新请求无效")
	}
	staged := filepath.Join(dir, stagedFile)
	fi, err := os.Lstat(staged)
	if err != nil || !fi.Mode().IsRegular() {
		return finish(false, "没有找到已下载的新版本")
	}
	got, err := fileSum(staged)
	if err != nil {
		return finish(false, "读取新版本失败："+err.Error())
	}
	r, err := c.Latest(ctx, rd.Tag)
	if err != nil {
		return finish(false, "校验时访问 GitHub 失败："+err.Error())
	}
	want, err := c.ExpectedSum(ctx, r)
	if err != nil {
		return finish(false, "校验失败："+err.Error())
	}
	if got != want {
		return finish(false, "校验失败：文件与 GitHub 发布的 SHA256SUMS 不一致，已放弃更新")
	}

	bak := target + "." + rd.From + ".bak"
	if err := copyFile(target, bak, 0o755); err != nil {
		return finish(false, "备份当前程序失败："+err.Error())
	}
	if err := copyFile(staged, target+".new", 0o755); err != nil {
		return finish(false, "写入新程序失败："+err.Error())
	}
	if err := os.Rename(target+".new", target); err != nil {
		return finish(false, "替换程序失败："+err.Error())
	}
	logf("installed %s -> %s, restarting", rd.From, rd.To)
	if healthy(ctx) {
		for _, p := range PruneBackups(target+".*.bak", KeepBackups) {
			logf("removed old binary backup %s", p)
		}
		return finish(true, fmt.Sprintf("已从 %s 更新到 %s", rd.From, rd.To))
	}

	// Roll back: old binary, and the pre-update database (a failed start may
	// have migrated it to a schema the old binary refuses).
	logf("new version failed to start, rolling back")
	_ = run(ctx, "systemctl", "stop", serviceName)
	_ = copyFile(bak, target+".new", 0o755)
	_ = os.Rename(target+".new", target)
	if rd.DBBak != "" && filepath.Dir(rd.DBBak) == filepath.Clean(dataDir) {
		if _, err := os.Stat(rd.DBBak); err == nil {
			db := filepath.Join(dataDir, "app.db")
			_ = os.Remove(db + "-wal")
			_ = os.Remove(db + "-shm")
			if err := copyFile(rd.DBBak, db, 0o600); err == nil {
				chownLike(db, dataDir)
			}
		}
	}
	_ = run(ctx, "systemctl", "start", serviceName)
	return finish(false, fmt.Sprintf("%s 启动失败，已回滚到 %s", rd.To, rd.From))
}

func healthy(ctx context.Context) bool {
	if err := run(ctx, "systemctl", "restart", serviceName); err != nil {
		return false
	}
	// Must stay active for a few seconds (Restart=on-failure would flap).
	ok := 0
	for i := 0; i < 15; i++ {
		time.Sleep(time.Second)
		out, _ := exec.CommandContext(ctx, "systemctl", "is-active", serviceName).Output()
		if strings.TrimSpace(string(out)) == "active" {
			ok++
			if ok >= 5 {
				return true
			}
		} else {
			ok = 0
		}
	}
	return false
}

func run(ctx context.Context, name string, args ...string) error {
	var eb bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stderr = &eb
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s: %v %s", name, strings.Join(args, " "), err, strings.TrimSpace(eb.String()))
	}
	return nil
}

func fileSum(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, io.LimitReader(f, maxBinary+1)); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp, mode); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

// chownLike gives p the owner of ref (the data dir belongs to the service user).
func chownLike(p, ref string) {
	if fi, err := os.Stat(ref); err == nil {
		if st, ok := fi.Sys().(*syscall.Stat_t); ok {
			_ = os.Chown(p, int(st.Uid), int(st.Gid))
		}
	}
}

func writeResult(dataDir string, r Result) {
	b, _ := json.Marshal(r)
	p := filepath.Join(Dir(dataDir), resultFile)
	if err := os.WriteFile(p, b, 0o600); err == nil {
		chownLike(p, dataDir)
	}
}

const pathUnit = `[Unit]
Description=Watch for a staged clash-sub update

[Path]
PathExists=%[1]s/update/ready.json
Unit=clash-sub-update.service

[Install]
WantedBy=multi-user.target
`

const serviceUnit = `[Unit]
Description=Install a staged clash-sub update
After=network-online.target

[Service]
Type=oneshot
Environment=APP_DATA_DIR=%[1]s
EnvironmentFile=-/etc/clash-sub/clash-sub.env
ExecStart=%[2]s -apply-update
TimeoutStartSec=300
`

// Install writes and enables the root updater units.
func Install(ctx context.Context, dataDir, exe string) error {
	if os.Geteuid() != 0 {
		return errors.New("需要 root 权限运行")
	}
	if err := os.WriteFile(UnitPath, []byte(fmt.Sprintf(pathUnit, dataDir)), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(UnitService, []byte(fmt.Sprintf(serviceUnit, dataDir, exe)), 0o644); err != nil {
		return err
	}
	if err := run(ctx, "systemctl", "daemon-reload"); err != nil {
		return err
	}
	return run(ctx, "systemctl", "enable", "--now", "clash-sub-update.path")
}
