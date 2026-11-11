package generator

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// MaxTemplateSize bounds template content.
const MaxTemplateSize = 256 * 1024

// Issue is a template validation finding.
type Issue struct {
	Line     int    `json:"line"`
	Message  string `json:"message"`
	Severity string `json:"severity"` // error | warning
}

// Validation is the result of ValidateTemplate.
type Validation struct {
	Valid  bool    `json:"valid"`
	Issues []Issue `json:"issues"`
}

var yamlLineRe = regexp.MustCompile(`line (\d+)`)

var groupTypes = map[string]bool{"select": true, "url-test": true, "fallback": true, "load-balance": true, "relay": true}

// ValidateTemplate checks YAML syntax and template semantics. Errors carry
// 1-based line numbers so the editor can highlight them.
func ValidateTemplate(content string) (v Validation) {
	v = Validation{Issues: []Issue{}}
	add := func(line int, sev, format string, a ...any) {
		v.Issues = append(v.Issues, Issue{Line: line, Severity: sev, Message: fmt.Sprintf(format, a...)})
	}
	defer func() {
		v.Valid = true
		for _, is := range v.Issues {
			if is.Severity == "error" {
				v.Valid = false
			}
		}
	}()
	if len(content) > MaxTemplateSize {
		add(0, "error", "模板过大（上限 %d KB）", MaxTemplateSize/1024)
		return v
	}
	if strings.TrimSpace(content) == "" {
		add(1, "error", "模板为空")
		return v
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(content), &doc); err != nil {
		line := 0
		if m := yamlLineRe.FindStringSubmatch(err.Error()); m != nil {
			line, _ = strconv.Atoi(m[1])
		}
		msg := strings.TrimPrefix(err.Error(), "yaml: ")
		msg = yamlLineRe.ReplaceAllString(msg, "")
		msg = strings.TrimLeft(msg, ": ")
		add(line, "error", "YAML 语法错误：%s", msg)
		return v
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		add(1, "error", "模板顶层必须是 YAML 映射（key: value）")
		return v
	}
	root := doc.Content[0]
	seenKeys := map[string]int{}
	for i := 0; i+1 < len(root.Content); i += 2 {
		k := root.Content[i]
		if prev, ok := seenKeys[k.Value]; ok {
			add(k.Line, "error", "重复的顶层键 %q（首次出现在第 %d 行）", k.Value, prev)
		}
		seenKeys[k.Value] = k.Line
	}
	if p := mapKeyNode(root, "proxies"); p != nil {
		if len(root.Content) == 2 {
			add(p.Line, "info", "节点模式：只输出节点，没有分组和规则。适合给 proxy-providers 用；直接导入客户端时规则模式会全部直连")
		} else {
			add(p.Line, "warning", "模板中的 proxies 会被订阅节点替换，无需填写")
		}
	}
	groupNames := map[string]int{}
	groups := mapGet(root, "proxy-groups")
	if groups != nil {
		if groups.Kind != yaml.SequenceNode {
			add(groups.Line, "error", "proxy-groups 必须是列表")
			groups = nil
		}
	}
	if groups != nil {
		for _, g := range groups.Content {
			if g.Kind != yaml.MappingNode {
				add(g.Line, "error", "代理组必须是映射")
				continue
			}
			nm := mapGet(g, "name")
			if nm == nil || strings.TrimSpace(nm.Value) == "" {
				add(g.Line, "error", "代理组缺少 name")
				continue
			}
			if prev, ok := groupNames[nm.Value]; ok {
				add(nm.Line, "error", "代理组名称 %q 重复（首次出现在第 %d 行）", nm.Value, prev)
			}
			if builtinTargets[nm.Value] {
				add(nm.Line, "error", "代理组名称 %q 与内置策略冲突", nm.Value)
			}
			groupNames[nm.Value] = nm.Line
			t := mapGet(g, "type")
			if t == nil {
				add(g.Line, "error", "代理组 %q 缺少 type", nm.Value)
			} else if !groupTypes[t.Value] {
				add(t.Line, "error", "代理组 %q 的 type %q 无效（可选 select、url-test、fallback、load-balance、relay）", nm.Value, t.Value)
			}
		}
		for _, g := range groups.Content {
			nm := mapGet(g, "name")
			pr := mapGet(g, "proxies")
			if nm == nil || pr == nil {
				if nm != nil && pr == nil && mapGet(g, "use") == nil && !isTrue(mapGet(g, "include-all")) && !isTrue(mapGet(g, "include-all-proxies")) {
					add(g.Line, "warning", "代理组 %q 没有 proxies，将使用 DIRECT 或被移除", nm.Value)
				}
				continue
			}
			if pr.Kind != yaml.SequenceNode {
				add(pr.Line, "error", "代理组 %q 的 proxies 必须是列表", nm.Value)
				continue
			}
			for _, it := range pr.Content {
				if it.Kind != yaml.ScalarNode {
					add(it.Line, "error", "proxies 列表项必须是字符串")
					continue
				}
				ph, err := parsePlaceholder(it.Value)
				if err != nil {
					add(it.Line, "error", "%v", err)
					continue
				}
				if ph != nil {
					continue
				}
				if it.Value == nm.Value {
					add(it.Line, "error", "代理组 %q 不能引用自身", nm.Value)
				} else if _, ok := groupNames[it.Value]; !ok && !builtinTargets[it.Value] {
					add(it.Line, "warning", "引用了不存在的代理组或策略 %q", it.Value)
				}
			}
		}
	}
	if rules := mapGet(root, "rules"); rules != nil {
		if rules.Kind != yaml.SequenceNode {
			add(rules.Line, "error", "rules 必须是列表")
		} else {
			for _, r := range rules.Content {
				if r.Kind != yaml.ScalarNode {
					add(r.Line, "error", "规则必须是字符串")
					continue
				}
				fields := strings.Split(r.Value, ",")
				if len(fields) < 2 {
					add(r.Line, "error", "规则格式错误：%q", r.Value)
					continue
				}
				typ := strings.TrimSpace(fields[0])
				if typ == "AND" || typ == "OR" || typ == "NOT" || typ == "SUB-RULE" {
					continue
				}
				target := strings.TrimSpace(fields[len(fields)-1])
				if target == "no-resolve" || target == "src" {
					target = strings.TrimSpace(fields[len(fields)-2])
				}
				if typ == "MATCH" {
					target = strings.TrimSpace(fields[1])
				}
				if _, ok := groupNames[target]; !ok && !builtinTargets[target] {
					add(r.Line, "warning", "规则的目标 %q 不是已定义的代理组", target)
				}
			}
		}
	}
	// Dry-run generation with no nodes to catch anything else.
	if len(v.Issues) == 0 || !hasError(v.Issues) {
		if _, err := Clash(content, nil); err != nil {
			add(0, "error", "%v", err)
		}
	}
	return v
}

func hasError(is []Issue) bool {
	for _, i := range is {
		if i.Severity == "error" {
			return true
		}
	}
	return false
}

func mapKeyNode(m *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i]
		}
	}
	return nil
}
