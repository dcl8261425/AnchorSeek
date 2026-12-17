// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package wasmplugin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// minimalWasiStdoutModule builds a valid WebAssembly binary (WASM v1 magic + sections)
// that writes a static JSON SearchHit array to stdout (fd=1) via wasi_snapshot_preview1.fd_write.
// This verifies wazero.NewRuntimeConfig() execution without requiring external tinygo/cargo in CI.
func minimalWasiStdoutModule(jsonPayload string) []byte {
	payload := []byte(jsonPayload)
	// Memory layout:
	// [0..3]: iov.buf_ptr = 16 (little-endian: 0x10, 0x00, 0x00, 0x00)
	// [4..7]: iov.buf_len = len(payload)
	// [8..11]: nwritten scratch
	// [16..16+len]: payload bytes
	pLen := len(payload)
	memInit := make([]byte, 16+pLen)
	memInit[0] = 16
	memInit[4] = byte(pLen & 0xff)
	memInit[5] = byte((pLen >> 8) & 0xff)
	copy(memInit[16:], payload)

	encodeULEB := func(v int) []byte {
		var out []byte
		for {
			b := byte(v & 0x7f)
			v >>= 7
			if v != 0 {
				b |= 0x80
			}
			out = append(out, b)
			if v == 0 {
				break
			}
		}
		return out
	}
	section := func(id byte, body []byte) []byte {
		res := []byte{id}
		res = append(res, encodeULEB(len(body))...)
		res = append(res, body...)
		return res
	}

	// Type 0: (i32,i32,i32,i32)->(i32) for fd_write; Type 1: ()->() for _start
	typeSec := []byte{
		0x02,
		0x60, 0x04, 0x7f, 0x7f, 0x7f, 0x7f, 0x01, 0x7f,
		0x60, 0x00, 0x00,
	}

	// Import wasi_snapshot_preview1.fd_write (func 0, type 0)
	modName := "wasi_snapshot_preview1"
	fnName := "fd_write"
	impBody := []byte{0x01, byte(len(modName))}
	impBody = append(impBody, []byte(modName)...)
	impBody = append(impBody, byte(len(fnName)))
	impBody = append(impBody, []byte(fnName)...)
	impBody = append(impBody, 0x00, 0x00)

	// Function section: 1 defined func using Type 1
	funcSec := []byte{0x01, 0x01}

	// Memory section: 1 memory, min 1 page, max 2 pages
	memSec := []byte{0x01, 0x01, 0x01, 0x02}

	// Export section: export "memory" (mem 0) and "_start" (func 1)
	expBody := []byte{0x02}
	expBody = append(expBody, byte(len("memory")))
	expBody = append(expBody, []byte("memory")...)
	expBody = append(expBody, 0x02, 0x00)
	expBody = append(expBody, byte(len("_start")))
	expBody = append(expBody, []byte("_start")...)
	expBody = append(expBody, 0x00, 0x01)

	// Code section for func 1 (_start):
	// i32.const 1 (stdout), i32.const 0 (iovs), i32.const 1 (iovs_len), i32.const 8 (nwritten)
	// call 0 (fd_write), drop, end
	fnCode := []byte{
		0x00, // 0 locals
		0x41, 0x01,
		0x41, 0x00,
		0x41, 0x01,
		0x41, 0x08,
		0x10, 0x00,
		0x1a,
		0x0b,
	}
	codeBody := []byte{0x01}
	codeBody = append(codeBody, encodeULEB(len(fnCode))...)
	codeBody = append(codeBody, fnCode...)

	// Data section: active segment at memory 0, offset i32.const 0
	dataBody := []byte{0x01, 0x00, 0x41, 0x00, 0x0b}
	dataBody = append(dataBody, encodeULEB(len(memInit))...)
	dataBody = append(dataBody, memInit...)

	wasm := []byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00}
	wasm = append(wasm, section(1, typeSec)...)
	wasm = append(wasm, section(2, impBody)...)
	wasm = append(wasm, section(3, funcSec)...)
	wasm = append(wasm, section(5, memSec)...)
	wasm = append(wasm, section(7, expBody)...)
	wasm = append(wasm, section(10, codeBody)...)
	wasm = append(wasm, section(11, dataBody)...)
	return wasm
}

func TestWasmSandboxExecuteAndURLSanitize(t *testing.T) {
	pluginDir := t.TempDir()
	rawHits := `[{"title":"Elden Ring Varré Wiki","url":"https://eldenring.wiki.fextralife.com/White+Mask+Varre?utm_source=ads&gclid=999","snippet":"Mohgwyn Dynasty questline","source":"WasmWikiPlugin"}]`
	wasmBytes := minimalWasiStdoutModule(rawHits)

	if err := os.WriteFile(filepath.Join(pluginDir, "elden_wiki.wasm"), wasmBytes, 0o600); err != nil {
		t.Fatalf("write wasm plugin: %v", err)
	}

	sb := NewSandbox(pluginDir)
	hits := sb.RunInstalledPlugins(context.Background(), "白面具支线")
	if len(hits) != 1 {
		t.Fatalf("expected 1 wasm plugin hit, got %d", len(hits))
	}
	if strings.Contains(hits[0].URL, "utm_source") || strings.Contains(hits[0].URL, "gclid") {
		t.Fatalf("expected tracking params stripped from wasm output URL, got %s", hits[0].URL)
	}
	if hits[0].Title != "Elden Ring Varré Wiki" {
		t.Fatalf("unexpected hit title: %s", hits[0].Title)
	}
}

func TestDeclarativePluginExecution(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"items": [
				{
					"full_name": "anchorseek/anchorseek",
					"html_url": "https://github.com/anchorseek/anchorseek?utm_medium=referral&spm=1001.2014",
					"description": "Zero-chat structured intent search engine"
				}
			]
		}`))
	}))
	defer ts.Close()

	u, _ := url.Parse(ts.URL)
	pluginDir := t.TempDir()
	manifest := PluginManifest{
		Name:           "TestGitHubClean",
		TriggerDomains: []string{"github", "开源"},
		AllowedHosts:   []string{u.Hostname()},
		EndpointURL:    ts.URL + "/search?q={{query}}",
		JSONItemsPath:  "items",
		TitleField:     "full_name",
		URLField:       "html_url",
		SnippetField:   "description",
	}
	rawMf, _ := json.Marshal(manifest)
	if err := os.WriteFile(filepath.Join(pluginDir, "test_gh.plugin.json"), rawMf, 0o600); err != nil {
		t.Fatalf("write declarative plugin: %v", err)
	}

	sb := NewSandbox(pluginDir)

	// Non-matching query should skip plugin cleanly
	if skipped := sb.RunInstalledPlugins(context.Background(), "糖醋排骨怎么做"); len(skipped) != 0 {
		t.Fatalf("expected non-matching query to skip plugin, got %d hits", len(skipped))
	}

	// Matching query should execute and strip tracking params
	hits := sb.RunInstalledPlugins(context.Background(), "开源搜索引擎 github")
	if len(hits) != 1 {
		t.Fatalf("expected 1 declarative plugin hit, got %d", len(hits))
	}
	if hits[0].URL != "https://github.com/anchorseek/anchorseek" {
		t.Fatalf("expected clean URL, got %s", hits[0].URL)
	}
}
