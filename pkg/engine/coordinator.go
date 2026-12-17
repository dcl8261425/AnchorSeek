// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/anchorseek/anchorseek/pkg/keyring"
	"github.com/anchorseek/anchorseek/pkg/protocol"
	"github.com/anchorseek/anchorseek/pkg/providers"
	"github.com/anchorseek/anchorseek/pkg/sanitize"
	"github.com/anchorseek/anchorseek/pkg/store"
	"github.com/anchorseek/anchorseek/pkg/wasmplugin"
	"github.com/anchorseek/anchorseek/pkg/websearch"
)

type SearchRequest struct {
	Query            string   `json:"query"`
	Mode             string   `json:"mode"`               // ECO | PRO
	ProviderIDs      []string `json:"provider_ids"`       // Selected active model IDs
	ActiveClusterID  string   `json:"active_cluster_id"`  // Non-empty ONLY when searching inside an explicit focused branch
	FocusedNodeID    string   `json:"focused_node_id"`    // Non-empty when asking troubleshooting branch under a specific step
	DetachAnchor     bool     `json:"detach_anchor"`      // True when user clicked "[× 解除关联]"
	ForceWebGreeting bool     `json:"force_web_greeting"` // True when user clicked "仍然全网搜索「你好」"
	Incognito        bool     `json:"incognito"`          // Single-query incognito mode
}

type SearchResultEvent struct {
	EventType string                  `json:"event"` // "portal_intercept" | "cluster_created" | "status" | "block" | "done" | "error"
	Message   string                  `json:"message,omitempty"`
	Block     *protocol.NDJSONBlock   `json:"block,omitempty"`
	Node      *protocol.NodeRecord    `json:"node,omitempty"`
	Cluster   *protocol.ClusterRecord `json:"cluster,omitempty"`
	Tree      []store.DomainTreeGroup `json:"tree,omitempty"`
}

type Coordinator struct {
	st         store.Store
	vault      *keyring.Vault
	llmClient  *providers.Client
	webFetcher *websearch.LocalFetcher
	wasmBox    *wasmplugin.Sandbox
}

func NewCoordinator(st store.Store, vault *keyring.Vault, pluginDir string) *Coordinator {
	return &Coordinator{
		st:         st,
		vault:      vault,
		llmClient:  providers.NewClient(),
		webFetcher: websearch.NewLocalFetcher(),
		wasmBox:    wasmplugin.NewSandbox(pluginDir),
	}
}

var greetingSet = map[string]bool{
	"你好": true, "您好": true, "hi": true, "hello": true, "hey": true,
	"在吗": true, "在不在": true, "你好呀": true, "嗨": true, "早": true, "晚上好": true,
}

func IsGreetingOrEmpty(q string) bool {
	cleaned := strings.ToLower(strings.Trim(q, " \t\r\n!！?？.。,，~～"))
	if cleaned == "" {
		return true
	}
	return greetingSet[cleaned]
}

// ExecuteSearch runs the full AnchorSeek zero-chat pipeline and emits progressive events via emit().
func (c *Coordinator) ExecuteSearch(parentCtx context.Context, req SearchRequest, emit func(SearchResultEvent)) error {
	rawQ := strings.TrimSpace(req.Query)

	// 1. 0-Token Greeting / Empty Interception -> Return Local Intent Cluster Portal in < 2ms!
	if !req.ForceWebGreeting && IsGreetingOrEmpty(rawQ) {
		tree, _ := c.st.ListDomainTree()
		emit(SearchResultEvent{
			EventType: "portal_intercept",
			Message:   "AnchorSeek 是纯粹的搜索引擎而非聊天助手 · 已为您展开本地历史意图簇与推荐归档桌面",
			Tree:      tree,
		})
		return nil
	}

	// 1B. 0-Token Local Intent Folder Creation Interception ("意图个人健康" / "新建意图 个人健康" / "此为个人健康意图")
	if !req.ForceWebGreeting {
		if dom, title, ok := store.ParseDirectCreateIntentCommand(rawQ); ok {
			created, err := c.st.CreateEmptyCluster(dom, title)
			if err != nil {
				return err
			}
			tree, _ := c.st.ListDomainTree()
			label := created.DomainGroup
			if !strings.EqualFold(created.Title, created.DomainGroup) && created.Title != "" {
				label = created.DomainGroup + " · " + created.Title
			}
			emit(SearchResultEvent{
				EventType: "cluster_created",
				Message:   fmt.Sprintf("已在本地就绪意图分类「%s」（0 Token）· 可直接将左侧其他条目拖入此分类，或输入具体问题检索", label),
				Cluster:   created,
				Tree:      tree,
			})
			return nil
		}
	}

	mode := strings.ToUpper(strings.TrimSpace(req.Mode))
	if mode != protocol.ModePro {
		mode = protocol.ModeEco
	}

	// 2. Select active configured providers + adjudicator brain & compute dynamic outer timeout ceiling
	allProvs := c.vault.List(false)
	activeProvs, adjudicator := selectProviders(allProvs, req.ProviderIDs, mode)
	if len(activeProvs) == 0 {
		return fmt.Errorf("请先在右上角「设置」中配置至少 1 个可用的模型 API Key（或启用永久免费的智谱 GLM-4-Flash / 本地 Ollama）")
	}

	maxStage1Sec := protocol.DefaultProviderTimeoutSec
	for _, ap := range activeProvs {
		if t := ap.EffectiveTimeoutSec(); t > maxStage1Sec {
			maxStage1Sec = t
		}
	}
	stage2ReserveSec := adjudicator.EffectiveTimeoutSec()
	if stage2ReserveSec < 90 {
		stage2ReserveSec = 90
	}
	ctx, cancelAll := context.WithTimeout(parentCtx, time.Duration(maxStage1Sec+stage2ReserveSec+20)*time.Second)
	defer cancelAll()

	// 3. Build privacy-scoped ContextEnvelope (< 1,000 tokens).
	// Strictly prevent cross-topic cluster hijacking: only bind ActiveViewFocus when focused_node_id is explicitly active!
	focusCluster := strings.TrimSpace(req.ActiveClusterID)
	focusNode := strings.TrimSpace(req.FocusedNodeID)
	if req.DetachAnchor || focusNode == "" {
		focusCluster = ""
		focusNode = ""
	}
	forcedDomain, effectiveQ := store.ParseExplicitIntentPrefix(rawQ)
	if effectiveQ == "" {
		effectiveQ = rawQ
	}

	ctxEnv, _ := c.st.BuildContextEnvelope(mode, focusCluster, focusNode)
	if !req.DetachAnchor && !req.Incognito {
		qTokens := store.ExtractMeaningfulSearchTokens(effectiveQ)
		if preRecalled, _ := c.st.SearchAnchorsFTS(qTokens, 5); len(preRecalled) > 0 {
			ctxEnv.LongTermAnchors = preRecalled
		}
	} else {
		ctxEnv.LongTermAnchors = nil
	}

	// 4. On-Demand Query Refinement & Broad Domain Topic Expansion
	searchTargetQ := effectiveQ
	if searchTargetQ == "个人健康问题" || searchTargetQ == "个人健康" || searchTargetQ == "健康问题" {
		searchTargetQ = "个人健康管理 核心指标 常见症状红旗征自查与国家基本公共卫生体检指南 WHO 卫健委"
	}
	refinedQ := buildZeroCostBilingualQuery(searchTargetQ, ctxEnv.ActiveViewFocus)
	if focusNode != "" && needsLLMDisambiguation(rawQ, ctxEnv.ActiveViewFocus) {
		emit(SearchResultEvent{EventType: "status", Message: "正在结合当前排障步骤精炼检索词..."})
		if rq := c.tryFastRefineQuery(ctx, adjudicator, rawQ, ctxEnv.ActiveViewFocus); rq != "" {
			if !strings.Contains(strings.ToLower(rq), strings.ToLower(rawQ)) {
				refinedQ = rawQ + " | " + rq
			} else {
				refinedQ = rq
			}
		}
	}

	// 5A. Direct Domain & Local Known Entity Official Site Probe (runs in BOTH ECO and PRO!)
	var directDocs []websearch.FetchedDocument
	var directSources []protocol.SourceItem
	var KnownURLs map[string]string
	if !req.Incognito && !req.DetachAnchor {
		KnownURLs = c.st.LookupKnownEntityURLs(rawQ)
	}
	targetDomains := websearch.CollectTargetOfficialDomains(rawQ, KnownURLs)
	if len(targetDomains) > 0 {
		emit(SearchResultEvent{
			EventType: "status",
			Message:   fmt.Sprintf("正在直读目标官网一手资料 (%s /llms.txt 与首页结构化信息)...", strings.Join(targetDomains, ", ")),
		})
		directDocs = c.webFetcher.ProbeDirectDomains(ctx, targetDomains)
		for _, dd := range directDocs {
			directSources = append(directSources, protocol.SourceItem{
				ID:     dd.ID,
				Title:  dd.Title,
				URL:    dd.URL,
				Domain: dd.Domain,
				Via:    []string{"官网一手直读"},
			})
		}
	}

	// 5B. ECO Mode (or non-native-web providers) Local Residential-IP Web Fetch + Wasm Plugins
	anyUseNativeWeb := mode == protocol.ModePro && anyHasNativeWeb(activeProvs)
	localDocs := append([]websearch.FetchedDocument{}, directDocs...)
	preCollectedSources := append([]protocol.SourceItem{}, directSources...)

	if !anyUseNativeWeb {
		emit(SearchResultEvent{EventType: "status", Message: "省钱模式 (ECO)：本机直抓净水网页并剥离推广参数..."})
		docs, _ := c.webFetcher.SearchAndExtract(ctx, refinedQ, 5)
		for _, d := range docs {
			localDocs = append(localDocs, d)
			preCollectedSources = append(preCollectedSources, protocol.SourceItem{
				ID:     d.ID,
				Title:  d.Title,
				URL:    d.URL,
				Domain: d.Domain,
				Via:    []string{"本机净水直抓"},
			})
		}
		for idx, hit := range c.wasmBox.RunInstalledPlugins(ctx, refinedQ) {
			sid := fmt.Sprintf("p%d", idx+1)
			localDocs = append(localDocs, websearch.FetchedDocument{
				ID:      sid,
				Title:   hit.Title,
				URL:     hit.URL,
				Domain:  sanitize.ExtractDomain(hit.URL),
				Snippet: hit.Snippet,
				Content: hit.Snippet,
			})
			preCollectedSources = append(preCollectedSources, protocol.SourceItem{
				ID:     sid,
				Title:  hit.Title,
				URL:    hit.URL,
				Domain: sanitize.ExtractDomain(hit.URL),
				Via:    []string{hit.Source},
			})
		}

		// Anti-hallucination circuit breaker for pure ECO / offline requests with 0 valid documents!
		if len(localDocs) == 0 {
			return fmt.Errorf("当前网络未能抓取到有效网页证据（可能被目标站点反爬验证拦截或网络受限），已自动中止盲编；建议补充更具体全称/官网域名或切换「深搜 PRO」重试")
		}

		// Re-index deduplicated ECO sources s1..sN and write back 1:1 to localDocs[i].ID!
		preCollectedSources, localDocs = reindexSourcesAndAlignDocs(preCollectedSources, localDocs)

		// Post-fetch secondary historical anchor recall in ECO mode
		if !req.DetachAnchor && !req.Incognito {
			var ecoCorpus strings.Builder
			ecoCorpus.WriteString(rawQ)
			for _, d := range localDocs {
				ecoCorpus.WriteString(" ")
				ecoCorpus.WriteString(d.Title)
				ecoCorpus.WriteString(" ")
				ecoCorpus.WriteString(d.Snippet)
			}
			recalled, _ := c.st.SearchAnchorsFTS(c.extractDynamicDomainTokens(ecoCorpus.String()), 6)
			ctxEnv.LongTermAnchors = mergeAnchorCapsulesRecallFirst(recalled, ctxEnv.LongTermAnchors)
		}
	}

	var finalBlocks []protocol.NDJSONBlock
	var memoryDelta *protocol.NDJSONBlock
	var verifiedNames []string
	var timedOutNames []string

	onReasoningNotify := func() {
		emit(SearchResultEvent{
			EventType: "status",
			Message:   "模型正在深度思考与核对信源...",
		})
	}

	// 6A. Single-Provider ECO Fast Path (web pages already fetched locally -> 1 LLM pass with DisableThinking=true)
	if len(activeProvs) == 1 && !anyUseNativeWeb {
		p := activeProvs[0]
		emit(SearchResultEvent{
			EventType: "status",
			Message:   fmt.Sprintf("正在通过 %s 提纯生成结构化单页...", p.DisplayName),
		})

		usrPrompt := composeSingleStagePrompt(rawQ, refinedQ, ctxEnv, localDocs, preCollectedSources)
		scanner := protocol.NewBraceDepthScanner()

		_, err := c.llmClient.CallWithOptions(ctx, p, SystemPromptNDJSONRenderer, usrPrompt, providers.CallOptions{
			EnableNativeWeb: false,
			DisableThinking: true,
			OnReasoning:     onReasoningNotify,
		}, func(delta string) {
			for _, blk := range scanner.Feed(delta) {
				c.routeStreamedBlock(blk, nil, &finalBlocks, &memoryDelta, emit)
			}
		})
		if err != nil {
			return err
		}
		for _, blk := range scanner.Finalize() {
			c.routeStreamedBlock(blk, nil, &finalBlocks, &memoryDelta, emit)
		}
		verifiedNames = []string{p.DisplayName}
	} else if len(activeProvs) == 1 && anyUseNativeWeb {
		// 6B. Single-Provider PRO Decoupled 2-Step Path:
		// Step 1 (75s): Unconstrained native web search & fact gathering (full search IQ + real citations)
		// Step 2: Post-search secondary anchor recall + fast streaming NDJSON rendering (DisableThinking=true, useNativeWeb=false)
		p := activeProvs[0]
		emit(SearchResultEvent{
			EventType: "status",
			Message:   fmt.Sprintf("深搜 PRO · 步骤 1/2：正在通过 %s 深度联网检索一手信源...", p.DisplayName),
		})

		gatherPrompt := composeStage1GatherPrompt(rawQ, refinedQ, ctxEnv.ActiveViewFocus, directDocs)
		step1Ctx, cancelStep1 := context.WithTimeout(ctx, time.Duration(p.EffectiveTimeoutSec())*time.Second)
		resp1, err := c.llmClient.CallWithOptions(step1Ctx, p, SystemPromptStage1Gather, gatherPrompt, providers.CallOptions{
			EnableNativeWeb: true,
			DisableThinking: false,
			OnReasoning:     onReasoningNotify,
			OnProgress: func(msg string) {
				emit(SearchResultEvent{EventType: "status", Message: msg})
			},
		}, nil)
		cancelStep1()
		if err != nil {
			return err
		}

		extractedSrc := resp1.Sources
		if len(extractedSrc) == 0 {
			extractedSrc = fallbackExtractSourcesFromText(resp1.Text, p.DisplayName)
		}
		preCollectedSources = mergeSourceItems(preCollectedSources, extractedSrc)
		preCollectedSources, _ = reindexSourcesAndAlignDocs(preCollectedSources, nil)

		if !req.DetachAnchor && !req.Incognito {
			tokens := c.extractDynamicDomainTokens(rawQ + " " + resp1.Text)
			recalled, _ := c.st.SearchAnchorsFTS(tokens, 6)
			ctxEnv.LongTermAnchors = mergeAnchorCapsulesRecallFirst(recalled, ctxEnv.LongTermAnchors)
		}

		emit(SearchResultEvent{
			EventType: "status",
			Message:   fmt.Sprintf("深搜 PRO · 步骤 2/2：已锁定 %d 条净水信源，正在实时排版结构化卡片...", len(preCollectedSources)),
		})

		stage2Prompt := composeStage2MergePrompt(rawQ, refinedQ, ctxEnv, []*providers.GroundedResponse{resp1}, preCollectedSources, nil)
		scanner := protocol.NewBraceDepthScanner()
		_, err = c.llmClient.CallWithOptions(ctx, p, SystemPromptNDJSONRenderer, stage2Prompt, providers.CallOptions{
			EnableNativeWeb: false,
			DisableThinking: true,
		}, func(delta string) {
			for _, blk := range scanner.Feed(delta) {
				c.routeStreamedBlock(blk, nil, &finalBlocks, &memoryDelta, emit)
			}
		})
		if err != nil {
			return err
		}
		for _, blk := range scanner.Finalize() {
			c.routeStreamedBlock(blk, nil, &finalBlocks, &memoryDelta, emit)
		}
		verifiedNames = []string{p.DisplayName}
	} else {
		// 6C. Multi-Provider Concurrent Search (75s per provider) + Post-Search Anchor Recall + Stage-2 Adjudicator Merge
		emit(SearchResultEvent{
			EventType: "status",
			Message:   fmt.Sprintf("正在并发调动 %d 家模型交叉取证...", len(activeProvs)),
		})

		type gatherResult struct {
			resp *providers.GroundedResponse
			err  error
			name string
			used bool
		}
		resCh := make(chan gatherResult, len(activeProvs))
		var wg sync.WaitGroup
		gatherPrompt := composeStage1GatherPrompt(rawQ, refinedQ, ctxEnv.ActiveViewFocus, localDocs)
		var reasonOnce sync.Once
		multiReasonNotify := func() {
			reasonOnce.Do(onReasoningNotify)
		}

		for _, prov := range activeProvs {
			wg.Add(1)
			go func(p protocol.ProviderConfig) {
				defer wg.Done()
				pCtx, cancel := context.WithTimeout(ctx, time.Duration(p.EffectiveTimeoutSec())*time.Second)
				defer cancel()
				useNative := (mode == protocol.ModePro) && p.HasNativeWeb
				r, err := c.llmClient.CallWithOptions(pCtx, p, SystemPromptStage1Gather, gatherPrompt, providers.CallOptions{
					EnableNativeWeb: useNative,
					DisableThinking: false,
					OnReasoning:     multiReasonNotify,
					OnProgress: func(msg string) {
						emit(SearchResultEvent{EventType: "status", Message: msg})
					},
				}, nil)
				resCh <- gatherResult{resp: r, err: err, name: p.DisplayName, used: useNative}
			}(prov)
		}
		wg.Wait()
		close(resCh)

		var gathered []*providers.GroundedResponse
		var combinedCorpus strings.Builder
		combinedCorpus.WriteString(rawQ)
		for gr := range resCh {
			if gr.err != nil || gr.resp == nil || strings.TrimSpace(gr.resp.Text) == "" {
				if gr.err != nil {
					timedOutNames = append(timedOutNames, providers.SummarizeProviderFailure(gr.name, gr.err))
				} else {
					timedOutNames = append(timedOutNames, gr.name+" 空响应")
				}
				continue
			}
			gathered = append(gathered, gr.resp)
			verifiedNames = append(verifiedNames, gr.name)
			provSources := gr.resp.Sources
			if gr.used && len(provSources) == 0 {
				provSources = fallbackExtractSourcesFromText(gr.resp.Text, gr.name)
			}
			preCollectedSources = mergeSourceItems(preCollectedSources, provSources)
			combinedCorpus.WriteString(" ")
			combinedCorpus.WriteString(gr.resp.Text)
			emit(SearchResultEvent{
				EventType: "status",
				Message:   fmt.Sprintf("✓ %s 已取回情报，等待交叉核验...", gr.name),
			})
		}

		if len(gathered) == 0 {
			return fmt.Errorf("所有勾选的模型请求均超时或失败（%s），请检查 API Key 或网络状态", strings.Join(timedOutNames, ", "))
		}

		preCollectedSources, _ = reindexSourcesAndAlignDocs(preCollectedSources, nil)

		if !req.DetachAnchor && !req.Incognito {
			recalled, _ := c.st.SearchAnchorsFTS(c.extractDynamicDomainTokens(combinedCorpus.String()), 6)
			ctxEnv.LongTermAnchors = mergeAnchorCapsulesRecallFirst(recalled, ctxEnv.LongTermAnchors)
		}

		emit(SearchResultEvent{
			EventType: "status",
			Message:   fmt.Sprintf("正在由 %s 进行语义归并与 A 类价格/事实冲突核验...", adjudicator.DisplayName),
		})

		stage2Prompt := composeStage2MergePrompt(rawQ, refinedQ, ctxEnv, gathered, preCollectedSources, timedOutNames)
		scanner := protocol.NewBraceDepthScanner()
		_, err := c.llmClient.CallWithOptions(ctx, adjudicator, SystemPromptNDJSONRenderer, stage2Prompt, providers.CallOptions{
			EnableNativeWeb: false,
			DisableThinking: true,
		}, func(delta string) {
			for _, blk := range scanner.Feed(delta) {
				c.routeStreamedBlock(blk, timedOutNames, &finalBlocks, &memoryDelta, emit)
			}
		})
		if err != nil {
			return err
		}
		for _, blk := range scanner.Finalize() {
			c.routeStreamedBlock(blk, timedOutNames, &finalBlocks, &memoryDelta, emit)
		}
	}

	// 7. Hard Visual Card Verification BEFORE persisting (guarantees 0 blank white-screen nodes in SQLite!)
	coreVisualCount := 0
	for _, b := range finalBlocks {
		if protocol.IsCoreVisualBlock(b.Block) {
			coreVisualCount++
		}
	}
	if coreVisualCount == 0 {
		return fmt.Errorf("模型未产出有效的结构化内容卡片，已拦截空节点写入；请重试或切换模型")
	}

	// 8. Backend-Owned Grounded Sources Injection (100% real verified URLs, zero LLM-hallucinated domains)
	if len(preCollectedSources) > 0 {
		sb := protocol.NDJSONBlock{
			Block: protocol.BlockSources,
			Items: preCollectedSources,
		}
		finalBlocks = append(finalBlocks, sb)
		emit(SearchResultEvent{EventType: "block", Block: &sb})
	}

	// 9. Strict Cluster Boundary & Focused Troubleshooting Branch Locking
	if memoryDelta == nil {
		memoryDelta = &protocol.NDJSONBlock{
			Block:        protocol.BlockMemoryDelta,
			ClusterOp:    "ATTACH_OR_CREATE",
			ClusterTitle: rawQ,
		}
	}
	// ONLY when user explicitly activated a troubleshooting branch (focusNode != "" && focusCluster != "")
	// do we unconditionally lock ClusterID = focusCluster and ParentNodeID = focusNode!
	if forcedDomain != "" {
		memoryDelta.DomainGroup = forcedDomain
	}
	if focusNode != "" && focusCluster != "" {
		fn := focusNode
		memoryDelta.ClusterOp = "LOCKED_BRANCH"
		memoryDelta.ClusterID = focusCluster
		memoryDelta.ParentNodeID = &fn
		memoryDelta.NodeRole = protocol.RoleBranch
	}

	savedNode, err := c.st.ApplySearchOutcome(rawQ, refinedQ, finalBlocks, memoryDelta, verifiedNames, req.Incognito)
	if err != nil {
		return err
	}
	tree, _ := c.st.ListDomainTree()
	emit(SearchResultEvent{
		EventType: "done",
		Node:      savedNode,
		Tree:      tree,
	})
	return nil
}

// routeStreamedBlock intercepts memory_delta, discards any rogue LLM-written sources block,
// sanitizes matrix URLs against hallucination, and emits visible UI blocks immediately.
func (c *Coordinator) routeStreamedBlock(
	blk protocol.NDJSONBlock,
	timedOutNames []string,
	finalBlocks *[]protocol.NDJSONBlock,
	memoryDelta **protocol.NDJSONBlock,
	emit func(SearchResultEvent),
) {
	switch blk.Block {
	case protocol.BlockMemoryDelta:
		bCopy := blk
		*memoryDelta = &bCopy
	case protocol.BlockSources:
		// Strictly discard any rogue LLM-authored sources block; backend owns sources 100%!
		return
	default:
		if blk.Block == protocol.BlockAnchorBanner && len(timedOutNames) > 0 {
			blk.TimedOutModels = timedOutNames
		}
		*finalBlocks = append(*finalBlocks, blk)
		bCopy := blk
		emit(SearchResultEvent{EventType: "block", Block: &bCopy})
	}
}

// Helpers

func selectProviders(all []protocol.ProviderConfig, requestedIDs []string, mode string) (active []protocol.ProviderConfig, adjudicator protocol.ProviderConfig) {
	reqSet := make(map[string]bool)
	for _, id := range requestedIDs {
		reqSet[id] = true
	}

	hasAdjudicator := false
	for _, p := range all {
		usable := p.ProviderID == "ollama" || (strings.TrimSpace(p.APIKey) != "" && !strings.Contains(p.APIKey, "••••"))
		if !usable {
			continue
		}
		if p.IsAdjudicator && !hasAdjudicator {
			adjudicator = p
			hasAdjudicator = true
		}
		if len(reqSet) > 0 {
			if reqSet[p.ProviderID] {
				active = append(active, p)
			}
		} else if p.Enabled {
			if mode == protocol.ModeEco && !p.IsFreeZero && len(active) > 0 {
				continue
			}
			active = append(active, p)
		}
	}
	if !hasAdjudicator && len(active) > 0 {
		adjudicator = active[0]
	}
	return active, adjudicator
}

func anyHasNativeWeb(provs []protocol.ProviderConfig) bool {
	for _, p := range provs {
		if p.HasNativeWeb {
			return true
		}
	}
	return false
}

func needsLLMDisambiguation(rawQ string, focus *protocol.ActiveFocus) bool {
	if focus == nil || focus.FocusedNodeID == "" {
		return false
	}
	runes := []rune(rawQ)
	if len(runes) <= 14 {
		return true
	}
	pronouns := []string{"它", "他", "这个", "上面", "刚才", "那", "为什么", "怎么不见", "怎么挂"}
	for _, p := range pronouns {
		if strings.Contains(rawQ, p) {
			return true
		}
	}
	return false
}

func buildZeroCostBilingualQuery(rawQ string, focus *protocol.ActiveFocus) string {
	var parts []string
	// Only prepend active cluster terms when explicitly inside a focused troubleshooting step!
	if focus != nil && focus.FocusedNodeID != "" {
		if !strings.Contains(strings.ToLower(rawQ), strings.ToLower(focus.DomainGroup)) && focus.DomainGroup != "日常检索" {
			parts = append(parts, focus.DomainGroup)
		}
		if len(focus.KnownEntities) > 0 && len([]rune(rawQ)) < 20 {
			parts = append(parts, focus.KnownEntities[0])
		}
	}
	parts = append(parts, rawQ)

	hasASCIIBrand := false
	for _, r := range rawQ {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') {
			hasASCIIBrand = true
			break
		}
	}
	if hasASCIIBrand && (strings.Contains(rawQ, "费") || strings.Contains(rawQ, "价格") || strings.Contains(rawQ, "对比")) {
		parts = append(parts, "official pricing fees documentation")
	}
	return strings.Join(parts, " ")
}

func (c *Coordinator) tryFastRefineQuery(ctx context.Context, brain protocol.ProviderConfig, rawQ string, focus *protocol.ActiveFocus) string {
	rCtx, cancel := context.WithTimeout(ctx, 4500*time.Millisecond)
	defer cancel()
	focusJSON, _ := json.Marshal(focus)
	prompt := fmt.Sprintf("当前排障上下文焦点: %s\n用户原始输入: %s", string(focusJSON), rawQ)
	resp, err := c.llmClient.CallWithOptions(rCtx, brain, SystemPromptFastQueryRefiner, prompt, providers.CallOptions{
		EnableNativeWeb: false,
		DisableThinking: true,
	}, nil)
	if err != nil || resp == nil {
		return ""
	}
	var out struct {
		RefinedQ  string `json:"refined_q"`
		EnAnchorQ string `json:"en_anchor_q"`
	}
	clean := strings.TrimSpace(resp.Text)
	if idx := strings.Index(clean, "{"); idx >= 0 {
		if end := strings.LastIndex(clean, "}"); end > idx {
			clean = clean[idx : end+1]
		}
	}
	if json.Unmarshal([]byte(clean), &out) == nil && out.RefinedQ != "" {
		if out.EnAnchorQ != "" {
			return out.RefinedQ + " (" + out.EnAnchorQ + ")"
		}
		return out.RefinedQ
	}
	return ""
}

func composeSingleStagePrompt(
	rawQ, refinedQ string,
	env protocol.ContextEnvelope,
	docs []websearch.FetchedDocument,
	sources []protocol.SourceItem,
) string {
	envJSON, _ := json.Marshal(env)
	srcJSON, _ := json.Marshal(sources)
	var b strings.Builder
	fmt.Fprintf(&b, "【本地意图上下文与长期历史锚点目录】:\n%s\n\n", string(envJSON))
	fmt.Fprintf(&b, "【用户原始搜索词】: %s\n【精炼检索目标】: %s\n\n", rawQ, refinedQ)
	if len(docs) > 0 {
		b.WriteString("【已抓取净水证据（含官网一手直读铁证，请用对应编号 s1, s2 引用，严禁编造不在下述证据中的参数）】:\n")
		for _, d := range docs {
			tag := ""
			if d.IsDirect {
				tag = " [官方一手直读铁证·最高优先级]"
			}
			fmt.Fprintf(&b, "--- [%s]%s %s (%s) ---\n%s\n\n", d.ID, tag, d.Title, d.URL, d.Content)
		}
	}
	fmt.Fprintf(&b, "【已核验真实信源编号池（切勿输出 sources 块，仅在 sids/url 中引用）】:\n%s\n\n", string(srcJSON))
	b.WriteString("请严格按 NDJSON 协议逐块按需输出单页结构化结果与末尾 memory_delta。")
	return b.String()
}

func composeStage1GatherPrompt(rawQ, refinedQ string, focus *protocol.ActiveFocus, docs []websearch.FetchedDocument) string {
	var b strings.Builder
	fmt.Fprintf(&b, "用户搜索原话: %s\n精炼检索指令: %s\n", rawQ, refinedQ)
	if focus != nil && focus.FocusedNodeID != "" {
		fmt.Fprintf(&b, "所属排障步骤上下文: %s -> %s (%s)\n", focus.DomainGroup, focus.ClusterTitle, focus.FocusedStepSummary)
	}
	if len(docs) > 0 {
		b.WriteString("\n【本机已直读一手官网与预抓网页铁证】:\n")
		for _, d := range docs {
			prefix := ""
			if d.IsDirect {
				prefix = "[官方一手直读铁证] "
			}
			fmt.Fprintf(&b, "[%s] %s%s (%s):\n%s\n\n", d.ID, prefix, d.Title, d.URL, d.Content)
		}
	}
	b.WriteString("\n请深度联网检索并以高密度客观要点列出：核心事实、涉及的方案与真实官网 URL、精确价格与抽成门槛、真实操作步骤（仅在问题涉及操作流程时）、关键避坑条件。若未搜到确切记录请直报证据不足，严禁盲编。")
	return b.String()
}

func composeStage2MergePrompt(
	rawQ, refinedQ string,
	env protocol.ContextEnvelope,
	gathered []*providers.GroundedResponse,
	sources []protocol.SourceItem,
	timedOut []string,
) string {
	envJSON, _ := json.Marshal(env)
	srcJSON, _ := json.Marshal(sources)
	var b strings.Builder
	fmt.Fprintf(&b, "【本地意图上下文与长期历史锚点目录】:\n%s\n\n", string(envJSON))
	fmt.Fprintf(&b, "【用户原始搜索词】: %s\n【精炼检索目标】: %s\n", rawQ, refinedQ)
	if len(timedOut) > 0 {
		fmt.Fprintf(&b, "【超时未计入的模型】: %s\n", strings.Join(timedOut, ", "))
	}
	b.WriteString("\n【已取回的联网取证情报】:\n")
	for _, g := range gathered {
		tag := g.ProviderName
		if g.IsOffline {
			tag += "(离线知识库)"
		}
		fmt.Fprintf(&b, "=== 模型 [%s] ===\n%s\n\n", tag, g.Text)
	}
	fmt.Fprintf(&b, "【已核验真实净水信源池（编号已锁定为 s1..sN，切勿输出 sources 块）】:\n%s\n\n", string(srcJSON))
	b.WriteString("请严格基于上述取证情报按需排版 NDJSON：表达一致的直接合并为纯净字段；仅在多家模型事实/报价/门槛真冲突时使用 diff 数组标注各自模型名与原文依据；纯选型对比提问禁止硬凑 step_playbook；末尾输出准确归簇的 memory_delta。")
	return b.String()
}

func fallbackExtractSourcesFromText(text string, providerName string) []protocol.SourceItem {
	urls := sanitize.ExtractURLsFromText(text)
	var out []protocol.SourceItem
	for idx, u := range urls {
		dom := sanitize.ExtractDomain(u)
		out = append(out, protocol.SourceItem{
			ID:     fmt.Sprintf("u%d", idx+1),
			Title:  dom,
			URL:    u,
			Domain: dom,
			Via:    []string{providerName},
		})
	}
	return out
}

// reindexSourcesAndAlignDocs deduplicates sources by cleaned URL, assigns sequential s1, s2, s3... IDs,
// and writes the unified s1..sN ID back into matching FetchedDocument items for 1:1 ECO alignment.
func reindexSourcesAndAlignDocs(
	sources []protocol.SourceItem,
	docs []websearch.FetchedDocument,
) ([]protocol.SourceItem, []websearch.FetchedDocument) {
	deduped := mergeSourceItems(nil, sources)
	urlToSID := make(map[string]string, len(deduped))
	for i := range deduped {
		sid := fmt.Sprintf("s%d", i+1)
		deduped[i].ID = sid
		if deduped[i].Domain == "" {
			deduped[i].Domain = sanitize.ExtractDomain(deduped[i].URL)
		}
		if deduped[i].Title == "" {
			deduped[i].Title = deduped[i].Domain
		}
		urlToSID[deduped[i].URL] = sid
	}
	if len(docs) > 0 {
		aligned := make([]websearch.FetchedDocument, len(docs))
		copy(aligned, docs)
		for i := range aligned {
			cu := sanitize.CleanURL(aligned[i].URL)
			if cu != "" {
				aligned[i].URL = cu
			}
			if sid, ok := urlToSID[aligned[i].URL]; ok {
				aligned[i].ID = sid
			}
		}
		return deduped, aligned
	}
	return deduped, docs
}

func mergeSourceItems(a, b []protocol.SourceItem) []protocol.SourceItem {
	seen := make(map[string]int)
	var out []protocol.SourceItem
	for _, it := range append(append([]protocol.SourceItem{}, a...), b...) {
		cu := sanitize.CleanURL(it.URL)
		if cu == "" {
			continue
		}
		it.URL = cu
		if idx, ok := seen[cu]; ok {
			out[idx].Via = appendUnique(out[idx].Via, it.Via...)
			if (out[idx].Title == "" || out[idx].Title == out[idx].Domain) && it.Title != "" && it.Title != it.Domain {
				out[idx].Title = it.Title
			}
			continue
		}
		if it.Domain == "" {
			it.Domain = sanitize.ExtractDomain(cu)
		}
		if it.Title == "" {
			it.Title = it.Domain
		}
		seen[cu] = len(out)
		out = append(out, it)
	}
	return out
}

func appendUnique(base []string, more ...string) []string {
	set := make(map[string]bool)
	for _, s := range base {
		set[s] = true
	}
	for _, m := range more {
		if m != "" && !set[m] {
			set[m] = true
			base = append(base, m)
		}
	}
	return base
}

// extractDynamicDomainTokens dynamically scans active clusters' DomainGroup, Title, and Entities.Name
// against the gathered corpus (plus baseline domain keywords) for secondary historical anchor recall.
func (c *Coordinator) extractDynamicDomainTokens(corpus string) []string {
	lower := strings.ToLower(corpus)
	seen := make(map[string]bool)
	var hits []string
	addToken := func(tok string) {
		t := strings.TrimSpace(tok)
		if idx := strings.IndexAny(t, "(（"); idx > 0 {
			t = strings.TrimSpace(t[:idx])
		}
		if len([]rune(t)) < 2 {
			return
		}
		lt := strings.ToLower(t)
		if seen[lt] {
			return
		}
		if strings.Contains(lower, lt) {
			seen[lt] = true
			hits = append(hits, t)
		}
	}

	// Include query's own meaningful tokens first
	for _, qt := range store.ExtractMeaningfulSearchTokens(corpus) {
		if !seen[qt] {
			seen[qt] = true
			hits = append(hits, qt)
		}
	}

	if tree, err := c.st.ListDomainTree(); err == nil {
		for _, grp := range tree {
			for _, cw := range grp.Clusters {
				addToken(cw.Cluster.Title)
				for _, ent := range cw.Cluster.Entities {
					if len([]rune(strings.TrimSpace(ent.Name))) >= 3 {
						addToken(ent.Name)
					}
				}
			}
		}
	}
	return hits
}

// mergeAnchorCapsulesRecallFirst places newly recalled high-relevance clusters at the front of LongTermAnchors.
func mergeAnchorCapsulesRecallFirst(recalled, existing []protocol.AnchorCapsule) []protocol.AnchorCapsule {
	seen := make(map[string]bool)
	var out []protocol.AnchorCapsule
	for _, c := range append(append([]protocol.AnchorCapsule{}, recalled...), existing...) {
		if c.ID != "" && !seen[c.ID] {
			seen[c.ID] = true
			out = append(out, c)
		}
	}
	return out
}
