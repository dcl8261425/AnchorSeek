//go:build !android

// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/anchorseek/anchorseek/pkg/protocol"
	"github.com/anchorseek/anchorseek/pkg/sanitize"
	"github.com/anchorseek/anchorseek/pkg/ulid"
	_ "modernc.org/sqlite"
)

type SQLiteStore struct {
	db *sql.DB
	mu sync.Mutex
}

const nodeSelectCols = "id, cluster_id, parent_node_id, sort_order, role, raw_query, refined_query, chapter_title, step_note, blocks_json, verified_models_json, checked_steps_json, origin, source_node_id, created_at_ms, updated_at_ms, deleted_at_ms"

func OpenSQLite(dbPath string) (*SQLiteStore, error) {
	dsn := dbPath + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(ON)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)
	s := &SQLiteStore{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *SQLiteStore) Close() error {
	return s.db.Close()
}

func (s *SQLiteStore) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS clusters (
	id TEXT PRIMARY KEY,
	domain_group TEXT NOT NULL,
	title TEXT NOT NULL,
	entities_json TEXT NOT NULL DEFAULT '[]',
	pains_json TEXT NOT NULL DEFAULT '[]',
	origin TEXT NOT NULL DEFAULT 'local',
	source_pack_id TEXT NOT NULL DEFAULT '',
	created_at_ms INTEGER NOT NULL,
	updated_at_ms INTEGER NOT NULL,
	deleted_at_ms INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_clusters_active ON clusters(deleted_at_ms, updated_at_ms DESC);

CREATE TABLE IF NOT EXISTS search_nodes (
	id TEXT PRIMARY KEY,
	cluster_id TEXT NOT NULL,
	parent_node_id TEXT NOT NULL DEFAULT '',
	sort_order INTEGER NOT NULL DEFAULT 10,
	role TEXT NOT NULL DEFAULT 'CHAPTER',
	raw_query TEXT NOT NULL,
	refined_query TEXT NOT NULL,
	chapter_title TEXT NOT NULL,
	step_note TEXT NOT NULL DEFAULT '',
	blocks_json TEXT NOT NULL DEFAULT '[]',
	verified_models_json TEXT NOT NULL DEFAULT '[]',
	checked_steps_json TEXT NOT NULL DEFAULT '[]',
	origin TEXT NOT NULL DEFAULT 'local',
	source_node_id TEXT NOT NULL DEFAULT '',
	created_at_ms INTEGER NOT NULL,
	updated_at_ms INTEGER NOT NULL,
	deleted_at_ms INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_nodes_cluster ON search_nodes(cluster_id, deleted_at_ms, sort_order ASC, created_at_ms ASC);

CREATE TABLE IF NOT EXISTS trusted_hubs (
	hub_id TEXT PRIMARY KEY,
	index_url TEXT NOT NULL UNIQUE,
	hub_title TEXT NOT NULL,
	maintainer TEXT NOT NULL DEFAULT '',
	description TEXT NOT NULL DEFAULT '',
	home_url TEXT NOT NULL DEFAULT '',
	cached_index_json TEXT NOT NULL DEFAULT '{}',
	last_synced_ms INTEGER NOT NULL,
	added_at_ms INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS profile_state (
	singleton_id INTEGER PRIMARY KEY CHECK (singleton_id = 1),
	version INTEGER NOT NULL,
	state_json TEXT NOT NULL,
	updated_at_ms INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS profile_snapshots (
	version INTEGER PRIMARY KEY,
	state_json TEXT NOT NULL,
	created_at_ms INTEGER NOT NULL
);
`
	if _, err := s.db.Exec(schema); err != nil {
		return fmt.Errorf("migrate schema: %w", err)
	}
	if err := ensureColumnExists(s.db, "search_nodes", "source_node_id", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return fmt.Errorf("migrate source_node_id: %w", err)
	}

	// Ensure initial profile row exists
	now := time.Now().UnixMilli()
	initProf := protocol.ProfileState{
		Version:      1,
		CoreSlots:    []protocol.CoreSlot{},
		PendingSeeds: []string{},
		UpdatedAtMS:  now,
	}
	b, _ := json.Marshal(initProf)
	_, _ = s.db.Exec(`INSERT OR IGNORE INTO profile_state(singleton_id, version, state_json, updated_at_ms) VALUES (1, 1, ?, ?)`, string(b), now)
	return nil
}

func (s *SQLiteStore) ListDomainTree() ([]DomainTreeGroup, error) {
	clusters, err := s.listActiveClusters()
	if err != nil {
		return nil, err
	}
	nodes, err := s.listActiveNodes()
	if err != nil {
		return nil, err
	}

	nodesByCluster := make(map[string][]protocol.NodeRecord)
	for _, n := range nodes {
		nodesByCluster[n.ClusterID] = append(nodesByCluster[n.ClusterID], n)
	}

	groupOrder := []string{}
	groupMap := make(map[string]*DomainTreeGroup)
	for _, c := range clusters {
		cn := nodesByCluster[c.ID]
		if cn == nil {
			cn = []protocol.NodeRecord{}
		}
		sortNodesForPlaybook(cn)
		grpName := strings.TrimSpace(c.DomainGroup)
		if grpName == "" {
			grpName = "未分类探索"
		}
		g, ok := groupMap[grpName]
		if !ok {
			g = &DomainTreeGroup{
				DomainGroup: grpName,
				Clusters:    []ClusterWithNodes{},
			}
			groupMap[grpName] = g
			groupOrder = append(groupOrder, grpName)
		}
		g.Clusters = append(g.Clusters, ClusterWithNodes{
			Cluster: c,
			Nodes:   cn,
		})
		g.TotalNodes += len(cn)
	}

	out := make([]DomainTreeGroup, 0, len(groupOrder))
	for _, name := range groupOrder {
		out = append(out, *groupMap[name])
	}
	return out, nil
}

func sortNodesForPlaybook(nodes []protocol.NodeRecord) {
	sort.SliceStable(nodes, func(i, j int) bool {
		if nodes[i].SortOrder != nodes[j].SortOrder {
			return nodes[i].SortOrder < nodes[j].SortOrder
		}
		return nodes[i].CreatedAtMS < nodes[j].CreatedAtMS
	})
}

func (s *SQLiteStore) GetCluster(clusterID string) (*ClusterWithNodes, error) {
	row := s.db.QueryRow(`SELECT id, domain_group, title, entities_json, pains_json, origin, source_pack_id, created_at_ms, updated_at_ms, deleted_at_ms FROM clusters WHERE id = ? AND deleted_at_ms = 0`, clusterID)
	c, err := scanCluster(row)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT ` + nodeSelectCols + ` FROM search_nodes WHERE cluster_id = ? AND deleted_at_ms = 0`, clusterID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	nodes := []protocol.NodeRecord{}
	for rows.Next() {
		nr, err := scanNode(rows)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, nr)
	}
	sortNodesForPlaybook(nodes)
	return &ClusterWithNodes{Cluster: c, Nodes: nodes}, nil
}

func (s *SQLiteStore) GetNode(nodeID string) (*protocol.NodeRecord, error) {
	row := s.db.QueryRow(`SELECT ` + nodeSelectCols + ` FROM search_nodes WHERE id = ? AND deleted_at_ms = 0`, nodeID)
	n, err := scanNodeSingle(row)
	if err != nil {
		return nil, err
	}
	return &n, nil
}

func (s *SQLiteStore) SearchAnchorsFTS(keywords []string, limit int) ([]protocol.AnchorCapsule, error) {
	// Never dump unrelated clusters when no relevance keywords were provided!
	if len(keywords) == 0 {
		return nil, nil
	}
	clusters, err := s.listActiveClusters()
	if err != nil {
		return nil, err
	}
	nodes, _ := s.listActiveNodes()
	nodesByCluster := make(map[string][]protocol.NodeRecord)
	for _, nd := range nodes {
		nodesByCluster[nd.ClusterID] = append(nodesByCluster[nd.ClusterID], nd)
	}

	// Clean and deduplicate search tokens, dropping generic stop-words ("个人", "对比", "权威", etc.)
	var cleanKWs []string
	seenKW := make(map[string]bool)
	for _, kw := range keywords {
		k := strings.ToLower(strings.TrimSpace(kw))
		if len([]rune(k)) < 2 || genericStopTokens[k] || seenKW[k] {
			continue
		}
		seenKW[k] = true
		cleanKWs = append(cleanKWs, k)
	}
	if len(cleanKWs) == 0 {
		return nil, nil
	}

	now := time.Now().UnixMilli()
	type scored struct {
		cap   protocol.AnchorCapsule
		score int
	}
	var matches []scored
	for _, c := range clusters {
		titleBlob := strings.ToLower(c.Title)
		var entBlobBuilder strings.Builder
		var entNames []string
		for _, e := range c.Entities {
			entNames = append(entNames, formatEntityDigest(e))
			entBlobBuilder.WriteString(" ")
			entBlobBuilder.WriteString(strings.ToLower(e.Name + " " + e.Memo))
		}
		for _, p := range c.PainPoints {
			entBlobBuilder.WriteString(" ")
			entBlobBuilder.WriteString(strings.ToLower(p))
		}
		for _, nd := range nodesByCluster[c.ID] {
			entBlobBuilder.WriteString(" ")
			entBlobBuilder.WriteString(strings.ToLower(nd.RawQuery + " " + nd.ChapterTitle))
		}
		topicBlob := titleBlob + entBlobBuilder.String()

		sc := 0
		for _, k := range cleanKWs {
			if strings.Contains(titleBlob, k) {
				sc += 15
			} else if strings.Contains(topicBlob, k) {
				sc += 10
			}
		}
		if sc <= 0 {
			continue
		}
		daysAgo := int((now - c.UpdatedAtMS) / (24 * 3600 * 1000))
		if daysAgo < 0 {
			daysAgo = 0
		}
		capItem := protocol.AnchorCapsule{
			ID:       c.ID,
			DaysAgo:  daysAgo,
			Group:    c.DomainGroup,
			Title:    c.Title,
			Entities: entNames,
			Pains:    c.PainPoints,
		}
		matches = append(matches, scored{cap: capItem, score: sc})
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		return matches[i].cap.DaysAgo < matches[j].cap.DaysAgo
	})
	if limit > 0 && len(matches) > limit {
		matches = matches[:limit]
	}
	out := make([]protocol.AnchorCapsule, 0, len(matches))
	for _, m := range matches {
		out = append(out, m.cap)
	}
	return out, nil
}

func (s *SQLiteStore) BuildContextEnvelope(mode string, activeClusterID, focusedNodeID string) (protocol.ContextEnvelope, error) {
	prof, _ := s.GetProfileState()
	var hints []string
	for _, sl := range prof.CoreSlots {
		if sl.Confidence >= 70 && sl.DepthHint != "" {
			hints = append(hints, sl.Domain+": "+sl.DepthHint)
		}
	}
	// List existing top-level DomainGroup names ONLY (zero cluster_ids!) so LLM knows folder naming conventions
	// without ever seeing unrelated cluster_ids to copy across domains!
	var existingDomains []string
	seenDom := make(map[string]bool)
	if activeClusters, err := s.listActiveClusters(); err == nil {
		for _, ac := range activeClusters {
			dg := strings.TrimSpace(ac.DomainGroup)
			if dg != "" && !trashDomainNames[dg] && !seenDom[dg] {
				seenDom[dg] = true
				existingDomains = append(existingDomains, dg)
				if len(existingDomains) >= 20 {
					break
				}
			}
		}
	}

	env := protocol.ContextEnvelope{
		Protocol:        protocol.ContextSchema,
		Mode:            mode,
		UserDepthHint:   strings.Join(hints, "；"),
		ExistingDomains: existingDomains,
		LongTermAnchors: nil, // Populated strictly via relevance-gated SearchAnchorsFTS on query/evidence tokens!
		PendingSeeds:    prof.PendingSeeds,
	}

	if activeClusterID != "" {
		if cw, err := s.GetCluster(activeClusterID); err == nil {
			af := &protocol.ActiveFocus{
				DomainGroup:  cw.Cluster.DomainGroup,
				ClusterID:    cw.Cluster.ID,
				ClusterTitle: cw.Cluster.Title,
			}
			for _, e := range cw.Cluster.Entities {
				af.KnownEntities = append(af.KnownEntities, formatEntityDigest(e))
			}
			if focusedNodeID != "" {
				for _, n := range cw.Nodes {
					if n.ID == focusedNodeID {
						af.FocusedNodeID = n.ID
						af.FocusedStepSummary = n.ChapterTitle
						if n.StepNote != "" {
							af.FocusedStepSummary += " (" + n.StepNote + ")"
						}
						break
					}
				}
			}
			env.ActiveViewFocus = af
		}
	}
	return env, nil
}

func (s *SQLiteStore) CreateEmptyCluster(domainGroup, clusterTitle string) (*protocol.ClusterRecord, error) {
	grp := CanonicalizeUserCreatedDomain(domainGroup)
	if grp == "" {
		return nil, errors.New("一级分类名不能为空")
	}
	title := strings.TrimSpace(clusterTitle)
	if title == "" {
		title = grp
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().UnixMilli()

	// 1. Exact case-insensitive (domain_group, title) match -> idempotent return
	row := s.db.QueryRow(`SELECT id, domain_group, title, entities_json, pains_json, origin, source_pack_id, created_at_ms, updated_at_ms, deleted_at_ms FROM clusters WHERE LOWER(TRIM(domain_group)) = LOWER(TRIM(?)) AND LOWER(TRIM(title)) = LOWER(TRIM(?)) AND deleted_at_ms = 0 LIMIT 1`, grp, title)
	if existing, err := scanCluster(row); err == nil {
		_, _ = s.db.Exec(`UPDATE clusters SET updated_at_ms = ? WHERE id = ?`, now, existing.ID)
		existing.UpdatedAtMS = now
		return &existing, nil
	}

	// 2. If user only specified top-level category (title == grp) and there is already a single active cluster in grp, focus it instead of spawning a redundant empty subhead
	if strings.EqualFold(grp, title) {
		var cnt int
		_ = s.db.QueryRow(`SELECT COUNT(1) FROM clusters WHERE LOWER(TRIM(domain_group)) = LOWER(TRIM(?)) AND deleted_at_ms = 0`, grp).Scan(&cnt)
		if cnt == 1 {
			singleRow := s.db.QueryRow(`SELECT id, domain_group, title, entities_json, pains_json, origin, source_pack_id, created_at_ms, updated_at_ms, deleted_at_ms FROM clusters WHERE LOWER(TRIM(domain_group)) = LOWER(TRIM(?)) AND deleted_at_ms = 0 LIMIT 1`, grp)
			if existing, err := scanCluster(singleRow); err == nil {
				return &existing, nil
			}
		}
	}

	created := protocol.ClusterRecord{
		ID:          ulid.New(),
		DomainGroup: grp,
		Title:       title,
		Entities:    []protocol.EntityDigest{},
		PainPoints:  []string{},
		Origin:      protocol.OriginLocal,
		CreatedAtMS: now,
		UpdatedAtMS: now,
	}
	if _, err := s.db.Exec(`INSERT INTO clusters(id, domain_group, title, entities_json, pains_json, origin, source_pack_id, created_at_ms, updated_at_ms, deleted_at_ms) VALUES (?, ?, ?, '[]', '[]', ?, '', ?, ?, 0)`,
		created.ID, created.DomainGroup, created.Title, created.Origin, now, now); err != nil {
		return nil, err
	}
	return &created, nil
}

func (s *SQLiteStore) ApplySearchOutcome(
	rawQuery, refinedQuery string,
	blocks []protocol.NDJSONBlock,
	delta *protocol.NDJSONBlock,
	verifiedModels []string,
	incognito bool,
) (*protocol.NodeRecord, error) {
	// Filter out memory_delta from visual blocks and sanitize all URLs
	visualBlocks := make([]protocol.NDJSONBlock, 0, len(blocks))
	var extractedEntities []protocol.EntityDigest
	for _, b := range blocks {
		if b.Block == protocol.BlockMemoryDelta {
			continue
		}
		cleanBlockURLs(&b)
		visualBlocks = append(visualBlocks, b)
		if b.Block == protocol.BlockComparisonMatrix {
			extractedEntities = append(extractedEntities, extractEntitiesFromMatrixBlock(b)...)
		}
	}

	now := time.Now().UnixMilli()
	if incognito {
		return &protocol.NodeRecord{
			ID:             "INCOGNITO_" + ulid.New(),
			Role:           protocol.RoleChapter,
			RawQuery:       rawQuery,
			RefinedQuery:   refinedQuery,
			ChapterTitle:   rawQuery,
			Blocks:         visualBlocks,
			VerifiedModels: verifiedModels,
			Origin:         protocol.OriginLocal,
			CreatedAtMS:    now,
			UpdatedAtMS:    now,
		}, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if delta != nil && delta.ClusterOp == "ISOLATED_SEED" && delta.ClusterID == "" && delta.ClusterTitle == "" {
		// Park in 20-word FIFO pending seeds buffer without creating noisy 1-item junk cluster if genuinely isolated,
		// EXCEPT we still persist the search node under a clean cluster so the user can revisit the HTML page!
	}

	forcedDomain, cleanRawQ := ParseExplicitIntentPrefix(rawQuery)
	if cleanRawQ == "" {
		cleanRawQ = strings.TrimSpace(rawQuery)
	}
	var verdictSummary string
	for _, vb := range visualBlocks {
		if vb.Block == protocol.BlockQuickVerdict && vb.Summary != "" {
			verdictSummary = vb.Summary
			break
		}
	}

	rawDeltaDomain := ""
	clusterTitle := truncateRunes(cleanRawQ, 22)
	clusterID := ""
	isLockedBranch := false
	var parentNodeID *string
	role := protocol.RoleChapter
	stepNote := ""
	var deltaEntities []protocol.EntityDigest
	var deltaPains []string

	if delta != nil {
		rawDeltaDomain = strings.TrimSpace(delta.DomainGroup)
		if strings.TrimSpace(delta.ClusterTitle) != "" {
			clusterTitle = strings.TrimSpace(delta.ClusterTitle)
		}
		clusterID = strings.TrimSpace(delta.ClusterID)
		isLockedBranch = delta.ClusterOp == "LOCKED_BRANCH"
		parentNodeID = delta.ParentNodeID
		if isLockedBranch || delta.NodeRole == protocol.RoleBranch || (parentNodeID != nil && *parentNodeID != "") {
			role = protocol.RoleBranch
		}
		stepNote = strings.TrimSpace(delta.StepNote)
		deltaEntities = delta.Entities
		deltaPains = delta.PainPoints
	}

	domainGroup := CanonicalizeDomainGroup(rawDeltaDomain, cleanRawQ, verdictSummary)
	if forcedDomain != "" {
		domainGroup = forcedDomain
	}

	// Verify explicit troubleshooting branch: either locked by coordinator OR parentNodeID exists inside clusterID!
	if !isLockedBranch && parentNodeID != nil && strings.TrimSpace(*parentNodeID) != "" && clusterID != "" {
		var pMatch int
		if err := s.db.QueryRow(`SELECT COUNT(1) FROM search_nodes WHERE id = ? AND cluster_id = ? AND deleted_at_ms = 0`, strings.TrimSpace(*parentNodeID), clusterID).Scan(&pMatch); err == nil && pMatch > 0 {
			isLockedBranch = true
		}
	}
	if !isLockedBranch {
		role = protocol.RoleChapter
		parentNodeID = nil
	}

	allEntities := mergeEntityDigests(extractedEntities, deltaEntities)

	// Resolve or create cluster with hard domain & topic boundary verification!
	var targetCluster protocol.ClusterRecord
	foundCluster := false
	if clusterID != "" {
		row := s.db.QueryRow(`SELECT id, domain_group, title, entities_json, pains_json, origin, source_pack_id, created_at_ms, updated_at_ms, deleted_at_ms FROM clusters WHERE id = ? AND deleted_at_ms = 0`, clusterID)
		if c, err := scanCluster(row); err == nil {
			if isLockedBranch {
				targetCluster = c
				foundCluster = true
			} else {
				// Load existing nodes of candidate cluster to verify topical cohesion & prevent cross-domain hijacking!
				var candNodes []protocol.NodeRecord
				if nRows, nErr := s.db.Query(`SELECT `+nodeSelectCols+` FROM search_nodes WHERE cluster_id = ? AND deleted_at_ms = 0`, c.ID); nErr == nil {
					for nRows.Next() {
						if nr, sErr := scanNode(nRows); sErr == nil {
							candNodes = append(candNodes, nr)
						}
					}
					_ = nRows.Close()
				}
				if IsCompatibleClusterAttachment(c, candNodes, domainGroup, clusterTitle, cleanRawQ) {
					targetCluster = c
					foundCluster = true
				}
			}
		}
	}
	if !foundCluster {
		// Try matching by case- & whitespace-insensitive domain_group + title
		row := s.db.QueryRow(`SELECT id, domain_group, title, entities_json, pains_json, origin, source_pack_id, created_at_ms, updated_at_ms, deleted_at_ms FROM clusters WHERE LOWER(TRIM(domain_group)) = LOWER(TRIM(?)) AND LOWER(TRIM(title)) = LOWER(TRIM(?)) AND deleted_at_ms = 0 LIMIT 1`, domainGroup, clusterTitle)
		if c, err := scanCluster(row); err == nil {
			targetCluster = c
			foundCluster = true
		}
	}
	if !foundCluster {
		// Adopt an existing 0-node empty placeholder cluster in the same domainGroup (created via "+新建" or "意图XX") so no orphaned (0) subhead remains!
		emptyRow := s.db.QueryRow(`SELECT c.id, c.domain_group, c.title, c.entities_json, c.pains_json, c.origin, c.source_pack_id, c.created_at_ms, c.updated_at_ms, c.deleted_at_ms FROM clusters c WHERE LOWER(TRIM(c.domain_group)) = LOWER(TRIM(?)) AND c.deleted_at_ms = 0 AND NOT EXISTS (SELECT 1 FROM search_nodes sn WHERE sn.cluster_id = c.id AND sn.deleted_at_ms = 0) ORDER BY c.updated_at_ms DESC LIMIT 1`, domainGroup)
		if c, err := scanCluster(emptyRow); err == nil {
			if strings.EqualFold(strings.TrimSpace(c.Title), strings.TrimSpace(c.DomainGroup)) && clusterTitle != "" {
				c.Title = clusterTitle
				_, _ = s.db.Exec(`UPDATE clusters SET title = ? WHERE id = ?`, c.Title, c.ID)
			}
			targetCluster = c
			foundCluster = true
		}
	}

	if !foundCluster {
		targetCluster = protocol.ClusterRecord{
			ID:          ulid.New(),
			DomainGroup: domainGroup,
			Title:       clusterTitle,
			Entities:    allEntities,
			PainPoints:  dedupStrings(deltaPains),
			Origin:      protocol.OriginLocal,
			CreatedAtMS: now,
			UpdatedAtMS: now,
		}
		entB, _ := json.Marshal(targetCluster.Entities)
		painB, _ := json.Marshal(targetCluster.PainPoints)
		_, err := s.db.Exec(`INSERT INTO clusters(id, domain_group, title, entities_json, pains_json, origin, source_pack_id, created_at_ms, updated_at_ms, deleted_at_ms) VALUES (?,?,?,?,?,?,?,?,?,0)`,
			targetCluster.ID, targetCluster.DomainGroup, targetCluster.Title, string(entB), string(painB), targetCluster.Origin, "", now, now)
		if err != nil {
			return nil, err
		}
	} else {
		targetCluster.Entities = mergeEntityDigests(targetCluster.Entities, allEntities)
		targetCluster.PainPoints = dedupStrings(append(targetCluster.PainPoints, deltaPains...))
		targetCluster.UpdatedAtMS = now
		entB, _ := json.Marshal(targetCluster.Entities)
		painB, _ := json.Marshal(targetCluster.PainPoints)
		_, _ = s.db.Exec(`UPDATE clusters SET entities_json = ?, pains_json = ?, updated_at_ms = ? WHERE id = ?`,
			string(entB), string(painB), now, targetCluster.ID)
	}

	// Compute next sort_order
	nextOrder := 10
	var maxOrder sql.NullInt64
	_ = s.db.QueryRow(`SELECT MAX(sort_order) FROM search_nodes WHERE cluster_id = ? AND deleted_at_ms = 0`, targetCluster.ID).Scan(&maxOrder)
	if maxOrder.Valid {
		nextOrder = int(maxOrder.Int64) + 10
	}
	if role == protocol.RoleBranch && parentNodeID != nil && *parentNodeID != "" {
		var pOrder sql.NullInt64
		if err := s.db.QueryRow(`SELECT sort_order FROM search_nodes WHERE id = ?`, *parentNodeID).Scan(&pOrder); err == nil && pOrder.Valid {
			nextOrder = int(pOrder.Int64) + 1
		}
	}

	chapterTitle := ChooseCleanChapterTitle(rawQuery, delta, visualBlocks, role)

	pIDStr := ""
	if parentNodeID != nil {
		pIDStr = *parentNodeID
	}

	node := protocol.NodeRecord{
		ID:             ulid.New(),
		ClusterID:      targetCluster.ID,
		ParentNodeID:   parentNodeID,
		SortOrder:      nextOrder,
		Role:           role,
		RawQuery:       rawQuery,
		RefinedQuery:   refinedQuery,
		ChapterTitle:   chapterTitle,
		StepNote:       stepNote,
		Blocks:         visualBlocks,
		VerifiedModels: verifiedModels,
		Origin:         protocol.OriginLocal,
		CreatedAtMS:    now,
		UpdatedAtMS:    now,
	}

	blkB, _ := json.Marshal(node.Blocks)
	modB, _ := json.Marshal(node.VerifiedModels)
	_, err := s.db.Exec(`INSERT INTO search_nodes(id, cluster_id, parent_node_id, sort_order, role, raw_query, refined_query, chapter_title, step_note, blocks_json, verified_models_json, checked_steps_json, origin, created_at_ms, updated_at_ms, deleted_at_ms) VALUES (?,?,?,?,?,?,?,?,?,?,?,'[]',?,?,?,0)`,
		node.ID, node.ClusterID, pIDStr, node.SortOrder, node.Role, node.RawQuery, node.RefinedQuery, node.ChapterTitle, node.StepNote, string(blkB), string(modB), node.Origin, now, now)
	if err != nil {
		return nil, err
	}

	// Update 3-slot rolling profile ONLY for genuine local searches (never imported packs)
	if delta != nil {
		s.updateProfileLocked(delta, now)
	}

	return &node, nil
}

func (s *SQLiteStore) updateProfileLocked(delta *protocol.NDJSONBlock, now int64) {
	prof, err := s.getProfileUnlocked()
	if err != nil {
		return
	}
	changed := false

	// 20-item FIFO Pending Seeds buffer
	if delta.ClusterOp == "ISOLATED_SEED" && len(delta.Keywords) > 0 {
		for _, kw := range delta.Keywords {
			kw = strings.TrimSpace(kw)
			if kw == "" {
				continue
			}
			prof.PendingSeeds = append(removeString(prof.PendingSeeds, kw), kw)
		}
		if len(prof.PendingSeeds) > 20 {
			prof.PendingSeeds = prof.PendingSeeds[len(prof.PendingSeeds)-20:]
		}
		changed = true
	}

	// High-threshold Core Identity Slot update (requires repeated multi-hit confirmation unless locked)
	if delta.ProfilePatch != nil && delta.ProfilePatch.SkillOrDomain != "" {
		pp := delta.ProfilePatch
		matched := false
		for i := range prof.CoreSlots {
			if strings.EqualFold(prof.CoreSlots[i].Domain, pp.SkillOrDomain) {
				matched = true
				if !prof.CoreSlots[i].Locked {
					prof.CoreSlots[i].HitCount++
					if pp.Confidence > prof.CoreSlots[i].Confidence {
						prof.CoreSlots[i].Confidence = pp.Confidence
					}
					if prof.CoreSlots[i].HitCount >= 2 && pp.DepthHint != "" {
						prof.CoreSlots[i].DepthHint = pp.DepthHint
					}
				}
				break
			}
		}
		if !matched && len(prof.CoreSlots) < 12 {
			prof.CoreSlots = append(prof.CoreSlots, protocol.CoreSlot{
				Domain:     pp.SkillOrDomain,
				DepthHint:  pp.DepthHint,
				HitCount:   1,
				Confidence: pp.Confidence,
			})
		}
		changed = true
	}

	if changed {
		_ = s.saveProfileUnlocked(prof, now)
	}
}

func (s *SQLiteStore) UpdateStepCheckState(nodeID string, checkedSteps []int) error {
	b, _ := json.Marshal(checkedSteps)
	now := time.Now().UnixMilli()
	_, err := s.db.Exec(`UPDATE search_nodes SET checked_steps_json = ?, updated_at_ms = ? WHERE id = ?`, string(b), now, nodeID)
	return err
}

func (s *SQLiteStore) ReorderNode(nodeID string, newSortOrder int, newParentID *string) error {
	pStr := ""
	role := protocol.RoleChapter
	if newParentID != nil && *newParentID != "" {
		pStr = *newParentID
		role = protocol.RoleBranch
	}
	now := time.Now().UnixMilli()
	_, err := s.db.Exec(`UPDATE search_nodes SET sort_order = ?, parent_node_id = ?, role = ?, updated_at_ms = ? WHERE id = ?`,
		newSortOrder, pStr, role, now, nodeID)
	return err
}

func mergeEntityListsLossless(targetEnts, sourceEnts []protocol.EntityDigest, preferSourceFreshness bool) []protocol.EntityDigest {
	out := make([]protocol.EntityDigest, 0, len(targetEnts)+len(sourceEnts))
	indexByKey := make(map[string]int)

	for _, e := range targetEnts {
		name := strings.TrimSpace(e.Name)
		if name == "" {
			continue
		}
		key := strings.ToLower(name)
		e.Name = name
		e.URL = sanitize.CleanURL(e.URL)
		if idx, exists := indexByKey[key]; exists {
			if out[idx].URL == "" && e.URL != "" {
				out[idx].URL = e.URL
			}
			if out[idx].Memo == "" && e.Memo != "" {
				out[idx].Memo = e.Memo
			}
		} else {
			indexByKey[key] = len(out)
			out = append(out, e)
		}
	}

	for _, se := range sourceEnts {
		name := strings.TrimSpace(se.Name)
		if name == "" {
			continue
		}
		key := strings.ToLower(name)
		se.Name = name
		se.URL = sanitize.CleanURL(se.URL)
		if idx, exists := indexByKey[key]; exists {
			if out[idx].URL == "" && se.URL != "" {
				out[idx].URL = se.URL
			} else if preferSourceFreshness && se.URL != "" {
				out[idx].URL = se.URL
			}
			if out[idx].Memo == "" && se.Memo != "" {
				out[idx].Memo = se.Memo
			} else if preferSourceFreshness && strings.TrimSpace(se.Memo) != "" {
				out[idx].Memo = se.Memo
			}
		} else {
			indexByKey[key] = len(out)
			out = append(out, se)
		}
	}
	return out
}

func autoTombstoneClusterIfEmptyTx(tx *sql.Tx, clusterID string, now int64) error {
	if strings.TrimSpace(clusterID) == "" {
		return nil
	}
	var activeCount int
	if err := tx.QueryRow(`SELECT COUNT(1) FROM search_nodes WHERE cluster_id = ? AND deleted_at_ms = 0`, clusterID).Scan(&activeCount); err != nil {
		return err
	}
	if activeCount == 0 {
		_, err := tx.Exec(`UPDATE clusters SET deleted_at_ms = ?, updated_at_ms = ? WHERE id = ? AND deleted_at_ms = 0`, now, now, clusterID)
		return err
	}
	return nil
}

func (s *SQLiteStore) MoveNodeToCluster(nodeID, targetClusterID string) error {
	nodeID = strings.TrimSpace(nodeID)
	targetClusterID = strings.TrimSpace(targetClusterID)
	if nodeID == "" || targetClusterID == "" {
		return errors.New("node_id 与 target_cluster_id 不能为空")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	nodeRow := tx.QueryRow(`SELECT ` + nodeSelectCols + ` FROM search_nodes WHERE id = ? AND deleted_at_ms = 0`, nodeID)
	nd, err := scanNodeSingle(nodeRow)
	if err != nil {
		return fmt.Errorf("未找到待移动的节点: %w", err)
	}
	if nd.ClusterID == targetClusterID {
		return nil
	}

	var dstExists int
	if err := tx.QueryRow(`SELECT COUNT(1) FROM clusters WHERE id = ? AND deleted_at_ms = 0`, targetClusterID).Scan(&dstExists); err != nil || dstExists == 0 {
		return errors.New("目标意图簇不存在或已删除")
	}

	var maxSort int
	_ = tx.QueryRow(`SELECT COALESCE(MAX(sort_order), 0) FROM search_nodes WHERE cluster_id = ? AND deleted_at_ms = 0`, targetClusterID).Scan(&maxSort)

	now := time.Now().UnixMilli()
	sourceClusterID := nd.ClusterID
	nextSort := maxSort + 10

	// Move primary node as a top-level CHAPTER in target cluster
	if _, err := tx.Exec(`UPDATE search_nodes SET cluster_id = ?, parent_node_id = '', role = 'CHAPTER', sort_order = ?, updated_at_ms = ? WHERE id = ?`,
		targetClusterID, nextSort, now, nodeID); err != nil {
		return err
	}

	// Cascade move all active child BRANCH troubleshooting nodes tied to this CHAPTER so no orphans remain!
	bRows, err := tx.Query(`SELECT id FROM search_nodes WHERE cluster_id = ? AND parent_node_id = ? AND deleted_at_ms = 0 ORDER BY sort_order ASC, created_at_ms ASC`, sourceClusterID, nodeID)
	if err != nil {
		return err
	}
	var branchIDs []string
	for bRows.Next() {
		var bid string
		if err := bRows.Scan(&bid); err == nil {
			branchIDs = append(branchIDs, bid)
		}
	}
	_ = bRows.Close()

	for i, bid := range branchIDs {
		if _, err := tx.Exec(`UPDATE search_nodes SET cluster_id = ?, sort_order = ?, updated_at_ms = ? WHERE id = ?`,
			targetClusterID, nextSort+(i+1)*2, now, bid); err != nil {
			return err
		}
	}

	if _, err := tx.Exec(`UPDATE clusters SET updated_at_ms = ? WHERE id = ?`, now, targetClusterID); err != nil {
		return err
	}
	if err := autoTombstoneClusterIfEmptyTx(tx, sourceClusterID, now); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQLiteStore) SplitNodeToNewCluster(nodeID, newDomainGroup, newClusterTitle string) (*protocol.ClusterRecord, error) {
	nodeID = strings.TrimSpace(nodeID)
	if nodeID == "" {
		return nil, errors.New("node_id 不能为空")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	nodeRow := tx.QueryRow(`SELECT ` + nodeSelectCols + ` FROM search_nodes WHERE id = ? AND deleted_at_ms = 0`, nodeID)
	nd, err := scanNodeSingle(nodeRow)
	if err != nil {
		return nil, fmt.Errorf("未找到待拆出的节点: %w", err)
	}

	srcCluster, _ := scanCluster(tx.QueryRow(`SELECT id, domain_group, title, entities_json, pains_json, origin, source_pack_id, created_at_ms, updated_at_ms, deleted_at_ms FROM clusters WHERE id = ?`, nd.ClusterID))

	grp := strings.TrimSpace(newDomainGroup)
	if grp == "" {
		grp = strings.TrimSpace(srcCluster.DomainGroup)
	}
	if grp == "" {
		grp = "未分类探索"
	}
	title := strings.TrimSpace(newClusterTitle)
	if title == "" {
		title = strings.TrimSpace(nd.ChapterTitle)
	}
	if title == "" {
		title = "独立课题"
	}

	// Extract matrix entities present inside this split node so official URLs & context travel with it
	var splitEntities []protocol.EntityDigest
	for _, blk := range nd.Blocks {
		if blk.Block == protocol.BlockComparisonMatrix {
			splitEntities = append(splitEntities, extractEntitiesFromMatrixBlock(blk)...)
		}
	}
	blobLower := strings.ToLower(nd.ChapterTitle + " " + nd.RawQuery + " " + nd.RefinedQuery)
	for _, se := range srcCluster.Entities {
		if se.Name != "" && strings.Contains(blobLower, strings.ToLower(se.Name)) {
			splitEntities = append(splitEntities, se)
		}
	}
	splitEntities = mergeEntityListsLossless(nil, splitEntities, true)
	entJSON, _ := json.Marshal(splitEntities)

	now := time.Now().UnixMilli()
	c := protocol.ClusterRecord{
		ID:          ulid.New(),
		DomainGroup: grp,
		Title:       title,
		Entities:    splitEntities,
		PainPoints:  []string{},
		Origin:      protocol.OriginLocal,
		CreatedAtMS: now,
		UpdatedAtMS: now,
	}
	if _, err := tx.Exec(`INSERT INTO clusters(id, domain_group, title, entities_json, pains_json, origin, source_pack_id, created_at_ms, updated_at_ms, deleted_at_ms) VALUES (?,?,?,?,?,'local','',?,?,0)`,
		c.ID, c.DomainGroup, c.Title, string(entJSON), "[]", now, now); err != nil {
		return nil, err
	}

	if _, err := tx.Exec(`UPDATE search_nodes SET cluster_id = ?, parent_node_id = '', role = 'CHAPTER', sort_order = 10, updated_at_ms = ? WHERE id = ?`,
		c.ID, now, nodeID); err != nil {
		return nil, err
	}

	bRows, err := tx.Query(`SELECT id FROM search_nodes WHERE cluster_id = ? AND parent_node_id = ? AND deleted_at_ms = 0 ORDER BY sort_order ASC, created_at_ms ASC`, nd.ClusterID, nodeID)
	if err != nil {
		return nil, err
	}
	var branchIDs []string
	for bRows.Next() {
		var bid string
		if err := bRows.Scan(&bid); err == nil {
			branchIDs = append(branchIDs, bid)
		}
	}
	_ = bRows.Close()

	for i, bid := range branchIDs {
		if _, err := tx.Exec(`UPDATE search_nodes SET cluster_id = ?, sort_order = ?, updated_at_ms = ? WHERE id = ?`,
			c.ID, 10+(i+1)*2, now, bid); err != nil {
			return nil, err
		}
	}

	if err := autoTombstoneClusterIfEmptyTx(tx, nd.ClusterID, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &c, nil
}

func (s *SQLiteStore) MergeClusters(sourceClusterID, targetClusterID string) error {
	sourceClusterID = strings.TrimSpace(sourceClusterID)
	targetClusterID = strings.TrimSpace(targetClusterID)
	if sourceClusterID == "" || targetClusterID == "" {
		return errors.New("源意图簇与目标意图簇 ID 不能为空")
	}
	if sourceClusterID == targetClusterID {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	srcCluster, err := scanCluster(tx.QueryRow(`SELECT id, domain_group, title, entities_json, pains_json, origin, source_pack_id, created_at_ms, updated_at_ms, deleted_at_ms FROM clusters WHERE id = ? AND deleted_at_ms = 0`, sourceClusterID))
	if err != nil {
		return fmt.Errorf("源意图簇不存在或已删除: %w", err)
	}
	dstCluster, err := scanCluster(tx.QueryRow(`SELECT id, domain_group, title, entities_json, pains_json, origin, source_pack_id, created_at_ms, updated_at_ms, deleted_at_ms FROM clusters WHERE id = ? AND deleted_at_ms = 0`, targetClusterID))
	if err != nil {
		return fmt.Errorf("目标意图簇不存在或已删除: %w", err)
	}

	var maxSort int
	_ = tx.QueryRow(`SELECT COALESCE(MAX(sort_order), 0) FROM search_nodes WHERE cluster_id = ? AND deleted_at_ms = 0`, targetClusterID).Scan(&maxSort)

	nRows, err := tx.Query(`SELECT ` + nodeSelectCols + ` FROM search_nodes WHERE cluster_id = ? AND deleted_at_ms = 0`, sourceClusterID)
	if err != nil {
		return err
	}
	var srcNodes []protocol.NodeRecord
	for nRows.Next() {
		nr, err := scanNode(nRows)
		if err != nil {
			_ = nRows.Close()
			return err
		}
		srcNodes = append(srcNodes, nr)
	}
	_ = nRows.Close()
	sortNodesForPlaybook(srcNodes)

	now := time.Now().UnixMilli()
	for i, nd := range srcNodes {
		newSort := maxSort + (i+1)*10
		if _, err := tx.Exec(`UPDATE search_nodes SET cluster_id = ?, sort_order = ?, updated_at_ms = ? WHERE id = ?`,
			targetClusterID, newSort, now, nd.ID); err != nil {
			return err
		}
	}

	// Losslessly union entities_json (including verified official URLs) and pains_json!
	preferSrc := srcCluster.UpdatedAtMS >= dstCluster.UpdatedAtMS
	mergedEnts := mergeEntityListsLossless(dstCluster.Entities, srcCluster.Entities, preferSrc)
	mergedPains := dedupStrings(append(append([]string{}, dstCluster.PainPoints...), srcCluster.PainPoints...))
	if len(mergedPains) > 20 {
		mergedPains = mergedPains[len(mergedPains)-20:]
	}
	entB, _ := json.Marshal(mergedEnts)
	painB, _ := json.Marshal(mergedPains)

	if _, err := tx.Exec(`UPDATE clusters SET entities_json = ?, pains_json = ?, updated_at_ms = ? WHERE id = ?`,
		string(entB), string(painB), now, targetClusterID); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE clusters SET deleted_at_ms = ?, updated_at_ms = ? WHERE id = ?`,
		now, now, sourceClusterID); err != nil {
		return err
	}

	return tx.Commit()
}

func (s *SQLiteStore) RenameNode(nodeID, newChapterTitle string) error {
	nodeID = strings.TrimSpace(nodeID)
	title := strings.TrimSpace(newChapterTitle)
	if nodeID == "" {
		return errors.New("node_id 不能为空")
	}
	if title == "" {
		return errors.New("条目标题不能为空")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	var clusterID string
	if err := s.db.QueryRow(`SELECT cluster_id FROM search_nodes WHERE id = ? AND deleted_at_ms = 0`, nodeID).Scan(&clusterID); err != nil {
		return fmt.Errorf("未找到待重命名的条目: %w", err)
	}
	now := time.Now().UnixMilli()
	if _, err := s.db.Exec(`UPDATE search_nodes SET chapter_title = ?, updated_at_ms = ? WHERE id = ? AND deleted_at_ms = 0`, title, now, nodeID); err != nil {
		return err
	}
	if clusterID != "" {
		_, _ = s.db.Exec(`UPDATE clusters SET updated_at_ms = ? WHERE id = ?`, now, clusterID)
	}
	return nil
}

func (s *SQLiteStore) RenameCluster(clusterID, newDomainGroup, newTitle string) error {
	clusterID = strings.TrimSpace(clusterID)
	if clusterID == "" {
		return errors.New("cluster_id 不能为空")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	cur, err := scanCluster(s.db.QueryRow(`SELECT id, domain_group, title, entities_json, pains_json, origin, source_pack_id, created_at_ms, updated_at_ms, deleted_at_ms FROM clusters WHERE id = ? AND deleted_at_ms = 0`, clusterID))
	if err != nil {
		return fmt.Errorf("未找到意图簇: %w", err)
	}
	grp := strings.TrimSpace(newDomainGroup)
	if grp == "" {
		grp = cur.DomainGroup
	}
	title := strings.TrimSpace(newTitle)
	if title == "" {
		title = cur.Title
	}
	now := time.Now().UnixMilli()
	_, err = s.db.Exec(`UPDATE clusters SET domain_group = ?, title = ?, updated_at_ms = ? WHERE id = ?`, grp, title, now, clusterID)
	return err
}

func (s *SQLiteStore) RenameDomainGroup(oldGroup, newGroup string) error {
	oldGroup = strings.TrimSpace(oldGroup)
	newGroup = strings.TrimSpace(newGroup)
	if oldGroup == "" || newGroup == "" {
		return errors.New("原分类名与新分类名不能为空")
	}
	if oldGroup == newGroup {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().UnixMilli()
	_, err := s.db.Exec(`UPDATE clusters SET domain_group = ?, updated_at_ms = ? WHERE TRIM(domain_group) = ? AND deleted_at_ms = 0`, newGroup, now, oldGroup)
	return err
}

func (s *SQLiteStore) SoftDeleteNode(nodeID string) error {
	nodeID = strings.TrimSpace(nodeID)
	if nodeID == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var clusterID string
	if err := tx.QueryRow(`SELECT cluster_id FROM search_nodes WHERE id = ?`, nodeID).Scan(&clusterID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	now := time.Now().UnixMilli()
	// Tombstone node AND any troubleshooting child BRANCH nodes under it
	if _, err := tx.Exec(`UPDATE search_nodes SET deleted_at_ms = ?, updated_at_ms = ? WHERE (id = ? OR parent_node_id = ?) AND deleted_at_ms = 0`, now, now, nodeID, nodeID); err != nil {
		return err
	}
	if err := autoTombstoneClusterIfEmptyTx(tx, clusterID, now); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQLiteStore) SoftDeleteCluster(clusterID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UnixMilli()
	_, _ = s.db.Exec(`UPDATE search_nodes SET deleted_at_ms = ?, updated_at_ms = ? WHERE cluster_id = ? AND deleted_at_ms = 0`, now, now, clusterID)
	_, err := s.db.Exec(`UPDATE clusters SET deleted_at_ms = ?, updated_at_ms = ? WHERE id = ?`, now, now, clusterID)
	return err
}

func (s *SQLiteStore) GetProfileState() (protocol.ProfileState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.getProfileUnlocked()
}

func (s *SQLiteStore) getProfileUnlocked() (protocol.ProfileState, error) {
	var raw string
	err := s.db.QueryRow(`SELECT state_json FROM profile_state WHERE singleton_id = 1`).Scan(&raw)
	if err != nil {
		return protocol.ProfileState{Version: 1}, err
	}
	var st protocol.ProfileState
	_ = json.Unmarshal([]byte(raw), &st)
	return st, nil
}

func (s *SQLiteStore) SaveProfileState(state protocol.ProfileState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveProfileUnlocked(state, time.Now().UnixMilli())
}

func (s *SQLiteStore) saveProfileUnlocked(state protocol.ProfileState, now int64) error {
	// Snapshot previous version before overwriting so user can rollback any drifted inference
	prev, err := s.getProfileUnlocked()
	if err == nil && prev.Version > 0 {
		pb, _ := json.Marshal(prev)
		_, _ = s.db.Exec(`INSERT OR REPLACE INTO profile_snapshots(version, state_json, created_at_ms) VALUES (?, ?, ?)`, prev.Version, string(pb), now)
	}
	state.Version = prev.Version + 1
	state.UpdatedAtMS = now
	b, err := json.Marshal(state)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`UPDATE profile_state SET version = ?, state_json = ?, updated_at_ms = ? WHERE singleton_id = 1`, state.Version, string(b), now)
	return err
}

func (s *SQLiteStore) ListProfileSnapshots(limit int) ([]protocol.ProfileState, error) {
	if limit <= 0 {
		limit = 10
	}
	rows, err := s.db.Query(`SELECT state_json FROM profile_snapshots ORDER BY version DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []protocol.ProfileState
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err == nil {
			var st protocol.ProfileState
			if json.Unmarshal([]byte(raw), &st) == nil {
				list = append(list, st)
			}
		}
	}
	return list, nil
}

func (s *SQLiteStore) RollbackProfile(version int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var raw string
	if err := s.db.QueryRow(`SELECT state_json FROM profile_snapshots WHERE version = ?`, version).Scan(&raw); err != nil {
		return fmt.Errorf("snapshot version %d not found: %w", version, err)
	}
	now := time.Now().UnixMilli()
	_, err := s.db.Exec(`UPDATE profile_state SET version = ?, state_json = ?, updated_at_ms = ? WHERE singleton_id = 1`, version, raw, now)
	return err
}

// ExportShareableAnchorPack strictly strips ALL personal profile data, pending seeds,
// raw colloquial queries, and memory_delta blocks — keeping ONLY objective playbook chapters & branches.
func (s *SQLiteStore) ExportShareableAnchorPack(clusterID string) (protocol.AnchorPack, error) {
	cw, err := s.GetCluster(clusterID)
	if err != nil {
		return protocol.AnchorPack{}, err
	}
	modelSet := make(map[string]bool)
	var packNodes []protocol.AnchorPackNode
	for _, n := range cw.Nodes {
		for _, m := range n.VerifiedModels {
			modelSet[m] = true
		}
		cleanBlocks := make([]protocol.NDJSONBlock, 0, len(n.Blocks))
		for _, b := range n.Blocks {
			if b.Block == protocol.BlockMemoryDelta {
				continue
			}
			// Strip raw personal colloquial query from anchor_banner before public export
			bCopy := b
			bCopy.RawQuery = ""
			cleanBlockURLs(&bCopy)
			cleanBlocks = append(cleanBlocks, bCopy)
		}
		packNodes = append(packNodes, protocol.AnchorPackNode{
			NodeID:       n.ID,
			ParentNodeID: n.ParentNodeID,
			SortOrder:    n.SortOrder,
			Role:         n.Role,
			ChapterTitle: n.ChapterTitle,
			StepNote:     n.StepNote,
			CreatedAtMS:  n.CreatedAtMS,
			Blocks:       cleanBlocks,
		})
	}
	var models []string
	for m := range modelSet {
		models = append(models, m)
	}
	sort.Strings(models)

	return protocol.AnchorPack{
		Schema:           protocol.PackSchema,
		PackID:           ulid.New(),
		ForkedFromPackID: cw.Cluster.SourcePackID,
		ExportedAtMS:     time.Now().UnixMilli(),
		DomainGroup:      cw.Cluster.DomainGroup,
		ClusterTitle:     cw.Cluster.Title,
		VerifiedModels:   models,
		Nodes:            packNodes,
	}, nil
}

// ImportShareableAnchorPack imports an external .anchor.json or Dual-Soul PDF payload
// with `origin = "imported"` isolation so external packs NEVER mutate or pollute the owner's ProfileState!
func (s *SQLiteStore) ImportShareableAnchorPack(pack protocol.AnchorPack) (*protocol.ClusterRecord, error) {
	if pack.Schema == protocol.BackupSchema {
		return nil, errors.New("refusing to import PRIVATE_DO_NOT_SHARE full backup via public share importer")
	}
	if len(pack.Nodes) == 0 {
		return nil, errors.New("anchor pack contains zero nodes")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UnixMilli()

	// Remap node IDs cleanly if colliding or preserve deterministic Fork lineage
	idMap := make(map[string]string)
	for _, pn := range pack.Nodes {
		oldID := pn.NodeID
		if oldID == "" {
			oldID = ulid.New()
		}
		idMap[oldID] = ulid.New()
	}

	var entities []protocol.EntityDigest
	for i := range pack.Nodes {
		for j := range pack.Nodes[i].Blocks {
			cleanBlockURLs(&pack.Nodes[i].Blocks[j])
			b := pack.Nodes[i].Blocks[j]
			if b.Block == protocol.BlockComparisonMatrix {
				entities = append(entities, extractEntitiesFromMatrixBlock(b)...)
			}
		}
	}

	grp := strings.TrimSpace(pack.DomainGroup)
	if grp == "" {
		grp = "导入攻略"
	}
	title := strings.TrimSpace(pack.ClusterTitle)
	if title == "" {
		title = "未命名分享包"
	}

	cluster := protocol.ClusterRecord{
		ID:           ulid.New(),
		DomainGroup:  grp,
		Title:        title,
		Entities:     mergeEntityDigests(nil, entities),
		PainPoints:   []string{},
		Origin:       protocol.OriginImported, // STRICT PROFILE ISOLATION TAG
		SourcePackID: pack.PackID,
		CreatedAtMS:  now,
		UpdatedAtMS:  now,
	}
	entB, _ := json.Marshal(cluster.Entities)
	_, err := s.db.Exec(`INSERT INTO clusters(id, domain_group, title, entities_json, pains_json, origin, source_pack_id, created_at_ms, updated_at_ms, deleted_at_ms) VALUES (?,?,?,?,'[]',?,?,?,?,0)`,
		cluster.ID, cluster.DomainGroup, cluster.Title, string(entB), cluster.Origin, cluster.SourcePackID, now, now)
	if err != nil {
		return nil, err
	}

	modB, _ := json.Marshal(pack.VerifiedModels)
	for idx, pn := range pack.Nodes {
		newID := idMap[pn.NodeID]
		if newID == "" {
			newID = ulid.New()
		}
		newParent := ""
		if pn.ParentNodeID != nil && *pn.ParentNodeID != "" {
			if mapped, ok := idMap[*pn.ParentNodeID]; ok {
				newParent = mapped
			}
		}
		order := pn.SortOrder
		if order == 0 {
			order = (idx + 1) * 10
		}
		role := pn.Role
		if role != protocol.RoleBranch {
			role = protocol.RoleChapter
		}
		created := pn.CreatedAtMS
		if created <= 0 {
			created = now
		}
		blkB, _ := json.Marshal(pn.Blocks)
		_, err := s.db.Exec(`INSERT INTO search_nodes(id, cluster_id, parent_node_id, sort_order, role, raw_query, refined_query, chapter_title, step_note, blocks_json, verified_models_json, checked_steps_json, origin, source_node_id, created_at_ms, updated_at_ms, deleted_at_ms) VALUES (?,?,?,?,?,?,?,?,?,?,?,'[]','imported',?,?,?,0)`,
			newID, cluster.ID, newParent, order, role, pn.ChapterTitle, pn.ChapterTitle, pn.ChapterTitle, pn.StepNote, string(blkB), string(modB), strings.TrimSpace(pn.NodeID), created, now)
		if err != nil {
			return nil, err
		}
	}

	return &cluster, nil
}

func (s *SQLiteStore) ExportPrivateBackup() (protocol.PrivateFullBackup, error) {
	clusters, err := s.listAllClustersIncludingTombstones()
	if err != nil {
		return protocol.PrivateFullBackup{}, err
	}
	nodes, err := s.listAllNodesIncludingTombstones()
	if err != nil {
		return protocol.PrivateFullBackup{}, err
	}
	prof, _ := s.GetProfileState()
	return protocol.PrivateFullBackup{
		Schema:       protocol.BackupSchema,
		ScopeWarning: "PRIVATE_DO_NOT_SHARE",
		ExportedAtMS: time.Now().UnixMilli(),
		Clusters:     clusters,
		Nodes:        nodes,
		Profile:      prof,
	}, nil
}

func (s *SQLiteStore) ImportPrivateBackup(backup protocol.PrivateFullBackup) error {
	payload := protocol.SyncPayload{
		Schema:   protocol.SyncSchema,
		Clusters: backup.Clusters,
		Nodes:    backup.Nodes,
		Profile:  backup.Profile,
	}
	_, _, err := s.MergeSyncPayload(payload)
	return err
}

func (s *SQLiteStore) ExportSyncPayload(deviceID, deviceName string, providers []protocol.ProviderConfig, forceClone bool) (protocol.SyncPayload, error) {
	clusters, err := s.listAllClustersIncludingTombstones()
	if err != nil {
		return protocol.SyncPayload{}, err
	}
	nodes, err := s.listAllNodesIncludingTombstones()
	if err != nil {
		return protocol.SyncPayload{}, err
	}
	prof, _ := s.GetProfileState()
	return protocol.SyncPayload{
		Schema:     protocol.SyncSchema,
		DeviceID:   deviceID,
		DeviceName: deviceName,
		ForceClone: forceClone,
		SentAtMS:   time.Now().UnixMilli(),
		Providers:  providers,
		Clusters:   clusters,
		Nodes:      nodes,
		Profile:    prof,
	}, nil
}

// MergeSyncPayload executes conflict-free bidirectional ULID + updated_at_ms + deleted_at_ms
// tombstone merging so searches run on Android during the day and searches run on Windows at night
// both survive intact without ever overwriting or reviving deleted items.
func (s *SQLiteStore) MergeSyncPayload(incoming protocol.SyncPayload) (int, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if incoming.ForceClone {
		_, _ = s.db.Exec(`DELETE FROM search_nodes`)
		_, _ = s.db.Exec(`DELETE FROM clusters`)
	}

	mergedC, mergedN := 0, 0
	for _, ic := range incoming.Clusters {
		var localUpd, localDel int64
		err := s.db.QueryRow(`SELECT updated_at_ms, deleted_at_ms FROM clusters WHERE id = ?`, ic.ID).Scan(&localUpd, &localDel)
		if errors.Is(err, sql.ErrNoRows) {
			entB, _ := json.Marshal(ic.Entities)
			painB, _ := json.Marshal(ic.PainPoints)
			_, err = s.db.Exec(`INSERT INTO clusters(id, domain_group, title, entities_json, pains_json, origin, source_pack_id, created_at_ms, updated_at_ms, deleted_at_ms) VALUES (?,?,?,?,?,?,?,?,?,?)`,
				ic.ID, ic.DomainGroup, ic.Title, string(entB), string(painB), ic.Origin, ic.SourcePackID, ic.CreatedAtMS, ic.UpdatedAtMS, ic.DeletedAtMS)
			if err == nil {
				mergedC++
			}
		} else if err == nil {
			// Tombstone wins if either side deleted more recently, else Last-Write-Wins
			finalDel := localDel
			if ic.DeletedAtMS > finalDel {
				finalDel = ic.DeletedAtMS
			}
			if ic.UpdatedAtMS > localUpd || finalDel > localDel {
				entB, _ := json.Marshal(ic.Entities)
				painB, _ := json.Marshal(ic.PainPoints)
				_, _ = s.db.Exec(`UPDATE clusters SET domain_group=?, title=?, entities_json=?, pains_json=?, updated_at_ms=?, deleted_at_ms=? WHERE id=?`,
					ic.DomainGroup, ic.Title, string(entB), string(painB), max64(ic.UpdatedAtMS, localUpd), finalDel, ic.ID)
				mergedC++
			}
		}
	}

	for _, in := range incoming.Nodes {
		var localUpd, localDel int64
		err := s.db.QueryRow(`SELECT updated_at_ms, deleted_at_ms FROM search_nodes WHERE id = ?`, in.ID).Scan(&localUpd, &localDel)
		pStr := ""
		if in.ParentNodeID != nil {
			pStr = *in.ParentNodeID
		}
		blkB, _ := json.Marshal(in.Blocks)
		modB, _ := json.Marshal(in.VerifiedModels)
		chkB, _ := json.Marshal(in.CheckedSteps)
		if errors.Is(err, sql.ErrNoRows) {
			_, err = s.db.Exec(`INSERT INTO search_nodes(id, cluster_id, parent_node_id, sort_order, role, raw_query, refined_query, chapter_title, step_note, blocks_json, verified_models_json, checked_steps_json, origin, source_node_id, created_at_ms, updated_at_ms, deleted_at_ms) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
				in.ID, in.ClusterID, pStr, in.SortOrder, in.Role, in.RawQuery, in.RefinedQuery, in.ChapterTitle, in.StepNote, string(blkB), string(modB), string(chkB), in.Origin, in.SourceNodeID, in.CreatedAtMS, in.UpdatedAtMS, in.DeletedAtMS)
			if err == nil {
				mergedN++
			}
		} else if err == nil {
			finalDel := localDel
			if in.DeletedAtMS > finalDel {
				finalDel = in.DeletedAtMS
			}
			if in.UpdatedAtMS > localUpd || finalDel > localDel {
				_, _ = s.db.Exec(`UPDATE search_nodes SET cluster_id=?, parent_node_id=?, sort_order=?, role=?, chapter_title=?, step_note=?, blocks_json=?, checked_steps_json=?, source_node_id=?, updated_at_ms=?, deleted_at_ms=? WHERE id=?`,
					in.ClusterID, pStr, in.SortOrder, in.Role, in.ChapterTitle, in.StepNote, string(blkB), string(chkB), in.SourceNodeID, max64(in.UpdatedAtMS, localUpd), finalDel, in.ID)
				mergedN++
			}
		}
	}

	// Merge 3-slot profile: newer baseline wins while unioning pending seeds
	localProf, _ := s.getProfileUnlocked()
	if incoming.ForceClone || incoming.Profile.UpdatedAtMS > localProf.UpdatedAtMS {
		mergedSeeds := dedupStrings(append(localProf.PendingSeeds, incoming.Profile.PendingSeeds...))
		if len(mergedSeeds) > 20 {
			mergedSeeds = mergedSeeds[len(mergedSeeds)-20:]
		}
		incoming.Profile.PendingSeeds = mergedSeeds
		_ = s.saveProfileUnlocked(incoming.Profile, max64(time.Now().UnixMilli(), incoming.Profile.UpdatedAtMS))
	}

	return mergedC, mergedN, nil
}

// Helpers

func (s *SQLiteStore) listActiveClusters() ([]protocol.ClusterRecord, error) {
	rows, err := s.db.Query(`SELECT id, domain_group, title, entities_json, pains_json, origin, source_pack_id, created_at_ms, updated_at_ms, deleted_at_ms FROM clusters WHERE deleted_at_ms = 0 ORDER BY updated_at_ms DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []protocol.ClusterRecord
	for rows.Next() {
		c, err := scanClusterRows(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, nil
}

func (s *SQLiteStore) listAllClustersIncludingTombstones() ([]protocol.ClusterRecord, error) {
	rows, err := s.db.Query(`SELECT id, domain_group, title, entities_json, pains_json, origin, source_pack_id, created_at_ms, updated_at_ms, deleted_at_ms FROM clusters`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []protocol.ClusterRecord
	for rows.Next() {
		c, err := scanClusterRows(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, nil
}

func (s *SQLiteStore) listActiveNodes() ([]protocol.NodeRecord, error) {
	rows, err := s.db.Query(`SELECT ` + nodeSelectCols + ` FROM search_nodes WHERE deleted_at_ms = 0`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []protocol.NodeRecord
	for rows.Next() {
		n, err := scanNode(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, n)
	}
	return list, nil
}

func (s *SQLiteStore) listAllNodesIncludingTombstones() ([]protocol.NodeRecord, error) {
	rows, err := s.db.Query(`SELECT ` + nodeSelectCols + ` FROM search_nodes`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []protocol.NodeRecord
	for rows.Next() {
		n, err := scanNode(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, n)
	}
	return list, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanCluster(r rowScanner) (protocol.ClusterRecord, error) {
	var c protocol.ClusterRecord
	var entRaw, painRaw string
	err := r.Scan(&c.ID, &c.DomainGroup, &c.Title, &entRaw, &painRaw, &c.Origin, &c.SourcePackID, &c.CreatedAtMS, &c.UpdatedAtMS, &c.DeletedAtMS)
	if err != nil {
		return c, err
	}
	_ = json.Unmarshal([]byte(entRaw), &c.Entities)
	_ = json.Unmarshal([]byte(painRaw), &c.PainPoints)
	if c.Entities == nil {
		c.Entities = []protocol.EntityDigest{}
	}
	if c.PainPoints == nil {
		c.PainPoints = []string{}
	}
	return c, nil
}

func scanClusterRows(r *sql.Rows) (protocol.ClusterRecord, error) {
	return scanCluster(r)
}

func scanNode(r *sql.Rows) (protocol.NodeRecord, error) {
	return scanNodeSingle(r)
}

func scanNodeSingle(r rowScanner) (protocol.NodeRecord, error) {
	var n protocol.NodeRecord
	var pID, blkRaw, modRaw, chkRaw string
	err := r.Scan(&n.ID, &n.ClusterID, &pID, &n.SortOrder, &n.Role, &n.RawQuery, &n.RefinedQuery, &n.ChapterTitle, &n.StepNote, &blkRaw, &modRaw, &chkRaw, &n.Origin, &n.SourceNodeID, &n.CreatedAtMS, &n.UpdatedAtMS, &n.DeletedAtMS)
	if err != nil {
		return n, err
	}
	if pID != "" {
		n.ParentNodeID = &pID
	}
	_ = json.Unmarshal([]byte(blkRaw), &n.Blocks)
	_ = json.Unmarshal([]byte(modRaw), &n.VerifiedModels)
	_ = json.Unmarshal([]byte(chkRaw), &n.CheckedSteps)
	if n.Blocks == nil {
		n.Blocks = []protocol.NDJSONBlock{}
	}
	if n.VerifiedModels == nil {
		n.VerifiedModels = []string{}
	}
	if n.CheckedSteps == nil {
		n.CheckedSteps = []int{}
	}
	return n, nil
}

func cleanBlockURLs(b *protocol.NDJSONBlock) {
	for i := range b.Rows {
		b.Rows[i].URL = sanitize.CleanURL(b.Rows[i].URL)
		for k, cell := range b.Rows[i].Cells {
			for d := range cell.Diff {
				cell.Diff[d].URL = sanitize.CleanURL(cell.Diff[d].URL)
			}
			b.Rows[i].Cells[k] = cell
		}
	}
	for i := range b.Items {
		b.Items[i].URL = sanitize.CleanURL(b.Items[i].URL)
		if b.Items[i].Domain == "" && b.Items[i].URL != "" {
			b.Items[i].Domain = sanitize.ExtractDomain(b.Items[i].URL)
		}
	}
}

func formatEntityDigest(e protocol.EntityDigest) string {
	if e.Memo != "" {
		return e.Name + "(" + e.Memo + ")"
	}
	return e.Name
}

func extractEntitiesFromMatrixBlock(b protocol.NDJSONBlock) []protocol.EntityDigest {
	var list []protocol.EntityDigest
	for _, r := range b.Rows {
		cleanU := sanitize.CleanURL(r.URL)
		rowLabel := strings.TrimSpace(r.Entity)
		if len(b.Cols) > 0 && rowLabel == "" {
			if c0, ok := r.Cells[b.Cols[0]]; ok {
				rowLabel = strings.TrimSpace(c0.Val)
			}
		}
		// Detect longitudinal PK row where rowLabel is "官网" or "url" and columns are brand names
		if strings.EqualFold(rowLabel, "官网") || strings.EqualFold(rowLabel, "url") || strings.EqualFold(rowLabel, "官方网站") {
			for cIdx, colName := range b.Cols {
				if cIdx == 0 {
					continue
				}
				if cell, ok := r.Cells[colName]; ok {
					if cu := sanitize.CleanURL(cell.Val); cu != "" {
						list = append(list, protocol.EntityDigest{
							Name: strings.TrimSpace(colName),
							URL:  cu,
						})
					}
				}
			}
			continue
		}
		if rowLabel != "" {
			if cleanU == "" {
				for colKey, cell := range r.Cells {
					if strings.EqualFold(colKey, "官网") || strings.EqualFold(colKey, "url") {
						if cu := sanitize.CleanURL(cell.Val); cu != "" {
							cleanU = cu
							break
						}
					}
				}
			}
			memo := ""
			for k, cell := range r.Cells {
				if strings.EqualFold(k, "官网") || strings.EqualFold(k, "url") {
					continue
				}
				if cell.Val != "" {
					memo = k + ":" + cell.Val
					break
				}
			}
			list = append(list, protocol.EntityDigest{
				Name: rowLabel,
				Memo: memo,
				URL:  cleanU,
			})
		}
	}
	return list
}

func stripEntityAnnotationRemark(name string) string {
	s := strings.TrimSpace(name)
	for _, openCh := range []string{"(", "（"} {
		if idx := strings.Index(s, openCh); idx > 0 {
			s = strings.TrimSpace(s[:idx])
		}
	}
	return strings.TrimSpace(s)
}

func isPureASCIIString(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func isASCIIAlphaNum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

func queryMentionsEntityName(query, rawEntityName string) (cleanName string, matched bool) {
	cleanName = stripEntityAnnotationRemark(rawEntityName)
	runes := []rune(cleanName)
	if len(runes) < 2 {
		return "", false
	}
	lq := strings.ToLower(query)
	le := strings.ToLower(cleanName)

	if isPureASCIIString(cleanName) {
		if len(cleanName) < 3 {
			return "", false
		}
		searchFrom := 0
		for {
			pos := strings.Index(lq[searchFrom:], le)
			if pos == -1 {
				return "", false
			}
			absPos := searchFrom + pos
			endPos := absPos + len(le)
			leftOK := absPos == 0 || !isASCIIAlphaNum(lq[absPos-1])
			rightOK := endPos == len(lq) || !isASCIIAlphaNum(lq[endPos])
			if leftOK && rightOK {
				return cleanName, true
			}
			searchFrom = absPos + 1
		}
	}
	if strings.Contains(lq, le) {
		return cleanName, true
	}
	return "", false
}

// LookupKnownEntityURLs scans both active clusters.entities_json and active search_nodes.blocks_json
// (supporting legacy DBs without rebuild) to recall verified official URLs for brands mentioned in query.
func (s *SQLiteStore) LookupKnownEntityURLs(query string) map[string]string {
	out := make(map[string]string)
	if strings.TrimSpace(query) == "" {
		return out
	}
	recordCandidate := func(name, rawURL string) {
		cu := sanitize.CleanURL(rawURL)
		if cu == "" {
			return
		}
		if cleanName, ok := queryMentionsEntityName(query, name); ok {
			key := strings.ToLower(cleanName)
			if _, exists := out[key]; !exists {
				out[key] = cu
			}
		}
	}

	if clusters, err := s.listActiveClusters(); err == nil {
		for _, c := range clusters {
			for _, ent := range c.Entities {
				if ent.URL != "" {
					recordCandidate(ent.Name, ent.URL)
				}
			}
		}
	}
	if nodes, err := s.listActiveNodes(); err == nil {
		for _, nd := range nodes {
			for _, blk := range nd.Blocks {
				if blk.Block == protocol.BlockComparisonMatrix {
					for _, ent := range extractEntitiesFromMatrixBlock(blk) {
						if ent.URL != "" {
							recordCandidate(ent.Name, ent.URL)
						}
					}
				}
			}
		}
	}
	return out
}

func mergeEntityDigests(a, b []protocol.EntityDigest) []protocol.EntityDigest {
	seen := make(map[string]int)
	var out []protocol.EntityDigest
	for _, item := range append(append([]protocol.EntityDigest{}, a...), b...) {
		name := strings.TrimSpace(item.Name)
		if name == "" {
			continue
		}
		cleanU := sanitize.CleanURL(item.URL)
		key := strings.ToLower(stripEntityAnnotationRemark(name))
		if key == "" {
			key = strings.ToLower(name)
		}
		if idx, ok := seen[key]; ok {
			if out[idx].Memo == "" && item.Memo != "" {
				out[idx].Memo = item.Memo
			}
			if out[idx].URL == "" && cleanU != "" {
				out[idx].URL = cleanU
			}
			continue
		}
		seen[key] = len(out)
		out = append(out, protocol.EntityDigest{
			Name: name,
			Memo: item.Memo,
			URL:  cleanU,
		})
	}
	return out
}

func dedupStrings(in []string) []string {
	seen := make(map[string]bool)
	var out []string
	for _, s := range in {
		t := strings.TrimSpace(s)
		if t == "" {
			continue
		}
		k := strings.ToLower(t)
		if !seen[k] {
			seen[k] = true
			out = append(out, t)
		}
	}
	return out
}

func removeString(slice []string, target string) []string {
	var out []string
	for _, s := range slice {
		if !strings.EqualFold(s, target) {
			out = append(out, s)
		}
	}
	return out
}

func truncateRunes(s string, max int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= max {
		return string(r)
	}
	return string(r[:max]) + "…"
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func ensureColumnExists(db *sql.DB, tableName, colName, colDef string) error {
	rows, err := db.Query("PRAGMA table_info(" + tableName + ")")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull int
		var dflt any
		var pk int
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err == nil {
			if strings.EqualFold(name, colName) {
				return nil
			}
		}
	}
	_, err = db.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", tableName, colName, colDef))
	return err
}

// SyncImportedAnchorPack executes non-destructive pull or incremental sync for an `AnchorHub/1.0` pack:
//   - If no active cluster matches `source_pack_id == pack.PackID`, imports cleanly with `origin = "imported"`
//     and `source_node_id = pn.NodeID` (never touching `ProfileState`).
//   - If an active cluster matches `source_pack_id`, updates existing `origin == "imported"` nodes in-place
//     (preserving user's `checked_steps_json` checkmarks AND keeping stable local node IDs so child branches stay attached),
//     appends newly added remote chapters, 100% preserves all `origin == "local"` user chapters & troubleshooting sub-branches,
//     and losslessly unions `entities_json`.
func (s *SQLiteStore) SyncImportedAnchorPack(pack protocol.AnchorPack, remoteUpdatedAtMS int64) (*protocol.ClusterRecord, protocol.SyncPackResult, error) {
	if pack.Schema == protocol.BackupSchema {
		return nil, protocol.SyncPackResult{}, errors.New("拒绝通过公开订阅源导入私人备份包 (PRIVATE_DO_NOT_SHARE)")
	}
	if len(pack.Nodes) == 0 {
		return nil, protocol.SyncPackResult{}, errors.New("意图包为空（0 节点）")
	}

	var entities []protocol.EntityDigest
	for i := range pack.Nodes {
		cleanBlocks := make([]protocol.NDJSONBlock, 0, len(pack.Nodes[i].Blocks))
		for j := range pack.Nodes[i].Blocks {
			blk := pack.Nodes[i].Blocks[j]
			if blk.Block == protocol.BlockMemoryDelta {
				continue
			}
			blk.RawQuery = ""
			cleanBlockURLs(&blk)
			cleanBlocks = append(cleanBlocks, blk)
			if blk.Block == protocol.BlockComparisonMatrix {
				entities = append(entities, extractEntitiesFromMatrixBlock(blk)...)
			}
		}
		pack.Nodes[i].Blocks = cleanBlocks
	}
	entities = mergeEntityDigests(nil, entities)

	now := time.Now().UnixMilli()
	syncStamp := max64(now, max64(remoteUpdatedAtMS, pack.ExportedAtMS))

	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return nil, protocol.SyncPackResult{}, err
	}
	defer func() { _ = tx.Rollback() }()

	packID := strings.TrimSpace(pack.PackID)
	var existingCluster protocol.ClusterRecord
	hasExisting := false
	if packID != "" {
		row := tx.QueryRow(`SELECT id, domain_group, title, entities_json, pains_json, origin, source_pack_id, created_at_ms, updated_at_ms, deleted_at_ms FROM clusters WHERE source_pack_id = ? AND deleted_at_ms = 0 ORDER BY updated_at_ms DESC LIMIT 1`, packID)
		if c, scanErr := scanCluster(row); scanErr == nil {
			existingCluster = c
			hasExisting = true
		}
	}

	modB, _ := json.Marshal(pack.VerifiedModels)

	if !hasExisting {
		grp := strings.TrimSpace(pack.DomainGroup)
		if grp == "" {
			grp = "社区精选"
		}
		title := strings.TrimSpace(pack.ClusterTitle)
		if title == "" {
			title = "未命名意图包"
		}
		cluster := protocol.ClusterRecord{
			ID:           ulid.New(),
			DomainGroup:  grp,
			Title:        title,
			Entities:     entities,
			PainPoints:   []string{},
			Origin:       protocol.OriginImported,
			SourcePackID: packID,
			CreatedAtMS:  now,
			UpdatedAtMS:  syncStamp,
		}
		entB, _ := json.Marshal(cluster.Entities)
		if _, err := tx.Exec(`INSERT INTO clusters(id, domain_group, title, entities_json, pains_json, origin, source_pack_id, created_at_ms, updated_at_ms, deleted_at_ms) VALUES (?,?,?,?,'[]',?,?,?,?,0)`,
			cluster.ID, cluster.DomainGroup, cluster.Title, string(entB), cluster.Origin, cluster.SourcePackID, now, syncStamp); err != nil {
			return nil, protocol.SyncPackResult{}, err
		}

		idMap := make(map[string]string, len(pack.Nodes))
		for idx, pn := range pack.Nodes {
			srcID := strings.TrimSpace(pn.NodeID)
			if srcID == "" {
				srcID = fmt.Sprintf("idx_%d", idx)
			}
			idMap[srcID] = ulid.New()
		}

		for idx, pn := range pack.Nodes {
			srcID := strings.TrimSpace(pn.NodeID)
			keyID := srcID
			if keyID == "" {
				keyID = fmt.Sprintf("idx_%d", idx)
			}
			newID := idMap[keyID]
			newParent := ""
			if pn.ParentNodeID != nil && strings.TrimSpace(*pn.ParentNodeID) != "" {
				if mapped, ok := idMap[strings.TrimSpace(*pn.ParentNodeID)]; ok {
					newParent = mapped
				}
			}
			order := pn.SortOrder
			if order == 0 {
				order = (idx + 1) * 10
			}
			role := pn.Role
			if role != protocol.RoleBranch {
				role = protocol.RoleChapter
			}
			created := pn.CreatedAtMS
			if created <= 0 {
				created = now
			}
			blkB, _ := json.Marshal(pn.Blocks)
			if _, err := tx.Exec(`INSERT INTO search_nodes(id, cluster_id, parent_node_id, sort_order, role, raw_query, refined_query, chapter_title, step_note, blocks_json, verified_models_json, checked_steps_json, origin, source_node_id, created_at_ms, updated_at_ms, deleted_at_ms) VALUES (?,?,?,?,?,?,?,?,?,?,?,'[]','imported',?,?,?,0)`,
				newID, cluster.ID, newParent, order, role, pn.ChapterTitle, pn.ChapterTitle, pn.ChapterTitle, pn.StepNote, string(blkB), string(modB), srcID, created, syncStamp); err != nil {
				return nil, protocol.SyncPackResult{}, err
			}
		}

		if err := tx.Commit(); err != nil {
			return nil, protocol.SyncPackResult{}, err
		}
		return &cluster, protocol.SyncPackResult{
			ClusterID:     cluster.ID,
			IsIncremental: false,
			AddedNodes:    len(pack.Nodes),
		}, nil
	}

	// Incremental non-destructive sync on existingCluster
	nRows, err := tx.Query(`SELECT `+nodeSelectCols+` FROM search_nodes WHERE cluster_id = ? AND deleted_at_ms = 0 ORDER BY sort_order ASC, created_at_ms ASC`, existingCluster.ID)
	if err != nil {
		return nil, protocol.SyncPackResult{}, err
	}
	var activeNodes []protocol.NodeRecord
	for nRows.Next() {
		nr, scanErr := scanNode(nRows)
		if scanErr != nil {
			_ = nRows.Close()
			return nil, protocol.SyncPackResult{}, scanErr
		}
		activeNodes = append(activeNodes, nr)
	}
	_ = nRows.Close()

	importedBySourceID := make(map[string]protocol.NodeRecord)
	importedByTitleFallback := make(map[string]protocol.NodeRecord)
	claimedLocalNodeIDs := make(map[string]bool)
	preservedLocalCount := 0
	maxSort := 0

	for _, n := range activeNodes {
		if n.SortOrder > maxSort {
			maxSort = n.SortOrder
		}
		if n.Origin == protocol.OriginLocal {
			preservedLocalCount++
			continue
		}
		if strings.TrimSpace(n.SourceNodeID) != "" {
			importedBySourceID[strings.TrimSpace(n.SourceNodeID)] = n
		} else {
			tKey := strings.ToLower(strings.TrimSpace(n.ChapterTitle))
			if tKey != "" {
				if _, exists := importedByTitleFallback[tKey]; !exists {
					importedByTitleFallback[tKey] = n
				}
			}
		}
	}

	type matchedTarget struct {
		localID  string
		existing *protocol.NodeRecord
	}
	targets := make([]matchedTarget, len(pack.Nodes))
	idMap := make(map[string]string, len(pack.Nodes))

	for idx, pn := range pack.Nodes {
		srcID := strings.TrimSpace(pn.NodeID)
		var matched *protocol.NodeRecord
		if srcID != "" {
			if hit, ok := importedBySourceID[srcID]; ok && !claimedLocalNodeIDs[hit.ID] {
				copyHit := hit
				matched = &copyHit
			}
		}
		if matched == nil {
			tKey := strings.ToLower(strings.TrimSpace(pn.ChapterTitle))
			if tKey != "" {
				if hit, ok := importedByTitleFallback[tKey]; ok && !claimedLocalNodeIDs[hit.ID] {
					copyHit := hit
					matched = &copyHit
				}
			}
		}
		if matched != nil {
			claimedLocalNodeIDs[matched.ID] = true
			targets[idx] = matchedTarget{localID: matched.ID, existing: matched}
			if srcID != "" {
				idMap[srcID] = matched.ID
			}
		} else {
			freshID := ulid.New()
			targets[idx] = matchedTarget{localID: freshID, existing: nil}
			if srcID != "" {
				idMap[srcID] = freshID
			}
		}
	}

	addedCount := 0
	updatedCount := 0
	preservedCheckmarks := 0

	for idx, pn := range pack.Nodes {
		srcID := strings.TrimSpace(pn.NodeID)
		tgt := targets[idx]
		newParent := ""
		if pn.ParentNodeID != nil && strings.TrimSpace(*pn.ParentNodeID) != "" {
			if mapped, ok := idMap[strings.TrimSpace(*pn.ParentNodeID)]; ok {
				newParent = mapped
			}
		}
		role := pn.Role
		if role != protocol.RoleBranch {
			role = protocol.RoleChapter
		}
		blkB, _ := json.Marshal(pn.Blocks)

		if tgt.existing != nil {
			order := pn.SortOrder
			if order <= 0 {
				order = tgt.existing.SortOrder
			}
			preservedCheckmarks += len(tgt.existing.CheckedSteps)
			// Intentionally preserve checked_steps_json and local node primary key `id`!
			if _, err := tx.Exec(`UPDATE search_nodes SET parent_node_id = ?, sort_order = ?, role = ?, raw_query = ?, refined_query = ?, chapter_title = ?, step_note = ?, blocks_json = ?, verified_models_json = ?, source_node_id = ?, updated_at_ms = ? WHERE id = ?`,
				newParent, order, role, pn.ChapterTitle, pn.ChapterTitle, pn.ChapterTitle, pn.StepNote, string(blkB), string(modB), srcID, syncStamp, tgt.localID); err != nil {
				return nil, protocol.SyncPackResult{}, err
			}
			updatedCount++
		} else {
			order := pn.SortOrder
			if order <= 0 {
				maxSort += 10
				order = maxSort
			} else if order > maxSort {
				maxSort = order
			}
			created := pn.CreatedAtMS
			if created <= 0 {
				created = now
			}
			if _, err := tx.Exec(`INSERT INTO search_nodes(id, cluster_id, parent_node_id, sort_order, role, raw_query, refined_query, chapter_title, step_note, blocks_json, verified_models_json, checked_steps_json, origin, source_node_id, created_at_ms, updated_at_ms, deleted_at_ms) VALUES (?,?,?,?,?,?,?,?,?,?,?,'[]','imported',?,?,?,0)`,
				tgt.localID, existingCluster.ID, newParent, order, role, pn.ChapterTitle, pn.ChapterTitle, pn.ChapterTitle, pn.StepNote, string(blkB), string(modB), srcID, created, syncStamp); err != nil {
				return nil, protocol.SyncPackResult{}, err
			}
			addedCount++
		}
	}

	mergedEnts := mergeEntityListsLossless(existingCluster.Entities, entities, true)
	entB, _ := json.Marshal(mergedEnts)
	existingCluster.Entities = mergedEnts
	existingCluster.UpdatedAtMS = syncStamp
	if _, err := tx.Exec(`UPDATE clusters SET entities_json = ?, updated_at_ms = ? WHERE id = ?`,
		string(entB), syncStamp, existingCluster.ID); err != nil {
		return nil, protocol.SyncPackResult{}, err
	}

	if err := tx.Commit(); err != nil {
		return nil, protocol.SyncPackResult{}, err
	}

	return &existingCluster, protocol.SyncPackResult{
		ClusterID:           existingCluster.ID,
		IsIncremental:       true,
		AddedNodes:          addedCount,
		UpdatedNodes:        updatedCount,
		PreservedLocal:      preservedLocalCount,
		PreservedCheckmarks: preservedCheckmarks,
	}, nil
}

// ListImportedPackStates builds a fast lookup map keyed by `source_pack_id` so the Explore Hub tab
// can display "一键拉取" vs "增量同步（有更新 · 保留本地追问）" vs "已归档 · 直达".
func (s *SQLiteStore) ListImportedPackStates() (map[string]protocol.ImportedPackState, error) {
	clusters, err := s.listActiveClusters()
	if err != nil {
		return nil, err
	}
	nodes, err := s.listActiveNodes()
	if err != nil {
		return nil, err
	}
	nodesByCluster := make(map[string][]protocol.NodeRecord)
	for _, n := range nodes {
		nodesByCluster[n.ClusterID] = append(nodesByCluster[n.ClusterID], n)
	}

	states := make(map[string]protocol.ImportedPackState)
	for _, c := range clusters {
		pid := strings.TrimSpace(c.SourcePackID)
		if pid == "" {
			continue
		}
		if _, already := states[pid]; already {
			continue // listActiveClusters is ordered by updated_at_ms DESC, so first is freshest
		}
		impCount := 0
		locCount := 0
		var maxImpUpd int64
		for _, n := range nodesByCluster[c.ID] {
			if n.Origin == protocol.OriginLocal {
				locCount++
			} else {
				impCount++
				if n.UpdatedAtMS > maxImpUpd {
					maxImpUpd = n.UpdatedAtMS
				}
			}
		}
		if maxImpUpd == 0 {
			maxImpUpd = c.UpdatedAtMS
		}
		states[pid] = protocol.ImportedPackState{
			SourcePackID:        pid,
			ClusterID:           c.ID,
			DomainGroup:         c.DomainGroup,
			ClusterTitle:        c.Title,
			ImportedNodeCount:   impCount,
			LocalBranchCount:    locCount,
			ImportedUpdatedAtMS: maxImpUpd,
		}
	}
	return states, nil
}

func (s *SQLiteStore) ListTrustedHubs() ([]protocol.TrustedHubRecord, error) {
	rows, err := s.db.Query(`SELECT hub_id, index_url, hub_title, maintainer, description, home_url, cached_index_json, last_synced_ms, added_at_ms FROM trusted_hubs ORDER BY added_at_ms ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []protocol.TrustedHubRecord{}
	for rows.Next() {
		var rec protocol.TrustedHubRecord
		var idxRaw string
		if err := rows.Scan(&rec.HubID, &rec.IndexURL, &rec.HubTitle, &rec.Maintainer, &rec.Description, &rec.HomeURL, &idxRaw, &rec.LastSyncedMS, &rec.AddedAtMS); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(idxRaw), &rec.CachedIndex)
		out = append(out, rec)
	}
	return out, nil
}

func (s *SQLiteStore) UpsertTrustedHub(hub protocol.TrustedHubRecord) error {
	hubID := strings.TrimSpace(hub.HubID)
	idxURL := strings.TrimSpace(hub.IndexURL)
	if hubID == "" || idxURL == "" {
		return errors.New("hub_id 与 index_url 不能为空")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().UnixMilli()
	addedAt := hub.AddedAtMS
	var existingAdded int64
	if err := s.db.QueryRow(`SELECT added_at_ms FROM trusted_hubs WHERE hub_id = ? OR index_url = ? LIMIT 1`, hubID, idxURL).Scan(&existingAdded); err == nil && existingAdded > 0 {
		addedAt = existingAdded
	}
	if addedAt <= 0 {
		addedAt = now
	}
	lastSynced := hub.LastSyncedMS
	if lastSynced <= 0 {
		lastSynced = now
	}
	idxB, _ := json.Marshal(hub.CachedIndex)
	// Remove any older row with same index_url if author changed hub_id
	_, _ = s.db.Exec(`DELETE FROM trusted_hubs WHERE index_url = ? AND hub_id <> ?`, idxURL, hubID)
	_, err := s.db.Exec(`INSERT OR REPLACE INTO trusted_hubs(hub_id, index_url, hub_title, maintainer, description, home_url, cached_index_json, last_synced_ms, added_at_ms) VALUES (?,?,?,?,?,?,?,?,?)`,
		hubID, idxURL, strings.TrimSpace(hub.HubTitle), strings.TrimSpace(hub.Maintainer), strings.TrimSpace(hub.Description), strings.TrimSpace(hub.HomeURL), string(idxB), lastSynced, addedAt)
	return err
}

func (s *SQLiteStore) DeleteTrustedHub(hubID string) error {
	hubID = strings.TrimSpace(hubID)
	if hubID == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec(`DELETE FROM trusted_hubs WHERE hub_id = ?`, hubID)
	return err
}
