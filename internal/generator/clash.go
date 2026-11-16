// Package generator renders subscription output (Mihomo YAML, base64 share
// link lists) from a template plus structured nodes.
// YAML is produced exclusively through gopkg.in/yaml.v3 node trees; no
// string concatenation is used to build YAML.
package generator

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"

	"github.com/clash-sub/clash-sub/internal/model"
	"github.com/clash-sub/clash-sub/internal/parser"
)

// Builtin proxy names that Mihomo provides; usable in groups and rules.
var builtinTargets = map[string]bool{"DIRECT": true, "REJECT": true, "REJECT-DROP": true, "PASS": true, "COMPATIBLE": true, "GLOBAL": true}

var placeholderRe = regexp.MustCompile(`^\{\{\s*([A-Za-z]+)(?::(.*?))?\s*\}\}$`)

// regexCache memoises compiled FILTER expressions.
var regexCache sync.Map

func compileFilter(expr string) (*regexp.Regexp, error) {
	if v, ok := regexCache.Load(expr); ok {
		return v.(*regexp.Regexp), nil
	}
	if len(expr) > 512 {
		return nil, errors.New("正则表达式过长")
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return nil, err
	}
	regexCache.Store(expr, re)
	return re, nil
}

// placeholder is a parsed {{...}} proxy-group entry.
type placeholder struct {
	kind    string // ALL, REGION, FILTER
	regions []string
	re      *regexp.Regexp
}

// parsePlaceholder returns (nil, nil) for plain strings.
func parsePlaceholder(s string) (*placeholder, error) {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "{{") {
		return nil, nil
	}
	m := placeholderRe.FindStringSubmatch(s)
	if m == nil {
		return nil, fmt.Errorf("占位符格式错误：%s", s)
	}
	kind, arg := strings.ToUpper(m[1]), m[2]
	switch kind {
	case "ALL":
		if arg != "" {
			return nil, fmt.Errorf("{{ALL}} 不接受参数")
		}
		return &placeholder{kind: kind}, nil
	case "REGION":
		var regs []string
		for _, r := range strings.FieldsFunc(arg, func(r rune) bool { return r == ',' || r == '|' }) {
			if r = strings.TrimSpace(r); r != "" {
				regs = append(regs, strings.ToUpper(r))
			}
		}
		if len(regs) == 0 {
			return nil, fmt.Errorf("{{REGION:XX}} 缺少地区代码")
		}
		return &placeholder{kind: kind, regions: regs}, nil
	case "FILTER":
		if arg == "" {
			return nil, fmt.Errorf("{{FILTER:regex}} 缺少正则表达式")
		}
		re, err := compileFilter(arg)
		if err != nil {
			return nil, fmt.Errorf("FILTER 正则表达式无效：%w", err)
		}
		return &placeholder{kind: kind, re: re}, nil
	}
	return nil, fmt.Errorf("未知的占位符：{{%s}}（支持 ALL、REGION:XX、FILTER:regex）", m[1])
}

func (p *placeholder) match(n *model.Node, name string) bool {
	switch p.kind {
	case "ALL":
		return true
	case "REGION":
		for _, r := range p.regions {
			for _, t := range n.Tags {
				if strings.EqualFold(t, r) {
					return true
				}
			}
			if parser.RegionMatches(r, n.Name) {
				return true
			}
		}
		return false
	case "FILTER":
		return p.re.MatchString(name)
	}
	return false
}

// Clash renders a Mihomo config from template content and visible nodes.
func Clash(tpl string, nodes []*model.Node) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(tpl), &doc); err != nil {
		return nil, fmt.Errorf("模板 YAML 无效：%w", err)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("模板顶层必须是 YAML 映射")
	}
	root := doc.Content[0]

	groupsNode := mapGet(root, "proxy-groups")
	groupNames := map[string]bool{}
	if groupsNode != nil && groupsNode.Kind == yaml.SequenceNode {
		for _, g := range groupsNode.Content {
			if nm := mapGet(g, "name"); nm != nil {
				groupNames[nm.Value] = true
			}
		}
	}

	// Output names: avoid collisions with group names and builtins.
	names := make([]string, len(nodes))
	used := map[string]bool{}
	for i, n := range nodes {
		nm := n.Name
		for groupNames[nm] || builtinTargets[nm] || used[nm] {
			nm += " ·"
		}
		used[nm] = true
		names[i] = nm
	}

	proxies := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	proxies.Content = make([]*yaml.Node, 0, len(nodes))
	for i, n := range nodes {
		proxies.Content = append(proxies.Content, proxyNode(withWSSNI(n), names[i]))
	}
	if len(nodes) == 0 {
		proxies.Style = yaml.FlowStyle
	}

	if groupsNode != nil && groupsNode.Kind == yaml.SequenceNode {
		if err := expandGroups(root, groupsNode, nodes, names); err != nil {
			return nil, err
		}
	}

	// Replace any template `proxies` with the generated list, placed right
	// before proxy-groups (or at the end).
	mapDelete(root, "proxies")
	key := strNode("proxies")
	pos := len(root.Content)
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == "proxy-groups" {
			pos = i
			break
		}
	}
	root.Content = append(root.Content[:pos], append([]*yaml.Node{key, proxies}, root.Content[pos:]...)...)

	var buf bytes.Buffer
	buf.Grow(256 + len(nodes)*256)
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func expandGroups(root, groups *yaml.Node, nodes []*model.Node, names []string) error {
	type gi struct {
		node  *yaml.Node
		name  string
		empty bool
	}
	var list []*gi
	for _, g := range groups.Content {
		if g.Kind != yaml.MappingNode {
			return fmt.Errorf("第 %d 行：proxy-groups 的每一项必须是映射", g.Line)
		}
		nm := mapGet(g, "name")
		if nm == nil || nm.Value == "" {
			return fmt.Errorf("第 %d 行：代理组缺少 name", g.Line)
		}
		item := &gi{node: g, name: nm.Value}
		list = append(list, item)
		pr := mapGet(g, "proxies")
		if pr != nil && pr.Kind == yaml.SequenceNode {
			out := make([]*yaml.Node, 0, len(pr.Content))
			seen := map[string]bool{}
			for _, it := range pr.Content {
				if it.Kind != yaml.ScalarNode {
					return fmt.Errorf("第 %d 行：proxies 列表项必须是字符串", it.Line)
				}
				ph, err := parsePlaceholder(it.Value)
				if err != nil {
					return fmt.Errorf("第 %d 行：%w", it.Line, err)
				}
				if ph == nil {
					if !seen[it.Value] {
						seen[it.Value] = true
						out = append(out, it)
					}
					continue
				}
				for i, n := range nodes {
					if !seen[names[i]] && ph.match(n, names[i]) {
						seen[names[i]] = true
						out = append(out, strNode(names[i]))
					}
				}
			}
			pr.Content = out
			pr.Style = 0
		}
		hasSource := mapGet(g, "use") != nil || isTrue(mapGet(g, "include-all")) || isTrue(mapGet(g, "include-all-proxies")) || isTrue(mapGet(g, "include-all-providers"))
		item.empty = !hasSource && (pr == nil || len(pr.Content) == 0)
	}

	ruleRefs := ruleTargets(root)
	// Iteratively prune empty groups that no rule references; groups that
	// rules reference fall back to DIRECT so the config stays valid.
	for changed := true; changed; {
		changed = false
		removed := map[string]bool{}
		kept := list[:0]
		for _, g := range list {
			if g.empty {
				if ruleRefs[g.name] {
					setProxies(g.node, []*yaml.Node{strNode("DIRECT")})
					g.empty = false
				} else {
					removed[g.name] = true
					changed = true
					continue
				}
			}
			kept = append(kept, g)
		}
		list = kept
		if len(removed) == 0 {
			break
		}
		for _, g := range list {
			pr := mapGet(g.node, "proxies")
			if pr == nil {
				continue
			}
			out := pr.Content[:0]
			for _, it := range pr.Content {
				if !removed[it.Value] {
					out = append(out, it)
				}
			}
			pr.Content = out
			hasSource := mapGet(g.node, "use") != nil || isTrue(mapGet(g.node, "include-all"))
			if len(out) == 0 && !hasSource {
				g.empty = true
			}
		}
	}
	groups.Content = groups.Content[:0]
	for _, g := range list {
		groups.Content = append(groups.Content, g.node)
	}
	return nil
}

func setProxies(g *yaml.Node, items []*yaml.Node) {
	pr := mapGet(g, "proxies")
	if pr == nil {
		pr = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		g.Content = append(g.Content, strNode("proxies"), pr)
	}
	pr.Content = items
}

// ruleTargets collects every comma-separated field of every rule; a group
// whose name appears is considered referenced (conservative).
func ruleTargets(root *yaml.Node) map[string]bool {
	out := map[string]bool{}
	rules := mapGet(root, "rules")
	if rules == nil || rules.Kind != yaml.SequenceNode {
		return out
	}
	for _, r := range rules.Content {
		for _, f := range strings.Split(r.Value, ",") {
			out[strings.TrimSpace(strings.Trim(strings.TrimSpace(f), "()"))] = true
		}
	}
	return out
}

func isTrue(n *yaml.Node) bool { return n != nil && n.Kind == yaml.ScalarNode && n.Value == "true" }

func mapGet(m *yaml.Node, key string) *yaml.Node {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

func mapDelete(m *yaml.Node, key string) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content = append(m.Content[:i], m.Content[i+2:]...)
			return
		}
	}
}

func strNode(s string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s}
}

// keyOrder gives Mihomo-conventional ordering for common proxy fields.
var keyOrder = map[string]int{}

func init() {
	for i, k := range []string{
		"uuid", "username", "password", "token", "alterId", "cipher", "udp", "tls", "servername", "sni", "flow",
		"network", "ws-opts", "grpc-opts", "h2-opts", "http-opts", "xhttp-opts", "reality-opts",
		"client-fingerprint", "alpn", "skip-cert-verify", "plugin", "plugin-opts",
		"obfs", "obfs-password", "ports", "up", "down", "fingerprint",
		"congestion-controller", "udp-relay-mode", "disable-sni", "reduce-rtt",
		"psk", "version", "key", "auth-str", "auth", "protocol", "protocol-param", "obfs-param",
		"private-key", "public-key", "pre-shared-key", "ip", "ipv6", "allowed-ips", "reserved", "mtu",
		"port-range", "transport", "multiplexing", "handshake-mode",
	} {
		keyOrder[k] = i + 1
	}
}

// withWSSNI returns n, or a copy with servername taken from the ws Host
// header for vmess/vless over wss that lacks one. Stored nodes are untouched.
func withWSSNI(n *model.Node) *model.Node {
	s := parser.WSHostSNI(n.Type, n.Params)
	if s == "" {
		return n
	}
	c := *n
	c.Params = make(map[string]any, len(n.Params)+1)
	for k, v := range n.Params {
		c.Params[k] = v
	}
	c.Params["servername"] = s
	return &c
}

func proxyNode(n *model.Node, name string) *yaml.Node {
	m := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	m.Content = make([]*yaml.Node, 0, 8+2*len(n.Params))
	m.Content = append(m.Content,
		strNode("name"), strNode(name),
		strNode("type"), strNode(n.Type),
	)
	// Serverless types (tailscale/zerotier/easytier), wireguard in peers
	// syntax and mieru with port-range carry no top-level server/port.
	if n.Server != "" {
		m.Content = append(m.Content, strNode("server"), strNode(n.Server))
	}
	if n.Port > 0 {
		m.Content = append(m.Content, strNode("port"), &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(n.Port)})
	}
	keys := make([]string, 0, len(n.Params))
	for k := range n.Params {
		switch k {
		case "name", "type", "server", "port":
			continue
		}
		keys = append(keys, k)
	}
	sortKeys(keys)
	for _, k := range keys {
		m.Content = append(m.Content, strNode(k), valueNode(n.Params[k]))
	}
	return m
}

func sortKeys(keys []string) {
	sort.Slice(keys, func(i, j int) bool {
		oi, oj := keyOrder[keys[i]], keyOrder[keys[j]]
		if oi == 0 {
			oi = 1 << 20
		}
		if oj == 0 {
			oj = 1 << 20
		}
		if oi != oj {
			return oi < oj
		}
		return keys[i] < keys[j]
	})
}

func valueNode(v any) *yaml.Node {
	switch t := v.(type) {
	case nil:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}
	case string:
		return strNode(t)
	case bool:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(t)}
	case int:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(t)}
	case int64:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.FormatInt(t, 10)}
	case float64:
		if t == float64(int64(t)) {
			return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.FormatInt(int64(t), 10)}
		}
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!float", Value: strconv.FormatFloat(t, 'g', -1, 64)}
	case []any:
		s := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for _, x := range t {
			s.Content = append(s.Content, valueNode(x))
		}
		if len(t) == 0 {
			s.Style = yaml.FlowStyle
		}
		return s
	case []string:
		s := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for _, x := range t {
			s.Content = append(s.Content, strNode(x))
		}
		return s
	case map[string]any:
		m := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			m.Content = append(m.Content, strNode(k), valueNode(t[k]))
		}
		if len(t) == 0 {
			m.Style = yaml.FlowStyle
		}
		return m
	}
	return strNode(fmt.Sprint(v))
}

// ExpiredClash returns a minimal valid config telling the user that the
// subscription has expired. Traffic goes DIRECT (no proxy nodes are leaked).
func ExpiredClash(subName string) []byte {
	notice := "⚠️ 订阅已过期 / Subscription expired"
	root := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	group := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
		strNode("name"), strNode(notice),
		strNode("type"), strNode("select"),
		strNode("proxies"), {Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{strNode("DIRECT")}},
	}}
	root.Content = []*yaml.Node{
		strNode("mixed-port"), {Kind: yaml.ScalarNode, Tag: "!!int", Value: "7890"},
		strNode("mode"), strNode("rule"),
		strNode("log-level"), strNode("warning"),
		strNode("proxies"), {Kind: yaml.SequenceNode, Tag: "!!seq", Style: yaml.FlowStyle},
		strNode("proxy-groups"), {Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{group}},
		strNode("rules"), {Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{strNode("MATCH," + notice)}},
	}
	doc := &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{root}, HeadComment: "subscription: " + strings.ReplaceAll(subName, "\n", " ")}
	b, _ := yaml.Marshal(doc)
	return b
}

// NodeYAML renders one node as a standalone Mihomo proxy mapping (used by
// the per-node YAML editor).
func NodeYAML(n *model.Node) ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(proxyNode(n, n.Name)); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
