// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package sanitize

import (
	"encoding/base64"
	"reflect"
	"strings"
	"testing"
)

func TestCleanURL_StripsAffiliateAndBlocksXSS(t *testing.T) {
	dirty := "https://www.shopify.com/pricing?utm_source=ads&utm_medium=cpc&aff_id=9988&gclid=abc&plan=basic#promo"
	got := CleanURL(dirty)
	if got != "https://www.shopify.com/pricing?plan=basic" {
		t.Fatalf("expected clean URL keeping non-ad query, got %q", got)
	}
	if CleanURL("javascript:alert(1)") != "" {
		t.Fatalf("failed to block javascript: scheme")
	}
}

func TestCleanURL_BingCkaBase64UnwrapAndRefTypePreserved(t *testing.T) {
	realTarget := "https://gitlab.com/org/repo/-/commits/main?ref_type=heads&utm_source=bing&ref=spam_ref&spm=1001.20"
	b64 := base64.RawURLEncoding.EncodeToString([]byte(realTarget))
	// Include HTML &amp; entity and padding '=' as seen in raw Bing SERP href attributes
	bingWrapped := "https://www.bing.com/ck/a?!&&p=12345&amp;ptn=3&amp;u=a1" + b64 + "==&amp;ntb=1"

	got := CleanURL(bingWrapped)
	want := "https://gitlab.com/org/repo/-/commits/main?ref_type=heads"
	if got != want {
		t.Fatalf("Bing ck/a unwrap & ref_type preservation mismatch:\ngot:  %q\nwant: %q", got, want)
	}
}

func TestExtractExplicitDomainsFromQuery(t *testing.T) {
	q := "请对比 craftastore.com和shopify哪个强，顺便排除 elden.pdf、config.json、main.go、english.msgbnd 以及 fmt.Println"
	got := ExtractExplicitDomainsFromQuery(q)
	want := []string{"craftastore.com"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("explicit domain extraction mismatch: got %+v, want %+v", got, want)
	}
}

func TestExtractURLsFromText_StripsTrailingChineseAndEnglishPunctuation(t *testing.T) {
	txt := "官方定价参考（https://craftastore.com/pricing），以及文档 https://wordpress.org/about/。"
	got := ExtractURLsFromText(txt)
	want := []string{"https://craftastore.com/pricing", "https://wordpress.org/about"}
	// note: trailing slash kept by net/url
	if len(got) != 2 || got[0] != "https://craftastore.com/pricing" || got[1] != "https://wordpress.org/about/" {
		t.Fatalf("unexpected extracted URLs: %+v (want %+v)", got, want)
	}
}

func TestExtractCleanPageText_RemovesAdsAndScripts(t *testing.T) {
	raw := `<html><head><title>白面具支线攻略</title></head><body>
		<script>window.trackAds();</script>
		<div class="ad-banner">点击领取限时优惠</div>
		<article><p>前往湖之利耶尼亚蔷薇教堂对话获得溃烂血指。</p></article>
	</body></html>`
	title, body := ExtractCleanPageText(raw, 500)
	if title != "白面具支线攻略" {
		t.Fatalf("unexpected title: %q", title)
	}
	if strings.Contains(body, "限时优惠") || strings.Contains(body, "trackAds") {
		t.Fatalf("failed to strip ad/script noise: %q", body)
	}
	if !strings.Contains(body, "蔷薇教堂") {
		t.Fatalf("missing clean article content: %q", body)
	}
}
