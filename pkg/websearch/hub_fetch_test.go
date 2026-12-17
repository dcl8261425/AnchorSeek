// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package websearch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/anchorseek/anchorseek/pkg/protocol"
)

func TestResolveHubPackURL_RelativeMirrorCompatibility(t *testing.T) {
	cases := []struct {
		indexURL string
		packURL  string
		want     string
	}{
		{
			indexURL: "https://raw.githubusercontent.com/alice/minifig-hub/main/index.json",
			packURL:  "./packs/minifigure-uv-pad.anchor.json",
			want:     "https://raw.githubusercontent.com/alice/minifig-hub/main/packs/minifigure-uv-pad.anchor.json",
		},
		{
			indexURL: "https://cdn.jsdelivr.net/gh/alice/minifig-hub@main/index.json",
			packURL:  "packs/elden-ring.anchor.json",
			want:     "https://cdn.jsdelivr.net/gh/alice/minifig-hub@main/packs/elden-ring.anchor.json",
		},
		{
			indexURL: "https://alice.github.io/anchor-hub/index.json",
			packURL:  "https://releases.example.com/custom.anchor.json",
			want:     "https://releases.example.com/custom.anchor.json",
		},
	}
	for _, tc := range cases {
		got, err := ResolveHubPackURL(tc.indexURL, tc.packURL)
		if err != nil {
			t.Fatalf("ResolveHubPackURL(%q, %q) unexpected error: %v", tc.indexURL, tc.packURL, err)
		}
		if got != tc.want {
			t.Fatalf("ResolveHubPackURL(%q, %q) = %q, want %q", tc.indexURL, tc.packURL, got, tc.want)
		}
	}

	if _, err := ResolveHubPackURL("https://alice.github.io/index.json", "javascript:alert(1)"); err == nil {
		t.Fatalf("expected non-http scheme to be rejected")
	}
}

func TestHubFetcher_ProductionBlocksLoopbackSSRF_AndVerifiesSHA256AndPrivacy(t *testing.T) {
	samplePack := protocol.AnchorPack{
		Schema:       protocol.PackSchema,
		PackID:       "01JTESTHUBPACK00000000001",
		ExportedAtMS: 1797590000000,
		DomainGroup:  "乐高与积木人仔收藏",
		ClusterTitle: "UV与移印工艺实证",
		Nodes: []protocol.AnchorPackNode{
			{
				NodeID:       "01JTESTHUBNODE01",
				SortOrder:    10,
				Role:         protocol.RoleChapter,
				ChapterTitle: "工艺对比",
				Blocks: []protocol.NDJSONBlock{
					{Block: protocol.BlockQuickVerdict, Title: "核心定论", Summary: "PAD移印耐磨，3D树脂重立体造型"},
				},
			},
		},
	}
	packBytes, _ := json.Marshal(samplePack)
	sum := sha256.Sum256(packBytes)
	validSHA := hex.EncodeToString(sum[:])

	privateLeakBytes := []byte(`{"schema":"AnchorBackup/1.0","scope":"PRIVATE_DO_NOT_SHARE","clusters":[]}`)
	privSum := sha256.Sum256(privateLeakBytes)
	privSHA := hex.EncodeToString(privSum[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/hub/index.json":
			idx := protocol.HubIndex{
				Schema:      protocol.HubSchema,
				HubID:       "test-craft-hub",
				HubTitle:    "测试人仔工艺订阅源",
				Maintainer:  "tester",
				UpdatedAtMS: 1797590000000,
				Packs: []protocol.HubPackEntry{
					{
						PackID:       samplePack.PackID,
						DomainGroup:  samplePack.DomainGroup,
						ClusterTitle: samplePack.ClusterTitle,
						NodeCount:    1,
						UpdatedAtMS:  1797590000000,
						PackURL:      "./packs/uv-pad.anchor.json",
						SHA256:       validSHA,
					},
				},
			}
			_ = json.NewEncoder(w).Encode(idx)
		case "/hub/packs/uv-pad.anchor.json":
			_, _ = w.Write(packBytes)
		case "/hub/packs/private.anchor.json":
			_, _ = w.Write(privateLeakBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// 1. Production HubFetcher MUST block 127.0.0.1 loopback SSRF!
	prodFetcher := NewHubFetcher()
	if _, _, err := prodFetcher.FetchHubIndex(context.Background(), srv.URL+"/hub/index.json"); err == nil {
		t.Fatalf("expected production HubFetcher to block loopback 127.0.0.1 SSRF!")
	}

	// 2. Test client verifies valid index.json + relative pack resolution + valid SHA-256
	testFetcher := NewHubFetcherWithClient(srv.Client())
	idx, normURL, err := testFetcher.FetchHubIndex(context.Background(), srv.URL+"/hub/index.json")
	if err != nil {
		t.Fatalf("FetchHubIndex failed: %v", err)
	}
	if idx.HubID != "test-craft-hub" || len(idx.Packs) != 1 {
		t.Fatalf("unexpected HubIndex: %+v", idx)
	}

	gotPack, gotSHA, err := testFetcher.FetchHubAnchorPack(context.Background(), normURL, idx.Packs[0].PackURL, validSHA)
	if err != nil {
		t.Fatalf("FetchHubAnchorPack valid SHA-256 failed: %v", err)
	}
	if gotSHA != validSHA || gotPack.PackID != samplePack.PackID {
		t.Fatalf("unexpected pack or sha: gotSHA=%s pack=%+v", gotSHA, gotPack)
	}

	// 3. Tampered SHA-256 MUST be rejected!
	_, _, err = testFetcher.FetchHubAnchorPack(context.Background(), normURL, idx.Packs[0].PackURL, strings.Repeat("0", 64))
	if err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("expected SHA-256 mismatch error, got: %v", err)
	}

	// 4. PRIVATE_DO_NOT_SHARE personal backup masquerading as a hub pack MUST be blocked!
	_, _, err = testFetcher.FetchHubAnchorPack(context.Background(), normURL, "./packs/private.anchor.json", privSHA)
	if err == nil || !strings.Contains(err.Error(), "PRIVATE_DO_NOT_SHARE") {
		t.Fatalf("expected PRIVATE_DO_NOT_SHARE block, got: %v", err)
	}
}
