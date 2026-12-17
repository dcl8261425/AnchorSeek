// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package providers

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/anchorseek/anchorseek/pkg/protocol"
	"github.com/anchorseek/anchorseek/pkg/sanitize"
)

type GroundedResponse struct {
	ProviderID   string                `json:"provider_id"`
	ProviderName string                `json:"provider_name"`
	Text         string                `json:"text"`
	Sources      []protocol.SourceItem `json:"sources"`
	IsOffline    bool                  `json:"is_offline"`
}

// StreamChunkCallback receives incremental text deltas as they stream from an official API.
type StreamChunkCallback func(delta string)

// CallOptions controls native web search, hybrid thinking budget/disabling, and reasoning progress callbacks.
type CallOptions struct {
	EnableNativeWeb bool
	DisableThinking bool
	OnReasoning     func()
	OnProgress      func(status string)
}

type httpStatusError struct {
	StatusCode int
	Provider   string
	Body       string
}

func (e *httpStatusError) Error() string {
	if e.StatusCode == 402 && (strings.Contains(strings.ToLower(e.Body), "tokenhub") || strings.Contains(e.Provider, "混元") || strings.Contains(strings.ToLower(e.Body), "402")) {
		return fmt.Sprintf("%s API 402（模型服务或联网搜索插件未开通/免费额度耗尽，请前往腾讯云 TokenHub 控制台 -> 开通管理 确认模型与「插件 -> 联网搜索」已开启，或切至省钱 ECO 模式）: %s", e.Provider, e.Body)
	}
	return fmt.Sprintf("%s API %d: %s", e.Provider, e.StatusCode, e.Body)
}

// SummarizeProviderFailure formats a compact, accurate diagnosis badge for multi-model degradation banners
// so instant 401/402/404 errors are never mislabeled as "超时"!
func SummarizeProviderFailure(name string, err error) string {
	if err == nil {
		return name
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return name + " 超时"
	}
	var stErr *httpStatusError
	if errors.As(err, &stErr) {
		switch stErr.StatusCode {
		case 401, 403:
			return fmt.Sprintf("%s %d密钥或接口地址不匹配", name, stErr.StatusCode)
		case 402:
			return fmt.Sprintf("%s 402额度或联网插件未开通", name)
		case 404:
			return fmt.Sprintf("%s 404模型或地址不存在", name)
		case 429:
			return fmt.Sprintf("%s 429限流", name)
		default:
			return fmt.Sprintf("%s HTTP %d", name, stErr.StatusCode)
		}
	}
	msg := err.Error()
	if strings.Contains(msg, "未配置官方 API Key") {
		return name + " 未配Key"
	}
	if strings.Contains(strings.ToLower(msg), "deadline exceeded") || strings.Contains(strings.ToLower(msg), "timeout") {
		return name + " 超时"
	}
	return name + " 请求异常"
}

type Client struct {
	httpClient *http.Client
}

func NewClient() *Client {
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	transport := &http.Transport{
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 600 * time.Second,
		IdleConnTimeout:       90 * time.Second,
	}
	return &Client{
		httpClient: &http.Client{
			// Zero whole-body Timeout so long streaming / thinking responses are governed cleanly
			// by request Context deadlines (75s Stage-1 / 150s overall) without 35s mid-stream truncation!
			Transport: transport,
		},
	}
}

func IsPureReasoningModel(modelID string) bool {
	m := strings.ToLower(strings.TrimSpace(modelID))
	return strings.HasPrefix(m, "qwq") ||
		strings.Contains(m, "thinking") ||
		strings.Contains(m, "reasoner") ||
		strings.HasPrefix(m, "o1") ||
		strings.HasPrefix(m, "o3")
}

func IsQwenHybridThinkingModel(modelID string) bool {
	if IsPureReasoningModel(modelID) {
		return false
	}
	m := strings.ToLower(strings.TrimSpace(modelID))
	prefixes := []string{
		"qwen3",
		"qwen4",
		"qwen-max",
		"qwen-plus",
		"qwen-turbo",
		"qwen-flash",
	}
	for _, p := range prefixes {
		if strings.HasPrefix(m, p) {
			return true
		}
	}
	return false
}

// IsHunyuanTokenHubThinkingModel identifies Tencent Hunyuan Hy3 / Hy4 models on TokenHub
// (default reasoning_effort="high", non-thinking toggle reasoning_effort="no_think").
func IsHunyuanTokenHubThinkingModel(modelID string) bool {
	m := strings.ToLower(strings.TrimSpace(modelID))
	if strings.HasPrefix(m, "hy-mt") || strings.HasPrefix(m, "hy-role") || strings.HasPrefix(m, "hy-image") {
		return false
	}
	return strings.HasPrefix(m, "hy4") || strings.HasPrefix(m, "hy3")
}

// IsTokenHubURL detects Tencent Cloud TokenHub endpoints (Guangzhou tencentmaas.com & International tencentcloudmaas.com / tokenhub-intl).
func IsTokenHubURL(rawURL string) bool {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return false
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return strings.Contains(host, "tencentmaas.com") ||
		strings.Contains(host, "tencentcloudmaas.com") ||
		strings.HasPrefix(host, "tokenhub.") ||
		strings.HasPrefix(host, "tokenhub-")
}

// IsTokenHubChatCompletionsURL maps TokenHub /v1/chat/completions to /v1/responses for native web_search tool calls.
func IsTokenHubChatCompletionsURL(rawURL string) (responsesURL string, ok bool) {
	if !IsTokenHubURL(rawURL) {
		return "", false
	}
	trimmed := strings.TrimRight(strings.TrimSpace(rawURL), "/")
	const suffix = "/v1/chat/completions"
	if !strings.HasSuffix(strings.ToLower(trimmed), suffix) {
		return "", false
	}
	base := trimmed[:len(trimmed)-len(suffix)]
	return base + "/v1/responses", true
}

// IsBailianChatCompletionsURL detects Alibaba Cloud Model Studio / DashScope OpenAI-compatible chat endpoints.
func IsBailianChatCompletionsURL(rawURL string) (responsesURL string, ok bool) {
	trimmed := strings.TrimRight(strings.TrimSpace(rawURL), "/")
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", false
	}
	host := strings.ToLower(u.Hostname())
	if !strings.Contains(host, "dashscope") && !strings.Contains(host, "maas.aliyuncs.com") {
		return "", false
	}
	const suffix = "/compatible-mode/v1/chat/completions"
	if !strings.HasSuffix(strings.ToLower(trimmed), suffix) {
		return "", false
	}
	base := trimmed[:len(trimmed)-len(suffix)]
	return base + "/compatible-mode/v1/responses", true
}

// Call preserves backward-compatible signature while delegating to CallWithOptions.
func (c *Client) Call(
	ctx context.Context,
	cfg protocol.ProviderConfig,
	systemPrompt string,
	userPrompt string,
	enableNativeWeb bool,
	onStream StreamChunkCallback,
) (*GroundedResponse, error) {
	return c.CallWithOptions(ctx, cfg, systemPrompt, userPrompt, CallOptions{
		EnableNativeWeb: enableNativeWeb,
	}, onStream)
}

// CallWithOptions executes an official LLM request across the 7 Official Native APIs
// plus GLM-4-Flash, Ollama, and OpenRouter with full thinking & streaming error protection.
func (c *Client) CallWithOptions(
	ctx context.Context,
	cfg protocol.ProviderConfig,
	systemPrompt string,
	userPrompt string,
	opts CallOptions,
	onStream StreamChunkCallback,
) (*GroundedResponse, error) {
	if cfg.ProviderID != "ollama" && strings.TrimSpace(cfg.APIKey) == "" {
		return nil, fmt.Errorf("%s: 未配置官方 API Key", cfg.DisplayName)
	}

	if opts.OnReasoning != nil {
		origCb := opts.OnReasoning
		var once sync.Once
		opts.OnReasoning = func() {
			once.Do(origCb)
		}
	}

	useNative := opts.EnableNativeWeb && cfg.HasNativeWeb
	trimmedURL := strings.TrimRight(strings.TrimSpace(cfg.OfficialURL), "/")

	// Direct /responses endpoint configured on any Bailian / TokenHub / OpenAI-compatible channel
	if cfg.ProviderID != "gemini" && cfg.ProviderID != "claude" && strings.HasSuffix(strings.ToLower(trimmedURL), "/responses") {
		return c.callResponsesOfficial(ctx, cfg, systemPrompt, userPrompt, useNative, opts, onStream)
	}

	switch cfg.ProviderID {
	case "gemini":
		return c.callGeminiOfficial(ctx, cfg, systemPrompt, userPrompt, useNative, onStream)
	case "claude":
		return c.callClaudeOfficial(ctx, cfg, systemPrompt, userPrompt, useNative, onStream)
	case "openai", "doubao":
		return c.callResponsesOfficial(ctx, cfg, systemPrompt, userPrompt, useNative, opts, onStream)
	case "qwen":
		if useNative {
			if respURL, ok := IsBailianChatCompletionsURL(cfg.OfficialURL); ok {
				respCfg := cfg
				respCfg.OfficialURL = respURL
				res, err := c.callResponsesOfficial(ctx, respCfg, systemPrompt, userPrompt, true, opts, onStream)
				if err == nil {
					return res, nil
				}
				var stErr *httpStatusError
				if errors.As(err, &stErr) && (stErr.StatusCode == 400 || stErr.StatusCode == 403 || stErr.StatusCode == 404) {
					// Fallback seamlessly to /chat/completions enable_search for Coding Plan or legacy models
					return c.callOpenAICompatOfficial(ctx, cfg, systemPrompt, userPrompt, true, opts, onStream)
				}
				return nil, err
			}
		}
		return c.callOpenAICompatOfficial(ctx, cfg, systemPrompt, userPrompt, useNative, opts, onStream)
	default:
		// Tencent Cloud TokenHub native web_search via /v1/responses with seamless fallback to /v1/chat/completions web_search_options
		if useNative && IsTokenHubURL(cfg.OfficialURL) {
			if respURL, ok := IsTokenHubChatCompletionsURL(cfg.OfficialURL); ok {
				respCfg := cfg
				respCfg.OfficialURL = respURL
				res, err := c.callResponsesOfficial(ctx, respCfg, systemPrompt, userPrompt, true, opts, onStream)
				if err == nil {
					return res, nil
				}
				var stErr *httpStatusError
				if errors.As(err, &stErr) && (stErr.StatusCode == 400 || stErr.StatusCode == 404 || stErr.StatusCode == 422) {
					return c.callOpenAICompatOfficial(ctx, cfg, systemPrompt, userPrompt, true, opts, onStream)
				}
				return nil, err
			}
		}
		// hunyuan, deepseek, glm_free, ollama, openrouter
		return c.callOpenAICompatOfficial(ctx, cfg, systemPrompt, userPrompt, useNative, opts, onStream)
	}
}

// 1. Google Gemini Official Native v1beta (google_search grounding)
func (c *Client) callGeminiOfficial(
	ctx context.Context,
	cfg protocol.ProviderConfig,
	sysPrompt, usrPrompt string,
	useNativeWeb bool,
	onStream StreamChunkCallback,
) (*GroundedResponse, error) {
	base := strings.TrimRight(cfg.OfficialURL, "/")
	if base == "" {
		base = "https://generativelanguage.googleapis.com/v1beta"
	}
	model := cfg.ModelID
	if model == "" {
		model = "gemini-2.5-flash"
	}

	bodyMap := map[string]any{
		"systemInstruction": map[string]any{
			"parts": []map[string]string{{"text": sysPrompt}},
		},
		"contents": []map[string]any{
			{
				"role":  "user",
				"parts": []map[string]string{{"text": usrPrompt}},
			},
		},
		"generationConfig": map[string]any{
			"temperature": 0.2,
		},
	}
	if useNativeWeb {
		bodyMap["tools"] = []map[string]any{
			{"google_search": map[string]any{}},
		}
	}

	endpoint := fmt.Sprintf("%s/models/%s:streamGenerateContent?alt=sse&key=%s", base, model, cfg.APIKey)
	payload, _ := json.Marshal(bodyMap)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s 请求超时或网络中断: %w", cfg.DisplayName, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		errB, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, &httpStatusError{StatusCode: resp.StatusCode, Provider: cfg.DisplayName, Body: string(errB)}
	}

	var fullText strings.Builder
	var sources []protocol.SourceItem
	seenURL := make(map[string]bool)

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		jsonPart := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if jsonPart == "" || jsonPart == "[DONE]" {
			continue
		}
		var evt struct {
			Error *struct {
				Code    any    `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
			Candidates []struct {
				Content struct {
					Parts []struct {
						Text string `json:"text"`
					} `json:"parts"`
				} `json:"content"`
				GroundingMetadata struct {
					GroundingChunks []struct {
						Web struct {
							URI   string `json:"uri"`
							Title string `json:"title"`
						} `json:"web"`
					} `json:"groundingChunks"`
				} `json:"groundingMetadata"`
			} `json:"candidates"`
		}
		if json.Unmarshal([]byte(jsonPart), &evt) == nil {
			if evt.Error != nil && evt.Error.Message != "" {
				return nil, fmt.Errorf("%s 流式返回错误: %s", cfg.DisplayName, evt.Error.Message)
			}
			if len(evt.Candidates) > 0 {
				for _, p := range evt.Candidates[0].Content.Parts {
					if p.Text != "" {
						fullText.WriteString(p.Text)
						if onStream != nil {
							onStream(p.Text)
						}
					}
				}
				for _, ch := range evt.Candidates[0].GroundingMetadata.GroundingChunks {
					cu := sanitize.CleanURL(ch.Web.URI)
					if cu != "" && !seenURL[cu] {
						seenURL[cu] = true
						title := strings.TrimSpace(ch.Web.Title)
						if title == "" {
							title = sanitize.ExtractDomain(cu)
						}
						sources = append(sources, protocol.SourceItem{
							ID:     fmt.Sprintf("g%d", len(sources)+1),
							Title:  title,
							URL:    cu,
							Domain: sanitize.ExtractDomain(cu),
							Via:    []string{cfg.DisplayName},
						})
					}
				}
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("%s 流式传输异常中断: %w", cfg.DisplayName, err)
	}
	if protocol.StripThinkText(fullText.String()) == "" {
		return nil, fmt.Errorf("%s 返回了空响应（未生成有效正文）", cfg.DisplayName)
	}

	return &GroundedResponse{
		ProviderID:   cfg.ProviderID,
		ProviderName: cfg.DisplayName,
		Text:         fullText.String(),
		Sources:      sources,
		IsOffline:    !useNativeWeb,
	}, nil
}

// 2. Anthropic Claude Official Messages API (web_search_20250305 server tool)
func (c *Client) callClaudeOfficial(
	ctx context.Context,
	cfg protocol.ProviderConfig,
	sysPrompt, usrPrompt string,
	useNativeWeb bool,
	onStream StreamChunkCallback,
) (*GroundedResponse, error) {
	endpoint := cfg.OfficialURL
	if endpoint == "" {
		endpoint = "https://api.anthropic.com/v1/messages"
	}
	model := cfg.ModelID
	if model == "" {
		model = "claude-sonnet-4-20250514"
	}

	bodyMap := map[string]any{
		"model":      model,
		"max_tokens": 4096,
		"system":     sysPrompt,
		"messages": []map[string]string{
			{"role": "user", "content": usrPrompt},
		},
	}
	if useNativeWeb {
		bodyMap["tools"] = []map[string]any{
			{
				"type": "web_search_20250305",
				"name": "web_search",
			},
		}
	}

	payload, _ := json.Marshal(bodyMap)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", cfg.APIKey)
	req.Header.Set("anthropic-version", "2023-06-01")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s 请求超时或网络中断: %w", cfg.DisplayName, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
	if err != nil {
		return nil, fmt.Errorf("%s 读取响应中断: %w", cfg.DisplayName, err)
	}
	if resp.StatusCode >= 400 {
		return nil, &httpStatusError{StatusCode: resp.StatusCode, Provider: cfg.DisplayName, Body: string(raw)}
	}

	var parsed struct {
		Content []struct {
			Type      string `json:"type"`
			Text      string `json:"text"`
			Citations []struct {
				URL   string `json:"url"`
				Title string `json:"title"`
			} `json:"citations"`
		} `json:"content"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}

	var fullText strings.Builder
	var sources []protocol.SourceItem
	seen := make(map[string]bool)
	for _, blk := range parsed.Content {
		if blk.Type == "text" && blk.Text != "" {
			fullText.WriteString(blk.Text)
			if onStream != nil {
				onStream(blk.Text)
			}
		}
		for _, cit := range blk.Citations {
			cu := sanitize.CleanURL(cit.URL)
			if cu != "" && !seen[cu] {
				seen[cu] = true
				title := strings.TrimSpace(cit.Title)
				if title == "" {
					title = sanitize.ExtractDomain(cu)
				}
				sources = append(sources, protocol.SourceItem{
					ID:     fmt.Sprintf("c%d", len(sources)+1),
					Title:  title,
					URL:    cu,
					Domain: sanitize.ExtractDomain(cu),
					Via:    []string{cfg.DisplayName},
				})
			}
		}
	}
	if protocol.StripThinkText(fullText.String()) == "" {
		return nil, fmt.Errorf("%s 返回了空响应", cfg.DisplayName)
	}
	return &GroundedResponse{
		ProviderID:   cfg.ProviderID,
		ProviderName: cfg.DisplayName,
		Text:         fullText.String(),
		Sources:      sources,
		IsOffline:    !useNativeWeb,
	}, nil
}

// 3. OpenAI Official, Alibaba Bailian Qwen Official, Tencent TokenHub & Volcengine Ark Doubao Official Responses API
// (tools: [{"type": "web_search"}], include: ["web_search_call.action.sources"] strictly for OpenAI & Qwen)
func (c *Client) callResponsesOfficial(
	ctx context.Context,
	cfg protocol.ProviderConfig,
	sysPrompt, usrPrompt string,
	useNativeWeb bool,
	opts CallOptions,
	onStream StreamChunkCallback,
) (*GroundedResponse, error) {
	endpoint := cfg.OfficialURL
	if endpoint == "" {
		switch cfg.ProviderID {
		case "doubao":
			endpoint = "https://ark.cn-beijing.volces.com/api/v3/responses"
		case "qwen":
			endpoint = "https://dashscope.aliyuncs.com/compatible-mode/v1/responses"
		case "hunyuan":
			endpoint = "https://tokenhub.tencentmaas.com/v1/responses"
		default:
			endpoint = "https://api.openai.com/v1/responses"
		}
	}

	isTokenHub := IsTokenHubURL(endpoint)
	bodyMap := map[string]any{
		"model":        cfg.ModelID,
		"instructions": sysPrompt,
		"input":        usrPrompt,
		"stream":       true,
	}
	if useNativeWeb {
		bodyMap["tools"] = []map[string]any{
			{"type": "web_search"},
		}
		// Strictly pass include=["web_search_call.action.sources"] ONLY for openai or Bailian qwen (never doubao or TokenHub!)
		if !isTokenHub && (cfg.ProviderID == "openai" || cfg.ProviderID == "qwen") {
			bodyMap["include"] = []string{"web_search_call.action.sources"}
		}
	}

	if cfg.ProviderID == "qwen" && IsQwenHybridThinkingModel(cfg.ModelID) {
		bodyMap["reasoning"] = map[string]any{"effort": "low"}
	} else if isTokenHub && IsHunyuanTokenHubThinkingModel(cfg.ModelID) {
		if opts.DisableThinking {
			bodyMap["reasoning"] = map[string]any{"effort": "no_think"}
		}
	}

	res, err := c.executeResponsesWithOpts(ctx, endpoint, cfg, bodyMap, useNativeWeb, opts, onStream)
	if err != nil {
		var stErr *httpStatusError
		if errors.As(err, &stErr) && stErr.StatusCode == 400 && strings.Contains(strings.ToLower(stErr.Body), "stream") {
			delete(bodyMap, "stream")
			return c.executeResponsesWithOpts(ctx, endpoint, cfg, bodyMap, useNativeWeb, opts, onStream)
		}
	}
	return res, err
}

// ParseAndExecuteResponses preserves exported signature while delegating to executeResponsesWithOpts.
func (c *Client) ParseAndExecuteResponses(
	ctx context.Context,
	endpoint string,
	cfg protocol.ProviderConfig,
	bodyMap map[string]any,
	useNativeWeb bool,
	onStream StreamChunkCallback,
) (*GroundedResponse, error) {
	return c.executeResponsesWithOpts(ctx, endpoint, cfg, bodyMap, useNativeWeb, CallOptions{EnableNativeWeb: useNativeWeb}, onStream)
}

func (c *Client) executeResponsesWithOpts(
	ctx context.Context,
	endpoint string,
	cfg protocol.ProviderConfig,
	bodyMap map[string]any,
	useNativeWeb bool,
	opts CallOptions,
	onStream StreamChunkCallback,
) (*GroundedResponse, error) {
	payload, _ := json.Marshal(bodyMap)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream, application/json")
	req.Header.Set("Authorization", "Bearer "+cfg.APIKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s Responses 请求超时或中断: %w", cfg.DisplayName, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		rawErr, _ := io.ReadAll(io.LimitReader(resp.Body, 8*1024))
		return nil, &httpStatusError{StatusCode: resp.StatusCode, Provider: cfg.DisplayName, Body: string(rawErr)}
	}

	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ct, "text/event-stream") {
		return decodeResponsesSSEStream(resp.Body, cfg, useNativeWeb, opts, onStream)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
	if err != nil {
		return nil, fmt.Errorf("%s Responses 读取中断: %w", cfg.DisplayName, err)
	}
	trimmed := bytes.TrimSpace(raw)
	if bytes.HasPrefix(trimmed, []byte("event:")) || bytes.HasPrefix(trimmed, []byte("data:")) {
		return decodeResponsesSSEStream(bytes.NewReader(raw), cfg, useNativeWeb, opts, onStream)
	}
	return DecodeResponsesPayload(raw, cfg, useNativeWeb, onStream)
}

// decodeResponsesSSEStream parses OpenAI / Bailian Qwen / Tencent TokenHub / Volcengine Doubao
// Responses SSE event streams (`response.output_text.delta`, `response.web_search_call.*`,
// `response.reasoning*`, `response.output_item.done`, `response.completed`) without blocking on whole-body buffering.
func decodeResponsesSSEStream(
	r io.Reader,
	cfg protocol.ProviderConfig,
	useNativeWeb bool,
	opts CallOptions,
	onStream StreamChunkCallback,
) (*GroundedResponse, error) {
	var deltaText strings.Builder
	var fallbackItemText strings.Builder
	var completedResp *GroundedResponse
	var sources []protocol.SourceItem
	seenIdx := make(map[string]int)
	seenSearchKeys := make(map[string]bool)
	pendingUnnamedSearchAdded := false
	webSearchRound := 0
	emittedDeltas := false

	addSource := func(rawU, rawTitle string) {
		cu := sanitize.CleanURL(rawU)
		if cu == "" {
			return
		}
		dom := sanitize.ExtractDomain(cu)
		title := strings.TrimSpace(rawTitle)
		if title == "" {
			title = dom
		}
		if idx, exists := seenIdx[cu]; exists {
			if sources[idx].Title == sources[idx].Domain && title != dom && title != "" {
				sources[idx].Title = title
			}
			return
		}
		seenIdx[cu] = len(sources)
		sources = append(sources, protocol.SourceItem{
			ID:     fmt.Sprintf("r%d", len(sources)+1),
			Title:  title,
			URL:    cu,
			Domain: dom,
			Via:    []string{cfg.DisplayName},
		})
	}

	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 8*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}

		var evt struct {
			Type        string          `json:"type"`
			ItemID      string          `json:"item_id"`
			OutputIndex *int            `json:"output_index"`
			Delta       string          `json:"delta"`
			Response    json.RawMessage `json:"response"`
			Error       *struct {
				Code    any    `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
			Item *struct {
				ID     string `json:"id"`
				Type   string `json:"type"`
				Action struct {
					Sources []struct {
						URL   string `json:"url"`
						Title string `json:"title"`
					} `json:"sources"`
				} `json:"action"`
				Content []struct {
					Type        string `json:"type"`
					Text        string `json:"text"`
					Annotations []struct {
						URL   string `json:"url"`
						Title string `json:"title"`
						Name  string `json:"name"`
					} `json:"annotations"`
				} `json:"content"`
			} `json:"item"`
			Annotation *struct {
				URL   string `json:"url"`
				Title string `json:"title"`
				Name  string `json:"name"`
			} `json:"annotation"`
		}

		if json.Unmarshal([]byte(data), &evt) != nil {
			continue
		}

		if evt.Error != nil && evt.Error.Message != "" {
			return nil, fmt.Errorf("%s Responses 流式错误: %s", cfg.DisplayName, evt.Error.Message)
		}

		switch {
		case evt.Type == "error" || evt.Type == "response.failed":
			errMsg := "远端终止响应"
			if len(evt.Response) > 0 {
				var rf struct {
					Error *struct {
						Message string `json:"message"`
					} `json:"error"`
				}
				if json.Unmarshal(evt.Response, &rf) == nil && rf.Error != nil && rf.Error.Message != "" {
					errMsg = rf.Error.Message
				}
			}
			return nil, fmt.Errorf("%s Responses 失败: %s", cfg.DisplayName, errMsg)

		case evt.Type == "response.output_item.added" && evt.Item != nil && evt.Item.Type == "web_search_call":
			idKey := strings.TrimSpace(evt.Item.ID)
			if idKey == "" {
				idKey = strings.TrimSpace(evt.ItemID)
			}
			idxKey := ""
			if evt.OutputIndex != nil {
				idxKey = fmt.Sprintf("idx:%d", *evt.OutputIndex)
			}
			alreadyCounted := (idKey != "" && seenSearchKeys["id:"+idKey]) || (idxKey != "" && seenSearchKeys[idxKey])
			if idKey != "" {
				seenSearchKeys["id:"+idKey] = true
			}
			if idxKey != "" {
				seenSearchKeys[idxKey] = true
			}
			if idKey == "" && idxKey == "" {
				pendingUnnamedSearchAdded = true
			} else {
				pendingUnnamedSearchAdded = false
			}
			if !alreadyCounted {
				webSearchRound++
				if opts.OnProgress != nil {
					opts.OnProgress(fmt.Sprintf("%s 正在执行第 %d 轮网页深搜与核对...", cfg.DisplayName, webSearchRound))
				}
			}

		case evt.Type == "response.web_search_call.searching":
			idKey := strings.TrimSpace(evt.ItemID)
			if idKey == "" && evt.Item != nil {
				idKey = strings.TrimSpace(evt.Item.ID)
			}
			idxKey := ""
			if evt.OutputIndex != nil {
				idxKey = fmt.Sprintf("idx:%d", *evt.OutputIndex)
			}
			alreadyCounted := (idKey != "" && seenSearchKeys["id:"+idKey]) || (idxKey != "" && seenSearchKeys[idxKey])
			if idKey == "" && idxKey == "" && pendingUnnamedSearchAdded {
				alreadyCounted = true
				pendingUnnamedSearchAdded = false
			}
			if idKey != "" {
				seenSearchKeys["id:"+idKey] = true
			}
			if idxKey != "" {
				seenSearchKeys[idxKey] = true
			}
			if !alreadyCounted {
				webSearchRound++
				if opts.OnProgress != nil {
					opts.OnProgress(fmt.Sprintf("%s 正在执行第 %d 轮网页深搜与核对...", cfg.DisplayName, webSearchRound))
				}
			}

		case strings.HasPrefix(evt.Type, "response.reasoning") ||
			(evt.Type == "response.output_item.added" && evt.Item != nil && evt.Item.Type == "reasoning"):
			if opts.OnReasoning != nil && deltaText.Len() == 0 && !opts.DisableThinking {
				opts.OnReasoning()
			}

		case evt.Type == "response.output_text.delta":
			if evt.Delta != "" {
				deltaText.WriteString(evt.Delta)
				emittedDeltas = true
				if onStream != nil {
					onStream(evt.Delta)
				}
			}

		case evt.Type == "response.output_text.annotation.added":
			if evt.Annotation != nil {
				t := evt.Annotation.Title
				if t == "" {
					t = evt.Annotation.Name
				}
				addSource(evt.Annotation.URL, t)
			}

		case evt.Type == "response.output_item.done":
			if evt.Item != nil {
				if evt.Item.Type == "web_search_call" {
					for _, s := range evt.Item.Action.Sources {
						addSource(s.URL, s.Title)
					}
				} else if evt.Item.Type == "message" || evt.Item.Type == "" {
					for _, c := range evt.Item.Content {
						if (c.Type == "" || c.Type == "output_text" || c.Type == "text") && c.Text != "" {
							fallbackItemText.WriteString(c.Text)
						}
						for _, a := range c.Annotations {
							t := a.Title
							if t == "" {
								t = a.Name
							}
							addSource(a.URL, t)
						}
					}
				}
			}

		case evt.Type == "response.completed" || evt.Type == "response.done":
			if len(evt.Response) > 0 {
				if cr, err := DecodeResponsesPayload(evt.Response, cfg, useNativeWeb, nil); err == nil {
					completedResp = cr
					for _, s := range cr.Sources {
						addSource(s.URL, s.Title)
					}
				}
			}
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("%s Responses 流式传输中断: %w", cfg.DisplayName, err)
	}

	finalStr := deltaText.String()
	if completedResp != nil && len(completedResp.Text) > len(finalStr) {
		finalStr = completedResp.Text
	}
	if strings.TrimSpace(finalStr) == "" {
		finalStr = fallbackItemText.String()
	}
	if protocol.StripThinkText(finalStr) == "" {
		return nil, fmt.Errorf("%s Responses 未返回有效正文", cfg.DisplayName)
	}
	if !emittedDeltas && onStream != nil {
		onStream(finalStr)
	}

	return &GroundedResponse{
		ProviderID:   cfg.ProviderID,
		ProviderName: cfg.DisplayName,
		Text:         finalStr,
		Sources:      sources,
		IsOffline:    !useNativeWeb,
	}, nil
}

// DecodeResponsesPayload parses raw JSON returned by OpenAI / Bailian Qwen / TokenHub / Doubao Responses APIs.
func DecodeResponsesPayload(
	raw []byte,
	cfg protocol.ProviderConfig,
	useNativeWeb bool,
	onStream StreamChunkCallback,
) (*GroundedResponse, error) {
	var parsed struct {
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
		OutputText string `json:"output_text"`
		Output     []struct {
			Type   string `json:"type"`
			Action struct {
				Sources []struct {
					Type  string `json:"type"`
					URL   string `json:"url"`
					Title string `json:"title"`
				} `json:"sources"`
			} `json:"action"`
			Content []struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				Annotations []struct {
					Type  string `json:"type"`
					URL   string `json:"url"`
					Title string `json:"title"`
					Name  string `json:"name"`
				} `json:"annotations"`
			} `json:"content"`
		} `json:"output"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	if parsed.Error != nil && parsed.Error.Message != "" {
		return nil, fmt.Errorf("%s Responses 错误: %s", cfg.DisplayName, parsed.Error.Message)
	}

	var msgText strings.Builder
	var sources []protocol.SourceItem
	seenIdx := make(map[string]int)

	addSource := func(rawU, rawTitle string) {
		cu := sanitize.CleanURL(rawU)
		if cu == "" {
			return
		}
		dom := sanitize.ExtractDomain(cu)
		title := strings.TrimSpace(rawTitle)
		if title == "" {
			title = dom
		}
		if idx, exists := seenIdx[cu]; exists {
			if sources[idx].Title == sources[idx].Domain && title != dom && title != "" {
				sources[idx].Title = title
			}
			return
		}
		seenIdx[cu] = len(sources)
		sources = append(sources, protocol.SourceItem{
			ID:     fmt.Sprintf("r%d", len(sources)+1),
			Title:  title,
			URL:    cu,
			Domain: dom,
			Via:    []string{cfg.DisplayName},
		})
	}

	for _, outItem := range parsed.Output {
		switch outItem.Type {
		case "web_search_call":
			for _, src := range outItem.Action.Sources {
				addSource(src.URL, src.Title)
			}
		case "message", "":
			for _, cItem := range outItem.Content {
				if (cItem.Type == "" || cItem.Type == "output_text" || cItem.Type == "text") && cItem.Text != "" {
					msgText.WriteString(cItem.Text)
				}
				for _, ann := range cItem.Annotations {
					t := ann.Title
					if t == "" {
						t = ann.Name
					}
					addSource(ann.URL, t)
				}
			}
		}
	}

	finalStr := msgText.String()
	if strings.TrimSpace(finalStr) == "" && strings.TrimSpace(parsed.OutputText) != "" {
		finalStr = parsed.OutputText
	}
	if protocol.StripThinkText(finalStr) == "" {
		return nil, fmt.Errorf("%s Responses 未返回有效正文", cfg.DisplayName)
	}
	if onStream != nil {
		onStream(finalStr)
	}
	return &GroundedResponse{
		ProviderID:   cfg.ProviderID,
		ProviderName: cfg.DisplayName,
		Text:         finalStr,
		Sources:      sources,
		IsOffline:    !useNativeWeb,
	}, nil
}

// 4. OpenAI-Compatible Official Streaming Adapter:
// Covers Alibaba Bailian Qwen, Tencent Cloud TokenHub (hy4 / hy4-flash + web_search_options) & legacy Hunyuan,
// DeepSeek Official, Zhipu GLM-4-Flash (¥0 free), Local Ollama, and OpenRouter.
func (c *Client) callOpenAICompatOfficial(
	ctx context.Context,
	cfg protocol.ProviderConfig,
	sysPrompt, usrPrompt string,
	useNativeWeb bool,
	opts CallOptions,
	onStream StreamChunkCallback,
) (*GroundedResponse, error) {
	res, err := c.doOpenAICompatAttempt(ctx, cfg, sysPrompt, usrPrompt, useNativeWeb, opts, false, onStream)
	if err != nil && cfg.ProviderID == "qwen" && opts.DisableThinking {
		var stErr *httpStatusError
		if errors.As(err, &stErr) && stErr.StatusCode == 400 && strings.Contains(strings.ToLower(stErr.Body), "enable_thinking") {
			return c.doOpenAICompatAttempt(ctx, cfg, sysPrompt, usrPrompt, useNativeWeb, opts, true, onStream)
		}
	}
	return res, err
}

func (c *Client) doOpenAICompatAttempt(
	ctx context.Context,
	cfg protocol.ProviderConfig,
	sysPrompt, usrPrompt string,
	useNativeWeb bool,
	opts CallOptions,
	forceMinThinkingRetry bool,
	onStream StreamChunkCallback,
) (*GroundedResponse, error) {
	endpoint := cfg.OfficialURL
	if endpoint == "" {
		return nil, errors.New("missing official endpoint URL")
	}

	isTokenHub := IsTokenHubURL(endpoint)
	isTokenHubHyThinking := isTokenHub && IsHunyuanTokenHubThinkingModel(cfg.ModelID)
	isPureReasoner := IsPureReasoningModel(cfg.ModelID)
	isQwenHybrid := !isTokenHub && cfg.ProviderID == "qwen" && IsQwenHybridThinkingModel(cfg.ModelID)
	isTokenHubQwenHybrid := isTokenHub && IsQwenHybridThinkingModel(cfg.ModelID)

	bodyMap := map[string]any{
		"model": cfg.ModelID,
		"messages": []map[string]string{
			{"role": "system", "content": sysPrompt},
			{"role": "user", "content": usrPrompt},
		},
		"stream": true,
	}

	switch {
	case forceMinThinkingRetry:
		bodyMap["enable_thinking"] = true
		bodyMap["thinking_budget"] = 512
	case isTokenHubHyThinking:
		// Tencent TokenHub Hy4 / Hy4-flash / Hy3 uses reasoning_effort="no_think" to disable thinking
		// (NEVER send Qwen's enable_thinking:false to Hy4/Hy3!)
		if opts.DisableThinking {
			bodyMap["reasoning_effort"] = "no_think"
			bodyMap["temperature"] = 0.2
		}
		// When !DisableThinking, omit temperature=0.2 and allow default reasoning_effort="high"
	case isQwenHybrid || isTokenHubQwenHybrid:
		if !opts.DisableThinking {
			bodyMap["enable_thinking"] = true
			if !isTokenHub {
				bodyMap["thinking_budget"] = 2048
			}
		} else {
			bodyMap["enable_thinking"] = false
			bodyMap["temperature"] = 0.2
		}
	case isPureReasoner:
		// Never pass enable_thinking:false or temperature:0.2 to pure reasoners
	default:
		bodyMap["temperature"] = 0.2
	}

	if useNativeWeb {
		if isTokenHub {
			// Tencent Cloud TokenHub Chat API native web search standard (replaces legacy enable_enhancement)
			bodyMap["web_search_options"] = map[string]any{
				"enable": true,
			}
		} else {
			switch cfg.ProviderID {
			case "qwen":
				bodyMap["enable_search"] = true
				bodyMap["search_options"] = map[string]any{
					"forced_search":   true,
					"enable_source":   true,
					"search_strategy": "max",
				}
				bodyMap["stream_options"] = map[string]any{
					"include_usage": true,
				}
			case "hunyuan":
				// Legacy api.hunyuan.cloud.tencent.com compatibility
				bodyMap["enable_enhancement"] = true
				bodyMap["force_search_enhancement"] = true
				bodyMap["search_info"] = true
			}
		}
	}

	payload, _ := json.Marshal(bodyMap)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s 请求超时或网络中断: %w", cfg.DisplayName, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		errB, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, &httpStatusError{StatusCode: resp.StatusCode, Provider: cfg.DisplayName, Body: string(errB)}
	}

	var fullText strings.Builder
	var sources []protocol.SourceItem
	seen := make(map[string]bool)
	var reasoningOnce sync.Once

	addExtractedSource := func(rawURL, title, name, site string) {
		cu := sanitize.CleanURL(rawURL)
		if cu == "" || seen[cu] {
			return
		}
		seen[cu] = true
		label := strings.TrimSpace(title)
		if label == "" {
			label = strings.TrimSpace(name)
		}
		if label == "" {
			label = strings.TrimSpace(site)
		}
		if label == "" {
			label = sanitize.ExtractDomain(cu)
		}
		sources = append(sources, protocol.SourceItem{
			ID:     fmt.Sprintf("q%d", len(sources)+1),
			Title:  label,
			URL:    cu,
			Domain: sanitize.ExtractDomain(cu),
			Via:    []string{cfg.DisplayName},
		})
	}

	type searchResultEntry struct {
		Title string `json:"title"`
		Name  string `json:"name"`
		Site  string `json:"site"`
		URL   string `json:"url"`
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		var chunk struct {
			Error *struct {
				Code    any    `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
			Choices []struct {
				Delta struct {
					Content          string              `json:"content"`
					ReasoningContent string              `json:"reasoning_content"`
					SearchResults    []searchResultEntry `json:"search_results"`
				} `json:"delta"`
				Message struct {
					Content          string              `json:"content"`
					ReasoningContent string              `json:"reasoning_content"`
					SearchResults    []searchResultEntry `json:"search_results"`
				} `json:"message"`
			} `json:"choices"`
			SearchResults []searchResultEntry `json:"search_results"`
			SearchInfo    struct {
				SearchResults []searchResultEntry `json:"search_results"`
			} `json:"search_info"`
		}
		if json.Unmarshal([]byte(data), &chunk) == nil {
			if chunk.Error != nil && chunk.Error.Message != "" {
				return nil, fmt.Errorf("%s 流式返回错误: %s", cfg.DisplayName, chunk.Error.Message)
			}
			for _, ch := range chunk.Choices {
				rc := ch.Delta.ReasoningContent
				if rc == "" {
					rc = ch.Message.ReasoningContent
				}
				if rc != "" && fullText.Len() == 0 && opts.OnReasoning != nil {
					reasoningOnce.Do(opts.OnReasoning)
				}
				txt := ch.Delta.Content
				if txt == "" {
					txt = ch.Message.Content
				}
				if txt != "" {
					fullText.WriteString(txt)
					if onStream != nil {
						onStream(txt)
					}
				}
				for _, sr := range ch.Delta.SearchResults {
					addExtractedSource(sr.URL, sr.Title, sr.Name, sr.Site)
				}
				for _, sr := range ch.Message.SearchResults {
					addExtractedSource(sr.URL, sr.Title, sr.Name, sr.Site)
				}
			}
			for _, sr := range chunk.SearchResults {
				addExtractedSource(sr.URL, sr.Title, sr.Name, sr.Site)
			}
			for _, sr := range chunk.SearchInfo.SearchResults {
				addExtractedSource(sr.URL, sr.Title, sr.Name, sr.Site)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("%s 流式传输异常中断（可能耗时超限或网络断开）: %w", cfg.DisplayName, err)
	}
	if protocol.StripThinkText(fullText.String()) == "" {
		return nil, fmt.Errorf("%s 未生成有效正文（思考预算耗尽或返回为空）", cfg.DisplayName)
	}

	return &GroundedResponse{
		ProviderID:   cfg.ProviderID,
		ProviderName: cfg.DisplayName,
		Text:         fullText.String(),
		Sources:      sources,
		IsOffline:    !useNativeWeb,
	}, nil
}
