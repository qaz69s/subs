package generator

import (
	"embed"
	"sort"
	"strings"
)

//go:embed builtin/*.yaml
var builtinFS embed.FS

// BuiltinTemplate is a default template seeded on first start.
type BuiltinTemplate struct {
	Key     string
	Name    string
	Content string
}

var builtinNames = map[string]string{
	"1-rule-lite.yaml": "精简分流",
	"2-global.yaml":    "全局代理",
	"3-cn-direct.yaml": "国内直连 + 国外代理",
}

// Builtins returns the default templates in display order. Templates are
// compiled into the binary (no disk reads at runtime).
func Builtins() []BuiltinTemplate {
	entries, _ := builtinFS.ReadDir("builtin")
	var out []BuiltinTemplate
	for _, e := range entries {
		b, err := builtinFS.ReadFile("builtin/" + e.Name())
		if err != nil {
			continue
		}
		out = append(out, BuiltinTemplate{Key: strings.TrimSuffix(e.Name(), ".yaml"), Name: builtinNames[e.Name()], Content: string(b)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}
