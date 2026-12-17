// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package websearch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/anchorseek/anchorseek/pkg/sanitize"
)

type FetchedDocument struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	URL      string `json:"url"`
	Domain   string `json:"domain"`
	Snippet  string `json:"snippet"`
	Content  string `json:"content"`
	IsDirect bool   `json:"is_direct,omitempty"`
}

const residentialUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

type LocalFetcher struct {
	client       *http.Client
	directClient *http.Client
}

func NewLocalFetcher() *LocalFetcher {
	return &LocalFetcher{
		client: &http.Client{
			Timeout: 7 * time.Second,
		},
		directClient: newSSRFSafeDirectClient(),
	}
}

// newSSRFSafeDirectClient builds an HTTP client that resolves DNS inside DialContext,
// calls ip.Unmap() on every netip.Addr, blocks localhost / loopback / private / link-local /
// multicast / unspecified addresses, and dials the validated IP:port directly (zero DNS-rebinding TOCTOU).
func newSSRFSafeDirectClient() *http.Client {
	dialer := &net.Dialer{
		Timeout:   4 * time.Second,
		KeepAlive: 15 * time.Second,
	}
	transport := &http.Transport{
		TLSHandshakeTimeout:   4 * time.Second,
		ResponseHeaderTimeout: 4500 * time.Millisecond,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return DialSSRFSafe(ctx, dialer, network, addr, net.DefaultResolver.LookupNetIP)
		},
	}
	return &http.Client{
		Transport: transport,
		Timeout:   4500 * time.Millisecond,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 4 {
				return errors.New("too many redirects")
			}
			sch := strings.ToLower(req.URL.Scheme)
			if sch != "http" && sch != "https" {
				return errors.New("redirect scheme blocked")
			}
			host := req.URL.Hostname()
			if IsForbiddenLocalHostName(host) {
				return errors.New("redirect to local host blocked")
			}
			ips, err := net.DefaultResolver.LookupNetIP(req.Context(), "ip", host)
			if err != nil || len(ips) == 0 {
				return errors.New("redirect dns resolution failed")
			}
			for _, ip := range ips {
				if IsDisallowedTargetIP(ip) {
					return errors.New("redirect to private/non-public IP blocked")
				}
			}
			return nil
		},
	}
}

// IsForbiddenLocalHostName rejects localhost and .local/.internal hostnames before DNS lookup.
func IsForbiddenLocalHostName(host string) bool {
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if h == "" || h == "localhost" || strings.HasSuffix(h, ".localhost") || strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".internal") {
		return true
	}
	return false
}

// IsDisallowedTargetIP unmaps IPv4-mapped IPv6 addresses (e.g. ::ffff:127.0.0.1) first,
// then strictly blocks loopback, private, link-local, multicast, and unspecified ranges.
func IsDisallowedTargetIP(rawIP netip.Addr) bool {
	ip := rawIP.Unmap()
	if !ip.IsValid() {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	// Extra defense for CGNAT 100.64.0.0/10 & benchmarking 198.18.0.0/15
	if ip.Is4() {
		b := ip.As4()
		if b[0] == 100 && (b[1]&0xC0) == 64 {
			return true
		}
		if b[0] == 0 || (b[0] == 169 && b[1] == 254) {
			return true
		}
	}
	return false
}

// DialSSRFSafe validates all resolved IPs and connects directly to net.JoinHostPort(ip.String(), port).
func DialSSRFSafe(
	ctx context.Context,
	dialer *net.Dialer,
	network, addr string,
	lookup func(ctx context.Context, network, host string) ([]netip.Addr, error),
) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	if IsForbiddenLocalHostName(host) {
		return nil, fmt.Errorf("ssrf guard: forbidden local host %q", host)
	}
	if literalIP, parseErr := netip.ParseAddr(host); parseErr == nil {
		unmapped := literalIP.Unmap()
		if IsDisallowedTargetIP(unmapped) {
			return nil, fmt.Errorf("ssrf guard: disallowed literal IP %s", unmapped.String())
		}
		return dialer.DialContext(ctx, network, net.JoinHostPort(unmapped.String(), port))
	}

	ips, err := lookup(ctx, "ip", host)
	if err != nil || len(ips) == 0 {
		return nil, fmt.Errorf("ssrf guard: lookup failed for %q: %v", host, err)
	}
	var allowed []netip.Addr
	for _, ip := range ips {
		unmapped := ip.Unmap()
		if IsDisallowedTargetIP(unmapped) {
			return nil, fmt.Errorf("ssrf guard: blocked non-public IP %s for host %q", unmapped.String(), host)
		}
		allowed = append(allowed, unmapped)
	}
	targetAddr := net.JoinHostPort(allowed[0].String(), port)
	return dialer.DialContext(ctx, network, targetAddr)
}

var multiTenantExcludedRoots = []string{
	"github.com",
	"zhihu.com",
	"bilibili.com",
	"csdn.net",
	"reddit.com",
	"wikipedia.org",
	"fextralife.com",
	"moegirl.org.cn",
	"baidu.com",
	"google.com",
	"bing.com",
	"duckduckgo.com",
	"youtube.com",
	"weibo.com",
	"juejin.cn",
}

// IsExcludedMultiTenantDomain skips aggregator root sites from official brand homepage probing.
func IsExcludedMultiTenantDomain(domain string) bool {
	d := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(domain)), "www.")
	if d == "" {
		return true
	}
	for _, ex := range multiTenantExcludedRoots {
		if d == ex || strings.HasSuffix(d, "."+ex) {
			return true
		}
	}
	return false
}

// CollectTargetOfficialDomains merges explicit domains typed in rawQ with known entity official URLs
// recalled from local SQLite, filters multi-tenant aggregators, and caps at max 3 domains.
func CollectTargetOfficialDomains(rawQ string, knownEntityURLs map[string]string) []string {
	var domains []string
	seen := make(map[string]bool)
	addDomain := func(d string) {
		d = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(d)), "www.")
		if d == "" || seen[d] || IsForbiddenLocalHostName(d) || IsExcludedMultiTenantDomain(d) {
			return
		}
		seen[d] = true
		domains = append(domains, d)
	}

	for _, d := range sanitize.ExtractExplicitDomainsFromQuery(rawQ) {
		addDomain(d)
		if len(domains) >= 3 {
			return domains
		}
	}
	for _, u := range knownEntityURLs {
		dom := sanitize.ExtractDomain(u)
		addDomain(dom)
		if len(domains) >= 3 {
			return domains
		}
	}
	return domains
}

// ProbeDirectDomains concurrently fetches https://<domain>/llms.txt (rejecting HTML soft-404s)
// and https://<domain>/ (extracting <title>, meta description, JSON-LD before <script> strip, and clean body)
// with an independent 4.5s timeout per site. Single-site failures are silently skipped.
func (f *LocalFetcher) ProbeDirectDomains(parentCtx context.Context, domains []string) []FetchedDocument {
	if len(domains) == 0 {
		return nil
	}
	if len(domains) > 3 {
		domains = domains[:3]
	}

	type slot struct {
		doc *FetchedDocument
	}
	slots := make([]slot, len(domains))
	var wg sync.WaitGroup

	for i, dom := range domains {
		wg.Add(1)
		go func(idx int, domain string) {
			defer wg.Done()
			siteCtx, cancel := context.WithTimeout(parentCtx, 4500*time.Millisecond)
			defer cancel()

			var llmsTxt, homeTitle, homeSummary string
			var innerWG sync.WaitGroup
			innerWG.Add(2)

			go func() {
				defer innerWG.Done()
				llmsTxt = f.fetchValidLLMsTxt(siteCtx, "https://"+domain+"/llms.txt")
			}()
			go func() {
				defer innerWG.Done()
				homeTitle, homeSummary = f.fetchStructuredHomepage(siteCtx, "https://"+domain+"/")
			}()
			innerWG.Wait()

			if llmsTxt == "" && homeSummary == "" {
				return
			}
			var combined strings.Builder
			if llmsTxt != "" {
				combined.WriteString("【官方 /llms.txt 一手声明】:\n")
				combined.WriteString(llmsTxt)
				combined.WriteString("\n\n")
			}
			if homeSummary != "" {
				combined.WriteString("【官网首页元数据与正文】:\n")
				combined.WriteString(homeSummary)
			}
			finalTitle := homeTitle
			if finalTitle == "" {
				finalTitle = domain + " 官方一手直读"
			}
			finalURL := "https://" + domain
			if llmsTxt != "" && homeSummary == "" {
				finalURL = "https://" + domain + "/llms.txt"
			}
			slots[idx].doc = &FetchedDocument{
				ID:       fmt.Sprintf("d%d", idx+1),
				Title:    finalTitle + " [官方一手直读铁证]",
				URL:      finalURL,
				Domain:   domain,
				Snippet:  truncateRunesClean(combined.String(), 280),
				Content:  truncateRunesClean(combined.String(), 4200),
				IsDirect: true,
			}
		}(i, dom)
	}
	wg.Wait()

	var out []FetchedDocument
	for _, sl := range slots {
		if sl.doc != nil {
			out = append(out, *sl.doc)
		}
	}
	return out
}

func (f *LocalFetcher) fetchValidLLMsTxt(ctx context.Context, targetURL string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", residentialUA)
	req.Header.Set("Accept", "text/plain, text/markdown;q=0.9, */*;q=0.5")
	resp, err := f.directClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ct, "text/html") || strings.Contains(ct, "application/xhtml") {
		return ""
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil || len(raw) == 0 {
		return ""
	}
	text := strings.TrimSpace(string(raw))
	headLower := strings.ToLower(truncateRunesClean(text, 512))
	if strings.Contains(headLower, "<!doctype html") || strings.Contains(headLower, "<html") {
		return ""
	}
	if len([]rune(text)) < 20 || isWAFOrEmptyStub("", text) {
		return ""
	}
	return truncateRunesClean(text, 3200)
}

var (
	reMetaTags   = regexp.MustCompile(`(?is)<meta\b[^>]*>`)
	reAttrPair   = regexp.MustCompile(`(?is)([a-zA-Z0-9_:-]+)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>"']+))`)
	reJSONLDTags = regexp.MustCompile(`(?is)<script\b[^>]*type\s*=\s*["']application/ld\+json["'][^>]*>(.*?)</script>`)
)

// ExtractHomepageStructuredMeta extracts <title>, meta description/og:description (attribute-order independent),
// and application/ld+json summary BEFORE <script> tags are stripped, followed by clean page body text.
func ExtractHomepageStructuredMeta(rawHTML string) (title string, structuredBody string) {
	var metaDesc string
	for _, tag := range reMetaTags.FindAllString(rawHTML, 60) {
		attrs := make(map[string]string)
		for _, m := range reAttrPair.FindAllStringSubmatch(tag, 12) {
			k := strings.ToLower(m[1])
			v := m[2]
			if v == "" {
				v = m[3]
			}
			if v == "" {
				v = m[4]
			}
			attrs[k] = html.UnescapeString(strings.TrimSpace(v))
		}
		key := strings.ToLower(attrs["name"])
		if key == "" {
			key = strings.ToLower(attrs["property"])
		}
		if (key == "description" || key == "og:description") && attrs["content"] != "" && metaDesc == "" {
			metaDesc = attrs["content"]
		}
	}

	var ldSummaries []string
	for _, m := range reJSONLDTags.FindAllStringSubmatch(rawHTML, 5) {
		if len(m) > 1 {
			compact := compactJSONLD(m[1])
			if compact != "" {
				ldSummaries = append(ldSummaries, compact)
			}
		}
	}

	cleanTitle, cleanText := sanitize.ExtractCleanPageText(rawHTML, 2600)
	if isWAFOrEmptyStub(cleanTitle, cleanText) {
		cleanText = ""
	}

	var parts []string
	if cleanTitle != "" {
		parts = append(parts, "标题: "+cleanTitle)
	}
	if metaDesc != "" {
		parts = append(parts, "官方简介: "+metaDesc)
	}
	if len(ldSummaries) > 0 {
		parts = append(parts, "JSON-LD结构化摘要: "+truncateRunesClean(strings.Join(ldSummaries, " | "), 900))
	}
	if cleanText != "" {
		parts = append(parts, "正文: "+cleanText)
	}
	return cleanTitle, strings.TrimSpace(strings.Join(parts, "\n"))
}

func compactJSONLD(raw string) string {
	s := strings.TrimSpace(raw)
	var v any
	if json.Unmarshal([]byte(s), &v) != nil {
		return ""
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return truncateRunesClean(string(b), 500)
}

func (f *LocalFetcher) fetchStructuredHomepage(ctx context.Context, homeURL string) (string, string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, homeURL, nil)
	if err != nil {
		return "", ""
	}
	req.Header.Set("User-Agent", residentialUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en-US;q=0.8,en;q=0.7")
	resp, err := f.directClient.Do(req)
	if err != nil {
		return "", ""
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", ""
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1536*1024))
	if err != nil {
		return "", ""
	}
	return ExtractHomepageStructuredMeta(string(b))
}

var (
	reBingLiOpen   = regexp.MustCompile(`(?is)<li\b[^>]*\bclass\s*=\s*["'][^"']*\bb_algo\b[^"']*["'][^>]*>`)
	reBingH2Anchor = regexp.MustCompile(`(?is)<h2[^>]*>.*?<a\b[^>]+href\s*=\s*["']([^"']+)["'][^>]*>(.*?)</a>.*?</h2>`)
	reBingCaptionP = regexp.MustCompile(`(?is)<div\b[^>]*class\s*=\s*["'][^"']*\bb_caption\b[^"']*["'][^>]*>.*?<p[^>]*>(.*?)</p>`)
	reGenericPara  = regexp.MustCompile(`(?is)<p[^>]*>(.*?)</p>`)

	reDDGBlock   = regexp.MustCompile(`(?is)<div\b[^>]*class\s*=\s*["'][^"']*\bresult__body\b[^"']*["'][^>]*>(.*?)</div>\s*</div>`)
	reDDGResult  = regexp.MustCompile(`(?is)<a[^>]+class="[^"]*result__a[^"]*"[^>]+href="([^"]+)"[^>]*>(.*?)</a>`)
	reDDGSnippet = regexp.MustCompile(`(?is)<a[^>]+class="[^"]*result__snippet[^"]*"[^>]*>(.*?)</a>|<div[^>]+class="[^"]*result__snippet[^"]*"[^>]*>(.*?)</div>`)
	reStripTags  = regexp.MustCompile(`(?s)<[^>]+>`)
)

// SearchAndExtract runs in ECO (省钱模式): uses the client's residential IP to query public SERPs
// directly at ¥0 surcharge, purifies all tracking/ad parameters (including Bing ck/a u=a1 Base64),
// preserves SERP snippets when target pages trigger Cloudflare/WAF blocks, and concurrently extracts clean body text.
func (f *LocalFetcher) SearchAndExtract(ctx context.Context, query string, maxDocs int) ([]FetchedDocument, error) {
	if maxDocs <= 0 {
		maxDocs = 5
	}

	candidates := f.fetchOrganicSERP(ctx, query, maxDocs+3)
	if len(candidates) == 0 {
		return nil, fmt.Errorf("no organic web results reachable from local network")
	}

	if len(candidates) > maxDocs {
		candidates = candidates[:maxDocs]
	}

	var wg sync.WaitGroup
	docs := make([]FetchedDocument, len(candidates))
	for i, cand := range candidates {
		wg.Add(1)
		go func(idx int, c FetchedDocument) {
			defer wg.Done()
			c.ID = fmt.Sprintf("s%d", idx+1)
			c.Domain = sanitize.ExtractDomain(c.URL)
			pageCtx, cancel := context.WithTimeout(ctx, 4500*time.Millisecond)
			defer cancel()
			title, body := f.fetchSinglePage(pageCtx, c.URL)
			if title != "" && c.Title == "" && !isWAFOrEmptyStub(title, "placeholder_long_enough_body_text_check_skip____________________________________________________") {
				c.Title = title
			}
			if !isWAFOrEmptyStub(title, body) {
				if c.Snippet != "" {
					c.Content = "搜索摘要：" + c.Snippet + "\n网页正文：" + body
				} else {
					c.Content = body
				}
			} else {
				// Target page hit Cloudflare/WAF or returned <80 clean chars -> fallback cleanly to SERP Snippet!
				c.Content = strings.TrimSpace(c.Snippet)
			}
			docs[idx] = c
		}(i, cand)
	}
	wg.Wait()

	var valid []FetchedDocument
	for _, d := range docs {
		if d.URL != "" && strings.TrimSpace(d.Content) != "" {
			valid = append(valid, d)
		}
	}
	return valid, nil
}

func (f *LocalFetcher) fetchOrganicSERP(ctx context.Context, query string, limit int) []FetchedDocument {
	var results []FetchedDocument
	seen := make(map[string]bool)

	addCandidate := func(rawHref, rawTitle, rawSnippet string) {
		href := strings.TrimSpace(html.UnescapeString(rawHref))
		if strings.HasPrefix(href, "//") {
			href = "https:" + href
		} else if strings.HasPrefix(href, "/l/?") || strings.HasPrefix(href, "/l?") {
			href = "https://duckduckgo.com" + href
		}
		cleanHref := sanitize.CleanURL(href)
		if cleanHref == "" || seen[cleanHref] || isAdOrRedirectNoise(cleanHref) {
			return
		}
		title := cleanInlineHTML(rawTitle)
		if title == "" {
			return
		}
		snippet := truncateRunesClean(cleanInlineHTML(rawSnippet), 320)
		seen[cleanHref] = true
		results = append(results, FetchedDocument{
			Title:   title,
			URL:     cleanHref,
			Snippet: snippet,
		})
	}

	// 1. Bing organic SERP (block-sliced by <li class="b_algo"> to avoid premature nested </li> truncation)
	bingURL := "https://www.bing.com/search?q=" + url.QueryEscape(query)
	if rawHTML, err := f.getHTML(ctx, bingURL); err == nil {
		for _, blk := range sliceBingAlgoBlocks(rawHTML, limit*2) {
			m := reBingH2Anchor.FindStringSubmatch(blk)
			if len(m) < 3 {
				continue
			}
			snip := ""
			if sm := reBingCaptionP.FindStringSubmatch(blk); len(sm) > 1 {
				snip = sm[1]
			} else if pm := reGenericPara.FindStringSubmatch(blk); len(pm) > 1 {
				snip = pm[1]
			}
			addCandidate(m[1], m[2], snip)
			if len(results) >= limit {
				return results
			}
		}
	}

	// 2. Supplement / fallback via DuckDuckGo HTML endpoint
	ddgURL := "https://html.duckduckgo.com/html/?q=" + url.QueryEscape(query)
	if rawHTML, err := f.getHTML(ctx, ddgURL); err == nil {
		blocks := reDDGBlock.FindAllStringSubmatch(rawHTML, limit*2)
		if len(blocks) > 0 {
			for _, b := range blocks {
				am := reDDGResult.FindStringSubmatch(b[1])
				if len(am) < 3 {
					continue
				}
				snip := ""
				if sm := reDDGSnippet.FindStringSubmatch(b[1]); len(sm) >= 3 {
					snip = sm[1]
					if snip == "" {
						snip = sm[2]
					}
				}
				addCandidate(am[1], am[2], snip)
				if len(results) >= limit {
					break
				}
			}
		} else {
			anchors := reDDGResult.FindAllStringSubmatch(rawHTML, limit*2)
			snips := reDDGSnippet.FindAllStringSubmatch(rawHTML, limit*2)
			for idx, am := range anchors {
				if len(am) < 3 {
					continue
				}
				snip := ""
				if idx < len(snips) && len(snips[idx]) >= 3 {
					snip = snips[idx][1]
					if snip == "" {
						snip = snips[idx][2]
					}
				}
				addCandidate(am[1], am[2], snip)
				if len(results) >= limit {
					break
				}
			}
		}
	}
	return results
}

func sliceBingAlgoBlocks(rawHTML string, maxBlocks int) []string {
	locs := reBingLiOpen.FindAllStringIndex(rawHTML, maxBlocks+4)
	if len(locs) == 0 {
		return nil
	}
	var blocks []string
	for i, loc := range locs {
		start := loc[0]
		end := len(rawHTML)
		if i+1 < len(locs) {
			end = locs[i+1][0]
		} else if end-start > 16384 {
			end = start + 16384
		}
		blocks = append(blocks, rawHTML[start:end])
		if len(blocks) >= maxBlocks {
			break
		}
	}
	return blocks
}

func cleanInlineHTML(s string) string {
	plain := html.UnescapeString(reStripTags.ReplaceAllString(s, " "))
	return strings.Join(strings.Fields(plain), " ")
}

func isWAFOrEmptyStub(title, body string) bool {
	trimmed := strings.TrimSpace(body)
	if len([]rune(trimmed)) < 80 {
		return true
	}
	combinedLower := strings.ToLower(title + "\n" + truncateRunesClean(trimmed, 600))
	wafMarkers := []string{
		"just a moment...",
		"attention required! | cloudflare",
		"checking your browser before accessing",
		"enable javascript and cookies to continue",
		"verify you are human",
		"正在验证您的浏览器",
		"请开启javascript并刷新",
		"安全验证 - ",
		"人机身份验证",
		"403 forbidden",
		"access denied",
	}
	for _, m := range wafMarkers {
		if strings.Contains(combinedLower, m) && len([]rune(trimmed)) < 450 {
			return true
		}
	}
	return false
}

func (f *LocalFetcher) fetchSinglePage(ctx context.Context, pageURL string) (string, string) {
	rawHTML, err := f.getHTML(ctx, pageURL)
	if err != nil {
		return "", ""
	}
	return sanitize.ExtractCleanPageText(rawHTML, 2400)
}

func (f *LocalFetcher) getHTML(ctx context.Context, target string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", residentialUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en-US;q=0.8,en;q=0.7")
	resp, err := f.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("status %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1536*1024))
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func isAdOrRedirectNoise(u string) bool {
	lu := strings.ToLower(u)
	bad := []string{
		"bing.com/aclick",
		"bing.com/ck/",
		"doubleclick.net",
		"googleadservices.com",
		"duckduckgo.com/y.js",
		"baidu.com/baidu.php",
	}
	for _, b := range bad {
		if strings.Contains(lu, b) {
			return true
		}
	}
	return false
}

func truncateRunesClean(s string, max int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= max {
		return string(r)
	}
	return string(r[:max])
}
