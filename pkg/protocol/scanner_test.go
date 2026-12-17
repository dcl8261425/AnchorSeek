// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package protocol

import (
	"strings"
	"testing"
)

func TestBraceDepthScanner_ThinkFenceAndTruncatedRepair(t *testing.T) {
	sc := NewBraceDepthScanner()

	stream := []string{
		"<think>分析一下用户的独立站需求，里面有大括号 {fake:1}</think>\n```json\n",
		`{"block":"quick_verdict","title":"核心定论","summary":"买断制私域独立站，0%抽成",}`,
		"\n",
		`{"block":"comparison_matrix","title":"建站对比","cols":["方案","核心费用"],"rows":[{"entity":"Shopify","cells":{"核心费用":{"diff":[{"m":"Gemini","v":"$39"},{"m":"混元","v":"$29"}]`,
	}

	var got []NDJSONBlock
	for _, ch := range stream {
		got = append(got, sc.Feed(ch)...)
	}
	got = append(got, sc.Finalize()...)

	if len(got) != 2 {
		t.Fatalf("expected 2 blocks after repair, got %d: %+v", len(got), got)
	}
	if got[0].Block != BlockQuickVerdict || got[0].Summary != "买断制私域独立站，0%抽成" {
		t.Fatalf("unexpected block 0: %+v", got[0])
	}
	if got[1].Block != BlockComparisonMatrix || len(got[1].Rows) != 1 {
		t.Fatalf("unexpected repaired block 1: %+v", got[1])
	}
	diffs := got[1].Rows[0].Cells["核心费用"].Diff
	if len(diffs) != 2 || diffs[0].Model != "Gemini" || diffs[1].Model != "混元" {
		t.Fatalf("expected 2 Class-A diffs, got %+v", diffs)
	}
}

func TestBraceDepthScanner_PlainTextFallbackNeverWhiteScreens(t *testing.T) {
	sc := NewBraceDepthScanner()
	sc.Feed("<think>hmm</think>模型突然抽风只输出了一段纯文本说明。")
	blocks := sc.Finalize()
	if len(blocks) != 1 || blocks[0].Block != BlockQuickVerdict {
		t.Fatalf("expected graceful plain-text fallback block, got %+v", blocks)
	}
}

func TestMatrixCellAndStep_ShorthandScalarAndNullTolerance(t *testing.T) {
	sc := NewBraceDepthScanner()
	raw := `{"block":"comparison_matrix","cols":["维度","CraftAStore","WordPress"],"rows":[{"entity":"费用","cells":{"维度":"核心费用","CraftAStore":"一次性买断","WordPress":0,"备注":null}}]}` + "\n" +
		`{"block":"step_playbook","steps":[{"no":"2","name":"部署","act":"一键脚本","params":"单字符串参数","sids":"s1"},{"no":"","name":"空序号容错","act":"验证"}]}` + "\n" +
		`{"block":"quick_verdict","summary":"响应 < 2ms","facts":[{"k":"抽成","v":0,"sids":"s1"},{"k":"开源","v":true}]}`

	got := sc.Feed(raw)
	got = append(got, sc.Finalize()...)
	if len(got) != 3 {
		t.Fatalf("expected 3 resiliently parsed blocks, got %d: %+v", len(got), got)
	}

	cells := got[0].Rows[0].Cells
	if cells["CraftAStore"].Val != "一次性买断" || cells["WordPress"].Val != "0" || cells["备注"].Val != "" {
		t.Fatalf("unexpected shorthand MatrixCell decode: %+v", cells)
	}
	if got[1].Steps[0].No != 2 || got[1].Steps[1].No != 0 || len(got[1].Steps[0].SourceIDs) != 1 {
		t.Fatalf("unexpected PlaybookStep decode: %+v", got[1].Steps)
	}
	if got[2].Facts[0].Val != "0" || got[2].Facts[1].Val != "true" {
		t.Fatalf("unexpected FactItem scalar decode: %+v", got[2].Facts)
	}
}

func TestBraceDepthScanner_CrossChunkThinkAndOrdinaryLessThan(t *testing.T) {
	sc := NewBraceDepthScanner()

	// 1. Ordinary '<' (e.g. "< 2ms") must emit immediately on Feed without waiting for Finalize!
	first := sc.Feed(`{"block":"quick_verdict","title":"测速","summary":"本地拦截延迟 < 2ms"}`)
	if len(first) != 1 || !strings.Contains(first[0].Summary, "< 2ms") {
		t.Fatalf("ordinary '<' was falsely held back during Feed: %+v", first)
	}

	// 2. Cross-chunk split "<th" + "ink> {fake_json: 1} </th" + "ink>" must preserve buffer and never emit fake JSON!
	if leaked := sc.Feed("<th"); len(leaked) != 0 {
		t.Fatalf("expected partial <th prefix held, got %+v", leaked)
	}
	if leaked := sc.Feed(`ink>{"block":"quick_verdict","summary":"思考草稿绝不能上屏"}`); len(leaked) != 0 {
		t.Fatalf("unclosed <think> leaked fake JSON block onto screen: %+v", leaked)
	}
	afterClose := sc.Feed(`</think>{"block":"step_playbook","title":"真步骤","steps":[{"no":1,"name":"第一步","act":"执行"}]}`)
	if len(afterClose) != 1 || afterClose[0].Block != BlockStepPlaybook {
		t.Fatalf("expected real block after </think> close, got %+v", afterClose)
	}
}

func TestBraceDepthScanner_FallbackWhenOnlyNonCoreBlocksEmitted(t *testing.T) {
	sc := NewBraceDepthScanner()
	// Model outputs anchor_banner + plain prose + truncated memory_delta (zero core visual cards!)
	sc.Feed("<think>先思考</think>\n")
	sc.Feed(`{"block":"anchor_banner","reason":"命中旧锚点"}` + "\n")
	sc.Feed("CraftAStore 采用一次性买断架构，而 WordPress 需要自行维护插件生态。\n")
	sc.Feed(`{"block":"memory_delta","domain_group":"跨境独立站","cluster_title":"建站对比"`) // truncated EOF!

	blocks := sc.Finalize()
	coreCount := 0
	var fallbackSummary string
	for _, b := range blocks {
		if IsCoreVisualBlock(b.Block) {
			coreCount++
			fallbackSummary = b.Summary
		}
	}
	if coreCount != 1 {
		t.Fatalf("expected 1 fallback core visual card when only non-core blocks parsed, got %d (%+v)", coreCount, blocks)
	}
	if strings.Contains(fallbackSummary, "memory_delta") || strings.Contains(fallbackSummary, "anchor_banner") || !strings.Contains(fallbackSummary, "一次性买断架构") {
		t.Fatalf("fallback summary failed to strip non-core JSON slices cleanly: %q", fallbackSummary)
	}
}
