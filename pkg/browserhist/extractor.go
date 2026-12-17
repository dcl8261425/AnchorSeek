//go:build !android

// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package browserhist

import (
	"database/sql"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type PreviewKeyword struct {
	Query       string `json:"query"`
	Engine      string `json:"engine"`
	VisitedAtMS int64  `json:"visited_at_ms"`
}

// ScanLocalSearchKeywords performs an OPT-IN, transparent cold-start scan of local Chrome/Edge
// History files:
// 1. Copies the locked History SQLite file via raw read-only byte stream into a temp file
//    (avoiding SQLITE_BUSY when Chrome/Edge is open), and deletes the temp copy immediately on exit.
// 2. Extracts ONLY search engine query parameters (?q=, ?wd=, ?word=, ?p=) from known search domains,
//    DISCARDING all visited private URLs, intranet addresses, paths, and cookies.
// 3. Returns plain keywords so the user can visually preview and uncheck any keyword BEFORE sending to an LLM.
func ScanLocalSearchKeywords(customHistoryPath string, daysBack int, maxItems int) ([]PreviewKeyword, error) {
	if daysBack <= 0 {
		daysBack = 90
	}
	if maxItems <= 0 {
		maxItems = 120
	}

	var paths []string
	if customHistoryPath != "" {
		paths = []string{customHistoryPath}
	} else {
		paths = discoverDefaultBrowserHistoryPaths()
	}

	var collected []PreviewKeyword
	seen := make(map[string]bool)

	// Chrome/WebKit timestamp epoch is 1601-01-01 UTC (microseconds)
	cutoffUnix := time.Now().Add(-time.Duration(daysBack) * 24 * time.Hour)
	const webkitEpochOffsetSec = 11644473600
	cutoffWebkitMicros := (cutoffUnix.Unix() + webkitEpochOffsetSec) * 1_000_000

	for _, p := range paths {
		items, err := extractFromSingleHistoryFile(p, cutoffWebkitMicros)
		if err != nil {
			continue
		}
		for _, it := range items {
			key := strings.ToLower(strings.TrimSpace(it.Query))
			if len([]rune(key)) < 2 || seen[key] {
				continue
			}
			seen[key] = true
			collected = append(collected, it)
		}
	}

	sort.Slice(collected, func(i, j int) bool {
		return collected[i].VisitedAtMS > collected[j].VisitedAtMS
	})
	if len(collected) > maxItems {
		collected = collected[:maxItems]
	}
	return collected, nil
}

func extractFromSingleHistoryFile(srcPath string, cutoffWebkitMicros int64) ([]PreviewKeyword, error) {
	inFile, err := os.Open(srcPath)
	if err != nil {
		return nil, err
	}
	defer inFile.Close()

	tmpFile, err := os.CreateTemp("", "anchorseek_hist_ro_*.tmp")
	if err != nil {
		return nil, err
	}
	tmpPath := tmpFile.Name()
	// Guarantee immediate shredding of temporary copy within milliseconds
	defer func() {
		_ = os.Remove(tmpPath)
		_ = os.Remove(tmpPath + "-wal")
		_ = os.Remove(tmpPath + "-shm")
	}()

	if _, err := io.Copy(tmpFile, inFile); err != nil {
		_ = tmpFile.Close()
		return nil, err
	}
	_ = tmpFile.Close()

	db, err := sql.Open("sqlite", tmpPath+"?mode=ro")
	if err != nil {
		return nil, fmt.Errorf("open temp history sqlite: %w", err)
	}
	defer db.Close()

	rows, err := db.Query(`SELECT url, last_visit_time FROM urls WHERE last_visit_time >= ? ORDER BY last_visit_time DESC LIMIT 2500`, cutoffWebkitMicros)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	const webkitEpochOffsetSec = 11644473600
	var out []PreviewKeyword
	for rows.Next() {
		var rawURL string
		var webkitMicros int64
		if err := rows.Scan(&rawURL, &webkitMicros); err != nil {
			continue
		}
		kw, eng := ParseSearchEngineQueryOnly(rawURL)
		if kw == "" {
			continue // Discard all non-search visited websites for strict privacy!
		}
		unixMS := (webkitMicros/1_000_000 - webkitEpochOffsetSec) * 1000
		if unixMS < 0 {
			unixMS = time.Now().UnixMilli()
		}
		out = append(out, PreviewKeyword{
			Query:       kw,
			Engine:      eng,
			VisitedAtMS: unixMS,
		})
	}
	return out, nil
}

// ParseSearchEngineQueryOnly extracts ONLY the search term from recognized public search engine URLs
// and returns ("", "") for every other private/regular URL.
func ParseSearchEngineQueryOnly(rawURL string) (query string, engine string) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", ""
	}
	host := strings.ToLower(u.Hostname())
	q := u.Query()

	switch {
	case strings.Contains(host, "google.") && (strings.HasPrefix(u.Path, "/search") || u.Path == "/"):
		return strings.TrimSpace(q.Get("q")), "Google"
	case strings.Contains(host, "bing.com") && strings.HasPrefix(u.Path, "/search"):
		return strings.TrimSpace(q.Get("q")), "Bing"
	case strings.Contains(host, "baidu.com"):
		if v := strings.TrimSpace(q.Get("wd")); v != "" {
			return v, "Baidu"
		}
		return strings.TrimSpace(q.Get("word")), "Baidu"
	case strings.Contains(host, "duckduckgo.com"):
		return strings.TrimSpace(q.Get("q")), "DuckDuckGo"
	case strings.Contains(host, "sogou.com"):
		return strings.TrimSpace(q.Get("query")), "Sogou"
	case strings.Contains(host, "yahoo.com") && strings.Contains(host, "search"):
		return strings.TrimSpace(q.Get("p")), "Yahoo"
	case strings.Contains(host, "github.com") && u.Path == "/search":
		return strings.TrimSpace(q.Get("q")), "GitHub"
	default:
		return "", ""
	}
}

func discoverDefaultBrowserHistoryPaths() []string {
	home, _ := os.UserHomeDir()
	var candidates []string
	switch runtime.GOOS {
	case "windows":
		localApp := os.Getenv("LOCALAPPDATA")
		if localApp != "" {
			candidates = append(candidates,
				filepath.Join(localApp, `Google\Chrome\User Data\Default\History`),
				filepath.Join(localApp, `Microsoft\Edge\User Data\Default\History`),
			)
		}
	case "darwin":
		candidates = append(candidates,
			filepath.Join(home, `Library/Application Support/Google/Chrome/Default/History`),
			filepath.Join(home, `Library/Application Support/Microsoft Edge/Default/History`),
		)
	default:
		candidates = append(candidates,
			filepath.Join(home, `.config/google-chrome/Default/History`),
			filepath.Join(home, `.config/chromium/Default/History`),
			filepath.Join(home, `.config/microsoft-edge/Default/History`),
		)
	}
	var existing []string
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			existing = append(existing, p)
		}
	}
	return existing
}
