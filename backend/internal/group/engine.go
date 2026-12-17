package group

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"backend/internal/model"
	"backend/internal/region"
)

// MatchNodes evaluates a group's dynamic match rules plus manual include/exclude overrides
// against the given candidate nodes (typically enabled nodes).
func MatchNodes(
	rules model.GroupMatchRules,
	includedIDs []uint,
	excludedIDs []uint,
	nodes []model.Node,
) ([]model.Node, error) {
	var incRe, excRe *regexp.Regexp
	var err error
	if strings.TrimSpace(rules.IncludeRegex) != "" {
		incRe, err = regexp.Compile("(?i)" + rules.IncludeRegex)
		if err != nil {
			return nil, fmt.Errorf("include_regex 无效: %w", err)
		}
	}
	if strings.TrimSpace(rules.ExcludeRegex) != "" {
		excRe, err = regexp.Compile("(?i)" + rules.ExcludeRegex)
		if err != nil {
			return nil, fmt.Errorf("exclude_regex 无效: %w", err)
		}
	}

	incSet := make(map[uint]bool, len(includedIDs))
	for _, id := range includedIDs {
		incSet[id] = true
	}
	excSet := make(map[uint]bool, len(excludedIDs))
	for _, id := range excludedIDs {
		excSet[id] = true
	}

	regionSet := make(map[string]bool, len(rules.Regions))
	for _, r := range rules.Regions {
		if code := strings.ToUpper(strings.TrimSpace(r)); code != "" {
			regionSet[code] = true
		}
	}
	protoSet := make(map[string]bool, len(rules.Protocols))
	for _, p := range rules.Protocols {
		if lp := strings.ToLower(strings.TrimSpace(p)); lp != "" {
			protoSet[lp] = true
		}
	}
	subSet := make(map[uint]bool, len(rules.SubscriptionIDs))
	for _, sid := range rules.SubscriptionIDs {
		subSet[sid] = true
	}

	hasDynamic := rules.HasAnyDynamicCriteria()
	var matched []model.Node

	for _, n := range nodes {
		if !n.Enabled {
			continue
		}
		// Manual exclude always wins
		if excSet[n.ID] {
			continue
		}
		// Manual pin always includes
		if incSet[n.ID] {
			matched = append(matched, n)
			continue
		}
		if !hasDynamic {
			continue
		}

		if len(regionSet) > 0 && !regionSet[strings.ToUpper(n.Region())] {
			continue
		}
		if len(protoSet) > 0 && !protoSet[strings.ToLower(n.Protocol)] {
			continue
		}

		// Source filter: if SubscriptionIDs or IncludeManual is specified
		if len(subSet) > 0 || rules.IncludeManual != nil {
			if n.SubscriptionID == nil {
				if rules.IncludeManual != nil && !*rules.IncludeManual {
					continue
				}
				if rules.IncludeManual == nil && len(subSet) > 0 {
					continue
				}
			} else {
				if len(subSet) > 0 && !subSet[*n.SubscriptionID] {
					continue
				}
				if len(subSet) == 0 && rules.IncludeManual != nil && *rules.IncludeManual {
					// IncludeManual=true with no subscription_ids -> manual only
					continue
				}
			}
		}

		if incRe != nil && !incRe.MatchString(n.Name) {
			continue
		}
		if excRe != nil && excRe.MatchString(n.Name) {
			continue
		}

		matched = append(matched, n)
	}
	return matched, nil
}

// DetectCycle checks whether setting groupID's nested children to candidateNested
// would introduce a cycle in the group graph.
func DetectCycle(groupID uint, candidateNested []uint, allGroups []model.NodeGroup) error {
	adj := make(map[uint][]uint, len(allGroups)+1)
	for _, g := range allGroups {
		adj[g.ID] = g.ParseNestedGroupIDs()
	}
	adj[groupID] = candidateNested

	// Direct self-loop check
	for _, cid := range candidateNested {
		if cid == groupID && groupID != 0 {
			return fmt.Errorf("不能将节点组嵌套到自身")
		}
	}

	// DFS from candidateNested to see if we can reach groupID, or any cycle in reachable subgraph
	const (
		unvisited = 0
		visiting  = 1
		visited   = 2
	)
	state := make(map[uint]int)
	var dfs func(u uint) bool
	dfs = func(u uint) bool {
		state[u] = visiting
		for _, v := range adj[u] {
			if state[v] == visiting {
				return true
			}
			if state[v] == unvisited && dfs(v) {
				return true
			}
		}
		state[u] = visited
		return false
	}

	if dfs(groupID) {
		return fmt.Errorf("检测到节点组循环嵌套，请调整子组引用")
	}
	return nil
}

// BuildAutoRegionGroups builds candidate region-based url-test groups for regions present in nodes
// that do not yet have a group with that RegionHint or name.
func BuildAutoRegionGroups(nodes []model.Node, existing []model.NodeGroup) []model.NodeGroup {
	existingByHint := map[string]bool{}
	existingByName := map[string]bool{}
	maxOrder := 0
	for _, g := range existing {
		if g.RegionHint != "" {
			existingByHint[strings.ToUpper(g.RegionHint)] = true
		}
		existingByName[g.Name] = true
		if g.SortOrder > maxOrder {
			maxOrder = g.SortOrder
		}
	}

	regionCounts := map[string]int{}
	for _, n := range nodes {
		if !n.Enabled {
			continue
		}
		code := strings.ToUpper(n.Region())
		if code == "" || code == "OTHER" {
			continue
		}
		regionCounts[code]++
	}

	// Sort by node count desc, then region code asc
	codes := make([]string, 0, len(regionCounts))
	for c := range regionCounts {
		codes = append(codes, c)
	}
	sort.Slice(codes, func(i, j int) bool {
		if regionCounts[codes[i]] != regionCounts[codes[j]] {
			return regionCounts[codes[i]] > regionCounts[codes[j]]
		}
		return codes[i] < codes[j]
	})

	var created []model.NodeGroup
	for _, code := range codes {
		if existingByHint[code] {
			continue
		}
		info, ok := region.Lookup(code)
		if !ok {
			continue
		}
		name := fmt.Sprintf("%s %s-自动", info.Flag, info.NameZH)
		if existingByName[name] {
			continue
		}
		maxOrder++
		g := model.NodeGroup{
			Name:         name,
			Strategy:     "url-test",
			RegionHint:   code,
			TestURL:      "https://www.gstatic.com/generate_204",
			TestInterval: 300,
			Tolerance:    50,
			LBStrategy:   "consistent-hashing",
			SortOrder:    maxOrder,
		}
		g.SetMatchRules(model.GroupMatchRules{Regions: []string{code}})
		g.SetNestedGroupIDs([]uint{})
		created = append(created, g)
	}
	return created
}
