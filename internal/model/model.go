// Package model holds the domain types shared by all layers.
package model

import "time"

// Supported node (proxy) types. Values match Mihomo's `type` field
// (adapter/parser.go in Mihomo v1.19.x). The routing pseudo-types direct,
// dns, reject and rematch are intentionally not node types.
const (
	TypeVmess       = "vmess"
	TypeVless       = "vless"
	TypeTrojan      = "trojan"
	TypeSS          = "ss"
	TypeSSR         = "ssr"
	TypeHysteria    = "hysteria"
	TypeHysteria2   = "hysteria2"
	TypeTUIC        = "tuic"
	TypeAnyTLS      = "anytls"
	TypeSocks5      = "socks5"
	TypeHTTP        = "http"
	TypeSnell       = "snell"
	TypeWireGuard   = "wireguard"
	TypeMieru       = "mieru"
	TypeSSH         = "ssh"
	TypeSudoku      = "sudoku"
	TypeTrustTunnel = "trusttunnel"
	TypeShadowQUIC  = "shadowquic"
	TypeMasque      = "masque"
	TypeGostRelay   = "gost-relay"
	TypeOpenVPN     = "openvpn"
	TypeTailscale   = "tailscale"
	TypeZeroTier    = "zerotier"
	TypeEasyTier    = "easytier"
	TypeJuicity     = "juicity" // not a Mihomo type: Stash YAML, dae and share links only
	TypeTsubasa     = "tsubasa" // not a Mihomo/Stash type: dae (qaz69s/dae fork) and share links only
	TypeTidal       = "tidal"   // 潮汐 (qaz69s/Tidal); not a Mihomo/Stash type: dae (qaz69s/dae tidal branch) and share links only
)

// SupportedTypes lists every node type the system understands.
var SupportedTypes = []string{
	TypeVmess, TypeVless, TypeTrojan, TypeSS, TypeSSR, TypeHysteria, TypeHysteria2, TypeTUIC,
	TypeAnyTLS, TypeSocks5, TypeHTTP, TypeSnell, TypeWireGuard, TypeMieru, TypeSSH, TypeSudoku,
	TypeTrustTunnel, TypeShadowQUIC, TypeMasque, TypeGostRelay, TypeOpenVPN,
	TypeTailscale, TypeZeroTier, TypeEasyTier, TypeJuicity, TypeTsubasa, TypeTidal,
}

// MihomoUnsupported reports types Mihomo cannot load; they are left out of
// Mihomo YAML so one unknown proxy does not break the whole config.
func MihomoUnsupported(t string) bool { return t == TypeJuicity || t == TypeTsubasa || t == TypeTidal }

// StashUnsupported reports types Stash cannot load; they are left out of
// Stash YAML the same way.
func StashUnsupported(t string) bool { return t == TypeTsubasa || t == TypeTidal }

// PseudoTypes are Mihomo `proxies` types that are routing actions rather
// than proxies; they are rejected on import with a dedicated message.
var PseudoTypes = []string{"direct", "dns", "reject", "rematch"}

var supportedSet = func() map[string]bool {
	m := make(map[string]bool, len(SupportedTypes))
	for _, t := range SupportedTypes {
		m[t] = true
	}
	return m
}()

// IsSupportedType reports whether t is one of SupportedTypes.
func IsSupportedType(t string) bool { return supportedSet[t] }

// IsPseudoType reports whether t is a Mihomo routing pseudo-type.
func IsPseudoType(t string) bool {
	for _, s := range PseudoTypes {
		if s == t {
			return true
		}
	}
	return false
}

// Serverless reports whether a type has no server/port of its own (overlay
// networks that discover peers through a control plane).
func Serverless(t string) bool {
	return t == TypeTailscale || t == TypeZeroTier || t == TypeEasyTier
}

// Node is a single proxy. Params holds every Mihomo proxy field except
// name/type/server/port, so generation is a structured copy. Server is empty
// for Serverless types; Port is 0 when the type allows omitting it (e.g.
// mieru with port-range, wireguard with peers).
type Node struct {
	ID        int64          `json:"id"`
	Name      string         `json:"name"`
	Type      string         `json:"type"`
	Server    string         `json:"server"`
	Port      int            `json:"port"`
	Params    map[string]any `json:"params"`
	Raw       string         `json:"raw"`
	Tags      []string       `json:"tags"`
	Enabled   bool           `json:"enabled"`
	Sort      int64          `json:"sort"`
	SourceID  *int64         `json:"source_id"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
}

// Node scope values for a subscription.
const (
	ScopeAll    = "all"
	ScopeGroups = "groups"
	ScopeManual = "manual"
)

// Sub is a subscription handed to one person/device.
type Sub struct {
	ID           int64      `json:"id"`
	Name         string     `json:"name"`
	Note         string     `json:"note"`
	Token        string     `json:"token"`
	NodeScope    string     `json:"node_scope"`
	NodeIDs      []int64    `json:"node_ids"`
	ScopeTags    []string   `json:"scope_tags"`
	TemplateID   int64      `json:"template_id"`
	ExpireAt     *time.Time `json:"expire_at"`
	TrafficTotal int64      `json:"traffic_total"`
	TrafficUsed  int64      `json:"traffic_used"`
	Enabled      bool       `json:"enabled"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// Expired reports whether the subscription is past its expiry time.
func (s *Sub) Expired(now time.Time) bool {
	return s.ExpireAt != nil && !now.Before(*s.ExpireAt)
}

// Template is a hosted config (Mihomo YAML, a dae config, or plain text)
// written by the user and served verbatim at /c/<token>.
type Template struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Kind      string    `json:"kind,omitempty"` // only read from 1.5.x backups (sing-box templates are skipped)
	Format    string    `json:"format"`         // mihomo | dae | text
	Token     string    `json:"token"`          // share token for /c/<token>
	Content   string    `json:"content"`
	Builtin   bool      `json:"builtin"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// AccessLog is one fetch of /s/<token>.
type AccessLog struct {
	ID        int64     `json:"id"`
	SubID     int64     `json:"sub_id"`
	SubName   string    `json:"sub_name"`
	IP        string    `json:"ip"`
	UA        string    `json:"ua"`
	CreatedAt time.Time `json:"created_at"`
}

// Source is a remote subscription URL that nodes are synced from.
type Source struct {
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	URL        string     `json:"url"`
	Tags       []string   `json:"tags"`
	Enabled    bool       `json:"enabled"`
	LastSyncAt *time.Time `json:"last_sync_at"`
	LastError  string     `json:"last_error"`
	LastCount  int        `json:"last_count"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}
