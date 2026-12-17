// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package protocol

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

const (
	ProtocolVersion = "AnchorSeekProtocol/1.0"
	ContextSchema   = "AnchorSeekCtx/1.0"
	PackSchema      = "AnchorPack/1.0"
	HubSchema       = "AnchorHub/1.0"
	BackupSchema    = "AnchorBackup/1.0"
	SyncSchema      = "AnchorSync/1.0"

	ModeEco = "ECO" // 省钱模式: 本机直抓网页去噪 + 免费/包月/本地推理
	ModePro = "PRO" // 深搜模式: 官方原生内置联网引擎并发取证 + 二阶段归并

	BlockAnchorBanner     = "anchor_banner"
	BlockQuickVerdict     = "quick_verdict"
	BlockComparisonMatrix = "comparison_matrix"
	BlockStepPlaybook     = "step_playbook"
	BlockSources          = "sources"
	BlockMemoryDelta      = "memory_delta"

	RoleChapter = "CHAPTER"
	RoleBranch  = "BRANCH"

	OriginLocal    = "local"
	OriginImported = "imported"
)

// IsCoreVisualBlock returns true strictly for primary visible content cards on the canvas,
// excluding metadata/chrome blocks (anchor_banner, sources, memory_delta).
func IsCoreVisualBlock(blockType string) bool {
	switch blockType {
	case BlockQuickVerdict, BlockComparisonMatrix, BlockStepPlaybook:
		return true
	default:
		return false
	}
}

// NDJSONBlock represents a single streaming UI block or trailing memory_delta object.
type NDJSONBlock struct {
	Block string `json:"block"`

	// 1. anchor_banner fields
	Mode               string   `json:"mode,omitempty"`
	InheritedClusterID string   `json:"inherited_cluster_id,omitempty"`
	InheritedEntities  []string `json:"inherited_entities,omitempty"`
	Reason             string   `json:"reason,omitempty"`
	RawQuery           string   `json:"raw_q,omitempty"`
	RefinedQuery       string   `json:"refined_q,omitempty"`
	OfflineWarning     string   `json:"offline_warning,omitempty"`
	TimedOutModels     []string `json:"timed_out_models,omitempty"`

	// 2. quick_verdict fields
	Title   string     `json:"title,omitempty"`
	Summary string     `json:"summary,omitempty"`
	Facts   []FactItem `json:"facts,omitempty"`

	// 3. comparison_matrix fields (also handles cross-month historical comparison when IsAnchorDiff=true)
	IsAnchorDiff    bool        `json:"is_anchor_diff,omitempty"`
	LinkedClusterID string      `json:"linked_cluster_id,omitempty"`
	LinkReason      string      `json:"link_reason,omitempty"`
	Cols            []string    `json:"cols,omitempty"`
	Rows            []MatrixRow `json:"rows,omitempty"`

	// 4. step_playbook fields
	Steps    []PlaybookStep `json:"steps,omitempty"`
	Pitfalls []PitfallFAQ   `json:"pitfalls,omitempty"`

	// 5. sources fields
	Items []SourceItem `json:"items,omitempty"`

	// 6. memory_delta fields (consumed silently by local SQLite engine, never rendered as raw card)
	Keywords     []string       `json:"keywords,omitempty"`
	ClusterOp    string         `json:"cluster_op,omitempty"` // ATTACH_OR_CREATE | ISOLATED_SEED | LOCKED_BRANCH
	DomainGroup  string         `json:"domain_group,omitempty"`
	ClusterID    string         `json:"cluster_id,omitempty"`
	ClusterTitle string         `json:"cluster_title,omitempty"`
	ChapterTitle string         `json:"chapter_title,omitempty"`
	ParentNodeID *string        `json:"parent_node_id,omitempty"`
	NodeRole     string         `json:"node_role,omitempty"` // CHAPTER | BRANCH
	StepNote     string         `json:"step_note,omitempty"`
	Entities     []EntityDigest `json:"entities,omitempty"`
	PainPoints   []string       `json:"pain_points,omitempty"`
	ProfilePatch *ProfilePatch  `json:"profile_patch,omitempty"`
}

type FactItem struct {
	Key       string      `json:"k"`
	Val       string      `json:"v,omitempty"`
	Diff      []ModelDiff `json:"diff,omitempty"`
	SourceIDs []string    `json:"sids,omitempty"`
}

func (f *FactItem) UnmarshalJSON(data []byte) error {
	var raw struct {
		Key       string          `json:"k"`
		KeyAlt    string          `json:"key"`
		Label     string          `json:"label"`
		Val       json.RawMessage `json:"v"`
		ValAlt    json.RawMessage `json:"val"`
		ValueAlt  json.RawMessage `json:"value"`
		Diff      []ModelDiff     `json:"diff"`
		SourceIDs json.RawMessage `json:"sids"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	f.Key = firstNonBlankStr(raw.Key, raw.KeyAlt, raw.Label)
	vStr := coerceJSONScalarToString(raw.Val)
	if vStr == "" {
		vStr = coerceJSONScalarToString(raw.ValAlt)
	}
	if vStr == "" {
		vStr = coerceJSONScalarToString(raw.ValueAlt)
	}
	f.Val = vStr
	f.Diff = raw.Diff
	f.SourceIDs = coerceJSONStringSlice(raw.SourceIDs)
	return nil
}

type MatrixRow struct {
	Entity string                `json:"entity"`
	URL    string                `json:"url,omitempty"`
	Cells  map[string]MatrixCell `json:"cells"`
}

// UnmarshalJSON supports both canonical `{"entity":"...","url":"...","cells":{"col":{"val":"..."}}}`
// AND flat row objects emitted by LLMs such as `{"来源":"PMC6056082","类型":"临床综述","核心结论摘要":"..."}`
// so comparison tables never render blank `- | - | -` cells.
func (mr *MatrixRow) UnmarshalJSON(data []byte) error {
	var rawMap map[string]json.RawMessage
	if err := json.Unmarshal(data, &rawMap); err != nil {
		return err
	}
	mr.Cells = make(map[string]MatrixCell)

	if rawCells, ok := rawMap["cells"]; ok {
		var parsedCells map[string]MatrixCell
		if json.Unmarshal(rawCells, &parsedCells) == nil {
			for k, v := range parsedCells {
				mr.Cells[k] = v
			}
		}
	}

	entityKeys := []string{"entity", "name", "title", "option", "item", "scheme"}
	for _, ek := range entityKeys {
		if rawVal, ok := rawMap[ek]; ok {
			if s := strings.TrimSpace(coerceJSONScalarToString(rawVal)); s != "" {
				mr.Entity = s
				break
			}
		}
	}

	urlKeys := []string{"url", "link", "website"}
	for _, uk := range urlKeys {
		if rawVal, ok := rawMap[uk]; ok {
			if s := strings.TrimSpace(coerceJSONScalarToString(rawVal)); s != "" {
				mr.URL = s
				break
			}
		}
	}

	reserved := map[string]bool{
		"entity": true, "name": true, "title": true, "option": true, "item": true, "scheme": true,
		"url": true, "link": true, "website": true, "cells": true, "sids": true, "sid": true,
	}
	firstColFallbacks := []string{"来源", "方案", "标的", "项目", "行动名称", "名称", "平台", "产品"}
	for k, rawVal := range rawMap {
		if reserved[strings.ToLower(k)] {
			continue
		}
		if _, already := mr.Cells[k]; already {
			continue
		}
		var cell MatrixCell
		if json.Unmarshal(rawVal, &cell) == nil && (cell.Val != "" || len(cell.Diff) > 0) {
			mr.Cells[k] = cell
		}
	}

	if mr.Entity == "" {
		for _, fk := range firstColFallbacks {
			if c, ok := mr.Cells[fk]; ok && strings.TrimSpace(c.Val) != "" {
				mr.Entity = strings.TrimSpace(c.Val)
				break
			}
		}
	}
	return nil
}

// MatrixCell stays zero-clutter (`Val` only) when models agree, and expands `Diff`
// ONLY on Class-A factual/price/policy disagreements across models.
// Custom UnmarshalJSON tolerates null, shorthand scalar strings/numbers/booleans, and objects.
type MatrixCell struct {
	Val  string      `json:"val,omitempty"`
	Diff []ModelDiff `json:"diff,omitempty"`
}

func (mc *MatrixCell) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*mc = MatrixCell{}
		return nil
	}
	if trimmed[0] != '{' {
		*mc = MatrixCell{Val: coerceJSONScalarToString(trimmed)}
		return nil
	}
	var raw struct {
		Val     json.RawMessage `json:"val"`
		VAlt    json.RawMessage `json:"v"`
		Value   json.RawMessage `json:"value"`
		Text    json.RawMessage `json:"text"`
		Content json.RawMessage `json:"content"`
		Diff    []ModelDiff     `json:"diff"`
	}
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return err
	}
	valStr := coerceJSONScalarToString(raw.Val)
	for _, alt := range []json.RawMessage{raw.VAlt, raw.Value, raw.Text, raw.Content} {
		if valStr != "" {
			break
		}
		valStr = coerceJSONScalarToString(alt)
	}
	mc.Val = valStr
	mc.Diff = raw.Diff
	return nil
}

type ModelDiff struct {
	Model    string `json:"m"`
	Val      string `json:"v"`
	SourceID string `json:"sid,omitempty"`
	Quote    string `json:"quote,omitempty"`
	URL      string `json:"url,omitempty"`
}

func (md *ModelDiff) UnmarshalJSON(data []byte) error {
	var raw struct {
		Model    string          `json:"m"`
		Val      json.RawMessage `json:"v"`
		SourceID string          `json:"sid"`
		Quote    string          `json:"quote"`
		URL      string          `json:"url"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	md.Model = raw.Model
	md.Val = coerceJSONScalarToString(raw.Val)
	md.SourceID = raw.SourceID
	md.Quote = raw.Quote
	md.URL = raw.URL
	return nil
}

type PlaybookStep struct {
	No        int         `json:"no"`
	Name      string      `json:"name"`
	Action    string      `json:"act"`
	Params    []string    `json:"params,omitempty"`
	Diff      []ModelDiff `json:"diff,omitempty"`
	SourceIDs []string    `json:"sids,omitempty"`
}

func (ps *PlaybookStep) UnmarshalJSON(data []byte) error {
	var raw struct {
		No        json.RawMessage `json:"no"`
		Name      string          `json:"name"`
		Title     string          `json:"title"`
		Action    string          `json:"act"`
		ActionAlt string          `json:"action"`
		Desc      string          `json:"desc"`
		Params    json.RawMessage `json:"params"`
		Diff      []ModelDiff     `json:"diff"`
		SourceIDs json.RawMessage `json:"sids"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	ps.No = coerceJSONInt(raw.No)
	ps.Name = firstNonBlankStr(raw.Name, raw.Title)
	ps.Action = firstNonBlankStr(raw.Action, raw.ActionAlt, raw.Desc)
	ps.Params = coerceJSONStringSlice(raw.Params)
	ps.Diff = raw.Diff
	ps.SourceIDs = coerceJSONStringSlice(raw.SourceIDs)
	return nil
}

type PitfallFAQ struct {
	Level     string   `json:"level"` // FATAL | DESYNC | TIP
	Question  string   `json:"q"`
	Answer    string   `json:"a"`
	SourceIDs []string `json:"sids,omitempty"`
}

func (pf *PitfallFAQ) UnmarshalJSON(data []byte) error {
	var raw struct {
		Level     string          `json:"level"`
		Q         string          `json:"q"`
		Title     string          `json:"title"`
		Issue     string          `json:"issue"`
		A         string          `json:"a"`
		Desc      string          `json:"desc"`
		Solution  string          `json:"solution"`
		Content   string          `json:"content"`
		SourceIDs json.RawMessage `json:"sids"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	pf.Level = raw.Level
	pf.Question = firstNonBlankStr(raw.Q, raw.Title, raw.Issue)
	pf.Answer = firstNonBlankStr(raw.A, raw.Solution, raw.Desc, raw.Content)
	pf.SourceIDs = coerceJSONStringSlice(raw.SourceIDs)
	return nil
}

type SourceItem struct {
	ID     string   `json:"id"`
	Title  string   `json:"title"`
	URL    string   `json:"url"`
	Domain string   `json:"domain"`
	Via    []string `json:"via,omitempty"`
}

type EntityDigest struct {
	Name string `json:"name"`
	Memo string `json:"memo,omitempty"`
	URL  string `json:"url,omitempty"`
}

type ProfilePatch struct {
	SkillOrDomain string `json:"domain"`
	DepthHint     string `json:"depth_hint"`
	Confidence    int    `json:"confidence"` // 1..100; persisted to core slots only when >= 75 across sessions
}

// ContextEnvelope is the privacy-scoped (<1000 tokens) read-only envelope sent to LLMs.
// Strictly omits sensitive personal identity fields and omits unrelated cluster_ids!
type ContextEnvelope struct {
	Protocol        string          `json:"protocol"`
	Mode            string          `json:"mode"`
	UserDepthHint   string          `json:"user_depth_hint,omitempty"`
	ExistingDomains []string        `json:"existing_domains,omitempty"`
	ActiveViewFocus *ActiveFocus    `json:"active_view_focus,omitempty"`
	LongTermAnchors []AnchorCapsule `json:"long_term_anchors,omitempty"`
	PendingSeeds    []string        `json:"pending_seeds,omitempty"`
}

type ActiveFocus struct {
	DomainGroup        string   `json:"domain_group"`
	ClusterID          string   `json:"cluster_id"`
	ClusterTitle       string   `json:"cluster_title"`
	FocusedNodeID      string   `json:"focused_node_id,omitempty"`
	FocusedStepSummary string   `json:"focused_step_summary,omitempty"`
	KnownEntities      []string `json:"known_entities,omitempty"`
}

type AnchorCapsule struct {
	ID       string   `json:"id"`
	DaysAgo  int      `json:"days_ago"`
	Group    string   `json:"group"`
	Title    string   `json:"title"`
	Entities []string `json:"entities,omitempty"`
	Pains    []string `json:"pains,omitempty"`
}

// AnchorPack is the 100% privacy-sanitized shareable JSON & Dual-Soul PDF payload.
type AnchorPack struct {
	Schema           string           `json:"schema"`
	PackID           string           `json:"pack_id"`
	ForkedFromPackID string           `json:"forked_from_pack_id,omitempty"`
	ExportedAtMS     int64            `json:"exported_at_ms"`
	DomainGroup      string           `json:"domain_group"`
	ClusterTitle     string           `json:"cluster_title"`
	VerifiedModels   []string         `json:"verified_models,omitempty"`
	Nodes            []AnchorPackNode `json:"nodes"`
}

type AnchorPackNode struct {
	NodeID       string        `json:"node_id"`
	ParentNodeID *string       `json:"parent_node_id"`
	SortOrder    int           `json:"sort_order"`
	Role         string        `json:"role"` // CHAPTER | BRANCH
	ChapterTitle string        `json:"chapter_title"`
	StepNote     string        `json:"step_note,omitempty"`
	CreatedAtMS  int64         `json:"created_at_ms"`
	Blocks       []NDJSONBlock `json:"blocks"`
}

// HubIndex (`AnchorHub/1.0`) is a static decentralized JSON feed hosted on GitHub Raw,
// GitHub Pages, Cloudflare Pages, or any static CDN mirror without requiring any backend server.
type HubIndex struct {
	Schema      string         `json:"schema"` // "AnchorHub/1.0"
	HubID       string         `json:"hub_id"`
	HubTitle    string         `json:"hub_title"`
	Maintainer  string         `json:"maintainer,omitempty"`
	Description string         `json:"description,omitempty"`
	HomeURL     string         `json:"home_url,omitempty"`
	UpdatedAtMS int64          `json:"updated_at_ms"`
	Packs       []HubPackEntry `json:"packs"`
}

// HubPackEntry describes a single shareable `.anchor.json` playbook inside a static HubIndex.
type HubPackEntry struct {
	PackID         string   `json:"pack_id"`
	DomainGroup    string   `json:"domain_group"`
	ClusterTitle   string   `json:"cluster_title"`
	Summary        string   `json:"summary,omitempty"`
	Tags           []string `json:"tags,omitempty"`
	VerifiedModels []string `json:"verified_models,omitempty"`
	NodeCount      int      `json:"node_count"`
	UpdatedAtMS    int64    `json:"updated_at_ms"`
	PackURL        string   `json:"pack_url"` // relative (e.g. "./packs/foo.anchor.json") or absolute https:// URL
	SHA256         string   `json:"sha256,omitempty"`
}

// TrustedHubRecord persists a user-subscribed static Hub URL locally in SQLite (`trusted_hubs`).
type TrustedHubRecord struct {
	HubID        string   `json:"hub_id"`
	IndexURL     string   `json:"index_url"`
	HubTitle     string   `json:"hub_title"`
	Maintainer   string   `json:"maintainer,omitempty"`
	Description  string   `json:"description,omitempty"`
	HomeURL      string   `json:"home_url,omitempty"`
	CachedIndex  HubIndex `json:"cached_index"`
	LastSyncedMS int64    `json:"last_synced_ms"`
	AddedAtMS    int64    `json:"added_at_ms"`
}

// ImportedPackState summarizes local archive & incremental-update status for a remote `pack_id`.
type ImportedPackState struct {
	SourcePackID        string `json:"source_pack_id"`
	ClusterID           string `json:"cluster_id"`
	DomainGroup         string `json:"domain_group"`
	ClusterTitle        string `json:"cluster_title"`
	ImportedNodeCount   int    `json:"imported_node_count"`
	LocalBranchCount    int    `json:"local_branch_count"`
	ImportedUpdatedAtMS int64  `json:"imported_updated_at_ms"`
}

// SyncPackResult reports non-destructive pull / incremental sync counts back to the UI.
type SyncPackResult struct {
	ClusterID           string `json:"cluster_id"`
	IsIncremental       bool   `json:"is_incremental"`
	AddedNodes          int    `json:"added_nodes"`
	UpdatedNodes        int    `json:"updated_nodes"`
	PreservedLocal      int    `json:"preserved_local"`
	PreservedCheckmarks int    `json:"preserved_checkmarks"`
}

// PrivateFullBackup is strictly for personal migration/cold backup and carries a non-shareable header.
type PrivateFullBackup struct {
	Schema       string          `json:"schema"`
	ScopeWarning string          `json:"scope"` // "PRIVATE_DO_NOT_SHARE"
	ExportedAtMS int64           `json:"exported_at_ms"`
	Clusters     []ClusterRecord `json:"clusters"`
	Nodes        []NodeRecord    `json:"nodes"`
	Profile      ProfileState    `json:"profile"`
}

// Database & LAN Sync Domain Records (ULID + updated_at_ms + deleted_at_ms tombstones)

type ClusterRecord struct {
	ID           string         `json:"id"`
	DomainGroup  string         `json:"domain_group"`
	Title        string         `json:"title"`
	Entities     []EntityDigest `json:"entities"`
	PainPoints   []string       `json:"pain_points"`
	Origin       string         `json:"origin"` // local | imported
	SourcePackID string         `json:"source_pack_id,omitempty"`
	CreatedAtMS  int64          `json:"created_at_ms"`
	UpdatedAtMS  int64          `json:"updated_at_ms"`
	DeletedAtMS  int64          `json:"deleted_at_ms"`
}

type NodeRecord struct {
	ID             string        `json:"id"`
	ClusterID      string        `json:"cluster_id"`
	ParentNodeID   *string       `json:"parent_node_id"`
	SortOrder      int           `json:"sort_order"`
	Role           string        `json:"role"` // CHAPTER | BRANCH
	RawQuery       string        `json:"raw_query"`
	RefinedQuery   string        `json:"refined_query"`
	ChapterTitle   string        `json:"chapter_title"`
	StepNote       string        `json:"step_note"`
	Blocks         []NDJSONBlock `json:"blocks"`
	VerifiedModels []string      `json:"verified_models"`
	CheckedSteps   []int         `json:"checked_steps,omitempty"`
	Origin         string        `json:"origin"` // local | imported
	SourceNodeID   string        `json:"source_node_id,omitempty"`
	CreatedAtMS    int64         `json:"created_at_ms"`
	UpdatedAtMS    int64         `json:"updated_at_ms"`
	DeletedAtMS    int64         `json:"deleted_at_ms"`
}

// ProfileState implements the 3-slot O(1) bounded rolling memory.
type ProfileState struct {
	Version      int64      `json:"version"`
	CoreSlots    []CoreSlot `json:"core_slots"`    // High-threshold stable technical/domain depth
	PendingSeeds []string   `json:"pending_seeds"` // Bounded 20-keyword FIFO buffer
	UpdatedAtMS  int64      `json:"updated_at_ms"`
}

type CoreSlot struct {
	Domain     string `json:"domain"`
	DepthHint  string `json:"depth_hint"`
	HitCount   int    `json:"hit_count"`
	Confidence int    `json:"confidence"`
	Locked     bool   `json:"locked"`
}

const (
	DefaultProviderTimeoutSec = 180
	MinProviderTimeoutSec     = 30
	MaxProviderTimeoutSec     = 600
)

func NormalizeTimeoutSec(sec int) int {
	if sec <= 0 {
		return DefaultProviderTimeoutSec
	}
	if sec < MinProviderTimeoutSec {
		return MinProviderTimeoutSec
	}
	if sec > MaxProviderTimeoutSec {
		return MaxProviderTimeoutSec
	}
	return sec
}

type ProviderConfig struct {
	ProviderID    string `json:"provider_id"`
	DisplayName   string `json:"display_name"`
	OfficialURL   string `json:"official_url"`
	ModelID       string `json:"model_id"`
	APIKey        string `json:"api_key,omitempty"`
	TimeoutSec    int    `json:"timeout_sec,omitempty"`
	HasNativeWeb  bool   `json:"has_native_web"`
	IsFreeZero    bool   `json:"is_free_zero"`
	Enabled       bool   `json:"enabled"`
	IsAdjudicator bool   `json:"is_adjudicator"`
	UpdatedAtMS   int64  `json:"updated_at_ms"`
}

func (p ProviderConfig) EffectiveTimeoutSec() int {
	return NormalizeTimeoutSec(p.TimeoutSec)
}

type SyncPayload struct {
	Schema     string           `json:"schema"`
	DeviceID   string           `json:"device_id"`
	DeviceName string           `json:"device_name"`
	ForceClone bool             `json:"force_clone"`
	SentAtMS   int64            `json:"sent_at_ms"`
	Providers  []ProviderConfig `json:"providers,omitempty"`
	Clusters   []ClusterRecord  `json:"clusters"`
	Nodes      []NodeRecord     `json:"nodes"`
	Profile    ProfileState     `json:"profile"`
}

func MustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func firstNonBlankStr(vals ...string) string {
	for _, s := range vals {
		if t := strings.TrimSpace(s); t != "" {
			return t
		}
	}
	return ""
}

func coerceJSONScalarToString(raw json.RawMessage) string {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || bytes.Equal(t, []byte("null")) {
		return ""
	}
	if t[0] == '"' {
		var s string
		if json.Unmarshal(t, &s) == nil {
			return s
		}
	}
	var num json.Number
	dec := json.NewDecoder(bytes.NewReader(t))
	dec.UseNumber()
	var anyVal any
	if err := dec.Decode(&anyVal); err == nil {
		switch v := anyVal.(type) {
		case string:
			return v
		case json.Number:
			num = v
			return num.String()
		case bool:
			if v {
				return "true"
			}
			return "false"
		}
	}
	return strings.Trim(string(t), `"`)
}

func coerceJSONInt(raw json.RawMessage) int {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || bytes.Equal(t, []byte("null")) {
		return 0
	}
	var iv int
	if json.Unmarshal(t, &iv) == nil {
		return iv
	}
	var sv string
	if json.Unmarshal(t, &sv) == nil {
		sv = strings.TrimSpace(sv)
		if n, err := strconv.Atoi(sv); err == nil {
			return n
		}
	}
	var fv float64
	if json.Unmarshal(t, &fv) == nil {
		return int(fv)
	}
	return 0
}

func coerceJSONStringSlice(raw json.RawMessage) []string {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || bytes.Equal(t, []byte("null")) {
		return nil
	}
	if t[0] == '[' {
		var arr []json.RawMessage
		if json.Unmarshal(t, &arr) == nil {
			var out []string
			for _, elem := range arr {
				s := coerceJSONScalarToString(elem)
				if s != "" {
					out = append(out, s)
				}
			}
			return out
		}
	}
	s := coerceJSONScalarToString(t)
	if s != "" {
		return []string{fmt.Sprintf("%s", s)}
	}
	return nil
}
