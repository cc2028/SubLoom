package compiler

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"backend/internal/model"
	"backend/internal/parser"

	"gopkg.in/yaml.v3"
)

func TestCompileDualKernelPipeline(t *testing.T) {
	sub1 := uint(1)
	subs := []model.Subscription{
		{ID: 1, Name: "AirportA", NamePrefix: "[机场A] "},
	}

	// Node 1 (manual) and Node 2 (sub) share exact same endpoint -> dedup should keep Node 1 (manual priority)
	// Node 3 and Node 4 have identical name "香港 01" but different servers -> disambiguation should add " #2"
	// Node 5 is US node not referenced by any listener -> tree-shaking should drop it
	n1 := model.Node{ID: 1, Name: "香港 01", Protocol: "vless", Server: "hk1.example.com", Port: 443, AutoRegion: "HK", Enabled: true}
	n1.SetConfig(model.CanonicalNodeConfig{UUID: "u1", TLS: true, SNI: "hk1.example.com", RealityPublicKey: "pk1", RealityShortID: "sid1", Flow: "xtls-rprx-vision"})

	n2 := model.Node{ID: 2, SubscriptionID: &sub1, Name: "香港 01-dup", Protocol: "vless", Server: "hk1.example.com", Port: 443, AutoRegion: "HK", Enabled: true}
	n2.SetConfig(model.CanonicalNodeConfig{UUID: "u1", TLS: true, SNI: "hk1.example.com", RealityPublicKey: "pk1", RealityShortID: "sid1", Flow: "xtls-rprx-vision"})

	n3 := model.Node{ID: 3, SubscriptionID: &sub1, Name: "香港 01", Protocol: "trojan", Server: "hk2.example.com", Port: 443, AutoRegion: "HK", Enabled: true}
	n3.SetConfig(model.CanonicalNodeConfig{Password: "p2", TLS: true, SNI: "hk2.example.com"})

	n4 := model.Node{ID: 4, SubscriptionID: &sub1, Name: "香港 01", Protocol: "ss", Server: "hk3.example.com", Port: 8388, AutoRegion: "HK", Enabled: true}
	n4.SetConfig(model.CanonicalNodeConfig{Method: "aes-256-gcm", Password: "p3"})

	n5 := model.Node{ID: 5, Name: "美国 01", Protocol: "hysteria2", Server: "us1.example.com", Port: 8443, AutoRegion: "US", Enabled: true}
	n5.SetConfig(model.CanonicalNodeConfig{Password: "hy2pass", SNI: "us1.example.com"})

	gHK := model.NodeGroup{ID: 1, Name: "🇭🇰 香港-自动", Strategy: "url-test", RegionHint: "HK", TestURL: "https://www.gstatic.com/generate_204", TestInterval: 300, Tolerance: 50}
	gHK.SetMatchRules(model.GroupMatchRules{Regions: []string{"HK"}})

	gLB := model.NodeGroup{ID: 2, Name: "🇭🇰 香港-负载", Strategy: "load-balance", RegionHint: "HK", LBStrategy: "consistent-hashing"}
	gLB.SetMatchRules(model.GroupMatchRules{Regions: []string{"HK"}})

	gUS := model.NodeGroup{ID: 3, Name: "🇺🇸 美国-自动", Strategy: "url-test", RegionHint: "US"}
	gUS.SetMatchRules(model.GroupMatchRules{Regions: []string{"US"}})

	profile := model.User{
		ID:               1,
		Name:             "My Pool",
		ShortID:          "mypool",
		Enabled:          true,
		DedupEnabled:     true,
		TreeShakeEnabled: true,
	}
	profile.SetBaseTemplate(model.UserBaseTemplate{
		EnableDNS:         true,
		DefaultTargetType: "direct",
	})

	listeners := []model.UserListener{
		{ID: 1, UserID: 1, Name: "mixed-hk-10801", Protocol: "mixed", ListenAddr: "127.0.0.1", Port: 10801, Username: "hk", Password: "sec", TargetType: "group", TargetID: 1, Enabled: true},
		{ID: 2, UserID: 1, Name: "mixed-lb-10802", Protocol: "mixed", ListenAddr: "127.0.0.1", Port: 10802, TargetType: "group", TargetID: 2, Enabled: true},
	}

	input := CompileInput{
		User:       profile,
		Listeners:     listeners,
		Nodes:         []model.Node{n1, n2, n3, n4, n5},
		Subscriptions: subs,
		Groups:        []model.NodeGroup{gHK, gLB, gUS},
		Target:        "mihomo",
	}

	// 1. Mihomo YAML compile
	mRes, err := Compile(input)
	if err != nil {
		t.Fatalf("Compile mihomo error: %v", err)
	}
	if mRes.DedupRemovedCount != 1 {
		t.Errorf("expected 1 deduped node, got %d", mRes.DedupRemovedCount)
	}
	// Tree-shaken: US node & US group must be omitted, leaving 3 HK nodes and 2 HK groups
	if mRes.NodeCount != 3 || mRes.GroupCount != 2 || mRes.ListenerCount != 2 {
		t.Errorf("unexpected counts: nodes=%d groups=%d listeners=%d", mRes.NodeCount, mRes.GroupCount, mRes.ListenerCount)
	}
	if !strings.Contains(mRes.Content, "[机场A] 香港 01 #2") {
		t.Errorf("expected disambiguated name '[机场A] 香港 01 #2' in yaml:\n%s", mRes.Content)
	}
	if strings.Contains(mRes.Content, "美国 01") {
		t.Errorf("tree-shaking failed: unreferenced US node appeared in output")
	}

	// Verify valid YAML structure
	var parsedYAML map[string]any
	if err := yaml.Unmarshal([]byte(mRes.Content), &parsedYAML); err != nil {
		t.Fatalf("generated Mihomo YAML is invalid: %v", err)
	}

	// 2. Sing-box JSON compile
	input.Target = "singbox"
	sbRes, err := Compile(input)
	if err != nil {
		t.Fatalf("Compile singbox error: %v", err)
	}
	if len(sbRes.Warnings) == 0 {
		t.Errorf("expected downgrade warning for load-balance in singbox")
	}
	var parsedJSON map[string]any
	if err := json.Unmarshal([]byte(sbRes.Content), &parsedJSON); err != nil {
		t.Fatalf("generated Sing-box JSON is invalid: %v", err)
	}
	inbounds, ok := parsedJSON["inbounds"].([]any)
	if !ok || len(inbounds) != 3 {
		t.Fatalf("expected 3 singbox inbounds (mixed-in + 2 listeners), got %v", parsedJSON["inbounds"])
	}
	route := parsedJSON["route"].(map[string]any)
	rules := route["rules"].([]any)
	if len(rules) != 2 {
		t.Fatalf("expected 2 route rules binding listeners, got %d", len(rules))
	}
}

func TestCompileEmptyGroupFallbackAndRawOverrides(t *testing.T) {
	emptyGroup := model.NodeGroup{ID: 1, Name: "空节点组", Strategy: "fallback"}
	emptyGroup.SetMatchRules(model.GroupMatchRules{Regions: []string{"AQ"}})

	profile := model.User{
		ID:               1,
		Name:             "FallbackTest",
		ShortID:          "fbtest",
		Enabled:          true,
		DedupEnabled:     true,
		TreeShakeEnabled: true,
	}
	profile.SetBaseTemplate(model.UserBaseTemplate{
		EnableDNS:          true,
		DefaultTargetType:  "group",
		DefaultTargetID:    1,
		CustomRules:        []string{"DOMAIN-SUFFIX,cn,DIRECT"},
		RawMihomoOverride:  "ipv6: false\nexternal-controller: 127.0.0.1:9090\n",
		RawSingboxOverride: `{"experimental":{"cache_file":{"enabled":true}}}`,
	})

	// Mihomo
	mRes, err := Compile(CompileInput{
		User: profile,
		Groups:  []model.NodeGroup{emptyGroup},
		Target:  "mihomo",
	})
	if err != nil {
		t.Fatalf("Compile mihomo error: %v", err)
	}
	if !strings.Contains(mRes.Content, "DIRECT") || !strings.Contains(mRes.Content, "external-controller: 127.0.0.1:9090") {
		t.Fatalf("expected DIRECT fallback and raw yaml merge, got:\n%s", mRes.Content)
	}
	if len(mRes.Warnings) == 0 {
		t.Errorf("expected warning for empty group fallback")
	}

	// Sing-box
	sbRes, err := Compile(CompileInput{
		User: profile,
		Groups:  []model.NodeGroup{emptyGroup},
		Target:  "singbox",
	})
	if err != nil {
		t.Fatalf("Compile singbox error: %v", err)
	}
	if !strings.Contains(sbRes.Content, `"cache_file"`) || !strings.Contains(sbRes.Content, `"domain_suffix"`) {
		t.Fatalf("expected raw json merge and custom rule translation, got:\n%s", sbRes.Content)
	}
	if len(sbRes.Warnings) < 2 {
		t.Errorf("expected both empty-group and fallback-downgrade warnings, got %v", sbRes.Warnings)
	}
}

func TestCompileRegressionWarningsRejectActionAndCustomRuleTreeShake(t *testing.T) {
	nHK := model.Node{ID: 1, Name: "HK-HTTPUpgrade", Protocol: "vless", Server: "hk.example.com", Port: 443, AutoRegion: "HK", Enabled: true}
	nHK.SetConfig(model.CanonicalNodeConfig{UUID: "u1", TLS: true, Network: "httpupgrade", Path: "/up", Host: "hk.example.com"})

	nHY := model.Node{ID: 2, Name: "JP-HY2-Hop", Protocol: "hysteria2", Server: "jp.example.com", Port: 443, AutoRegion: "JP", Enabled: true}
	nHY.SetConfig(model.CanonicalNodeConfig{Password: "pw", Ports: "20000-30000", SNI: "jp.example.com"})

	nSS := model.Node{ID: 3, Name: "SG-SS-Plugin", Protocol: "ss", Server: "sg.example.com", Port: 8388, AutoRegion: "SG", Enabled: true}
	nSS.SetConfig(model.CanonicalNodeConfig{Method: "aes-256-gcm", Password: "sp", Plugin: "obfs-local", PluginOpts: map[string]any{"obfs": "http", "obfs-host": "example.com"}})

	gRuleOnly := model.NodeGroup{ID: 10, Name: "CustomRuleGroup", Strategy: "select"}
	gRuleOnly.SetMatchRules(model.GroupMatchRules{MatchAll: true})

	profile := model.User{
		ID:               1,
		Name:             "RegTest",
		ShortID:          "reg01",
		Enabled:          true,
		DedupEnabled:     true,
		TreeShakeEnabled: true,
	}
	profile.SetBaseTemplate(model.UserBaseTemplate{
		EnableMixed:       true,
		MixedPort:         7890,
		EnableDNS:         true,
		DefaultTargetType: "reject",
		CustomRules: []string{
			"DOMAIN-SUFFIX,google.com,CustomRuleGroup",
			"DOMAIN-SUFFIX,ads.example.com,REJECT",
		},
	})

	// Listeners: 2 duplicate names ("dup"), 1 pointing to deleted group #999 (must warn!), 1 reject listener
	listeners := []model.UserListener{
		{ID: 1, UserID: 1, Name: "dup", Protocol: "mixed", ListenAddr: "127.0.0.1", Port: 10801, TargetType: "group", TargetID: 999, Enabled: true},
		{ID: 2, UserID: 1, Name: "dup", Protocol: "mixed", ListenAddr: "127.0.0.1", Port: 10802, TargetType: "reject", Enabled: true},
	}

	// 1. Mihomo compile checks
	mRes, err := Compile(CompileInput{
		User:   profile,
		Listeners: listeners,
		Nodes:     []model.Node{nHK, nHY, nSS},
		Groups:    []model.NodeGroup{gRuleOnly},
		Target:    "mihomo",
	})
	if err != nil {
		t.Fatalf("Compile mihomo error: %v", err)
	}
	// Must preserve warning for missing group #999 (previously dropped!)
	foundMissingWarn := false
	for _, w := range mRes.Warnings {
		if strings.Contains(w, "#999") {
			foundMissingWarn = true
		}
	}
	if !foundMissingWarn {
		t.Errorf("expected warning for missing group #999, got %v", mRes.Warnings)
	}
	// Tree-shaking must keep CustomRuleGroup and all 3 nodes referenced via CustomRules
	if mRes.GroupCount != 1 || mRes.NodeCount != 3 {
		t.Errorf("expected CustomRuleGroup (1 group, 3 nodes) kept by tree-shaker, got groups=%d nodes=%d", mRes.GroupCount, mRes.NodeCount)
	}
	if !strings.Contains(mRes.Content, "v2ray-http-upgrade: true") {
		t.Errorf("expected Mihomo v2ray-http-upgrade for httpupgrade transport:\n%s", mRes.Content)
	}
	if !strings.Contains(mRes.Content, "dup-10802") {
		t.Errorf("expected disambiguated listener name dup-10802:\n%s", mRes.Content)
	}

	// 2. Sing-box 1.12+ compile checks
	sbRes, err := Compile(CompileInput{
		User:   profile,
		Listeners: listeners,
		Nodes:     []model.Node{nHK, nHY, nSS},
		Groups:    []model.NodeGroup{gRuleOnly},
		Target:    "singbox",
	})
	if err != nil {
		t.Fatalf("Compile singbox error: %v", err)
	}
	if strings.Contains(sbRes.Content, `"type": "block"`) {
		t.Errorf("Sing-box 1.12+ must NOT emit deprecated/removed block outbound:\n%s", sbRes.Content)
	}
	if !strings.Contains(sbRes.Content, `"action": "reject"`) {
		t.Errorf("expected Sing-box route rule action reject:\n%s", sbRes.Content)
	}
	if !strings.Contains(sbRes.Content, `"20000:30000"`) {
		t.Errorf("expected Sing-box server_ports for hysteria2 port hopping:\n%s", sbRes.Content)
	}
	if !strings.Contains(sbRes.Content, `"plugin_opts": "obfs=http;obfs-host=example.com"`) {
		t.Errorf("expected Sing-box plugin_opts for shadowsocks:\n%s", sbRes.Content)
	}
	if !strings.Contains(sbRes.Content, `"tag": "dup-10802"`) {
		t.Errorf("expected unique disambiguated inbound tag dup-10802:\n%s", sbRes.Content)
	}
}

func TestCompileDedupUsesLaterSubscriptionName(t *testing.T) {
	subID := uint(1)
	subs := []model.Subscription{{ID: subID, Name: "机场A", NamePrefix: "[机场A] "}}
	user := model.User{ID: 1, Name: "u1", ShortID: "u1", Enabled: true, DedupEnabled: true}
	user.SetBaseTemplate(model.UserBaseTemplate{DefaultTargetType: "direct"})

	nTraffic := model.Node{
		ID: 1, SubscriptionID: &subID, Name: "剩余流量：99GB", Protocol: "vless",
		Server: "1.2.3.4", Port: 443, Enabled: true,
		ConfigJSON: `{"uuid":"u1"}`,
	}
	nReal := model.Node{
		ID: 2, SubscriptionID: &subID, Name: "香港 01", Protocol: "vless",
		Server: "1.2.3.4", Port: 443, Enabled: true,
		ConfigJSON: `{"uuid":"u1"}`,
	}
	g := model.NodeGroup{
		ID:       1,
		Name:     "HK",
		Strategy: "select",
	}
	g.SetMatchRules(model.GroupMatchRules{SubscriptionIDs: []uint{subID}})
	listeners := []model.UserListener{
		{ID: 1, UserID: 1, Name: "mixed-10801", Protocol: "mixed", ListenAddr: "127.0.0.1", Port: 10801, TargetType: "group", TargetID: 1, Enabled: true},
	}

	res, err := Compile(CompileInput{
		User:          user,
		Listeners:     listeners,
		Nodes:         []model.Node{nTraffic, nReal},
		Subscriptions: subs,
		Groups:        []model.NodeGroup{g},
		Target:        "mihomo",
	})
	if err != nil {
		t.Fatalf("Compile error: %v", err)
	}
	if res.DedupRemovedCount != 1 {
		t.Fatalf("expected 1 deduped node, got %d", res.DedupRemovedCount)
	}
	if !strings.Contains(res.Content, "[机场A] 香港 01") {
		t.Errorf("expected later subscription node name '[机场A] 香港 01' in output:\n%s", res.Content)
	}
	if strings.Contains(res.Content, "剩余流量") {
		t.Errorf("expected earlier dummy name '剩余流量' to be replaced:\n%s", res.Content)
	}
}

func TestCompileOmitsEmptyListenAddr(t *testing.T) {
	user := model.User{ID: 1, Name: "u1", ShortID: "u1", Enabled: true}
	listeners := []model.UserListener{
		{ID: 1, UserID: 1, Name: "mixed-10801", Protocol: "mixed", ListenAddr: "", Port: 10801, TargetType: "direct", Enabled: true},
	}

	mRes, err := Compile(CompileInput{User: user, Listeners: listeners, Target: "mihomo"})
	if err != nil {
		t.Fatalf("mihomo compile error: %v", err)
	}
	if strings.Contains(mRes.Content, "listen:") {
		t.Errorf("expected mihomo output to omit empty listen field:\n%s", mRes.Content)
	}

	sRes, err := Compile(CompileInput{User: user, Listeners: listeners, Target: "singbox"})
	if err != nil {
		t.Fatalf("singbox compile error: %v", err)
	}
	var sbDoc map[string]any
	if err := json.Unmarshal([]byte(sRes.Content), &sbDoc); err != nil {
		t.Fatalf("unmarshal singbox output: %v", err)
	}
	inbounds, _ := sbDoc["inbounds"].([]any)
	found := false
	for _, raw := range inbounds {
		ib, ok := raw.(map[string]any)
		if !ok || ib["tag"] != "mixed-10801" {
			continue
		}
		found = true
		if _, hasListen := ib["listen"]; hasListen {
			t.Errorf("expected mixed-10801 inbound to omit empty listen field: %+v", ib)
		}
	}
	if !found {
		t.Errorf("expected mixed-10801 inbound in singbox output:\n%s", sRes.Content)
	}
}

func TestCompileTreeShakePreservesExtraNodeIDs(t *testing.T) {
	user := model.User{
		ID:               1,
		Name:             "u1",
		ShortID:          "u1",
		Enabled:          true,
		TreeShakeEnabled: true,
	}
	user.SetBaseTemplate(model.UserBaseTemplate{
		DefaultTargetType: "direct",
		ExtraNodeIDs:      []uint{202},
	})
	n1 := model.Node{ID: 201, Name: "UnusedNode", Protocol: "ss", Server: "1.1.1.1", Port: 8388, Enabled: true}
	n1.SetConfig(model.CanonicalNodeConfig{Method: "aes-256-gcm", Password: "p1"})
	n2 := model.Node{ID: 202, Name: "ExtraManualNode", Protocol: "ss", Server: "2.2.2.2", Port: 8388, Enabled: true}
	n2.SetConfig(model.CanonicalNodeConfig{Method: "aes-256-gcm", Password: "p2"})

	res, err := Compile(CompileInput{
		User:   user,
		Nodes:  []model.Node{n1, n2},
		Target: "mihomo",
	})
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}
	if !strings.Contains(res.Content, "ExtraManualNode") {
		t.Errorf("expected ExtraManualNode to be preserved when tree_shake_enabled=true:\n%s", res.Content)
	}
	if strings.Contains(res.Content, "UnusedNode") {
		t.Errorf("expected UnusedNode to be tree-shaken:\n%s", res.Content)
	}
}

func TestCompileTreeShakePreservesExtraGroupIDs(t *testing.T) {
	user := model.User{
		ID:               1,
		Name:             "u1",
		ShortID:          "u1",
		Enabled:          true,
		TreeShakeEnabled: true,
	}
	user.SetBaseTemplate(model.UserBaseTemplate{
		DefaultTargetType: "direct",
		ExtraGroupIDs:     []uint{10},
	})
	n1 := model.Node{ID: 201, Name: "JP-01", Protocol: "ss", Server: "1.1.1.1", Port: 8388, AutoRegion: "JP", Enabled: true}
	n1.SetConfig(model.CanonicalNodeConfig{Method: "aes-256-gcm", Password: "p1"})
	n2 := model.Node{ID: 202, Name: "US-01", Protocol: "ss", Server: "2.2.2.2", Port: 8388, AutoRegion: "US", Enabled: true}
	n2.SetConfig(model.CanonicalNodeConfig{Method: "aes-256-gcm", Password: "p2"})

	g1 := model.NodeGroup{ID: 10, Name: "JPGroup", Strategy: "url-test"}
	g1.SetMatchRules(model.GroupMatchRules{Regions: []string{"JP"}})
	g2 := model.NodeGroup{ID: 11, Name: "USGroup", Strategy: "url-test"}
	g2.SetMatchRules(model.GroupMatchRules{Regions: []string{"US"}})

	res, err := Compile(CompileInput{
		User:   user,
		Nodes:  []model.Node{n1, n2},
		Groups: []model.NodeGroup{g1, g2},
		Target: "mihomo",
	})
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}
	if !strings.Contains(res.Content, "JPGroup") || !strings.Contains(res.Content, "JP-01") {
		t.Errorf("expected JPGroup and JP-01 to be preserved:\n%s", res.Content)
	}
	if strings.Contains(res.Content, "USGroup") || strings.Contains(res.Content, "US-01") {
		t.Errorf("expected USGroup and US-01 to be tree-shaken:\n%s", res.Content)
	}
}

func TestCompileURIListAllProtocolsAndRoundtrip(t *testing.T) {
	user := model.User{
		ID:               1,
		Name:             "MT",
		ShortID:          "mt",
		Enabled:          true,
		TreeShakeEnabled: true,
	}
	user.SetBaseTemplate(model.UserBaseTemplate{
		DefaultTargetType: "direct",
		ExtraNodeIDs:      []uint{1, 2, 3, 4, 5, 6, 7, 8},
	})

	n1 := model.Node{ID: 1, Name: "VLESS 节点", Protocol: "vless", Server: "vless.example.com", Port: 443, Enabled: true}
	n1.SetConfig(model.CanonicalNodeConfig{UUID: "11111111-1111-1111-1111-111111111111", TLS: true, SNI: "vless.example.com", RealityPublicKey: "pbk1", RealityShortID: "sid1", Flow: "xtls-rprx-vision"})
	n2 := model.Node{ID: 2, Name: "VMess WS", Protocol: "vmess", Server: "vmess.example.com", Port: 8443, Enabled: true}
	n2.SetConfig(model.CanonicalNodeConfig{UUID: "22222222-2222-2222-2222-222222222222", Method: "auto", Network: "ws", Path: "/ws", Host: "vmess.example.com", TLS: true, SNI: "vmess.example.com"})
	n3 := model.Node{ID: 3, Name: "Trojan 节点", Protocol: "trojan", Server: "trojan.example.com", Port: 443, Enabled: true}
	n3.SetConfig(model.CanonicalNodeConfig{Password: "tpass", TLS: true, SNI: "trojan.example.com"})
	n4 := model.Node{ID: 4, Name: "SS 节点", Protocol: "ss", Server: "2001:db8::1", Port: 8388, Enabled: true}
	n4.SetConfig(model.CanonicalNodeConfig{Method: "aes-256-gcm", Password: "sspass"})
	n5 := model.Node{ID: 5, Name: "HY2 节点", Protocol: "hysteria2", Server: "hy2.example.com", Port: 8443, Enabled: true}
	n5.SetConfig(model.CanonicalNodeConfig{Password: "hy2pass", TLS: true, SNI: "hy2.example.com", Obfs: "salamander", ObfsPassword: "obfs", Ports: "20000-30000", UpMbps: 50, DownMbps: 100})
	n6 := model.Node{ID: 6, Name: "TUIC 节点", Protocol: "tuic", Server: "tuic.example.com", Port: 443, Enabled: true}
	n6.SetConfig(model.CanonicalNodeConfig{UUID: "33333333-3333-3333-3333-333333333333", Password: "tuicp", TLS: true, SNI: "tuic.example.com", CongestionControl: "bbr", UDPRelayMode: "native"})
	n7 := model.Node{ID: 7, Name: "Socks5 节点", Protocol: "socks5", Server: "127.0.0.1", Port: 1080, Enabled: true}
	n7.SetConfig(model.CanonicalNodeConfig{Username: "u", Password: "p"})
	n8 := model.Node{ID: 8, Name: "HTTPS 节点", Protocol: "http", Server: "http.example.com", Port: 443, Enabled: true}
	n8.SetConfig(model.CanonicalNodeConfig{Username: "u", Password: "p", TLS: true})
	// Node 9 is not referenced -> tree-shaking must exclude it
	n9 := model.Node{ID: 9, Name: "Excluded Node", Protocol: "ss", Server: "9.9.9.9", Port: 8388, Enabled: true}
	n9.SetConfig(model.CanonicalNodeConfig{Method: "aes-256-gcm", Password: "p9"})

	allNodes := []model.Node{n1, n2, n3, n4, n5, n6, n7, n8, n9}

	plainRes, err := Compile(CompileInput{User: user, Nodes: allNodes, Target: "uri"})
	if err != nil {
		t.Fatalf("compile uri error: %v", err)
	}
	if plainRes.NodeCount != 8 {
		t.Fatalf("expected 8 nodes, got %d", plainRes.NodeCount)
	}
	if strings.Contains(plainRes.Content, "Excluded Node") {
		t.Fatalf("expected Excluded Node to be tree-shaken")
	}

	b64Res, err := Compile(CompileInput{User: user, Nodes: allNodes, Target: "v2ray"})
	if err != nil {
		t.Fatalf("compile v2ray error: %v", err)
	}
	decoded, err := base64.StdEncoding.DecodeString(b64Res.Content)
	if err != nil {
		t.Fatalf("decode v2ray base64: %v", err)
	}
	if string(decoded) != plainRes.Content {
		t.Fatalf("v2ray decoded mismatch with plain uri:\n%s\nvs\n%s", string(decoded), plainRes.Content)
	}

	parsed, errs, err := parser.ParseAny(string(decoded))
	if err != nil {
		t.Fatalf("ParseAny roundtrip error: %v (errs=%v)", err, errs)
	}
	if len(parsed) != 8 || len(errs) != 0 {
		t.Fatalf("expected 8 parsed nodes and 0 errors, got %d nodes, errs=%v", len(parsed), errs)
	}
	if parsed[3].Server != "2001:db8::1" || parsed[3].Port != 8388 {
		t.Fatalf("expected IPv6 SS server 2001:db8::1:8388, got %s:%d", parsed[3].Server, parsed[3].Port)
	}
}

func TestCompileNodeNicknamesPriorityAndDisambiguation(t *testing.T) {
	sub1 := uint(1)
	subs := []model.Subscription{
		{ID: 1, Name: "AirportA", NamePrefix: "[机场A] "},
	}

	n1 := model.Node{ID: 1, SubscriptionID: &sub1, Name: "HK-01", Protocol: "ss", Server: "hk1.example.com", Port: 8388, Enabled: true}
	n1.SetConfig(model.CanonicalNodeConfig{Method: "aes-256-gcm", Password: "p1"})
	n2 := model.Node{ID: 2, Name: "JP-01", Protocol: "ss", Server: "jp1.example.com", Port: 8388, Enabled: true}
	n2.SetConfig(model.CanonicalNodeConfig{Method: "aes-256-gcm", Password: "p2"})
	n3 := model.Node{ID: 3, Name: "SG-01", Protocol: "ss", Server: "sg1.example.com", Port: 8388, Enabled: true}
	n3.SetConfig(model.CanonicalNodeConfig{Method: "aes-256-gcm", Password: "p3"})

	user := model.User{
		ID:               1,
		Name:             "MT",
		ShortID:          "mt",
		Enabled:          true,
		TreeShakeEnabled: true,
	}
	user.SetBaseTemplate(model.UserBaseTemplate{
		DefaultTargetType: "direct",
		ExtraNodeIDs:      []uint{1, 2, 3},
		NodeNicknames: map[uint]string{
			1: "我的香港",
			2: "我的香港", // collides with node 1 nickname -> disambiguated with #2
		},
	})

	nodes := []model.Node{n1, n2, n3}

	// Mihomo YAML
	mhRes, err := Compile(CompileInput{User: user, Nodes: nodes, Subscriptions: subs, Target: "mihomo"})
	if err != nil {
		t.Fatalf("compile mihomo error: %v", err)
	}
	if strings.Contains(mhRes.Content, "[机场A]") || strings.Contains(mhRes.Content, "HK-01") || strings.Contains(mhRes.Content, "JP-01") {
		t.Fatalf("expected nicknames to override subscription prefix and original names:\n%s", mhRes.Content)
	}
	if !strings.Contains(mhRes.Content, "我的香港") || !strings.Contains(mhRes.Content, "我的香港 #2") || !strings.Contains(mhRes.Content, "SG-01") {
		t.Fatalf("expected nickname + disambiguation + fallback original name in mihomo:\n%s", mhRes.Content)
	}

	// Sing-box JSON
	sbRes, err := Compile(CompileInput{User: user, Nodes: nodes, Subscriptions: subs, Target: "singbox"})
	if err != nil {
		t.Fatalf("compile singbox error: %v", err)
	}
	if !strings.Contains(sbRes.Content, `"我的香港"`) || !strings.Contains(sbRes.Content, `"我的香港 #2"`) || !strings.Contains(sbRes.Content, `"SG-01"`) {
		t.Fatalf("expected nicknames in singbox output:\n%s", sbRes.Content)
	}

	// V2Ray URI list
	uriRes, err := Compile(CompileInput{User: user, Nodes: nodes, Subscriptions: subs, Target: "uri"})
	if err != nil {
		t.Fatalf("compile uri error: %v", err)
	}
	parsed, errs, err := parser.ParseAny(uriRes.Content)
	if err != nil || len(errs) != 0 || len(parsed) != 3 {
		t.Fatalf("ParseAny uri list failed: err=%v errs=%v len=%d", err, errs, len(parsed))
	}
	if parsed[0].Name != "我的香港" && parsed[1].Name != "我的香港" {
		t.Fatalf("expected URI list to use node nickname, got %+v", parsed)
	}
}

func TestCompileMihomoGlobalGroupOrder(t *testing.T) {
	n1 := model.Node{ID: 1, Name: "HK-01", Protocol: "ss", Server: "hk1.example.com", Port: 8388, AutoRegion: "HK", Enabled: true}
	n1.SetConfig(model.CanonicalNodeConfig{Method: "aes-256-gcm", Password: "p1"})
	n2 := model.Node{ID: 2, Name: "JP-01", Protocol: "ss", Server: "jp1.example.com", Port: 8388, AutoRegion: "JP", Enabled: true}
	n2.SetConfig(model.CanonicalNodeConfig{Method: "aes-256-gcm", Password: "p2"})

	g1 := model.NodeGroup{ID: 10, Name: "香港组", Strategy: "select", SortOrder: 2}
	g1.SetMatchRules(model.GroupMatchRules{Regions: []string{"HK"}})
	g2 := model.NodeGroup{ID: 20, Name: "日本组", Strategy: "select", SortOrder: 1}
	g2.SetMatchRules(model.GroupMatchRules{Regions: []string{"JP"}})

	user := model.User{
		ID:               1,
		Name:             "MT",
		ShortID:          "mt",
		Enabled:          true,
		TreeShakeEnabled: true,
	}
	user.SetBaseTemplate(model.UserBaseTemplate{
		DefaultTargetType: "direct",
		GroupOrder:        []uint{10, 20},
		ExtraGroupIDs:     []uint{10, 20},
	})

	res, err := Compile(CompileInput{
		User:   user,
		Nodes:  []model.Node{n1, n2},
		Groups: []model.NodeGroup{g1, g2},
		Target: "mihomo",
	})
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}

	var doc struct {
		ProxyGroups []struct {
			Name    string   `yaml:"name"`
			Type    string   `yaml:"type"`
			Proxies []string `yaml:"proxies"`
		} `yaml:"proxy-groups"`
	}
	if err := yaml.Unmarshal([]byte(res.Content), &doc); err != nil {
		t.Fatalf("yaml unmarshal error: %v", err)
	}
	if len(doc.ProxyGroups) != 3 {
		t.Fatalf("expected 3 proxy-groups (2 user + GLOBAL), got %d: %+v", len(doc.ProxyGroups), doc.ProxyGroups)
	}
	if doc.ProxyGroups[0].Name != "香港组" || doc.ProxyGroups[1].Name != "日本组" || doc.ProxyGroups[2].Name != "GLOBAL" {
		t.Fatalf("expected user groups first and GLOBAL last, got %+v", doc.ProxyGroups)
	}
	wantGlobal := []string{"DIRECT", "REJECT", "香港组", "日本组", "HK-01", "JP-01"}
	gotGlobal := doc.ProxyGroups[2].Proxies
	if len(gotGlobal) != len(wantGlobal) {
		t.Fatalf("GLOBAL proxies length mismatch: got %v, want %v", gotGlobal, wantGlobal)
	}
	for i := range wantGlobal {
		if gotGlobal[i] != wantGlobal[i] {
			t.Fatalf("GLOBAL proxies[%d] mismatch: got %v, want %v", i, gotGlobal, wantGlobal)
		}
	}
}

func TestCompileGroupNicknamesIsolationAndReferences(t *testing.T) {
	n1 := model.Node{ID: 1, Name: "HK-01", Protocol: "ss", Server: "hk1.example.com", Port: 8388, AutoRegion: "HK", Enabled: true}
	n1.SetConfig(model.CanonicalNodeConfig{Method: "aes-256-gcm", Password: "p1"})
	n2 := model.Node{ID: 2, Name: "JP-01", Protocol: "ss", Server: "jp1.example.com", Port: 8388, AutoRegion: "JP", Enabled: true}
	n2.SetConfig(model.CanonicalNodeConfig{Method: "aes-256-gcm", Password: "p2"})

	gChild := model.NodeGroup{ID: 10, Name: "OrigChildHK", Strategy: "url-test"}
	gChild.SetMatchRules(model.GroupMatchRules{Regions: []string{"HK"}})
	gParent := model.NodeGroup{ID: 20, Name: "OrigParent", Strategy: "select"}
	gParent.SetNestedGroupIDs([]uint{10})
	gParent.SetMatchRules(model.GroupMatchRules{Regions: []string{"JP"}})

	user := model.User{
		ID:               1,
		Name:             "MT",
		ShortID:          "mt",
		Enabled:          true,
		TreeShakeEnabled: true,
	}
	user.SetBaseTemplate(model.UserBaseTemplate{
		DefaultTargetType: "group",
		DefaultTargetID:   20,
		GroupOrder:        []uint{20, 10},
		GroupNicknames: map[uint]string{
			10: "香港别名",
			20: "总控别名",
		},
	})
	listeners := []model.UserListener{
		{ID: 1, UserID: 1, Name: "mixed-hk", Protocol: "mixed", ListenAddr: "127.0.0.1", Port: 10801, TargetType: "group", TargetID: 10, Enabled: true},
	}

	mhRes, err := Compile(CompileInput{
		User:      user,
		Listeners: listeners,
		Nodes:     []model.Node{n1, n2},
		Groups:    []model.NodeGroup{gChild, gParent},
		Target:    "mihomo",
	})
	if err != nil {
		t.Fatalf("compile mihomo error: %v", err)
	}
	if strings.Contains(mhRes.Content, "OrigChildHK") || strings.Contains(mhRes.Content, "OrigParent") {
		t.Fatalf("expected original group names to be replaced by nicknames:\n%s", mhRes.Content)
	}
	for _, want := range []string{"香港别名", "总控别名", "MATCH,总控别名", "proxy: 香港别名"} {
		if !strings.Contains(mhRes.Content, want) {
			t.Fatalf("expected %q in mihomo output:\n%s", want, mhRes.Content)
		}
	}

	sbRes, err := Compile(CompileInput{
		User:      user,
		Listeners: listeners,
		Nodes:     []model.Node{n1, n2},
		Groups:    []model.NodeGroup{gChild, gParent},
		Target:    "singbox",
	})
	if err != nil {
		t.Fatalf("compile singbox error: %v", err)
	}
	if strings.Contains(sbRes.Content, "OrigChildHK") || strings.Contains(sbRes.Content, "OrigParent") {
		t.Fatalf("expected original group names replaced in singbox:\n%s", sbRes.Content)
	}
	if !strings.Contains(sbRes.Content, `"tag": "香港别名"`) || !strings.Contains(sbRes.Content, `"tag": "总控别名"`) {
		t.Fatalf("expected group nicknames in singbox outbounds:\n%s", sbRes.Content)
	}
}

func TestCompileVLESSAndHysteria2Listeners(t *testing.T) {
	user := model.User{ID: 1, Name: "u-in", ShortID: "uin", Enabled: true}
	user.SetBaseTemplate(model.UserBaseTemplate{DefaultTargetType: "direct"})

	n1 := model.Node{ID: 1, Name: "HK1", Protocol: "vless", Server: "hk1.example.com", Port: 443, Enabled: true, ConfigJSON: `{"uuid":"11111111-1111-1111-1111-111111111111"}`}
	g1 := model.NodeGroup{ID: 10, Name: "HK", Strategy: "select"}
	g1.SetMatchRules(model.GroupMatchRules{MatchAll: true})

	lMixed := model.UserListener{ID: 1, UserID: 1, Name: "in_mixed", Protocol: "mixed", ListenAddr: "127.0.0.1", Port: 10801, TargetType: "group", TargetID: 10, Enabled: true}
	lVLESS := model.UserListener{ID: 2, UserID: 1, Name: "in_7711", Protocol: "vless", ListenAddr: "", Port: 7711, TargetType: "group", TargetID: 10, Enabled: true}
	lVLESS.SetConfig(model.ListenerConfig{
		UUID:          "844bb0c8",
		TransportType: "ws",
		TransportPath: "/ws",
	})
	lHy2 := model.UserListener{ID: 3, UserID: 1, Name: "in_8443", Protocol: "hysteria2", ListenAddr: "0.0.0.0", Port: 8443, Password: "186n1111", TargetType: "group", TargetID: 10, Enabled: true}
	lHy2.SetConfig(model.ListenerConfig{
		ObfsPassword:  "vmi2222",
		TLSEnabled:    true,
		CertPath:      "./certs/example.top_ecc/fullchain.pem",
		KeyPath:       "./certs/example.top_ecc/privkey.pem",
		MasqueradeURL: "https://www.example.top",
	})

	// 1. Sing-box JSON should emit vless (with fallback 0.0.0.0) and hysteria2
	sbRes, err := Compile(CompileInput{
		User:      user,
		Listeners: []model.UserListener{lMixed, lVLESS, lHy2},
		Nodes:     []model.Node{n1},
		Groups:    []model.NodeGroup{g1},
		Target:    "singbox",
	})
	if err != nil {
		t.Fatalf("compile singbox error: %v", err)
	}
	var sbDoc map[string]any
	if err := json.Unmarshal([]byte(sbRes.Content), &sbDoc); err != nil {
		t.Fatalf("unmarshal singbox json: %v", err)
	}
	inbs, _ := sbDoc["inbounds"].([]any)
	var gotVLESS, gotHy2 map[string]any
	for _, raw := range inbs {
		m, _ := raw.(map[string]any)
		switch m["tag"] {
		case "in_7711":
			gotVLESS = m
		case "in_8443":
			gotHy2 = m
		}
	}
	if gotVLESS == nil {
		t.Fatalf("expected vless inbound in_7711, got %v", inbs)
	}
	if gotVLESS["type"] != "vless" || gotVLESS["listen"] != "0.0.0.0" {
		t.Fatalf("unexpected vless inbound header: %+v", gotVLESS)
	}
	vlessTr, _ := gotVLESS["transport"].(map[string]any)
	if vlessTr["type"] != "ws" || vlessTr["path"] != "/ws" {
		t.Fatalf("unexpected vless transport: %+v", vlessTr)
	}
	if gotHy2 == nil {
		t.Fatalf("expected hysteria2 inbound in_8443, got %v", inbs)
	}
	hy2Obfs, _ := gotHy2["obfs"].(map[string]any)
	hy2TLS, _ := gotHy2["tls"].(map[string]any)
	hy2Masq, _ := gotHy2["masquerade"].(map[string]any)
	if hy2Obfs["type"] != "salamander" || hy2Obfs["password"] != "vmi2222" {
		t.Fatalf("unexpected hy2 obfs: %+v", hy2Obfs)
	}
	if hy2TLS["enabled"] != true || hy2TLS["alpn"] != "h3" {
		t.Fatalf("unexpected hy2 tls: %+v", hy2TLS)
	}
	if hy2Masq["type"] != "proxy" || hy2Masq["url"] != "https://www.example.top" || hy2Masq["rewrite_host"] != true {
		t.Fatalf("unexpected hy2 masquerade: %+v", hy2Masq)
	}

	// 2. Mihomo YAML should skip vless & hysteria2 with warnings, keeping mixed
	mhRes, err := Compile(CompileInput{
		User:      user,
		Listeners: []model.UserListener{lMixed, lVLESS, lHy2},
		Nodes:     []model.Node{n1},
		Groups:    []model.NodeGroup{g1},
		Target:    "mihomo",
	})
	if err != nil {
		t.Fatalf("compile mihomo error: %v", err)
	}
	if !strings.Contains(mhRes.Content, "name: in_mixed") || strings.Contains(mhRes.Content, "in_7711") || strings.Contains(mhRes.Content, "in_8443") {
		t.Fatalf("expected mihomo to keep mixed and skip vless/hysteria2:\n%s", mhRes.Content)
	}
	joinedWarns := strings.Join(mhRes.Warnings, "\n")
	if !strings.Contains(joinedWarns, "in_7711") || !strings.Contains(joinedWarns, "in_8443") {
		t.Fatalf("expected mihomo skip warnings for vless & hysteria2, got %v", mhRes.Warnings)
	}
}
