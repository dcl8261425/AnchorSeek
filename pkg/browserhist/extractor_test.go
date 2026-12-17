//go:build !android

// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package browserhist

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestScanLocalSearchKeywordsPrivacyAndNonLocking(t *testing.T) {
	tmpDir := t.TempDir()
	histPath := filepath.Join(tmpDir, "History")

	db, err := sql.Open("sqlite", histPath)
	if err != nil {
		t.Fatalf("open mock chrome history: %v", err)
	}
	// Keep db open during ScanLocalSearchKeywords to verify non-locking temp-copy extraction!
	defer db.Close()

	if _, err := db.Exec(`CREATE TABLE urls (
		id INTEGER PRIMARY KEY,
		url TEXT NOT NULL,
		title TEXT,
		visit_count INTEGER DEFAULT 1,
		last_visit_time INTEGER NOT NULL
	)`); err != nil {
		t.Fatalf("create urls table: %v", err)
	}

	const webkitEpochOffsetSec = 11644473600
	nowWebkit := (time.Now().Unix() + webkitEpochOffsetSec) * 1_000_000

	entries := []struct {
		url string
		ts  int64
	}{
		// Valid search engine queries that SHOULD be extracted
		{"https://www.google.com/search?q=%E8%89%BE%E5%B0%94%E7%99%BB%E6%B3%95%E7%8E%AF+%E7%99%BD%E9%9D%A2%E5%85%B7%E6%94%AF%E7%BA%BF&oq=elden", nowWebkit - 10_000_000},
		{"https://www.baidu.com/s?wd=Shopify+%E7%8B%AC%E7%AB%8B%E7%AB%99%E6%89%8B%E7%BB%AD%E8%B4%B9&rsv_spt=1", nowWebkit - 20_000_000},
		{"https://cn.bing.com/search?q=CraftAStore+vs+Shopify", nowWebkit - 30_000_000},
		// Sensitive private URLs that MUST BE 100% DISCARDED
		{"https://mail.google.com/mail/u/0/#inbox/FMfcgzSecretThread", nowWebkit - 5_000_000},
		{"https://mybank.example.com/account/transfer?token=SUPER_SECRET_JWT&q=not_a_search_engine", nowWebkit - 4_000_000},
		{"http://192.168.1.10:8080/admin?wd=internal_secret", nowWebkit - 3_000_000},
	}

	for _, e := range entries {
		if _, err := db.Exec(`INSERT INTO urls (url, last_visit_time) VALUES (?, ?)`, e.url, e.ts); err != nil {
			t.Fatalf("insert url: %v", err)
		}
	}

	keywords, err := ScanLocalSearchKeywords(histPath, 90, 50)
	if err != nil {
		t.Fatalf("ScanLocalSearchKeywords failed: %v", err)
	}
	if len(keywords) != 3 {
		t.Fatalf("expected exactly 3 public search keywords (and 0 private URLs), got %d: %+v", len(keywords), keywords)
	}

	joined := ""
	for _, kw := range keywords {
		joined += kw.Engine + ":" + kw.Query + " | "
		if strings.Contains(kw.Query, "SECRET") || strings.Contains(kw.Query, "internal") {
			t.Fatalf("privacy leak detected in extracted keyword: %+v", kw)
		}
	}
	if !strings.Contains(joined, "Google:艾尔登法环 白面具支线") ||
		!strings.Contains(joined, "Baidu:Shopify 独立站手续费") ||
		!strings.Contains(joined, "Bing:CraftAStore vs Shopify") {
		t.Fatalf("unexpected extracted keyword set: %s", joined)
	}
}
