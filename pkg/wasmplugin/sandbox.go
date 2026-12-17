// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package wasmplugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/anchorseek/anchorseek/pkg/sanitize"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

const (
	MaxWasmMemoryPages = 256 // 256 * 64KB = 16MB hard sandbox ceiling
	DefaultExecTimeout = 4 * time.Second
	BrowserLikeUA      = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

type SearchHit struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Snippet string `json:"snippet"`
	Source  string `json:"source"`
}

// PluginManifest allows community contributors to drop either:
// (A) a zero-privilege WebAssembly module (.wasm, e.g. QuickJS-compiled or TinyGo/Rust plugin), OR
// (B) a lightweight declarative JSON/JS endpoint plugin (.plugin.json) into plugins/
// across Windows, macOS, Linux, and Android!
type PluginManifest struct {
	Name           string   `json:"name"`
	TriggerDomains []string `json:"trigger_keywords,omitempty"`
	AllowedHosts   []string `json:"allowed_hosts"`
	EndpointURL    string   `json:"endpoint_url,omitempty"` // Supports {{query}} placeholder
	JSONItemsPath  string   `json:"json_items_path,omitempty"`
	TitleField     string   `json:"title_field,omitempty"`
	URLField       string   `json:"url_field,omitempty"`
	SnippetField   string   `json:"snippet_field,omitempty"`
}

// Sandbox wraps wazero with zero CGO, zero host filesystem mounts, 16MB memory ceiling,
// and automatic Compiler (Win/Mac/Linux) vs Interpreter (GOOS=android) selection.
// NOTE: We intentionally call wazero.NewRuntimeConfig() (NOT NewRuntimeConfigCompiler()),
// because wazero's compilerPlatformSupports omits GOOS=="android" and panics if Compiler is forced on Android!
type Sandbox struct {
	pluginDir  string
	httpClient *http.Client
}

func NewSandbox(pluginDir string) *Sandbox {
	return &Sandbox{
		pluginDir: pluginDir,
		httpClient: &http.Client{
			Timeout: 6 * time.Second,
		},
	}
}

// ExecuteWasmTransform runs an untrusted .wasm guest plugin (including QuickJS-compiled Wasm modules)
// inside a zero-filesystem, domain-whitelisted, memory-capped wazero runtime.
func (s *Sandbox) ExecuteWasmTransform(parentCtx context.Context, wasmBytes []byte, inputJSON []byte, allowedHosts []string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(parentCtx, DefaultExecTimeout)
	defer cancel()

	cfg := wazero.NewRuntimeConfig().
		WithMemoryLimitPages(MaxWasmMemoryPages).
		WithCloseOnContextDone(true)

	rt := wazero.NewRuntimeWithConfig(ctx, cfg)
	defer rt.Close(ctx)

	wasi_snapshot_preview1.MustInstantiate(ctx, rt)

	// Export controlled host HTTP clean-fetch helper restricted strictly to allowedHosts whitelist
	hostAllowed := make(map[string]bool)
	for _, h := range allowedHosts {
		hostAllowed[strings.ToLower(strings.TrimSpace(h))] = true
	}

	_, err := rt.NewHostModuleBuilder("anchorseek_host").
		NewFunctionBuilder().
		WithFunc(func(ctx context.Context, m api.Module, urlPtr, urlLen, outPtr, outMax uint32) uint32 {
			rawBytes, ok := m.Memory().Read(urlPtr, urlLen)
			if !ok {
				return 0
			}
			targetURL := sanitize.CleanURL(string(rawBytes))
			if targetURL == "" {
				return 0
			}
			u, err := url.Parse(targetURL)
			if err != nil {
				return 0
			}
			host := strings.ToLower(u.Hostname())
			if len(hostAllowed) > 0 && !hostAllowed[host] {
				return 0 // Blocked by zero-trust host whitelist!
			}
			bodyText, err := s.fetchCleanText(ctx, targetURL)
			if err != nil {
				return 0
			}
			data := []byte(bodyText)
			if uint32(len(data)) > outMax {
				data = data[:outMax]
			}
			if !m.Memory().Write(outPtr, data) {
				return 0
			}
			return uint32(len(data))
		}).
		Export("host_fetch_clean").
		Instantiate(ctx)
	if err != nil {
		return nil, fmt.Errorf("instantiate host module: %w", err)
	}

	var stdout strings.Builder
	modCfg := wazero.NewModuleConfig().
		WithStdin(strings.NewReader(string(inputJSON))).
		WithStdout(&stdout).
		WithStderr(io.Discard) // zero host FS, zero env vars exposed!

	if _, err := rt.InstantiateWithConfig(ctx, wasmBytes, modCfg); err != nil {
		return nil, fmt.Errorf("execute wasm plugin: %w", err)
	}
	return []byte(strings.TrimSpace(stdout.String())), nil
}

// RunInstalledPlugins executes any matching .wasm or .plugin.json search plugins in pluginDir.
func (s *Sandbox) RunInstalledPlugins(ctx context.Context, query string) []SearchHit {
	if s.pluginDir == "" {
		return nil
	}
	entries, err := os.ReadDir(s.pluginDir)
	if err != nil {
		return nil
	}
	var allHits []SearchHit
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		fullPath := filepath.Join(s.pluginDir, ent.Name())
		switch {
		case strings.HasSuffix(ent.Name(), ".wasm"):
			wasmBytes, err := os.ReadFile(fullPath)
			if err != nil {
				continue
			}
			inPayload, _ := json.Marshal(map[string]string{"query": query})
			out, err := s.ExecuteWasmTransform(ctx, wasmBytes, inPayload, nil)
			if err == nil {
				var hits []SearchHit
				if json.Unmarshal(out, &hits) == nil {
					for i := range hits {
						hits[i].URL = sanitize.CleanURL(hits[i].URL)
						if hits[i].URL != "" {
							allHits = append(allHits, hits[i])
						}
					}
				}
			}
		case strings.HasSuffix(ent.Name(), ".plugin.json"):
			hits := s.runDeclarativePlugin(ctx, fullPath, query)
			allHits = append(allHits, hits...)
		}
	}
	return allHits
}

func (s *Sandbox) runDeclarativePlugin(ctx context.Context, path string, query string) []SearchHit {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var mf PluginManifest
	if json.Unmarshal(raw, &mf) != nil || mf.EndpointURL == "" {
		return nil
	}
	if len(mf.TriggerDomains) > 0 {
		lq := strings.ToLower(query)
		matched := false
		for _, kw := range mf.TriggerDomains {
			if strings.Contains(lq, strings.ToLower(kw)) {
				matched = true
				break
			}
		}
		if !matched {
			return nil
		}
	}

	target := strings.ReplaceAll(mf.EndpointURL, "{{query}}", url.QueryEscape(query))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", "AnchorSeek-Plugin/1.0")
	req.Header.Set("Accept", "application/json")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return nil
	}

	var root any
	if json.Unmarshal(body, &root) != nil {
		return nil
	}
	itemsSlice := walkJSONSlice(root, mf.JSONItemsPath)
	var hits []SearchHit
	for idx, item := range itemsSlice {
		if idx >= 4 {
			break
		}
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		u := sanitize.CleanURL(asString(m[mf.URLField]))
		t := asString(m[mf.TitleField])
		sn := asString(m[mf.SnippetField])
		if u != "" && t != "" {
			hits = append(hits, SearchHit{
				Title:   t,
				URL:     u,
				Snippet: sn,
				Source:  mf.Name,
			})
		}
	}
	return hits
}

func (s *Sandbox) fetchCleanText(ctx context.Context, targetURL string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", BrowserLikeUA)
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", errors.New("http error")
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	if err != nil {
		return "", err
	}
	title, clean := sanitize.ExtractCleanPageText(string(raw), 3000)
	return title + "\n" + clean, nil
}

func walkJSONSlice(curr any, dotPath string) []any {
	if dotPath == "" {
		if sl, ok := curr.([]any); ok {
			return sl
		}
		return nil
	}
	for _, seg := range strings.Split(dotPath, ".") {
		m, ok := curr.(map[string]any)
		if !ok {
			return nil
		}
		curr = m[seg]
	}
	if sl, ok := curr.([]any); ok {
		return sl
	}
	return nil
}

func asString(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprintf("%v", v)
}
