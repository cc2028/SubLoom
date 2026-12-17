package scheduler

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"backend/internal/model"
	"backend/internal/parser"
	"backend/internal/region"
	"backend/internal/repository"

	"gorm.io/gorm"
)

// SyncSummary reports the outcome of syncing a subscription.
type SyncSummary struct {
	SubscriptionID uint     `json:"subscription_id"`
	Added          int      `json:"added"`
	Updated        int      `json:"updated"`
	Removed        int      `json:"removed"`
	Total          int      `json:"total"`
	Warnings       []string `json:"warnings"`
}

// Scheduler handles periodic and on-demand upstream subscription synchronization.
type Scheduler struct {
	store     *repository.Store
	mu        sync.Mutex
	subLocks  map[uint]*sync.Mutex
	started   bool
	stopOnce  sync.Once
	stopCh    chan struct{}
	stoppedCh chan struct{}
}

func New(store *repository.Store) *Scheduler {
	return &Scheduler{
		store:     store,
		subLocks:  make(map[uint]*sync.Mutex),
		stopCh:    make(chan struct{}),
		stoppedCh: make(chan struct{}),
	}
}

func (s *Scheduler) Start() {
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return
	}
	s.started = true
	s.mu.Unlock()

	go func() {
		defer close(s.stoppedCh)
		ticker := time.NewTicker(1 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				s.checkDueSubscriptions()
			case <-s.stopCh:
				return
			}
		}
	}()
}

func (s *Scheduler) Stop() {
	s.stopOnce.Do(func() {
		close(s.stopCh)
		s.mu.Lock()
		wasStarted := s.started
		s.mu.Unlock()
		if wasStarted {
			<-s.stoppedCh
		}
	})
}

func (s *Scheduler) getSubLock(id uint) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	l, ok := s.subLocks[id]
	if !ok {
		l = &sync.Mutex{}
		s.subLocks[id] = l
	}
	return l
}

func (s *Scheduler) checkDueSubscriptions() {
	var subs []model.Subscription
	if err := s.store.DB.Where("enabled = ? AND sync_interval_min > 0", true).Find(&subs).Error; err != nil {
		return
	}
	now := time.Now()
	for _, sub := range subs {
		if sub.LastSyncedAt == nil || now.Sub(*sub.LastSyncedAt) >= time.Duration(sub.SyncIntervalMin)*time.Minute {
			go func(id uint) {
				_, _ = s.SyncSubscription(context.Background(), id)
			}(sub.ID)
		}
	}
}

// SyncAll synchronizes all enabled subscriptions concurrently (bounded to 4).
func (s *Scheduler) SyncAll(ctx context.Context) ([]SyncSummary, []string) {
	var subs []model.Subscription
	_ = s.store.DB.Where("enabled = ?", true).Find(&subs).Error

	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	var resMu sync.Mutex
	var summaries []SyncSummary
	var errs []string

	for _, sub := range subs {
		wg.Add(1)
		go func(sc model.Subscription) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			sum, err := s.SyncSubscription(ctx, sc.ID)
			resMu.Lock()
			defer resMu.Unlock()
			if err != nil {
				errs = append(errs, fmt.Sprintf("[%s] %v", sc.Name, err))
			} else if sum != nil {
				summaries = append(summaries, *sum)
			}
		}(sub)
	}
	wg.Wait()
	return summaries, errs
}

// SyncSubscription fetches an upstream subscription URL, parses nodes, and reconciles
// with SQLite using stable fingerprints (preserving ID, region_override, enabled, and group overrides).
func (s *Scheduler) SyncSubscription(ctx context.Context, subID uint) (*SyncSummary, error) {
	lock := s.getSubLock(subID)
	lock.Lock()
	defer lock.Unlock()

	var sub model.Subscription
	if err := s.store.DB.First(&sub, subID).Error; err != nil {
		return nil, err
	}

	_ = s.store.DB.Model(&sub).Updates(map[string]any{"status": "syncing", "last_error": ""}).Error
	maskedURL := MaskSubscriptionURL(sub.URL)

	body, userinfoHeader, err := fetchSubscription(ctx, sub.URL, sub.UserAgent, sub.FetchProxy)
	if err != nil {
		_ = s.store.DB.Model(&sub).Updates(map[string]any{
			"status":     "error",
			"last_error": err.Error(),
		}).Error
		s.store.AddSystemLog(model.SystemLog{
			Category: model.LogCategorySubSync,
			Success:  false,
			Summary:  maskedURL,
			Detail:   fmt.Sprintf("订阅地址 %s · 失败原因: %s", maskedURL, err.Error()),
			Meta: map[string]any{
				"sub_name":   sub.Name,
				"masked_url": maskedURL,
				"error":      err.Error(),
			},
		})
		return nil, err
	}

	parsedNodes, warnings, err := parser.ParseAny(body)
	if err != nil {
		_ = s.store.DB.Model(&sub).Updates(map[string]any{
			"status":     "error",
			"last_error": err.Error(),
		}).Error
		s.store.AddSystemLog(model.SystemLog{
			Category: model.LogCategorySubSync,
			Success:  false,
			Summary:  maskedURL,
			Detail:   fmt.Sprintf("订阅地址 %s · 失败原因: %s", maskedURL, err.Error()),
			Meta: map[string]any{
				"sub_name":   sub.Name,
				"masked_url": maskedURL,
				"error":      err.Error(),
			},
		})
		return nil, err
	}

	parsedNodes, fallbackInfo := parser.ExtractAndFilterInfoNodes(parsedNodes)
	for i := range parsedNodes {
		parsedNodes[i].Name = region.NormalizeBracketRegionPrefix(parsedNodes[i].Name)
		parsedNodes[i].AutoRegion = region.Detect(parsedNodes[i].Name, parsedNodes[i].Server)
	}

	now := time.Now()
	summary, err := s.ReconcileNodes(sub.ID, parsedNodes)
	if err != nil {
		_ = s.store.DB.Model(&sub).Updates(map[string]any{
			"status":     "error",
			"last_error": err.Error(),
		}).Error
		s.store.AddSystemLog(model.SystemLog{
			Category: model.LogCategorySubSync,
			Success:  false,
			Summary:  maskedURL,
			Detail:   fmt.Sprintf("订阅地址 %s · 失败原因: %s", maskedURL, err.Error()),
			Meta: map[string]any{
				"sub_name":   sub.Name,
				"masked_url": maskedURL,
				"error":      err.Error(),
			},
		})
		return nil, err
	}
	summary.Warnings = warnings

	updates := map[string]any{
		"status":         "ok",
		"last_error":     "",
		"last_synced_at": now,
	}
	ui := parser.ParseUserinfo(userinfoHeader)
	if ui == nil {
		ui = fallbackInfo
	} else if fallbackInfo != nil {
		if ui.Expire == 0 && fallbackInfo.Expire > 0 {
			ui.Expire = fallbackInfo.Expire
		}
		if ui.Total == 0 && ui.Remaining == 0 && fallbackInfo.Remaining > 0 {
			ui.Remaining = fallbackInfo.Remaining
		}
	}
	if ui != nil {
		if b, jerr := json.Marshal(ui); jerr == nil {
			updates["userinfo_json"] = string(b)
		}
	}
	_ = s.store.DB.Model(&sub).Updates(updates).Error

	remainText, expireText := formatSyncUserinfo(ui)
	s.store.AddSystemLog(model.SystemLog{
		Category: model.LogCategorySubSync,
		Success:  true,
		Summary:  maskedURL,
		Detail:   fmt.Sprintf("订阅地址 %s · 剩余流量 %s · 到期日期 %s · 节点总数 %d", maskedURL, remainText, expireText, summary.Total),
		Meta: map[string]any{
			"sub_name":   sub.Name,
			"masked_url": maskedURL,
			"remaining":  remainText,
			"expire":     expireText,
			"node_total": summary.Total,
		},
	})

	return summary, nil
}

func maskHalf(s string) string {
	runes := []rune(s)
	if len(runes) == 0 {
		return ""
	}
	keep := len(runes) / 2
	if keep == 0 {
		return "***"
	}
	return string(runes[:keep]) + "***"
}

// MaskSubscriptionURL masks the token query parameter or the trailing path segment for safe logging.
func MaskSubscriptionURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return trimmed
	}

	if u.RawQuery != "" {
		parts := strings.Split(u.RawQuery, "&")
		maskedToken := false
		for i, part := range parts {
			k, v, hasEq := strings.Cut(part, "=")
			if hasEq && strings.EqualFold(k, "token") && v != "" {
				parts[i] = k + "=" + maskHalf(v)
				maskedToken = true
			}
		}
		if maskedToken {
			u.RawQuery = strings.Join(parts, "&")
			return u.String()
		}
	}

	cleanPath := strings.TrimRight(u.Path, "/")
	if cleanPath != "" {
		idx := strings.LastIndex(cleanPath, "/")
		prefix := ""
		seg := cleanPath
		if idx >= 0 {
			prefix = cleanPath[:idx+1]
			seg = cleanPath[idx+1:]
		}
		if seg != "" {
			u.Path = prefix + maskHalf(seg)
			return strings.ReplaceAll(u.String(), "%2A%2A%2A", "***")
		}
	}

	return u.String()
}

func formatSyncUserinfo(ui *model.SubscriptionUserinfo) (string, string) {
	if ui == nil {
		return "-", "-"
	}
	remainText := "-"
	var remBytes int64 = -1
	if ui.Remaining > 0 {
		remBytes = ui.Remaining
	} else if ui.Total > 0 {
		remBytes = ui.Total - ui.Upload - ui.Download
		if remBytes < 0 {
			remBytes = 0
		}
	}
	if remBytes >= 0 {
		remainText = fmt.Sprintf("%.2fGB", float64(remBytes)/(1024*1024*1024))
	}
	expireText := "-"
	if ui.Expire > 0 {
		expireText = time.Unix(ui.Expire, 0).Format("2006-01-02")
	}
	return remainText, expireText
}

// ReconcileNodes performs stable-fingerprint reconciliation for a subscription's nodes.
func (s *Scheduler) ReconcileNodes(subID uint, parsedNodes []parser.ParsedNode) (*SyncSummary, error) {
	summary := &SyncSummary{
		SubscriptionID: subID,
		Warnings:       []string{},
	}

	err := s.store.DB.Transaction(func(tx *gorm.DB) error {
		var existing []model.Node
		if err := tx.Where("subscription_id = ?", subID).Find(&existing).Error; err != nil {
			return err
		}
		existingByFP := make(map[string]model.Node, len(existing))
		for _, n := range existing {
			existingByFP[n.Fingerprint] = n
		}

		sid := subID
		lastIdxByFP := make(map[string]int, len(parsedNodes))
		fps := make([]string, len(parsedNodes))
		for i, pn := range parsedNodes {
			fp := parser.ComputeFingerprint(&sid, pn.Protocol, pn.Server, pn.Port, pn.Config)
			fps[i] = fp
			lastIdxByFP[fp] = i
		}
		seenFP := make(map[string]bool, len(parsedNodes))

		for i, pn := range parsedNodes {
			fp := fps[i]
			if lastIdxByFP[fp] != i {
				// Duplicate fingerprint within the same subscription: keep the later node (often real node after traffic/expiry notice)
				continue
			}
			if seenFP[fp] {
				continue
			}
			seenFP[fp] = true

			cfgBytes, _ := json.Marshal(pn.Config)
			cfgJSON := string(cfgBytes)
			if old, exists := existingByFP[fp]; exists {
				// Preserve old.ID, old.RegionOverride, old.Enabled; clear probe state when endpoint/config changes.
				configChanged := old.Protocol != pn.Protocol ||
					old.Server != pn.Server ||
					old.Port != pn.Port ||
					old.ConfigJSON != cfgJSON
				updates := map[string]any{
					"name":        pn.Name,
					"protocol":    pn.Protocol,
					"server":      pn.Server,
					"port":        pn.Port,
					"auto_region": pn.AutoRegion,
					"config_json": cfgJSON,
				}
				if configChanged {
					updates["last_latency_ms"] = nil
					updates["last_speed_mbps"] = nil
					updates["last_probe_mode"] = ""
					updates["last_probe_error"] = ""
					updates["last_probed_at"] = nil
				}
				if err := tx.Model(&model.Node{}).Where("id = ?", old.ID).Updates(updates).Error; err != nil {
					return err
				}
				summary.Updated++
			} else {
				newNode := model.Node{
					SubscriptionID: &sid,
					Fingerprint:    fp,
					Name:           pn.Name,
					Protocol:       pn.Protocol,
					Server:         pn.Server,
					Port:           pn.Port,
					AutoRegion:     pn.AutoRegion,
					ConfigJSON:     string(cfgBytes),
					Enabled:        true,
				}
				if err := tx.Create(&newNode).Error; err != nil {
					return err
				}
				summary.Added++
			}
		}

		// Delete nodes removed upstream and clean up orphaned overrides
		var removedIDs []uint
		for fp, old := range existingByFP {
			if !seenFP[fp] {
				removedIDs = append(removedIDs, old.ID)
			}
		}
		if len(removedIDs) > 0 {
			if err := tx.Where("node_id IN ?", removedIDs).Delete(&model.GroupNodeOverride{}).Error; err != nil {
				return err
			}
			if err := tx.Where("id IN ?", removedIDs).Delete(&model.Node{}).Error; err != nil {
				return err
			}
			summary.Removed = len(removedIDs)
		}

		summary.Total = summary.Added + summary.Updated
		return nil
	})

	if err != nil {
		return nil, err
	}
	return summary, nil
}

func fetchSubscription(ctx context.Context, rawURL, userAgent, fetchProxy string) (string, string, error) {
	if strings.TrimSpace(rawURL) == "" {
		return "", "", fmt.Errorf("订阅地址为空")
	}
	transport := &http.Transport{
		ResponseHeaderTimeout: 20 * time.Second,
	}
	if fp := strings.TrimSpace(fetchProxy); fp != "" {
		pu, err := url.Parse(fp)
		if err != nil || pu.Host == "" {
			return "", "", fmt.Errorf("拉取代理地址无效: %s", fp)
		}
		switch strings.ToLower(pu.Scheme) {
		case "http", "https", "socks5", "socks5h":
			transport.Proxy = http.ProxyURL(pu)
		default:
			return "", "", fmt.Errorf("不支持的拉取代理协议: %s（支持 http/https/socks5）", pu.Scheme)
		}
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   30 * time.Second,
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", "", fmt.Errorf("构造请求失败: %w", err)
	}
	ua := strings.TrimSpace(userAgent)
	if ua == "" {
		ua = "v2rayN/6.45"
	}
	req.Header.Set("User-Agent", ua)

	resp, err := client.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("拉取订阅失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("上游返回异常状态码: HTTP %d", resp.StatusCode)
	}

	// Cap body to 16MB to prevent memory abuse
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16*1024*1024))
	if err != nil {
		return "", "", fmt.Errorf("读取订阅内容失败: %w", err)
	}
	userinfo := resp.Header.Get("Subscription-Userinfo")
	return string(data), userinfo, nil
}
