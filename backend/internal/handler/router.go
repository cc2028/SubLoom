package handler

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"backend/internal/config"
	"backend/internal/middleware"
	"backend/internal/model"
	"backend/internal/prober"
	"backend/internal/region"
	"backend/internal/repository"
	"backend/internal/scheduler"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

// Handler holds shared dependencies for HTTP routes.
type Handler struct {
	Store     *repository.Store
	Scheduler *scheduler.Scheduler
	Prober    *prober.Prober
}

func New(store *repository.Store, sched *scheduler.Scheduler, prb *prober.Prober) *Handler {
	return &Handler{
		Store:     store,
		Scheduler: sched,
		Prober:    prb,
	}
}

func (h *Handler) RegisterRoutes(r *gin.Engine) {
	// Public subscription fetch endpoint with IP rate limiter (60 req/min)
	rl := middleware.NewRateLimiter(60, time.Minute)
	r.GET("/sub/:shortId", rl.Middleware(), h.ServePublicSubscription)
	r.GET("/sub/:shortId/:name", rl.Middleware(), h.ServePublicSubscription)

	// Health check
	r.GET("/api/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok", "version": config.Version})
	})

	// Public auth routes
	auth := r.Group("/api/auth")
	{
		auth.GET("/status", h.AuthStatus)
		auth.POST("/login", h.AuthLogin)
		auth.POST("/logout", h.AuthLogout)
	}

	// Protected API routes
	api := r.Group("/api")
	api.Use(middleware.RequireAuth(func() string { return h.Store.Cfg.JWTSecret }))
	{
		api.GET("/dashboard", h.GetDashboard)
		api.GET("/logs", h.ListLogs)
		api.GET("/regions", h.GetRegions)

		// Subscriptions
		api.GET("/subscriptions", h.ListSubscriptions)
		api.POST("/subscriptions", h.CreateSubscription)
		api.PUT("/subscriptions/:id", h.UpdateSubscription)
		api.DELETE("/subscriptions/:id", h.DeleteSubscription)
		api.POST("/subscriptions/:id/sync", h.SyncSubscription)
		api.POST("/subscriptions/sync-all", h.SyncAllSubscriptions)

		// Nodes
		api.GET("/nodes", h.ListNodes)
		api.POST("/nodes", h.CreateNode)
		api.PUT("/nodes/reorder", h.ReorderNodes)
		api.POST("/nodes/parse", h.ParseNodeURI)
		api.POST("/nodes/import", h.ImportNodes)
		api.PUT("/nodes/:id", h.UpdateNode)
		api.DELETE("/nodes/:id", h.DeleteNode)
		api.POST("/nodes/batch", h.BatchNodes)
		api.GET("/nodes/probe/status", h.ProbeStatus)
		api.POST("/nodes/probe", h.StartProbe)
		api.GET("/nodes/probe/stream", h.StreamProbe)
		api.POST("/prober/mihomo/download", h.DownloadMihomo)

		// Groups
		api.GET("/groups", h.ListGroups)
		api.POST("/groups", h.CreateGroup)
		api.PUT("/groups/reorder", h.ReorderGroups)
		api.PUT("/groups/:id", h.UpdateGroup)
		api.DELETE("/groups/:id", h.DeleteGroup)
		api.POST("/groups/preview-match", h.PreviewGroupMatch)
		api.POST("/groups/auto-regions", h.AutoGenerateRegionGroups)

		// Users & Listeners
		api.GET("/users", h.ListUsers)
		api.POST("/users", h.CreateUser)
		api.PUT("/users/reorder", h.ReorderUsers)
		api.GET("/users/:id", h.GetUser)
		api.PUT("/users/:id", h.UpdateUser)
		api.DELETE("/users/:id", h.DeleteUser)
		api.POST("/users/:id/reset-short-id", h.ResetUserShortID)
		api.POST("/users/:id/listeners", h.CreateListener)
		api.PUT("/users/:id/listeners/reorder", h.ReorderListeners)
		api.PUT("/users/:id/listeners/:listenerId", h.UpdateListener)
		api.DELETE("/users/:id/listeners/:listenerId", h.DeleteListener)
		api.POST("/users/:id/listeners/batch", h.BatchCreateListeners)
		api.PUT("/users/:id/groups/reorder", h.ReorderUserGroups)
		api.PUT("/users/:id/groups/:groupId/nickname", h.UpdateUserGroupNickname)
		api.PUT("/users/:id/nodes/:nodeId/nickname", h.UpdateUserNodeNickname)
		api.GET("/users/:id/preview", h.PreviewUser)

		// Settings & Backup
		api.GET("/settings", h.GetSettings)
		api.PUT("/settings", h.UpdateSettings)
		api.GET("/backup/export", h.ExportBackup)
		api.POST("/backup/import", h.ImportBackup)
	}
}

// --- Auth Handlers ---

func (h *Handler) AuthStatus(c *gin.Context) {
	authenticated := false
	if tok, err := c.Cookie(middleware.AuthCookieName); err == nil {
		authenticated = middleware.ValidateToken(tok, h.Store.Cfg.JWTSecret)
	}
	if !authenticated {
		auth := c.GetHeader("Authorization")
		if strings.HasPrefix(auth, "Bearer ") {
			authenticated = middleware.ValidateToken(strings.TrimSpace(strings.TrimPrefix(auth, "Bearer ")), h.Store.Cfg.JWTSecret)
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"initialized":   true,
		"authenticated": authenticated,
		"version":       config.Version,
	})
}

func (h *Handler) AuthLogin(c *gin.Context) {
	var req struct {
		Password string `json:"password" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请输入密码"})
		return
	}
	hash, err := h.Store.GetSetting(repository.SettingAdminPasswordHash)
	if err != nil || bcrypt.CompareHashAndPassword([]byte(hash), []byte(req.Password)) != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "密码错误"})
		return
	}

	tok, err := middleware.GenerateToken(h.Store.Cfg.JWTSecret)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "生成登录凭证失败"})
		return
	}
	setAuthCookie(c, tok)
	c.JSON(http.StatusOK, gin.H{"ok": true, "token": tok})
}

func (h *Handler) AuthLogout(c *gin.Context) {
	c.SetCookie(middleware.AuthCookieName, "", -1, "/", "", false, true)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func setAuthCookie(c *gin.Context, tok string) {
	secure := c.Request.TLS != nil || strings.EqualFold(c.GetHeader("X-Forwarded-Proto"), "https")
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(middleware.AuthCookieName, tok, 7*24*3600, "/", "", secure, true)
}

// --- Dashboard & Regions ---

func (h *Handler) GetRegions(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"regions": region.Catalog()})
}

func (h *Handler) GetDashboard(c *gin.Context) {
	var totalNodes, enabledNodes, activeSubs, totalSubs, totalGroups, activeUsers, totalUsers, totalListeners int64
	h.Store.DB.Model(&model.Node{}).Count(&totalNodes)
	h.Store.DB.Model(&model.Node{}).Where("enabled = ?", true).Count(&enabledNodes)
	h.Store.DB.Model(&model.Subscription{}).Count(&totalSubs)
	h.Store.DB.Model(&model.Subscription{}).Where("enabled = ?", true).Count(&activeSubs)
	h.Store.DB.Model(&model.NodeGroup{}).Count(&totalGroups)
	h.Store.DB.Model(&model.User{}).Count(&totalUsers)
	h.Store.DB.Model(&model.User{}).Where("enabled = ?", true).Count(&activeUsers)
	h.Store.DB.Model(&model.UserListener{}).Where("enabled = ?", true).Count(&totalListeners)

	// Region distribution
	var allNodes []model.Node
	h.Store.DB.Select("auto_region", "region_override", "enabled").Find(&allNodes)
	regCounts := map[string]int{}
	for _, n := range allNodes {
		if !n.Enabled {
			continue
		}
		code := n.Region()
		if code == "" {
			code = "OTHER"
		}
		regCounts[code]++
	}
	type regionDistItem struct {
		Code   string `json:"code"`
		Flag   string `json:"flag"`
		NameZH string `json:"name_zh"`
		Count  int    `json:"count"`
	}
	dist := make([]regionDistItem, 0, len(regCounts))
	for code, cnt := range regCounts {
		info, ok := region.Lookup(code)
		if !ok {
			info = region.Info{Code: code, Flag: "🌐", NameZH: code}
		}
		dist = append(dist, regionDistItem{
			Code:   info.Code,
			Flag:   info.Flag,
			NameZH: info.NameZH,
			Count:  cnt,
		})
	}
	sort.Slice(dist, func(i, j int) bool {
		if dist[i].Count != dist[j].Count {
			return dist[i].Count > dist[j].Count
		}
		return dist[i].Code < dist[j].Code
	})

	// Recent 20 pull logs
	var logs []model.PullLog
	h.Store.DB.Order("created_at DESC").Limit(20).Find(&logs)
	var users []model.User
	h.Store.DB.Select("id", "name", "short_id").Find(&users)
	pMap := map[uint]model.User{}
	for _, p := range users {
		pMap[p.ID] = p
	}
	for i := range logs {
		if p, ok := pMap[logs[i].UserID]; ok {
			logs[i].UserName = p.Name
			logs[i].ShortID = p.ShortID
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"stats": gin.H{
			"total_nodes":      totalNodes,
			"enabled_nodes":    enabledNodes,
			"total_subs":       totalSubs,
			"active_subs":      activeSubs,
			"total_groups":     totalGroups,
			"total_users":   totalUsers,
			"active_users":  activeUsers,
			"active_listeners": totalListeners,
		},
		"region_distribution": dist,
		"recent_pull_logs":    logs,
		"recent_logs":         h.Store.ListSystemLogs("", 50),
		"prober_status":       h.Prober.Status(),
	})
}

func (h *Handler) ListLogs(c *gin.Context) {
	category := strings.TrimSpace(c.Query("category"))
	page := 1
	if raw := strings.TrimSpace(c.Query("page")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			page = n
		}
	}
	pageSize := 50
	rawSize := strings.TrimSpace(c.Query("page_size"))
	if rawSize == "" {
		rawSize = strings.TrimSpace(c.Query("limit"))
	}
	if rawSize != "" {
		if n, err := strconv.Atoi(rawSize); err == nil && n > 0 {
			pageSize = n
		}
	}
	if pageSize > 200 {
		pageSize = 200
	}

	items, total := h.Store.ListSystemLogsPage(category, page, pageSize)
	totalPages := 0
	if total > 0 {
		totalPages = int((total + int64(pageSize) - 1) / int64(pageSize))
	}
	c.JSON(http.StatusOK, gin.H{
		"items":       items,
		"total":       total,
		"page":        page,
		"page_size":   pageSize,
		"total_pages": totalPages,
	})
}

func (h *Handler) handleReorder(c *gin.Context, modelPtr any, extraWhere string) {
	var req struct {
		IDs []uint `json:"ids" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.IDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请提供有效的排序 ID 列表"})
		return
	}
	err := h.Store.DB.Transaction(func(tx *gorm.DB) error {
		for idx, id := range req.IDs {
			q := tx.Model(modelPtr).Where("id = ?", id)
			if extraWhere != "" {
				q = q.Where(extraWhere)
			}
			if err := q.Update("sort_order", idx).Error; err != nil {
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
