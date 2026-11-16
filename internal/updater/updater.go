// Package updater checks GitHub Releases for a newer clash-sub, stages the
// new binary in the data directory, and (as root, from a separate systemd
// unit) swaps it in and restarts the service.
//
// The web service itself runs sandboxed (ProtectSystem=strict) and cannot
// write /usr/local/bin. It only downloads and verifies; a tiny root oneshot
// unit (clash-sub-update.service, triggered by a .path unit watching
// <data>/update/ready.json) installs it. `clash-sub -install-updater` sets
// those units up.
package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

var apiBase = "https://api.github.com"

// DefaultRepo is the GitHub repository releases are read from.
const DefaultRepo = "qaz69s/subs"

const (
	maxBinary = 160 << 20

	sumsName    = "SHA256SUMS"
	readyFile   = "ready.json"
	stagedFile  = "clash-sub.new"
	resultFile  = "result.json"
	updateDir   = "update"
	UnitPath    = "/etc/systemd/system/clash-sub-update.path"
	UnitService = "/etc/systemd/system/clash-sub-update.service"
)

var repoRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,39}/[A-Za-z0-9_.-]{1,100}$`)

// ValidRepo reports whether s looks like "owner/name".
func ValidRepo(s string) bool { return repoRe.MatchString(s) }

// AssetName is the release asset for this platform.
func AssetName() string { return "clash-sub-" + runtime.GOOS + "-" + runtime.GOARCH }

// Release is what the UI shows about the latest release.
type Release struct {
	Version     string    `json:"version"`
	Tag         string    `json:"tag"`
	Name        string    `json:"name"`
	Notes       string    `json:"notes"`
	URL         string    `json:"url"`
	PublishedAt time.Time `json:"published_at"`
	HasAsset    bool      `json:"has_asset"`

	assetID int64
	sumsID  int64
}

// Client talks to GitHub.
type Client struct {
	Repo  string
	Token string
	HTTP  *http.Client
}

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 5 * time.Minute}
}

func (c *Client) get(ctx context.Context, url, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", "clash-sub-updater")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.http().Do(req)
	if err != nil {
		return nil, fmt.Errorf("连接 GitHub 失败：%w", err)
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		switch resp.StatusCode {
		case http.StatusNotFound:
			if c.Token == "" {
				return nil, errors.New("找不到仓库或还没有发布版本（私有仓库需要在设置里填写 GitHub Token）")
			}
			return nil, errors.New("找不到仓库或还没有发布版本")
		case http.StatusUnauthorized:
			return nil, errors.New("GitHub Token 无效或已过期")
		case http.StatusForbidden, http.StatusTooManyRequests:
			return nil, errors.New("GitHub 拒绝了请求（可能是频率限制），请稍后再试")
		}
		return nil, fmt.Errorf("GitHub 返回 %d", resp.StatusCode)
	}
	return resp, nil
}

// Latest fetches the latest release (or a specific tag when tag != "").
func (c *Client) Latest(ctx context.Context, tag string) (*Release, error) {
	if !ValidRepo(c.Repo) {
		return nil, errors.New("更新仓库格式应为 owner/name")
	}
	u := apiBase + "/repos/" + c.Repo + "/releases/latest"
	if tag != "" {
		u = apiBase + "/repos/" + c.Repo + "/releases/tags/" + tag
	}
	resp, err := c.get(ctx, u, "application/vnd.github+json")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var raw struct {
		TagName     string    `json:"tag_name"`
		Name        string    `json:"name"`
		Body        string    `json:"body"`
		HTMLURL     string    `json:"html_url"`
		PublishedAt time.Time `json:"published_at"`
		Assets      []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&raw); err != nil {
		return nil, fmt.Errorf("解析 GitHub 返回失败：%w", err)
	}
	r := &Release{Version: strings.TrimPrefix(raw.TagName, "v"), Tag: raw.TagName, Name: raw.Name,
		Notes: raw.Body, URL: raw.HTMLURL, PublishedAt: raw.PublishedAt}
	for _, a := range raw.Assets {
		switch a.Name {
		case AssetName():
			r.assetID = a.ID
		case sumsName:
			r.sumsID = a.ID
		}
	}
	r.HasAsset = r.assetID != 0 && r.sumsID != 0
	return r, nil
}

func (c *Client) asset(ctx context.Context, id int64, w io.Writer, limit int64) error {
	resp, err := c.get(ctx, fmt.Sprintf("%s/repos/%s/releases/assets/%d", apiBase, c.Repo, id), "application/octet-stream")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	n, err := io.Copy(w, io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return fmt.Errorf("下载失败：%w", err)
	}
	if n > limit {
		return errors.New("下载的文件过大")
	}
	return nil
}

// ExpectedSum reads SHA256SUMS of the release and returns this platform's hash.
func (c *Client) ExpectedSum(ctx context.Context, r *Release) (string, error) {
	var sb strings.Builder
	if err := c.asset(ctx, r.sumsID, &sb, 64<<10); err != nil {
		return "", err
	}
	for _, ln := range strings.Split(sb.String(), "\n") {
		f := strings.Fields(ln)
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == AssetName() && len(f[0]) == 64 {
			return strings.ToLower(f[0]), nil
		}
	}
	return "", errors.New("SHA256SUMS 里没有本平台的文件")
}

// Newer reports whether version a is newer than b ("1.10.0" > "1.9.2").
// A non-numeric current version (e.g. "dev") is never considered up to date.
func Newer(a, b string) bool {
	pa, oka := parseVer(a)
	pb, okb := parseVer(b)
	if !oka {
		return false
	}
	if !okb {
		return true
	}
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			return pa[i] > pb[i]
		}
	}
	return false
}

func parseVer(s string) ([3]int, bool) {
	var v [3]int
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	if i := strings.IndexAny(s, "-+"); i >= 0 {
		s = s[:i]
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return v, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return v, false
		}
		v[i] = n
	}
	return v, true
}

// Ready is written once the staged binary is verified; the root unit acts on it.
type Ready struct {
	From   string    `json:"from"`
	To     string    `json:"to"`
	Tag    string    `json:"tag"`
	SHA256 string    `json:"sha256"`
	DBBak  string    `json:"db_backup"`
	At     time.Time `json:"at"`
}

// Result is written by the root unit after an attempt.
type Result struct {
	OK      bool      `json:"ok"`
	From    string    `json:"from"`
	To      string    `json:"to"`
	Message string    `json:"message"`
	At      time.Time `json:"at"`
}

// Dir is <data>/update.
func Dir(dataDir string) string { return filepath.Join(dataDir, updateDir) }

// Installed reports whether the root updater units exist on this host.
func Installed() bool {
	_, err := os.Stat(UnitPath)
	return err == nil
}

// Pending returns the staged update, if any.
func Pending(dataDir string) *Ready {
	var r Ready
	b, err := os.ReadFile(filepath.Join(Dir(dataDir), readyFile))
	if err != nil || json.Unmarshal(b, &r) != nil {
		return nil
	}
	return &r
}

// LastResult returns the last apply result, if any.
func LastResult(dataDir string) *Result {
	var r Result
	b, err := os.ReadFile(filepath.Join(Dir(dataDir), resultFile))
	if err != nil || json.Unmarshal(b, &r) != nil {
		return nil
	}
	return &r
}

var stageMu sync.Mutex

// Stage downloads and verifies release r into <data>/update and writes
// ready.json. backupDB is called with a path to snapshot the database to.
func (c *Client) Stage(ctx context.Context, dataDir, current string, r *Release, backupDB func(string) error) error {
	if !stageMu.TryLock() {
		return errors.New("正在下载更新，请稍候")
	}
	defer stageMu.Unlock()
	if !r.HasAsset {
		return fmt.Errorf("该版本没有 %s 或 SHA256SUMS", AssetName())
	}
	want, err := c.ExpectedSum(ctx, r)
	if err != nil {
		return err
	}
	dir := Dir(dataDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(dir, readyFile))
	_ = os.Remove(filepath.Join(dir, resultFile))
	tmp := filepath.Join(dir, stagedFile+".part")
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o700)
	if err != nil {
		return err
	}
	h := sha256.New()
	err = c.asset(ctx, r.assetID, io.MultiWriter(f, h), maxBinary)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	got := hex.EncodeToString(h.Sum(nil))
	if got != want {
		_ = os.Remove(tmp)
		return errors.New("校验失败：下载的文件与 SHA256SUMS 不一致")
	}
	if err := os.Rename(tmp, filepath.Join(dir, stagedFile)); err != nil {
		return err
	}
	bak := filepath.Join(dataDir, "backup-before-"+r.Version+".db")
	_ = os.Remove(bak)
	if err := backupDB(bak); err != nil {
		return fmt.Errorf("备份数据库失败：%w", err)
	}
	rd := Ready{From: current, To: r.Version, Tag: r.Tag, SHA256: got, DBBak: bak, At: time.Now().UTC()}
	b, _ := json.Marshal(rd)
	if err := os.WriteFile(filepath.Join(dir, readyFile+".part"), b, 0o600); err != nil {
		return err
	}
	return os.Rename(filepath.Join(dir, readyFile+".part"), filepath.Join(dir, readyFile))
}
