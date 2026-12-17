// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package websearch

import (
	"context"
	"net"
	"net/netip"
	"strings"
	"testing"
)

func TestSSRFGuard_UnmapsIPv4InIPv6AndBlocksPrivateRanges(t *testing.T) {
	blockedAddrs := []string{
		"127.0.0.1",
		"::1",
		"::ffff:127.0.0.1",
		"::ffff:192.168.1.10",
		"::ffff:169.254.169.254",
		"10.0.0.5",
		"172.16.5.4",
		"169.254.169.254",
		"100.64.0.10",
		"fe80::1",
		"0.0.0.0",
	}
	for _, s := range blockedAddrs {
		addr, err := netip.ParseAddr(s)
		if err != nil {
			t.Fatalf("parse %s: %v", s, err)
		}
		if !IsDisallowedTargetIP(addr) {
			t.Fatalf("SSRF guard failed to block %s (unmapped=%s)", s, addr.Unmap())
		}
	}

	publicAddr := netip.MustParseAddr("1.1.1.1")
	if IsDisallowedTargetIP(publicAddr) {
		t.Fatalf("SSRF guard falsely blocked public IP 1.1.1.1")
	}

	// Verify DialSSRFSafe rejects DNS rebinding resolving to ::ffff:127.0.0.1
	dialer := &net.Dialer{}
	_, err := DialSSRFSafe(context.Background(), dialer, "tcp", "rebind.example.com:443", func(ctx context.Context, network, host string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("::ffff:127.0.0.1")}, nil
	})
	if err == nil || !strings.Contains(err.Error(), "ssrf guard") {
		t.Fatalf("expected DialSSRFSafe to block ::ffff:127.0.0.1 DNS resolution, got %v", err)
	}
}

func TestExtractHomepageStructuredMeta_BeforeScriptStrip(t *testing.T) {
	rawHTML := `<!DOCTYPE html><html><head>
		<title>CraftAStore · Turnkey Private VIP Mall</title>
		<meta content="买断制私域独立站，0%平台抽成，内置8语种GEO与一番赏组件" name="description">
		<script type="application/ld+json">{"@type":"SoftwareApplication","name":"CraftAStore","offers":{"price":"Buyout"}}</script>
		<script>console.log("analytics noise");</script>
	</head><body><main><p>支持自有服务器一键部署与完整数据库主权，零交易佣金。</p></main></body></html>`

	title, summary := ExtractHomepageStructuredMeta(rawHTML)
	if !strings.Contains(title, "CraftAStore") {
		t.Fatalf("unexpected homepage title: %q", title)
	}
	if !strings.Contains(summary, "买断制私域独立站") || !strings.Contains(summary, "SoftwareApplication") {
		t.Fatalf("failed to preserve attribute-reversed meta description or JSON-LD before script stripping:\n%s", summary)
	}
}

func TestSliceBingAlgoBlocks_HandlesNestedLiWithoutEarlyTruncation(t *testing.T) {
	html := `<ol id="b_results">
		<li class="b_algo"><h2><a href="https://eldenring.wiki.example.com/varre">白面具梵雷支线</a></h2>
			<ul class="b_vList"><li>子项1</li><li>子项2</li></ul>
			<div class="b_caption"><p>前往湖之利耶尼亚蔷薇教堂对话拿到溃烂血指，切勿提前击杀蒙格。</p></div>
		</li>
	</ol>`
	blocks := sliceBingAlgoBlocks(html, 5)
	if len(blocks) != 1 || !strings.Contains(blocks[0], "切勿提前击杀蒙格") {
		t.Fatalf("nested </li> truncated b_algo block prematurely: %+v", blocks)
	}
}
