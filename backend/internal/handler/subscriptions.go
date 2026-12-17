package handler

import (
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"backend/internal/model"

	"github.com/gin-gonic/gin"
)

func (h *Handler) ListSubscriptions(c *gin.Context) {
	var subs []model.Subscription
	if err := h.Store.DB.Order("id ASC").Find(&subs).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	// Count nodes per subscription
	type cntRow struct {
		SubscriptionID uint
		Cnt            int64
	}
	var rows []cntRow
	h.Store.DB.Model(&model.Node{}).
		Select("subscription_id, count(*) as cnt").
		Where("subscription_id IS NOT NULL").
		Group("subscription_id").
		Scan(&rows)
	cntMap := make(map[uint]int64, len(rows))
	for _, r := range rows {
		cntMap[r.SubscriptionID] = r.Cnt
	}

	for i := range subs {
		subs[i].Hydrate()
		subs[i].NodeCount = cntMap[subs[i].ID]
	}
	c.JSON(http.StatusOK, gin.H{"items": subs})
}

type subscriptionPayload struct {
	Name            string `json:"name" binding:"required"`
	URL             string `json:"url" binding:"required"`
	NamePrefix      string `json:"name_prefix"`
	UserAgent       string `json:"user_agent"`
	FetchProxy      string `json:"fetch_proxy"`
	SyncIntervalMin int    `json:"sync_interval_min"`
	Enabled         *bool  `json:"enabled"`
	SyncNow         bool   `json:"sync_now"`
}

func (h *Handler) CreateSubscription(c *gin.Context) {
	var req subscriptionPayload
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请填写订阅名称和地址"})
		return
	}
	name := strings.TrimSpace(req.Name)
	subURL := strings.TrimSpace(req.URL)
	if name == "" || subURL == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "订阅名称和地址不能为空"})
		return
	}
	namePrefix := strings.TrimSpace(req.NamePrefix)
	if pLen := utf8.RuneCountInString(namePrefix); pLen < 1 || pLen > 6 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "节点名称前缀为必填项，且长度需在 1~6 个字符之间"})
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	ua := strings.TrimSpace(req.UserAgent)
	if ua == "" {
		ua = "v2rayN/6.45"
	}
	sub := model.Subscription{
		Name:            name,
		URL:             subURL,
		NamePrefix:      namePrefix,
		UserAgent:       ua,
		FetchProxy:      strings.TrimSpace(req.FetchProxy),
		SyncIntervalMin: req.SyncIntervalMin,
		Enabled:         enabled,
		Status:          "idle",
	}
	if err := h.Store.DB.Create(&sub).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	var syncErr string
	if req.SyncNow {
		if _, err := h.Scheduler.SyncSubscription(c.Request.Context(), sub.ID); err != nil {
			syncErr = err.Error()
		}
		_ = h.Store.DB.First(&sub, sub.ID).Error
	}
	sub.Hydrate()
	var cnt int64
	h.Store.DB.Model(&model.Node{}).Where("subscription_id = ?", sub.ID).Count(&cnt)
	sub.NodeCount = cnt

	c.JSON(http.StatusCreated, gin.H{"item": sub, "sync_error": syncErr})
}

func (h *Handler) UpdateSubscription(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的订阅 ID"})
		return
	}
	var sub model.Subscription
	if err := h.Store.DB.First(&sub, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "订阅源不存在"})
		return
	}

	var req subscriptionPayload
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求参数无效"})
		return
	}
	name := strings.TrimSpace(req.Name)
	subURL := strings.TrimSpace(req.URL)
	if name == "" || subURL == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "订阅名称和地址不能为空"})
		return
	}
	namePrefix := strings.TrimSpace(req.NamePrefix)
	if pLen := utf8.RuneCountInString(namePrefix); pLen < 1 || pLen > 6 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "节点名称前缀为必填项，且长度需在 1~6 个字符之间"})
		return
	}
	sub.Name = name
	sub.URL = subURL
	sub.NamePrefix = namePrefix
	if strings.TrimSpace(req.UserAgent) != "" {
		sub.UserAgent = strings.TrimSpace(req.UserAgent)
	}
	sub.FetchProxy = strings.TrimSpace(req.FetchProxy)
	sub.SyncIntervalMin = req.SyncIntervalMin
	if req.Enabled != nil {
		sub.Enabled = *req.Enabled
	}

	if err := h.Store.DB.Save(&sub).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	sub.Hydrate()
	var cnt int64
	h.Store.DB.Model(&model.Node{}).Where("subscription_id = ?", sub.ID).Count(&cnt)
	sub.NodeCount = cnt
	c.JSON(http.StatusOK, gin.H{"item": sub})
}

func (h *Handler) DeleteSubscription(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的订阅 ID"})
		return
	}

	// Clean up associated nodes and their group overrides
	var nodeIDs []uint
	h.Store.DB.Model(&model.Node{}).Where("subscription_id = ?", id).Pluck("id", &nodeIDs)
	if len(nodeIDs) > 0 {
		_ = h.Store.DB.Where("node_id IN ?", nodeIDs).Delete(&model.GroupNodeOverride{}).Error
		_ = h.Store.DB.Where("id IN ?", nodeIDs).Delete(&model.Node{}).Error
	}
	if err := h.Store.DB.Delete(&model.Subscription{}, id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "deleted_nodes": len(nodeIDs)})
}

func (h *Handler) SyncSubscription(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的订阅 ID"})
		return
	}
	summary, err := h.Scheduler.SyncSubscription(c.Request.Context(), uint(id))
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"summary": summary})
}

func (h *Handler) SyncAllSubscriptions(c *gin.Context) {
	summaries, errs := h.Scheduler.SyncAll(c.Request.Context())
	c.JSON(http.StatusOK, gin.H{
		"summaries": summaries,
		"errors":    errs,
	})
}
