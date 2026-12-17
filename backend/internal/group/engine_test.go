package group

import (
	"testing"

	"backend/internal/model"
)

func TestMatchNodesRulesAndOverrides(t *testing.T) {
	sub1 := uint(1)
	sub2 := uint(2)
	nodes := []model.Node{
		{ID: 1, Name: "🇭🇰 HK-01 IPLC", Protocol: "vless", AutoRegion: "HK", SubscriptionID: &sub1, Enabled: true},
		{ID: 2, Name: "🇭🇰 HK-02 过期", Protocol: "vmess", AutoRegion: "HK", SubscriptionID: &sub1, Enabled: true},
		{ID: 3, Name: "🇯🇵 JP-01", Protocol: "trojan", AutoRegion: "JP", SubscriptionID: &sub2, Enabled: true},
		{ID: 4, Name: "自建-新加坡", Protocol: "vless", AutoRegion: "SG", SubscriptionID: nil, Enabled: true},
		{ID: 5, Name: "🇭🇰 HK-Disabled", Protocol: "vless", AutoRegion: "HK", SubscriptionID: &sub1, Enabled: false},
	}

	// Region HK + ExcludeRegex "过期", plus manually pin node 4 and exclude node 1
	matched, err := MatchNodes(
		model.GroupMatchRules{
			Regions:      []string{"HK"},
			ExcludeRegex: "过期",
		},
		[]uint{4},
		[]uint{1},
		nodes,
	)
	if err != nil {
		t.Fatalf("MatchNodes error: %v", err)
	}
	// Node 1 excluded, Node 2 excluded by regex, Node 5 disabled, Node 4 pinned -> only Node 4
	if len(matched) != 1 || matched[0].ID != 4 {
		t.Fatalf("expected only pinned node 4, got %+v", matched)
	}

	// Empty rules with no overrides -> 0 dynamic matches
	emptyMatch, err := MatchNodes(model.GroupMatchRules{}, nil, nil, nodes)
	if err != nil || len(emptyMatch) != 0 {
		t.Fatalf("expected 0 matches for empty rules, got %d (err=%v)", len(emptyMatch), err)
	}

	// MatchAll -> all 4 enabled nodes
	allMatch, err := MatchNodes(model.GroupMatchRules{MatchAll: true}, nil, nil, nodes)
	if err != nil || len(allMatch) != 4 {
		t.Fatalf("expected 4 enabled nodes for MatchAll, got %d", len(allMatch))
	}

	// IncludeManual=false -> exclude manual node 4, keep enabled subscription nodes 1, 2, 3
	noManual := false
	subOnly, err := MatchNodes(model.GroupMatchRules{IncludeManual: &noManual}, nil, nil, nodes)
	if err != nil || len(subOnly) != 3 {
		t.Fatalf("expected 3 subscription-only nodes for IncludeManual=false, got %d (err=%v)", len(subOnly), err)
	}
}

func TestDetectCycle(t *testing.T) {
	g1 := model.NodeGroup{ID: 1, Name: "G1"}
	g1.SetNestedGroupIDs([]uint{2})
	g2 := model.NodeGroup{ID: 2, Name: "G2"}
	g2.SetNestedGroupIDs([]uint{3})
	g3 := model.NodeGroup{ID: 3, Name: "G3"}
	g3.SetNestedGroupIDs([]uint{})

	all := []model.NodeGroup{g1, g2, g3}

	// Self-loop should fail
	if err := DetectCycle(1, []uint{1}, all); err == nil {
		t.Fatal("expected error for self-loop")
	}
	// 3 -> 1 introduces 1->2->3->1 cycle
	if err := DetectCycle(3, []uint{1}, all); err == nil {
		t.Fatal("expected error for 3-node cycle")
	}
	// Valid DAG: g4 -> g1
	if err := DetectCycle(4, []uint{1}, all); err != nil {
		t.Fatalf("expected valid DAG, got error: %v", err)
	}
}

func TestBuildAutoRegionGroups(t *testing.T) {
	nodes := []model.Node{
		{ID: 1, AutoRegion: "HK", Enabled: true},
		{ID: 2, AutoRegion: "HK", Enabled: true},
		{ID: 3, AutoRegion: "JP", Enabled: true},
		{ID: 4, AutoRegion: "OTHER", Enabled: true},
	}
	existing := []model.NodeGroup{
		{ID: 1, Name: "🇭🇰 香港-自动", RegionHint: "HK", SortOrder: 1},
	}
	created := BuildAutoRegionGroups(nodes, existing)
	if len(created) != 1 || created[0].RegionHint != "JP" {
		t.Fatalf("expected only JP auto group, got %+v", created)
	}
}
