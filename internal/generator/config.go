package generator

import (
	"strings"
	"unicode/utf8"
)

// Hosted config formats.
const (
	CfgMihomo = "mihomo"
	CfgDae    = "dae"
	CfgText   = "text"
)

// IsConfigFormat reports whether f is a known hosted config format.
func IsConfigFormat(f string) bool { return f == CfgMihomo || f == CfgDae || f == CfgText }

// NodesOnlyTemplate renders just the proxies list.
const NodesOnlyTemplate = "proxies: []\n"

// ConfigExt returns the download extension and content type for a format.
func ConfigExt(format string) (ext, contentType string) {
	switch format {
	case CfgDae:
		return "dae", "text/plain; charset=utf-8"
	case CfgText:
		return "txt", "text/plain; charset=utf-8"
	}
	return "yaml", "text/yaml; charset=utf-8"
}

// ValidateConfig validates hosted config content of the given format.
func ValidateConfig(format, content string) Validation {
	if format == "" || format == CfgMihomo {
		v := ValidateTemplate(content)
		kept := v.Issues[:0]
		for _, is := range v.Issues {
			if !strings.Contains(is.Message, "proxies 会被订阅节点替换") && !strings.HasPrefix(is.Message, "节点模式") {
				kept = append(kept, is)
			}
		}
		v.Issues = kept
		return v
	}
	v := Validation{Valid: true, Issues: []Issue{}}
	switch {
	case !IsConfigFormat(format):
		v.Issues = append(v.Issues, Issue{Severity: "error", Message: "未知的配置格式"})
	case len(content) > MaxTemplateSize:
		v.Issues = append(v.Issues, Issue{Severity: "error", Message: "配置过大（上限 256 KB）"})
	case strings.TrimSpace(content) == "":
		v.Issues = append(v.Issues, Issue{Line: 1, Severity: "error", Message: "配置为空"})
	case !utf8.ValidString(content):
		v.Issues = append(v.Issues, Issue{Severity: "error", Message: "配置必须是 UTF-8 文本"})
	}
	if len(v.Issues) > 0 {
		v.Valid = false
		return v
	}
	return v
}
