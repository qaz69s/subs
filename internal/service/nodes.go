package service

import (
	"context"
	"errors"
	"strings"

	"github.com/clash-sub/clash-sub/internal/generator"
	"github.com/clash-sub/clash-sub/internal/model"
	"github.com/clash-sub/clash-sub/internal/parser"
	"github.com/clash-sub/clash-sub/internal/store"
)

// MaxImportBytes bounds a pasted import.
const MaxImportBytes = 2 << 20

// MaxNodes bounds the total number of nodes.
const MaxNodes = 10000

// ListNodes returns filtered nodes.
func (a *App) ListNodes(ctx context.Context, f store.NodeFilter) ([]*model.Node, error) {
	if len(f.Q) > 200 || len(f.Group) > 64 {
		return nil, badRequest("invalid_query", "查询条件过长")
	}
	return a.st.ListNodes(ctx, nil, f)
}

// NodeTags returns distinct tags with counts.
func (a *App) NodeTags(ctx context.Context) (map[string]int, error) { return a.st.AllTags(ctx) }

// ImportResult is returned by ImportText.
type ImportResult struct {
	OK     []ImportedNode     `json:"ok"`
	Failed []parser.LineError `json:"failed"`
}

// ImportedNode summarises a created node.
type ImportedNode struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
}

// ImportText parses share links line by line (or a Clash/Mihomo YAML proxy
// list) and inserts the valid ones.
func (a *App) ImportText(ctx context.Context, text string, tags []string) (*ImportResult, error) {
	if len(text) > MaxImportBytes {
		return nil, badRequest("too_large", "导入内容过大（上限 2 MB）")
	}
	extra, err := normTags(tags)
	if err != nil {
		return nil, err
	}
	res := parser.ParseImport(text)
	out := &ImportResult{OK: []ImportedNode{}, Failed: res.Failed}
	if out.Failed == nil {
		out.Failed = []parser.LineError{}
	}
	if len(res.Nodes) == 0 {
		return out, nil
	}
	tx, err := a.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	taken, err := a.st.NodeNames(ctx, tx)
	if err != nil {
		return nil, err
	}
	if len(taken)+len(res.Nodes) > MaxNodes {
		return nil, badRequest("too_many_nodes", "节点总数不能超过 %d", MaxNodes)
	}
	sort, err := a.st.MaxNodeSort(ctx, tx)
	if err != nil {
		return nil, err
	}
	for _, n := range res.Nodes {
		prepareImported(n, extra)
		n.Name = uniqueName(n.Name, taken, 0)
		sort += 10
		n.Sort = sort
		if err := a.st.InsertNode(ctx, tx, n); err != nil {
			return nil, err
		}
		taken[n.Name] = n.ID
		out.OK = append(out.OK, ImportedNode{ID: n.ID, Name: n.Name, Type: n.Type})
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	a.Bump()
	a.log.Info("nodes imported", "ok", len(out.OK), "failed", len(out.Failed))
	return out, nil
}

// prepareImported adds the auto-detected region tag and extra tags.
func prepareImported(n *model.Node, extra []string) {
	tags := append([]string{}, extra...)
	if r := parser.DetectRegion(n.Name); r != "" {
		tags = append(tags, r)
	}
	n.Tags, _ = normTags(append(n.Tags, tags...))
	if n.Tags == nil {
		n.Tags = []string{}
	}
	n.Enabled = true
}

// NodeInput creates or patches a node. For create, either Link, YAML or
// Type/Server/Port/Params must be given. Nil fields are left unchanged.
// YAML is one Mihomo proxy mapping (name/type/server/port and every other
// field); it replaces the node's structural fields wholesale.
type NodeInput struct {
	Link    *string        `json:"link"`
	YAML    *string        `json:"yaml"`
	Name    *string        `json:"name"`
	Type    *string        `json:"type"`
	Server  *string        `json:"server"`
	Port    *int           `json:"port"`
	Params  map[string]any `json:"params"`
	Tags    *[]string      `json:"tags"`
	Enabled *bool          `json:"enabled"`
	Sort    *int64         `json:"sort"`
}

// CreateNode creates one node.
func (a *App) CreateNode(ctx context.Context, in NodeInput) (*model.Node, error) {
	var n *model.Node
	if in.Link != nil && strings.TrimSpace(*in.Link) != "" {
		var err error
		n, err = parser.ParseLink(*in.Link)
		if err != nil {
			return nil, badRequest("parse_error", "链接解析失败：%v", err)
		}
		prepareImported(n, nil)
	} else if in.YAML != nil && strings.TrimSpace(*in.YAML) != "" {
		var err error
		n, err = nodeFromYAML(*in.YAML)
		if err != nil {
			return nil, err
		}
		prepareImported(n, nil)
	} else {
		if in.Type == nil || (!model.Serverless(*in.Type) && (in.Server == nil || in.Port == nil)) {
			return nil, badRequest("missing_fields", "请提供分享链接，或填写类型、服务器和端口")
		}
		n = &model.Node{Enabled: true, Tags: []string{}, Params: map[string]any{}}
	}
	if err := applyNodeInput(n, in, true); err != nil {
		return nil, err
	}
	tx, err := a.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	taken, err := a.st.NodeNames(ctx, tx)
	if err != nil {
		return nil, err
	}
	if len(taken) >= MaxNodes {
		return nil, badRequest("too_many_nodes", "节点总数不能超过 %d", MaxNodes)
	}
	n.Name = uniqueName(n.Name, taken, 0)
	if in.Sort == nil {
		s, err := a.st.MaxNodeSort(ctx, tx)
		if err != nil {
			return nil, err
		}
		n.Sort = s + 10
	}
	if err := a.st.InsertNode(ctx, tx, n); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	a.Bump()
	return n, nil
}

// applyNodeInput copies non-nil fields and validates the result.
func applyNodeInput(n *model.Node, in NodeInput, creating bool) error {
	structural := in.YAML != nil && strings.TrimSpace(*in.YAML) != ""
	if in.Name != nil {
		n.Name = *in.Name
	}
	if in.Type != nil {
		n.Type = strings.TrimSpace(*in.Type)
		structural = true
	}
	if in.Server != nil {
		n.Server = strings.TrimSpace(*in.Server)
		structural = true
	}
	if in.Port != nil {
		n.Port = *in.Port
		structural = true
	}
	if in.Params != nil {
		if jsonSize(in.Params) > MaxParamsBytes {
			return badRequest("params_too_large", "节点参数过大（上限 64 KB）")
		}
		p := parser.NormalizeMap(in.Params)
		for _, k := range []string{"name", "type", "server", "port"} {
			delete(p, k)
		}
		n.Params = p
		structural = true
	}
	if in.Tags != nil {
		t, err := normTags(*in.Tags)
		if err != nil {
			return err
		}
		n.Tags = t
	}
	if in.Enabled != nil {
		n.Enabled = *in.Enabled
	}
	if in.Sort != nil {
		n.Sort = *in.Sort
	}
	if err := parser.Validate(n); err != nil {
		var pe *parser.Error
		if errors.As(err, &pe) {
			return badRequest(pe.Code, "%s", pe.Reason)
		}
		return badRequest("invalid_node", "%v", err)
	}
	if structural || creating && n.Raw == "" {
		// Keep raw in sync with the structured fields; YAML-only types
		// have no link, so a stale one is dropped.
		if l, err := parser.Encode(n); err == nil {
			n.Raw = l
		} else {
			n.Raw = ""
		}
	}
	return nil
}

// UpdateNode patches a node.
func (a *App) UpdateNode(ctx context.Context, id int64, in NodeInput) (*model.Node, error) {
	tx, err := a.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	n, err := a.st.GetNode(ctx, tx, id)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	if in.Link != nil && strings.TrimSpace(*in.Link) != "" {
		pn, err := parser.ParseLink(*in.Link)
		if err != nil {
			return nil, badRequest("parse_error", "链接解析失败：%v", err)
		}
		n.Type, n.Server, n.Port, n.Params, n.Raw = pn.Type, pn.Server, pn.Port, pn.Params, pn.Raw
	} else if in.YAML != nil && strings.TrimSpace(*in.YAML) != "" {
		pn, err := nodeFromYAML(*in.YAML)
		if err != nil {
			return nil, err
		}
		n.Type, n.Server, n.Port, n.Params, n.Raw = pn.Type, pn.Server, pn.Port, pn.Params, ""
		if in.Name == nil {
			n.Name = pn.Name
		}
	}
	if err := applyNodeInput(n, in, false); err != nil {
		return nil, err
	}
	taken, err := a.st.NodeNames(ctx, tx)
	if err != nil {
		return nil, err
	}
	n.Name = uniqueName(n.Name, taken, n.ID)
	if err := a.st.UpdateNode(ctx, tx, n); err != nil {
		return nil, mapStoreErr(err)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	a.Bump()
	return n, nil
}

// NodeYAML renders a stored node as a standalone Mihomo proxy mapping.
func (a *App) NodeYAML(ctx context.Context, id int64) (string, error) {
	n, err := a.st.GetNode(ctx, a.st.DB, id)
	if err != nil {
		return "", mapStoreErr(err)
	}
	b, err := generator.NodeYAML(n)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// TypeInfo describes one supported node type.
type TypeInfo struct {
	Type       string   `json:"type"`
	Schemes    []string `json:"schemes"`
	Base64     bool     `json:"base64"`
	Serverless bool     `json:"serverless"`
}

// NodeTypes lists every supported node type.
func NodeTypes() []TypeInfo {
	out := make([]TypeInfo, 0, len(model.SupportedTypes))
	for _, t := range model.SupportedTypes {
		sc := parser.LinkSchemes[t]
		if sc == nil {
			sc = []string{}
		}
		out = append(out, TypeInfo{Type: t, Schemes: sc, Base64: parser.InBase64(t), Serverless: model.Serverless(t)})
	}
	return out
}

// DeleteNode removes one node.
func (a *App) DeleteNode(ctx context.Context, id int64) error {
	c, err := a.st.DeleteNodes(ctx, a.st.DB, []int64{id})
	if err != nil {
		return err
	}
	if c == 0 {
		return ErrNotFound
	}
	a.Bump()
	return nil
}

// BatchNodes applies enable|disable|delete to many nodes.
func (a *App) BatchNodes(ctx context.Context, ids []int64, action string) (int64, error) {
	if len(ids) == 0 {
		return 0, badRequest("empty_ids", "请至少选择一个节点")
	}
	if len(ids) > MaxNodes {
		return 0, badRequest("too_many_ids", "一次最多操作 %d 个节点", MaxNodes)
	}
	var (
		c   int64
		err error
	)
	switch action {
	case "enable":
		c, err = a.st.SetNodesEnabled(ctx, a.st.DB, ids, true)
	case "disable":
		c, err = a.st.SetNodesEnabled(ctx, a.st.DB, ids, false)
	case "delete":
		c, err = a.st.DeleteNodes(ctx, a.st.DB, ids)
	default:
		return 0, badRequest("invalid_action", "action 只能是 enable、disable 或 delete")
	}
	if err != nil {
		return 0, err
	}
	a.Bump()
	return c, nil
}

// ReorderNodes sets the order of the given ids (other nodes keep theirs).
func (a *App) ReorderNodes(ctx context.Context, ids []int64) error {
	if len(ids) == 0 || len(ids) > MaxNodes {
		return badRequest("invalid_ids", "节点列表无效")
	}
	tx, err := a.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := a.st.ReorderNodes(ctx, tx, ids); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	a.Bump()
	return nil
}

// MaxParamsBytes bounds a node's params (JSON). OpenVPN nodes embed
// certificates, hence the generous limit.
const MaxParamsBytes = 64 << 10

// nodeFromYAML parses the per-node YAML editor content.
func nodeFromYAML(text string) (*model.Node, error) {
	n, err := parser.ParseNodeYAML(text)
	if err != nil {
		var pe *parser.Error
		if errors.As(err, &pe) {
			return nil, badRequest(pe.Code, "%s", pe.Reason)
		}
		return nil, badRequest("bad_yaml", "%v", err)
	}
	if jsonSize(n.Params) > MaxParamsBytes {
		return nil, badRequest("params_too_large", "节点参数过大（上限 64 KB）")
	}
	return n, nil
}

// Transport classifies how a node reaches its server: "tcp", "udp" (QUIC
// and other datagram protocols, not TCP-testable) or "none" (no single
// server:port to test).
func Transport(n *model.Node) string {
	if n.Server == "" || n.Port == 0 {
		return "none"
	}
	p := n.Params
	s := func(k string) string { v, _ := p[k].(string); return strings.ToLower(v) }
	b := func(k string) bool { v, _ := p[k].(bool); return v }
	switch n.Type {
	case model.TypeHysteria, model.TypeHysteria2, model.TypeTUIC, model.TypeWireGuard, model.TypeShadowQUIC, model.TypeJuicity, model.TypeTsubasa, model.TypeTidal:
		return "udp"
	case model.TypeMasque:
		if s("network") == "h2" {
			return "tcp"
		}
		return "udp"
	case model.TypeMieru:
		if s("transport") == "udp" {
			return "udp"
		}
	case model.TypeOpenVPN:
		if s("proto") != "tcp" && s("proto") != "tcp-client" {
			return "udp"
		}
	case model.TypeTrustTunnel:
		if b("quic") {
			return "udp"
		}
	}
	return "tcp"
}
