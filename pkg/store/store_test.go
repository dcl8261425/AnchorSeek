//go:build !android

// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anchorseek/anchorseek/pkg/protocol"
)

func TestStore_ImportedPackNeverPollutesOwnerProfileAndSanitizesExport(t *testing.T) {
	st, err := OpenSQLite(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	_, err = st.ApplySearchOutcome(
		"我私人的 Go 协程池选型问题", "golang goroutine pool ants vs pond",
		[]protocol.NDJSONBlock{
			{Block: protocol.BlockAnchorBanner, RawQuery: "我私人的 Go 协程池选型问题"},
			{Block: protocol.BlockQuickVerdict, Title: "核心定论", Summary: "ants 适合高并发复用"},
		},
		&protocol.NDJSONBlock{
			Block:        protocol.BlockMemoryDelta,
			DomainGroup:  "Go工程",
			ClusterTitle: "协程池选型",
			ProfilePatch: &protocol.ProfilePatch{SkillOrDomain: "Go后端", DepthHint: "源码级", Confidence: 90},
		},
		[]string{"Gemini"}, false,
	)
	if err != nil {
		t.Fatal(err)
	}

	profBefore, _ := st.GetProfileState()
	if len(profBefore.CoreSlots) != 1 || profBefore.CoreSlots[0].Domain != "Go后端" {
		t.Fatalf("expected Go后端 profile slot, got %+v", profBefore)
	}

	extPack := protocol.AnchorPack{
		Schema:       protocol.PackSchema,
		PackID:       "01JEXTPETFOOD0000000000001",
		DomainGroup:  "宠物用品",
		ClusterTitle: "狗粮配方对比",
		Nodes: []protocol.AnchorPackNode{
			{
				NodeID:       "01JEXTNODE01",
				ChapterTitle: "无谷狗粮对比",
				Blocks:       []protocol.NDJSONBlock{{Block: protocol.BlockQuickVerdict, Summary: "蛋白质>32%"}},
			},
		},
	}
	importedCluster, err := st.ImportShareableAnchorPack(extPack)
	if err != nil {
		t.Fatal(err)
	}
	if importedCluster.Origin != protocol.OriginImported {
		t.Fatalf("expected imported origin tag, got %s", importedCluster.Origin)
	}

	profAfter, _ := st.GetProfileState()
	if len(profAfter.CoreSlots) != 1 || profAfter.Version != profBefore.Version {
		t.Fatalf("external imported pack polluted owner profile! before=%+v after=%+v", profBefore, profAfter)
	}

	tree, _ := st.ListDomainTree()
	var goClusterID string
	for _, g := range tree {
		if g.DomainGroup == "Go工程" {
			goClusterID = g.Clusters[0].Cluster.ID
		}
	}
	exported, err := st.ExportShareableAnchorPack(goClusterID)
	if err != nil {
		t.Fatal(err)
	}
	for _, nd := range exported.Nodes {
		for _, blk := range nd.Blocks {
			if blk.RawQuery != "" {
				t.Fatalf("privacy leak: RawQuery was not stripped during public AnchorPack export!")
			}
		}
	}
}

func TestStore_MergeEntityDigestsURLAndWordBoundaryLookup(t *testing.T) {
	st, err := OpenSQLite(filepath.Join(t.TempDir(), "urls.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	merged := mergeEntityDigests(
		[]protocol.EntityDigest{{Name: "CraftAStore (30天前锚点)", Memo: "买断制", URL: "https://craftastore.com?utm_source=ad"}},
		[]protocol.EntityDigest{{Name: "CraftAStore", Memo: "0%抽成", URL: ""}, {Name: "Go", URL: "https://go.dev"}, {Name: "Git", URL: "https://git-scm.com"}},
	)
	if len(merged) != 3 || merged[0].URL != "https://craftastore.com" {
		t.Fatalf("mergeEntityDigests dropped or failed to clean URL: %+v", merged)
	}

	_, err = st.ApplySearchOutcome(
		"建站对比", "CraftAStore vs Shopify",
		[]protocol.NDJSONBlock{
			{
				Block: protocol.BlockComparisonMatrix,
				Cols:  []string{"方案", "官网", "费用"},
				Rows: []protocol.MatrixRow{
					{Entity: "CraftAStore (30天前锚点)", URL: "https://craftastore.com", Cells: map[string]protocol.MatrixCell{"费用": {Val: "买断"}}},
					{Entity: "Go", URL: "https://go.dev", Cells: map[string]protocol.MatrixCell{"费用": {Val: "开源"}}},
					{Entity: "Git", URL: "https://git-scm.com", Cells: map[string]protocol.MatrixCell{"费用": {Val: "开源"}}},
				},
			},
		},
		&protocol.NDJSONBlock{
			Block:        protocol.BlockMemoryDelta,
			DomainGroup:  "跨境独立站",
			ClusterTitle: "建站方案与迁站对比",
		},
		[]string{"千问"}, false,
	)
	if err != nil {
		t.Fatal(err)
	}

	urls1 := st.LookupKnownEntityURLs("craftastore和wordpress的对比呢")
	if urls1["craftastore"] != "https://craftastore.com" {
		t.Fatalf("expected craftastore URL recalled, got %+v", urls1)
	}

	urls2 := st.LookupKnownEntityURLs("Google 和 GitHub 怎么选")
	if len(urls2) != 0 {
		t.Fatalf("short ASCII word-boundary guard failed! falsely matched: %+v", urls2)
	}
}

func TestStore_MergeClustersLosslessEntitiesSortOrderAndSync(t *testing.T) {
	st, err := OpenSQLite(filepath.Join(t.TempDir(), "merge1.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Cluster A: 美股上市公司财报 (NVIDIA without URL initially)
	n1, err := st.ApplySearchOutcome(
		"英伟达最新2年的财报", "NVIDIA FY2025 FY2026 10-K",
		[]protocol.NDJSONBlock{{Block: protocol.BlockQuickVerdict, Summary: "FY2026营收$215.9B"}},
		&protocol.NDJSONBlock{
			Block:        protocol.BlockMemoryDelta,
			DomainGroup:  "美股上市公司财报",
			ClusterTitle: "英伟达财报",
			Title: "英伟达 FY2025 vs FY2026",
			Entities:     []protocol.EntityDigest{{Name: "NVIDIA", Memo: "FY26 $215.9B", URL: ""}},
			PainPoints:   []string{"财年比自然年提前11个月"},
		},
		[]string{"千问"}, false,
	)
	if err != nil {
		t.Fatal(err)
	}

	// Cluster B: 美股与港股上市公司投资对比 (NVIDIA with official URL + Tencent)
	n2, err := st.ApplySearchOutcome(
		"腾讯和英伟达投资对比", "Tencent vs NVIDIA valuation",
		[]protocol.NDJSONBlock{{Block: protocol.BlockQuickVerdict, Summary: "商业模式差异显著"}},
		&protocol.NDJSONBlock{
			Block:        protocol.BlockMemoryDelta,
			DomainGroup:  "美股与港股上市公司投资对比",
			ClusterTitle: "腾讯 vs 英伟达",
			Title: "腾讯控股 vs 英伟达关键指标",
			Entities: []protocol.EntityDigest{
				{Name: "NVIDIA", Memo: "算力卖铲人", URL: "https://investor.nvidia.com?utm_source=test"},
				{Name: "腾讯控股", Memo: "社交现金牛", URL: "https://www.tencent.com/zh-cn/investors.html"},
			},
			PainPoints: []string{"ADR 场外流动性差异"},
		},
		[]string{"千问"}, false,
	)
	if err != nil {
		t.Fatal(err)
	}

	// Merge Cluster B into Cluster A + Rename Cluster A to 港美股科技股投研
	if err := st.MergeClusters(n2.ClusterID, n1.ClusterID); err != nil {
		t.Fatalf("MergeClusters failed: %v", err)
	}
	if err := st.RenameCluster(n1.ClusterID, "港美股科技股投研", "财报与跨市场对比"); err != nil {
		t.Fatalf("RenameCluster failed: %v", err)
	}

	cw, err := st.GetCluster(n1.ClusterID)
	if err != nil {
		t.Fatal(err)
	}
	if cw.Cluster.DomainGroup != "港美股科技股投研" || cw.Cluster.Title != "财报与跨市场对比" {
		t.Fatalf("unexpected renamed cluster metadata: %+v", cw.Cluster)
	}
	if len(cw.Nodes) != 2 || cw.Nodes[0].SortOrder >= cw.Nodes[1].SortOrder {
		t.Fatalf("expected 2 ordered nodes with non-colliding ascending sort_order, got %+v", cw.Nodes)
	}
	if len(cw.Cluster.Entities) != 2 {
		t.Fatalf("expected 2 deduplicated entities (NVIDIA + 腾讯控股), got %+v", cw.Cluster.Entities)
	}
	if cw.Cluster.Entities[0].URL != "https://investor.nvidia.com" {
		t.Fatalf("expected NVIDIA official URL backfilled & sanitized from merged source cluster, got %+v", cw.Cluster.Entities[0])
	}
	if len(cw.Cluster.PainPoints) != 2 {
		t.Fatalf("expected 2 merged pain points, got %+v", cw.Cluster.PainPoints)
	}

	// Verify LAN Sync propagates merged cluster + tombstoned source cluster cleanly to peer DB
	peer, err := OpenSQLite(filepath.Join(t.TempDir(), "peer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()

	payload, err := st.ExportSyncPayload("dev1", "WinDesktop", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := peer.MergeSyncPayload(payload); err != nil {
		t.Fatal(err)
	}
	peerTree, err := peer.ListDomainTree()
	if err != nil {
		t.Fatal(err)
	}
	if len(peerTree) != 1 || peerTree[0].DomainGroup != "港美股科技股投研" || peerTree[0].TotalNodes != 2 {
		t.Fatalf("expected peer tree to converge to 1 merged group with 2 nodes, got %+v", peerTree)
	}
}

func TestStore_MoveSplitCascadeBranchesAndEmptyClusterAutoTombstone(t *testing.T) {
	st, err := OpenSQLite(filepath.Join(t.TempDir(), "move_split.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Create Cluster 1 with CHAPTER + child BRANCH + 2nd CHAPTER (Malenia)
	ch1, err := st.ApplySearchOutcome(
		"白面具支线", "艾尔登法环 白面具梵雷",
		[]protocol.NDJSONBlock{{Block: protocol.BlockQuickVerdict, Summary: "蔷薇教堂领血指"}},
		&protocol.NDJSONBlock{
			Block:        protocol.BlockMemoryDelta,
			DomainGroup:  "艾尔登法环",
			ClusterTitle: "白面具支线",
			Title: "白面具支线流程",
		},
		[]string{"千问"}, false,
	)
	if err != nil {
		t.Fatal(err)
	}

	parentID := ch1.ID
	br1, err := st.ApplySearchOutcome(
		"为什么白面具不见了", "蔷薇教堂 白面具 消失",
		[]protocol.NDJSONBlock{{Block: protocol.BlockQuickVerdict, Summary: "先见双指"}},
		&protocol.NDJSONBlock{
			Block:            protocol.BlockMemoryDelta,
			ClusterID: ch1.ClusterID,
			ParentNodeID:     &parentID,
			NodeRole:         protocol.RoleBranch,
			Title:     "排障：白面具NPC不见了",
		},
		[]string{"千问"}, false,
	)
	if err != nil {
		t.Fatal(err)
	}

	chMalenia, err := st.ApplySearchOutcome(
		"如何攻略女武神玛莲妮亚", "Malenia Blade of Miquella",
		[]protocol.NDJSONBlock{{Block: protocol.BlockQuickVerdict, Summary: "水鸟乱舞与二阶段躲花"}},
		&protocol.NDJSONBlock{
			Block:            protocol.BlockMemoryDelta,
			ClusterID: ch1.ClusterID,
			Title:     "玛莲妮亚主流打法流派",
		},
		[]string{"千问"}, false,
	)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Split Malenia into a sibling cluster under the same "艾尔登法环" L1 group
	maleniaCluster, err := st.SplitNodeToNewCluster(chMalenia.ID, "艾尔登法环", "女武神玛莲妮亚")
	if err != nil {
		t.Fatalf("SplitNodeToNewCluster failed: %v", err)
	}

	// 2. Move ch1 (which has child BRANCH br1!) into maleniaCluster -> must cascade br1 AND auto-tombstone drained source cluster!
	if err := st.MoveNodeToCluster(ch1.ID, maleniaCluster.ID); err != nil {
		t.Fatalf("MoveNodeToCluster failed: %v", err)
	}

	if _, err := st.GetCluster(ch1.ClusterID); err == nil {
		t.Fatalf("expected drained 0-node source cluster %s to be auto-tombstoned!", ch1.ClusterID)
	}

	mergedCW, err := st.GetCluster(maleniaCluster.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(mergedCW.Nodes) != 3 {
		t.Fatalf("expected all 3 nodes (including cascaded child BRANCH %s) in target cluster, got %d", br1.ID, len(mergedCW.Nodes))
	}

	// 3. Batch rename L1 domain group
	if err := st.RenameDomainGroup("艾尔登法环", "魂系攻略库"); err != nil {
		t.Fatal(err)
	}

	// 4. Delete both chapters -> deleting ch1 must cascade-delete br1; deleting last chapter must auto-tombstone cluster!
	if err := st.SoftDeleteNode(ch1.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.SoftDeleteNode(chMalenia.ID); err != nil {
		t.Fatal(err)
	}
	treeAfterDelete, err := st.ListDomainTree()
	if err != nil {
		t.Fatal(err)
	}
	if len(treeAfterDelete) != 0 {
		t.Fatalf("expected 0 active groups after last node deleted, got %+v", treeAfterDelete)
	}
}

func TestStore_TrustedHubsAndNonDestructiveIncrementalSyncPreservingLocalBranchesAndCheckedSteps(t *testing.T) {
	st, err := OpenSQLite(filepath.Join(t.TempDir(), "hub_sync.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// 1. Verify TrustedHub CRUD
	hubRec := protocol.TrustedHubRecord{
		HubID:       "tech-research-hub",
		IndexURL:    "https://raw.githubusercontent.com/demo/minifig-hub/main/index.json",
		HubTitle:    "跨市场科技投研与排障实证库",
		Maintainer:  "OpenResearch",
		Description: "一手财报口径与游戏排障清单",
		CachedIndex: protocol.HubIndex{
			Schema:      protocol.HubSchema,
			HubID:       "tech-research-hub",
			HubTitle:    "跨市场科技投研与排障实证库",
			UpdatedAtMS: 1797500000000,
			Packs: []protocol.HubPackEntry{
				{
					PackID:       "01JHUBSYNCELDEN0000000001",
					DomainGroup:  "艾尔登法环",
					ClusterTitle: "白面具支线",
					NodeCount:    1,
					UpdatedAtMS:  1797500000000,
					PackURL:      "./packs/varre.anchor.json",
				},
			},
		},
	}
	if err := st.UpsertTrustedHub(hubRec); err != nil {
		t.Fatalf("UpsertTrustedHub failed: %v", err)
	}
	hubs, err := st.ListTrustedHubs()
	if err != nil || len(hubs) != 1 || hubs[0].HubTitle != "跨市场科技投研与排障实证库" {
		t.Fatalf("unexpected ListTrustedHubs: err=%v hubs=%+v", err, hubs)
	}

	profBefore, _ := st.GetProfileState()

	// 2. Initial pull of Pack v1 (1 imported chapter)
	packV1 := protocol.AnchorPack{
		Schema:         protocol.PackSchema,
		PackID:         "01JHUBSYNCELDEN0000000001",
		ExportedAtMS:   1797500000000,
		DomainGroup:    "艾尔登法环",
		ClusterTitle:   "白面具支线",
		VerifiedModels: []string{"千问"},
		Nodes: []protocol.AnchorPackNode{
			{
				NodeID:       "REMOTE_CH_01",
				SortOrder:    10,
				Role:         protocol.RoleChapter,
				ChapterTitle: "白面具主流程 v1",
				Blocks: []protocol.NDJSONBlock{
					{Block: protocol.BlockQuickVerdict, Title: "核心定论", Summary: "v1 旧版五步拿梵雷花束"},
				},
			},
		},
	}
	c1, res1, err := st.SyncImportedAnchorPack(packV1, 1797500000000)
	if err != nil {
		t.Fatalf("initial SyncImportedAnchorPack failed: %v", err)
	}
	if res1.IsIncremental || res1.AddedNodes != 1 {
		t.Fatalf("expected fresh pull with 1 added node, got %+v", res1)
	}

	cw1, err := st.GetCluster(c1.ID)
	if err != nil || len(cw1.Nodes) != 1 {
		t.Fatalf("expected 1 node in imported cluster, got err=%v cw=%+v", err, cw1)
	}
	localCh1ID := cw1.Nodes[0].ID

	// 3. User checks off steps [1, 2] on the imported chapter AND asks a local troubleshooting BRANCH under it!
	if err := st.UpdateStepCheckState(localCh1ID, []int{1, 2}); err != nil {
		t.Fatal(err)
	}
	localBranch, err := st.ApplySearchOutcome(
		"为什么我在蔷薇教堂看不到白面具？",
		"艾尔登法环 蔷薇教堂 白面具 没出现",
		[]protocol.NDJSONBlock{{Block: protocol.BlockQuickVerdict, Title: "排障结论", Summary: "需先回圆桌厅堂见双指"}},
		&protocol.NDJSONBlock{
			Block:        protocol.BlockMemoryDelta,
			ClusterID:    c1.ID,
			ParentNodeID: &localCh1ID,
			NodeRole:     protocol.RoleBranch,
		},
		[]string{"千问", "混元"},
		false,
	)
	if err != nil {
		t.Fatalf("adding local troubleshooting branch failed: %v", err)
	}

	// 4. Remote GitHub Hub maintainer publishes Pack v2:
	//    - Updates REMOTE_CH_01 summary & title to v2
	//    - Appends brand-new REMOTE_CH_02 ("DLC 幽影之地白面具联动防具")
	packV2 := protocol.AnchorPack{
		Schema:         protocol.PackSchema,
		PackID:         "01JHUBSYNCELDEN0000000001",
		ExportedAtMS:   1797600000000,
		DomainGroup:    "艾尔登法环",
		ClusterTitle:   "白面具支线",
		VerifiedModels: []string{"千问", "混元"},
		Nodes: []protocol.AnchorPackNode{
			{
				NodeID:       "REMOTE_CH_01",
				SortOrder:    10,
				Role:         protocol.RoleChapter,
				ChapterTitle: "白面具主流程 v2（已补充离线兽爪路线）",
				Blocks: []protocol.NDJSONBlock{
					{Block: protocol.BlockQuickVerdict, Title: "核心定论", Summary: "v2 新版离线蠕血废墟路线"},
				},
			},
			{
				NodeID:       "REMOTE_CH_02",
				SortOrder:    20,
				Role:         protocol.RoleChapter,
				ChapterTitle: "名刀月隐与白面具出血流配装补充",
				Blocks: []protocol.NDJSONBlock{
					{
						Block: protocol.BlockComparisonMatrix,
						Cols:  []string{"护符", "官网"},
						Rows: []protocol.MatrixRow{
							{Entity: "鲜血君王的欢愉", URL: "https://eldenring.wiki.fextralife.com/Lord+of+Blood's+Exultation?utm_source=hub", Cells: map[string]protocol.MatrixCell{}},
						},
					},
				},
			},
		},
	}

	profMid, _ := st.GetProfileState()
	c2, res2, err := st.SyncImportedAnchorPack(packV2, 1797600000000)
	if err != nil {
		t.Fatalf("incremental SyncImportedAnchorPack v2 failed: %v", err)
	}
	if c2.ID != c1.ID || !res2.IsIncremental || res2.UpdatedNodes != 1 || res2.AddedNodes != 1 || res2.PreservedLocal != 1 || res2.PreservedCheckmarks != 2 {
		t.Fatalf("unexpected incremental sync summary: cluster=%s (want %s), res=%+v", c2.ID, c1.ID, res2)
	}

	// Verify owner ProfileState was NOT mutated by SyncImportedAnchorPack
	profAfter, _ := st.GetProfileState()
	if profAfter.Version != profMid.Version || len(profAfter.CoreSlots) != len(profBefore.CoreSlots) {
		t.Fatalf("SyncImportedAnchorPack polluted owner profile! mid=%+v after=%+v", profMid, profAfter)
	}

	// Verify all 3 nodes exist: updated Ch1 (with same local ID & checked steps [1,2]!), preserved local troubleshooting branch (still pointing to localCh1ID!), and newly added Ch2!
	cw2, err := st.GetCluster(c1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(cw2.Nodes) != 3 {
		t.Fatalf("expected 3 nodes (1 updated imported + 1 preserved local branch + 1 added imported), got %d: %+v", len(cw2.Nodes), cw2.Nodes)
	}

	foundUpdatedCh1 := false
	foundLocalBranch := false
	foundAddedCh2 := false
	for _, n := range cw2.Nodes {
		switch n.ID {
		case localCh1ID:
			foundUpdatedCh1 = true
			if n.ChapterTitle != "白面具主流程 v2（已补充离线兽爪路线）" {
				t.Fatalf("Ch1 title was not updated in place: %s", n.ChapterTitle)
			}
			if len(n.CheckedSteps) != 2 || n.CheckedSteps[0] != 1 || n.CheckedSteps[1] != 2 {
				t.Fatalf("user checked steps [1, 2] were wiped during incremental sync! got %+v", n.CheckedSteps)
			}
		case localBranch.ID:
			foundLocalBranch = true
			if n.Origin != protocol.OriginLocal || n.ParentNodeID == nil || *n.ParentNodeID != localCh1ID {
				t.Fatalf("local troubleshooting branch lost origin or parent attachment: %+v", n)
			}
		default:
			if n.SourceNodeID == "REMOTE_CH_02" && n.Origin == protocol.OriginImported {
				foundAddedCh2 = true
			}
		}
	}
	if !foundUpdatedCh1 || !foundLocalBranch || !foundAddedCh2 {
		t.Fatalf("incremental sync node verification failed: ch1=%v branch=%v ch2=%v", foundUpdatedCh1, foundLocalBranch, foundAddedCh2)
	}

	// Verify ListImportedPackStates reports up-to-date state + 1 local branch
	states, err := st.ListImportedPackStates()
	if err != nil {
		t.Fatal(err)
	}
	stEntry, ok := states["01JHUBSYNCELDEN0000000001"]
	if !ok || stEntry.ImportedNodeCount != 2 || stEntry.LocalBranchCount != 1 || stEntry.ImportedUpdatedAtMS < 1797600000000 {
		t.Fatalf("unexpected ListImportedPackStates entry: %+v", stEntry)
	}

	// Unsubscribing hub deletes hub entry without deleting archived local cluster
	if err := st.DeleteTrustedHub("tech-research-hub"); err != nil {
		t.Fatal(err)
	}
	hubsAfterDel, _ := st.ListTrustedHubs()
	if len(hubsAfterDel) != 0 {
		t.Fatalf("expected 0 hubs after DeleteTrustedHub, got %d", len(hubsAfterDel))
	}
	if _, err := st.GetCluster(c1.ID); err != nil {
		t.Fatalf("unsubscribing hub must never delete already-archived local clusters: %v", err)
	}
}


func TestStore_PersonalHealthIntentNeverHijackedIntoPaintingOrSideHustle_AndFlatMatrixRowsParse(t *testing.T) {
	st, err := OpenSQLite(filepath.Join(t.TempDir(), "health_boundary.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// 1. Seed existing clusters: 微缩模型涂装技法 + 个人增收与兼职防诈
	paintNode, err := st.ApplySearchOutcome(
		"nmm的涂装技法", "Non-Metallic Metal miniature painting",
		[]protocol.NDJSONBlock{{Block: protocol.BlockQuickVerdict, Summary: "高对比度哑光丙烯模拟金属反射"}},
		&protocol.NDJSONBlock{
			Block:        protocol.BlockMemoryDelta,
			DomainGroup:  "微缩模型涂装技法",
			ClusterTitle: "NMM 专用颜料套装横向对比",
			Entities:     []protocol.EntityDigest{{Name: "Vallejo NMM", Memo: "€25.95"}},
		},
		[]string{"千问"}, false,
	)
	if err != nil {
		t.Fatal(err)
	}

	hustleNode, err := st.ApplySearchOutcome(
		"如何快速赚钱", "合法快回款渠道",
		[]protocol.NDJSONBlock{{Block: protocol.BlockQuickVerdict, Summary: "闲鱼0.6%手续费与正规零元众包"}},
		&protocol.NDJSONBlock{
			Block:        protocol.BlockMemoryDelta,
			DomainGroup:  "个人增收与兼职防诈",
			ClusterTitle: "合法快回款渠道横向对比",
		},
		[]string{"千问", "混元"}, false,
	)
	if err != nil {
		t.Fatal(err)
	}

	// Verify BuildContextEnvelope for a fresh top-bar search does NOT leak unrelated cluster_ids!
	env, err := st.BuildContextEnvelope(protocol.ModePro, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(env.LongTermAnchors) != 0 {
		t.Fatalf("expected 0 pre-dumped unrelated LongTermAnchors on fresh query, got %+v", env.LongTermAnchors)
	}

	// 2. User searches "喉咙有异物感" while LLM mistakenly copies paintNode.ClusterID AND emits generic matrix title "权威信源对咽异感症管理共识对比"
	healthNode1, err := st.ApplySearchOutcome(
		"喉咙有异物感", "喉咙有异物感 咽异感症 globus pharyngeus",
		[]protocol.NDJSONBlock{
			{Block: protocol.BlockQuickVerdict, Summary: "多为良性功能性症状（咽异感症/梅核气），空咽明显、进食减轻"},
			{Block: protocol.BlockComparisonMatrix, Title: "权威信源对咽异感症管理共识对比", Cols: []string{"来源", "一线干预"}},
			{Block: protocol.BlockStepPlaybook, Title: "喉咙有异物感临床处置四步安全路径"},
		},
		&protocol.NDJSONBlock{
			Block:        protocol.BlockMemoryDelta,
			DomainGroup:  "微缩模型涂装技法", // Even if LLM hallucinated wrong domain AND wrong cluster_id!
			ClusterID:    paintNode.ClusterID,
			ClusterTitle: "咽异感症（喉咙异物感）",
		},
		[]string{"千问"}, false,
	)
	if err != nil {
		t.Fatal(err)
	}
	if healthNode1.ClusterID == paintNode.ClusterID || healthNode1.ClusterID == hustleNode.ClusterID {
		t.Fatalf("health query was hijacked into unrelated cluster! got clusterID=%s", healthNode1.ClusterID)
	}
	healthCluster1, err := st.GetCluster(healthNode1.ClusterID)
	if err != nil {
		t.Fatal(err)
	}
	if healthCluster1.Cluster.DomainGroup != "个人健康" {
		t.Fatalf("expected DomainGroup='个人健康', got %q", healthCluster1.Cluster.DomainGroup)
	}
	if healthNode1.ChapterTitle == "权威信源对咽异感症管理共识对比" {
		t.Fatalf("generic matrix title polluted sidebar ChapterTitle: %q", healthNode1.ChapterTitle)
	}

	// 3. Follow-up query "吃咽喉糖或者吃饭时异物感明显减少" -> FTS recalls ONLY 个人健康, AND flat MatrixRow JSON unmarshals cleanly!
	tokens2 := ExtractMeaningfulSearchTokens("吃咽喉糖或者吃饭时异物感明显减少")
	recalled, err := st.SearchAnchorsFTS(tokens2, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(recalled) != 1 || recalled[0].ID != healthNode1.ClusterID {
		t.Fatalf("expected SearchAnchorsFTS to recall ONLY 个人健康 cluster (%s), got %+v", healthNode1.ClusterID, recalled)
	}

	// Even if LLM mistakenly passed hustleNode.ClusterID ("个人增收与兼职防诈" sharing prefix "个人"), guard rejects it and matches 个人健康 · 咽异感症!
	scanner := protocol.NewBraceDepthScanner()
	flatBlocks := scanner.Feed(`{"block":"quick_verdict","summary":"进食或含糖刺激唾液分泌与规律吞咽属于咽异感症典型特征"}
{"block":"comparison_matrix","title":"权威循证来源对比","cols":["来源","类型","核心结论摘要"],"rows":[{"来源":"PMC6056082 (Frontline Gastroenterology)","类型":"临床综述","核心结论摘要":"进食不加重反减轻可排除机械性梗阻"}]}
`)
	flatBlocks = append(flatBlocks, scanner.Finalize()...)
	if len(flatBlocks) != 2 || flatBlocks[1].Rows[0].Cells["核心结论摘要"].Val == "" {
		t.Fatalf("flat MatrixRow failed to unmarshal non-nested column cells: %+v", flatBlocks)
	}

	healthNode2, err := st.ApplySearchOutcome(
		"吃咽喉糖或者吃饭时异物感明显减少", "咽异感症 进食减轻 唾液分泌机制",
		flatBlocks,
		&protocol.NDJSONBlock{
			Block:        protocol.BlockMemoryDelta,
			DomainGroup:  "医疗健康", // Synonym normalized to "个人健康"
			ClusterID:    hustleNode.ClusterID, // Wrong cluster_id sharing prefix "个人"!
			ClusterTitle: "咽异感症（喉咙异物感）",
			ChapterTitle: "进食与含糖缓解异物感的生理机制",
		},
		[]string{"千问", "混元"}, false,
	)
	if err != nil {
		t.Fatal(err)
	}
	if healthNode2.ClusterID != healthNode1.ClusterID {
		t.Fatalf("expected follow-up symptom query to attach to 个人健康 cluster %s, got %s", healthNode1.ClusterID, healthNode2.ClusterID)
	}
	if healthNode2.ChapterTitle != "进食与含糖缓解异物感的生理机制" {
		t.Fatalf("expected clean ChapterTitle, got %q", healthNode2.ChapterTitle)
	}

	// 4. Explicit user steering prefix "此为个人健康意图：个人健康问题"
	dom, cleanQ := ParseExplicitIntentPrefix("此为个人健康意图：个人健康问题")
	if dom != "个人健康" || cleanQ != "个人健康问题" {
		t.Fatalf("ParseExplicitIntentPrefix failed: dom=%q cleanQ=%q", dom, cleanQ)
	}
}

func TestStore_ZeroTokenCreateEmptyCluster_CommandParser_AndEmptyClusterAdoption(t *testing.T) {
	// 1. Verify ParseDirectCreateIntentCommand positive folder-creation inputs
	posCases := []struct {
		in        string
		wantGroup string
		wantTitle string
	}{
		{"意图个人健康", "个人健康", "个人健康"},
		{"意图 个人健康", "个人健康", "个人健康"},
		{"意图：个人健康", "个人健康", "个人健康"},
		{"新建意图 个人健康", "个人健康", "个人健康"},
		{"创建分类 港美股投研/财报对比", "港美股投研", "财报对比"},
		{"此为个人健康意图", "个人健康", "个人健康"},
		{"此为个人健康意图：个人健康问题", "个人健康", "个人健康"},
		{"个人健康意图", "个人健康", "个人健康"},
		{"【个人健康】", "个人健康", "个人健康"},
	}
	for _, tc := range posCases {
		dom, title, ok := ParseDirectCreateIntentCommand(tc.in)
		if !ok || dom != tc.wantGroup || title != tc.wantTitle {
			t.Fatalf("ParseDirectCreateIntentCommand(%q) = (%q, %q, %v), want (%q, %q, true)",
				tc.in, dom, title, ok, tc.wantGroup, tc.wantTitle)
		}
	}

	// 2. Verify ParseDirectCreateIntentCommand NEVER intercepts real questions or technical NLP queries
	negCases := []string{
		"此为个人健康意图：喉咙有异物感",
		"【个人健康】吃咽喉糖异物感减少",
		"个人健康问题",
		"意图识别算法有哪些",
		"意图分类模型对比",
		"搜索意图",
		"用户意图",
		"喉咙有异物感怎么办？",
	}
	for _, nq := range negCases {
		if dom, title, ok := ParseDirectCreateIntentCommand(nq); ok {
			t.Fatalf("ParseDirectCreateIntentCommand(%q) falsely intercepted real query as (%q, %q)", nq, dom, title)
		}
	}

	// 3. Verify CreateEmptyCluster + MoveNodeToCluster + Empty-cluster adoption on subsequent search
	st, err := OpenSQLite(filepath.Join(t.TempDir(), "empty_cluster.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	emptyHealth, err := st.CreateEmptyCluster("个人健康", "")
	if err != nil {
		t.Fatalf("CreateEmptyCluster failed: %v", err)
	}
	if emptyHealth.DomainGroup != "个人健康" || emptyHealth.Title != "个人健康" {
		t.Fatalf("unexpected empty cluster: %+v", emptyHealth)
	}

	// Idempotent call returns exact same cluster ID without spawning duplicates
	again, err := st.CreateEmptyCluster("医疗健康", "")
	if err != nil || again.ID != emptyHealth.ID {
		t.Fatalf("expected idempotent match on alias 医疗健康 -> %s, got err=%v again=%+v", emptyHealth.ID, err, again)
	}

	tree1, err := st.ListDomainTree()
	if err != nil || len(tree1) != 1 || tree1[0].TotalNodes != 0 || len(tree1[0].Clusters) != 1 {
		t.Fatalf("expected 1 empty domain group with 0 nodes in tree, got err=%v tree=%+v", err, tree1)
	}

	// Subsequent search in "个人健康" adopts the 0-node empty placeholder cluster rather than leaving an orphaned (0) subhead!
	adoptedNode, err := st.ApplySearchOutcome(
		"喉咙有异物感",
		"喉咙异物感 咽异感症 红旗征",
		[]protocol.NDJSONBlock{{Block: protocol.BlockQuickVerdict, Summary: "多为良性咽异感症"}},
		&protocol.NDJSONBlock{
			Block:        protocol.BlockMemoryDelta,
			DomainGroup:  "个人健康",
			ClusterTitle: "咽异感症临床排查",
			ChapterTitle: "喉咙有异物感红旗征排查",
		},
		[]string{"千问"},
		false,
	)
	if err != nil {
		t.Fatal(err)
	}
	if adoptedNode.ClusterID != emptyHealth.ID {
		t.Fatalf("expected ApplySearchOutcome to adopt 0-node empty cluster %s, got %s", emptyHealth.ID, adoptedNode.ClusterID)
	}
	cw, err := st.GetCluster(emptyHealth.ID)
	if err != nil || cw.Cluster.Title != "咽异感症临床排查" || len(cw.Nodes) != 1 {
		t.Fatalf("expected adopted cluster title updated with 1 node, got err=%v cw=%+v", err, cw)
	}
}

func TestStore_RenameNode_AndGFMMarkdownExport(t *testing.T) {
	st, err := OpenSQLite(filepath.Join(t.TempDir(), "rename_md.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	node, err := st.ApplySearchOutcome(
		"吃咽喉糖或者吃饭时异物感明显减少",
		"咽异感症 进食减轻 唾液机制",
		[]protocol.NDJSONBlock{
			{
				Block:   protocol.BlockQuickVerdict,
				Title:   "咽异感症核心定论",
				Summary: "进食减轻属于典型功能性咽异感症特征。",
				Facts:   []protocol.FactItem{{Key: "关键鉴别", Val: "空咽加重 | 进食减轻"}},
			},
			{
				Block: protocol.BlockComparisonMatrix,
				Title: "护理方案对比",
				Cols:  []string{"方案", "官网", "核心说明"},
				Rows: []protocol.MatrixRow{
					{
						Entity: "温盐水漱口",
						URL:    "https://www.mayoclinic.org/sore-throat",
						Cells: map[string]protocol.MatrixCell{
							"方案":   {Val: "温盐水漱口"},
							"核心说明": {Val: "250ml温水 | 半茶匙盐"},
						},
					},
				},
			},
			{
				Block: protocol.BlockStepPlaybook,
				Title: "自我观察步骤",
				Steps: []protocol.PlaybookStep{
					{No: 1, Name: "记录发作时间", Action: "连续3天记录进食前后变化", Params: []string{"3天观察期"}},
					{No: 2, Name: "排查红旗征", Action: "出现真性吞咽困难立即就医"},
				},
				Pitfalls: []protocol.PitfallFAQ{
					{Level: "FATAL", Question: "盲目服用抗生素", Answer: "非细菌感染服用抗生素无效"},
				},
			},
			{
				Block: protocol.BlockSources,
				Items: []protocol.SourceItem{
					{ID: "s1", Title: "Mayo Clinic", Domain: "mayoclinic.org", URL: "https://www.mayoclinic.org/sore-throat"},
				},
			},
		},
		&protocol.NDJSONBlock{
			Block:        protocol.BlockMemoryDelta,
			DomainGroup:  "个人健康",
			ClusterTitle: "咽喉不适观察",
			ChapterTitle: "权威循证来源对比",
		},
		[]string{"千问", "混元"},
		false,
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := st.UpdateStepCheckState(node.ID, []int{1}); err != nil {
		t.Fatal(err)
	}

	// 1. Rename single node independently
	if err := st.RenameNode(node.ID, "第二天：含咽喉糖与进食时异物感明显缓解"); err != nil {
		t.Fatalf("RenameNode failed: %v", err)
	}
	updatedNode, err := st.GetNode(node.ID)
	if err != nil || updatedNode.ChapterTitle != "第二天：含咽喉糖与进食时异物感明显缓解" {
		t.Fatalf("expected renamed chapter title, got err=%v node=%+v", err, updatedNode)
	}

	// 2. Verify single-node & full-cluster GFM Markdown formatting (escaped pipe, [x]/[ ] checkboxes, pitfalls, sources)
	cw, err := st.GetCluster(node.ClusterID)
	if err != nil {
		t.Fatal(err)
	}
	nodeMD := FormatNodeMarkdown(cw.Cluster.DomainGroup, cw.Cluster.Title, *updatedNode, true)
	for _, mustHave := range []string{
		"# 第二天：含咽喉糖与进食时异物感明显缓解",
		"250ml温水 \\| 半茶匙盐",
		"[mayoclinic.org](https://www.mayoclinic.org/sore-throat)",
		"- [x] **1. 记录发作时间**",
		"- [ ] **2. 排查红旗征**",
		"- **[必避大坑] 盲目服用抗生素**",
	} {
		if !strings.Contains(nodeMD, mustHave) {
			t.Fatalf("FormatNodeMarkdown missing %q in:\n%s", mustHave, nodeMD)
		}
	}

	clusterMD := FormatClusterMarkdown(*cw)
	if !strings.Contains(clusterMD, "# 个人健康 · 咽喉不适观察") || !strings.Contains(clusterMD, "## 目录与时间脉络") {
		t.Fatalf("FormatClusterMarkdown missing cluster header or timeline:\n%s", clusterMD)
	}
}

func TestListDomainTree_EmptyClusterNeverSerializesNullNodesInJSON(t *testing.T) {
	st, err := OpenSQLite(filepath.Join(t.TempDir(), "json_non_null.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Seed 1 populated cluster + 1 brand-new empty cluster (simulating "+新建" on an existing DB)
	_, err = st.ApplySearchOutcome(
		"喉咙有异物感",
		"咽异感症 红旗征",
		[]protocol.NDJSONBlock{{Block: protocol.BlockQuickVerdict, Summary: "良性功能性症状"}},
		&protocol.NDJSONBlock{Block: protocol.BlockMemoryDelta, DomainGroup: "个人健康", ClusterTitle: "咽喉观察"},
		[]string{"千问"},
		false,
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateEmptyCluster("Nomad Sculpt", ""); err != nil {
		t.Fatal(err)
	}

	tree, err := st.ListDomainTree()
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 2 {
		t.Fatalf("expected 2 domain groups preserved intact, got %d", len(tree))
	}

	rawJSON, err := json.Marshal(tree)
	if err != nil {
		t.Fatal(err)
	}
	jsonStr := string(rawJSON)
	if strings.Contains(jsonStr, `"nodes":null`) || strings.Contains(jsonStr, `"clusters":null`) {
		t.Fatalf("FATAL regression: ListDomainTree serialized nil slice as JSON null, breaking frontend renderSidebarTree: %s", jsonStr)
	}
}
