package handler

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"backend/internal/config"
	"backend/internal/model"
	"backend/internal/prober"
	"backend/internal/repository"
	"backend/internal/scheduler"

	"github.com/gin-gonic/gin"
)

func setupTestServer(t *testing.T) (*gin.Engine, *Handler) {
	t.Helper()
	t.Setenv("ADMIN_PASSWORD", "admin12345")
	gin.SetMode(gin.TestMode)
	cfg := config.Load()
	cfg.DBPath = ":memory:"
	cfg.MihomoBin = "/nonexistent-mihomo"
	store, err := repository.Open(cfg)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	sched := scheduler.New(store)
	prb := prober.New(store)
	h := New(store, sched, prb)
	r := gin.New()
	h.RegisterRoutes(r)
	return r, h
}

func doJSON(t *testing.T, r http.Handler, method, path string, body any, token string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestEndToEndWorkflow(t *testing.T) {
	r, _ := setupTestServer(t)

	// 1. Auth: always initialized -> unauthorized without token -> login with ADMIN_PASSWORD
	w := doJSON(t, r, "GET", "/api/auth/status", nil, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"initialized":true`) {
		t.Fatalf("unexpected auth status: %d %s", w.Code, w.Body.String())
	}

	w = doJSON(t, r, "GET", "/api/dashboard", nil, "")
	if w.Code != 401 {
		t.Fatalf("expected 401 on protected endpoint, got %d", w.Code)
	}

	wBad := doJSON(t, r, "POST", "/api/auth/login", map[string]string{"password": "wrong-password"}, "")
	if wBad.Code != 401 {
		t.Fatalf("expected 401 on wrong password login, got %d %s", wBad.Code, wBad.Body.String())
	}

	w = doJSON(t, r, "POST", "/api/auth/login", map[string]string{"password": "admin12345"}, "")
	if w.Code != 200 {
		t.Fatalf("auth login failed: %d %s", w.Code, w.Body.String())
	}
	var authResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &authResp)
	tok := authResp.Token
	if tok == "" {
		t.Fatal("expected JWT token from login")
	}

	// 2. Mock upstream subscription server (with stable fingerprint test across 2 syncs)
	subContent := `
proxies:
  - name: "🇭🇰 香港 01"
    type: vless
    server: hk1.test.local
    port: 443
    uuid: 11111111-1111-1111-1111-111111111111
    tls: true
  - name: "🇯🇵 日本 01"
    type: trojan
    server: jp1.test.local
    port: 443
    password: jppass
`
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Subscription-Userinfo", "upload=100; download=200; total=10000; expire=1899999999")
		_, _ = w.Write([]byte(subContent))
	}))
	defer upstream.Close()

	w = doJSON(t, r, "POST", "/api/subscriptions", map[string]any{
		"name":        "MockAirport",
		"url":         upstream.URL,
		"name_prefix": "[Mock] ",
		"sync_now":    true,
	}, tok)
	if w.Code != 201 {
		t.Fatalf("create subscription failed: %d %s", w.Code, w.Body.String())
	}
	var subResp struct {
		Item struct {
			ID        uint `json:"id"`
			NodeCount int  `json:"node_count"`
		} `json:"item"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &subResp)
	if subResp.Item.NodeCount != 2 {
		t.Fatalf("expected 2 synced nodes, got %d (%s)", subResp.Item.NodeCount, w.Body.String())
	}

	// Override region on node 1, then update upstream (rename node 1, remove node 2, add SG node 3)
	w = doJSON(t, r, "GET", "/api/nodes", nil, tok)
	var listNodes struct {
		Items []struct {
			ID   uint   `json:"id"`
			Name string `json:"name"`
		} `json:"items"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &listNodes)
	firstNodeID := listNodes.Items[0].ID

	w = doJSON(t, r, "PUT", fmt.Sprintf("/api/nodes/%d", firstNodeID), map[string]any{
		"region_override": "TW",
	}, tok)
	if w.Code != 200 {
		t.Fatalf("update region override failed: %d %s", w.Code, w.Body.String())
	}

	// Change upstream: node 1 renamed (same fingerprint!), node 2 removed, node 3 added
	subContent = `
proxies:
  - name: "🇭🇰 香港 01-改名"
    type: vless
    server: hk1.test.local
    port: 443
    uuid: 11111111-1111-1111-1111-111111111111
    tls: true
  - name: "🇸🇬 新加坡 01"
    type: ss
    server: sg1.test.local
    port: 8388
    cipher: aes-256-gcm
    password: sspass
`
	w = doJSON(t, r, "POST", fmt.Sprintf("/api/subscriptions/%d/sync", subResp.Item.ID), nil, tok)
	if w.Code != 200 {
		t.Fatalf("re-sync failed: %d %s", w.Code, w.Body.String())
	}
	// Verify region_override "TW" was preserved on firstNodeID!
	w = doJSON(t, r, "GET", "/api/nodes?region=TW", nil, tok)
	if !strings.Contains(w.Body.String(), "香港 01-改名") {
		t.Fatalf("stable fingerprint failed to preserve region_override TW: %s", w.Body.String())
	}

	// 3. Auto-generate region groups
	w = doJSON(t, r, "POST", "/api/groups/auto-regions", nil, tok)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"created":2`) {
		t.Fatalf("auto-regions failed: %d %s", w.Code, w.Body.String())
	}

	w = doJSON(t, r, "GET", "/api/groups", nil, tok)
	var grpResp struct {
		Items []struct {
			ID   uint   `json:"id"`
			Name string `json:"name"`
		} `json:"items"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &grpResp)
	if len(grpResp.Items) != 2 {
		t.Fatalf("expected 2 groups, got %d", len(grpResp.Items))
	}

	// 4. Create profile + batch create multi-SOCKS listeners + verify conflict check
	w = doJSON(t, r, "POST", "/api/users", map[string]any{
		"name":     "Office Multi-Socks",
		"short_id": "office01",
	}, tok)
	if w.Code != 201 {
		t.Fatalf("create profile failed: %d %s", w.Code, w.Body.String())
	}
	var profResp struct {
		Item struct {
			ID uint `json:"id"`
		} `json:"item"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &profResp)

	w = doJSON(t, r, "POST", fmt.Sprintf("/api/users/%d/listeners/batch", profResp.Item.ID), map[string]any{
		"start_port":  10801,
		"listen_addr": "127.0.0.1",
		"protocol":    "mixed",
		"username":    "u",
		"password":    "p",
		"group_ids":   []uint{grpResp.Items[0].ID, grpResp.Items[1].ID},
	}, tok)
	if w.Code != 201 {
		t.Fatalf("batch listeners failed: %d %s", w.Code, w.Body.String())
	}

	// Unsupported protocols (socks/http) must be rejected with 400
	for _, legacyProto := range []string{"socks", "http"} {
		wBad := doJSON(t, r, "POST", fmt.Sprintf("/api/users/%d/listeners", profResp.Item.ID), map[string]any{
			"name":        "bad-" + legacyProto,
			"protocol":    legacyProto,
			"port":        10888,
			"target_type": "direct",
		}, tok)
		if wBad.Code != 400 {
			t.Fatalf("expected 400 for removed protocol %s, got %d %s", legacyProto, wBad.Code, wBad.Body.String())
		}
	}

	// VLESS & Hysteria2 create + validation
	wBadVless := doJSON(t, r, "POST", fmt.Sprintf("/api/users/%d/listeners", profResp.Item.ID), map[string]any{
		"name":        "bad_vless",
		"protocol":    "vless",
		"port":        7710,
		"target_type": "direct",
	}, tok)
	if wBadVless.Code != 400 {
		t.Fatalf("expected 400 for vless missing uuid, got %d %s", wBadVless.Code, wBadVless.Body.String())
	}
	wVless := doJSON(t, r, "POST", fmt.Sprintf("/api/users/%d/listeners", profResp.Item.ID), map[string]any{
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
	if wVless.Code != 201 {
		t.Fatalf("create vless listener failed: %d %s", wVless.Code, wVless.Body.String())
	}
	wHy2 := doJSON(t, r, "POST", fmt.Sprintf("/api/users/%d/listeners", profResp.Item.ID), map[string]any{
		"name":        "in_8443",
		"protocol":    "hysteria2",
		"listen_addr": "0.0.0.0",
		"port":        8443,
		"password":    "186n1111",
		"target_type": "direct",
		"config": map[string]any{
			"obfs_password":  "vmi2222",
			"cert_path":      "./certs/example.top/fullchain.pem",
			"key_path":       "./certs/example.top/privkey.pem",
			"masquerade_url": "https://www.example.top",
		},
	}, tok)
	if wHy2.Code != 201 {
		t.Fatalf("create hysteria2 listener failed: %d %s", wHy2.Code, wHy2.Body.String())
	}

	// Duplicate port must fail with 409
	w = doJSON(t, r, "POST", fmt.Sprintf("/api/users/%d/listeners", profResp.Item.ID), map[string]any{
		"port":        10801,
		"target_type": "direct",
	}, tok)
	if w.Code != 409 {
		t.Fatalf("expected 409 port conflict, got %d %s", w.Code, w.Body.String())
	}

	// Empty listen_addr ("不限") must be preserved as empty string on create & update
	w = doJSON(t, r, "POST", fmt.Sprintf("/api/users/%d/listeners", profResp.Item.ID), map[string]any{
		"name":        "any-addr",
		"protocol":    "mixed",
		"listen_addr": "",
		"port":        10899,
		"target_type": "direct",
	}, tok)
	if w.Code != 201 {
		t.Fatalf("create listener with empty listen_addr failed: %d %s", w.Code, w.Body.String())
	}
	var emptyListenerResp struct {
		Item struct {
			ID         uint   `json:"id"`
			ListenAddr string `json:"listen_addr"`
		} `json:"item"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &emptyListenerResp)
	if emptyListenerResp.Item.ListenAddr != "" {
		t.Fatalf("expected empty listen_addr to be saved as '', got %q", emptyListenerResp.Item.ListenAddr)
	}
	w = doJSON(t, r, "PUT", fmt.Sprintf("/api/users/%d/listeners/%d", profResp.Item.ID, emptyListenerResp.Item.ID), map[string]any{
		"name":        "any-addr",
		"protocol":    "mixed",
		"listen_addr": "127.0.0.1",
		"port":        10899,
		"target_type": "direct",
	}, tok)
	if w.Code != 200 {
		t.Fatalf("update listener listen_addr to 127.0.0.1 failed: %d %s", w.Code, w.Body.String())
	}
	w = doJSON(t, r, "PUT", fmt.Sprintf("/api/users/%d/listeners/%d", profResp.Item.ID, emptyListenerResp.Item.ID), map[string]any{
		"name":        "any-addr",
		"protocol":    "mixed",
		"listen_addr": "",
		"port":        10899,
		"target_type": "direct",
	}, tok)
	if w.Code != 200 {
		t.Fatalf("clear listener listen_addr failed: %d %s", w.Code, w.Body.String())
	}
	_ = json.Unmarshal(w.Body.Bytes(), &emptyListenerResp)
	if emptyListenerResp.Item.ListenAddr != "" {
		t.Fatalf("expected cleared listen_addr to be '', got %q", emptyListenerResp.Item.ListenAddr)
	}
	w = doJSON(t, r, "DELETE", fmt.Sprintf("/api/users/%d/listeners/%d", profResp.Item.ID, emptyListenerResp.Item.ID), nil, tok)
	if w.Code != 200 {
		t.Fatalf("delete empty listen_addr listener failed: %d %s", w.Code, w.Body.String())
	}

	// 5. Public /sub/:shortId fetch with Mihomo, Sing-box & Shadowrocket/V2Ray UA detection
	reqMH := httptest.NewRequest("GET", "/sub/office01", nil)
	reqMH.Header.Set("User-Agent", "ClashVerge/1.7 (mihomo)")
	wMH := httptest.NewRecorder()
	r.ServeHTTP(wMH, reqMH)
	if wMH.Code != 200 || !strings.Contains(wMH.Body.String(), "listeners:") {
		t.Fatalf("mihomo public fetch unexpected: code=%d hdr=%v body=%s", wMH.Code, wMH.Header(), wMH.Body.String())
	}
	if ui := wMH.Header().Get("Subscription-Userinfo"); ui != "" {
		t.Fatalf("expected Subscription-Userinfo header to be removed, got %q", ui)
	}
	wantMHCD := fmt.Sprintf("attachment; filename=\"office01.yaml\"; filename*=UTF-8''%s", url.PathEscape("Office Multi-Socks"))
	if cd := wMH.Header().Get("Content-Disposition"); cd != wantMHCD {
		t.Fatalf("mihomo Content-Disposition mismatch: got %q, want %q", cd, wantMHCD)
	}

	reqSB := httptest.NewRequest("GET", "/sub/office01", nil)
	reqSB.Header.Set("User-Agent", "SFA/1.11.0 sing-box")
	wSB := httptest.NewRecorder()
	r.ServeHTTP(wSB, reqSB)
	if wSB.Code != 200 || !strings.Contains(wSB.Body.String(), `"inbounds"`) || !strings.Contains(wSB.Body.String(), `"listen_port": 10801`) {
		t.Fatalf("singbox public fetch unexpected: code=%d body=%s", wSB.Code, wSB.Body.String())
	}
	if ui := wSB.Header().Get("Subscription-Userinfo"); ui != "" {
		t.Fatalf("expected singbox Subscription-Userinfo header to be removed, got %q", ui)
	}
	wantSBCD := fmt.Sprintf("attachment; filename=\"office01.json\"; filename*=UTF-8''%s", url.PathEscape("Office Multi-Socks"))
	if cd := wSB.Header().Get("Content-Disposition"); cd != wantSBCD {
		t.Fatalf("singbox Content-Disposition mismatch: got %q, want %q", cd, wantSBCD)
	}

	// Custom display name via /sub/:shortId/:name
	reqNamed := httptest.NewRequest("GET", "/sub/office01/"+url.PathEscape("新名称"), nil)
	wNamed := httptest.NewRecorder()
	r.ServeHTTP(wNamed, reqNamed)
	wantNamedCD := fmt.Sprintf("attachment; filename=\"office01.yaml\"; filename*=UTF-8''%s", url.PathEscape("新名称"))
	if wNamed.Code != 200 || wNamed.Header().Get("Content-Disposition") != wantNamedCD {
		t.Fatalf("custom name /sub/:shortId/:name unexpected: code=%d cd=%q want=%q", wNamed.Code, wNamed.Header().Get("Content-Disposition"), wantNamedCD)
	}

	// Shadowrocket UA auto-detection & ?t=v explicit parameter
	reqSR := httptest.NewRequest("GET", "/sub/office01", nil)
	reqSR.Header.Set("User-Agent", "Shadowrocket/2.2.50")
	wSR := httptest.NewRecorder()
	r.ServeHTTP(wSR, reqSR)
	wantSRCD := fmt.Sprintf("attachment; filename=\"office01.txt\"; filename*=UTF-8''%s", url.PathEscape("Office Multi-Socks"))
	if wSR.Code != 200 || wSR.Header().Get("Content-Disposition") != wantSRCD || wSR.Header().Get("Subscription-Userinfo") != "" {
		t.Fatalf("shadowrocket public fetch unexpected: code=%d hdr=%v", wSR.Code, wSR.Header())
	}
	decodedSR, decErr := base64.StdEncoding.DecodeString(wSR.Body.String())
	if decErr != nil || !strings.Contains(string(decodedSR), "://") {
		t.Fatalf("expected valid base64 URI list for shadowrocket, err=%v body=%q", decErr, wSR.Body.String())
	}

	// Short query parameter ?t=m, ?t=s and ?t=v
	wTm := doJSON(t, r, "GET", "/sub/office01?t=m", nil, "")
	if wTm.Code != 200 || !strings.Contains(wTm.Body.String(), "listeners:") {
		t.Fatalf("?t=m public fetch unexpected: code=%d body=%s", wTm.Code, wTm.Body.String())
	}
	wTs := doJSON(t, r, "GET", "/sub/office01?t=s", nil, "")
	if wTs.Code != 200 || !strings.Contains(wTs.Body.String(), `"inbounds"`) {
		t.Fatalf("?t=s public fetch unexpected: code=%d body=%s", wTs.Code, wTs.Body.String())
	}
	wTv := doJSON(t, r, "GET", "/sub/office01?t=v", nil, "")
	if wTv.Code != 200 || wTv.Body.String() != wSR.Body.String() {
		t.Fatalf("?t=v public fetch unexpected: code=%d body=%s", wTv.Code, wTv.Body.String())
	}

	// Non-existent shortId -> 404
	w404 := doJSON(t, r, "GET", "/sub/does-not-exist", nil, "")
	if w404.Code != 404 {
		t.Fatalf("expected 404 for unknown short_id, got %d", w404.Code)
	}

	// 6. Backup export & import roundtrip
	wExp := doJSON(t, r, "GET", "/api/backup/export", nil, tok)
	if wExp.Code != 200 {
		t.Fatalf("export backup failed: %d", wExp.Code)
	}
	var snap map[string]any
	_ = json.Unmarshal(wExp.Body.Bytes(), &snap)

	wImp := doJSON(t, r, "POST", "/api/backup/import", snap, tok)
	if wImp.Code != 200 || !strings.Contains(wImp.Body.String(), `"listeners":4`) {
		t.Fatalf("import backup failed: %d %s", wImp.Code, wImp.Body.String())
	}

	// 7. Edge cases: cycle detection via API (400), disabled profile returns 404, invalid short_id (400)
	wCyc := doJSON(t, r, "PUT", fmt.Sprintf("/api/groups/%d", grpResp.Items[0].ID), map[string]any{
		"name":             grpResp.Items[0].Name,
		"nested_group_ids": []uint{grpResp.Items[0].ID},
	}, tok)
	if wCyc.Code != 400 {
		t.Fatalf("expected 400 for self-nested group cycle, got %d %s", wCyc.Code, wCyc.Body.String())
	}

	wBadShort := doJSON(t, r, "POST", "/api/users", map[string]any{
		"name":     "Bad",
		"short_id": "a",
	}, tok)
	if wBadShort.Code != 400 {
		t.Fatalf("expected 400 for invalid short_id, got %d %s", wBadShort.Code, wBadShort.Body.String())
	}

	wShort2 := doJSON(t, r, "POST", "/api/users", map[string]any{
		"name":     "TwoChar",
		"short_id": "ab",
	}, tok)
	if wShort2.Code != 201 {
		t.Fatalf("expected 201 for 2-char short_id, got %d %s", wShort2.Code, wShort2.Body.String())
	}

	// Disable profile -> /sub/office01 must return 404
	disabled := false
	wDis := doJSON(t, r, "PUT", fmt.Sprintf("/api/users/%d", profResp.Item.ID), map[string]any{
		"name":    "Office Multi-Socks",
		"enabled": &disabled,
	}, tok)
	if wDis.Code != 200 {
		t.Fatalf("disable profile failed: %d %s", wDis.Code, wDis.Body.String())
	}
	w404Disabled := doJSON(t, r, "GET", "/sub/office01", nil, "")
	if w404Disabled.Code != 404 {
		t.Fatalf("expected 404 for disabled profile, got %d", w404Disabled.Code)
	}

	// 8. Parse single node URI without persisting
	wParse := doJSON(t, r, "POST", "/api/nodes/parse", map[string]any{
		"content": "ss://YWVzLTEyOC1nY206cGFzc0AxLjIuMy40OjgzODg=#HK-Test",
	}, tok)
	if wParse.Code != 200 || !strings.Contains(wParse.Body.String(), `"protocol":"ss"`) || !strings.Contains(wParse.Body.String(), `"server":"1.2.3.4"`) {
		t.Fatalf("parse node uri failed: code=%d body=%s", wParse.Code, wParse.Body.String())
	}
	wParseBad := doJSON(t, r, "POST", "/api/nodes/parse", map[string]any{
		"content": "not-a-valid-node-uri",
	}, tok)
	if wParseBad.Code != 400 {
		t.Fatalf("expected 400 for invalid node uri, got %d %s", wParseBad.Code, wParseBad.Body.String())
	}
}

func TestUpdateSettingsEmptyListenAddr(t *testing.T) {
	r, _ := setupTestServer(t)
	wLogin := doJSON(t, r, "POST", "/api/auth/login", map[string]string{"password": "admin12345"}, "")
	if wLogin.Code != 200 {
		t.Fatalf("auth login failed: %d %s", wLogin.Code, wLogin.Body.String())
	}
	var authResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(wLogin.Body.Bytes(), &authResp)
	tok := authResp.Token

	wPut := doJSON(t, r, "PUT", "/api/settings", map[string]any{
		"default_listen_addr": "",
		"public_base_url":     "https://sub.example.com/",
	}, tok)
	if wPut.Code != 200 {
		t.Fatalf("update settings failed: %d %s", wPut.Code, wPut.Body.String())
	}

	var resp struct {
		Settings struct {
			DefaultListenAddr string `json:"default_listen_addr"`
			PublicBaseURL     string `json:"public_base_url"`
		} `json:"settings"`
	}
	if err := json.Unmarshal(wPut.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal settings response: %v", err)
	}
	if resp.Settings.DefaultListenAddr != "" {
		t.Fatalf("expected empty default_listen_addr, got %q", resp.Settings.DefaultListenAddr)
	}
	if resp.Settings.PublicBaseURL != "https://sub.example.com" {
		t.Fatalf("expected trimmed public_base_url, got %q", resp.Settings.PublicBaseURL)
	}
}

func TestSystemLogsCategoryAndPullRecording(t *testing.T) {
	r, h := setupTestServer(t)
	wLogin := doJSON(t, r, "POST", "/api/auth/login", map[string]string{"password": "admin12345"}, "")
	if wLogin.Code != 200 {
		t.Fatalf("auth login failed: %d %s", wLogin.Code, wLogin.Body.String())
	}
	var authResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(wLogin.Body.Bytes(), &authResp)
	tok := authResp.Token

	// Pull non-existent shortId -> should log failure user_pull
	w404 := doJSON(t, r, "GET", "/sub/missing99?t=s", nil, "")
	if w404.Code != 404 {
		t.Fatalf("expected 404, got %d", w404.Code)
	}

	// Add a node_probe log directly to verify category filtering
	h.Store.AddSystemLog(model.SystemLog{
		Category: model.LogCategoryNodeProbe,
		Success:  true,
		Summary:  "HK-01",
		Detail:   "平台 自建 · 节点 HK-01 · 32 ms",
	})

	wUserLogs := doJSON(t, r, "GET", "/api/logs?category=user_pull&limit=50", nil, tok)
	if wUserLogs.Code != 200 {
		t.Fatalf("GET /api/logs failed: %d %s", wUserLogs.Code, wUserLogs.Body.String())
	}
	var logsResp struct {
		Items []model.SystemLog `json:"items"`
	}
	if err := json.Unmarshal(wUserLogs.Body.Bytes(), &logsResp); err != nil {
		t.Fatalf("unmarshal logs: %v", err)
	}
	if len(logsResp.Items) != 1 || logsResp.Items[0].Success || !strings.Contains(logsResp.Items[0].Detail, "/sub/missing99?t=s") {
		t.Fatalf("unexpected user_pull logs: %+v", logsResp.Items)
	}
}

func TestSystemLogsPagination(t *testing.T) {
	r, h := setupTestServer(t)
	wLogin := doJSON(t, r, "POST", "/api/auth/login", map[string]string{"password": "admin12345"}, "")
	if wLogin.Code != 200 {
		t.Fatalf("auth login failed: %d %s", wLogin.Code, wLogin.Body.String())
	}
	var authResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(wLogin.Body.Bytes(), &authResp)
	tok := authResp.Token

	for i := 1; i <= 55; i++ {
		cat := model.LogCategoryNodeProbe
		if i%2 == 0 {
			cat = model.LogCategorySubSync
		}
		h.Store.AddSystemLog(model.SystemLog{
			Category: cat,
			Success:  true,
			Summary:  fmt.Sprintf("log-%02d", i),
			Detail:   fmt.Sprintf("detail-%02d", i),
		})
	}

	type pageResp struct {
		Items      []model.SystemLog `json:"items"`
		Total      int64             `json:"total"`
		Page       int               `json:"page"`
		PageSize   int               `json:"page_size"`
		TotalPages int               `json:"total_pages"`
	}

	// Page 1 of 50
	w1 := doJSON(t, r, "GET", "/api/logs?page=1&page_size=50", nil, tok)
	if w1.Code != 200 {
		t.Fatalf("page 1 failed: %d %s", w1.Code, w1.Body.String())
	}
	var p1 pageResp
	_ = json.Unmarshal(w1.Body.Bytes(), &p1)
	if p1.Total != 55 || p1.Page != 1 || p1.PageSize != 50 || p1.TotalPages != 2 || len(p1.Items) != 50 {
		t.Fatalf("unexpected page 1 response: total=%d page=%d size=%d pages=%d len=%d",
			p1.Total, p1.Page, p1.PageSize, p1.TotalPages, len(p1.Items))
	}

	// Page 2 of 50
	w2 := doJSON(t, r, "GET", "/api/logs?page=2&page_size=50", nil, tok)
	var p2 pageResp
	_ = json.Unmarshal(w2.Body.Bytes(), &p2)
	if p2.Total != 55 || p2.Page != 2 || len(p2.Items) != 5 {
		t.Fatalf("unexpected page 2 response: total=%d page=%d len=%d", p2.Total, p2.Page, len(p2.Items))
	}
	if p2.Items[0].ID >= p1.Items[len(p1.Items)-1].ID {
		t.Fatalf("expected page 2 items to be older than page 1 items")
	}

	// Category filter count (27 sub_sync items)
	wCat := doJSON(t, r, "GET", "/api/logs?category=sub_sync&page=2&page_size=20", nil, tok)
	var pCat pageResp
	_ = json.Unmarshal(wCat.Body.Bytes(), &pCat)
	if pCat.Total != 27 || pCat.TotalPages != 2 || len(pCat.Items) != 7 {
		t.Fatalf("unexpected category page response: total=%d pages=%d len=%d", pCat.Total, pCat.TotalPages, len(pCat.Items))
	}
}

func TestSubscriptionPrefixValidationAndDisplayName(t *testing.T) {
	r, h := setupTestServer(t)
	wLogin := doJSON(t, r, "POST", "/api/auth/login", map[string]string{"password": "admin12345"}, "")
	if wLogin.Code != 200 {
		t.Fatalf("auth login failed: %d %s", wLogin.Code, wLogin.Body.String())
	}
	var authResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(wLogin.Body.Bytes(), &authResp)
	tok := authResp.Token

	// Empty prefix -> 400
	wEmpty := doJSON(t, r, "POST", "/api/subscriptions", map[string]any{
		"name":        "SubA",
		"url":         "https://example.com/a",
		"name_prefix": "   ",
	}, tok)
	if wEmpty.Code != 400 {
		t.Fatalf("expected 400 for empty name_prefix, got %d %s", wEmpty.Code, wEmpty.Body.String())
	}

	// Prefix > 6 runes -> 400
	wLong := doJSON(t, r, "POST", "/api/subscriptions", map[string]any{
		"name":        "SubA",
		"url":         "https://example.com/a",
		"name_prefix": "1234567",
	}, tok)
	if wLong.Code != 400 {
		t.Fatalf("expected 400 for 7-char name_prefix, got %d %s", wLong.Code, wLong.Body.String())
	}

	// Valid prefix (1~6 runes) -> 201 and node display_name concatenates directly without separator
	wOK := doJSON(t, r, "POST", "/api/subscriptions", map[string]any{
		"name":        "DemoSub",
		"url":         "https://example.com/sub",
		"name_prefix": "DEMO",
	}, tok)
	if wOK.Code != 201 {
		t.Fatalf("expected 201 for valid name_prefix, got %d %s", wOK.Code, wOK.Body.String())
	}
	var subOut struct {
		Item model.Subscription `json:"item"`
	}
	_ = json.Unmarshal(wOK.Body.Bytes(), &subOut)
	sid := subOut.Item.ID
	node := model.Node{
		SubscriptionID: &sid,
		Fingerprint:    "fp-demo-hk2",
		Name:           "🇭🇰香港2",
		Protocol:       "vless",
		Server:         "hk2.example.com",
		Port:           443,
		ConfigJSON:     `{"uuid":"11111111-1111-1111-1111-111111111111"}`,
		Enabled:        true,
	}
	if err := h.Store.DB.Create(&node).Error; err != nil {
		t.Fatalf("create node: %v", err)
	}

	wNodes := doJSON(t, r, "GET", "/api/nodes", nil, tok)
	if wNodes.Code != 200 {
		t.Fatalf("list nodes failed: %d", wNodes.Code)
	}
	var listOut struct {
		Items []model.Node `json:"items"`
	}
	_ = json.Unmarshal(wNodes.Body.Bytes(), &listOut)
	if len(listOut.Items) != 1 || listOut.Items[0].DisplayName != "DEMO🇭🇰香港2" {
		t.Fatalf("expected display_name 'DEMO🇭🇰香港2', got %+v", listOut.Items)
	}
}

func TestReorderEndpointsAndForcedMixedPort(t *testing.T) {
	r, _ := setupTestServer(t)
	wLogin := doJSON(t, r, "POST", "/api/auth/login", map[string]string{"password": "admin12345"}, "")
	if wLogin.Code != 200 {
		t.Fatalf("auth login failed: %d %s", wLogin.Code, wLogin.Body.String())
	}
	var authResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(wLogin.Body.Bytes(), &authResp)
	tok := authResp.Token

	// 1. Reorder manual nodes
	wN1 := doJSON(t, r, "POST", "/api/nodes", map[string]any{
		"name": "N1", "protocol": "socks5", "server": "1.1.1.1", "port": 1080,
	}, tok)
	wN2 := doJSON(t, r, "POST", "/api/nodes", map[string]any{
		"name": "N2", "protocol": "socks5", "server": "2.2.2.2", "port": 1080,
	}, tok)
	var n1Out, n2Out struct {
		Item model.Node `json:"item"`
	}
	_ = json.Unmarshal(wN1.Body.Bytes(), &n1Out)
	_ = json.Unmarshal(wN2.Body.Bytes(), &n2Out)

	wNodeReorder := doJSON(t, r, "PUT", "/api/nodes/reorder", map[string]any{
		"ids": []uint{n2Out.Item.ID, n1Out.Item.ID},
	}, tok)
	if wNodeReorder.Code != 200 {
		t.Fatalf("reorder nodes failed: %d %s", wNodeReorder.Code, wNodeReorder.Body.String())
	}
	wNodesList := doJSON(t, r, "GET", "/api/nodes", nil, tok)
	var nodesList struct {
		Items []model.Node `json:"items"`
	}
	_ = json.Unmarshal(wNodesList.Body.Bytes(), &nodesList)
	if len(nodesList.Items) != 2 || nodesList.Items[0].ID != n2Out.Item.ID || nodesList.Items[1].ID != n1Out.Item.ID {
		t.Fatalf("unexpected node order after reorder: %+v", nodesList.Items)
	}

	// 2. Reorder groups
	wG1 := doJSON(t, r, "POST", "/api/groups", map[string]any{"name": "G1", "strategy": "select"}, tok)
	wG2 := doJSON(t, r, "POST", "/api/groups", map[string]any{"name": "G2", "strategy": "select"}, tok)
	var g1Out, g2Out struct {
		Item model.NodeGroup `json:"item"`
	}
	_ = json.Unmarshal(wG1.Body.Bytes(), &g1Out)
	_ = json.Unmarshal(wG2.Body.Bytes(), &g2Out)

	wGroupReorder := doJSON(t, r, "PUT", "/api/groups/reorder", map[string]any{
		"ids": []uint{g2Out.Item.ID, g1Out.Item.ID},
	}, tok)
	if wGroupReorder.Code != 200 {
		t.Fatalf("reorder groups failed: %d %s", wGroupReorder.Code, wGroupReorder.Body.String())
	}
	wGroupsList := doJSON(t, r, "GET", "/api/groups", nil, tok)
	var groupsList struct {
		Items []model.NodeGroup `json:"items"`
	}
	_ = json.Unmarshal(wGroupsList.Body.Bytes(), &groupsList)
	if len(groupsList.Items) != 2 || groupsList.Items[0].ID != g2Out.Item.ID || groupsList.Items[1].ID != g1Out.Item.ID {
		t.Fatalf("unexpected group order after reorder: %+v", groupsList.Items)
	}

	// 3. Reorder users and ensure enable_mixed is forced true
	wU1 := doJSON(t, r, "POST", "/api/users", map[string]any{
		"name": "U1", "short_id": "u1",
		"base_template": map[string]any{"enable_mixed": false, "mixed_port": 7890},
	}, tok)
	wU2 := doJSON(t, r, "POST", "/api/users", map[string]any{
		"name": "U2", "short_id": "u2",
	}, tok)
	var u1Out, u2Out struct {
		Item model.User `json:"item"`
	}
	_ = json.Unmarshal(wU1.Body.Bytes(), &u1Out)
	_ = json.Unmarshal(wU2.Body.Bytes(), &u2Out)
	if !u1Out.Item.BaseTemplate.EnableMixed || !u2Out.Item.BaseTemplate.EnableMixed {
		t.Fatalf("expected enable_mixed forced true, got u1=%v u2=%v", u1Out.Item.BaseTemplate.EnableMixed, u2Out.Item.BaseTemplate.EnableMixed)
	}

	wUserReorder := doJSON(t, r, "PUT", "/api/users/reorder", map[string]any{
		"ids": []uint{u2Out.Item.ID, u1Out.Item.ID},
	}, tok)
	if wUserReorder.Code != 200 {
		t.Fatalf("reorder users failed: %d %s", wUserReorder.Code, wUserReorder.Body.String())
	}
	wUsersList := doJSON(t, r, "GET", "/api/users", nil, tok)
	var usersList struct {
		Items []model.User `json:"items"`
	}
	_ = json.Unmarshal(wUsersList.Body.Bytes(), &usersList)
	if len(usersList.Items) != 2 || usersList.Items[0].ID != u2Out.Item.ID || usersList.Items[1].ID != u1Out.Item.ID {
		t.Fatalf("unexpected user order after reorder: %+v", usersList.Items)
	}
}

func TestUserListenersAndGroupsReorder(t *testing.T) {
	r, _ := setupTestServer(t)
	wLogin := doJSON(t, r, "POST", "/api/auth/login", map[string]string{"password": "admin12345"}, "")
	var authResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(wLogin.Body.Bytes(), &authResp)
	tok := authResp.Token

	wG1 := doJSON(t, r, "POST", "/api/groups", map[string]any{"name": "GroupA", "strategy": "select"}, tok)
	wG2 := doJSON(t, r, "POST", "/api/groups", map[string]any{"name": "GroupB", "strategy": "select"}, tok)
	var g1Out, g2Out struct {
		Item model.NodeGroup `json:"item"`
	}
	_ = json.Unmarshal(wG1.Body.Bytes(), &g1Out)
	_ = json.Unmarshal(wG2.Body.Bytes(), &g2Out)

	wU := doJSON(t, r, "POST", "/api/users", map[string]any{"name": "U-Order", "short_id": "uorder"}, tok)
	var uOut struct {
		Item model.User `json:"item"`
	}
	_ = json.Unmarshal(wU.Body.Bytes(), &uOut)
	uid := uOut.Item.ID

	// Create 2 listeners (even if enabled=false is passed, backend forces enabled=true)
	disabled := false
	wL1 := doJSON(t, r, "POST", fmt.Sprintf("/api/users/%d/listeners", uid), map[string]any{
		"name": "L1", "protocol": "mixed", "port": 11001, "target_type": "group", "target_id": g1Out.Item.ID, "enabled": &disabled,
	}, tok)
	wL2 := doJSON(t, r, "POST", fmt.Sprintf("/api/users/%d/listeners", uid), map[string]any{
		"name": "L2", "protocol": "mixed", "port": 11002, "target_type": "group", "target_id": g2Out.Item.ID,
	}, tok)
	var l1Out, l2Out struct {
		Item model.UserListener `json:"item"`
	}
	_ = json.Unmarshal(wL1.Body.Bytes(), &l1Out)
	_ = json.Unmarshal(wL2.Body.Bytes(), &l2Out)
	if !l1Out.Item.Enabled {
		t.Fatalf("expected listener enabled forced true")
	}

	// Reorder listeners: L2 before L1
	wLR := doJSON(t, r, "PUT", fmt.Sprintf("/api/users/%d/listeners/reorder", uid), map[string]any{
		"ids": []uint{l2Out.Item.ID, l1Out.Item.ID},
	}, tok)
	if wLR.Code != 200 {
		t.Fatalf("reorder listeners failed: %d %s", wLR.Code, wLR.Body.String())
	}

	// Reorder user groups: GroupB before GroupA
	wGR := doJSON(t, r, "PUT", fmt.Sprintf("/api/users/%d/groups/reorder", uid), map[string]any{
		"ids": []uint{g2Out.Item.ID, g1Out.Item.ID},
	}, tok)
	if wGR.Code != 200 {
		t.Fatalf("reorder user groups failed: %d %s", wGR.Code, wGR.Body.String())
	}

	wGet := doJSON(t, r, "GET", fmt.Sprintf("/api/users/%d", uid), nil, tok)
	var getOut struct {
		Item model.User `json:"item"`
	}
	_ = json.Unmarshal(wGet.Body.Bytes(), &getOut)
	if len(getOut.Item.Listeners) != 2 || getOut.Item.Listeners[0].ID != l2Out.Item.ID {
		t.Fatalf("unexpected listeners order: %+v", getOut.Item.Listeners)
	}
	if len(getOut.Item.BaseTemplate.GroupOrder) != 2 || getOut.Item.BaseTemplate.GroupOrder[0] != g2Out.Item.ID {
		t.Fatalf("unexpected group_order: %+v", getOut.Item.BaseTemplate.GroupOrder)
	}

	// Preview YAML should list GroupB before GroupA
	wPrev := doJSON(t, r, "GET", fmt.Sprintf("/api/users/%d/preview?target=mihomo", uid), nil, tok)
	if wPrev.Code != 200 {
		t.Fatalf("preview failed: %d %s", wPrev.Code, wPrev.Body.String())
	}
	body := wPrev.Body.String()
	idxB := strings.Index(body, "GroupB")
	idxA := strings.Index(body, "GroupA")
	if idxB == -1 || idxA == -1 || idxB > idxA {
		t.Fatalf("expected GroupB before GroupA in preview output: %s", body)
	}
}

func TestUserNodeNicknameSetClearAndExport(t *testing.T) {
	r, _ := setupTestServer(t)
	wLogin := doJSON(t, r, "POST", "/api/auth/login", map[string]string{"password": "admin12345"}, "")
	var authResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(wLogin.Body.Bytes(), &authResp)
	tok := authResp.Token

	wNode := doJSON(t, r, "POST", "/api/nodes", map[string]any{
		"name":     "OrigHK",
		"protocol": "ss",
		"server":   "hk.example.com",
		"port":     8388,
		"config": map[string]any{
			"method":   "aes-256-gcm",
			"password": "secret",
		},
	}, tok)
	if wNode.Code != 201 {
		t.Fatalf("create node failed: %d %s", wNode.Code, wNode.Body.String())
	}
	var nodeOut struct {
		Item model.Node `json:"item"`
	}
	_ = json.Unmarshal(wNode.Body.Bytes(), &nodeOut)

	wUser := doJSON(t, r, "POST", "/api/users", map[string]any{
		"name":     "NickUser",
		"short_id": "nick01",
		"base_template": map[string]any{
			"extra_node_ids": []uint{nodeOut.Item.ID},
		},
	}, tok)
	if wUser.Code != 201 {
		t.Fatalf("create user failed: %d %s", wUser.Code, wUser.Body.String())
	}
	var userOut struct {
		Item model.User `json:"item"`
	}
	_ = json.Unmarshal(wUser.Body.Bytes(), &userOut)

	// Set node nickname
	wNick := doJSON(t, r, "PUT", fmt.Sprintf("/api/users/%d/nodes/%d/nickname", userOut.Item.ID, nodeOut.Item.ID), map[string]any{
		"nickname": "  香港专线  ",
	}, tok)
	if wNick.Code != 200 || !strings.Contains(wNick.Body.String(), "香港专线") {
		t.Fatalf("set node nickname failed: %d %s", wNick.Code, wNick.Body.String())
	}

	// Verify /sub/:shortId and /preview use the nickname
	wSub := doJSON(t, r, "GET", "/sub/nick01?t=m", nil, "")
	if wSub.Code != 200 || !strings.Contains(wSub.Body.String(), "香港专线") || strings.Contains(wSub.Body.String(), "OrigHK") {
		t.Fatalf("expected /sub to use nickname, got: %s", wSub.Body.String())
	}
	wPrev := doJSON(t, r, "GET", fmt.Sprintf("/api/users/%d/preview?target=uri", userOut.Item.ID), nil, tok)
	if wPrev.Code != 200 || !strings.Contains(wPrev.Body.String(), url.PathEscape("香港专线")) {
		t.Fatalf("expected uri preview to use nickname, got: %s", wPrev.Body.String())
	}

	// Clear nickname -> restore original node name
	wClear := doJSON(t, r, "PUT", fmt.Sprintf("/api/users/%d/nodes/%d/nickname", userOut.Item.ID, nodeOut.Item.ID), map[string]any{
		"nickname": "   ",
	}, tok)
	if wClear.Code != 200 {
		t.Fatalf("clear node nickname failed: %d %s", wClear.Code, wClear.Body.String())
	}
	wSubAfter := doJSON(t, r, "GET", "/sub/nick01?t=m", nil, "")
	if wSubAfter.Code != 200 || !strings.Contains(wSubAfter.Body.String(), "OrigHK") || strings.Contains(wSubAfter.Body.String(), "香港专线") {
		t.Fatalf("expected /sub to restore original name after clearing nickname, got: %s", wSubAfter.Body.String())
	}
}

func TestUserGroupNicknameSetClearAndExport(t *testing.T) {
	r, _ := setupTestServer(t)
	wLogin := doJSON(t, r, "POST", "/api/auth/login", map[string]string{"password": "admin12345"}, "")
	var authResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(wLogin.Body.Bytes(), &authResp)
	tok := authResp.Token

	wGrp := doJSON(t, r, "POST", "/api/groups", map[string]any{"name": "OrigGroupA", "strategy": "select"}, tok)
	if wGrp.Code != 201 {
		t.Fatalf("create group failed: %d %s", wGrp.Code, wGrp.Body.String())
	}
	var grpOut struct {
		Item model.NodeGroup `json:"item"`
	}
	_ = json.Unmarshal(wGrp.Body.Bytes(), &grpOut)

	wU1 := doJSON(t, r, "POST", "/api/users", map[string]any{
		"name":     "User1",
		"short_id": "ugrp1",
		"base_template": map[string]any{
			"extra_group_ids": []uint{grpOut.Item.ID},
		},
	}, tok)
	wU2 := doJSON(t, r, "POST", "/api/users", map[string]any{
		"name":     "User2",
		"short_id": "ugrp2",
		"base_template": map[string]any{
			"extra_group_ids": []uint{grpOut.Item.ID},
		},
	}, tok)
	var u1Out, u2Out struct {
		Item model.User `json:"item"`
	}
	_ = json.Unmarshal(wU1.Body.Bytes(), &u1Out)
	_ = json.Unmarshal(wU2.Body.Bytes(), &u2Out)

	// Set group nickname only for User1
	wNick := doJSON(t, r, "PUT", fmt.Sprintf("/api/users/%d/groups/%d/nickname", u1Out.Item.ID, grpOut.Item.ID), map[string]any{
		"nickname": "  专属分组A  ",
	}, tok)
	if wNick.Code != 200 || !strings.Contains(wNick.Body.String(), "专属分组A") {
		t.Fatalf("set group nickname failed: %d %s", wNick.Code, wNick.Body.String())
	}

	// User1 export uses nickname; User2 remains isolated with original name
	wSub1 := doJSON(t, r, "GET", "/sub/ugrp1?t=m", nil, "")
	if wSub1.Code != 200 || !strings.Contains(wSub1.Body.String(), "专属分组A") || strings.Contains(wSub1.Body.String(), "OrigGroupA") {
		t.Fatalf("expected ugrp1 to use group nickname, got: %s", wSub1.Body.String())
	}
	wSub2 := doJSON(t, r, "GET", "/sub/ugrp2?t=m", nil, "")
	if wSub2.Code != 200 || !strings.Contains(wSub2.Body.String(), "OrigGroupA") || strings.Contains(wSub2.Body.String(), "专属分组A") {
		t.Fatalf("expected ugrp2 to remain isolated with original name, got: %s", wSub2.Body.String())
	}

	// Clear nickname on User1 -> restore original group name
	wClear := doJSON(t, r, "PUT", fmt.Sprintf("/api/users/%d/groups/%d/nickname", u1Out.Item.ID, grpOut.Item.ID), map[string]any{
		"nickname": "",
	}, tok)
	if wClear.Code != 200 {
		t.Fatalf("clear group nickname failed: %d %s", wClear.Code, wClear.Body.String())
	}
	wSub1After := doJSON(t, r, "GET", "/sub/ugrp1?t=m", nil, "")
	if wSub1After.Code != 200 || !strings.Contains(wSub1After.Body.String(), "OrigGroupA") || strings.Contains(wSub1After.Body.String(), "专属分组A") {
		t.Fatalf("expected ugrp1 to restore original group name, got: %s", wSub1After.Body.String())
	}
}

func TestParseNodeSingleClashYAMLAndTotal(t *testing.T) {
	r, _ := setupTestServer(t)
	wLogin := doJSON(t, r, "POST", "/api/auth/login", map[string]string{"password": "admin12345"}, "")
	if wLogin.Code != 200 {
		t.Fatalf("auth login failed: %d", wLogin.Code)
	}
	var authResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(wLogin.Body.Bytes(), &authResp)
	tok := authResp.Token

	// Single Clash YAML fragment
	wSingle := doJSON(t, r, "POST", "/api/nodes/parse", map[string]any{
		"content": "  - { name: 'g01-vl', type: 'vless', server: 'g01.example.top', port: '443', uuid: '844bb0c8-1111-2222-3333-444444444444', cipher: 'none', tls: true, udp: true, network: 'ws', ws-opts: {path: '/wl', headers: { Host: 'g01.example.top'}}}",
	}, tok)
	if wSingle.Code != 200 {
		t.Fatalf("parse single clash yaml failed: %d %s", wSingle.Code, wSingle.Body.String())
	}
	var singleOut struct {
		Item struct {
			Name     string `json:"name"`
			Protocol string `json:"protocol"`
			Port     int    `json:"port"`
		} `json:"item"`
		Total int `json:"total"`
	}
	_ = json.Unmarshal(wSingle.Body.Bytes(), &singleOut)
	if singleOut.Total != 1 || singleOut.Item.Name != "g01-vl" || singleOut.Item.Protocol != "vless" || singleOut.Item.Port != 443 {
		t.Fatalf("unexpected parse single response: %+v", singleOut)
	}

	// Multiple Clash YAML entries -> returns first item and total=2
	multiYAML := "  - { name: 'n1', type: 'vless', server: 'a.example.com', port: 443, uuid: '11111111-1111-1111-1111-111111111111' }\n  - { name: 'n2', type: 'hysteria2', server: 'b.example.com', port: 8443, password: 'pw' }"
	wMulti := doJSON(t, r, "POST", "/api/nodes/parse", map[string]any{"content": multiYAML}, tok)
	if wMulti.Code != 200 {
		t.Fatalf("parse multi clash yaml failed: %d %s", wMulti.Code, wMulti.Body.String())
	}
	var multiOut struct {
		Item struct {
			Name string `json:"name"`
		} `json:"item"`
		Total int `json:"total"`
	}
	_ = json.Unmarshal(wMulti.Body.Bytes(), &multiOut)
	if multiOut.Total != 2 || multiOut.Item.Name != "n1" {
		t.Fatalf("expected total=2 and first item n1, got %+v", multiOut)
	}
}

func TestHealthAndAuthStatusVersion(t *testing.T) {
	r, _ := setupTestServer(t)

	wHealth := doJSON(t, r, "GET", "/api/health", nil, "")
	if wHealth.Code != 200 {
		t.Fatalf("health failed: %d %s", wHealth.Code, wHealth.Body.String())
	}
	var healthOut struct {
		Status  string `json:"status"`
		Version string `json:"version"`
	}
	_ = json.Unmarshal(wHealth.Body.Bytes(), &healthOut)
	if healthOut.Status != "ok" || healthOut.Version == "" {
		t.Fatalf("unexpected health response: %+v", healthOut)
	}

	wAuth := doJSON(t, r, "GET", "/api/auth/status", nil, "")
	if wAuth.Code != 200 {
		t.Fatalf("auth status failed: %d %s", wAuth.Code, wAuth.Body.String())
	}
	var authOut struct {
		Version string `json:"version"`
	}
	_ = json.Unmarshal(wAuth.Body.Bytes(), &authOut)
	if authOut.Version != healthOut.Version {
		t.Fatalf("expected auth status version %q to match health version %q", authOut.Version, healthOut.Version)
	}
}
