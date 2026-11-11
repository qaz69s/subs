package parser

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"

	"github.com/clash-sub/clash-sub/internal/model"
)

// ParseSubscription parses the body of a remote subscription. It accepts
// Clash/Mihomo YAML (a mapping with a `proxies` list), base64 encoded
// share-link lists and plain share-link lists.
func ParseSubscription(body []byte) (Result, string, error) {
	s := strings.TrimSpace(strings.TrimPrefix(string(body), "\ufeff"))
	if s == "" {
		return Result{}, "", fmt.Errorf("订阅内容为空")
	}
	if strings.Contains(s, "proxies:") {
		res, err := ParseClashYAML([]byte(s))
		if err == nil {
			return res, "clash", nil
		}
	}
	if !strings.Contains(s, "://") {
		if dec, err := decodeBase64(s); err == nil && strings.Contains(string(dec), "://") {
			return ParseText(string(dec)), "base64", nil
		}
	}
	if strings.Contains(s, "://") {
		return ParseText(s), "plain", nil
	}
	return Result{}, "", fmt.Errorf("无法识别的订阅格式（既不是 Clash YAML，也不是 base64 分享链接列表）")
}

// ParseClashYAML converts the `proxies` list of a Clash config into nodes.
// A bare YAML sequence of proxy mappings is accepted too. Every field is
// kept; unsupported proxy types are reported as failed entries with the
// line number of the entry.
func ParseClashYAML(b []byte) (Result, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return Result{}, fmt.Errorf("YAML 解析失败：%s", cleanYAMLErr(err))
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return Result{}, errors.New("YAML 内容为空")
	}
	root := doc.Content[0]
	var list *yaml.Node
	switch root.Kind {
	case yaml.SequenceNode:
		list = root
	case yaml.MappingNode:
		for i := 0; i+1 < len(root.Content); i += 2 {
			if root.Content[i].Value == "proxies" {
				list = root.Content[i+1]
			}
		}
		if list == nil {
			if isProxyMapping(root) {
				list = &yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{root}}
			} else {
				return Result{}, errors.New("YAML 中没有 proxies 列表")
			}
		}
	default:
		return Result{}, errors.New("YAML 顶层必须是映射或列表")
	}
	if list.Kind != yaml.SequenceNode {
		if list.Tag == "!!null" {
			return Result{}, nil
		}
		return Result{}, fmt.Errorf("第 %d 行：proxies 必须是列表", list.Line)
	}
	var res Result
	for _, pn := range list.Content {
		line := pn.Line
		if pn.Kind != yaml.MappingNode {
			res.Failed = append(res.Failed, LineError{Line: line, Code: "bad_yaml", Reason: "代理条目不是映射"})
			continue
		}
		var m map[string]any
		if err := pn.Decode(&m); err != nil {
			res.Failed = append(res.Failed, LineError{Line: line, Code: "bad_yaml", Reason: "代理条目无法解析：" + cleanYAMLErr(err)})
			continue
		}
		n, err := NodeFromClashMap(m)
		if err != nil {
			var pe *Error
			if !errors.As(err, &pe) {
				pe = &Error{Code: "invalid", Reason: err.Error()}
			}
			name, _ := m["name"].(string)
			res.Failed = append(res.Failed, LineError{Line: line, Code: pe.Code, Reason: pe.Reason, Text: truncate(name, 120)})
			continue
		}
		res.Nodes = append(res.Nodes, n)
	}
	return res, nil
}

func isProxyMapping(m *yaml.Node) bool {
	var hasType, hasName bool
	for i := 0; i+1 < len(m.Content); i += 2 {
		switch m.Content[i].Value {
		case "type":
			hasType = true
		case "name":
			hasName = true
		}
	}
	return hasType && hasName
}

func cleanYAMLErr(err error) string {
	return strings.TrimPrefix(err.Error(), "yaml: ")
}

// ParseNodeYAML parses exactly one Mihomo proxy mapping (as edited in the
// admin UI). A one-element list or a document with a one-element
// `proxies` list is accepted as well.
func ParseNodeYAML(text string) (*model.Node, error) {
	if len(text) > MaxNodeYAML {
		return nil, errf("too_large", "YAML 过大（上限 %d KB）", MaxNodeYAML>>10)
	}
	res, err := ParseClashYAML([]byte(text))
	if err != nil {
		return nil, errf("bad_yaml", "%s", err.Error())
	}
	if len(res.Failed) > 0 {
		f := res.Failed[0]
		return nil, errf(f.Code, "第 %d 行：%s", f.Line, f.Reason)
	}
	if len(res.Nodes) != 1 {
		return nil, errf("bad_yaml", "请只填写一个代理（当前 %d 个）", len(res.Nodes))
	}
	return res.Nodes[0], nil
}

// MaxNodeYAML bounds the YAML of a single node (OpenVPN certificates make
// these comparatively large).
const MaxNodeYAML = 64 << 10

// looksLikeYAML reports whether pasted import text is a Clash/Mihomo YAML
// proxy list rather than share links.
func looksLikeYAML(s string) bool {
	for _, line := range strings.Split(s, "\n") {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		return strings.HasPrefix(t, "proxies:") || strings.HasPrefix(t, "- ") || strings.HasPrefix(t, "-\t") ||
			strings.HasPrefix(t, "name:") || strings.HasPrefix(t, "type:") || strings.Contains(s, "\nproxies:")
	}
	return false
}

// ParseImport parses pasted import text: share links (one per line), a
// base64 encoded link list, or Clash/Mihomo YAML (`proxies:` document or a
// bare list of proxy mappings). Failures carry 1-based line numbers.
func ParseImport(text string) Result {
	s := strings.TrimPrefix(strings.ReplaceAll(text, "\r\n", "\n"), "\ufeff")
	if looksLikeYAML(s) {
		res, err := ParseClashYAML([]byte(s))
		if err != nil {
			return Result{Failed: []LineError{{Line: yamlErrLine(err), Code: "bad_yaml", Reason: err.Error()}}}
		}
		return res
	}
	t := strings.TrimSpace(s)
	if t != "" && !strings.Contains(t, "://") {
		if dec, err := decodeBase64(t); err == nil && strings.Contains(string(dec), "://") {
			return ParseText(string(dec))
		}
	}
	return ParseText(s)
}

var yamlLineRe = regexp.MustCompile(`line (\d+)`)

func yamlErrLine(err error) int {
	if m := yamlLineRe.FindStringSubmatch(err.Error()); m != nil {
		if i, e := strconv.Atoi(m[1]); e == nil {
			return i
		}
	}
	return 1
}

// NodeFromClashMap converts one Mihomo proxy mapping to a node.
func NodeFromClashMap(m map[string]any) (*model.Node, error) {
	m = NormalizeMap(m)
	typ, _ := m["type"].(string)
	if typ == "" {
		return nil, errf("missing_type", "缺少 type 字段")
	}
	if !model.IsSupportedType(typ) {
		n := &model.Node{Type: typ}
		return nil, Validate(n)
	}
	name := pstr(m, "name")
	server := pstr(m, "server")
	port, ok := anyToIntLoose(m["port"])
	if !ok {
		return nil, errf("bad_port", "端口无效")
	}
	p := map[string]any{}
	for k, v := range m {
		switch k {
		case "name", "type", "server", "port":
			continue
		}
		p[k] = v
	}
	n := &model.Node{Name: name, Type: typ, Server: server, Port: port, Params: p, Enabled: true, Tags: []string{}}
	if err := Validate(n); err != nil {
		return nil, err
	}
	return n, nil
}

func anyToIntLoose(v any) (int, bool) {
	switch t := v.(type) {
	case int:
		return t, true
	case int64:
		return int(t), true
	case uint64:
		return int(t), true
	}
	return anyToInt(v)
}

// NormalizeMap converts YAML/JSON decoded values into a canonical form:
// integral float64 become int, map[any]any become map[string]any.
func NormalizeMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = NormalizeValue(v)
	}
	return out
}

// NormalizeValue is the recursive helper of NormalizeMap.
func NormalizeValue(v any) any {
	switch t := v.(type) {
	case float64:
		if t == float64(int64(t)) && t < 1e15 && t > -1e15 {
			return int(t)
		}
		return t
	case int64:
		return int(t)
	case uint64:
		return int(t)
	case map[string]any:
		return NormalizeMap(t)
	case map[any]any:
		mm := make(map[string]any, len(t))
		for k, x := range t {
			mm[fmt.Sprint(k)] = NormalizeValue(x)
		}
		return mm
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = NormalizeValue(x)
		}
		return out
	}
	return v
}

// Region detection by node name. The code is added as a tag on import so
// that {{REGION:XX}} placeholders work without manual tagging.
var regionPatterns = []struct {
	Code string
	Re   *regexp.Regexp
}{
	{"HK", regexp.MustCompile(`(?i)香港|🇭🇰|(?:^|[^A-Za-z])HK(?:[^A-Za-z]|$)|hong\s*kong|HKG`)},
	{"TW", regexp.MustCompile(`(?i)台湾|臺灣|🇹🇼|(?:^|[^A-Za-z])TW(?:[^A-Za-z]|$)|taiwan|TPE`)},
	{"JP", regexp.MustCompile(`(?i)日本|东京|大阪|🇯🇵|(?:^|[^A-Za-z])JP(?:[^A-Za-z]|$)|japan|tokyo|osaka`)},
	{"SG", regexp.MustCompile(`(?i)新加坡|狮城|🇸🇬|(?:^|[^A-Za-z])SG(?:[^A-Za-z]|$)|singapore`)},
	{"US", regexp.MustCompile(`(?i)美国|洛杉矶|硅谷|纽约|🇺🇸|(?:^|[^A-Za-z])US(?:[^A-Za-z]|$)|(?:^|[^A-Za-z])USA(?:[^A-Za-z]|$)|united\s*states|america|los\s*angeles|san\s*jose|seattle`)},
	{"KR", regexp.MustCompile(`(?i)韩国|首尔|🇰🇷|(?:^|[^A-Za-z])KR(?:[^A-Za-z]|$)|korea|seoul`)},
	{"GB", regexp.MustCompile(`(?i)英国|伦敦|🇬🇧|(?:^|[^A-Za-z])UK(?:[^A-Za-z]|$)|(?:^|[^A-Za-z])GB(?:[^A-Za-z]|$)|united\s*kingdom|london`)},
	{"DE", regexp.MustCompile(`(?i)德国|法兰克福|🇩🇪|(?:^|[^A-Za-z])DE(?:[^A-Za-z]|$)|germany|frankfurt`)},
	{"FR", regexp.MustCompile(`(?i)法国|巴黎|🇫🇷|(?:^|[^A-Za-z])FR(?:[^A-Za-z]|$)|france|paris`)},
	{"NL", regexp.MustCompile(`(?i)荷兰|阿姆斯特丹|🇳🇱|(?:^|[^A-Za-z])NL(?:[^A-Za-z]|$)|netherlands|amsterdam`)},
	{"CA", regexp.MustCompile(`(?i)加拿大|🇨🇦|(?:^|[^A-Za-z])CA(?:[^A-Za-z]|$)|canada|toronto`)},
	{"AU", regexp.MustCompile(`(?i)澳大利亚|澳洲|悉尼|🇦🇺|(?:^|[^A-Za-z])AU(?:[^A-Za-z]|$)|australia|sydney`)},
	{"IN", regexp.MustCompile(`(?i)印度|🇮🇳|(?:^|[^A-Za-z])IN(?:[^A-Za-z]|$)|india|mumbai`)},
	{"RU", regexp.MustCompile(`(?i)俄罗斯|莫斯科|🇷🇺|(?:^|[^A-Za-z])RU(?:[^A-Za-z]|$)|russia|moscow`)},
	{"TR", regexp.MustCompile(`(?i)土耳其|🇹🇷|(?:^|[^A-Za-z])TR(?:[^A-Za-z]|$)|turkey|istanbul`)},
	// Added in 1.1.0: two-letter codes here are matched case-sensitively
	// (upper case only) so words like "my"/"it"/"id" do not mis-tag nodes.
	{"VN", regexp.MustCompile(`越南|河内|胡志明|🇻🇳|(?:^|[^A-Za-z])(?-i:VN)(?:[^A-Za-z]|$)|(?i:vietnam|hanoi)`)},
	{"TH", regexp.MustCompile(`泰国|曼谷|🇹🇭|(?:^|[^A-Za-z])(?-i:TH)(?:[^A-Za-z]|$)|(?i:thailand|bangkok)`)},
	{"MY", regexp.MustCompile(`马来西亚|马来|吉隆坡|🇲🇾|(?:^|[^A-Za-z])(?-i:MY)(?:[^A-Za-z]|$)|(?i:malaysia|kuala\s*lumpur)`)},
	{"PH", regexp.MustCompile(`菲律宾|马尼拉|🇵🇭|(?:^|[^A-Za-z])(?-i:PH)(?:[^A-Za-z]|$)|(?i:philippines|manila)`)},
	{"ID", regexp.MustCompile(`印尼|印度尼西亚|雅加达|🇮🇩|(?:^|[^A-Za-z])(?-i:ID)(?:[^A-Za-z]|$)|(?i:indonesia|jakarta)`)},
	{"IT", regexp.MustCompile(`意大利|米兰|🇮🇹|(?:^|[^A-Za-z])(?-i:IT)(?:[^A-Za-z]|$)|(?i:italy|milan)`)},
	{"ES", regexp.MustCompile(`西班牙|马德里|🇪🇸|(?:^|[^A-Za-z])(?-i:ES)(?:[^A-Za-z]|$)|(?i:spain|madrid)`)},
	{"CH", regexp.MustCompile(`瑞士|苏黎世|🇨🇭|(?:^|[^A-Za-z])(?-i:CH)(?:[^A-Za-z]|$)|(?i:switzerland|zurich)`)},
	{"SE", regexp.MustCompile(`瑞典|斯德哥尔摩|🇸🇪|(?:^|[^A-Za-z])(?-i:SE)(?:[^A-Za-z]|$)|(?i:sweden|stockholm)`)},
	{"BR", regexp.MustCompile(`巴西|圣保罗|🇧🇷|(?:^|[^A-Za-z])(?-i:BR)(?:[^A-Za-z]|$)|(?i:brazil|sao\s*paulo)`)},
	{"AR", regexp.MustCompile(`阿根廷|🇦🇷|(?:^|[^A-Za-z])(?-i:AR)(?:[^A-Za-z]|$)|(?i:argentina)`)},
	{"AE", regexp.MustCompile(`阿联酋|迪拜|🇦🇪|(?:^|[^A-Za-z])(?-i:AE)(?:[^A-Za-z]|$)|(?i:emirates|dubai)`)},
	{"IL", regexp.MustCompile(`以色列|🇮🇱|(?:^|[^A-Za-z])(?-i:IL)(?:[^A-Za-z]|$)|(?i:israel)`)},
	{"ZA", regexp.MustCompile(`南非|约翰内斯堡|🇿🇦|(?:^|[^A-Za-z])(?-i:ZA)(?:[^A-Za-z]|$)|(?i:south\s*africa|johannesburg)`)},
	{"MX", regexp.MustCompile(`墨西哥|🇲🇽|(?:^|[^A-Za-z])(?-i:MX)(?:[^A-Za-z]|$)|(?i:mexico)`)},
	{"NZ", regexp.MustCompile(`新西兰|奥克兰|🇳🇿|(?:^|[^A-Za-z])(?-i:NZ)(?:[^A-Za-z]|$)|(?i:new\s*zealand|auckland)`)},
	{"IE", regexp.MustCompile(`爱尔兰|都柏林|🇮🇪|(?:^|[^A-Za-z])(?-i:IE)(?:[^A-Za-z]|$)|(?i:ireland|dublin)`)},
	{"PL", regexp.MustCompile(`波兰|华沙|🇵🇱|(?:^|[^A-Za-z])(?-i:PL)(?:[^A-Za-z]|$)|(?i:poland|warsaw)`)},
	{"UA", regexp.MustCompile(`乌克兰|基辅|🇺🇦|(?:^|[^A-Za-z])(?-i:UA)(?:[^A-Za-z]|$)|(?i:ukraine|kyiv|kiev)`)},
}

// DetectRegion returns an ISO-like region code guessed from a node name.
func DetectRegion(name string) string {
	for _, rp := range regionPatterns {
		if rp.Re.MatchString(name) {
			return rp.Code
		}
	}
	return ""
}

// regionCache memoises name -> set of matching region codes.
var (
	regionMu    sync.RWMutex
	regionCache = map[string]map[string]bool{}
)

// RegionMatches reports whether a node name matches the built-in pattern for
// code (used as a fallback when nodes are not tagged). Results are cached
// per name because regex matching dominates generation time otherwise.
func RegionMatches(code, name string) bool {
	regionMu.RLock()
	set, ok := regionCache[name]
	regionMu.RUnlock()
	if !ok {
		set = map[string]bool{}
		for _, rp := range regionPatterns {
			if rp.Re.MatchString(name) {
				set[rp.Code] = true
			}
		}
		regionMu.Lock()
		if len(regionCache) > 20000 {
			regionCache = map[string]map[string]bool{}
		}
		regionCache[name] = set
		regionMu.Unlock()
	}
	return set[code]
}
