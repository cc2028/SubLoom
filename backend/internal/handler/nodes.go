package handler

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"backend/internal/middleware"
	"backend/internal/model"
	"backend/internal/parser"
	"backend/internal/prober"
	"backend/internal/region"

	"github.com/gin-gonic/gin"
)

func (h *Handler) ListNodes(c *gin.Context) {
	q := h.Store.DB.Model(&model.Node{})

	if reg := strings.ToUpper(strings.TrimSpace(c.Query("region"))); reg != "" && reg != "ALL" {
		q = q.Where("(region_override = ? OR (region_override = '' AND auto_region = ?))", reg, reg)
	}
	if proto := strings.ToLower(strings.TrimSpace(c.Query("protocol"))); proto != "" && proto != "all" {
		q = q.Where("protocol = ?", proto)
	}
	if sub := strings.TrimSpace(c.Query("subscription_id")); sub != "" && sub != "all" {
		if sub == "manual" {
			q = q.Where("subscription_id IS NULL")
		} else if sid, err := strconv.Atoi(sub); err == nil {
			q = q.Where("subscription_id = ?", sid)
		}
	}
	if enabled := strings.TrimSpace(c.Query("enabled")); enabled == "true" || enabled == "false" {
		q = q.Where("enabled = ?", enabled == "true")
	}
	if latency := strings.TrimSpace(c.Query("latency")); latency != "" && latency != "all" {
		switch latency {
		case "fast":
			q = q.Where("last_latency_ms >= 0 AND last_latency_ms < 150")
		case "medium":
			q = q.Where("last_latency_ms >= 150 AND last_latency_ms <= 400")
		case "slow":
			q = q.Where("last_latency_ms > 400")
		case "timeout":
			q = q.Where("last_latency_ms = -1")
		case "untested":
			q = q.Where("last_latency_ms IS NULL")
		}
	}
	if search := strings.TrimSpace(c.Query("q")); search != "" {
		like := "%" + search + "%"
		q = q.Where("(name LIKE ? OR server LIKE ?)", like, like)
	}

	sortBy := c.DefaultQuery("sort", "id")
	order := strings.ToUpper(c.DefaultQuery("order", "ASC"))
	if order != "ASC" && order != "DESC" {
		order = "ASC"
	}
	switch sortBy {
	case "latency":
		// Put valid positive latencies first when sorting ASC
		if order == "ASC" {
			q = q.Order("CASE WHEN last_latency_ms IS NULL OR last_latency_ms < 0 THEN 1 ELSE 0 END ASC, last_latency_ms ASC")
		} else {
			q = q.Order("CASE WHEN last_latency_ms IS NULL THEN 1 ELSE 0 END ASC, last_latency_ms DESC")
		}
	case "speed":
		q = q.Order("CASE WHEN last_speed_mbps IS NULL THEN 1 ELSE 0 END ASC, last_speed_mbps " + order)
	case "name":
		q = q.Order("name " + order)
	default:
		q = q.Order("sort_order ASC, id " + order)
	}

	var nodes []model.Node
	if err := q.Find(&nodes).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	subNames := h.Store.SubscriptionNameMap()
	subPrefixes := h.Store.SubscriptionPrefixMap()
	for i := range nodes {
		nodes[i].Hydrate(subNames, subPrefixes)
	}
	c.JSON(http.StatusOK, gin.H{"items": nodes, "total": len(nodes)})
}

type nodePayload struct {
	Name           string                    `json:"name" binding:"required"`
	Protocol       string                    `json:"protocol" binding:"required"`
	Server         string                    `json:"server" binding:"required"`
	Port           int                       `json:"port" binding:"required"`
	RegionOverride string                    `json:"region_override"`
	Config         model.CanonicalNodeConfig `json:"config"`
	Enabled        *bool                     `json:"enabled"`
}

func (h *Handler) CreateNode(c *gin.Context) {
	var req nodePayload
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请填写节点名称、协议、服务器与端口"})
		return
	}
	if req.Port < 1 || req.Port > 65535 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "端口必须在 1-65535 之间"})
		return
	}
	name := strings.TrimSpace(req.Name)
	server := strings.TrimSpace(req.Server)
	if name == "" || server == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "节点名称和服务器地址不能为空"})
		return
	}
	proto := parser.NormalizeProtocol(req.Protocol)
	if !parser.IsSupportedProtocol(proto) {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("不支持的协议类型: %s", req.Protocol)})
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	autoReg := region.Detect(name, server)
	var maxOrder int
	_ = h.Store.DB.Model(&model.Node{}).Where("subscription_id IS NULL").Select("COALESCE(MAX(sort_order), -1)").Scan(&maxOrder).Error
	node := model.Node{
		SubscriptionID: nil,
		Fingerprint:    parser.ComputeFingerprint(nil, proto, server, req.Port, req.Config),
		Name:           name,
		Protocol:       proto,
		Server:         server,
		Port:           req.Port,
		AutoRegion:     autoReg,
		RegionOverride: strings.ToUpper(strings.TrimSpace(req.RegionOverride)),
		Enabled:        enabled,
		SortOrder:      maxOrder + 1,
	}
	node.SetConfig(req.Config)

	if err := h.Store.DB.Create(&node).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	node.Hydrate(nil)
	c.JSON(http.StatusCreated, gin.H{"item": node})
}

func (h *Handler) ReorderNodes(c *gin.Context) {
	h.handleReorder(c, &model.Node{}, "subscription_id IS NULL")
}

func (h *Handler) ParseNodeURI(c *gin.Context) {
	var req struct {
		Content string `json:"content" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Content) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请输入分享地址或 Clash 配置"})
		return
	}
	parsed, warnings, err := parser.ParseAny(req.Content)
	if err != nil || len(parsed) == 0 {
		msg := "无法解析该节点分享地址或 Clash 配置"
		if err != nil {
			msg = err.Error()
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": msg, "warnings": warnings})
		return
	}
	pn := parsed[0]
	c.JSON(http.StatusOK, gin.H{
		"item": gin.H{
			"name":        pn.Name,
			"protocol":    pn.Protocol,
			"server":      pn.Server,
			"port":        pn.Port,
			"auto_region": pn.AutoRegion,
			"config":      pn.Config,
		},
		"total":    len(parsed),
		"warnings": warnings,
	})
}

func (h *Handler) ImportNodes(c *gin.Context) {
	var req struct {
		Content        string `json:"content" binding:"required"`
		RegionOverride string `json:"region_override"`
		NamePrefix     string `json:"name_prefix"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请粘贴分享链接、Base64、Clash YAML 或 Sing-box JSON"})
		return
	}

	parsed, warnings, err := parser.ParseAny(req.Content)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "warnings": warnings})
		return
	}

	regOverride := strings.ToUpper(strings.TrimSpace(req.RegionOverride))
	var maxOrder int
	_ = h.Store.DB.Model(&model.Node{}).Where("subscription_id IS NULL").Select("COALESCE(MAX(sort_order), -1)").Scan(&maxOrder).Error
	created := make([]model.Node, 0, len(parsed))
	for i, pn := range parsed {
		name := pn.Name
		if req.NamePrefix != "" {
			name = req.NamePrefix + name
		}
		n := model.Node{
			SubscriptionID: nil,
			Fingerprint:    parser.ComputeFingerprint(nil, pn.Protocol, pn.Server, pn.Port, pn.Config),
			Name:           name,
			Protocol:       pn.Protocol,
			Server:         pn.Server,
			Port:           pn.Port,
			AutoRegion:     pn.AutoRegion,
			RegionOverride: regOverride,
			Enabled:        true,
			SortOrder:      maxOrder + 1 + i,
		}
		n.SetConfig(pn.Config)
		if err := h.Store.DB.Create(&n).Error; err == nil {
			n.Hydrate(nil)
			created = append(created, n)
		}
	}

	c.JSON(http.StatusCreated, gin.H{
		"items":    created,
		"imported": len(created),
		"warnings": warnings,
	})
}

func (h *Handler) UpdateNode(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的节点 ID"})
		return
	}
	var node model.Node
	if err := h.Store.DB.First(&node, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "节点不存在"})
		return
	}

	var req struct {
		Name           *string                    `json:"name"`
		Protocol       *string                    `json:"protocol"`
		Server         *string                    `json:"server"`
		Port           *int                       `json:"port"`
		RegionOverride *string                    `json:"region_override"`
		Config         *model.CanonicalNodeConfig `json:"config"`
		Enabled        *bool                      `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数无效"})
		return
	}

	if req.Name != nil {
		trimmed := strings.TrimSpace(*req.Name)
		if trimmed == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "节点名称不能为空"})
			return
		}
		node.Name = trimmed
	}
	if req.Protocol != nil {
		proto := parser.NormalizeProtocol(*req.Protocol)
		if !parser.IsSupportedProtocol(proto) {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("不支持的协议类型: %s", *req.Protocol)})
			return
		}
		node.Protocol = proto
	}
	if req.Server != nil {
		trimmed := strings.TrimSpace(*req.Server)
		if trimmed == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "服务器地址不能为空"})
			return
		}
		node.Server = trimmed
	}
	if req.Port != nil {
		if *req.Port < 1 || *req.Port > 65535 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "端口必须在 1-65535 之间"})
			return
		}
		node.Port = *req.Port
	}
	if req.RegionOverride != nil {
		node.RegionOverride = strings.ToUpper(strings.TrimSpace(*req.RegionOverride))
	}
	if req.Config != nil {
		node.SetConfig(*req.Config)
	}
	if req.Enabled != nil {
		node.Enabled = *req.Enabled
	}
	node.AutoRegion = region.Detect(node.Name, node.Server)
	node.Fingerprint = parser.ComputeFingerprint(node.SubscriptionID, node.Protocol, node.Server, node.Port, node.ParseConfig())

	if err := h.Store.DB.Save(&node).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	node.Hydrate(h.Store.SubscriptionNameMap())
	c.JSON(http.StatusOK, gin.H{"item": node})
}

func (h *Handler) DeleteNode(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的节点 ID"})
		return
	}
	_ = h.Store.DB.Where("node_id = ?", id).Delete(&model.GroupNodeOverride{}).Error
	if err := h.Store.DB.Delete(&model.Node{}, id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *Handler) BatchNodes(c *gin.Context) {
	var req struct {
		IDs            []uint `json:"ids" binding:"required"`
		Action         string `json:"action" binding:"required"` // enable, disable, delete, set_region
		RegionOverride string `json:"region_override"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.IDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请选择节点并指定操作"})
		return
	}

	switch req.Action {
	case "enable":
		_ = h.Store.DB.Model(&model.Node{}).Where("id IN ?", req.IDs).Update("enabled", true).Error
	case "disable":
		_ = h.Store.DB.Model(&model.Node{}).Where("id IN ?", req.IDs).Update("enabled", false).Error
	case "set_region":
		reg := strings.ToUpper(strings.TrimSpace(req.RegionOverride))
		_ = h.Store.DB.Model(&model.Node{}).Where("id IN ?", req.IDs).Update("region_override", reg).Error
	case "delete":
		_ = h.Store.DB.Where("node_id IN ?", req.IDs).Delete(&model.GroupNodeOverride{}).Error
		_ = h.Store.DB.Where("id IN ?", req.IDs).Delete(&model.Node{}).Error
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "不支持的批量操作"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "affected": len(req.IDs)})
}

// --- Node Probing & SSE ---

func (h *Handler) ProbeStatus(c *gin.Context) {
	c.JSON(http.StatusOK, h.Prober.Status())
}

func (h *Handler) DownloadMihomo(c *gin.Context) {
	var req prober.DownloadMihomoOptions
	_ = c.ShouldBindJSON(&req)
	status, err := h.Prober.DownloadMihomo(c.Request.Context(), req)
	if err != nil {
		slog.Warn("mihomo download api returned error",
			"client_ip", middleware.ClientIP(c),
			"error", err,
		)
		c.JSON(http.StatusBadRequest, gin.H{
			"error":  err.Error(),
			"status": status,
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"status":  status,
		"message": "mihomo 内核下载并校验成功",
	})
}

func (h *Handler) StartProbe(c *gin.Context) {
	var req prober.ProbeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		// Allow empty body -> probe all enabled nodes
		req = prober.ProbeRequest{}
	}
	jobID, mode, total, err := h.Prober.StartJob(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"job_id": jobID,
		"mode":   mode,
		"total":  total,
	})
}

func (h *Handler) StreamProbe(c *gin.Context) {
	jobID := strings.TrimSpace(c.Query("jobId"))
	if jobID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "缺少 jobId"})
		return
	}

	history, ch, done, ok := h.Prober.Subscribe(jobID)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "测速任务不存在或已过期"})
		return
	}
	defer h.Prober.Unsubscribe(jobID, ch)

	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("X-Accel-Buffering", "no")

	flusher, _ := c.Writer.(http.Flusher)

	writeEvent := func(ev prober.ProbeEvent) {
		b, _ := json.Marshal(ev)
		_, _ = fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", ev.Type, string(b))
		if flusher != nil {
			flusher.Flush()
		}
	}

	for _, ev := range history {
		writeEvent(ev)
		if ev.Type == "done" {
			return
		}
	}
	if done || ch == nil {
		return
	}

	ctxDone := c.Request.Context().Done()
	for {
		select {
		case <-ctxDone:
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			writeEvent(ev)
			if ev.Type == "done" {
				return
			}
		}
	}
}
