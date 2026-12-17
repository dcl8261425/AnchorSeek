// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/anchorseek/anchorseek/pkg/keyring"
	"github.com/anchorseek/anchorseek/pkg/protocol"
	"github.com/anchorseek/anchorseek/pkg/store"
)

func TestZeroTokenGreetingInterception(t *testing.T) {
	tmpDir := t.TempDir()
	st, err := store.OpenSQLite(filepath.Join(tmpDir, "test.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer st.Close()

	vault, err := keyring.OpenVault(tmpDir)
	if err != nil {
		t.Fatalf("open vault: %v", err)
	}

	coord := NewCoordinator(st, vault, filepath.Join(tmpDir, "plugins"))

	for _, q := range []string{"", "   ", "你好", "你好！", "Hello?", "hi", "在吗"} {
		start := time.Now()
		var gotEvents []SearchResultEvent
		err := coord.ExecuteSearch(context.Background(), SearchRequest{
			Query: q,
			Mode:  "PRO",
		}, func(evt SearchResultEvent) {
			gotEvents = append(gotEvents, evt)
		})
		elapsed := time.Since(start)
		if err != nil {
			t.Fatalf("greeting %q returned error: %v", q, err)
		}
		if len(gotEvents) != 1 || gotEvents[0].EventType != "portal_intercept" {
			t.Fatalf("greeting %q expected single portal_intercept event, got %+v", q, gotEvents)
		}
		if elapsed > 50*time.Millisecond {
			t.Fatalf("greeting interception took too long (%v), expected <50ms zero-network local return", elapsed)
		}
	}
}

func TestCoordinator_TopBarNewSearchNeverHijacksOldCluster_BranchLocksParent_AndEmptyNeverPersists(t *testing.T) {
	tmpDir := t.TempDir()
	st, err := store.OpenSQLite(filepath.Join(tmpDir, "cluster_boundary.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Seed an initial recipe cluster ("家常菜谱 -> 糖醋排骨")
	recipeNode, err := st.ApplySearchOutcome(
		"糖醋排骨怎么做", "黄金比例糖醋排骨",
		[]protocol.NDJSONBlock{{Block: protocol.BlockQuickVerdict, Title: "糖醋排骨", Summary: "1:2:3:4"}},
		&protocol.NDJSONBlock{Block: protocol.BlockMemoryDelta, DomainGroup: "家常菜谱", ClusterTitle: "糖醋排骨"},
		[]string{"千问"}, false,
	)
	if err != nil {
		t.Fatal(err)
	}
	recipeClusterID := recipeNode.ClusterID

	var modeFlag int32 // 0 = normal cross-domain search, 1 = troubleshooting branch, 2 = empty/broken response
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		cur := atomic.LoadInt32(&modeFlag)
		switch cur {
		case 0:
			// Simulate single-provider PRO 2-step: first call has enable_search=true (Stage-1), second call formats NDJSON
			_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"{\\\"block\\\":\\\"quick_verdict\\\",\\\"title\\\":\\\"建站对比\\\",\\\"summary\\\":\\\"CraftAStore 买断制 vs WordPress 开源\\\"}\\n{\\\"block\\\":\\\"memory_delta\\\",\\\"domain_group\\\":\\\"跨境独立站\\\",\\\"cluster_id\\\":\\\"\\\",\\\"cluster_title\\\":\\\"建站方案对比\\\"}\"}}],\"search_info\":{\"search_results\":[{\"title\":\"WordPress Official\",\"url\":\"https://wordpress.org\"}]}}\n\ndata: [DONE]\n\n"))
		case 1:
			// Model tries to drift cluster_id to "", but focused branch MUST lock it back to recipeClusterID!
			_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"{\\\"block\\\":\\\"quick_verdict\\\",\\\"title\\\":\\\"排障结论\\\",\\\"summary\\\":\\\"收汁发苦说明冰糖炒过头焦化了\\\"}\\n{\\\"block\\\":\\\"memory_delta\\\",\\\"domain_group\\\":\\\"家常菜谱\\\",\\\"cluster_id\\\":\\\"WRONG_CLUSTER_ID\\\",\\\"cluster_title\\\":\\\"乱填簇\\\"}\"}}]}\n\ndata: [DONE]\n\n"))
		case 2:
			// Simulate thinking budget exhausted -> empty content!
			_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"一直思考直到断流...\"}}]}\n\ndata: [DONE]\n\n"))
		}
	}))
	defer mockLLM.Close()

	vault, err := keyring.OpenVault(tmpDir)
	if err != nil {
		t.Fatal(err)
	}
	_ = vault.SaveAll([]protocol.ProviderConfig{
		{
			ProviderID:    "qwen",
			DisplayName:   "千问",
			OfficialURL:   mockLLM.URL + "/v1/chat/completions",
			ModelID:       "qwen4-max",
			APIKey:        "sk-test-key-123456789",
			HasNativeWeb:  true,
			Enabled:       true,
			IsAdjudicator: true,
		},
	})

	coord := NewCoordinator(st, vault, filepath.Join(tmpDir, "plugins"))

	// Case A: User searches new topic while ActiveClusterID still had recipeClusterID (without FocusedNodeID)
	var doneNode *protocol.NodeRecord
	err = coord.ExecuteSearch(context.Background(), SearchRequest{
		Query:           "WordPress独立站对比",
		Mode:            "PRO",
		ActiveClusterID: recipeClusterID, // residual cluster ID without FocusedNodeID!
		FocusedNodeID:   "",
	}, func(evt SearchResultEvent) {
		if evt.EventType == "done" {
			doneNode = evt.Node
		}
	})
	if err != nil || doneNode == nil {
		t.Fatalf("Case A search failed: err=%v node=%v", err, doneNode)
	}
	if doneNode.ClusterID == recipeClusterID {
		t.Fatalf("cross-topic search falsely hijacked into old recipe cluster (%s)!", recipeClusterID)
	}

	// Case B: User clicks troubleshooting branch on recipeNode -> MUST lock onto recipeClusterID as BRANCH!
	atomic.StoreInt32(&modeFlag, 1)
	var branchNode *protocol.NodeRecord
	err = coord.ExecuteSearch(context.Background(), SearchRequest{
		Query:           "为什么糖色发苦？",
		Mode:            "PRO",
		ActiveClusterID: recipeClusterID,
		FocusedNodeID:   recipeNode.ID,
	}, func(evt SearchResultEvent) {
		if evt.EventType == "done" {
			branchNode = evt.Node
		}
	})
	if err != nil || branchNode == nil {
		t.Fatalf("Case B branch search failed: err=%v", err)
	}
	if branchNode.ClusterID != recipeClusterID || branchNode.Role != protocol.RoleBranch || branchNode.ParentNodeID == nil || *branchNode.ParentNodeID != recipeNode.ID {
		t.Fatalf("branch node failed to lock onto parent cluster/node: %+v", branchNode)
	}

	// Case C: Empty / thinking-exhausted response MUST return error and write 0 blank nodes!
	atomic.StoreInt32(&modeFlag, 2)
	treeBefore, _ := st.ListDomainTree()
	err = coord.ExecuteSearch(context.Background(), SearchRequest{
		Query: "空白测试",
		Mode:  "PRO",
	}, func(evt SearchResultEvent) {})
	if err == nil {
		t.Fatalf("expected error when model exhausted thinking with zero content, got nil")
	}
	treeAfter, _ := st.ListDomainTree()
	countNodes := func(gs []store.DomainTreeGroup) int {
		n := 0
		for _, g := range gs {
			n += g.TotalNodes
		}
		return n
	}
	if countNodes(treeAfter) != countNodes(treeBefore) {
		t.Fatalf("blank white-screen node was persisted on failed search! before=%d after=%d", countNodes(treeBefore), countNodes(treeAfter))
	}
}

func TestZeroTokenDirectCreateIntentInterception(t *testing.T) {
	tmpDir := t.TempDir()
	st, err := store.OpenSQLite(filepath.Join(tmpDir, "direct_intent.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Note: 0 API keys configured in vault — 0-Token local intent creation must still succeed in <50ms!
	vault, err := keyring.OpenVault(tmpDir)
	if err != nil {
		t.Fatal(err)
	}
	coord := NewCoordinator(st, vault, filepath.Join(tmpDir, "plugins"))

	for _, cmd := range []string{"意图个人健康", "此为个人健康意图：个人健康问题", "新建意图 装修避坑"} {
		start := time.Now()
		var evts []SearchResultEvent
		if err := coord.ExecuteSearch(context.Background(), SearchRequest{
			Query: cmd,
			Mode:  "PRO",
		}, func(e SearchResultEvent) {
			evts = append(evts, e)
		}); err != nil {
			t.Fatalf("direct intent creation %q failed without API keys: %v", cmd, err)
		}
		if elapsed := time.Since(start); elapsed > 50*time.Millisecond {
			t.Fatalf("direct intent creation %q took %v, expected <50ms", cmd, elapsed)
		}
		if len(evts) != 1 || evts[0].EventType != "cluster_created" || evts[0].Cluster == nil {
			t.Fatalf("expected single cluster_created event for %q, got %+v", cmd, evts)
		}
	}

	// Verify 2 clean groups exist ("个人健康" and "装修避坑") and ZERO junk "检索证据不足" nodes were written!
	tree, err := st.ListDomainTree()
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 2 {
		t.Fatalf("expected 2 created empty groups, got %+v", tree)
	}
	for _, g := range tree {
		if g.TotalNodes != 0 {
			t.Fatalf("expected 0 dummy search nodes inside %q, got %d", g.DomainGroup, g.TotalNodes)
		}
	}
}
