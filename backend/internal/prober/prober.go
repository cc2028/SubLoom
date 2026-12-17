package prober

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"backend/internal/compiler"
	"backend/internal/config"
	"backend/internal/model"
	"backend/internal/repository"

	"golang.org/x/net/proxy"
	"gopkg.in/yaml.v3"
)

// EngineStatus describes the currently active probing backend.
type EngineStatus struct {
	Mode            string `json:"mode"` // "proxy_http" or "unavailable"
	MihomoAvailable bool   `json:"mihomo_available"`
	MihomoPath      string `json:"mihomo_path"`
	MihomoVersion   string `json:"mihomo_version,omitempty"`
	OS              string `json:"os"`
	Arch            string `json:"arch"`
}

// ProbeRequest specifies which nodes to probe, probe mode, and whether to measure download throughput.
type ProbeRequest struct {
	NodeIDs      []uint `json:"node_ids"`
	IncludeSpeed bool   `json:"include_speed"`
	Mode         string `json:"mode"` // "proxy_http" (default) or "tcping"
}

// ProbeEvent is streamed over SSE to update the UI in real time.
type ProbeEvent struct {
	Type        string   `json:"type"` // "start", "result", "done", "error"
	JobID       string   `json:"job_id"`
	Mode        string   `json:"mode"`
	Total       int      `json:"total"`
	Completed   int      `json:"completed"`
	NodeID      uint     `json:"node_id,omitempty"`
	LatencyMs   *int     `json:"latency_ms,omitempty"`
	SpeedMbps   *float64 `json:"speed_mbps,omitempty"`
	ProbeMode   string   `json:"probe_mode,omitempty"`
	Error       string   `json:"error,omitempty"`
	Message     string   `json:"message,omitempty"`
	ProbedAt    string   `json:"probed_at,omitempty"`
}

type probeJob struct {
	id        string
	bufSize   int
	mu        sync.Mutex
	history   []ProbeEvent
	listeners map[chan ProbeEvent]struct{}
	done      bool
	createdAt time.Time
}

func (j *probeJob) publish(ev ProbeEvent) {
	j.mu.Lock()
	j.history = append(j.history, ev)
	isDone := ev.Type == "done"
	if isDone {
		j.done = true
	}
	subs := make([]chan ProbeEvent, 0, len(j.listeners))
	for ch := range j.listeners {
		subs = append(subs, ch)
	}
	if isDone {
		// Detach all listeners under lock so nobody else sends or double-closes
		j.listeners = make(map[chan ProbeEvent]struct{})
	}
	j.mu.Unlock()

	for _, ch := range subs {
		if isDone {
			// Ensure done is never dropped (even if subscriber fell behind), then close channel
			select {
			case ch <- ev:
			default:
				select {
				case <-ch:
				default:
				}
				select {
				case ch <- ev:
				default:
				}
			}
			close(ch)
		} else {
			select {
			case ch <- ev:
			default:
			}
		}
	}
}

func (j *probeJob) subscribe() ([]ProbeEvent, chan ProbeEvent, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	hist := make([]ProbeEvent, len(j.history))
	copy(hist, j.history)
	if j.done {
		return hist, nil, true
	}
	sz := j.bufSize
	if sz < 128 {
		sz = 128
	}
	ch := make(chan ProbeEvent, sz)
	j.listeners[ch] = struct{}{}
	return hist, ch, false
}

func (j *probeJob) unsubscribe(ch chan ProbeEvent) {
	if ch == nil {
		return
	}
	j.mu.Lock()
	delete(j.listeners, ch)
	j.mu.Unlock()
}

// Prober manages dual-mode node probing (Mihomo real proxy + TCPing fallback) and SSE jobs.
type Prober struct {
	store        *repository.Store
	mu           sync.RWMutex
	jobs         map[string]*probeJob
	statusMu     sync.RWMutex
	cachedStatus EngineStatus
	statusReady  bool
}

func New(store *repository.Store) *Prober {
	p := &Prober{
		store: store,
		jobs:  make(map[string]*probeJob),
	}
	p.RefreshStatus()
	return p
}

// Status returns the cached mihomo kernel status checked at startup (or refreshed on install).
func (p *Prober) Status() EngineStatus {
	p.statusMu.RLock()
	ready := p.statusReady
	st := p.cachedStatus
	p.statusMu.RUnlock()
	if ready {
		return st
	}
	return p.RefreshStatus()
}

// RefreshStatus re-checks whether the mihomo kernel binary is present and runnable, and updates the cache.
func (p *Prober) RefreshStatus() EngineStatus {
	st := p.detectStatus()
	p.statusMu.Lock()
	p.cachedStatus = st
	p.statusReady = true
	p.statusMu.Unlock()
	return st
}

func (p *Prober) detectStatus() EngineStatus {
	bin := p.resolveMihomoBin()
	if bin == "" {
		return EngineStatus{
			Mode:            "unavailable",
			MihomoAvailable: false,
			OS:              runtime.GOOS,
			Arch:            runtime.GOARCH,
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "-v").CombinedOutput()
	if err != nil {
		return EngineStatus{
			Mode:            "unavailable",
			MihomoAvailable: false,
			MihomoPath:      bin,
			OS:              runtime.GOOS,
			Arch:            runtime.GOARCH,
		}
	}
	verLine := strings.TrimSpace(strings.Split(string(out), "\n")[0])
	return EngineStatus{
		Mode:            "proxy_http",
		MihomoAvailable: true,
		MihomoPath:      bin,
		MihomoVersion:   verLine,
		OS:              runtime.GOOS,
		Arch:            runtime.GOARCH,
	}
}

func (p *Prober) resolveMihomoBin() string {
	return config.ResolveMihomoBin(p.store.Cfg.MihomoBin)
}

// StartJob launches an asynchronous probe job and returns its ID and active mode.
func (p *Prober) StartJob(req ProbeRequest) (string, string, int, error) {
	reqMode := strings.ToLower(strings.TrimSpace(req.Mode))
	if reqMode != "tcping" || req.IncludeSpeed {
		reqMode = "proxy_http"
	}

	var status EngineStatus
	if reqMode == "proxy_http" {
		status = p.Status()
		if !status.MihomoAvailable || status.MihomoPath == "" {
			return "", "", 0, fmt.Errorf("未检测到 mihomo 探测内核，请先在「配置」中下载至 bin/mihomo 或安装后再测速")
		}
	}

	var nodes []model.Node
	q := p.store.DB.Model(&model.Node{})
	if len(req.NodeIDs) > 0 {
		q = q.Where("id IN ?", req.NodeIDs)
	} else {
		q = q.Where("enabled = ?", true)
	}
	if err := q.Order("id ASC").Find(&nodes).Error; err != nil {
		return "", "", 0, err
	}
	if len(nodes) == 0 {
		return "", "", 0, fmt.Errorf("没有可测速的节点")
	}

	if reqMode == "tcping" {
		tcpNodes := make([]model.Node, 0, len(nodes))
		for _, n := range nodes {
			if SupportsTCPing(n.Protocol) {
				tcpNodes = append(tcpNodes, n)
			}
		}
		if len(tcpNodes) == 0 {
			return "", "", 0, fmt.Errorf("所选节点均不支持 TCP 测速，请切换至「真实延迟」模式")
		}
		nodes = tcpNodes
	}

	jobID := newJobID()
	job := &probeJob{
		id:        jobID,
		bufSize:   len(nodes) + 16,
		listeners: make(map[chan ProbeEvent]struct{}),
		createdAt: time.Now(),
	}

	p.mu.Lock()
	p.pruneOldJobsLocked()
	p.jobs[jobID] = job
	p.mu.Unlock()

	go p.runJob(job, nodes, req.IncludeSpeed, reqMode, status)
	return jobID, reqMode, len(nodes), nil
}

// Subscribe attaches to a probe job's SSE event stream, returning past events and a live channel.
func (p *Prober) Subscribe(jobID string) ([]ProbeEvent, chan ProbeEvent, bool, bool) {
	p.mu.RLock()
	job, ok := p.jobs[jobID]
	p.mu.RUnlock()
	if !ok {
		return nil, nil, false, false
	}
	hist, ch, done := job.subscribe()
	return hist, ch, done, true
}

func (p *Prober) Unsubscribe(jobID string, ch chan ProbeEvent) {
	p.mu.RLock()
	job, ok := p.jobs[jobID]
	p.mu.RUnlock()
	if ok {
		job.unsubscribe(ch)
	}
}

func (p *Prober) pruneOldJobsLocked() {
	cutoff := time.Now().Add(-15 * time.Minute)
	for id, j := range p.jobs {
		if j.createdAt.Before(cutoff) {
			delete(p.jobs, id)
		}
	}
}

func (p *Prober) runJob(job *probeJob, nodes []model.Node, includeSpeed bool, reqMode string, status EngineStatus) {
	testURL, _ := p.store.GetSetting(repository.SettingProbeTestURL)
	if testURL == "" {
		testURL = "https://www.gstatic.com/generate_204"
	}
	dlURL, _ := p.store.GetSetting(repository.SettingProbeDownloadURL)
	if dlURL == "" {
		dlURL = "https://speed.cloudflare.com/__down?bytes=5000000"
	}
	timeoutMs := p.store.GetSettingInt(repository.SettingProbeTimeoutMs, 5000)
	dlTimeoutMs := p.store.GetSettingInt(repository.SettingProbeDownloadTimeoutMs, 8000)
	concurrency := p.store.GetSettingInt(repository.SettingProbeConcurrency, 10)
	dlConcurrency := p.store.GetSettingInt(repository.SettingProbeDownloadConcurrency, 2)
	if concurrency < 1 {
		concurrency = 1
	}
	if dlConcurrency < 1 {
		dlConcurrency = 1
	}

	mode := reqMode
	job.publish(ProbeEvent{
		Type:  "start",
		JobID: job.id,
		Mode:  mode,
		Total: len(nodes),
	})

	if mode == "tcping" && !includeSpeed {
		p.runTCPingProbe(job, nodes, timeoutMs, concurrency)
	} else {
		if err := p.runMihomoProbe(job, nodes, includeSpeed, status.MihomoPath, testURL, dlURL, timeoutMs, dlTimeoutMs, concurrency, dlConcurrency); err != nil {
			job.publish(ProbeEvent{
				Type:    "error",
				JobID:   job.id,
				Mode:    mode,
				Total:   len(nodes),
				Message: fmt.Sprintf("mihomo 探测启动或执行失败: %v", err),
				Error:   err.Error(),
			})
		}
	}

	job.publish(ProbeEvent{
		Type:      "done",
		JobID:     job.id,
		Mode:      mode,
		Total:     len(nodes),
		Completed: len(nodes),
	})
}

func (p *Prober) runTCPingProbe(job *probeJob, nodes []model.Node, timeoutMs, concurrency int) {
	subNames := p.store.SubscriptionNameMap()
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	var completedMu sync.Mutex
	completed := 0
	timeout := time.Duration(timeoutMs) * time.Millisecond

	for _, n := range nodes {
		wg.Add(1)
		go func(node model.Node) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			latency, probeErr := TCPing(node.Protocol, node.Server, node.Port, timeout)
			now := time.Now()
			p.saveProbeResult(node.ID, latency, nil, false, "tcping", probeErr, now)
			p.recordProbeLog(node, subNames, latency, probeErr, now)

			completedMu.Lock()
			completed++
			doneCount := completed
			completedMu.Unlock()

			latCopy := latency
			job.publish(ProbeEvent{
				Type:      "result",
				JobID:     job.id,
				Mode:      "tcping",
				Total:     len(nodes),
				Completed: doneCount,
				NodeID:    node.ID,
				LatencyMs: &latCopy,
				ProbeMode: "tcping",
				Error:     probeErr,
				ProbedAt:  now.Format(time.RFC3339),
			})
		}(n)
	}
	wg.Wait()
}

// SupportsTCPing reports whether the proxy protocol supports TCP handshake probing.
func SupportsTCPing(protocol string) bool {
	switch strings.ToLower(strings.TrimSpace(protocol)) {
	case "hysteria2", "tuic":
		return false
	default:
		return true
	}
}

// TCPing measures TCP handshake RTT for TCP-based proxy protocols.
// For UDP-only protocols (hysteria2, tuic), it returns -1 with an explicit explanation.
func TCPing(protocol, server string, port int, timeout time.Duration) (int, string) {
	if !SupportsTCPing(protocol) {
		return -1, "UDP协议需探测内核(mihomo)"
	}
	addr := net.JoinHostPort(server, fmt.Sprintf("%d", port))
	start := time.Now()
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return -1, shortenErr(err)
	}
	_ = conn.Close()
	ms := int(time.Since(start).Milliseconds())
	if ms < 1 {
		ms = 1
	}
	return ms, ""
}

func (p *Prober) runMihomoProbe(
	job *probeJob,
	nodes []model.Node,
	includeSpeed bool,
	mihomoBin, testURL, dlURL string,
	timeoutMs, dlTimeoutMs, concurrency, dlConcurrency int,
) error {
	subNames := p.store.SubscriptionNameMap()
	portCount := 1
	if includeSpeed {
		portCount += dlConcurrency
	}
	ports, err := allocFreePorts(portCount)
	if err != nil {
		return err
	}
	ctrlPort := ports[0]

	tmpDir, err := os.MkdirTemp("", "subloom-probe-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	proxies := make([]map[string]any, 0, len(nodes))
	proxyNames := make([]string, 0, len(nodes))
	nodeProxyName := make(map[uint]string, len(nodes))
	for _, n := range nodes {
		pName := fmt.Sprintf("p-%d", n.ID)
		nodeProxyName[n.ID] = pName
		proxyNames = append(proxyNames, pName)
		proxies = append(proxies, compiler.BuildMihomoProxy(pName, n.Protocol, n.Server, n.Port, n.ParseConfig()))
	}

	cfg := map[string]any{
		"mode":                "rule",
		"ipv6":                false,
		"log-level":           "warning",
		"external-controller": fmt.Sprintf("127.0.0.1:%d", ctrlPort),
		"dns": map[string]any{
			"enable":     true,
			"ipv6":       false,
			"nameserver": []string{"223.5.5.5", "119.29.29.29", "8.8.8.8"},
		},
		"proxies": proxies,
		"rules":   []string{"MATCH,DIRECT"},
	}

	// If speed test is requested, allocate `dlConcurrency` selector groups + socks listeners
	var slotPorts []int
	var slotGroups []string
	if includeSpeed {
		var groups []map[string]any
		var listeners []map[string]any
		for i := 0; i < dlConcurrency; i++ {
			sp := ports[1+i]
			gName := fmt.Sprintf("dl-slot-%d", i)
			slotPorts = append(slotPorts, sp)
			slotGroups = append(slotGroups, gName)
			groups = append(groups, map[string]any{
				"name":    gName,
				"type":    "select",
				"proxies": proxyNames,
			})
			listeners = append(listeners, map[string]any{
				"name":   fmt.Sprintf("socks-slot-%d", i),
				"type":   "socks",
				"port":   sp,
				"listen": "127.0.0.1",
				"proxy":  gName,
			})
		}
		cfg["proxy-groups"] = groups
		cfg["listeners"] = listeners
	}

	yamlBytes, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	cfgPath := filepath.Join(tmpDir, "config.yaml")
	if err := os.WriteFile(cfgPath, yamlBytes, 0o600); err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var stderrBuf bytes.Buffer
	cmd := exec.CommandContext(ctx, mihomoBin, "-d", tmpDir, "-f", cfgPath)
	cmd.Stderr = &stderrBuf
	if err := cmd.Start(); err != nil {
		return err
	}
	waitCh := make(chan error, 1)
	go func() {
		waitCh <- cmd.Wait()
	}()
	defer func() {
		cancel()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		<-waitCh
	}()

	apiBase := fmt.Sprintf("http://127.0.0.1:%d", ctrlPort)
	httpClient := &http.Client{
		Timeout:   time.Duration(timeoutMs+2000) * time.Millisecond,
		Transport: &http.Transport{Proxy: nil},
	}

	// Wait for controller ready, failing fast if mihomo exits early
	ready := false
	for i := 0; i < 40; i++ {
		select {
		case werr := <-waitCh:
			// Put result back so defer <-waitCh does not block
			waitCh <- werr
			msg := strings.TrimSpace(stderrBuf.String())
			if len(msg) > 160 {
				msg = msg[:160]
			}
			if msg != "" {
				return fmt.Errorf("mihomo 进程异常退出: %s", msg)
			}
			return fmt.Errorf("mihomo 进程提前退出: %v", werr)
		default:
		}
		resp, rerr := httpClient.Get(apiBase + "/version")
		if rerr == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				ready = true
				break
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	if !ready {
		return fmt.Errorf("mihomo controller 启动超时")
	}

	// Phase 1: Latency URL-Test concurrently
	sem := make(chan struct{}, concurrency)
	slotCh := make(chan int, len(slotPorts))
	for i := range slotPorts {
		slotCh <- i
	}

	var wg sync.WaitGroup
	var completedMu sync.Mutex
	completed := 0

	for _, n := range nodes {
		wg.Add(1)
		go func(node model.Node) {
			defer wg.Done()
			sem <- struct{}{}
			pName := nodeProxyName[node.ID]
			latency, probeErr := queryMihomoDelay(httpClient, apiBase, pName, testURL, timeoutMs)
			<-sem

			var speedPtr *float64
			if includeSpeed && latency >= 0 && len(slotPorts) > 0 {
				slotIdx := <-slotCh
				mbps, dlErr := measureDownloadSpeed(apiBase, slotGroups[slotIdx], pName, slotPorts[slotIdx], dlURL, time.Duration(dlTimeoutMs)*time.Millisecond)
				slotCh <- slotIdx
				if dlErr == nil {
					rounded := math.Round(mbps*100) / 100
					speedPtr = &rounded
				} else if probeErr == "" {
					probeErr = "带宽测速失败: " + shortenErr(dlErr)
				}
			}

			now := time.Now()
			p.saveProbeResult(node.ID, latency, speedPtr, includeSpeed, "proxy_http", probeErr, now)
			p.recordProbeLog(node, subNames, latency, probeErr, now)

			completedMu.Lock()
			completed++
			doneCount := completed
			completedMu.Unlock()

			latCopy := latency
			job.publish(ProbeEvent{
				Type:      "result",
				JobID:     job.id,
				Mode:      "proxy_http",
				Total:     len(nodes),
				Completed: doneCount,
				NodeID:    node.ID,
				LatencyMs: &latCopy,
				SpeedMbps: speedPtr,
				ProbeMode: "proxy_http",
				Error:     probeErr,
				ProbedAt:  now.Format(time.RFC3339),
			})
		}(n)
	}
	wg.Wait()
	return nil
}

func queryMihomoDelay(client *http.Client, apiBase, proxyName, testURL string, timeoutMs int) (int, string) {
	endpoint := fmt.Sprintf("%s/proxies/%s/delay?url=%s&timeout=%d",
		apiBase, url.PathEscape(proxyName), url.QueryEscape(testURL), timeoutMs)
	resp, err := client.Get(endpoint)
	if err != nil {
		return -1, shortenErr(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK {
		var errObj struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(body, &errObj) == nil && errObj.Message != "" {
			return -1, errObj.Message
		}
		return -1, fmt.Sprintf("HTTP %d", resp.StatusCode)
	}
	var res struct {
		Delay int `json:"delay"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return -1, "解析响应失败"
	}
	if res.Delay <= 0 {
		return -1, "超时"
	}
	return res.Delay, ""
}

func measureDownloadSpeed(apiBase, slotGroup, proxyName string, socksPort int, dlURL string, timeout time.Duration) (float64, error) {
	// Switch selector group to target proxy
	payload, _ := json.Marshal(map[string]string{"name": proxyName})
	req, err := http.NewRequest(http.MethodPut, fmt.Sprintf("%s/proxies/%s", apiBase, url.PathEscape(slotGroup)), bytes.NewReader(payload))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	ctrlClient := &http.Client{
		Timeout:   3 * time.Second,
		Transport: &http.Transport{Proxy: nil},
	}
	resp, err := ctrlClient.Do(req)
	if err != nil {
		return 0, err
	}
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, fmt.Errorf("切换测速槽位失败: HTTP %d", resp.StatusCode)
	}

	dialer, err := proxy.SOCKS5("tcp", fmt.Sprintf("127.0.0.1:%d", socksPort), nil, &net.Dialer{Timeout: 4 * time.Second})
	if err != nil {
		return 0, err
	}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if cd, ok := dialer.(proxy.ContextDialer); ok {
				return cd.DialContext(ctx, network, addr)
			}
			return dialer.Dial(network, addr)
		},
	}
	defer transport.CloseIdleConnections()

	dlClient := &http.Client{
		Transport: transport,
		Timeout:   timeout,
	}
	start := time.Now()
	dlResp, err := dlClient.Get(dlURL)
	if err != nil {
		return 0, err
	}
	defer dlResp.Body.Close()
	if dlResp.StatusCode < 200 || dlResp.StatusCode >= 300 {
		return 0, fmt.Errorf("HTTP %d", dlResp.StatusCode)
	}
	n, err := io.Copy(io.Discard, io.LimitReader(dlResp.Body, 20*1024*1024))
	elapsed := time.Since(start).Seconds()
	if n == 0 && err != nil {
		return 0, err
	}
	if elapsed <= 0 {
		elapsed = 0.001
	}
	// Mbps = bytes * 8 / elapsed / 1_000_000
	mbps := (float64(n) * 8.0) / elapsed / 1_000_000.0
	return mbps, nil
}

func (p *Prober) saveProbeResult(nodeID uint, latency int, speed *float64, includeSpeed bool, mode, probeErr string, now time.Time) {
	updates := map[string]any{
		"last_latency_ms":  latency,
		"last_probe_mode":  mode,
		"last_probe_error": probeErr,
		"last_probed_at":   now,
	}
	if speed != nil {
		updates["last_speed_mbps"] = *speed
	} else if latency < 0 || includeSpeed {
		updates["last_speed_mbps"] = nil
	}
	_ = p.store.DB.Model(&model.Node{}).Where("id = ?", nodeID).Updates(updates).Error
}

func (p *Prober) recordProbeLog(node model.Node, subNames map[uint]string, latency int, probeErr string, now time.Time) {
	platform := "自建"
	if node.SubscriptionID != nil {
		if name := strings.TrimSpace(subNames[*node.SubscriptionID]); name != "" {
			platform = name
		} else {
			platform = "订阅"
		}
	}
	success := latency >= 0 && probeErr == ""
	resultText := fmt.Sprintf("%d ms", latency)
	if !success {
		if strings.TrimSpace(probeErr) != "" {
			resultText = probeErr
		} else {
			resultText = "超时或无法访问"
		}
	}
	p.store.AddSystemLog(model.SystemLog{
		Category:  model.LogCategoryNodeProbe,
		Success:   success,
		Summary:   node.Name,
		Detail:    fmt.Sprintf("平台 %s · 节点 %s · %s", platform, node.Name, resultText),
		CreatedAt: now,
		Meta: map[string]any{
			"platform":   platform,
			"node_name":  node.Name,
			"latency_ms": latency,
			"error":      probeErr,
		},
	})
}

func allocFreePorts(count int) ([]int, error) {
	listeners := make([]net.Listener, 0, count)
	ports := make([]int, 0, count)
	defer func() {
		for _, l := range listeners {
			_ = l.Close()
		}
	}()
	for i := 0; i < count; i++ {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return nil, err
		}
		listeners = append(listeners, l)
		ports = append(ports, l.Addr().(*net.TCPAddr).Port)
	}
	return ports, nil
}

func newJobID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func shortenErr(err error) string {
	if err == nil {
		return ""
	}
	s := err.Error()
	if strings.Contains(s, "i/o timeout") || strings.Contains(s, "context deadline exceeded") {
		return "连接超时"
	}
	if strings.Contains(s, "connection refused") {
		return "连接被拒绝"
	}
	if len(s) > 120 {
		return s[:120]
	}
	return s
}
