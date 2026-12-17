package scheduler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"backend/internal/config"
	"backend/internal/model"
	"backend/internal/parser"
	"backend/internal/repository"
)

func TestFetchSubscriptionDefaultUserAgent(t *testing.T) {
	var gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ss://YWVzLTEyOC1nY206cGFzc0AxLjIuMy40OjgzODg=#HK"))
	}))
	defer srv.Close()

	_, _, err := fetchSubscription(context.Background(), srv.URL, "", "")
	if err != nil {
		t.Fatalf("fetchSubscription failed: %v", err)
	}
	if gotUA != "v2rayN/6.45" {
		t.Fatalf("expected default User-Agent v2rayN/6.45, got %q", gotUA)
	}
}

func TestReconcileNodesKeepsLaterDuplicateName(t *testing.T) {
	store, err := repository.Open(&config.Config{DBPath: ":memory:", GinMode: "test"})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	sub := model.Subscription{Name: "机场A", URL: "https://example.com/sub", Enabled: true}
	if err := store.DB.Create(&sub).Error; err != nil {
		t.Fatalf("create sub: %v", err)
	}

	sched := New(store)
	cfg := model.CanonicalNodeConfig{UUID: "u-1"}
	parsed := []parser.ParsedNode{
		{Name: "剩余流量：100GB", Protocol: "vless", Server: "hk1.example.com", Port: 443, Config: cfg, AutoRegion: "OTHER"},
		{Name: "到期时间：2027-01-01", Protocol: "vless", Server: "hk1.example.com", Port: 443, Config: cfg, AutoRegion: "OTHER"},
		{Name: "🇭🇰 香港 01", Protocol: "vless", Server: "hk1.example.com", Port: 443, Config: cfg, AutoRegion: "HK"},
	}

	summary, err := sched.ReconcileNodes(sub.ID, parsed)
	if err != nil {
		t.Fatalf("ReconcileNodes failed: %v", err)
	}
	if summary.Added != 1 {
		t.Fatalf("expected 1 added node, got %d", summary.Added)
	}

	var nodes []model.Node
	if err := store.DB.Where("subscription_id = ?", sub.ID).Find(&nodes).Error; err != nil {
		t.Fatalf("query nodes: %v", err)
	}
	if len(nodes) != 1 {
		t.Fatalf("expected 1 node, got %d", len(nodes))
	}
	if nodes[0].Name != "🇭🇰 香港 01" {
		t.Fatalf("expected later node name '🇭🇰 香港 01', got %q", nodes[0].Name)
	}
}

func TestMaskSubscriptionURL(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"https://sub.example.com/api?token=241208", "https://sub.example.com/api?token=241***"},
		{"https://sub.example.com/api?foo=1&token=abcdefg&bar=2", "https://sub.example.com/api?foo=1&token=abc***&bar=2"},
		{"https://sub.example.com/241208", "https://sub.example.com/241***"},
		{"https://sub.example.com/sub/abcdef/", "https://sub.example.com/sub/abc***"},
	}
	for _, tc := range cases {
		if got := MaskSubscriptionURL(tc.in); got != tc.want {
			t.Fatalf("MaskSubscriptionURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSyncSubscriptionNormalizesBracketRegionPrefix(t *testing.T) {
	store, err := repository.Open(&config.Config{DBPath: ":memory:", GinMode: "test"})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(
			"ss://YWVzLTEyOC1nY206cGFzc0AxLjIuMy40OjgzODg=#[Hong Kong] 香港2 [超高速]\n" +
				"ss://YWVzLTEyOC1nY206cGFzc0AxLjIuMy41OjgzODg=#[Singapore] 新加坡2 [超高速]\n" +
				"ss://YWVzLTEyOC1nY206cGFzc0AxLjIuMy42OjgzODg=#[超高速] 专线01\n",
		))
	}))
	defer srv.Close()

	sub := model.Subscription{Name: "机场测试", URL: srv.URL, Enabled: true}
	if err := store.DB.Create(&sub).Error; err != nil {
		t.Fatalf("create sub: %v", err)
	}

	sched := New(store)
	sum, err := sched.SyncSubscription(context.Background(), sub.ID)
	if err != nil {
		t.Fatalf("SyncSubscription failed: %v", err)
	}
	if sum.Total != 3 {
		t.Fatalf("expected 3 nodes, got %d", sum.Total)
	}

	var nodes []model.Node
	if err := store.DB.Where("subscription_id = ?", sub.ID).Order("id asc").Find(&nodes).Error; err != nil {
		t.Fatalf("query nodes: %v", err)
	}
	if len(nodes) != 3 {
		t.Fatalf("expected 3 stored nodes, got %d", len(nodes))
	}

	wants := []struct {
		name   string
		region string
	}{
		{"🇭🇰香港2 [超高速]", "HK"},
		{"🇸🇬新加坡2 [超高速]", "SG"},
		{"[超高速] 专线01", "OTHER"},
	}
	for i, w := range wants {
		if nodes[i].Name != w.name || nodes[i].AutoRegion != w.region {
			t.Fatalf("node[%d] = (%q, %q), want (%q, %q)", i, nodes[i].Name, nodes[i].AutoRegion, w.name, w.region)
		}
	}
}

func TestReconcileNodesClearsProbeHistoryOnConfigChange(t *testing.T) {
	store, err := repository.Open(&config.Config{DBPath: ":memory:", GinMode: "test"})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	sub := model.Subscription{Name: "机场B", URL: "https://example.com/sub-b", Enabled: true}
	if err := store.DB.Create(&sub).Error; err != nil {
		t.Fatalf("create sub: %v", err)
	}

	sched := New(store)
	initialCfg := model.CanonicalNodeConfig{UUID: "u-1", Network: "ws", Host: "a.example.com", TLS: true, SkipCertVerify: false}
	if _, err := sched.ReconcileNodes(sub.ID, []parser.ParsedNode{
		{Name: "HK 01", Protocol: "vless", Server: "hk.example.com", Port: 443, Config: initialCfg, AutoRegion: "HK"},
	}); err != nil {
		t.Fatalf("initial ReconcileNodes failed: %v", err)
	}

	// Simulate prior latency & speed probe results
	lat := 88
	spd := 42.5
	probedAt := time.Now()
	if err := store.DB.Model(&model.Node{}).Where("subscription_id = ?", sub.ID).Updates(map[string]any{
		"last_latency_ms":  lat,
		"last_speed_mbps":  spd,
		"last_probe_mode":  "mihomo",
		"last_probe_error": "",
		"last_probed_at":   probedAt,
	}).Error; err != nil {
		t.Fatalf("seed probe results failed: %v", err)
	}

	// 1. Name-only change must preserve probe history
	if _, err := sched.ReconcileNodes(sub.ID, []parser.ParsedNode{
		{Name: "🇭🇰HK 01", Protocol: "vless", Server: "hk.example.com", Port: 443, Config: initialCfg, AutoRegion: "HK"},
	}); err != nil {
		t.Fatalf("name-only ReconcileNodes failed: %v", err)
	}
	var nodeAfterRename model.Node
	if err := store.DB.Where("subscription_id = ?", sub.ID).First(&nodeAfterRename).Error; err != nil {
		t.Fatalf("query node after rename: %v", err)
	}
	if nodeAfterRename.LastLatencyMs == nil || *nodeAfterRename.LastLatencyMs != lat || nodeAfterRename.LastSpeedMbps == nil || nodeAfterRename.LastProbedAt == nil {
		t.Fatalf("expected probe history preserved on name-only change, got %+v", nodeAfterRename)
	}

	// 2. Non-fingerprint ConfigJSON change (e.g. SkipCertVerify / ALPN) must clear all probe history
	changedCfg := initialCfg
	changedCfg.SkipCertVerify = true
	changedCfg.ALPN = []string{"h2"}
	if _, err := sched.ReconcileNodes(sub.ID, []parser.ParsedNode{
		{Name: "🇭🇰HK 01", Protocol: "vless", Server: "hk.example.com", Port: 443, Config: changedCfg, AutoRegion: "HK"},
	}); err != nil {
		t.Fatalf("config-change ReconcileNodes failed: %v", err)
	}
	var nodeAfterCfg model.Node
	if err := store.DB.Where("subscription_id = ?", sub.ID).First(&nodeAfterCfg).Error; err != nil {
		t.Fatalf("query node after config change: %v", err)
	}
	if nodeAfterCfg.LastLatencyMs != nil || nodeAfterCfg.LastSpeedMbps != nil || nodeAfterCfg.LastProbeMode != "" || nodeAfterCfg.LastProbeError != "" || nodeAfterCfg.LastProbedAt != nil {
		t.Fatalf("expected probe history cleared on config change, got latency=%v speed=%v mode=%q err=%q probedAt=%v",
			nodeAfterCfg.LastLatencyMs, nodeAfterCfg.LastSpeedMbps, nodeAfterCfg.LastProbeMode, nodeAfterCfg.LastProbeError, nodeAfterCfg.LastProbedAt)
	}
}
