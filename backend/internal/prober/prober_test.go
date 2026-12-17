package prober

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"backend/internal/config"
	"backend/internal/model"
	"backend/internal/repository"
)

func TestTCPingBehavior(t *testing.T) {
	// 1. Real local TCP listener should succeed with positive ms
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen failed: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port

	ms, pErr := TCPing("vless", "127.0.0.1", port, 2*time.Second)
	if ms < 1 || pErr != "" {
		t.Fatalf("expected positive tcping latency, got ms=%d err=%q", ms, pErr)
	}

	// 2. UDP-only protocols must clearly explain mihomo kernel requirement
	for _, proto := range []string{"hysteria2", "tuic"} {
		uMs, uErr := TCPing(proto, "127.0.0.1", port, 2*time.Second)
		if uMs != -1 || uErr == "" {
			t.Fatalf("expected -1 with explanation for %s, got ms=%d err=%q", proto, uMs, uErr)
		}
	}
}

func TestProberJobAndSSEReplay(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen failed: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port

	tmpBinDir := t.TempDir()
	fakeMihomo := filepath.Join(tmpBinDir, "mihomo")
	script := `#!/usr/bin/env python3
import sys, re, http.server, json
if "-v" in sys.argv:
    print("Mihomo Meta v1.19.0 test")
    sys.exit(0)
cfg_path = sys.argv[sys.argv.index("-f") + 1]
with open(cfg_path) as f:
    raw_cfg = f.read()
if "nameserver" not in raw_cfg or "ipv6: false" not in raw_cfg:
    sys.stderr.write("missing dns/ipv6 config\n")
    sys.exit(1)
m = re.search(r"external-controller:\s*['\"]?127\.0\.0\.1:(\d+)", raw_cfg)
port = int(m.group(1))
class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(json.dumps({"delay": 42}).encode())
    def log_message(self, *args):
        pass
http.server.ThreadingHTTPServer(("127.0.0.1", port), H).serve_forever()
`
	if err := os.WriteFile(fakeMihomo, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake mihomo: %v", err)
	}

	cfg := config.Load()
	cfg.DBPath = filepath.Join(tmpBinDir, "probe.db")
	cfg.MihomoBin = fakeMihomo
	store, err := repository.Open(cfg)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}

	n1 := model.Node{Name: "Local-TCP", Protocol: "vless", Server: "127.0.0.1", Port: port, AutoRegion: "HK", ConfigJSON: `{"uuid":"u1"}`, Enabled: true}
	n2 := model.Node{Name: "Local-HY2", Protocol: "hysteria2", Server: "127.0.0.1", Port: port, AutoRegion: "JP", ConfigJSON: `{"password":"p1"}`, Enabled: true}
	store.DB.Create(&n1)
	store.DB.Create(&n2)

	p := New(store)
	jobID, mode, total, err := p.StartJob(ProbeRequest{NodeIDs: []uint{n1.ID, n2.ID}})
	if err != nil {
		t.Fatalf("StartJob failed: %v", err)
	}
	if mode != "proxy_http" || total != 2 {
		t.Fatalf("expected proxy_http mode & 2 total, got mode=%s total=%d", mode, total)
	}

	// Subscribe and drain until done
	hist, ch, done, ok := p.Subscribe(jobID)
	if !ok {
		t.Fatal("job not found")
	}
	defer p.Unsubscribe(jobID, ch)

	seenResults := 0
	seenDone := false
	for _, ev := range hist {
		if ev.Type == "result" {
			seenResults++
		}
		if ev.Type == "done" {
			seenDone = true
		}
	}
	if !done && !seenDone && ch != nil {
		deadline := time.After(5 * time.Second)
	loop:
		for {
			select {
			case ev := <-ch:
				if ev.Type == "result" {
					seenResults++
				}
				if ev.Type == "done" {
					seenDone = true
					break loop
				}
			case <-deadline:
				t.Fatal("timed out waiting for probe job completion")
			}
		}
	}
	if seenResults != 2 || !seenDone {
		t.Fatalf("expected 2 results & done, got results=%d done=%v", seenResults, seenDone)
	}

	var updated1, updated2 model.Node
	store.DB.First(&updated1, n1.ID)
	store.DB.First(&updated2, n2.ID)
	if updated1.LastLatencyMs == nil || *updated1.LastLatencyMs < 1 {
		var got int
		if updated1.LastLatencyMs != nil {
			got = *updated1.LastLatencyMs
		}
		t.Errorf("expected positive DB latency for TCP node, got %v (val=%d)", updated1.LastLatencyMs, got)
	}
	if updated2.LastLatencyMs == nil || *updated2.LastLatencyMs < 1 {
		var got int
		if updated2.LastLatencyMs != nil {
			got = *updated2.LastLatencyMs
		}
		t.Errorf("expected positive DB latency for HY2 node via mihomo, got val=%d err=%q", got, updated2.LastProbeError)
	}
}

func TestProbeJobLargeBatchDoneNeverDropped(t *testing.T) {
	// Publish 120 events into a job before/while a subscriber is attached; done must always arrive and channel must close
	job := &probeJob{
		id:        "large-batch",
		bufSize:   136,
		listeners: make(map[chan ProbeEvent]struct{}),
		createdAt: time.Now(),
	}
	_, ch, done := job.subscribe()
	if done || ch == nil {
		t.Fatal("expected active channel")
	}
	for i := 1; i <= 120; i++ {
		lat := i
		job.publish(ProbeEvent{Type: "result", JobID: job.id, NodeID: uint(i), LatencyMs: &lat, Completed: i, Total: 120})
	}
	job.publish(ProbeEvent{Type: "done", JobID: job.id, Completed: 120, Total: 120})

	gotDone := false
	count := 0
	for ev := range ch {
		if ev.Type == "result" {
			count++
		}
		if ev.Type == "done" {
			gotDone = true
		}
	}
	if !gotDone || count != 120 {
		t.Fatalf("expected 120 results and done with closed channel, got count=%d done=%v", count, gotDone)
	}
}

func TestSaveProbeResultClearsStaleSpeedOnTimeout(t *testing.T) {
	cfg := config.Load()
	cfg.DBPath = ":memory:"
	cfg.MihomoBin = "/nonexistent-mihomo"
	store, err := repository.Open(cfg)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	spd := 42.5
	lat := 50
	n := model.Node{Name: "N1", Protocol: "vless", Server: "1.2.3.4", Port: 443, ConfigJSON: "{}", Enabled: true, LastLatencyMs: &lat, LastSpeedMbps: &spd}
	store.DB.Create(&n)

	p := New(store)
	p.saveProbeResult(n.ID, -1, nil, false, "tcping", "连接超时", time.Now())

	var reloaded model.Node
	store.DB.First(&reloaded, n.ID)
	if reloaded.LastSpeedMbps != nil {
		t.Fatalf("expected stale LastSpeedMbps cleared on timeout, got %v", *reloaded.LastSpeedMbps)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAllocFreePortsAndMihomoFastFailAndDelayClient(t *testing.T) {
	// 1. allocFreePorts must allocate distinct ports
	ports, err := allocFreePorts(5)
	if err != nil || len(ports) != 5 {
		t.Fatalf("allocFreePorts(5) failed: ports=%v err=%v", ports, err)
	}
	seen := map[int]bool{}
	for _, p := range ports {
		if p <= 0 || seen[p] {
			t.Fatalf("duplicate or invalid port allocated: %v", ports)
		}
		seen[p] = true
	}

	// 2. queryMihomoDelay via in-memory RoundTripper (sandbox-safe)
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if strings.Contains(r.URL.Path, "/p-1/delay") {
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(`{"delay":73}`)),
					Header:     make(http.Header),
				}, nil
			}
			return &http.Response{
				StatusCode: http.StatusGatewayTimeout,
				Body:       io.NopCloser(strings.NewReader(`{"message":"Timeout"}`)),
				Header:     make(http.Header),
			}, nil
		}),
	}
	if ms, errMsg := queryMihomoDelay(client, "http://mock.local", "p-1", "https://www.gstatic.com/generate_204", 3000); ms != 73 || errMsg != "" {
		t.Fatalf("expected 73ms ok, got ms=%d err=%q", ms, errMsg)
	}
	if ms, errMsg := queryMihomoDelay(client, "http://mock.local", "p-2", "https://www.gstatic.com/generate_204", 3000); ms != -1 || errMsg != "Timeout" {
		t.Fatalf("expected -1 Timeout, got ms=%d err=%q", ms, errMsg)
	}

	// 3. runMihomoProbe must fail fast (<2s) and capture stderr if mihomo binary exits early
	fakeBin := filepath.Join(t.TempDir(), "fake-mihomo.sh")
	if err := os.WriteFile(fakeBin, []byte("#!/bin/sh\necho 'parse config failed: invalid cipher' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatalf("write fake mihomo: %v", err)
	}
	cfg := config.Load()
	cfg.DBPath = ":memory:"
	store, _ := repository.Open(cfg)
	p := New(store)
	job := &probeJob{id: "ff", bufSize: 16, listeners: map[chan ProbeEvent]struct{}{}}
	nodes := []model.Node{{ID: 1, Name: "N1", Protocol: "ss", Server: "1.2.3.4", Port: 8388, ConfigJSON: `{"method":"bad"}`, Enabled: true}}

	start := time.Now()
	err = p.runMihomoProbe(job, nodes, true, fakeBin, "https://www.gstatic.com/generate_204", "https://example.com", 2000, 2000, 2, 1)
	elapsed := time.Since(start)
	if err == nil || !strings.Contains(err.Error(), "parse config failed") {
		t.Fatalf("expected stderr error from crashed mihomo, got: %v", err)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("expected fast fail (<2s), took %v", elapsed)
	}
}

func TestQueryMihomoDelayREST(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/proxies/p-1/delay":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"delay":84}`))
		case "/proxies/p-2/delay":
			w.WriteHeader(http.StatusGatewayTimeout)
			_, _ = w.Write([]byte(`{"message":"Timeout"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()

	client := &http.Client{Timeout: 2 * time.Second}
	ms, errMsg := queryMihomoDelay(client, ts.URL, "p-1", "https://www.gstatic.com/generate_204", 3000)
	if ms != 84 || errMsg != "" {
		t.Fatalf("expected 84ms ok, got ms=%d err=%q", ms, errMsg)
	}

	ms2, errMsg2 := queryMihomoDelay(client, ts.URL, "p-2", "https://www.gstatic.com/generate_204", 3000)
	if ms2 != -1 || errMsg2 != "Timeout" {
		t.Fatalf("expected -1 Timeout, got ms=%d err=%q", ms2, errMsg2)
	}
}

func TestStartJobFailsWithoutMihomo(t *testing.T) {
	tmp := t.TempDir()
	origWD, _ := os.Getwd()
	_ = os.Chdir(tmp)
	t.Cleanup(func() { _ = os.Chdir(origWD) })
	t.Setenv("PATH", tmp)

	cfg := &config.Config{DBPath: filepath.Join(tmp, "test.db"), GinMode: "test", MihomoBin: filepath.Join(tmp, "missing-mihomo")}
	store, err := repository.Open(cfg)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	n := model.Node{Name: "N1", Protocol: "vless", Server: "1.2.3.4", Port: 443, Enabled: true, ConfigJSON: `{"uuid":"u"}`}
	if err := store.DB.Create(&n).Error; err != nil {
		t.Fatalf("create node: %v", err)
	}

	p := New(store)
	// Only assert unavailable if /usr/local/bin/mihomo does not exist on host
	if _, err := os.Stat("/usr/local/bin/mihomo"); err != nil {
		st := p.Status()
		if st.MihomoAvailable || st.Mode != "unavailable" {
			t.Fatalf("expected unavailable status, got %+v", st)
		}
		if _, _, _, err := p.StartJob(ProbeRequest{}); err == nil {
			t.Fatalf("expected StartJob to fail without mihomo (no TCPing fallback)")
		}
	}

	// Explicit mode="tcping" should succeed even without mihomo
	jobID, mode, total, err := p.StartJob(ProbeRequest{Mode: "tcping"})
	if err != nil || mode != "tcping" || total != 1 || jobID == "" {
		t.Fatalf("expected explicit tcping StartJob to succeed, got jobID=%q mode=%q total=%d err=%v", jobID, mode, total, err)
	}

	// TCPing must skip UDP-only protocols without overwriting their historical fields
	nUDP := model.Node{Name: "HY2", Protocol: "hysteria2", Server: "5.6.7.8", Port: 443, Enabled: true, ConfigJSON: `{"password":"p"}`}
	if err := store.DB.Create(&nUDP).Error; err != nil {
		t.Fatalf("create udp node: %v", err)
	}
	if _, _, _, err := p.StartJob(ProbeRequest{NodeIDs: []uint{nUDP.ID}, Mode: "tcping"}); err == nil {
		t.Fatalf("expected tcping StartJob with only UDP nodes to return an error")
	}
	jobID2, mode2, total2, err := p.StartJob(ProbeRequest{NodeIDs: []uint{n.ID, nUDP.ID}, Mode: "tcping"})
	if err != nil || mode2 != "tcping" || total2 != 1 || jobID2 == "" {
		t.Fatalf("expected mixed tcping StartJob to filter to 1 TCP node, got jobID=%q mode=%q total=%d err=%v", jobID2, mode2, total2, err)
	}
	var udpAfter model.Node
	if err := store.DB.First(&udpAfter, nUDP.ID).Error; err != nil {
		t.Fatalf("reload udp node: %v", err)
	}
	if udpAfter.LastLatencyMs != nil || udpAfter.LastProbeError != "" {
		t.Fatalf("expected skipped UDP node not to be modified, got latency=%v err=%q", udpAfter.LastLatencyMs, udpAfter.LastProbeError)
	}
}

func TestDownloadMihomoGzipAndVerifyVersion(t *testing.T) {
	var gzBuf bytes.Buffer
	zw := gzip.NewWriter(&gzBuf)
	_, _ = zw.Write([]byte("#!/bin/sh\necho \"Mihomo Meta v1.19.0-test\"\n"))
	_ = zw.Close()

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(gzBuf.Bytes())
	}))
	defer ts.Close()

	tmp := t.TempDir()
	dest := filepath.Join(tmp, "bin", "mihomo")
	cfg := &config.Config{DBPath: ":memory:", GinMode: "test", MihomoBin: dest}
	store, err := repository.Open(cfg)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	p := New(store)

	st, err := p.DownloadMihomo(context.Background(), DownloadMihomoOptions{
		CustomURL: ts.URL + "/mihomo-darwin-arm64-v1.19.0.gz",
		DestPath:  dest,
	})
	if err != nil {
		t.Fatalf("DownloadMihomo failed: %v", err)
	}
	if !st.MihomoAvailable || st.Mode != "proxy_http" || st.MihomoPath != dest {
		t.Fatalf("unexpected status after download: %+v", st)
	}
	if st.OS != runtime.GOOS || st.Arch != runtime.GOARCH {
		t.Fatalf("expected OS/Arch %s/%s, got %s/%s", runtime.GOOS, runtime.GOARCH, st.OS, st.Arch)
	}
	if !strings.Contains(st.MihomoVersion, "Mihomo Meta v1.19.0-test") {
		t.Fatalf("unexpected mihomo version: %q", st.MihomoVersion)
	}
}

func TestProberStartupStatusCache(t *testing.T) {
	tmp := t.TempDir()
	binPath := filepath.Join(tmp, "mihomo")
	cfg := &config.Config{DBPath: ":memory:", GinMode: "test", MihomoBin: binPath}
	store, err := repository.Open(cfg)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}

	p := New(store)
	// Startup check ran; if host has no /usr/local/bin/mihomo, cache should stay unavailable even after creating binPath until RefreshStatus
	if _, hostErr := os.Stat("/usr/local/bin/mihomo"); hostErr != nil {
		if p.Status().MihomoAvailable {
			t.Fatalf("expected cached status unavailable initially")
		}
		if err := os.WriteFile(binPath, []byte("#!/bin/sh\necho \"Mihomo Meta v1.19.0-cache\"\n"), 0o755); err != nil {
			t.Fatalf("write fake mihomo: %v", err)
		}
		if p.Status().MihomoAvailable {
			t.Fatalf("expected Status() to return cached result before RefreshStatus")
		}
		refreshed := p.RefreshStatus()
		if !refreshed.MihomoAvailable || !p.Status().MihomoAvailable {
			t.Fatalf("expected RefreshStatus to update cache to available, got %+v", refreshed)
		}
	}
}

func TestDownloadMihomoWithHTTPProxyAndInvalidProxy(t *testing.T) {
	var gzBuf bytes.Buffer
	zw := gzip.NewWriter(&gzBuf)
	_, _ = zw.Write([]byte("#!/bin/sh\necho \"Mihomo Meta v1.19.1-proxy\"\n"))
	_ = zw.Close()

	var proxyHit bool
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyHit = true
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(gzBuf.Bytes())
	}))
	defer proxySrv.Close()

	tmp := t.TempDir()
	dest := filepath.Join(tmp, "bin", "mihomo")
	cfg := &config.Config{DBPath: ":memory:", GinMode: "test", MihomoBin: dest}
	store, err := repository.Open(cfg)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	p := New(store)

	// Invalid proxy scheme should fail fast
	if _, err := p.DownloadMihomo(context.Background(), DownloadMihomoOptions{
		CustomURL: "http://127.0.0.1:1/mihomo.gz",
		ProxyURL:  "ftp://127.0.0.1:2121",
		DestPath:  dest,
	}); err == nil {
		t.Fatalf("expected error for unsupported proxy scheme")
	}

	// Valid HTTP proxy should route request through proxySrv
	st, err := p.DownloadMihomo(context.Background(), DownloadMihomoOptions{
		CustomURL: "http://example.invalid/mihomo-darwin-arm64-v1.19.1.gz",
		ProxyURL:  proxySrv.URL,
		DestPath:  dest,
	})
	if err != nil {
		t.Fatalf("DownloadMihomo with proxy failed: %v", err)
	}
	if !proxyHit {
		t.Fatalf("expected download request to pass through HTTP proxy")
	}
	if !st.MihomoAvailable || !strings.Contains(st.MihomoVersion, "Mihomo Meta v1.19.1-proxy") {
		t.Fatalf("unexpected status after proxy download: %+v", st)
	}
}

func TestDownloadMihomoValidationAndRedact(t *testing.T) {
	if got := redactProxyURL("socks5://alice:s3cr3t@127.0.0.1:7891"); got != "socks5://%2A%2A%2A:%2A%2A%2A@127.0.0.1:7891" && got != "socks5://***:***@127.0.0.1:7891" {
		t.Fatalf("expected credentials to be redacted, got %q", got)
	}
	if strings.Contains(redactProxyURL("http://user:pass123@127.0.0.1:7890"), "pass123") {
		t.Fatalf("password leaked in redacted proxy url")
	}
	if redactProxyURL("   ") != "" {
		t.Fatalf("expected blank proxy url to redact to empty")
	}

	tmp := t.TempDir()
	dest := filepath.Join(tmp, "bin", "mihomo")
	cfg := &config.Config{DBPath: ":memory:", GinMode: "test", MihomoBin: dest}
	store, err := repository.Open(cfg)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	p := New(store)
	st := p.Status()
	if st.OS != runtime.GOOS || st.Arch != runtime.GOARCH {
		t.Fatalf("expected initial status OS/Arch %s/%s, got %s/%s", runtime.GOOS, runtime.GOARCH, st.OS, st.Arch)
	}

	if _, err := p.DownloadMihomo(context.Background(), DownloadMihomoOptions{
		CustomURL: "ftp://example.com/mihomo.gz",
		DestPath:  dest,
	}); err == nil {
		t.Fatalf("expected error for non-http custom_url")
	}

	if _, err := p.DownloadMihomo(context.Background(), DownloadMihomoOptions{
		CustomURL: "https://example.com:99999/mihomo.gz",
		DestPath:  dest,
	}); err == nil {
		t.Fatalf("expected error for out-of-range port in custom_url")
	}

	if _, err := p.DownloadMihomo(context.Background(), DownloadMihomoOptions{
		CustomURL: "https://example.com/mihomo.gz",
		ProxyURL:  "socks5://127.0.0.1:70000",
		DestPath:  dest,
	}); err == nil {
		t.Fatalf("expected error for out-of-range port in proxy_url")
	}
}

func TestDownloadMihomoAPIRateLimitFallbackToWeb(t *testing.T) {
	var gzBuf bytes.Buffer
	zw := gzip.NewWriter(&gzBuf)
	_, _ = zw.Write([]byte("#!/bin/sh\necho \"Mihomo Meta v1.19.2-fallback\"\n"))
	_ = zw.Close()

	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"API rate limit exceeded for 13.57.206.49."}`))
	}))
	defer apiSrv.Close()

	assetName := "mihomo-" + runtime.GOOS + "-" + runtime.GOARCH + "-v1.19.2.gz"
	if runtime.GOOS == "windows" {
		assetName = "mihomo-" + runtime.GOOS + "-" + runtime.GOARCH + "-v1.19.2.zip"
	}

	var webSrv *httptest.Server
	webSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			http.Redirect(w, r, "/releases/tag/v1.19.2", http.StatusFound)
		case "/releases/tag/v1.19.2":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("<html><body>v1.19.2</body></html>"))
		case "/releases/expanded_assets/v1.19.2":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`<ul><li><a href="/releases/download/v1.19.2/` + assetName + `">` + assetName + `</a></li></ul>`))
		case "/releases/download/v1.19.2/" + assetName:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(gzBuf.Bytes())
		default:
			http.NotFound(w, r)
		}
	}))
	defer webSrv.Close()

	tmp := t.TempDir()
	dest := filepath.Join(tmp, "bin", "mihomo")
	cfg := &config.Config{DBPath: ":memory:", GinMode: "test", MihomoBin: dest}
	store, err := repository.Open(cfg)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	p := New(store)

	if runtime.GOOS != "windows" {
		st, err := p.DownloadMihomo(context.Background(), DownloadMihomoOptions{
			DestPath:       dest,
			ReleaseAPI:     apiSrv.URL,
			ReleaseWebBase: webSrv.URL,
		})
		if err != nil {
			t.Fatalf("expected fallback download to succeed, got error: %v", err)
		}
		if !st.MihomoAvailable || !strings.Contains(st.MihomoVersion, "v1.19.2-fallback") {
			t.Fatalf("unexpected status after fallback download: %+v", st)
		}
	}

	// Verify combined error message when both API rate limit and web fallback fail
	badWebSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer badWebSrv.Close()

	_, err = p.DownloadMihomo(context.Background(), DownloadMihomoOptions{
		DestPath:       dest,
		ReleaseAPI:     apiSrv.URL,
		ReleaseWebBase: badWebSrv.URL,
	})
	if err == nil {
		t.Fatalf("expected error when both api and web fallback fail")
	}
	if !strings.Contains(err.Error(), "GitHub API 请求频率受限") || !strings.Contains(err.Error(), "网页降级解析也失败") {
		t.Fatalf("unexpected combined error message: %v", err)
	}
}
