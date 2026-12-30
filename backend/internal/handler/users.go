package handler

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"backend/internal/compiler"
	"backend/internal/middleware"
	"backend/internal/model"
	"backend/internal/repository"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

var shortIDRegex = regexp.MustCompile(`^[a-zA-Z0-9_-]{2,48}$`)

func generateShortID(length int) string {
	const charset = "abcdefghjkmnpqrstuvwxyz23456789"
	out := make([]byte, length)
	max := big.NewInt(int64(len(charset)))
	for i := range out {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			out[i] = charset[i%len(charset)]
		} else {
			out[i] = charset[n.Int64()]
		}
	}
	return string(out)
}

func (h *Handler) hydrateUser(p *model.User, loadListeners bool) {
	p.BaseTemplate = p.ParseBaseTemplate()
	var listeners []model.UserListener
	h.Store.DB.Where("user_id = ?", p.ID).Order("sort_order ASC, port ASC").Find(&listeners)
	p.ListenerCount = len(listeners)
	if loadListeners {
		groupNames := map[uint]string{}
		var groups []model.NodeGroup
		h.Store.DB.Select("id", "name").Find(&groups)
		for _, g := range groups {
			groupNames[g.ID] = g.Name
		}
		subPrefixes := h.Store.SubscriptionPrefixMap()
		nodeNames := map[uint]string{}
		var nodes []model.Node
		h.Store.DB.Select("id", "name", "subscription_id").Find(&nodes)
		for _, n := range nodes {
			display := n.Name
			if n.SubscriptionID != nil {
				if pfx := subPrefixes[*n.SubscriptionID]; pfx != "" && !strings.HasPrefix(display, pfx) {
					display = pfx + display
				}
			}
			nodeNames[n.ID] = display
		}
		for i := range listeners {
			listeners[i].Enabled = true
			listeners[i].Config = listeners[i].ParseConfig()
			switch listeners[i].TargetType {
			case "group":
				listeners[i].TargetName = groupNames[listeners[i].TargetID]
			case "node":
				listeners[i].TargetName = nodeNames[listeners[i].TargetID]
			case "direct":
				listeners[i].TargetName = "DIRECT"
			case "reject":
				listeners[i].TargetName = "REJECT"
			}
		}
		p.Listeners = listeners
	}
}

func (h *Handler) ListUsers(c *gin.Context) {
	var users []model.User
	if err := h.Store.DB.Order("sort_order ASC, id ASC").Find(&users).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	for i := range users {
		h.hydrateUser(&users[i], true)
	}
	c.JSON(http.StatusOK, gin.H{"items": users})
}

func (h *Handler) GetUser(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的配置 ID"})
		return
	}
	var p model.User
	if err := h.Store.DB.First(&p, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "配置不存在"})
		return
	}
	h.hydrateUser(&p, true)
	c.JSON(http.StatusOK, gin.H{"item": p})
}

type profilePayload struct {
	Name             string                     `json:"name" binding:"required"`
	ShortID          string                     `json:"short_id"`
	Enabled          *bool                      `json:"enabled"`
	DedupEnabled     *bool                      `json:"dedup_enabled"`
	TreeShakeEnabled *bool                      `json:"tree_shake_enabled"`
	BaseTemplate     *model.UserBaseTemplate `json:"base_template"`
}

func (h *Handler) CreateUser(c *gin.Context) {
	var req profilePayload
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请填写配置名称"})
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "配置名称不能为空"})
		return
	}
	shortID := strings.TrimSpace(req.ShortID)
	if shortID == "" {
		shortID = generateShortID(8)
	} else if !shortIDRegex.MatchString(shortID) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "标识仅支持 2-48 位字母、数字、下划线或连字符"})
		return
	}

	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	dedup := true
	if req.DedupEnabled != nil {
		dedup = *req.DedupEnabled
	}
	treeShake := true
	if req.TreeShakeEnabled != nil {
		treeShake = *req.TreeShakeEnabled
	}

	var maxOrder int
	_ = h.Store.DB.Model(&model.User{}).Select("COALESCE(MAX(sort_order), -1)").Scan(&maxOrder).Error

	p := model.User{
		Name:             name,
		ShortID:          shortID,
		Enabled:          enabled,
		DedupEnabled:     dedup,
		TreeShakeEnabled: treeShake,
		SortOrder:        maxOrder + 1,
	}
	if req.BaseTemplate != nil {
		p.SetBaseTemplate(*req.BaseTemplate)
	} else {
		p.SetBaseTemplate(p.ParseBaseTemplate())
	}

	if err := h.Store.DB.Create(&p).Error; err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": "创建失败，标识可能已被占用"})
		return
	}
	h.hydrateUser(&p, true)
	c.JSON(http.StatusCreated, gin.H{"item": p})
}

func (h *Handler) UpdateUser(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的配置 ID"})
		return
	}
	var p model.User
	if err := h.Store.DB.First(&p, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "配置不存在"})
		return
	}

	var req profilePayload
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数无效"})
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "配置名称不能为空"})
		return
	}
	p.Name = name
	if strings.TrimSpace(req.ShortID) != "" {
		sid := strings.TrimSpace(req.ShortID)
		if !shortIDRegex.MatchString(sid) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "标识仅支持 2-48 位字母、数字、下划线或连字符"})
			return
		}
		p.ShortID = sid
	}
	if req.Enabled != nil {
		p.Enabled = *req.Enabled
	}
	if req.DedupEnabled != nil {
		p.DedupEnabled = *req.DedupEnabled
	}
	if req.TreeShakeEnabled != nil {
		p.TreeShakeEnabled = *req.TreeShakeEnabled
	}
	if req.BaseTemplate != nil {
		p.SetBaseTemplate(*req.BaseTemplate)
	}

	if err := h.Store.DB.Save(&p).Error; err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": "更新失败，标识可能冲突"})
		return
	}
	h.hydrateUser(&p, true)
	c.JSON(http.StatusOK, gin.H{"item": p})
}

func (h *Handler) ReorderUsers(c *gin.Context) {
	h.handleReorder(c, &model.User{}, "")
}

func (h *Handler) DeleteUser(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的配置 ID"})
		return
	}
	_ = h.Store.DB.Where("user_id = ?", id).Delete(&model.UserListener{}).Error
	_ = h.Store.DB.Where("user_id = ?", id).Delete(&model.PullLog{}).Error
	if err := h.Store.DB.Delete(&model.User{}, id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *Handler) ResetUserShortID(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的配置 ID"})
		return
	}
	var p model.User
	if err := h.Store.DB.First(&p, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "配置不存在"})
		return
	}
	p.ShortID = generateShortID(8)
	if err := h.Store.DB.Model(&p).Update("short_id", p.ShortID).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"short_id": p.ShortID})
}

// --- User Listeners ---

type listenerPayload struct {
	Name       string                `json:"name"`
	Protocol   string                `json:"protocol"`
	ListenAddr *string               `json:"listen_addr"`
	Port       int                   `json:"port" binding:"required"`
	Username   string                `json:"username"`
	Password   string                `json:"password"`
	Config     *model.ListenerConfig `json:"config"`
	TargetType string                `json:"target_type"`
	TargetID   uint                  `json:"target_id"`
	Enabled    *bool                 `json:"enabled"`
	SortOrder  int                   `json:"sort_order"`
}

func parseAndValidateListenerProtocol(p string) (string, bool) {
	norm := strings.ToLower(strings.TrimSpace(p))
	switch norm {
	case "":
		return "mixed", true
	case "mixed", "vless", "hysteria2":
		return norm, true
	default:
		return "", false
	}
}

func normalizeAndValidateListenerConfig(proto, password string, cfg model.ListenerConfig) (model.ListenerConfig, string) {
	switch proto {
	case "vless":
		cfg.UUID = strings.TrimSpace(cfg.UUID)
		if cfg.UUID == "" {
			return cfg, "VLESS 协议需要填写 UUID"
		}
		switch strings.ToLower(strings.TrimSpace(cfg.TransportType)) {
		case "", "none":
			cfg.TransportType = ""
			cfg.TransportPath = ""
		case "ws":
			cfg.TransportType = "ws"
			cfg.TransportPath = strings.TrimSpace(cfg.TransportPath)
			if cfg.TransportPath == "" {
				cfg.TransportPath = "/ws"
			}
		default:
			return cfg, "VLESS 传输协议仅支持无或 ws"
		}
		if cfg.TLSEnabled {
			cfg.CertPath = strings.TrimSpace(cfg.CertPath)
			cfg.KeyPath = strings.TrimSpace(cfg.KeyPath)
			if cfg.CertPath == "" || cfg.KeyPath == "" {
				return cfg, "开启 TLS 后需要填写证书路径与私钥路径"
			}
		} else {
			cfg.CertPath = ""
			cfg.KeyPath = ""
		}
		cfg.ObfsPassword = ""
		cfg.MasqueradeURL = ""
		return cfg, ""
	case "hysteria2":
		if strings.TrimSpace(password) == "" {
			return cfg, "Hysteria2 协议需要填写密码"
		}
		cfg.TLSEnabled = true
		cfg.CertPath = strings.TrimSpace(cfg.CertPath)
		cfg.KeyPath = strings.TrimSpace(cfg.KeyPath)
		if cfg.CertPath == "" || cfg.KeyPath == "" {
			return cfg, "Hysteria2 需要填写 TLS 证书路径与私钥路径"
		}
		cfg.ObfsPassword = strings.TrimSpace(cfg.ObfsPassword)
		cfg.MasqueradeURL = strings.TrimSpace(cfg.MasqueradeURL)
		cfg.UUID = ""
		cfg.TransportType = ""
		cfg.TransportPath = ""
		return cfg, ""
	default:
		return model.ListenerConfig{}, ""
	}
}

func (h *Handler) CreateListener(c *gin.Context) {
	pid, err := strconv.Atoi(c.Param("id"))
	if err != nil || pid <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的配置 ID"})
		return
	}
	var p model.User
	if err := h.Store.DB.First(&p, pid).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "配置不存在"})
		return
	}

	var req listenerPayload
	if err := c.ShouldBindJSON(&req); err != nil || req.Port < 1 || req.Port > 65535 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请输入有效端口号 (1-65535)"})
		return
	}
	proto, ok := parseAndValidateListenerProtocol(req.Protocol)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "不支持的监听协议，仅支持 mixed、vless、hysteria2"})
		return
	}
	var rawCfg model.ListenerConfig
	if req.Config != nil {
		rawCfg = *req.Config
	}
	cfg, cfgErr := normalizeAndValidateListenerConfig(proto, req.Password, rawCfg)
	if cfgErr != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": cfgErr})
		return
	}
	var addr string
	if req.ListenAddr == nil {
		addr, _ = h.Store.GetSetting(repository.SettingDefaultListenAddr)
		if addr == "" {
			addr = "127.0.0.1"
		}
	} else {
		addr = strings.TrimSpace(*req.ListenAddr)
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = fmt.Sprintf("%s-%d", proto, req.Port)
	}
	targetType := strings.ToLower(strings.TrimSpace(req.TargetType))
	if targetType == "" {
		targetType = "group"
	}
	sortOrder := req.SortOrder
	if sortOrder == 0 {
		var maxOrder int
		_ = h.Store.DB.Model(&model.UserListener{}).Where("user_id = ?", pid).Select("COALESCE(MAX(sort_order), -1)").Scan(&maxOrder).Error
		sortOrder = maxOrder + 1
	}

	l := model.UserListener{
		UserID:     uint(pid),
		Name:       name,
		Protocol:   proto,
		ListenAddr: addr,
		Port:       req.Port,
		Username:   strings.TrimSpace(req.Username),
		Password:   strings.TrimSpace(req.Password),
		TargetType: targetType,
		TargetID:   req.TargetID,
		Enabled:    true,
		SortOrder:  sortOrder,
	}
	l.SetConfig(cfg)
	if err := h.Store.DB.Create(&l).Error; err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": fmt.Sprintf("端口 %d 在当前配置中已被占用", req.Port)})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"item": l})
}

func (h *Handler) UpdateListener(c *gin.Context) {
	pid, err := strconv.Atoi(c.Param("id"))
	lid, err2 := strconv.Atoi(c.Param("listenerId"))
	if err != nil || err2 != nil || pid <= 0 || lid <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的 ID"})
		return
	}
	var l model.UserListener
	if err := h.Store.DB.Where("id = ? AND user_id = ?", lid, pid).First(&l).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "入站监听不存在"})
		return
	}

	var req listenerPayload
	if err := c.ShouldBindJSON(&req); err != nil || req.Port < 1 || req.Port > 65535 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请输入有效端口号 (1-65535)"})
		return
	}
	proto, ok := parseAndValidateListenerProtocol(req.Protocol)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "不支持的监听协议，仅支持 mixed、vless、hysteria2"})
		return
	}
	rawCfg := l.ParseConfig()
	if req.Config != nil {
		rawCfg = *req.Config
	}
	cfg, cfgErr := normalizeAndValidateListenerConfig(proto, req.Password, rawCfg)
	if cfgErr != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": cfgErr})
		return
	}
	l.Protocol = proto
	if req.ListenAddr != nil {
		l.ListenAddr = strings.TrimSpace(*req.ListenAddr)
	}
	l.Port = req.Port
	if strings.TrimSpace(req.Name) != "" {
		l.Name = strings.TrimSpace(req.Name)
	}
	l.Username = strings.TrimSpace(req.Username)
	l.Password = strings.TrimSpace(req.Password)
	l.SetConfig(cfg)
	if req.TargetType != "" {
		l.TargetType = strings.ToLower(strings.TrimSpace(req.TargetType))
	}
	l.TargetID = req.TargetID
	l.Enabled = true
	if req.SortOrder != 0 {
		l.SortOrder = req.SortOrder
	}

	if err := h.Store.DB.Save(&l).Error; err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": fmt.Sprintf("端口 %d 在当前配置中冲突", req.Port)})
		return
	}
	c.JSON(http.StatusOK, gin.H{"item": l})
}

func (h *Handler) DeleteListener(c *gin.Context) {
	pid, err := strconv.Atoi(c.Param("id"))
	lid, err2 := strconv.Atoi(c.Param("listenerId"))
	if err != nil || err2 != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的 ID"})
		return
	}
	if err := h.Store.DB.Where("id = ? AND user_id = ?", lid, pid).Delete(&model.UserListener{}).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *Handler) ReorderListeners(c *gin.Context) {
	pid, err := strconv.Atoi(c.Param("id"))
	if err != nil || pid <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的用户 ID"})
		return
	}
	var req struct {
		IDs []uint `json:"ids" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.IDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请提供有效的排序 ID 列表"})
		return
	}
	err = h.Store.DB.Transaction(func(tx *gorm.DB) error {
		for idx, id := range req.IDs {
			if err := tx.Model(&model.UserListener{}).Where("id = ? AND user_id = ?", id, pid).Update("sort_order", idx).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *Handler) ReorderUserGroups(c *gin.Context) {
	pid, err := strconv.Atoi(c.Param("id"))
	if err != nil || pid <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的用户 ID"})
		return
	}
	var req struct {
		IDs []uint `json:"ids" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请提供有效的分组排序 ID 列表"})
		return
	}
	var p model.User
	if err := h.Store.DB.First(&p, pid).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "用户不存在"})
		return
	}
	tpl := p.ParseBaseTemplate()
	tpl.GroupOrder = req.IDs
	p.SetBaseTemplate(tpl)
	if err := h.Store.DB.Save(&p).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	h.hydrateUser(&p, true)
	c.JSON(http.StatusOK, gin.H{"ok": true, "item": p})
}

func (h *Handler) BatchCreateListeners(c *gin.Context) {
	pid, err := strconv.Atoi(c.Param("id"))
	if err != nil || pid <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的配置 ID"})
		return
	}
	var p model.User
	if err := h.Store.DB.First(&p, pid).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "配置不存在"})
		return
	}

	var req struct {
		StartPort  int    `json:"start_port" binding:"required"`
		ListenAddr string `json:"listen_addr"`
		Protocol   string `json:"protocol"`
		Username   string `json:"username"`
		Password   string `json:"password"`
		GroupIDs   []uint `json:"group_ids" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.GroupIDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请填写起始端口并至少选择一个节点组"})
		return
	}
	// Deduplicate group IDs preserving order
	uniqueGroupIDs := make([]uint, 0, len(req.GroupIDs))
	seenGID := map[uint]bool{}
	for _, gid := range req.GroupIDs {
		if gid == 0 || seenGID[gid] {
			continue
		}
		seenGID[gid] = true
		uniqueGroupIDs = append(uniqueGroupIDs, gid)
	}
	if len(uniqueGroupIDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请至少选择一个有效节点组"})
		return
	}
	req.GroupIDs = uniqueGroupIDs
	if req.StartPort < 1 || req.StartPort+len(req.GroupIDs)-1 > 65535 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "端口范围超出 1-65535"})
		return
	}

	proto, ok := parseAndValidateListenerProtocol(req.Protocol)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "不支持的监听协议，仅支持 mixed、vless、hysteria2"})
		return
	}
	addr := strings.TrimSpace(req.ListenAddr)
	if addr == "" {
		addr, _ = h.Store.GetSetting(repository.SettingDefaultListenAddr)
		if addr == "" {
			addr = "127.0.0.1"
		}
	}

	// Load groups and verify all requested IDs exist
	var groups []model.NodeGroup
	h.Store.DB.Where("id IN ?", req.GroupIDs).Find(&groups)
	gMap := map[uint]model.NodeGroup{}
	for _, g := range groups {
		gMap[g.ID] = g
	}
	for _, gid := range req.GroupIDs {
		if _, ok := gMap[gid]; !ok {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("节点组 #%d 不存在", gid)})
			return
		}
	}

	var existing []model.UserListener
	h.Store.DB.Where("user_id = ?", pid).Find(&existing)
	usedPorts := map[int]bool{}
	maxOrder := 0
	for _, el := range existing {
		usedPorts[el.Port] = true
		if el.SortOrder > maxOrder {
			maxOrder = el.SortOrder
		}
	}

	var conflicts []int
	for i := range req.GroupIDs {
		port := req.StartPort + i
		if usedPorts[port] {
			conflicts = append(conflicts, port)
		}
	}
	if len(conflicts) > 0 {
		c.JSON(http.StatusConflict, gin.H{
			"error":     fmt.Sprintf("以下端口在当前配置中已被占用: %v", conflicts),
			"conflicts": conflicts,
		})
		return
	}

	created := make([]model.UserListener, 0, len(req.GroupIDs))
	err = h.Store.DB.Transaction(func(tx *gorm.DB) error {
		for i, gid := range req.GroupIDs {
			port := req.StartPort + i
			slug := fmt.Sprintf("%d", port)
			if g, ok := gMap[gid]; ok && g.RegionHint != "" {
				slug = fmt.Sprintf("%s-%d", strings.ToLower(g.RegionHint), port)
			}
			maxOrder++
			l := model.UserListener{
				UserID:  uint(pid),
				Name:       fmt.Sprintf("%s-%s", proto, slug),
				Protocol:   proto,
				ListenAddr: addr,
				Port:       port,
				Username:   req.Username,
				Password:   req.Password,
				TargetType: "group",
				TargetID:   gid,
				Enabled:    true,
				SortOrder:  maxOrder,
			}
			if err := tx.Create(&l).Error; err != nil {
				return err
			}
			created = append(created, l)
		}
		return nil
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"created": len(created), "items": created})
}

func (h *Handler) updateUserEntityNickname(
	c *gin.Context,
	entityParam string,
	entityLabel string,
	existsCheck func(entityID uint) error,
	getMap func(*model.UserBaseTemplate) map[uint]string,
	setMap func(*model.UserBaseTemplate, map[uint]string),
	respKey string,
) {
	pid, err := strconv.Atoi(c.Param("id"))
	if err != nil || pid <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的配置 ID"})
		return
	}
	eid, err := strconv.Atoi(c.Param(entityParam))
	if err != nil || eid <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("无效的%s ID", entityLabel)})
		return
	}
	var req struct {
		Nickname string `json:"nickname"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求参数格式错误"})
		return
	}

	var u model.User
	if err := h.Store.DB.First(&u, pid).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "配置不存在"})
		return
	}
	trimmed := strings.TrimSpace(req.Nickname)
	if trimmed != "" {
		if err := existsCheck(uint(eid)); err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": fmt.Sprintf("%s不存在", entityLabel)})
			return
		}
	}

	tpl := u.ParseBaseTemplate()
	m := getMap(&tpl)
	if m == nil {
		m = map[uint]string{}
	}
	if trimmed == "" {
		delete(m, uint(eid))
	} else {
		m[uint(eid)] = trimmed
	}
	setMap(&tpl, m)
	u.SetBaseTemplate(tpl)
	if err := h.Store.DB.Model(&u).Update("base_template_json", u.BaseTemplateJSON).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	out := getMap(&u.BaseTemplate)
	if out == nil {
		out = map[uint]string{}
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, respKey: out})
}

func (h *Handler) UpdateUserNodeNickname(c *gin.Context) {
	h.updateUserEntityNickname(
		c,
		"nodeId",
		"节点",
		func(id uint) error {
			var node model.Node
			return h.Store.DB.First(&node, id).Error
		},
		func(t *model.UserBaseTemplate) map[uint]string { return t.NodeNicknames },
		func(t *model.UserBaseTemplate, m map[uint]string) { t.NodeNicknames = m },
		"node_nicknames",
	)
}

func (h *Handler) UpdateUserGroupNickname(c *gin.Context) {
	h.updateUserEntityNickname(
		c,
		"groupId",
		"分组",
		func(id uint) error {
			var grp model.NodeGroup
			return h.Store.DB.First(&grp, id).Error
		},
		func(t *model.UserBaseTemplate) map[uint]string { return t.GroupNicknames },
		func(t *model.UserBaseTemplate, m map[uint]string) { t.GroupNicknames = m },
		"group_nicknames",
	)
}

// --- Compile Preview & Public /sub/:shortId ---

func (h *Handler) compileUser(p model.User, target string) (*compiler.CompileResult, []model.Subscription, error) {
	var listeners []model.UserListener
	h.Store.DB.Where("user_id = ?", p.ID).Order("sort_order ASC, port ASC").Find(&listeners)
	var nodes []model.Node
	h.Store.DB.Order("id ASC").Find(&nodes)
	var subs []model.Subscription
	h.Store.DB.Find(&subs)
	var groups []model.NodeGroup
	h.Store.DB.Order("sort_order ASC, id ASC").Find(&groups)
	var overrides []model.GroupNodeOverride
	h.Store.DB.Find(&overrides)

	res, err := compiler.Compile(compiler.CompileInput{
		User:       p,
		Listeners:     listeners,
		Nodes:         nodes,
		Subscriptions: subs,
		Groups:        groups,
		Overrides:     overrides,
		Target:        target,
	})
	return res, subs, err
}

func (h *Handler) PreviewUser(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的配置 ID"})
		return
	}
	var p model.User
	if err := h.Store.DB.First(&p, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "配置不存在"})
		return
	}
	target := strings.ToLower(strings.TrimSpace(c.DefaultQuery("target", "mihomo")))
	res, _, err := h.compileUser(p, target)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, res)
}

func detectTargetKernel(queryTarget, userAgent string) string {
	qt := strings.ToLower(strings.TrimSpace(queryTarget))
	if qt == "s" || qt == "singbox" || qt == "sing-box" || qt == "sb" {
		return "singbox"
	}
	if qt == "m" || qt == "mihomo" || qt == "clash" || qt == "meta" {
		return "mihomo"
	}
	if qt == "v" || qt == "v2ray" || qt == "sr" || qt == "shadowrocket" || qt == "uri" {
		return "v2ray"
	}
	ua := strings.ToLower(userAgent)
	for _, kw := range []string{"sing-box", "singbox", "sfa", "sfm", "sfi"} {
		if strings.Contains(ua, kw) {
			return "singbox"
		}
	}
	for _, kw := range []string{"shadowrocket", "v2rayn", "v2rayng", "v2ray", "streisand", "foxray", "nekobox", "nekoray"} {
		if strings.Contains(ua, kw) {
			return "v2ray"
		}
	}
	return "mihomo"
}

func (h *Handler) ServePublicSubscription(c *gin.Context) {
	shortID := strings.TrimSpace(c.Param("shortId"))
	pullPath := "/sub/" + shortID
	if c.Request != nil && c.Request.URL != nil {
		if reqURI := c.Request.URL.RequestURI(); reqURI != "" {
			pullPath = reqURI
		}
	}
	clientIP := middleware.ClientIP(c)

	var p model.User
	if err := h.Store.DB.Where("short_id = ? AND enabled = ?", shortID, true).First(&p).Error; err != nil {
		h.Store.AddSystemLog(model.SystemLog{
			Category: model.LogCategoryUserPull,
			Success:  false,
			Summary:  pullPath,
			Detail:   fmt.Sprintf("拉取地址 %s · 拉取IP %s · 无可用配置", pullPath, clientIP),
			Meta: map[string]any{
				"pull_url":  pullPath,
				"client_ip": clientIP,
				"reason":    "无可用配置",
			},
		})
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}

	queryTarget := c.Query("t")
	if queryTarget == "" {
		queryTarget = c.Query("target")
	}
	target := detectTargetKernel(queryTarget, c.GetHeader("User-Agent"))
	res, _, err := h.compileUser(p, target)
	if err != nil {
		h.Store.AddSystemLog(model.SystemLog{
			Category: model.LogCategoryUserPull,
			Success:  false,
			Summary:  pullPath,
			Detail:   fmt.Sprintf("拉取地址 %s · 拉取IP %s · 配置编译失败", pullPath, clientIP),
			Meta: map[string]any{
				"pull_url":  pullPath,
				"client_ip": clientIP,
				"user_name": p.Name,
				"reason":    "配置编译失败",
			},
		})
		c.JSON(http.StatusInternalServerError, gin.H{"error": "compile failed"})
		return
	}

	// Record pull log and prune oldest logs beyond 500 rows to prevent unbounded growth
	logEntry := model.PullLog{
		UserID:       p.ID,
		TargetFormat: target,
		ClientIP:     clientIP,
		UserAgent:    c.GetHeader("User-Agent"),
		NodeCount:    res.NodeCount,
	}
	_ = h.Store.DB.Create(&logEntry).Error
	h.prunePullLogs(500)
	h.Store.AddSystemLog(model.SystemLog{
		Category: model.LogCategoryUserPull,
		Success:  true,
		Summary:  pullPath,
		Detail:   fmt.Sprintf("拉取地址 %s · 拉取IP %s", pullPath, clientIP),
		Meta: map[string]any{
			"pull_url":      pullPath,
			"client_ip":     clientIP,
			"user_name":     p.Name,
			"target_format": target,
			"node_count":    res.NodeCount,
		},
	})

	ext := "yaml"
	contentType := "text/yaml; charset=utf-8"
	switch target {
	case "singbox":
		ext = "json"
		contentType = "application/json; charset=utf-8"
	case "v2ray":
		ext = "txt"
		contentType = "text/plain; charset=utf-8"
	}

	displayName := strings.TrimSpace(c.Param("name"))
	if displayName == "" {
		displayName = p.Name
	}
	safeName := url.PathEscape(displayName)
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s.%s\"; filename*=UTF-8''%s", p.ShortID, ext, safeName))
	c.Header("Profile-Update-Interval", "24")

	c.Data(http.StatusOK, contentType, []byte(res.Content))
}

func (h *Handler) prunePullLogs(keep int) {
	var total int64
	if err := h.Store.DB.Model(&model.PullLog{}).Count(&total).Error; err != nil || total <= int64(keep) {
		return
	}
	var cutoff model.PullLog
	if err := h.Store.DB.Order("id DESC").Offset(keep).Limit(1).First(&cutoff).Error; err == nil {
		_ = h.Store.DB.Where("id <= ?", cutoff.ID).Delete(&model.PullLog{}).Error
	}
}
