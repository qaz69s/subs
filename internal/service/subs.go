package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/clash-sub/clash-sub/internal/generator"
	"github.com/clash-sub/clash-sub/internal/model"
	"github.com/clash-sub/clash-sub/internal/security"
	"github.com/clash-sub/clash-sub/internal/store"
)

// TokenBytes is the random length of subscription tokens (43 chars).
const TokenBytes = 32

// SubView is a subscription as returned to the admin UI.
type SubView struct {
	*model.Sub
	URL        string     `json:"url"`
	URLClash   string     `json:"url_clash"`  // URL + ?target=clash
	URLBase64  string     `json:"url_base64"` // URL + ?target=base64
	LastAccess *time.Time `json:"last_access"`
	Expired    bool       `json:"expired"`
	// NodeCount is how many enabled nodes the subscription serves now
	// (list endpoint only; -1 elsewhere).
	NodeCount int `json:"node_count"`
}

// OptTime distinguishes "absent" from "null" in PATCH bodies.
type OptTime struct {
	Set bool
	Val *time.Time
}

// UnmarshalJSON implements json.Unmarshaler.
func (o *OptTime) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" || string(b) == `""` {
		o.Val = nil
		return nil
	}
	var t time.Time
	if err := json.Unmarshal(b, &t); err != nil {
		return errors.New("时间格式应为 RFC3339，如 2026-12-31T23:59:59+08:00")
	}
	o.Val = &t
	return nil
}

// SubInput creates or patches a subscription.
type SubInput struct {
	Name         *string   `json:"name"`
	Note         *string   `json:"note"`
	NodeScope    *string   `json:"node_scope"`
	NodeIDs      *[]int64  `json:"node_ids"`
	ScopeTags    *[]string `json:"scope_tags"`
	TemplateID   *int64    `json:"template_id"`
	ExpireAt     OptTime   `json:"expire_at"`
	TrafficTotal *int64    `json:"traffic_total"`
	TrafficUsed  *int64    `json:"traffic_used"`
	Enabled      *bool     `json:"enabled"`
}

func (a *App) view(s *model.Sub, last map[int64]time.Time) SubView {
	v := SubView{Sub: s, URL: a.SubURL(s.Token), Expired: s.Expired(time.Now()), NodeCount: -1}
	if v.URL != "" {
		v.URLClash, v.URLBase64 = v.URL+"?target=clash", v.URL+"?target=base64"
	}
	if t, ok := last[s.ID]; ok {
		v.LastAccess = &t
	}
	return v
}

// ListSubs returns every subscription.
func (a *App) ListSubs(ctx context.Context) ([]SubView, error) {
	subs, err := a.st.ListSubs(ctx, nil)
	if err != nil {
		return nil, err
	}
	last, err := a.st.LastAccessPerSub(ctx)
	if err != nil {
		return nil, err
	}
	en := true
	all, err := a.st.ListNodes(ctx, nil, store.NodeFilter{Enabled: &en})
	if err != nil {
		return nil, err
	}
	out := make([]SubView, 0, len(subs))
	for _, s := range subs {
		v := a.view(s, last)
		v.NodeCount = len(filterNodes(append([]*model.Node(nil), all...), s))
		out = append(out, v)
	}
	return out, nil
}

// GetSub returns one subscription.
func (a *App) GetSub(ctx context.Context, id int64) (SubView, error) {
	s, err := a.st.GetSub(ctx, nil, id)
	if err != nil {
		return SubView{}, mapStoreErr(err)
	}
	last, err := a.st.LastAccessPerSub(ctx)
	if err != nil {
		return SubView{}, err
	}
	return a.view(s, last), nil
}

func (a *App) applySubInput(ctx context.Context, s *model.Sub, in SubInput) error {
	if in.Name != nil {
		v := strings.TrimSpace(*in.Name)
		if v == "" || utf8.RuneCountInString(v) > 64 {
			return badRequest("invalid_name", "订阅名称长度需在 1~64 个字符之间")
		}
		s.Name = v
	}
	if in.Note != nil {
		if utf8.RuneCountInString(*in.Note) > 500 {
			return badRequest("invalid_note", "备注最多 500 个字符")
		}
		s.Note = *in.Note
	}
	if in.NodeScope != nil {
		switch *in.NodeScope {
		case model.ScopeAll, model.ScopeGroups, model.ScopeManual:
			s.NodeScope = *in.NodeScope
		default:
			return badRequest("invalid_scope", "节点范围只能是 all、groups 或 manual")
		}
	}
	if in.NodeIDs != nil {
		if len(*in.NodeIDs) > MaxNodes {
			return badRequest("too_many_ids", "节点数量过多")
		}
		s.NodeIDs = append([]int64{}, *in.NodeIDs...)
	}
	if in.ScopeTags != nil {
		t, err := normTags(*in.ScopeTags)
		if err != nil {
			return err
		}
		s.ScopeTags = t
	}
	if s.NodeScope == model.ScopeGroups && len(s.ScopeTags) == 0 {
		return badRequest("empty_scope_tags", "按分组选择节点时至少选择一个分组")
	}
	// Configs are independent of subscriptions since 1.8.0.
	s.TemplateID = 0
	if in.ExpireAt.Set {
		s.ExpireAt = in.ExpireAt.Val
		if s.ExpireAt != nil {
			t := s.ExpireAt.UTC().Truncate(time.Second)
			s.ExpireAt = &t
		}
	}
	if in.TrafficTotal != nil {
		if *in.TrafficTotal < 0 || *in.TrafficTotal > 1<<60 {
			return badRequest("invalid_traffic", "流量上限无效")
		}
		s.TrafficTotal = *in.TrafficTotal
	}
	if in.TrafficUsed != nil {
		if *in.TrafficUsed < 0 || *in.TrafficUsed > 1<<60 {
			return badRequest("invalid_traffic", "已用流量无效")
		}
		s.TrafficUsed = *in.TrafficUsed
	}
	if in.Enabled != nil {
		s.Enabled = *in.Enabled
	}
	return nil
}

// CreateSub creates a subscription with a fresh random token.
func (a *App) CreateSub(ctx context.Context, in SubInput) (SubView, error) {
	s := &model.Sub{NodeScope: model.ScopeAll, Enabled: true, NodeIDs: []int64{}, ScopeTags: []string{}}
	if in.Name == nil {
		return SubView{}, badRequest("invalid_name", "请填写订阅名称")
	}
	if err := a.applySubInput(ctx, s, in); err != nil {
		return SubView{}, err
	}
	tok, err := security.NewToken(TokenBytes)
	if err != nil {
		return SubView{}, err
	}
	s.Token = tok
	if err := a.st.InsertSub(ctx, nil, s); err != nil {
		return SubView{}, err
	}
	a.Bump()
	a.log.Info("subscription created", "sub_id", s.ID, "token", security.MaskToken(s.Token))
	return a.view(s, nil), nil
}

// UpdateSub patches a subscription.
func (a *App) UpdateSub(ctx context.Context, id int64, in SubInput) (SubView, error) {
	s, err := a.st.GetSub(ctx, nil, id)
	if err != nil {
		return SubView{}, mapStoreErr(err)
	}
	if err := a.applySubInput(ctx, s, in); err != nil {
		return SubView{}, err
	}
	if err := a.st.UpdateSub(ctx, nil, s); err != nil {
		return SubView{}, mapStoreErr(err)
	}
	a.Bump()
	last, _ := a.st.LastAccessPerSub(ctx)
	return a.view(s, last), nil
}

// DeleteSub removes a subscription.
func (a *App) DeleteSub(ctx context.Context, id int64) error {
	if err := a.st.DeleteSub(ctx, id); err != nil {
		return mapStoreErr(err)
	}
	a.Bump()
	return nil
}

// ResetToken issues a new token; the old URL stops working immediately.
func (a *App) ResetToken(ctx context.Context, id int64) (SubView, error) {
	s, err := a.st.GetSub(ctx, nil, id)
	if err != nil {
		return SubView{}, mapStoreErr(err)
	}
	old := s.Token
	tok, err := security.NewToken(TokenBytes)
	if err != nil {
		return SubView{}, err
	}
	s.Token = tok
	if err := a.st.UpdateSub(ctx, nil, s); err != nil {
		return SubView{}, err
	}
	a.Bump()
	a.log.Info("subscription token reset", "sub_id", s.ID, "old", security.MaskToken(old), "new", security.MaskToken(tok))
	last, _ := a.st.LastAccessPerSub(ctx)
	return a.view(s, last), nil
}

// visibleNodes returns enabled nodes in scope, in global sort order.
func (a *App) visibleNodes(ctx context.Context, s *model.Sub) ([]*model.Node, error) {
	en := true
	all, err := a.st.ListNodes(ctx, nil, store.NodeFilter{Enabled: &en})
	if err != nil {
		return nil, err
	}
	return filterNodes(all, s), nil
}

// filterNodes keeps the nodes in the subscription's scope (reuses all's backing array).
func filterNodes(all []*model.Node, s *model.Sub) []*model.Node {
	switch s.NodeScope {
	case model.ScopeGroups:
		want := map[string]bool{}
		for _, t := range s.ScopeTags {
			want[strings.ToLower(t)] = true
		}
		out := all[:0]
		for _, n := range all {
			for _, t := range n.Tags {
				if want[strings.ToLower(t)] {
					out = append(out, n)
					break
				}
			}
		}
		return out
	case model.ScopeManual:
		want := map[int64]bool{}
		for _, id := range s.NodeIDs {
			want[id] = true
		}
		out := all[:0]
		for _, n := range all {
			if want[n.ID] {
				out = append(out, n)
			}
		}
		return out
	}
	return all
}

// mihomoOnly drops nodes Mihomo cannot load (juicity, tsubasa, tidal).
func mihomoOnly(nodes []*model.Node) []*model.Node { return dropTypes(nodes, model.MihomoUnsupported) }

// stashOnly drops nodes Stash cannot load (tsubasa, tidal).
func stashOnly(nodes []*model.Node) []*model.Node { return dropTypes(nodes, model.StashUnsupported) }

func dropTypes(nodes []*model.Node, drop func(string) bool) []*model.Node {
	out := nodes[:0:0]
	for _, n := range nodes {
		if !drop(n.Type) {
			out = append(out, n)
		}
	}
	return out
}

// render produces output for a subscription (no caching). Subscriptions
// serve nodes only: Clash clients get a YAML proxies list.
func (a *App) render(ctx context.Context, s *model.Sub, f generator.Format) ([]byte, error) {
	nodes, err := a.visibleNodes(ctx, s)
	if err != nil {
		return nil, err
	}
	if f == generator.FormatClash {
		f = generator.FormatNodes
	}
	switch f {
	case generator.FormatNodes:
		nodes = mihomoOnly(nodes)
	case generator.FormatStash:
		nodes = stashOnly(nodes)
	}
	return generator.For(f).Generate("", nodes)
}

// Preview renders a subscription for the admin UI. When content is given it
// is used instead of the stored template (live editor preview).
func (a *App) Preview(ctx context.Context, id int64, format generator.Format) ([]byte, error) {
	s, err := a.st.GetSub(ctx, nil, id)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	out, err := a.render(ctx, s, format)
	if err != nil {
		return nil, badRequest("render_error", "%v", err)
	}
	return out, nil
}

// Output is a rendered public subscription response.
type Output struct {
	Body        []byte
	ContentType string
	Filename    string
	Userinfo    string
	Sub         *model.Sub
	Format      generator.Format
	Interval    int
}

// lookupToken finds an enabled-or-not subscription by token using an
// in-memory index (sha256(token) -> sub) rebuilt on data changes, then
// confirms with a constant-time comparison.
func (a *App) lookupToken(ctx context.Context, token string) (*model.Sub, error) {
	ver := a.version.Load()
	a.cacheMu.RLock()
	ok := a.tokenMap != nil && a.tokenVer == ver
	var s *model.Sub
	if ok {
		s = a.tokenMap[tokenKey(token)]
	}
	a.cacheMu.RUnlock()
	if !ok {
		subs, err := a.st.ListSubs(ctx, nil)
		if err != nil {
			return nil, err
		}
		m := make(map[[32]byte]*model.Sub, len(subs))
		for _, x := range subs {
			m[tokenKey(x.Token)] = x
		}
		a.cacheMu.Lock()
		if a.version.Load() == ver {
			a.tokenMap, a.tokenVer = m, ver
		}
		a.cacheMu.Unlock()
		s = m[tokenKey(token)]
	}
	if s == nil || !security.TokenEqual(s.Token, token) {
		return nil, nil
	}
	return s, nil
}

// FormatRequest carries the request inputs used to pick an output format.
type FormatRequest struct {
	Target string
	Flag   string
	UA     string
}

// Serve renders /s/<token>. It returns ErrNotFound for unknown or disabled
// subscriptions so that their existence is not revealed. The format is
// chosen by generator.DetectFormat (?target= > ?flag= > User-Agent); an unknown target must be rejected by the
// caller beforehand.
func (a *App) Serve(ctx context.Context, token string, req FormatRequest) (*Output, error) {
	if len(token) < 16 || len(token) > 128 {
		return nil, ErrNotFound
	}
	s, err := a.lookupToken(ctx, token)
	if err != nil {
		return nil, err
	}
	if s == nil || !s.Enabled {
		return nil, ErrNotFound
	}
	// One link for every client: the format follows ?target=/?flag= when
	// given, otherwise the User-Agent.
	set := a.GetSettings()
	f, ok := generator.DetectFormat(req.Target, req.Flag, req.UA)
	if !ok {
		return nil, badRequest("invalid_target", "target 只能是 clash、nodes、stash 或 base64")
	}
	out := &Output{Sub: s, Format: f}
	g := generator.For(f)
	out.ContentType, out.Filename = g.ContentType(), s.Name+"."+g.Ext()
	out.Userinfo, out.Interval = userinfo(s), set.UpdateIntervalHours
	if s.Expired(time.Now()) {
		if f == generator.FormatBase64 {
			out.Body = []byte{}
		} else {
			out.Body = generator.ExpiredClash(s.Name)
			cg := generator.For(generator.FormatClash)
			out.ContentType, out.Filename = cg.ContentType(), s.Name+".yaml"
		}
		return out, nil
	}
	return a.cached(strconv.FormatInt(s.ID, 10)+"|"+string(f), out, func() ([]byte, error) { return a.render(ctx, s, f) })
}

// cached fills out.Body from the output cache or render.
func (a *App) cached(key string, out *Output, render func() ([]byte, error)) (*Output, error) {
	var err error
	ver := a.version.Load()
	a.cacheMu.RLock()
	body, hit := a.outCache[key]
	a.cacheMu.RUnlock()
	if !hit {
		// Collapse concurrent cache misses for the same output into one
		// render (prevents a stampede right after an invalidation).
		body, err = a.renderOnce(key+"@"+strconv.FormatUint(ver, 10), func() ([]byte, error) {
			b, err := render()
			if err != nil {
				return nil, err
			}
			a.cacheMu.Lock()
			if a.version.Load() == ver {
				a.outCache[key] = b
			}
			a.cacheMu.Unlock()
			return b, nil
		})
		if err != nil {
			return nil, err
		}
	}
	out.Body = body
	return out, nil
}

// userinfo builds the Subscription-Userinfo header ("" when no data).
func userinfo(s *model.Sub) string {
	if s.TrafficTotal <= 0 && s.TrafficUsed <= 0 && s.ExpireAt == nil {
		return ""
	}
	v := fmt.Sprintf("upload=0; download=%d; total=%d", s.TrafficUsed, s.TrafficTotal)
	if s.ExpireAt != nil {
		v += fmt.Sprintf("; expire=%d", s.ExpireAt.Unix())
	}
	return v
}

// ContentDisposition renders an RFC 5987 attachment header value.
func ContentDisposition(filename string) string {
	return "attachment; filename*=UTF-8''" + strings.ReplaceAll(url.PathEscape(filename), "'", "%27")
}

// RecordAccess queues an access log entry (never blocks the request).
func (a *App) RecordAccess(subID int64, ip, ua string) {
	if len(ua) > 512 {
		ua = ua[:512]
	}
	select {
	case a.logCh <- model.AccessLog{SubID: subID, IP: ip, UA: ua, CreatedAt: time.Now()}:
	default:
		a.log.Warn("access log queue full; dropping entry")
	}
}

type flight struct {
	done chan struct{}
	body []byte
	err  error
}

// renderOnce runs fn once per key among concurrent callers (singleflight).
func (a *App) renderOnce(key string, fn func() ([]byte, error)) ([]byte, error) {
	a.flightMu.Lock()
	if a.flights == nil {
		a.flights = map[string]*flight{}
	}
	if f, ok := a.flights[key]; ok {
		a.flightMu.Unlock()
		<-f.done
		return f.body, f.err
	}
	f := &flight{done: make(chan struct{})}
	a.flights[key] = f
	a.flightMu.Unlock()
	f.body, f.err = fn()
	close(f.done)
	a.flightMu.Lock()
	delete(a.flights, key)
	a.flightMu.Unlock()
	return f.body, f.err
}
