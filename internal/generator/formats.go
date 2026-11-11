package generator

import (
	"encoding/base64"
	"errors"
	"strings"

	"github.com/clash-sub/clash-sub/internal/model"
	"github.com/clash-sub/clash-sub/internal/parser"
)

// Format identifies an output format.
type Format string

// Output formats.
const (
	FormatClash  Format = "clash"
	FormatBase64 Format = "base64"
	FormatNodes  Format = "nodes" // Mihomo YAML with only proxies (for proxy-providers)
)

// ErrNotImplemented is returned by formats reserved for future work.
var ErrNotImplemented = errors.New("format not implemented")

// Generator renders one output format.
type Generator interface {
	Generate(tpl string, nodes []*model.Node) ([]byte, error)
	ContentType() string
	Ext() string
}

type clashGen struct{}

func (clashGen) Generate(tpl string, nodes []*model.Node) ([]byte, error) { return Clash(tpl, nodes) }
func (clashGen) ContentType() string                                      { return "text/yaml; charset=utf-8" }
func (clashGen) Ext() string                                              { return "yaml" }

type base64Gen struct{}

func (base64Gen) Generate(_ string, nodes []*model.Node) ([]byte, error) { return Base64(nodes), nil }
func (base64Gen) ContentType() string                                    { return "text/plain; charset=utf-8" }
func (base64Gen) Ext() string                                            { return "txt" }

type nodesGen struct{}

func (nodesGen) Generate(_ string, nodes []*model.Node) ([]byte, error) {
	return Clash(NodesOnlyTemplate, nodes)
}
func (nodesGen) ContentType() string { return "text/yaml; charset=utf-8" }
func (nodesGen) Ext() string         { return "yaml" }

// For returns the generator for a format.
func For(f Format) Generator {
	switch f {
	case FormatBase64:
		return base64Gen{}
	case FormatNodes:
		return nodesGen{}
	}
	return clashGen{}
}

// Base64 renders a base64 encoded newline separated share-link list.
// Types without a share-link format (YAML-only types and those whose link
// form is only this project's convention) and nodes that cannot be encoded
// are skipped.
func Base64(nodes []*model.Node) []byte {
	var sb strings.Builder
	for _, n := range nodes {
		if !parser.InBase64(n.Type) {
			continue
		}
		l, err := parser.Encode(n)
		if err != nil {
			continue
		}
		sb.WriteString(l)
		sb.WriteByte('\n')
	}
	src := []byte(sb.String())
	out := make([]byte, base64.StdEncoding.EncodedLen(len(src)))
	base64.StdEncoding.Encode(out, src)
	return out
}

// ParseTarget maps a ?target= value to a format. An empty target returns
// ("", true); an unknown one returns ("", false).
func ParseTarget(target string) (Format, bool) {
	switch strings.ToLower(strings.TrimSpace(target)) {
	case "":
		return "", true
	case "clash", "mihomo", "meta", "yaml":
		return FormatClash, true
	case "base64", "v2ray", "links":
		return FormatBase64, true
	case "nodes", "provider", "proxies":
		return FormatNodes, true
	}
	return "", false
}

// DetectFormat chooses the output format without a subscription default.
// Priority: ?target=, then ?flag=, then User-Agent. Unknown clients get
// Mihomo YAML.
func DetectFormat(target, flag, ua string) (Format, bool) {
	return SelectFormat(target, flag, "", ua)
}

// SelectFormat chooses the output format. Priority: ?target=, then ?flag=,
// then the subscription's default format (def; "" or "auto" = none), then
// User-Agent. Unknown clients get Mihomo YAML. ok is false only for an
// unknown ?target=.
func SelectFormat(target, flag, def, ua string) (Format, bool) {
	f, ok := ParseTarget(target)
	if !ok {
		return "", false
	}
	if f != "" {
		return f, true
	}
	if fl := strings.TrimSpace(flag); fl != "" {
		return fromClient(strings.ToLower(fl)), true
	}
	switch def {
	case model.SubFormatClash:
		return FormatClash, true
	case model.SubFormatBase64:
		return FormatBase64, true
	}
	return fromClient(strings.ToLower(ua)), true
}

func fromClient(s string) Format {
	switch {
	case containsAny(s, "clash", "mihomo", "stash", "verge", "nyanpasu", "meta", "flclash", "koala"):
		return FormatClash
	case containsAny(s, "v2ray", "sing-box", "singbox", "sfa", "sfi", "sfm", "sft", "hiddify", "shadowrocket", "quantumult", "surge", "loon", "nekobox", "nekoray", "v2box", "passwall", "ssrplus", "streisand"):
		return FormatBase64
	}
	return FormatClash
}

func containsAny(s string, subs ...string) bool {
	for _, x := range subs {
		if strings.Contains(s, x) {
			return true
		}
	}
	return false
}
