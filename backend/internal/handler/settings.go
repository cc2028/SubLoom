package handler

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"backend/internal/model"
	"backend/internal/repository"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func (h *Handler) GetSettings(c *gin.Context) {
	all, err := h.Store.GetAllSettings()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	// Never leak password hash or jwt secret
	c.JSON(http.StatusOK, gin.H{
		"settings": gin.H{
			"default_listen_addr":        all[repository.SettingDefaultListenAddr],
			"probe_test_url":             all[repository.SettingProbeTestURL],
			"probe_download_url":         all[repository.SettingProbeDownloadURL],
			"probe_timeout_ms":           h.Store.GetSettingInt(repository.SettingProbeTimeoutMs, 5000),
			"probe_download_timeout_ms":  h.Store.GetSettingInt(repository.SettingProbeDownloadTimeoutMs, 8000),
			"probe_concurrency":          h.Store.GetSettingInt(repository.SettingProbeConcurrency, 10),
			"probe_download_concurrency": h.Store.GetSettingInt(repository.SettingProbeDownloadConcurrency, 2),
			"public_base_url":            all[repository.SettingPublicBaseURL],
		},
		"prober_status": h.Prober.Status(),
	})
}

func (h *Handler) UpdateSettings(c *gin.Context) {
	var req struct {
		DefaultListenAddr        *string `json:"default_listen_addr"`
		ProbeTestURL             *string `json:"probe_test_url"`
		ProbeDownloadURL         *string `json:"probe_download_url"`
		ProbeTimeoutMs           *int    `json:"probe_timeout_ms"`
		ProbeDownloadTimeoutMs   *int    `json:"probe_download_timeout_ms"`
		ProbeConcurrency         *int    `json:"probe_concurrency"`
		ProbeDownloadConcurrency *int    `json:"probe_download_concurrency"`
		PublicBaseURL            *string `json:"public_base_url"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数无效"})
		return
	}

	if req.DefaultListenAddr != nil {
		_ = h.Store.SetSetting(repository.SettingDefaultListenAddr, strings.TrimSpace(*req.DefaultListenAddr))
	}
	if req.ProbeTestURL != nil && strings.TrimSpace(*req.ProbeTestURL) != "" {
		_ = h.Store.SetSetting(repository.SettingProbeTestURL, strings.TrimSpace(*req.ProbeTestURL))
	}
	if req.ProbeDownloadURL != nil && strings.TrimSpace(*req.ProbeDownloadURL) != "" {
		_ = h.Store.SetSetting(repository.SettingProbeDownloadURL, strings.TrimSpace(*req.ProbeDownloadURL))
	}
	if req.ProbeTimeoutMs != nil && *req.ProbeTimeoutMs >= 500 && *req.ProbeTimeoutMs <= 30000 {
		_ = h.Store.SetSetting(repository.SettingProbeTimeoutMs, strconv.Itoa(*req.ProbeTimeoutMs))
	}
	if req.ProbeDownloadTimeoutMs != nil && *req.ProbeDownloadTimeoutMs >= 1000 && *req.ProbeDownloadTimeoutMs <= 60000 {
		_ = h.Store.SetSetting(repository.SettingProbeDownloadTimeoutMs, strconv.Itoa(*req.ProbeDownloadTimeoutMs))
	}
	if req.ProbeConcurrency != nil && *req.ProbeConcurrency >= 1 && *req.ProbeConcurrency <= 50 {
		_ = h.Store.SetSetting(repository.SettingProbeConcurrency, strconv.Itoa(*req.ProbeConcurrency))
	}
	if req.ProbeDownloadConcurrency != nil && *req.ProbeDownloadConcurrency >= 1 && *req.ProbeDownloadConcurrency <= 10 {
		_ = h.Store.SetSetting(repository.SettingProbeDownloadConcurrency, strconv.Itoa(*req.ProbeDownloadConcurrency))
	}
	if req.PublicBaseURL != nil {
		_ = h.Store.SetSetting(repository.SettingPublicBaseURL, strings.TrimRight(strings.TrimSpace(*req.PublicBaseURL), "/"))
	}

	h.GetSettings(c)
}

// BackupSnapshot represents a full portable JSON backup (excluding auth secrets).
type BackupSnapshot struct {
	Version       string                    `json:"version"`
	ExportedAt    string                    `json:"exported_at"`
	Settings      map[string]string         `json:"settings"`
	Subscriptions []model.Subscription      `json:"subscriptions"`
	Nodes         []model.Node              `json:"nodes"`
	Groups        []model.NodeGroup         `json:"groups"`
	Overrides     []model.GroupNodeOverride `json:"overrides"`
	Users      []model.User           `json:"users"`
	Listeners     []model.UserListener   `json:"listeners"`
}

func (h *Handler) ExportBackup(c *gin.Context) {
	allSettings, err := h.Store.GetAllSettings()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "导出系统配置失败: " + err.Error()})
		return
	}
	safeSettings := map[string]string{}
	for k, v := range allSettings {
		if k == repository.SettingAdminPasswordHash || k == repository.SettingJWTSecret {
			continue
		}
		safeSettings[k] = v
	}

	var subs []model.Subscription
	var nodes []model.Node
	var groups []model.NodeGroup
	var overrides []model.GroupNodeOverride
	var users []model.User
	var listeners []model.UserListener

	if err := h.Store.DB.Order("id ASC").Find(&subs).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "导出订阅失败: " + err.Error()})
		return
	}
	for i := range subs {
		subs[i].Hydrate()
	}
	if err := h.Store.DB.Order("id ASC").Find(&nodes).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "导出节点失败: " + err.Error()})
		return
	}
	for i := range nodes {
		nodes[i].Config = nodes[i].ParseConfig()
	}
	if err := h.Store.DB.Order("id ASC").Find(&groups).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "导出分组失败: " + err.Error()})
		return
	}
	for i := range groups {
		groups[i].MatchRules = groups[i].ParseMatchRules()
		groups[i].NestedGroupIDs = groups[i].ParseNestedGroupIDs()
	}
	if err := h.Store.DB.Order("id ASC").Find(&overrides).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "导出分组覆写失败: " + err.Error()})
		return
	}
	if err := h.Store.DB.Order("id ASC").Find(&users).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "导出用户失败: " + err.Error()})
		return
	}
	for i := range users {
		users[i].BaseTemplate = users[i].ParseBaseTemplate()
	}
	if err := h.Store.DB.Order("id ASC").Find(&listeners).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "导出端口监听失败: " + err.Error()})
		return
	}
	for i := range listeners {
		listeners[i].Config = listeners[i].ParseConfig()
	}

	snap := BackupSnapshot{
		Version:       "1.0",
		ExportedAt:    time.Now().UTC().Format(time.RFC3339),
		Settings:      safeSettings,
		Subscriptions: subs,
		Nodes:         nodes,
		Groups:        groups,
		Overrides:     overrides,
		Users:         users,
		Listeners:     listeners,
	}
	c.Header("Content-Disposition", "attachment; filename=\"subloom-backup.json\"")
	c.JSON(http.StatusOK, snap)
}

func (h *Handler) ImportBackup(c *gin.Context) {
	var snap BackupSnapshot
	if err := c.ShouldBindJSON(&snap); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "备份 JSON 格式无效: " + err.Error()})
		return
	}
	if strings.TrimSpace(snap.Version) == "" &&
		snap.Settings == nil &&
		snap.Subscriptions == nil &&
		snap.Nodes == nil &&
		snap.Groups == nil &&
		snap.Users == nil &&
		snap.Listeners == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "备份文件内容为空或不是有效的备份快照"})
		return
	}

	err := h.Store.DB.Transaction(func(tx *gorm.DB) error {
		// Clear domain tables
		for _, tbl := range []any{
			&model.SystemLog{},
			&model.PullLog{},
			&model.UserListener{},
			&model.User{},
			&model.GroupNodeOverride{},
			&model.NodeGroup{},
			&model.Node{},
			&model.Subscription{},
		} {
			if err := tx.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(tbl).Error; err != nil {
				return err
			}
		}

		// Replace non-secret settings inside the same transaction
		if err := tx.Where("key NOT IN ?", []string{
			repository.SettingAdminPasswordHash,
			repository.SettingJWTSecret,
		}).Delete(&model.Setting{}).Error; err != nil {
			return err
		}
		now := time.Now()
		for k, v := range snap.Settings {
			if k == "" || k == repository.SettingAdminPasswordHash || k == repository.SettingJWTSecret {
				continue
			}
			rec := model.Setting{Key: k, Value: v, UpdatedAt: now}
			if err := tx.Create(&rec).Error; err != nil {
				return err
			}
		}

		for _, s := range snap.Subscriptions {
			if s.UserinfoJSON == "" && s.Userinfo != nil {
				if b, jerr := json.Marshal(s.Userinfo); jerr == nil {
					s.UserinfoJSON = string(b)
				}
			}
			if err := tx.Select("*").Create(&s).Error; err != nil {
				return err
			}
		}
		for _, n := range snap.Nodes {
			if n.ConfigJSON == "" {
				n.SetConfig(n.Config)
			}
			if err := tx.Select("*").Create(&n).Error; err != nil {
				return err
			}
		}
		for _, g := range snap.Groups {
			if g.MatchRulesJSON == "" {
				g.SetMatchRules(g.MatchRules)
			}
			if g.NestedGroupIDsJSON == "" {
				g.SetNestedGroupIDs(g.NestedGroupIDs)
			}
			if err := tx.Select("*").Create(&g).Error; err != nil {
				return err
			}
		}
		for _, ov := range snap.Overrides {
			if err := tx.Select("*").Create(&ov).Error; err != nil {
				return err
			}
		}
		for _, p := range snap.Users {
			p.Listeners = nil
			if p.BaseTemplateJSON == "" {
				p.SetBaseTemplate(p.BaseTemplate)
			}
			if err := tx.Select("*").Create(&p).Error; err != nil {
				return err
			}
		}
		for _, l := range snap.Listeners {
			if l.ConfigJSON == "" {
				l.SetConfig(l.Config)
			}
			if err := tx.Select("*").Create(&l).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "恢复备份失败: " + err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"ok":            true,
		"subscriptions": len(snap.Subscriptions),
		"nodes":         len(snap.Nodes),
		"groups":        len(snap.Groups),
		"users":         len(snap.Users),
		"listeners":     len(snap.Listeners),
	})
}
