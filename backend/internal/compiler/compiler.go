package compiler

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"backend/internal/group"
	"backend/internal/model"
	"backend/internal/parser"

	"gopkg.in/yaml.v3"
)

// CompileInput bundles all data required to compile a User cleanly (pure function, easy to test).
type CompileInput struct {
	User       model.User
	Listeners     []model.UserListener
	Nodes         []model.Node
	Subscriptions []model.Subscription
	Groups        []model.NodeGroup
	Overrides     []model.GroupNodeOverride
	Target        string // "mihomo" or "singbox"
}

// CompileResult returns the generated config content and diagnostic metadata.
type CompileResult struct {
	Format              string   `json:"format"`
	Content             string   `json:"content"`
	NodeCount           int      `json:"node_count"`
	GroupCount          int      `json:"group_count"`
	ListenerCount       int      `json:"listener_count"`
	DedupRemovedCount   int      `json:"dedup_removed_count"`
	Warnings            []string `json:"warnings"`
	UsedSubscriptionIDs []uint   `json:"-"`
}

type resolvedNode struct {
	Node       model.Node
	Config     model.CanonicalNodeConfig
	ExportName string
}

type resolvedGroup struct {
	Group      model.NodeGroup
	ExportName string
	Members    []string // export names of child groups + nodes (or DIRECT/direct fallback)
	NodeIDs    []uint
	SubIDs     []uint
}

// Compile executes the full compilation pipeline:
// Prefix -> Optional Dedup (manual priority) -> Name Disambiguation -> Group Resolution -> Optional Tree-Shaking -> Kernel Emit.
func Compile(in CompileInput) (*CompileResult, error) {
	target := strings.ToLower(strings.TrimSpace(in.Target))
	switch target {
	case "singbox", "v2ray", "uri":
	default:
		target = "mihomo"
	}

	var warnings []string

	// Build subscription prefix map
	subPrefix := make(map[uint]string, len(in.Subscriptions))
	for _, s := range in.Subscriptions {
		subPrefix[s.ID] = s.NamePrefix
	}

	// Filter enabled nodes and sort deterministically: manual nodes first (for dedup priority), then ID asc
	enabledNodes := make([]model.Node, 0, len(in.Nodes))
	for _, n := range in.Nodes {
		if n.Enabled {
			enabledNodes = append(enabledNodes, n)
		}
	}
	sort.Slice(enabledNodes, func(i, j int) bool {
		mi := enabledNodes[i].SubscriptionID == nil
		mj := enabledNodes[j].SubscriptionID == nil
		if mi != mj {
			return mi
		}
		return enabledNodes[i].ID < enabledNodes[j].ID
	})

	tpl := in.User.ParseBaseTemplate()

	resolveBaseNodeName := func(n model.Node) (string, bool) {
		if nick := strings.TrimSpace(tpl.NodeNicknames[n.ID]); nick != "" {
			return nick, true
		}
		baseName := n.Name
		if n.SubscriptionID != nil {
			if pfx := subPrefix[*n.SubscriptionID]; pfx != "" && !strings.HasPrefix(baseName, pfx) {
				baseName = pfx + baseName
			}
		}
		return strings.TrimSpace(baseName), false
	}

	// Step A + B: Prefix, Nickname & Optional Deduplication
	aliasNodeID := make(map[uint]uint, len(enabledNodes)) // original ID -> canonical surviving ID
	seenEndpoint := make(map[string]uint)
	surviving := make([]*resolvedNode, 0, len(enabledNodes))
	survivingByID := make(map[uint]*resolvedNode, len(enabledNodes))
	survivingHasNick := make(map[uint]bool, len(enabledNodes))
	dedupRemoved := 0

	for _, n := range enabledNodes {
		cfg := n.ParseConfig()
		if in.User.DedupEnabled {
			key := parser.ComputeEndpointKey(n.Protocol, n.Server, n.Port, cfg)
			if existingID, exists := seenEndpoint[key]; exists {
				aliasNodeID[n.ID] = existingID
				dedupRemoved++
				// Preserve manual node priority and user-defined node nicknames; for same-priority duplicates without nickname, use the later node's name.
				if existingRN := survivingByID[existingID]; existingRN != nil {
					laterName, laterHasNick := resolveBaseNodeName(n)
					if laterHasNick && !survivingHasNick[existingID] {
						existingRN.ExportName = laterName
						survivingHasNick[existingID] = true
					} else if !survivingHasNick[existingID] && (existingRN.Node.SubscriptionID != nil || n.SubscriptionID == nil) && laterName != "" {
						existingRN.ExportName = laterName
					}
				}
				continue
			}
			seenEndpoint[key] = n.ID
		}
		aliasNodeID[n.ID] = n.ID
		baseName, hasNick := resolveBaseNodeName(n)
		rn := &resolvedNode{
			Node:       n,
			Config:     cfg,
			ExportName: baseName,
		}
		surviving = append(surviving, rn)
		survivingByID[n.ID] = rn
		survivingHasNick[n.ID] = hasNick
	}

	// Reserve built-in keywords before disambiguating group & node names
	usedNames := map[string]bool{
		"DIRECT": true, "REJECT": true, "direct": true, "reject": true, "block": true, "dns-out": true,
	}
	groupOrderRank := make(map[uint]int, len(tpl.GroupOrder))
	for idx, gid := range tpl.GroupOrder {
		if _, exists := groupOrderRank[gid]; !exists {
			groupOrderRank[gid] = idx
		}
	}

	groupByID := make(map[uint]model.NodeGroup, len(in.Groups))
	groupExportName := make(map[uint]string, len(in.Groups))
	sortedGroups := make([]model.NodeGroup, len(in.Groups))
	copy(sortedGroups, in.Groups)
	sort.Slice(sortedGroups, func(i, j int) bool {
		ri, oki := groupOrderRank[sortedGroups[i].ID]
		rj, okj := groupOrderRank[sortedGroups[j].ID]
		if oki != okj {
			return oki
		}
		if oki && ri != rj {
			return ri < rj
		}
		if sortedGroups[i].SortOrder != sortedGroups[j].SortOrder {
			return sortedGroups[i].SortOrder < sortedGroups[j].SortOrder
		}
		return sortedGroups[i].ID < sortedGroups[j].ID
	})
	for _, g := range sortedGroups {
		groupByID[g.ID] = g
		base := strings.TrimSpace(tpl.GroupNicknames[g.ID])
		if base == "" {
			base = strings.TrimSpace(g.Name)
		}
		if base == "" {
			base = fmt.Sprintf("group-%d", g.ID)
		}
		candidate := base
		counter := 2
		for usedNames[candidate] {
			candidate = fmt.Sprintf("%s #%d", base, counter)
			counter++
		}
		groupExportName[g.ID] = candidate
		usedNames[candidate] = true
	}
	usedNames["GLOBAL"] = true

	// Step C: Name disambiguation for nodes
	for _, rn := range surviving {
		base := rn.ExportName
		if base == "" {
			base = fmt.Sprintf("%s-%d", rn.Node.Protocol, rn.Node.ID)
		}
		candidate := base
		counter := 2
		for usedNames[candidate] {
			candidate = fmt.Sprintf("%s #%d", base, counter)
			counter++
		}
		rn.ExportName = candidate
		usedNames[candidate] = true
	}

	// Index overrides per group
	incByGroup := make(map[uint][]uint)
	excByGroup := make(map[uint][]uint)
	for _, ov := range in.Overrides {
		if ov.Mode == "include" {
			incByGroup[ov.GroupID] = append(incByGroup[ov.GroupID], ov.NodeID)
		} else if ov.Mode == "exclude" {
			excByGroup[ov.GroupID] = append(excByGroup[ov.GroupID], ov.NodeID)
		}
	}

	// Resolve every group's member list
	resolvedGroups := make(map[uint]*resolvedGroup, len(sortedGroups))
	for _, g := range sortedGroups {
		matched, err := group.MatchNodes(g.ParseMatchRules(), incByGroup[g.ID], excByGroup[g.ID], enabledNodes)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("节点组 [%s] 规则匹配异常: %v", g.Name, err))
		}
		rg := &resolvedGroup{
			Group:      g,
			ExportName: groupExportName[g.ID],
		}
		seenMember := map[string]bool{}

		// Nested child groups first (guard self-ref)
		for _, childID := range g.ParseNestedGroupIDs() {
			if childID == g.ID {
				continue
			}
			if childName, ok := groupExportName[childID]; ok {
				if !seenMember[childName] {
					seenMember[childName] = true
					rg.Members = append(rg.Members, childName)
					rg.SubIDs = append(rg.SubIDs, childID)
				}
			}
		}

		// Matched leaf nodes (mapped via aliasNodeID so deduped nodes point to canonical export name)
		for _, mn := range matched {
			cid := aliasNodeID[mn.ID]
			if rn, ok := survivingByID[cid]; ok {
				if !seenMember[rn.ExportName] {
					seenMember[rn.ExportName] = true
					rg.Members = append(rg.Members, rn.ExportName)
					rg.NodeIDs = append(rg.NodeIDs, cid)
				}
			}
		}
		resolvedGroups[g.ID] = rg
	}

	// Collect all listeners sorted by sort_order, port (listener enable/disable toggle removed)
	enabledListeners := make([]model.UserListener, len(in.Listeners))
	copy(enabledListeners, in.Listeners)
	sort.Slice(enabledListeners, func(i, j int) bool {
		if enabledListeners[i].SortOrder != enabledListeners[j].SortOrder {
			return enabledListeners[i].SortOrder < enabledListeners[j].SortOrder
		}
		return enabledListeners[i].Port < enabledListeners[j].Port
	})

	// Step D: Tree-shaking
	keepGroup := make(map[uint]bool)
	keepNode := make(map[uint]bool)

	if in.User.TreeShakeEnabled {
		var visitGroup func(gid uint)
		visitGroup = func(gid uint) {
			if keepGroup[gid] {
				return
			}
			rg, ok := resolvedGroups[gid]
			if !ok {
				return
			}
			keepGroup[gid] = true
			for _, nid := range rg.NodeIDs {
				keepNode[nid] = true
			}
			for _, subID := range rg.SubIDs {
				visitGroup(subID)
			}
		}

		markTarget := func(tType string, tID uint) {
			switch tType {
			case "group":
				visitGroup(tID)
			case "node":
				if cid, ok := aliasNodeID[tID]; ok {
					keepNode[cid] = true
				}
			}
		}

		for _, l := range enabledListeners {
			markTarget(l.TargetType, l.TargetID)
		}
		markTarget(tpl.DefaultTargetType, tpl.DefaultTargetID)
		for _, gid := range tpl.ExtraGroupIDs {
			markTarget("group", gid)
		}
		for _, nid := range tpl.ExtraNodeIDs {
			markTarget("node", nid)
		}

		// Also keep groups/nodes explicitly referenced in CustomRules (e.g. DOMAIN-SUFFIX,google.com,GroupName)
		groupIDByName := make(map[string]uint, len(sortedGroups)*2)
		for _, g := range sortedGroups {
			groupIDByName[groupExportName[g.ID]] = g.ID
		}
		for _, g := range sortedGroups {
			if _, exists := groupIDByName[g.Name]; !exists {
				groupIDByName[g.Name] = g.ID
			}
		}
		nodeIDByExportName := make(map[string]uint, len(surviving))
		for _, rn := range surviving {
			nodeIDByExportName[rn.ExportName] = rn.Node.ID
		}
		for _, r := range tpl.CustomRules {
			parts := strings.Split(strings.TrimSpace(r), ",")
			var ruleTarget string
			if len(parts) >= 3 {
				ruleTarget = strings.TrimSpace(parts[2])
			} else if len(parts) == 2 && strings.EqualFold(strings.TrimSpace(parts[0]), "MATCH") {
				ruleTarget = strings.TrimSpace(parts[1])
			}
			if ruleTarget == "" {
				continue
			}
			if gid, ok := groupIDByName[ruleTarget]; ok {
				visitGroup(gid)
			} else if nid, ok := nodeIDByExportName[ruleTarget]; ok {
				keepNode[nid] = true
			}
		}
	} else {
		for _, g := range sortedGroups {
			keepGroup[g.ID] = true
		}
		for _, rn := range surviving {
			keepNode[rn.Node.ID] = true
		}
	}

	// Collect final ordered slices
	finalNodes := make([]*resolvedNode, 0, len(surviving))
	for _, rn := range surviving {
		if keepNode[rn.Node.ID] {
			finalNodes = append(finalNodes, rn)
		}
	}
	finalGroups := make([]*resolvedGroup, 0, len(sortedGroups))
	for _, g := range sortedGroups {
		if keepGroup[g.ID] {
			rg := resolvedGroups[g.ID]
			if len(rg.Members) == 0 {
				warnings = append(warnings, fmt.Sprintf("节点组 [%s] 当前无匹配节点，已自动降级为直连兜底", g.Name))
			}
			finalGroups = append(finalGroups, rg)
		}
	}

	// Track which upstream subscriptions contributed nodes to this compiled profile
	usedSubSet := make(map[uint]bool)
	usedSubIDs := make([]uint, 0)
	for _, rn := range finalNodes {
		if rn.Node.SubscriptionID != nil && !usedSubSet[*rn.Node.SubscriptionID] {
			usedSubSet[*rn.Node.SubscriptionID] = true
			usedSubIDs = append(usedSubIDs, *rn.Node.SubscriptionID)
		}
	}

	addWarning := func(msg string) {
		warnings = append(warnings, msg)
	}

	resolveTarget := func(tType string, tID uint, kernel string) string {
		directName, rejectName := "DIRECT", "REJECT"
		if kernel == "singbox" {
			directName, rejectName = "direct", "reject"
		}
		switch tType {
		case "direct":
			return directName
		case "reject":
			return rejectName
		case "group":
			if expName, ok := groupExportName[tID]; ok {
				return expName
			}
			addWarning(fmt.Sprintf("引用的节点组 #%d 不存在，已降级为直连", tID))
			return directName
		case "node":
			if cid, ok := aliasNodeID[tID]; ok {
				if rn, ok2 := survivingByID[cid]; ok2 {
					return rn.ExportName
				}
			}
			addWarning(fmt.Sprintf("引用的节点 #%d 不存在或已禁用，已降级为直连", tID))
			return directName
		default:
			return directName
		}
	}

	var content string
	var err error
	switch target {
	case "singbox":
		content, err = emitSingboxJSON(tpl, enabledListeners, finalNodes, finalGroups, resolveTarget, addWarning)
	case "v2ray":
		content, err = emitURIList(finalNodes, true, addWarning)
	case "uri":
		content, err = emitURIList(finalNodes, false, addWarning)
	default:
		content, err = emitMihomoYAML(tpl, enabledListeners, finalNodes, finalGroups, resolveTarget, addWarning)
	}
	if err != nil {
		return nil, err
	}

	if warnings == nil {
		warnings = []string{}
	}
	return &CompileResult{
		Format:              target,
		Content:             content,
		NodeCount:           len(finalNodes),
		GroupCount:          len(finalGroups),
		ListenerCount:       len(enabledListeners),
		DedupRemovedCount:   dedupRemoved,
		Warnings:            warnings,
		UsedSubscriptionIDs: usedSubIDs,
	}, nil
}

// --- Mihomo YAML Emitter ---

func emitMihomoYAML(
	tpl model.UserBaseTemplate,
	listeners []model.UserListener,
	nodes []*resolvedNode,
	groups []*resolvedGroup,
	resolveTarget func(string, uint, string) string,
	addWarning func(string),
) (string, error) {
	doc := make(map[string]any)
	if tpl.EnableMixed {
		doc["mixed-port"] = tpl.MixedPort
	}
	doc["allow-lan"] = tpl.AllowLan
	doc["mode"] = "rule"
	doc["log-level"] = "info"

	if tpl.EnableDNS {
		doc["dns"] = map[string]any{
			"enable":        true,
			"enhanced-mode": "fake-ip",
			"nameserver":    []string{"223.5.5.5", "119.29.29.29"},
			"fallback":      []string{"https://1.1.1.1/dns-query", "https://8.8.8.8/dns-query"},
		}
	}
	if tpl.EnableTUN {
		doc["tun"] = map[string]any{
			"enable":              true,
			"stack":               "system",
			"auto-route":          true,
			"auto-detect-interface": true,
		}
	}

	// Listeners (disambiguate duplicate names)
	if len(listeners) > 0 {
		mListeners := make([]map[string]any, 0, len(listeners))
		usedListenerNames := map[string]bool{}
		for _, l := range listeners {
			baseName := strings.TrimSpace(l.Name)
			if baseName == "" {
				baseName = fmt.Sprintf("%s-%d", l.Protocol, l.Port)
			}
			lName := baseName
			if usedListenerNames[lName] {
				lName = fmt.Sprintf("%s-%d", baseName, l.Port)
			}
			for cnt := 2; usedListenerNames[lName]; cnt++ {
				lName = fmt.Sprintf("%s-%d", baseName, cnt)
			}
			usedListenerNames[lName] = true
			if l.Protocol == "vless" || l.Protocol == "hysteria2" {
				addWarning(fmt.Sprintf("监听器 [%s] 使用 %s 协议，Mihomo YAML 导出已跳过（仅支持 Sing-box JSON）", lName, l.Protocol))
				continue
			}
			if tpl.EnableMixed && l.Port == tpl.MixedPort {
				addWarning(fmt.Sprintf("监听器 [%s] 端口 %d 与默认 Mixed 端口冲突", lName, l.Port))
			}

			item := map[string]any{
				"name":  lName,
				"type":  l.Protocol,
				"port":  l.Port,
				"proxy": resolveTarget(l.TargetType, l.TargetID, "mihomo"),
			}
			if strings.TrimSpace(l.ListenAddr) != "" {
				item["listen"] = strings.TrimSpace(l.ListenAddr)
			}
			if l.Username != "" || l.Password != "" {
				item["users"] = []map[string]string{
					{"username": l.Username, "password": l.Password},
				}
			}
			mListeners = append(mListeners, item)
		}
		if len(mListeners) > 0 {
			doc["listeners"] = mListeners
		}
	}

	// Proxies
	mProxies := make([]map[string]any, 0, len(nodes))
	for _, rn := range nodes {
		mProxies = append(mProxies, BuildMihomoProxy(rn.ExportName, rn.Node.Protocol, rn.Node.Server, rn.Node.Port, rn.Config))
	}
	doc["proxies"] = mProxies

	// Proxy groups
	mGroups := make([]map[string]any, 0, len(groups))
	for _, rg := range groups {
		members := rg.Members
		if len(members) == 0 {
			members = []string{"DIRECT"}
		}
		gMap := map[string]any{
			"name":    rg.ExportName,
			"type":    rg.Group.Strategy,
			"proxies": members,
		}
		testURL := rg.Group.TestURL
		if testURL == "" {
			testURL = "https://www.gstatic.com/generate_204"
		}
		interval := rg.Group.TestInterval
		if interval <= 0 {
			interval = 300
		}
		switch rg.Group.Strategy {
		case "url-test":
			gMap["url"] = testURL
			gMap["interval"] = interval
			tol := rg.Group.Tolerance
			if tol <= 0 {
				tol = 50
			}
			gMap["tolerance"] = tol
		case "fallback":
			gMap["url"] = testURL
			gMap["interval"] = interval
		case "load-balance":
			gMap["url"] = testURL
			gMap["interval"] = interval
			strat := rg.Group.LBStrategy
			if strat == "" {
				strat = "consistent-hashing"
			}
			gMap["strategy"] = strat
		}
		mGroups = append(mGroups, gMap)
	}
	hasGlobal := false
	for _, rg := range groups {
		if rg.ExportName == "GLOBAL" {
			hasGlobal = true
			break
		}
	}
	if !hasGlobal {
		globalMembers := make([]string, 0, 2+len(groups)+len(nodes))
		seenGlobal := make(map[string]bool, 2+len(groups)+len(nodes))
		addGlobalMember := func(name string) {
			if name != "" && !seenGlobal[name] {
				seenGlobal[name] = true
				globalMembers = append(globalMembers, name)
			}
		}
		addGlobalMember("DIRECT")
		addGlobalMember("REJECT")
		for _, rg := range groups {
			addGlobalMember(rg.ExportName)
		}
		for _, rn := range nodes {
			addGlobalMember(rn.ExportName)
		}
		mGroups = append(mGroups, map[string]any{
			"name":    "GLOBAL",
			"type":    "select",
			"proxies": globalMembers,
		})
	}
	doc["proxy-groups"] = mGroups

	// Rules
	rules := make([]string, 0, len(tpl.CustomRules)+1)
	for _, r := range tpl.CustomRules {
		if tr := strings.TrimSpace(r); tr != "" {
			rules = append(rules, tr)
		}
	}
	rules = append(rules, "MATCH,"+resolveTarget(tpl.DefaultTargetType, tpl.DefaultTargetID, "mihomo"))
	doc["rules"] = rules

	// Optional Raw YAML override merge
	if strings.TrimSpace(tpl.RawMihomoOverride) != "" {
		var override map[string]any
		if err := yaml.Unmarshal([]byte(tpl.RawMihomoOverride), &override); err != nil {
			addWarning(fmt.Sprintf("Mihomo Raw YAML 覆写解析失败，已忽略: %v", err))
		} else {
			deepMerge(doc, override)
		}
	}

	// Render with deterministic top-level key order
	ordered := orderMihomoYAMLNode(doc)
	var sb strings.Builder
	enc := yaml.NewEncoder(&sb)
	enc.SetIndent(2)
	if err := enc.Encode(ordered); err != nil {
		return "", fmt.Errorf("encode mihomo yaml: %w", err)
	}
	_ = enc.Close()
	return sb.String(), nil
}

func orderMihomoYAMLNode(doc map[string]any) *yaml.Node {
	preferredOrder := []string{
		"mixed-port", "allow-lan", "mode", "log-level",
		"dns", "tun", "listeners", "proxies", "proxy-groups", "rules",
	}
	seen := make(map[string]bool, len(preferredOrder))
	root := &yaml.Node{Kind: yaml.MappingNode}

	addKV := func(k string, v any) {
		var valNode yaml.Node
		if err := valNode.Encode(v); err != nil {
			return
		}
		root.Content = append(root.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Value: k},
			&valNode,
		)
	}

	for _, k := range preferredOrder {
		if v, ok := doc[k]; ok {
			seen[k] = true
			addKV(k, v)
		}
	}
	var extras []string
	for k := range doc {
		if !seen[k] {
			extras = append(extras, k)
		}
	}
	sort.Strings(extras)
	for _, k := range extras {
		addKV(k, doc[k])
	}
	return root
}

// BuildMihomoProxy converts CanonicalNodeConfig to a Mihomo proxy map (shared by compiler & prober).
func BuildMihomoProxy(name, protocol, server string, port int, cfg model.CanonicalNodeConfig) map[string]any {
	m := map[string]any{
		"name":   name,
		"type":   protocol,
		"server": server,
		"port":   port,
	}
	if cfg.UDP != nil {
		m["udp"] = *cfg.UDP
	} else {
		m["udp"] = true
	}

	switch protocol {
	case "vless":
		m["uuid"] = cfg.UUID
		if cfg.Flow != "" {
			m["flow"] = cfg.Flow
		}
		if cfg.Network != "" && cfg.Network != "tcp" {
			m["network"] = mihomoNetwork(cfg.Network)
		}
		if cfg.TLS {
			m["tls"] = true
		}
		if cfg.SNI != "" {
			m["servername"] = cfg.SNI
		}
		if cfg.Fingerprint != "" {
			m["client-fingerprint"] = cfg.Fingerprint
		}
		if len(cfg.ALPN) > 0 {
			m["alpn"] = cfg.ALPN
		}
		if cfg.SkipCertVerify {
			m["skip-cert-verify"] = true
		}
		if cfg.RealityPublicKey != "" {
			m["tls"] = true
			ro := map[string]any{"public-key": cfg.RealityPublicKey}
			if cfg.RealityShortID != "" {
				ro["short-id"] = cfg.RealityShortID
			}
			m["reality-opts"] = ro
		}
		attachMihomoTransport(m, cfg)

	case "vmess":
		m["uuid"] = cfg.UUID
		m["alterId"] = cfg.AlterID
		cipher := cfg.Method
		if cipher == "" {
			cipher = "auto"
		}
		m["cipher"] = cipher
		if cfg.Network != "" && cfg.Network != "tcp" {
			m["network"] = mihomoNetwork(cfg.Network)
		}
		if cfg.TLS {
			m["tls"] = true
		}
		if cfg.SNI != "" {
			m["servername"] = cfg.SNI
		}
		if cfg.Fingerprint != "" {
			m["client-fingerprint"] = cfg.Fingerprint
		}
		if len(cfg.ALPN) > 0 {
			m["alpn"] = cfg.ALPN
		}
		if cfg.SkipCertVerify {
			m["skip-cert-verify"] = true
		}
		attachMihomoTransport(m, cfg)

	case "trojan":
		m["password"] = cfg.Password
		if cfg.SNI != "" {
			m["sni"] = cfg.SNI
		}
		if cfg.Fingerprint != "" {
			m["client-fingerprint"] = cfg.Fingerprint
		}
		if len(cfg.ALPN) > 0 {
			m["alpn"] = cfg.ALPN
		}
		if cfg.SkipCertVerify {
			m["skip-cert-verify"] = true
		}
		if cfg.Network != "" && cfg.Network != "tcp" {
			m["network"] = mihomoNetwork(cfg.Network)
		}
		attachMihomoTransport(m, cfg)

	case "ss":
		m["cipher"] = cfg.Method
		m["password"] = cfg.Password
		if cfg.Plugin != "" {
			m["plugin"] = cfg.Plugin
			if len(cfg.PluginOpts) > 0 {
				m["plugin-opts"] = cfg.PluginOpts
			}
		}

	case "hysteria2":
		m["password"] = cfg.Password
		if cfg.SNI != "" {
			m["sni"] = cfg.SNI
		}
		if len(cfg.ALPN) > 0 {
			m["alpn"] = cfg.ALPN
		}
		if cfg.SkipCertVerify {
			m["skip-cert-verify"] = true
		}
		if cfg.Obfs != "" {
			m["obfs"] = cfg.Obfs
			if cfg.ObfsPassword != "" {
				m["obfs-password"] = cfg.ObfsPassword
			}
		}
		if cfg.Ports != "" {
			m["ports"] = cfg.Ports
		}
		if cfg.UpMbps > 0 {
			m["up"] = fmt.Sprintf("%d Mbps", cfg.UpMbps)
		}
		if cfg.DownMbps > 0 {
			m["down"] = fmt.Sprintf("%d Mbps", cfg.DownMbps)
		}

	case "tuic":
		m["uuid"] = cfg.UUID
		m["password"] = cfg.Password
		if cfg.SNI != "" {
			m["sni"] = cfg.SNI
		}
		if len(cfg.ALPN) > 0 {
			m["alpn"] = cfg.ALPN
		}
		if cfg.SkipCertVerify {
			m["skip-cert-verify"] = true
		}
		if cfg.CongestionControl != "" {
			m["congestion-controller"] = cfg.CongestionControl
		}
		if cfg.UDPRelayMode != "" {
			m["udp-relay-mode"] = cfg.UDPRelayMode
		}

	case "socks5":
		if cfg.Username != "" {
			m["username"] = cfg.Username
		}
		if cfg.Password != "" {
			m["password"] = cfg.Password
		}
		if cfg.TLS {
			m["tls"] = true
			if cfg.SkipCertVerify {
				m["skip-cert-verify"] = true
			}
		}

	case "http":
		if cfg.Username != "" {
			m["username"] = cfg.Username
		}
		if cfg.Password != "" {
			m["password"] = cfg.Password
		}
		if cfg.TLS {
			m["tls"] = true
			if cfg.SNI != "" {
				m["sni"] = cfg.SNI
			}
			if cfg.SkipCertVerify {
				m["skip-cert-verify"] = true
			}
		}
	}

	return m
}

func mihomoNetwork(net string) string {
	if net == "httpupgrade" {
		return "ws"
	}
	return net
}

func attachMihomoTransport(m map[string]any, cfg model.CanonicalNodeConfig) {
	switch cfg.Network {
	case "ws", "httpupgrade":
		ws := map[string]any{}
		if cfg.Network == "httpupgrade" {
			ws["v2ray-http-upgrade"] = true
		}
		if cfg.Path != "" {
			ws["path"] = cfg.Path
		}
		hdrs := map[string]string{}
		for k, v := range cfg.Headers {
			hdrs[k] = v
		}
		if cfg.Host != "" {
			hdrs["Host"] = cfg.Host
		}
		if len(hdrs) > 0 {
			ws["headers"] = hdrs
		}
		if len(ws) > 0 {
			m["ws-opts"] = ws
		}
	case "grpc":
		if cfg.ServiceName != "" {
			m["grpc-opts"] = map[string]any{"grpc-service-name": cfg.ServiceName}
		}
	case "h2":
		h2 := map[string]any{}
		if cfg.Path != "" {
			h2["path"] = cfg.Path
		}
		if cfg.Host != "" {
			h2["host"] = []string{cfg.Host}
		}
		if len(h2) > 0 {
			m["h2-opts"] = h2
		}
	}
}

// --- Sing-box JSON Emitter ---

func emitSingboxJSON(
	tpl model.UserBaseTemplate,
	listeners []model.UserListener,
	nodes []*resolvedNode,
	groups []*resolvedGroup,
	resolveTarget func(string, uint, string) string,
	addWarning func(string),
) (string, error) {
	doc := map[string]any{
		"log": map[string]any{
			"level":     "info",
			"timestamp": true,
		},
	}

	if tpl.EnableDNS {
		doc["dns"] = map[string]any{
			"servers": []map[string]any{
				{"tag": "remote", "address": "https://1.1.1.1/dns-query"},
				{"tag": "local", "address": "223.5.5.5", "detour": "direct"},
			},
			"final": "remote",
		}
	}

	// Inbounds (with unique tag disambiguation)
	inbounds := make([]map[string]any, 0, len(listeners)+2)
	routeRules := make([]map[string]any, 0, len(listeners)+len(tpl.CustomRules)+1)
	usedInboundTags := map[string]bool{}

	if tpl.EnableMixed {
		listenAddr := "127.0.0.1"
		if tpl.AllowLan {
			listenAddr = "0.0.0.0"
		}
		usedInboundTags["mixed-in"] = true
		inbounds = append(inbounds, map[string]any{
			"type":        "mixed",
			"tag":         "mixed-in",
			"listen":      listenAddr,
			"listen_port": tpl.MixedPort,
		})
	}
	if tpl.EnableTUN {
		usedInboundTags["tun-in"] = true
		inbounds = append(inbounds, map[string]any{
			"type":         "tun",
			"tag":          "tun-in",
			"address":      []string{"172.19.0.1/30"},
			"auto_route":   true,
			"strict_route": true,
		})
	}

	for _, l := range listeners {
		baseTag := strings.TrimSpace(l.Name)
		if baseTag == "" {
			baseTag = fmt.Sprintf("in-%s-%d", l.Protocol, l.Port)
		}
		tag := baseTag
		if usedInboundTags[tag] {
			tag = fmt.Sprintf("%s-%d", baseTag, l.Port)
		}
		for cnt := 2; usedInboundTags[tag]; cnt++ {
			tag = fmt.Sprintf("%s-%d", baseTag, cnt)
		}
		usedInboundTags[tag] = true
		if tpl.EnableMixed && l.Port == tpl.MixedPort {
			addWarning(fmt.Sprintf("监听器 [%s] 端口 %d 与默认 Mixed 端口冲突", tag, l.Port))
		}

		listenAddr := strings.TrimSpace(l.ListenAddr)
		var inb map[string]any
		switch l.Protocol {
		case "vless":
			cfg := l.ParseConfig()
			if listenAddr == "" {
				listenAddr = "0.0.0.0"
			}
			inb = map[string]any{
				"tag":         tag,
				"type":        "vless",
				"listen":      listenAddr,
				"listen_port": l.Port,
				"users": []map[string]any{
					{
						"name": l.Username,
						"uuid": cfg.UUID,
					},
				},
			}
			if cfg.TransportType == "ws" {
				path := strings.TrimSpace(cfg.TransportPath)
				if path == "" {
					path = "/ws"
				}
				inb["transport"] = map[string]any{
					"type": "ws",
					"path": path,
				}
			}
			if cfg.TLSEnabled {
				inb["tls"] = map[string]any{
					"enabled":          true,
					"certificate_path": cfg.CertPath,
					"key_path":         cfg.KeyPath,
				}
			}
		case "hysteria2":
			cfg := l.ParseConfig()
			if listenAddr == "" {
				listenAddr = "0.0.0.0"
			}
			userObj := map[string]any{
				"password": l.Password,
			}
			if strings.TrimSpace(l.Username) != "" {
				userObj["name"] = strings.TrimSpace(l.Username)
			}
			inb = map[string]any{
				"tag":         tag,
				"type":        "hysteria2",
				"listen":      listenAddr,
				"listen_port": l.Port,
				"users":       []map[string]any{userObj},
				"tls": map[string]any{
					"enabled":          true,
					"alpn":             "h3",
					"certificate_path": cfg.CertPath,
					"key_path":         cfg.KeyPath,
				},
			}
			if strings.TrimSpace(cfg.ObfsPassword) != "" {
				inb["obfs"] = map[string]any{
					"type":     "salamander",
					"password": strings.TrimSpace(cfg.ObfsPassword),
				}
			}
			if strings.TrimSpace(cfg.MasqueradeURL) != "" {
				inb["masquerade"] = map[string]any{
					"type":         "proxy",
					"url":          strings.TrimSpace(cfg.MasqueradeURL),
					"rewrite_host": true,
				}
			}
		default:
			inb = map[string]any{
				"type":        l.Protocol,
				"tag":         tag,
				"listen_port": l.Port,
			}
			if listenAddr != "" {
				inb["listen"] = listenAddr
			}
			if l.Username != "" || l.Password != "" {
				inb["users"] = []map[string]string{
					{"username": l.Username, "password": l.Password},
				}
			}
		}
		inbounds = append(inbounds, inb)
		targetTag := resolveTarget(l.TargetType, l.TargetID, "singbox")
		if targetTag == "reject" {
			// Sing-box 1.11+/1.12+ uses route rule action "reject" instead of removed "block" outbound
			routeRules = append(routeRules, map[string]any{
				"inbound": []string{tag},
				"action":  "reject",
			})
		} else {
			routeRules = append(routeRules, map[string]any{
				"inbound":  []string{tag},
				"outbound": targetTag,
			})
		}
	}
	doc["inbounds"] = inbounds

	// Outbounds: groups + nodes + direct (no deprecated "block" outbound for Sing-box 1.12+ compatibility)
	outbounds := make([]map[string]any, 0, len(groups)+len(nodes)+1)

	for _, rg := range groups {
		members := rg.Members
		if len(members) == 0 {
			members = []string{"direct"}
		}
		testURL := rg.Group.TestURL
		if testURL == "" {
			testURL = "https://www.gstatic.com/generate_204"
		}
		interval := rg.Group.TestInterval
		if interval <= 0 {
			interval = 300
		}
		intervalStr := fmt.Sprintf("%ds", interval)
		if interval%60 == 0 {
			intervalStr = fmt.Sprintf("%dm", interval/60)
		}

		ob := map[string]any{
			"tag":       rg.ExportName,
			"outbounds": members,
		}
		switch rg.Group.Strategy {
		case "select":
			ob["type"] = "selector"
		case "url-test":
			ob["type"] = "urltest"
			ob["url"] = testURL
			ob["interval"] = intervalStr
			tol := rg.Group.Tolerance
			if tol <= 0 {
				tol = 50
			}
			ob["tolerance"] = tol
		case "fallback":
			ob["type"] = "urltest"
			ob["url"] = testURL
			ob["interval"] = intervalStr
			ob["tolerance"] = 300
			addWarning(fmt.Sprintf("Sing-box 策略兼容: 节点组 [%s] 的 fallback 策略已自动降级为 urltest(tolerance=300ms)", rg.ExportName))
		case "load-balance":
			ob["type"] = "urltest"
			ob["url"] = testURL
			ob["interval"] = intervalStr
			tol := rg.Group.Tolerance
			if tol <= 0 {
				tol = 50
			}
			ob["tolerance"] = tol
			addWarning(fmt.Sprintf("Sing-box 策略兼容: 节点组 [%s] 的 load-balance 策略已自动降级为 urltest", rg.ExportName))
		default:
			ob["type"] = "selector"
		}
		outbounds = append(outbounds, ob)
	}

	for _, rn := range nodes {
		outbounds = append(outbounds, buildSingboxOutbound(rn.ExportName, rn.Node.Protocol, rn.Node.Server, rn.Node.Port, rn.Config))
	}

	outbounds = append(outbounds,
		map[string]any{"type": "direct", "tag": "direct"},
	)
	doc["outbounds"] = outbounds

	// Parse simple custom rules (DOMAIN-SUFFIX,xxx,TARGET / DOMAIN,xxx,TARGET / IP-CIDR,xxx,TARGET)
	for _, r := range tpl.CustomRules {
		parts := strings.Split(strings.TrimSpace(r), ",")
		if len(parts) < 3 {
			continue
		}
		rType := strings.ToUpper(strings.TrimSpace(parts[0]))
		rVal := strings.TrimSpace(parts[1])
		rTarget := strings.TrimSpace(parts[2])
		isReject := strings.EqualFold(rTarget, "REJECT")
		if strings.EqualFold(rTarget, "DIRECT") {
			rTarget = "direct"
		}
		rule := map[string]any{}
		switch rType {
		case "DOMAIN-SUFFIX":
			rule["domain_suffix"] = []string{rVal}
		case "DOMAIN":
			rule["domain"] = []string{rVal}
		case "DOMAIN-KEYWORD":
			rule["domain_keyword"] = []string{rVal}
		case "IP-CIDR", "IP-CIDR6":
			rule["ip_cidr"] = []string{rVal}
		default:
			continue
		}
		if isReject {
			rule["action"] = "reject"
		} else {
			rule["outbound"] = rTarget
		}
		routeRules = append(routeRules, rule)
	}

	finalTarget := resolveTarget(tpl.DefaultTargetType, tpl.DefaultTargetID, "singbox")
	if finalTarget == "reject" {
		routeRules = append(routeRules, map[string]any{"action": "reject"})
		finalTarget = "direct"
	}

	doc["route"] = map[string]any{
		"rules": routeRules,
		"final": finalTarget,
	}

	// Optional Raw JSON override merge
	if strings.TrimSpace(tpl.RawSingboxOverride) != "" {
		var override map[string]any
		if err := json.Unmarshal([]byte(tpl.RawSingboxOverride), &override); err != nil {
			addWarning(fmt.Sprintf("Sing-box Raw JSON 覆写解析失败，已忽略: %v", err))
		} else {
			deepMerge(doc, override)
		}
	}

	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return "", fmt.Errorf("encode singbox json: %w", err)
	}
	return string(b) + "\n", nil
}

func buildSingboxOutbound(tag, protocol, server string, port int, cfg model.CanonicalNodeConfig) map[string]any {
	sbType := protocol
	switch protocol {
	case "ss":
		sbType = "shadowsocks"
	case "socks5":
		sbType = "socks"
	}

	ob := map[string]any{
		"type":        sbType,
		"tag":         tag,
		"server":      server,
		"server_port": port,
	}

	switch protocol {
	case "vless":
		ob["uuid"] = cfg.UUID
		if cfg.Flow != "" {
			ob["flow"] = cfg.Flow
		}
		attachSingboxTLS(ob, cfg, false)
		attachSingboxTransport(ob, cfg)

	case "vmess":
		ob["uuid"] = cfg.UUID
		ob["alter_id"] = cfg.AlterID
		sec := cfg.Method
		if sec == "" {
			sec = "auto"
		}
		ob["security"] = sec
		attachSingboxTLS(ob, cfg, false)
		attachSingboxTransport(ob, cfg)

	case "trojan":
		ob["password"] = cfg.Password
		attachSingboxTLS(ob, cfg, true)
		attachSingboxTransport(ob, cfg)

	case "ss":
		ob["method"] = cfg.Method
		ob["password"] = cfg.Password
		if cfg.Plugin != "" {
			ob["plugin"] = cfg.Plugin
			if len(cfg.PluginOpts) > 0 {
				keys := make([]string, 0, len(cfg.PluginOpts))
				for k := range cfg.PluginOpts {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				pairs := make([]string, 0, len(keys))
				for _, k := range keys {
					v := cfg.PluginOpts[k]
					if b, ok := v.(bool); ok && b {
						pairs = append(pairs, k)
					} else {
						pairs = append(pairs, fmt.Sprintf("%s=%v", k, v))
					}
				}
				ob["plugin_opts"] = strings.Join(pairs, ";")
			}
		}

	case "hysteria2":
		ob["password"] = cfg.Password
		if cfg.UpMbps > 0 {
			ob["up_mbps"] = cfg.UpMbps
		}
		if cfg.DownMbps > 0 {
			ob["down_mbps"] = cfg.DownMbps
		}
		if cfg.Obfs != "" {
			ob["obfs"] = map[string]any{
				"type":     cfg.Obfs,
				"password": cfg.ObfsPassword,
			}
		}
		if strings.TrimSpace(cfg.Ports) != "" {
			var sPorts []string
			for _, part := range strings.Split(cfg.Ports, ",") {
				part = strings.TrimSpace(part)
				if part == "" {
					continue
				}
				if strings.Contains(part, "-") {
					sPorts = append(sPorts, strings.Replace(part, "-", ":", 1))
				} else {
					sPorts = append(sPorts, part+":"+part)
				}
			}
			if len(sPorts) > 0 {
				ob["server_ports"] = sPorts
			}
		}
		attachSingboxTLS(ob, cfg, true)

	case "tuic":
		ob["uuid"] = cfg.UUID
		ob["password"] = cfg.Password
		if cfg.CongestionControl != "" {
			ob["congestion_control"] = cfg.CongestionControl
		}
		if cfg.UDPRelayMode != "" {
			ob["udp_relay_mode"] = cfg.UDPRelayMode
		}
		attachSingboxTLS(ob, cfg, true)

	case "socks5":
		ob["version"] = "5"
		if cfg.Username != "" {
			ob["username"] = cfg.Username
		}
		if cfg.Password != "" {
			ob["password"] = cfg.Password
		}

	case "http":
		if cfg.Username != "" {
			ob["username"] = cfg.Username
		}
		if cfg.Password != "" {
			ob["password"] = cfg.Password
		}
		if cfg.TLS {
			attachSingboxTLS(ob, cfg, true)
		}
	}

	return ob
}

func attachSingboxTLS(ob map[string]any, cfg model.CanonicalNodeConfig, forceTLS bool) {
	if !forceTLS && !cfg.TLS && cfg.RealityPublicKey == "" {
		return
	}
	tlsObj := map[string]any{
		"enabled": true,
	}
	if cfg.SNI != "" {
		tlsObj["server_name"] = cfg.SNI
	}
	if len(cfg.ALPN) > 0 {
		tlsObj["alpn"] = cfg.ALPN
	}
	if cfg.SkipCertVerify {
		tlsObj["insecure"] = true
	}
	if cfg.Fingerprint != "" {
		tlsObj["utls"] = map[string]any{
			"enabled":     true,
			"fingerprint": cfg.Fingerprint,
		}
	}
	if cfg.RealityPublicKey != "" {
		rObj := map[string]any{
			"enabled":    true,
			"public_key": cfg.RealityPublicKey,
		}
		if cfg.RealityShortID != "" {
			rObj["short_id"] = cfg.RealityShortID
		}
		tlsObj["reality"] = rObj
	}
	ob["tls"] = tlsObj
}

func attachSingboxTransport(ob map[string]any, cfg model.CanonicalNodeConfig) {
	switch cfg.Network {
	case "ws":
		tr := map[string]any{"type": "ws"}
		if cfg.Path != "" {
			tr["path"] = cfg.Path
		}
		hdrs := map[string]string{}
		for k, v := range cfg.Headers {
			hdrs[k] = v
		}
		if cfg.Host != "" {
			hdrs["Host"] = cfg.Host
		}
		if len(hdrs) > 0 {
			tr["headers"] = hdrs
		}
		ob["transport"] = tr
	case "grpc":
		tr := map[string]any{"type": "grpc"}
		if cfg.ServiceName != "" {
			tr["service_name"] = cfg.ServiceName
		}
		ob["transport"] = tr
	case "h2":
		tr := map[string]any{"type": "http"}
		if cfg.Path != "" {
			tr["path"] = cfg.Path
		}
		if cfg.Host != "" {
			tr["host"] = []string{cfg.Host}
		}
		ob["transport"] = tr
	case "httpupgrade":
		tr := map[string]any{"type": "httpupgrade"}
		if cfg.Path != "" {
			tr["path"] = cfg.Path
		}
		if cfg.Host != "" {
			tr["host"] = cfg.Host
		}
		ob["transport"] = tr
	}
}

func deepMerge(dst, src map[string]any) {
	for k, sv := range src {
		if sm, ok := sv.(map[string]any); ok {
			if dm, ok2 := dst[k].(map[string]any); ok2 {
				deepMerge(dm, sm)
				continue
			}
		}
		dst[k] = sv
	}
}

// --- URI List Emitter (Shadowrocket / V2Ray) ---

func emitURIList(nodes []*resolvedNode, encodeBase64 bool, addWarning func(string)) (string, error) {
	lines := make([]string, 0, len(nodes))
	for _, rn := range nodes {
		uri, err := buildNodeURI(rn.ExportName, rn.Node.Protocol, rn.Node.Server, rn.Node.Port, rn.Config)
		if err != nil {
			if addWarning != nil {
				addWarning(fmt.Sprintf("节点 %s 无法序列化为 URI（%v），已跳过", rn.ExportName, err))
			}
			continue
		}
		lines = append(lines, uri)
	}
	raw := strings.Join(lines, "\n")
	if !encodeBase64 {
		return raw, nil
	}
	return base64.StdEncoding.EncodeToString([]byte(raw)), nil
}

func buildNodeURI(name, protocol, server string, port int, cfg model.CanonicalNodeConfig) (string, error) {
	p := parser.NormalizeProtocol(protocol)
	hostPort := net.JoinHostPort(server, strconv.Itoa(port))

	switch p {
	case "vless":
		q := url.Values{}
		if cfg.Encryption != "" {
			q.Set("encryption", cfg.Encryption)
		} else {
			q.Set("encryption", "none")
		}
		if cfg.Flow != "" {
			q.Set("flow", cfg.Flow)
		}
		netType := cfg.Network
		if netType == "" {
			netType = "tcp"
		}
		q.Set("type", netType)
		attachURITransport(q, cfg)
		if cfg.RealityPublicKey != "" {
			q.Set("security", "reality")
			q.Set("pbk", cfg.RealityPublicKey)
			if cfg.RealityShortID != "" {
				q.Set("sid", cfg.RealityShortID)
			}
		} else if cfg.TLS {
			q.Set("security", "tls")
		} else {
			q.Set("security", "none")
		}
		attachURITLS(q, cfg, "allowInsecure")
		return formatStandardURI("vless", url.User(cfg.UUID), hostPort, q, name), nil

	case "vmess":
		netType := cfg.Network
		if netType == "" {
			netType = "tcp"
		}
		scy := cfg.Method
		if scy == "" {
			scy = "auto"
		}
		path := cfg.Path
		if netType == "grpc" && path == "" && cfg.ServiceName != "" {
			path = cfg.ServiceName
		}
		tlsVal := ""
		if cfg.TLS {
			tlsVal = "tls"
		}
		payload := map[string]any{
			"v":    "2",
			"ps":   name,
			"add":  server,
			"port": strconv.Itoa(port),
			"id":   cfg.UUID,
			"aid":  cfg.AlterID,
			"scy":  scy,
			"net":  netType,
			"type": "none",
			"host": cfg.Host,
			"path": path,
			"tls":  tlsVal,
		}
		if cfg.SNI != "" {
			payload["sni"] = cfg.SNI
		}
		if len(cfg.ALPN) > 0 {
			payload["alpn"] = strings.Join(cfg.ALPN, ",")
		}
		if cfg.Fingerprint != "" {
			payload["fp"] = cfg.Fingerprint
		}
		if cfg.SkipCertVerify {
			payload["skip-cert-verify"] = true
		}
		b, err := json.Marshal(payload)
		if err != nil {
			return "", err
		}
		return "vmess://" + base64.StdEncoding.EncodeToString(b), nil

	case "trojan":
		q := url.Values{}
		if cfg.Network != "" && cfg.Network != "tcp" {
			q.Set("type", cfg.Network)
		}
		attachURITransport(q, cfg)
		attachURITLS(q, cfg, "allowInsecure")
		return formatStandardURI("trojan", url.User(cfg.Password), hostPort, q, name), nil

	case "ss":
		cred := base64.RawURLEncoding.EncodeToString([]byte(cfg.Method + ":" + cfg.Password))
		q := url.Values{}
		if cfg.Plugin != "" {
			q.Set("plugin", cfg.Plugin)
		}
		u := url.URL{
			Scheme:   "ss",
			User:     url.User(cred),
			Host:     hostPort,
			RawQuery: q.Encode(),
		}
		return u.String() + "#" + url.PathEscape(name), nil

	case "hysteria2":
		q := url.Values{}
		attachURITLS(q, cfg, "insecure")
		if cfg.Obfs != "" {
			q.Set("obfs", cfg.Obfs)
			if cfg.ObfsPassword != "" {
				q.Set("obfs-password", cfg.ObfsPassword)
			}
		}
		if cfg.Ports != "" {
			q.Set("mport", cfg.Ports)
		}
		if cfg.UpMbps > 0 {
			q.Set("up", strconv.Itoa(cfg.UpMbps))
		}
		if cfg.DownMbps > 0 {
			q.Set("down", strconv.Itoa(cfg.DownMbps))
		}
		var user *url.Userinfo
		if idx := strings.Index(cfg.Password, ":"); idx >= 0 {
			user = url.UserPassword(cfg.Password[:idx], cfg.Password[idx+1:])
		} else {
			user = url.User(cfg.Password)
		}
		return formatStandardURI("hysteria2", user, hostPort, q, name), nil

	case "tuic":
		q := url.Values{}
		attachURITLS(q, cfg, "allow_insecure")
		if cfg.CongestionControl != "" {
			q.Set("congestion_control", cfg.CongestionControl)
		}
		if cfg.UDPRelayMode != "" {
			q.Set("udp_relay_mode", cfg.UDPRelayMode)
		}
		var user *url.Userinfo
		if cfg.Password != "" {
			user = url.UserPassword(cfg.UUID, cfg.Password)
		} else {
			user = url.User(cfg.UUID)
		}
		return formatStandardURI("tuic", user, hostPort, q, name), nil

	case "socks5":
		var user *url.Userinfo
		if cfg.Username != "" || cfg.Password != "" {
			user = url.UserPassword(cfg.Username, cfg.Password)
		}
		return formatStandardURI("socks5", user, hostPort, nil, name), nil

	case "http":
		scheme := "http"
		if cfg.TLS {
			scheme = "https"
		}
		var user *url.Userinfo
		if cfg.Username != "" || cfg.Password != "" {
			user = url.UserPassword(cfg.Username, cfg.Password)
		}
		return formatStandardURI(scheme, user, hostPort, nil, name), nil

	default:
		return "", fmt.Errorf("不支持的协议 %s", protocol)
	}
}

func formatStandardURI(scheme string, user *url.Userinfo, hostPort string, q url.Values, name string) string {
	u := url.URL{
		Scheme: scheme,
		User:   user,
		Host:   hostPort,
	}
	if len(q) > 0 {
		u.RawQuery = q.Encode()
	}
	return u.String() + "#" + url.PathEscape(name)
}

func attachURITransport(q url.Values, cfg model.CanonicalNodeConfig) {
	if cfg.Host != "" {
		q.Set("host", cfg.Host)
	}
	if cfg.Path != "" {
		q.Set("path", cfg.Path)
	}
	if cfg.ServiceName != "" {
		q.Set("serviceName", cfg.ServiceName)
	}
}

func attachURITLS(q url.Values, cfg model.CanonicalNodeConfig, insecureKey string) {
	if cfg.SNI != "" {
		q.Set("sni", cfg.SNI)
	}
	if len(cfg.ALPN) > 0 {
		q.Set("alpn", strings.Join(cfg.ALPN, ","))
	}
	if cfg.Fingerprint != "" {
		q.Set("fp", cfg.Fingerprint)
	}
	if cfg.SkipCertVerify {
		q.Set(insecureKey, "1")
	}
}
