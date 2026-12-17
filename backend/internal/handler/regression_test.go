package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"backend/internal/model"
	"backend/internal/parser"
	"backend/internal/repository"
)

func TestRegressionsBooleansValidationAndBackup(t *testing.T) {
	r, h := setupTestServer(t)

	// Login admin
	w := doJSON(t, r, "POST", "/api/auth/login", map[string]string{"password": "admin12345"}, "")
	if w.Code != 200 {
		t.Fatalf("login failed: %d %s", w.Code, w.Body.String())
	}
	var authResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &authResp)
	tok := authResp.Token

	// 1. GORM default:true regression: creating disabled entities with false booleans must persist as false!
	f := false
	w = doJSON(t, r, "POST", "/api/subscriptions", map[string]any{
		"name":        "DisabledSub",
		"url":         "https://example.com/sub",
		"name_prefix": "S1",
		"enabled":     &f,
	}, tok)
	if w.Code != 201 {
		t.Fatalf("create disabled sub failed: %d %s", w.Code, w.Body.String())
	}
	var subOut struct {
		Item model.Subscription `json:"item"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &subOut)
	if subOut.Item.Enabled {
		t.Fatalf("GORM default:true bug: created subscription with enabled=false was stored as enabled=true")
	}
	// Attach userinfo directly to verify backup roundtrip preserves it
	h.Store.DB.Model(&model.Subscription{}).Where("id = ?", subOut.Item.ID).
		Update("userinfo_json", `{"upload":10,"download":20,"total":1000,"expire":1900000000}`)

	w = doJSON(t, r, "POST", "/api/nodes", map[string]any{
		"name":     "DisabledHY2",
		"protocol": "hy2", // alias must normalize to hysteria2
		"server":   "hy2.example.com",
		"port":     8443,
		"enabled":  &f,
		"config":   map[string]any{"password": "secret"},
	}, tok)
	if w.Code != 201 {
		t.Fatalf("create disabled node failed: %d %s", w.Code, w.Body.String())
	}
	var nodeOut struct {
		Item model.Node `json:"item"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &nodeOut)
	if nodeOut.Item.Enabled {
		t.Fatalf("GORM default:true bug: created node with enabled=false was stored as enabled=true")
	}
	if nodeOut.Item.Protocol != "hysteria2" {
		t.Fatalf("expected protocol alias hy2 normalized to hysteria2, got %q", nodeOut.Item.Protocol)
	}

	// Unsupported protocol must return 400
	w = doJSON(t, r, "POST", "/api/nodes", map[string]any{
		"name":     "BadProto",
		"protocol": "wireguard-unsupported",
		"server":   "1.2.3.4",
		"port":     443,
	}, tok)
	if w.Code != 400 {
		t.Fatalf("expected 400 for unsupported protocol, got %d %s", w.Code, w.Body.String())
	}

	// Whitespace-only names must return 400
	for _, tc := range []struct {
		path string
		body map[string]any
	}{
		{"/api/nodes", map[string]any{"name": "   ", "protocol": "vless", "server": "1.2.3.4", "port": 443}},
		{"/api/groups", map[string]any{"name": "   "}},
		{"/api/users", map[string]any{"name": "   "}},
		{"/api/subscriptions", map[string]any{"name": "   ", "url": "https://example.com"}},
	} {
		wBad := doJSON(t, r, "POST", tc.path, tc.body, tok)
		if wBad.Code != 400 {
			t.Errorf("expected 400 for whitespace name on %s, got %d %s", tc.path, wBad.Code, wBad.Body.String())
		}
	}

	// Disabled profile with dedup_enabled=false & tree_shake_enabled=false must persist as false
	w = doJSON(t, r, "POST", "/api/users", map[string]any{
		"name":               "DisabledProf",
		"short_id":           "dis01",
		"enabled":            &f,
		"dedup_enabled":      &f,
		"tree_shake_enabled": &f,
	}, tok)
	if w.Code != 201 {
		t.Fatalf("create disabled profile failed: %d %s", w.Code, w.Body.String())
	}
	var profOut struct {
		Item model.User `json:"item"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &profOut)
	if profOut.Item.Enabled || profOut.Item.DedupEnabled || profOut.Item.TreeShakeEnabled {
		t.Fatalf("GORM default:true bug on profile: enabled=%v dedup=%v treeshake=%v",
			profOut.Item.Enabled, profOut.Item.DedupEnabled, profOut.Item.TreeShakeEnabled)
	}

	// Listener enable/disable toggle removed: listeners are always created enabled
	w = doJSON(t, r, "POST", fmt.Sprintf("/api/users/%d/listeners", profOut.Item.ID), map[string]any{
		"port":        10901,
		"target_type": "direct",
		"enabled":     &f,
	}, tok)
	if w.Code != 201 {
		t.Fatalf("create listener failed: %d %s", w.Code, w.Body.String())
	}
	var lisOut struct {
		Item model.UserListener `json:"item"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &lisOut)
	if !lisOut.Item.Enabled {
		t.Fatalf("expected listener to be enabled by default after toggle removal")
	}

	// BatchCreateListeners with nonexistent group ID must return 400
	w = doJSON(t, r, "POST", fmt.Sprintf("/api/users/%d/listeners/batch", profOut.Item.ID), map[string]any{
		"start_port": 10910,
		"group_ids":  []uint{9999},
	}, tok)
	if w.Code != 400 {
		t.Fatalf("expected 400 for nonexistent group in batch listeners, got %d %s", w.Code, w.Body.String())
	}

	// 2. Backup Export + Import must preserve false booleans AND subscription userinfo!
	wExp := doJSON(t, r, "GET", "/api/backup/export", nil, tok)
	if wExp.Code != 200 {
		t.Fatalf("export failed: %d", wExp.Code)
	}
	var snap map[string]any
	_ = json.Unmarshal(wExp.Body.Bytes(), &snap)

	wImp := doJSON(t, r, "POST", "/api/backup/import", snap, tok)
	if wImp.Code != 200 {
		t.Fatalf("import failed: %d %s", wImp.Code, wImp.Body.String())
	}

	var checkSub model.Subscription
	h.Store.DB.First(&checkSub, subOut.Item.ID)
	checkSub.Hydrate()
	if checkSub.Enabled {
		t.Errorf("backup import flipped DisabledSub.Enabled to true")
	}
	if checkSub.Userinfo == nil || checkSub.Userinfo.Total != 1000 {
		t.Errorf("backup import lost Subscription.Userinfo: %+v", checkSub.Userinfo)
	}

	var checkNode model.Node
	h.Store.DB.First(&checkNode, nodeOut.Item.ID)
	if checkNode.Enabled {
		t.Errorf("backup import flipped DisabledHY2.Enabled to true")
	}

	var checkProf model.User
	h.Store.DB.First(&checkProf, profOut.Item.ID)
	if checkProf.Enabled || checkProf.DedupEnabled || checkProf.TreeShakeEnabled {
		t.Errorf("backup import flipped profile booleans: enabled=%v dedup=%v tree=%v",
			checkProf.Enabled, checkProf.DedupEnabled, checkProf.TreeShakeEnabled)
	}

	var checkLis model.UserListener
	h.Store.DB.First(&checkLis, lisOut.Item.ID)
	if !checkLis.Enabled {
		t.Errorf("expected listener.Enabled to remain true after backup import")
	}

	// 3. ReconcileNodes stable fingerprint + CDN distinct paths (without network)
	parsed, _, err := parser.ParseAny(strings.Join([]string{
		"vless://11111111-1111-1111-1111-111111111111@cdn.test:443?type=ws&path=/hk&security=tls&sni=cdn.test#HK-CDN",
		"vless://11111111-1111-1111-1111-111111111111@cdn.test:443?type=ws&path=/jp&security=tls&sni=cdn.test#JP-CDN",
	}, "\n"))
	if err != nil || len(parsed) != 2 {
		t.Fatalf("parse cdn nodes: len=%d err=%v", len(parsed), err)
	}
	sum, err := h.Scheduler.ReconcileNodes(subOut.Item.ID, parsed)
	if err != nil || sum.Added != 2 {
		t.Fatalf("ReconcileNodes dropped distinct CDN path node: sum=%+v err=%v", sum, err)
	}

	// 4. Scheduler Stop without Start and idempotency + invalid fetch_proxy rejection
	h.Scheduler.Stop()
	h.Scheduler.Stop()

	// Invalid fetch_proxy must fail cleanly during sync without touching network
	h.Store.DB.Model(&model.Subscription{}).Where("id = ?", subOut.Item.ID).Update("fetch_proxy", "ftp://bad-proxy:21")
	if _, serr := h.Scheduler.SyncSubscription(context.Background(), subOut.Item.ID); serr == nil || !strings.Contains(serr.Error(), "不支持的拉取代理协议") {
		t.Errorf("expected clear fetch_proxy error, got: %v", serr)
	}

	// 5. Public /sub/:shortId pull_logs pruning & Sing-box 1.12+ reject action
	tTrue := true
	w = doJSON(t, r, "POST", "/api/users", map[string]any{
		"name":     "PubTest",
		"short_id": "pub01",
		"enabled":  &tTrue,
	}, tok)
	if w.Code != 201 {
		t.Fatalf("create pub profile failed: %d", w.Code)
	}
	var pubProf struct {
		Item model.User `json:"item"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &pubProf)
	doJSON(t, r, "POST", fmt.Sprintf("/api/users/%d/listeners", pubProf.Item.ID), map[string]any{
		"port":        10950,
		"target_type": "reject",
	}, tok)

	reqSB := httptest.NewRequest("GET", "/sub/pub01?target=singbox", nil)
	wSB := httptest.NewRecorder()
	r.ServeHTTP(wSB, reqSB)
	if wSB.Code != http.StatusOK || strings.Contains(wSB.Body.String(), `"type": "block"`) || !strings.Contains(wSB.Body.String(), `"action": "reject"`) {
		t.Fatalf("unexpected singbox reject output: code=%d body=%s", wSB.Code, wSB.Body.String())
	}

	// Legacy /s/:shortId must not be routed anymore (404)
	reqOld := httptest.NewRequest("GET", "/s/pub01", nil)
	wOld := httptest.NewRecorder()
	r.ServeHTTP(wOld, reqOld)
	if wOld.Code != http.StatusNotFound {
		t.Fatalf("expected legacy /s/pub01 to return 404, got %d", wOld.Code)
	}

	// Seed 15 pull logs and prune to 5
	for i := 0; i < 15; i++ {
		h.Store.DB.Create(&model.PullLog{UserID: pubProf.Item.ID, TargetFormat: "mihomo", ClientIP: "127.0.0.1"})
	}
	h.prunePullLogs(5)
	var logCnt int64
	h.Store.DB.Model(&model.PullLog{}).Count(&logCnt)
	if logCnt != 5 {
		t.Errorf("expected pull_logs pruned to 5, got %d", logCnt)
	}
}

func TestBackupExportImportLatestFieldsAndGuard(t *testing.T) {
	r, h := setupTestServer(t)

	w := doJSON(t, r, "POST", "/api/auth/login", map[string]string{"password": "admin12345"}, "")
	var loginRes struct{ Token string }
	_ = json.Unmarshal(w.Body.Bytes(), &loginRes)
	tok := loginRes.Token

	// Seed node, group, user with nicknames/extra IDs/sort order, and custom setting
	w = doJSON(t, r, "POST", "/api/nodes", map[string]any{
		"name":     "US-Node",
		"protocol": "socks5",
		"server":   "us.example.com",
		"port":     1080,
		"enabled":  true,
		"config":   map[string]any{"username": "u", "password": "p"},
	}, tok)
	var nodeRes struct{ Item model.Node }
	_ = json.Unmarshal(w.Body.Bytes(), &nodeRes)
	h.Store.DB.Model(&model.Node{}).Where("id = ?", nodeRes.Item.ID).Update("sort_order", 7)

	w = doJSON(t, r, "POST", "/api/groups", map[string]any{
		"name":        "US-Group",
		"strategy":    "url-test",
		"match_rules": map[string]any{"match_all": true},
	}, tok)
	var grpRes struct{ Item model.NodeGroup }
	_ = json.Unmarshal(w.Body.Bytes(), &grpRes)
	h.Store.DB.Model(&model.NodeGroup{}).Where("id = ?", grpRes.Item.ID).Update("sort_order", 3)

	w = doJSON(t, r, "POST", "/api/users", map[string]any{
		"name":     "BackupUser",
		"short_id": "bkuser01",
		"base_template": map[string]any{
			"enable_mixed":    true,
			"mixed_port":      7890,
			"extra_group_ids": []uint{grpRes.Item.ID},
			"extra_node_ids":  []uint{nodeRes.Item.ID},
			"node_nicknames":  map[uint]string{nodeRes.Item.ID: "美国专线"},
			"group_nicknames": map[uint]string{grpRes.Item.ID: "美国分组别名"},
			"custom_rules":    []string{"DOMAIN-SUFFIX,example.com,DIRECT"},
		},
	}, tok)
	var userRes struct{ Item model.User }
	_ = json.Unmarshal(w.Body.Bytes(), &userRes)

	wL := doJSON(t, r, "POST", fmt.Sprintf("/api/users/%d/listeners", userRes.Item.ID), map[string]any{
		"name":        "in_7711",
		"protocol":    "vless",
		"listen_addr": "0.0.0.0",
		"port":        7711,
		"target_type": "direct",
		"config": map[string]any{
			"uuid":           "844bb0c8",
			"transport_type": "ws",
			"transport_path": "/ws",
		},
	}, tok)
	if wL.Code != http.StatusCreated {
		t.Fatalf("create vless listener failed: %d %s", wL.Code, wL.Body.String())
	}

	if err := h.Store.SetSetting(repository.SettingPublicBaseURL, "https://sub.example.com"); err != nil {
		t.Fatalf("set public_base_url: %v", err)
	}
	origSecret, _ := h.Store.GetSetting(repository.SettingJWTSecret)
	origPassHash, _ := h.Store.GetSetting(repository.SettingAdminPasswordHash)

	// Export
	wExp := doJSON(t, r, "GET", "/api/backup/export", nil, tok)
	if wExp.Code != http.StatusOK {
		t.Fatalf("export failed: %d %s", wExp.Code, wExp.Body.String())
	}
	var snap BackupSnapshot
	if err := json.Unmarshal(wExp.Body.Bytes(), &snap); err != nil {
		t.Fatalf("unmarshal snapshot: %v", err)
	}
	if _, leaked := snap.Settings[repository.SettingJWTSecret]; leaked {
		t.Fatalf("export leaked jwt_secret")
	}
	if _, leaked := snap.Settings[repository.SettingAdminPasswordHash]; leaked {
		t.Fatalf("export leaked admin_password_hash")
	}

	// Guard: empty JSON must be rejected without wiping DB
	wEmpty := doJSON(t, r, "POST", "/api/backup/import", map[string]any{}, tok)
	if wEmpty.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty backup payload, got %d %s", wEmpty.Code, wEmpty.Body.String())
	}
	var nodeCount int64
	h.Store.DB.Model(&model.Node{}).Count(&nodeCount)
	if nodeCount != 1 {
		t.Fatalf("empty backup payload should not wipe nodes, got count=%d", nodeCount)
	}

	// Mutate settings before restore to verify stale non-secret keys are cleaned
	_ = h.Store.SetSetting("stale_custom_key", "should-be-removed")
	_ = h.Store.SetSetting(repository.SettingPublicBaseURL, "https://dirty.example.com")

	// Import snapshot
	var rawSnap map[string]any
	_ = json.Unmarshal(wExp.Body.Bytes(), &rawSnap)
	wImp := doJSON(t, r, "POST", "/api/backup/import", rawSnap, tok)
	if wImp.Code != http.StatusOK {
		t.Fatalf("import failed: %d %s", wImp.Code, wImp.Body.String())
	}

	// Verify restored settings & preserved auth secrets
	if v, _ := h.Store.GetSetting(repository.SettingPublicBaseURL); v != "https://sub.example.com" {
		t.Fatalf("expected public_base_url restored, got %q", v)
	}
	if v, err := h.Store.GetSetting("stale_custom_key"); err == nil && v != "" {
		t.Fatalf("expected stale non-secret setting to be removed, got %q", v)
	}
	if v, _ := h.Store.GetSetting(repository.SettingJWTSecret); v != origSecret {
		t.Fatalf("jwt_secret changed after backup import")
	}
	if v, _ := h.Store.GetSetting(repository.SettingAdminPasswordHash); v != origPassHash {
		t.Fatalf("admin_password_hash changed after backup import")
	}

	// Verify latest node/group/user fields
	var restoredNode model.Node
	h.Store.DB.First(&restoredNode, nodeRes.Item.ID)
	if restoredNode.SortOrder != 7 {
		t.Fatalf("expected node sort_order=7, got %d", restoredNode.SortOrder)
	}
	var restoredGrp model.NodeGroup
	h.Store.DB.First(&restoredGrp, grpRes.Item.ID)
	if restoredGrp.SortOrder != 3 {
		t.Fatalf("expected group sort_order=3, got %d", restoredGrp.SortOrder)
	}
	var restoredUser model.User
	h.Store.DB.First(&restoredUser, userRes.Item.ID)
	tpl := restoredUser.ParseBaseTemplate()
	if tpl.NodeNicknames[nodeRes.Item.ID] != "美国专线" || tpl.GroupNicknames[grpRes.Item.ID] != "美国分组别名" {
		t.Fatalf("expected nicknames restored, got node=%v group=%v", tpl.NodeNicknames, tpl.GroupNicknames)
	}
	if len(tpl.ExtraNodeIDs) != 1 || tpl.ExtraNodeIDs[0] != nodeRes.Item.ID || len(tpl.ExtraGroupIDs) != 1 || tpl.ExtraGroupIDs[0] != grpRes.Item.ID {
		t.Fatalf("expected extra IDs restored, got nodes=%v groups=%v", tpl.ExtraNodeIDs, tpl.ExtraGroupIDs)
	}
	var restoredListener model.UserListener
	if err := h.Store.DB.Where("user_id = ? AND port = ?", userRes.Item.ID, 7711).First(&restoredListener).Error; err != nil {
		t.Fatalf("expected restored vless listener: %v", err)
	}
	if cfg := restoredListener.ParseConfig(); cfg.UUID != "844bb0c8" || cfg.TransportType != "ws" || cfg.TransportPath != "/ws" {
		t.Fatalf("expected restored vless ListenerConfig, got %+v", cfg)
	}
}
