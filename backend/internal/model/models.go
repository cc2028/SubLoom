package model

import (
	"encoding/json"
	"strings"
	"time"
)

// Setting stores global system key-value settings (admin hash, jwt secret, defaults).
type Setting struct {
	Key       string    `gorm:"primaryKey;size:128" json:"key"`
	Value     string    `gorm:"type:text" json:"value"`
	UpdatedAt time.Time `json:"updated_at"`
}

// SubscriptionUserinfo stores parsed Subscription-Userinfo header fields or fallback node metadata.
type SubscriptionUserinfo struct {
	Upload    int64 `json:"upload"`
	Download  int64 `json:"download"`
	Total     int64 `json:"total"`
	Remaining int64 `json:"remaining,omitempty"`
	Expire    int64 `json:"expire"`
}

// Subscription represents an upstream proxy subscription source.
type Subscription struct {
	ID              uint       `gorm:"primaryKey" json:"id"`
	Name            string     `gorm:"size:128;not null" json:"name"`
	URL             string     `gorm:"type:text;not null" json:"url"`
	NamePrefix      string     `gorm:"size:64" json:"name_prefix"`
	UserAgent       string     `gorm:"size:128;default:v2rayN/6.45" json:"user_agent"`
	FetchProxy      string     `gorm:"size:256" json:"fetch_proxy"`
	SyncIntervalMin int        `gorm:"default:0" json:"sync_interval_min"`
	Enabled         bool       `json:"enabled"`
	Status          string     `gorm:"size:32;default:idle" json:"status"` // idle, ok, error, syncing
	LastError       string     `gorm:"type:text" json:"last_error"`
	UserinfoJSON    string     `gorm:"type:text" json:"-"`
	LastSyncedAt    *time.Time `json:"last_synced_at"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`

	// Computed response fields
	Userinfo  *SubscriptionUserinfo `gorm:"-" json:"userinfo,omitempty"`
	NodeCount int64                 `gorm:"-" json:"node_count"`
}

func (s *Subscription) Hydrate() {
	if s.UserinfoJSON != "" {
		var u SubscriptionUserinfo
		if err := json.Unmarshal([]byte(s.UserinfoJSON), &u); err == nil {
			if u.Upload > 0 || u.Download > 0 || u.Total > 0 || u.Remaining > 0 || u.Expire > 0 {
				s.Userinfo = &u
			}
		}
	}
}

// CanonicalNodeConfig is the unified Intermediate Representation (IR) for all proxy protocols.
type CanonicalNodeConfig struct {
	// Auth / protocol credentials
	UUID       string `json:"uuid,omitempty"`
	Password   string `json:"password,omitempty"`
	Username   string `json:"username,omitempty"`
	Method     string `json:"method,omitempty"`     // SS cipher or VMess security (auto/aes-128-gcm/chacha20-poly1305/none)
	AlterID    int    `json:"alter_id,omitempty"`   // VMess alterId
	Flow       string `json:"flow,omitempty"`       // VLESS flow e.g. xtls-rprx-vision
	Encryption string `json:"encryption,omitempty"` // VLESS encryption (none)

	// Transport
	Network     string            `json:"network,omitempty"`      // tcp, ws, grpc, h2, httpupgrade
	Path        string            `json:"path,omitempty"`         // ws/h2/httpupgrade path
	Host        string            `json:"host,omitempty"`         // ws/h2 Host header
	ServiceName string            `json:"service_name,omitempty"` // grpc serviceName
	Headers     map[string]string `json:"headers,omitempty"`

	// TLS / Reality
	TLS              bool     `json:"tls,omitempty"`
	SNI              string   `json:"sni,omitempty"`
	ALPN             []string `json:"alpn,omitempty"`
	Fingerprint      string   `json:"fingerprint,omitempty"` // uTLS client-fingerprint e.g. chrome
	SkipCertVerify   bool     `json:"skip_cert_verify,omitempty"`
	RealityPublicKey string   `json:"reality_public_key,omitempty"`
	RealityShortID   string   `json:"reality_short_id,omitempty"`

	// Protocol-specific options
	UDP               *bool          `json:"udp,omitempty"`
	UpMbps            int            `json:"up_mbps,omitempty"`            // Hysteria2 up
	DownMbps          int            `json:"down_mbps,omitempty"`          // Hysteria2 down
	Obfs              string         `json:"obfs,omitempty"`               // Hysteria2 obfs (salamander)
	ObfsPassword      string         `json:"obfs_password,omitempty"`      // Hysteria2 obfs-password
	Ports             string         `json:"ports,omitempty"`              // Hysteria2 port hopping e.g. 20000-30000
	CongestionControl string         `json:"congestion_control,omitempty"` // TUIC (bbr/cubic/new_reno)
	UDPRelayMode      string         `json:"udp_relay_mode,omitempty"`     // TUIC (native/quic)
	Plugin            string         `json:"plugin,omitempty"`             // Shadowsocks plugin
	PluginOpts        map[string]any `json:"plugin_opts,omitempty"`
}

// Node represents a normalized proxy node (either manual or synced from a subscription).
type Node struct {
	ID             uint       `gorm:"primaryKey" json:"id"`
	SubscriptionID *uint      `gorm:"index" json:"subscription_id"`
	Fingerprint    string     `gorm:"size:128;index" json:"fingerprint"`
	Name           string     `gorm:"size:256;not null" json:"name"`
	Protocol       string     `gorm:"size:32;index;not null" json:"protocol"` // vless, vmess, trojan, ss, hysteria2, tuic, socks5, http
	Server         string     `gorm:"size:256;not null" json:"server"`
	Port           int        `gorm:"not null" json:"port"`
	AutoRegion     string     `gorm:"size:16;index" json:"auto_region"`
	RegionOverride string     `gorm:"size:16;index" json:"region_override"`
	ConfigJSON     string     `gorm:"type:text;not null" json:"-"`
	LastLatencyMs  *int       `json:"last_latency_ms"`
	LastSpeedMbps  *float64   `json:"last_speed_mbps"`
	LastProbeMode  string     `gorm:"size:32" json:"last_probe_mode"`
	LastProbeError string     `gorm:"type:text" json:"last_probe_error"`
	LastProbedAt   *time.Time `json:"last_probed_at"`
	Enabled        bool       `gorm:"index" json:"enabled"`
	SortOrder      int        `gorm:"default:0;index" json:"sort_order"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`

	// Computed response fields
	Config             CanonicalNodeConfig `gorm:"-" json:"config"`
	EffectiveRegion    string              `gorm:"-" json:"effective_region"`
	SubscriptionName   string              `gorm:"-" json:"subscription_name,omitempty"`
	SubscriptionPrefix string              `gorm:"-" json:"subscription_prefix,omitempty"`
	DisplayName        string              `gorm:"-" json:"display_name,omitempty"`
}

func (n *Node) Region() string {
	if n.RegionOverride != "" {
		return n.RegionOverride
	}
	return n.AutoRegion
}

func (n *Node) ParseConfig() CanonicalNodeConfig {
	var cfg CanonicalNodeConfig
	if n.ConfigJSON != "" {
		_ = json.Unmarshal([]byte(n.ConfigJSON), &cfg)
	}
	return cfg
}

func (n *Node) SetConfig(cfg CanonicalNodeConfig) {
	b, _ := json.Marshal(cfg)
	n.ConfigJSON = string(b)
	n.Config = cfg
}

func (n *Node) Hydrate(subNames map[uint]string, subPrefixes ...map[uint]string) {
	n.Config = n.ParseConfig()
	n.EffectiveRegion = n.Region()
	n.DisplayName = n.Name
	if n.SubscriptionID != nil {
		if subNames != nil {
			n.SubscriptionName = subNames[*n.SubscriptionID]
		}
		if len(subPrefixes) > 0 && subPrefixes[0] != nil {
			pfx := strings.TrimSpace(subPrefixes[0][*n.SubscriptionID])
			n.SubscriptionPrefix = pfx
			if pfx != "" && !strings.HasPrefix(n.Name, pfx) {
				n.DisplayName = pfx + n.Name
			}
		}
	}
}

// GroupMatchRules defines dynamic node selection rules for a NodeGroup.
type GroupMatchRules struct {
	MatchAll        bool     `json:"match_all,omitempty"`
	Regions         []string `json:"regions,omitempty"`
	SubscriptionIDs []uint   `json:"subscription_ids,omitempty"`
	IncludeManual   *bool    `json:"include_manual,omitempty"`
	IncludeRegex    string   `json:"include_regex,omitempty"`
	ExcludeRegex    string   `json:"exclude_regex,omitempty"`
	Protocols       []string `json:"protocols,omitempty"`
}

func (r GroupMatchRules) HasAnyDynamicCriteria() bool {
	return r.MatchAll ||
		len(r.Regions) > 0 ||
		len(r.SubscriptionIDs) > 0 ||
		r.IncludeManual != nil ||
		r.IncludeRegex != "" ||
		r.ExcludeRegex != "" ||
		len(r.Protocols) > 0
}

// NodeGroup represents a proxy group (url-test, select, fallback, load-balance).
type NodeGroup struct {
	ID                 uint      `gorm:"primaryKey" json:"id"`
	Name               string    `gorm:"size:128;uniqueIndex;not null" json:"name"`
	Strategy           string    `gorm:"size:32;default:url-test;not null" json:"strategy"`
	RegionHint         string    `gorm:"size:16" json:"region_hint"`
	MatchRulesJSON     string    `gorm:"type:text" json:"-"`
	NestedGroupIDsJSON string    `gorm:"type:text" json:"-"`
	TestURL            string    `gorm:"size:256;default:https://www.gstatic.com/generate_204" json:"test_url"`
	TestInterval       int       `gorm:"default:300" json:"test_interval"`
	Tolerance          int       `gorm:"default:50" json:"tolerance"`
	LBStrategy         string    `gorm:"size:64;default:consistent-hashing" json:"lb_strategy"`
	SortOrder          int       `gorm:"default:0" json:"sort_order"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`

	// Hydrated fields
	MatchRules       GroupMatchRules `gorm:"-" json:"match_rules"`
	NestedGroupIDs   []uint          `gorm:"-" json:"nested_group_ids"`
	IncludedNodeIDs  []uint          `gorm:"-" json:"included_node_ids"`
	ExcludedNodeIDs  []uint          `gorm:"-" json:"excluded_node_ids"`
	MatchedNodeCount int             `gorm:"-" json:"matched_node_count"`
	MatchedNodeIDs   []uint          `gorm:"-" json:"matched_node_ids,omitempty"`
}

func (g *NodeGroup) ParseMatchRules() GroupMatchRules {
	var r GroupMatchRules
	if g.MatchRulesJSON != "" {
		_ = json.Unmarshal([]byte(g.MatchRulesJSON), &r)
	}
	return r
}

func (g *NodeGroup) SetMatchRules(r GroupMatchRules) {
	b, _ := json.Marshal(r)
	g.MatchRulesJSON = string(b)
	g.MatchRules = r
}

func (g *NodeGroup) ParseNestedGroupIDs() []uint {
	var ids []uint
	if g.NestedGroupIDsJSON != "" {
		_ = json.Unmarshal([]byte(g.NestedGroupIDsJSON), &ids)
	}
	if ids == nil {
		ids = []uint{}
	}
	return ids
}

func (g *NodeGroup) SetNestedGroupIDs(ids []uint) {
	if ids == nil {
		ids = []uint{}
	}
	b, _ := json.Marshal(ids)
	g.NestedGroupIDsJSON = string(b)
	g.NestedGroupIDs = ids
}

// GroupNodeOverride pins (include) or excludes (exclude) specific nodes in a group.
type GroupNodeOverride struct {
	ID      uint   `gorm:"primaryKey" json:"id"`
	GroupID uint   `gorm:"uniqueIndex:idx_group_node;not null" json:"group_id"`
	NodeID  uint   `gorm:"uniqueIndex:idx_group_node;not null" json:"node_id"`
	Mode    string `gorm:"size:16;not null" json:"mode"` // include, exclude
}

// UserBaseTemplate stores optional client base config and raw overrides.
type UserBaseTemplate struct {
	EnableMixed        bool     `json:"enable_mixed"`
	MixedPort          int      `json:"mixed_port"`
	AllowLan           bool     `json:"allow_lan"`
	EnableTUN          bool     `json:"enable_tun"`
	EnableDNS          bool     `json:"enable_dns"`
	DefaultTargetType  string   `json:"default_target_type"` // direct, reject, group, node
	DefaultTargetID    uint     `json:"default_target_id"`
	GroupOrder         []uint   `json:"group_order,omitempty"`
	ExtraGroupIDs      []uint          `json:"extra_group_ids,omitempty"`
	ExtraNodeIDs       []uint          `json:"extra_node_ids,omitempty"`
	NodeNicknames      map[uint]string `json:"node_nicknames,omitempty"`
	GroupNicknames     map[uint]string `json:"group_nicknames,omitempty"`
	CustomRules        []string        `json:"custom_rules"`
	RawMihomoOverride  string   `json:"raw_mihomo_override"`
	RawSingboxOverride string   `json:"raw_singbox_override"`
}

// User represents a subscription profile identified by a short ID.
type User struct {
	ID               uint      `gorm:"primaryKey" json:"id"`
	Name             string    `gorm:"size:128;not null" json:"name"`
	ShortID          string    `gorm:"size:64;uniqueIndex;not null" json:"short_id"`
	Enabled          bool      `json:"enabled"`
	DedupEnabled     bool      `json:"dedup_enabled"`
	TreeShakeEnabled bool      `json:"tree_shake_enabled"`
	SortOrder        int       `gorm:"default:0;index" json:"sort_order"`
	BaseTemplateJSON string    `gorm:"type:text" json:"-"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`

	// Hydrated fields
	BaseTemplate  UserBaseTemplate `gorm:"-" json:"base_template"`
	Listeners     []UserListener   `gorm:"foreignKey:UserID" json:"listeners,omitempty"`
	ListenerCount int                 `gorm:"-" json:"listener_count"`
}

func (p *User) ParseBaseTemplate() UserBaseTemplate {
	tpl := UserBaseTemplate{
		EnableMixed:       true,
		MixedPort:         7890,
		EnableDNS:         true,
		DefaultTargetType: "direct",
		CustomRules:       []string{},
	}
	if p.BaseTemplateJSON != "" {
		_ = json.Unmarshal([]byte(p.BaseTemplateJSON), &tpl)
	}
	// 默认端口始终开启且不可关闭
	tpl.EnableMixed = true
	if tpl.MixedPort <= 0 {
		tpl.MixedPort = 7890
	}
	if tpl.DefaultTargetType == "" {
		tpl.DefaultTargetType = "direct"
	}
	if tpl.CustomRules == nil {
		tpl.CustomRules = []string{}
	}
	tpl.NodeNicknames = NormalizeNicknames(tpl.NodeNicknames)
	tpl.GroupNicknames = NormalizeNicknames(tpl.GroupNicknames)
	return tpl
}

func (p *User) SetBaseTemplate(tpl UserBaseTemplate) {
	tpl.EnableMixed = true
	if tpl.CustomRules == nil {
		tpl.CustomRules = []string{}
	}
	tpl.NodeNicknames = NormalizeNicknames(tpl.NodeNicknames)
	tpl.GroupNicknames = NormalizeNicknames(tpl.GroupNicknames)
	b, _ := json.Marshal(tpl)
	p.BaseTemplateJSON = string(b)
	p.BaseTemplate = tpl
}

// NormalizeNicknames trims nickname values and drops empty entries.
func NormalizeNicknames(raw map[uint]string) map[uint]string {
	if len(raw) == 0 {
		return nil
	}
	out := make(map[uint]string, len(raw))
	for id, v := range raw {
		if id == 0 {
			continue
		}
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			out[id] = trimmed
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// ListenerConfig stores protocol-specific inbound configuration (vless, hysteria2).
type ListenerConfig struct {
	UUID          string `json:"uuid,omitempty"`
	TransportType string `json:"transport_type,omitempty"` // "", "ws"
	TransportPath string `json:"transport_path,omitempty"` // default "/ws" when transport_type == "ws"
	ObfsPassword  string `json:"obfs_password,omitempty"`  // salamander obfs password for hysteria2
	TLSEnabled    bool   `json:"tls_enabled,omitempty"`
	CertPath      string `json:"cert_path,omitempty"`
	KeyPath       string `json:"key_path,omitempty"`
	MasqueradeURL string `json:"masquerade_url,omitempty"`
}

// UserListener maps a local inbound Mixed/VLESS/Hysteria2 port to an outbound group/node.
type UserListener struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	UserID     uint      `gorm:"uniqueIndex:idx_user_port;index;not null" json:"user_id"`
	Name       string    `gorm:"size:128;not null" json:"name"`
	Protocol   string    `gorm:"size:16;default:mixed;not null" json:"protocol"` // mixed, vless, hysteria2
	ListenAddr string    `gorm:"size:64;not null" json:"listen_addr"`
	Port       int       `gorm:"uniqueIndex:idx_user_port;not null" json:"port"`
	Username   string    `gorm:"size:128" json:"username"`
	Password   string    `gorm:"size:128" json:"password"`
	ConfigJSON string    `gorm:"type:text" json:"-"`
	TargetType string    `gorm:"size:16;default:group;not null" json:"target_type"` // group, node, direct, reject
	TargetID   uint      `gorm:"default:0" json:"target_id"`
	Enabled    bool      `json:"enabled"`
	SortOrder  int       `gorm:"default:0" json:"sort_order"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`

	// Hydrated
	Config     ListenerConfig `gorm:"-" json:"config,omitempty"`
	TargetName string         `gorm:"-" json:"target_name,omitempty"`
}

func (l *UserListener) ParseConfig() ListenerConfig {
	var cfg ListenerConfig
	if l.ConfigJSON != "" {
		_ = json.Unmarshal([]byte(l.ConfigJSON), &cfg)
	}
	return cfg
}

func (l *UserListener) SetConfig(cfg ListenerConfig) {
	b, _ := json.Marshal(cfg)
	l.ConfigJSON = string(b)
	l.Config = cfg
}

// PullLog records each client fetch of /sub/:shortId.
type PullLog struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	UserID    uint      `gorm:"index;not null" json:"user_id"`
	TargetFormat string    `gorm:"size:32" json:"target_format"`
	ClientIP     string    `gorm:"size:64" json:"client_ip"`
	UserAgent    string    `gorm:"size:256" json:"user_agent"`
	NodeCount    int       `json:"node_count"`
	CreatedAt    time.Time `gorm:"index" json:"created_at"`

	// Hydrated
	UserName string `gorm:"-" json:"user_name,omitempty"`
	ShortID     string `gorm:"-" json:"short_id,omitempty"`
}

const (
	LogCategoryUserPull  = "user_pull"
	LogCategorySubSync   = "sub_sync"
	LogCategoryNodeProbe = "node_probe"
)

// SystemLog stores unified operational events displayed on the Dashboard.
type SystemLog struct {
	ID        uint           `gorm:"primaryKey" json:"id"`
	Category  string         `gorm:"size:32;index;not null" json:"category"`
	Success   bool           `gorm:"index;not null" json:"success"`
	Summary   string         `gorm:"size:256" json:"summary"`
	Detail    string         `gorm:"type:text" json:"detail"`
	MetaJSON  string         `gorm:"type:text" json:"-"`
	Meta      map[string]any `gorm:"-" json:"meta,omitempty"`
	CreatedAt time.Time      `gorm:"index" json:"created_at"`
}

func (l *SystemLog) Hydrate() {
	if l.MetaJSON == "" {
		return
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(l.MetaJSON), &m); err == nil {
		l.Meta = m
	}
}

func (l *SystemLog) SetMeta(m map[string]any) {
	l.Meta = m
	if len(m) == 0 {
		l.MetaJSON = ""
		return
	}
	if b, err := json.Marshal(m); err == nil {
		l.MetaJSON = string(b)
	}
}
