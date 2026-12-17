// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/anchorseek/anchorseek/pkg/keyring"
	"github.com/anchorseek/anchorseek/pkg/protocol"
)

func TestDecodeResponsesPayload_SkipsReasoningAndBackfillsSourceTitles(t *testing.T) {
	rawJSON := []byte(`{
		"id": "resp_qwen4_123",
		"output": [
			{
				"type": "reasoning",
				"content": [
					{"type": "reasoning_text", "text": "这段内部推理思考绝对不能混进最终正文！"}
				]
			},
			{
				"type": "web_search_call",
				"action": {
					"sources": [
						{"type": "url", "url": "https://craftastore.com/pricing?utm_source=quark"},
						{"type": "url", "url": "https://wordpress.org/about/", "title": "About WordPress"}
					]
				}
			},
			{
				"type": "message",
				"content": [
					{"type": "output_text", "text": "第一段取证事实：CraftAStore 为买断制。"},
					{"type": "output_text", "text": "第二段取证事实：WordPress 为开源 CMS。"}
				]
			}
		]
	}`)

	cfg := protocol.ProviderConfig{
		ProviderID:  "qwen",
		DisplayName: "千问",
		ModelID:     "qwen4-max",
	}
	res, err := DecodeResponsesPayload(rawJSON, cfg, true, nil)
	if err != nil {
		t.Fatalf("DecodeResponsesPayload failed: %v", err)
	}
	if strings.Contains(res.Text, "内部推理思考") {
		t.Fatalf("reasoning item leaked into message text: %q", res.Text)
	}
	if !strings.Contains(res.Text, "第一段取证事实") || !strings.Contains(res.Text, "第二段取证事实") {
		t.Fatalf("multi-segment message text was truncated: %q", res.Text)
	}
	if len(res.Sources) != 2 {
		t.Fatalf("expected 2 structured sources from action.sources, got %+v", res.Sources)
	}
	if res.Sources[0].URL != "https://craftastore.com/pricing" || res.Sources[0].Title != "craftastore.com" {
		t.Fatalf("expected clean URL and domain backfill for untitled Bailian action.source, got %+v", res.Sources[0])
	}
}

func TestQwenHybridThinkingClassification(t *testing.T) {
	if !IsQwenHybridThinkingModel("qwen4-max") || !IsQwenHybridThinkingModel("qwen-plus") || !IsQwenHybridThinkingModel("qwen3.8-max") {
		t.Fatalf("expected hybrid Qwen models recognized")
	}
	if IsQwenHybridThinkingModel("qwq-plus") || IsQwenHybridThinkingModel("qwen3-235b-a22b-thinking-2507") {
		t.Fatalf("pure thinking models (qwq / *thinking*) must be excluded from enable_thinking=false hybrid toggle")
	}
	respURL, ok := IsBailianChatCompletionsURL("https://dashscope.aliyuncs.com/compatible-mode/v1/chat/completions")
	if !ok || respURL != "https://dashscope.aliyuncs.com/compatible-mode/v1/responses" {
		t.Fatalf("unexpected Bailian Responses URL rewrite: ok=%v url=%q", ok, respURL)
	}
}

func TestTencentTokenHubMigrationRoutingAndHy4Thinking(t *testing.T) {
	// 1. Verify legacy v1.0.1 Hunyuan auto-migration (both untouched default AND user-edited hy4 + sk-* on old URL)
	items := []protocol.ProviderConfig{
		{
			ProviderID:  "hunyuan",
			DisplayName: "混元",
			OfficialURL: "https://api.hunyuan.cloud.tencent.com/v1/chat/completions",
			ModelID:     "hy4",
			APIKey:      "sk-test-tokenhub-key",
		},
	}
	if !keyring.MigrateLegacyHunyuanConfig(items) {
		t.Fatalf("expected MigrateLegacyHunyuanConfig to upgrade saved hy4 + old hunyuan URL")
	}
	if items[0].OfficialURL != keyring.TokenHubDefaultChatURL || items[0].ModelID != "hy4" {
		t.Fatalf("unexpected migrated config: %+v", items[0])
	}

	// 2. Verify TokenHub URL & Hy4 thinking detection
	if !IsTokenHubURL("https://tokenhub.tencentmaas.com/v1/chat/completions") ||
		!IsTokenHubURL("https://tokenhub-intl.tencentmaas.com/v1/chat/completions") ||
		!IsTokenHubURL("https://tokenhub.tencentcloudmaas.com/v1/chat/completions") {
		t.Fatalf("expected Guangzhou & International TokenHub endpoints recognized")
	}
	if rURL, ok := IsTokenHubChatCompletionsURL("https://tokenhub.tencentmaas.com/v1/chat/completions"); !ok || rURL != "https://tokenhub.tencentmaas.com/v1/responses" {
		t.Fatalf("unexpected TokenHub responses URL mapping: ok=%v url=%q", ok, rURL)
	}
	if !IsHunyuanTokenHubThinkingModel("hy4-flash") || !IsHunyuanTokenHubThinkingModel("hy4") || !IsHunyuanTokenHubThinkingModel("hy3") {
		t.Fatalf("expected hy4-flash / hy4 / hy3 recognized as TokenHub thinking models")
	}
	if IsHunyuanTokenHubThinkingModel("hy-mt3-pro") {
		t.Fatalf("translation model hy-mt3-pro must not be flagged as thinking model")
	}

	// 3. Mock TokenHub server verifying:
	//    - Stage 2 (DisableThinking=true, EnableNativeWeb=false) sends reasoning_effort="no_think", temperature=0.2, NO enable_thinking
	//    - Chat API fallback web search sends web_search_options={"enable":true} (NO legacy enable_enhancement) and parses choices[].message.search_results
	var reasoningCalled int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)

		if strings.HasSuffix(r.URL.Path, "/v1/responses") {
			// Return 404 once to exercise seamless fallback to /v1/chat/completions web_search_options!
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"message":"mock fallback to chat completions"}}`))
			return
		}

		if _, badLegacy := body["enable_enhancement"]; badLegacy {
			t.Errorf("legacy enable_enhancement must NEVER be sent to TokenHub!")
		}
		if _, badQwenFlag := body["enable_thinking"]; badQwenFlag {
			t.Errorf("Qwen-only enable_thinking must NEVER be sent to Hunyuan Hy4!")
		}

		_, hasWeb := body["web_search_options"]
		if hasWeb {
			// Stage-1 Gather: DisableThinking=false -> temperature must be omitted, reasoning_content triggers callback once
			if _, hasTemp := body["temperature"]; hasTemp {
				t.Errorf("temperature must be omitted during Hy4 thinking gather phase")
			}
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprintln(w, `data: {"choices":[{"delta":{"reasoning_content":"先核对腾讯云官方文档..."}}]}`)
			_, _ = fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"Hy4 flash 支持 1M 上下文。"},"message":{"search_results":[{"index":1,"url":"https://cloud.tencent.com/product/tokenhub?utm_source=ad","name":"TokenHub 腾讯云"}]}}]}`)
			_, _ = fmt.Fprintln(w, `data: [DONE]`)
			return
		}

		// Stage-2 Render: DisableThinking=true -> reasoning_effort must be "no_think"
		if body["reasoning_effort"] != "no_think" {
			t.Errorf("expected reasoning_effort='no_think' when DisableThinking=true on Hy4, got %v", body["reasoning_effort"])
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"{\"block\":\"quick_verdict\",\"summary\":\"ok\"}"}}]}`)
		_, _ = fmt.Fprintln(w, `data: [DONE]`)
	}))
	defer srv.Close()

	// Use tokenhub subdomain via query host trick? No — IsTokenHubURL checks hostname, so test via custom URL with tokenhub.localhost!
	client := NewClient()
	tokenHubTestURL := strings.Replace(srv.URL, "127.0.0.1", "tokenhub.tencentmaas.com", 1)
	// Route tokenhub.tencentmaas.com to local test server dialer so real DNS is untouched!
	srvAddr := srv.Listener.Addr().String()
	client.httpClient.Transport = &http.Transport{
		DialContext: (&httptestDialer{addr: srvAddr}).DialContext,
	}

	cfg := protocol.ProviderConfig{
		ProviderID:   "hunyuan",
		DisplayName:  "混元 (TokenHub)",
		OfficialURL:  tokenHubTestURL + "/v1/chat/completions",
		ModelID:      "hy4-flash",
		APIKey:       "sk-test",
		HasNativeWeb: true,
		Enabled:      true,
	}

	// Stage-1 Gather test
	res1, err := client.CallWithOptions(context.Background(), cfg, "sys", "usr", CallOptions{
		EnableNativeWeb: true,
		DisableThinking: false,
		OnReasoning: func() {
			atomic.AddInt32(&reasoningCalled, 1)
		},
	}, nil)
	if err != nil {
		t.Fatalf("Stage-1 TokenHub gather failed: %v", err)
	}
	if atomic.LoadInt32(&reasoningCalled) != 1 {
		t.Fatalf("expected OnReasoning callback once, got %d", reasoningCalled)
	}
	if strings.Contains(res1.Text, "先核对腾讯云") || !strings.Contains(res1.Text, "1M 上下文") {
		t.Fatalf("unexpected Stage-1 text (reasoning leak or missing content): %q", res1.Text)
	}
	if len(res1.Sources) != 1 || res1.Sources[0].URL != "https://cloud.tencent.com/product/tokenhub" || res1.Sources[0].Title != "TokenHub 腾讯云" {
		t.Fatalf("expected structured source from TokenHub choices[].message.search_results, got %+v", res1.Sources)
	}

	// Stage-2 Render test (DisableThinking=true)
	res2, err := client.CallWithOptions(context.Background(), cfg, "sys", "usr", CallOptions{
		EnableNativeWeb: false,
		DisableThinking: true,
	}, nil)
	if err != nil || !strings.Contains(res2.Text, "quick_verdict") {
		t.Fatalf("Stage-2 TokenHub no_think call failed: err=%v res=%+v", err, res2)
	}

	// 4. Verify granular multi-model failure summaries
	s401 := SummarizeProviderFailure("混元", &httpStatusError{StatusCode: 401, Provider: "混元"})
	s402 := SummarizeProviderFailure("混元", &httpStatusError{StatusCode: 402, Provider: "混元"})
	sTimeout := SummarizeProviderFailure("混元", context.DeadlineExceeded)
	if !strings.Contains(s401, "401") || !strings.Contains(s402, "402") || sTimeout != "混元 超时" {
		t.Fatalf("unexpected failure summaries: %q / %q / %q", s401, s402, sTimeout)
	}
}

func TestResponsesSSEStreaming_MultiRoundWebSearchAndTimeoutNormalization(t *testing.T) {
	// 1. Verify TimeoutSec normalization (0 -> 180, <30 -> 30, >600 -> 600, custom 240 preserved)
	pZero := protocol.ProviderConfig{ProviderID: "qwen"}
	if pZero.EffectiveTimeoutSec() != 180 {
		t.Fatalf("expected default 180s timeout, got %d", pZero.EffectiveTimeoutSec())
	}
	if (protocol.ProviderConfig{TimeoutSec: 10}).EffectiveTimeoutSec() != 30 {
		t.Fatalf("expected min clamp 30s")
	}
	if (protocol.ProviderConfig{TimeoutSec: 999}).EffectiveTimeoutSec() != 600 {
		t.Fatalf("expected max clamp 600s")
	}
	if (protocol.ProviderConfig{TimeoutSec: 240}).EffectiveTimeoutSec() != 240 {
		t.Fatalf("expected custom 240s preserved")
	}

	// 2. Mock Bailian / TokenHub /v1/responses SSE server with 2 web_search rounds + reasoning + output_text.delta + completed
	var progressMsgs []string
	var streamedChunks []string
	var reasonCount int32

	sseSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["stream"] != true {
			t.Errorf("expected stream=true on /v1/responses request, got %v", body["stream"])
		}
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		fl, _ := w.(http.Flusher)
		events := []string{
			`data: {"type":"response.created","response":{"id":"resp_sse_1"}}`,
			`data: {"type":"response.output_item.added","item":{"type":"web_search_call"}}`,
			`data: {"type":"response.output_item.added","item":{"type":"reasoning"}}`,
			`data: {"type":"response.reasoning_text.delta","delta":"内部推理思考词绝不可混入正文"}`,
			`data: {"type":"response.output_item.added","item":{"type":"web_search_call"}}`,
			`data: {"type":"response.output_text.delta","delta":"英伟达 FY2027 Q3 财年口径与"}`,
			`data: {"type":"response.output_text.delta","delta":"自然年季报不同。"}`,
			`data: {"type":"response.output_text.annotation.added","annotation":{"type":"url_citation","url":"https://investor.nvidia.com/financial-info/quarterly-results?utm_source=search","title":"NVIDIA Investor Relations"}}`,
			`data: {"type":"response.completed","response":{"output":[{"type":"reasoning","content":[{"type":"reasoning_text","text":"内部推理"}]},{"type":"web_search_call","action":{"sources":[{"type":"url","url":"https://www.tencent.com/?spm=123"}]}},{"type":"message","content":[{"type":"output_text","text":"英伟达 FY2027 Q3 财年口径与自然年季报不同。","annotations":[{"type":"url_citation","url":"https://investor.nvidia.com/financial-info/quarterly-results","title":"NVIDIA Investor Relations"}]}]}]}}`,
			`data: [DONE]`,
		}
		for _, ev := range events {
			_, _ = fmt.Fprintln(w, ev)
			if fl != nil {
				fl.Flush()
			}
		}
	}))
	defer sseSrv.Close()

	client := NewClient()
	cfg := protocol.ProviderConfig{
		ProviderID:   "openai",
		DisplayName:  "千问",
		OfficialURL:  sseSrv.URL + "/v1/responses",
		ModelID:      "qwen4-max",
		APIKey:       "sk-test",
		TimeoutSec:   240,
		HasNativeWeb: true,
		Enabled:      true,
	}

	res, err := client.CallWithOptions(context.Background(), cfg, "sys", "英伟达和腾讯控股财报口径对比", CallOptions{
		EnableNativeWeb: true,
		DisableThinking: false,
		OnReasoning: func() {
			atomic.AddInt32(&reasonCount, 1)
		},
		OnProgress: func(msg string) {
			progressMsgs = append(progressMsgs, msg)
		},
	}, func(delta string) {
		streamedChunks = append(streamedChunks, delta)
	})
	if err != nil {
		t.Fatalf("SSE /v1/responses call failed: %v", err)
	}
	if atomic.LoadInt32(&reasonCount) != 1 {
		t.Fatalf("expected OnReasoning once, got %d", reasonCount)
	}
	if len(progressMsgs) != 2 || !strings.Contains(progressMsgs[1], "第 2 轮网页深搜") {
		t.Fatalf("expected 2 web_search progress heartbeats, got %+v", progressMsgs)
	}
	if strings.Contains(res.Text, "内部推理") || res.Text != "英伟达 FY2027 Q3 财年口径与自然年季报不同。" {
		t.Fatalf("unexpected SSE assembled text: %q", res.Text)
	}
	if strings.Join(streamedChunks, "") != "英伟达 FY2027 Q3 财年口径与自然年季报不同。" {
		t.Fatalf("expected clean delta streaming without duplication, got %+v", streamedChunks)
	}
	if len(res.Sources) != 2 || res.Sources[0].URL != "https://investor.nvidia.com/financial-info/quarterly-results" || res.Sources[1].URL != "https://www.tencent.com/" {
		t.Fatalf("expected 2 sanitized sources from SSE annotations + completed action.sources, got %+v", res.Sources)
	}
}

func TestClient_ResponsesSSEStream_DeduplicatesSearchRoundDoubleEvents(t *testing.T) {
	var progressMsgs []string

	sseSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		events := []string{
			`data: {"type":"response.created","response":{"id":"resp_dedup_1"}}`,
			// Round 1: emits BOTH output_item.added AND web_search_call.searching for ws_item_1 (output_index 1)
			`data: {"type":"response.output_item.added","output_index":1,"item":{"id":"ws_item_1","type":"web_search_call"}}`,
			`data: {"type":"response.web_search_call.searching","output_index":1,"item_id":"ws_item_1"}`,
			// Round 2: emits BOTH output_item.added AND web_search_call.searching for ws_item_2 (output_index 2)
			`data: {"type":"response.output_item.added","output_index":2,"item":{"id":"ws_item_2","type":"web_search_call"}}`,
			`data: {"type":"response.web_search_call.searching","output_index":2,"item_id":"ws_item_2"}`,
			// Round 3: emits unnamed output_item.added followed by unnamed web_search_call.searching
			`data: {"type":"response.output_item.added","item":{"type":"web_search_call"}}`,
			`data: {"type":"response.web_search_call.searching"}`,
			`data: {"type":"response.output_text.delta","delta":"核验完成。"}`,
			`data: [DONE]`,
		}
		for _, ev := range events {
			_, _ = fmt.Fprintln(w, ev)
		}
	}))
	defer sseSrv.Close()

	client := NewClient()
	cfg := protocol.ProviderConfig{
		ProviderID:   "qwen",
		DisplayName:  "千问",
		OfficialURL:  sseSrv.URL + "/v1/responses",
		ModelID:      "qwen4-max",
		APIKey:       "sk-test",
		HasNativeWeb: true,
		Enabled:      true,
	}

	res, err := client.CallWithOptions(context.Background(), cfg, "sys", "测试去重", CallOptions{
		EnableNativeWeb: true,
		OnProgress: func(msg string) {
			progressMsgs = append(progressMsgs, msg)
		},
	}, nil)
	if err != nil {
		t.Fatalf("SSE call failed: %v", err)
	}
	if res.Text != "核验完成。" {
		t.Fatalf("unexpected text: %q", res.Text)
	}
	if len(progressMsgs) != 3 {
		t.Fatalf("expected strictly 3 deduplicated search rounds (not 6!), got %d: %+v", len(progressMsgs), progressMsgs)
	}
	if !strings.Contains(progressMsgs[2], "第 3 轮网页深搜") {
		t.Fatalf("expected final progress message to say 第 3 轮网页深搜, got %q", progressMsgs[2])
	}
}
