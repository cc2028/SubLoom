package handler

import (
	"net/http"
	"strconv"
	"strings"

	"backend/internal/group"
	"backend/internal/model"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func (h *Handler) ListGroups(c *gin.Context) {
	var groups []model.NodeGroup
	if err := h.Store.DB.Order("sort_order ASC, id ASC").Find(&groups).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	var overrides []model.GroupNodeOverride
	h.Store.DB.Find(&overrides)
	var nodes []model.Node
	h.Store.DB.Where("enabled = ?", true).Find(&nodes)

	incMap := map[uint][]uint{}
	excMap := map[uint][]uint{}
	for _, ov := range overrides {
		if ov.Mode == "include" {
			incMap[ov.GroupID] = append(incMap[ov.GroupID], ov.NodeID)
		} else if ov.Mode == "exclude" {
			excMap[ov.GroupID] = append(excMap[ov.GroupID], ov.NodeID)
		}
	}

	for i := range groups {
		rules := groups[i].ParseMatchRules()
		nested := groups[i].ParseNestedGroupIDs()
		inc := incMap[groups[i].ID]
		exc := excMap[groups[i].ID]
		if inc == nil {
			inc = []uint{}
		}
		if exc == nil {
			exc = []uint{}
		}
		groups[i].MatchRules = rules
		groups[i].NestedGroupIDs = nested
		groups[i].IncludedNodeIDs = inc
		groups[i].ExcludedNodeIDs = exc
		matched, _ := group.MatchNodes(rules, inc, exc, nodes)
		groups[i].MatchedNodeCount = len(matched)
		mIDs := make([]uint, 0, len(matched))
		for _, mn := range matched {
			mIDs = append(mIDs, mn.ID)
		}
		groups[i].MatchedNodeIDs = mIDs
	}

	c.JSON(http.StatusOK, gin.H{"items": groups})
}

type groupPayload struct {
	Name            string                `json:"name" binding:"required"`
	Strategy        string                `json:"strategy"`
	RegionHint      string                `json:"region_hint"`
	MatchRules      model.GroupMatchRules `json:"match_rules"`
	NestedGroupIDs  []uint                `json:"nested_group_ids"`
	IncludedNodeIDs []uint                `json:"included_node_ids"`
	ExcludedNodeIDs []uint                `json:"excluded_node_ids"`
	TestURL         string                `json:"test_url"`
	TestInterval    int                   `json:"test_interval"`
	Tolerance       int                   `json:"tolerance"`
	LBStrategy      string                `json:"lb_strategy"`
	SortOrder       int                   `json:"sort_order"`
}

func normalizeGroupPayload(req *groupPayload) {
	req.Name = strings.TrimSpace(req.Name)
	switch req.Strategy {
	case "url-test", "select", "fallback", "load-balance":
	default:
		req.Strategy = "url-test"
	}
	if strings.TrimSpace(req.TestURL) == "" {
		req.TestURL = "https://www.gstatic.com/generate_204"
	}
	if req.TestInterval <= 0 {
		req.TestInterval = 300
	}
	if req.Tolerance <= 0 {
		req.Tolerance = 50
	}
	if req.LBStrategy == "" {
		req.LBStrategy = "consistent-hashing"
	}
	req.RegionHint = strings.ToUpper(strings.TrimSpace(req.RegionHint))
}

func (h *Handler) CreateGroup(c *gin.Context) {
	var req groupPayload
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请填写节点组名称"})
		return
	}
	normalizeGroupPayload(&req)
	if req.Name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "节点组名称不能为空"})
		return
	}

	// Validate regex early
	if _, err := group.MatchNodes(req.MatchRules, req.IncludedNodeIDs, req.ExcludedNodeIDs, nil); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	g := model.NodeGroup{
		Name:         req.Name,
		Strategy:     req.Strategy,
		RegionHint:   req.RegionHint,
		TestURL:      req.TestURL,
		TestInterval: req.TestInterval,
		Tolerance:    req.Tolerance,
		LBStrategy:   req.LBStrategy,
		SortOrder:    req.SortOrder,
	}
	g.SetMatchRules(req.MatchRules)
	g.SetNestedGroupIDs(req.NestedGroupIDs)

	err := h.Store.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&g).Error; err != nil {
			return err
		}
		return saveGroupOverrides(tx, g.ID, req.IncludedNodeIDs, req.ExcludedNodeIDs)
	})
	if err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": "创建失败，节点组名称可能重复: " + err.Error()})
		return
	}

	g.IncludedNodeIDs = nonNilUints(req.IncludedNodeIDs)
	g.ExcludedNodeIDs = nonNilUints(req.ExcludedNodeIDs)
	var nodes []model.Node
	h.Store.DB.Where("enabled = ?", true).Find(&nodes)
	matched, _ := group.MatchNodes(req.MatchRules, g.IncludedNodeIDs, g.ExcludedNodeIDs, nodes)
	g.MatchedNodeCount = len(matched)

	c.JSON(http.StatusCreated, gin.H{"item": g})
}

func (h *Handler) UpdateGroup(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的节点组 ID"})
		return
	}
	var g model.NodeGroup
	if err := h.Store.DB.First(&g, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "节点组不存在"})
		return
	}

	var req groupPayload
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请填写节点组名称"})
		return
	}
	normalizeGroupPayload(&req)
	if req.Name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "节点组名称不能为空"})
		return
	}

	// Validate regex
	if _, err := group.MatchNodes(req.MatchRules, req.IncludedNodeIDs, req.ExcludedNodeIDs, nil); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Cycle detection on nested groups
	var allGroups []model.NodeGroup
	h.Store.DB.Find(&allGroups)
	if err := group.DetectCycle(g.ID, req.NestedGroupIDs, allGroups); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	g.Name = req.Name
	g.Strategy = req.Strategy
	g.RegionHint = req.RegionHint
	g.TestURL = req.TestURL
	g.TestInterval = req.TestInterval
	g.Tolerance = req.Tolerance
	g.LBStrategy = req.LBStrategy
	g.SortOrder = req.SortOrder
	g.SetMatchRules(req.MatchRules)
	g.SetNestedGroupIDs(req.NestedGroupIDs)

	err = h.Store.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&g).Error; err != nil {
			return err
		}
		return saveGroupOverrides(tx, g.ID, req.IncludedNodeIDs, req.ExcludedNodeIDs)
	})
	if err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": "保存失败，名称可能冲突: " + err.Error()})
		return
	}

	g.IncludedNodeIDs = nonNilUints(req.IncludedNodeIDs)
	g.ExcludedNodeIDs = nonNilUints(req.ExcludedNodeIDs)
	var nodes []model.Node
	h.Store.DB.Where("enabled = ?", true).Find(&nodes)
	matched, _ := group.MatchNodes(req.MatchRules, g.IncludedNodeIDs, g.ExcludedNodeIDs, nodes)
	g.MatchedNodeCount = len(matched)

	c.JSON(http.StatusOK, gin.H{"item": g})
}

func (h *Handler) ReorderGroups(c *gin.Context) {
	h.handleReorder(c, &model.NodeGroup{}, "")
}

func (h *Handler) DeleteGroup(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的节点组 ID"})
		return
	}
	gid := uint(id)

	err = h.Store.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("group_id = ?", gid).Delete(&model.GroupNodeOverride{}).Error; err != nil {
			return err
		}
		// Remove references from other groups' nested_group_ids
		var others []model.NodeGroup
		if err := tx.Where("id != ?", gid).Find(&others).Error; err == nil {
			for _, og := range others {
				nested := og.ParseNestedGroupIDs()
				filtered := make([]uint, 0, len(nested))
				changed := false
				for _, nid := range nested {
					if nid == gid {
						changed = true
						continue
					}
					filtered = append(filtered, nid)
				}
				if changed {
					og.SetNestedGroupIDs(filtered)
					_ = tx.Model(&model.NodeGroup{}).Where("id = ?", og.ID).Update("nested_group_ids_json", og.NestedGroupIDsJSON).Error
				}
			}
		}
		return tx.Delete(&model.NodeGroup{}, gid).Error
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *Handler) PreviewGroupMatch(c *gin.Context) {
	var req struct {
		MatchRules      model.GroupMatchRules `json:"match_rules"`
		IncludedNodeIDs []uint                `json:"included_node_ids"`
		ExcludedNodeIDs []uint                `json:"excluded_node_ids"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求参数无效"})
		return
	}
	var nodes []model.Node
	h.Store.DB.Where("enabled = ?", true).Order("id ASC").Find(&nodes)
	matched, err := group.MatchNodes(req.MatchRules, req.IncludedNodeIDs, req.ExcludedNodeIDs, nodes)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	subNames := h.Store.SubscriptionNameMap()
	subPrefixes := h.Store.SubscriptionPrefixMap()
	for i := range matched {
		matched[i].Hydrate(subNames, subPrefixes)
	}
	c.JSON(http.StatusOK, gin.H{
		"count": len(matched),
		"nodes": matched,
	})
}

func (h *Handler) AutoGenerateRegionGroups(c *gin.Context) {
	var nodes []model.Node
	h.Store.DB.Where("enabled = ?", true).Find(&nodes)
	var existing []model.NodeGroup
	h.Store.DB.Find(&existing)

	candidates := group.BuildAutoRegionGroups(nodes, existing)
	created := make([]model.NodeGroup, 0, len(candidates))
	for _, cand := range candidates {
		if err := h.Store.DB.Create(&cand).Error; err == nil {
			cand.IncludedNodeIDs = []uint{}
			cand.ExcludedNodeIDs = []uint{}
			matched, _ := group.MatchNodes(cand.MatchRules, nil, nil, nodes)
			cand.MatchedNodeCount = len(matched)
			created = append(created, cand)
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"created": len(created),
		"items":   created,
	})
}

func saveGroupOverrides(tx *gorm.DB, groupID uint, incIDs, excIDs []uint) error {
	if err := tx.Where("group_id = ?", groupID).Delete(&model.GroupNodeOverride{}).Error; err != nil {
		return err
	}
	seen := map[uint]bool{}
	// Exclude takes priority if a node appears in both lists
	for _, nid := range excIDs {
		if seen[nid] {
			continue
		}
		seen[nid] = true
		if err := tx.Create(&model.GroupNodeOverride{GroupID: groupID, NodeID: nid, Mode: "exclude"}).Error; err != nil {
			return err
		}
	}
	for _, nid := range incIDs {
		if seen[nid] {
			continue
		}
		seen[nid] = true
		if err := tx.Create(&model.GroupNodeOverride{GroupID: groupID, NodeID: nid, Mode: "include"}).Error; err != nil {
			return err
		}
	}
	return nil
}

func nonNilUints(s []uint) []uint {
	if s == nil {
		return []uint{}
	}
	return s
}
