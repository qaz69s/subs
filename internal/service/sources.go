package service

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/clash-sub/clash-sub/internal/model"
	"github.com/clash-sub/clash-sub/internal/parser"
	"github.com/clash-sub/clash-sub/internal/security"
	"github.com/clash-sub/clash-sub/internal/store"
)

// SyncUserAgent is sent to remote subscription servers; "clash.meta" makes
// most providers return Mihomo YAML.
const SyncUserAgent = "clash.meta (clash-sub)"

// ListSources returns remote sources.
func (a *App) ListSources(ctx context.Context) ([]*model.Source, error) {
	return a.st.ListSources(ctx, nil)
}

// SourceInput creates or patches a source.
type SourceInput struct {
	Name    *string   `json:"name"`
	URL     *string   `json:"url"`
	Tags    *[]string `json:"tags"`
	Enabled *bool     `json:"enabled"`
}

func applySource(s *model.Source, in SourceInput) error {
	if in.Name != nil {
		v := strings.TrimSpace(*in.Name)
		if v == "" || utf8.RuneCountInString(v) > 64 {
			return badRequest("invalid_name", "名称长度需在 1~64 个字符之间")
		}
		s.Name = v
	}
	if in.URL != nil {
		v := strings.TrimSpace(*in.URL)
		if _, err := security.ValidateURL(v); err != nil {
			return badRequest("invalid_url", "订阅地址无效：%v", err)
		}
		s.URL = v
	}
	if in.Tags != nil {
		t, err := normTags(*in.Tags)
		if err != nil {
			return err
		}
		s.Tags = t
	}
	if in.Enabled != nil {
		s.Enabled = *in.Enabled
	}
	return nil
}

// CreateSource adds a remote source (call SyncSource to fetch it).
func (a *App) CreateSource(ctx context.Context, in SourceInput) (*model.Source, error) {
	if in.Name == nil || in.URL == nil {
		return nil, badRequest("missing_fields", "请填写名称和订阅地址")
	}
	s := &model.Source{Enabled: true, Tags: []string{}}
	if err := applySource(s, in); err != nil {
		return nil, err
	}
	if err := a.st.InsertSource(ctx, nil, s); err != nil {
		return nil, err
	}
	return s, nil
}

// UpdateSource patches a source.
func (a *App) UpdateSource(ctx context.Context, id int64, in SourceInput) (*model.Source, error) {
	s, err := a.st.GetSource(ctx, id)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	if err := applySource(s, in); err != nil {
		return nil, err
	}
	if err := a.st.UpdateSource(ctx, nil, s); err != nil {
		return nil, mapStoreErr(err)
	}
	return s, nil
}

// DeleteSource removes a source and the nodes it created.
func (a *App) DeleteSource(ctx context.Context, id int64) error {
	if err := a.st.DeleteSource(ctx, id); err != nil {
		return mapStoreErr(err)
	}
	a.Bump()
	return nil
}

// SyncResult reports a sync.
type SyncResult struct {
	Format  string             `json:"format"`
	Added   int                `json:"added"`
	Updated int                `json:"updated"`
	Removed int                `json:"removed"`
	Failed  []parser.LineError `json:"failed"`
}

// SyncSource fetches a source and reconciles its nodes by name: existing
// nodes keep their id, enabled flag, tags and order; new ones are added;
// vanished ones are removed. Nodes from other sources/manual are untouched.
func (a *App) SyncSource(ctx context.Context, id int64) (*SyncResult, error) {
	a.syncMu.Lock()
	defer a.syncMu.Unlock()
	src, err := a.st.GetSource(ctx, id)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	now := time.Now()
	body, err := a.fetcher.Fetch(ctx, src.URL, SyncUserAgent)
	var res parser.Result
	format := ""
	if err == nil {
		res, format, err = parser.ParseSubscription(body)
	}
	if err != nil {
		src.LastSyncAt, src.LastError = &now, err.Error()
		_ = a.st.UpdateSource(ctx, nil, src)
		a.log.Warn("source sync failed", "source_id", id, "err", err)
		return nil, badRequest("sync_failed", "同步失败：%v", err)
	}
	out := &SyncResult{Format: format, Failed: res.Failed}
	if out.Failed == nil {
		out.Failed = []parser.LineError{}
	}
	tx, err := a.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := a.reconcile(ctx, tx, src, res.Nodes, out); err != nil {
		return nil, err
	}
	src.LastSyncAt, src.LastError, src.LastCount = &now, "", len(res.Nodes)
	if len(res.Failed) > 0 {
		src.LastError = fmt.Sprintf("%d 条解析失败", len(res.Failed))
	}
	if err := a.st.UpdateSource(ctx, tx, src); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	a.Bump()
	a.log.Info("source synced", "source_id", id, "format", format, "added", out.Added, "updated", out.Updated, "removed", out.Removed, "failed", len(out.Failed))
	return out, nil
}

func (a *App) reconcile(ctx context.Context, tx *sql.Tx, src *model.Source, incoming []*model.Node, out *SyncResult) error {
	sid := src.ID
	all, err := a.st.ListNodes(ctx, tx, store.NodeFilter{})
	if err != nil {
		return err
	}
	existing := map[string]*model.Node{} // by original (source) name
	taken := map[string]int64{}
	for _, n := range all {
		taken[n.Name] = n.ID
		if n.SourceID != nil && *n.SourceID == sid {
			existing[n.Name] = n
		}
	}
	if len(taken)-len(existing)+len(incoming) > MaxNodes {
		return badRequest("too_many_nodes", "节点总数不能超过 %d", MaxNodes)
	}
	sort, err := a.st.MaxNodeSort(ctx, tx)
	if err != nil {
		return err
	}
	seen := map[int64]bool{}
	for _, n := range incoming {
		if old, ok := existing[n.Name]; ok && !seen[old.ID] {
			old.Type, old.Server, old.Port, old.Params, old.Raw = n.Type, n.Server, n.Port, n.Params, n.Raw
			if old.Raw == "" {
				old.Raw, _ = parser.Encode(old)
			}
			if err := a.st.UpdateNode(ctx, tx, old); err != nil {
				return err
			}
			seen[old.ID] = true
			out.Updated++
			continue
		}
		prepareImported(n, src.Tags)
		n.Name = uniqueName(n.Name, taken, 0)
		if n.Raw == "" {
			n.Raw, _ = parser.Encode(n)
		}
		sort += 10
		n.Sort = sort
		n.SourceID = &sid
		if err := a.st.InsertNode(ctx, tx, n); err != nil {
			return err
		}
		taken[n.Name] = n.ID
		seen[n.ID] = true
		out.Added++
	}
	var stale []int64
	for _, n := range existing {
		if !seen[n.ID] {
			stale = append(stale, n.ID)
		}
	}
	if len(stale) > 0 {
		c, err := a.st.DeleteNodes(ctx, tx, stale)
		if err != nil {
			return err
		}
		out.Removed = int(c)
	}
	return nil
}
