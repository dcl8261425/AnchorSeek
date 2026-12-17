// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package mobile

import (
	"context"
	"encoding/json"

	"github.com/anchorseek/anchorseek/pkg/dualsoulpdf"
	"github.com/anchorseek/anchorseek/pkg/protocol"
	"github.com/anchorseek/anchorseek/pkg/sanitize"
	"github.com/anchorseek/anchorseek/pkg/ulid"
	"github.com/anchorseek/anchorseek/pkg/wasmplugin"
	"github.com/anchorseek/anchorseek/pkg/websearch"
)

// CoreBridge exposes gomobile-compatible (simple string/[]byte signatures) pure-Go capabilities
// to the Native Android Kotlin shell, guaranteeing 100% protocol parity across Desktop & Android:
// 1. Hand-written BraceDepthScanner NDJSON streaming parser
// 2. Dual-Soul PDF ISO-32000 zlib packer & <2ms lossless AnchorPack extractor
// 3. Anti-Ad URL sanitizer, AnchorHub/1.0 relative mirror URL resolver & HTML clean-text purifier
// 4. Wazero zero-privilege WebAssembly plugin sandbox (auto-Interpreter mode on GOOS=android)
// 5. Monotonic ULID generator

func GenerateULID() string {
	return ulid.New()
}

func SanitizeCleanURL(rawURL string) string {
	return sanitize.CleanURL(rawURL)
}

func ResolveHubPackURL(indexURL, packURL string) (string, error) {
	return websearch.ResolveHubPackURL(indexURL, packURL)
}

func ExtractCleanWebText(rawHTML string, maxRunes int) string {
	title, body := sanitize.ExtractCleanPageText(rawHTML, maxRunes)
	if title != "" {
		return title + "\n" + body
	}
	return body
}

func ParseStreamingNDJSON(rawModelOutput string) (string, error) {
	sc := protocol.NewBraceDepthScanner()
	blocks := sc.Feed(rawModelOutput)
	blocks = append(blocks, sc.Finalize()...)
	out, err := json.Marshal(blocks)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func PackDualSoulPDF(printedPDFBytes []byte, anchorPackJSON string) ([]byte, error) {
	var pack protocol.AnchorPack
	if err := json.Unmarshal([]byte(anchorPackJSON), &pack); err != nil {
		return nil, err
	}
	return dualsoulpdf.InjectAnchorPackIntoPDF(printedPDFBytes, pack)
}

func UnpackDualSoulPDF(pdfBytes []byte) (string, error) {
	pack, err := dualsoulpdf.ExtractAnchorPackFromPDF(pdfBytes)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(pack)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func RunWasmSearchPlugin(wasmBytes []byte, query string) (string, error) {
	sb := wasmplugin.NewSandbox("")
	inJSON, _ := json.Marshal(map[string]string{"query": query})
	out, err := sb.ExecuteWasmTransform(context.Background(), wasmBytes, inJSON, nil)
	if err != nil {
		return "", err
	}
	return string(out), nil
}
