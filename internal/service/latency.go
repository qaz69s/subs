package service

import (
	"context"
	"errors"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"

	"github.com/metacubex/mihomo/adapter"
	mlog "github.com/metacubex/mihomo/log"

	"github.com/clash-sub/clash-sub/internal/generator"
	"github.com/clash-sub/clash-sub/internal/model"
	"github.com/clash-sub/clash-sub/internal/store"
)

func init() {
	// Mihomo's own logger writes to stdout; keep it quiet.
	mlog.SetLevel(mlog.SILENT)
}

// LatencyResult is the outcome of a latency test.
//
// Error codes: "timeout" (no answer within LATENCY_TIMEOUT_MS), "failed"
// (the proxy handshake or the HTTP request through it failed; Detail has
// the reason), "invalid" (Mihomo rejected the node config), "na" (no
// server of its own: overlay networks, wireguard peers syntax).
type LatencyResult struct {
	ID     int64  `json:"id"`
	MS     int64  `json:"ms"`
	Error  string `json:"error,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// TestNodes measures the real delay of each node the way Mihomo's
// url-test does: build the outbound with Mihomo's own adapter, open a
// connection to LATENCY_TEST_URL through it and time a HEAD request.
// UDP/QUIC protocols (hysteria, tuic, wireguard…) are tested too.
func (a *App) TestNodes(ctx context.Context, ids []int64) ([]LatencyResult, error) {
	if len(ids) == 0 || len(ids) > 500 {
		return nil, badRequest("invalid_ids", "一次可测试 1~500 个节点")
	}
	nodes, err := a.st.ListNodes(ctx, nil, store.NodeFilter{OnlyIDs: ids})
	if err != nil {
		return nil, err
	}
	adapter.UnifiedDelay.Store(a.cfg.UnifiedDelay)

	out := make([]LatencyResult, len(nodes))
	sem := make(chan struct{}, 32)
	var wg sync.WaitGroup
	for i, n := range nodes {
		out[i].ID = n.ID
		if Transport(n) == "none" {
			out[i].Error = "na"
			continue
		}
		if model.MihomoUnsupported(n.Type) {
			out[i].Error, out[i].Detail = "na", "测速基于 Mihomo 内核，不支持该协议，无法测试"
			continue
		}
		wg.Add(1)
		go func(i int, n *model.Node) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			ms, code, detail := a.urlTest(ctx, n)
			out[i].MS, out[i].Error, out[i].Detail = ms, code, detail
		}(i, n)
	}
	wg.Wait()
	return out, nil
}

func (a *App) urlTest(ctx context.Context, n *model.Node) (ms int64, code, detail string) {
	defer func() {
		if r := recover(); r != nil { // never let a broken node take the server down
			ms, code, detail = 0, "failed", "internal error"
			a.log.Error("latency test panic", "node", n.ID, "panic", r)
		}
	}()
	raw, err := generator.NodeYAML(n)
	if err != nil {
		return 0, "invalid", err.Error()
	}
	var mapping map[string]any
	if err := yaml.Unmarshal(raw, &mapping); err != nil {
		return 0, "invalid", err.Error()
	}
	p, err := adapter.ParseProxy(mapping)
	if err != nil {
		return 0, "invalid", trimErr(err)
	}
	defer func() { _ = p.Close() }()

	tctx, cancel := context.WithTimeout(ctx, a.cfg.LatencyTimeout)
	defer cancel()
	d, err := p.URLTest(tctx, a.cfg.LatencyURL, nil)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(tctx.Err(), context.DeadlineExceeded) || strings.Contains(err.Error(), "timeout") {
			return 0, "timeout", ""
		}
		return 0, "failed", trimErr(err)
	}
	if d == 0 {
		d = 1
	}
	return int64(d), "", ""
}

func trimErr(err error) string {
	s := err.Error()
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}
