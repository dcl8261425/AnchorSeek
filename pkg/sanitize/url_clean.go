// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package sanitize

import (
	"encoding/base64"
	"html"
	"net/url"
	"regexp"
	"strings"
)

var trackingPrefixMatches = []string{
	"utm_",
	"aff_",
	"spm_",
}

var trackingExactMatches = map[string]bool{
	"spm":         true,
	"aff":         true,
	"affiliate":   true,
	"ref":         true,
	"gclid":       true,
	"fbclid":      true,
	"msclkid":     true,
	"yclid":       true,
	"twclid":      true,
	"igshid":      true,
	"mc_cid":      true,
	"mc_eid":      true,
	"cps":         true,
	"clickid":     true,
	"track":       true,
	"from_source": true,
	"vd_source":   true,
	"mkt_tok":     true,
}

// CleanURL enforces strict anti-ad, anti-affiliate, and anti-XSS purification on any URL.
// Unescapes HTML &amp; entities, decodes Bing /ck/a u=a1<Base64URL> redirect wrappers,
// rejects javascript:/data:/vbscript: schemes, and strips tracking query parameters
// without falsely deleting legitimate keys like ?ref_type=heads.
func CleanURL(raw string) string {
	s := strings.TrimSpace(html.UnescapeString(strings.TrimSpace(raw)))
	if s == "" {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return ""
	}

	q := u.Query()
	hostLower := strings.ToLower(u.Hostname())

	// Unwrap Bing /ck/a u=a1<Base64URL> redirect wrapper
	if strings.Contains(hostLower, "bing.com") && strings.HasPrefix(strings.ToLower(u.Path), "/ck/") {
		if uParam := strings.TrimSpace(q.Get("u")); len(uParam) > 2 && (strings.HasPrefix(uParam, "a1") || strings.HasPrefix(uParam, "A1")) {
			b64 := strings.TrimRight(uParam[2:], "=")
			if decoded, err := base64.RawURLEncoding.DecodeString(b64); err == nil {
				inner := strings.TrimSpace(string(decoded))
				if strings.HasPrefix(inner, "http://") || strings.HasPrefix(inner, "https://") {
					return CleanURL(inner)
				}
			} else if decodedStd, err2 := base64.RawStdEncoding.DecodeString(b64); err2 == nil {
				inner := strings.TrimSpace(string(decodedStd))
				if strings.HasPrefix(inner, "http://") || strings.HasPrefix(inner, "https://") {
					return CleanURL(inner)
				}
			}
		}
	}

	// Unwrap standard query redirect wrappers (e.g. DuckDuckGo ?uddg=https://..., ?url=https://...)
	for _, redirKey := range []string{"url", "target", "uddg", "u", "dest", "redirect"} {
		if inner := strings.TrimSpace(q.Get(redirKey)); strings.HasPrefix(inner, "http://") || strings.HasPrefix(inner, "https://") {
			return CleanURL(inner)
		}
	}

	cleanQ := url.Values{}
	for k, vals := range q {
		lk := strings.ToLower(k)
		if isTrackingParam(lk) {
			continue
		}
		cleanQ[k] = vals
	}
	u.RawQuery = cleanQ.Encode()
	u.Fragment = ""
	return u.String()
}

// ExtractDomain returns the clean lowercase hostname without "www.".
func ExtractDomain(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	return strings.TrimPrefix(host, "www.")
}

func isTrackingParam(lowerKey string) bool {
	if trackingExactMatches[lowerKey] {
		return true
	}
	for _, p := range trackingPrefixMatches {
		if strings.HasPrefix(lowerKey, p) {
			return true
		}
	}
	return false
}

var (
	reHTTPURLs = regexp.MustCompile(`https?://[\x21-\x7e]+`)
)

// ExtractURLsFromText finds HTTP/HTTPS URLs inside unstructured Stage-1 evidence text,
// strips trailing Chinese/English punctuation/brackets, and sanitizes them through CleanURL.
func ExtractURLsFromText(text string) []string {
	matches := reHTTPURLs.FindAllString(text, 30)
	seen := make(map[string]bool)
	var out []string
	const trailingPunct = ".,;:!?'\")]}>）】》」』、。，；：！？"
	for _, m := range matches {
		if cut := strings.IndexAny(m, "<>\"'`"); cut > 0 {
			m = m[:cut]
		}
		trimmed := strings.TrimRight(m, trailingPunct)
		cleaned := CleanURL(trimmed)
		if cleaned != "" && !seen[cleaned] {
			seen[cleaned] = true
			out = append(out, cleaned)
		}
	}
	return out
}

var nonDomainFileExts = map[string]bool{
	"pdf": true, "json": true, "go": true, "js": true, "ts": true, "jsx": true, "tsx": true,
	"py": true, "md": true, "exe": true, "apk": true, "aab": true, "zip": true, "rar": true,
	"7z": true, "tar": true, "gz": true, "html": true, "htm": true, "css": true, "txt": true,
	"xml": true, "yml": true, "yaml": true, "sql": true, "db": true, "kt": true, "kts": true,
	"java": true, "c": true, "cpp": true, "h": true, "rs": true, "rb": true, "php": true,
	"sh": true, "bat": true, "ps1": true, "dll": true, "so": true, "dylib": true, "wasm": true,
	"png": true, "jpg": true, "jpeg": true, "webp": true, "gif": true, "svg": true, "ico": true,
	"mp4": true, "mp3": true, "wav": true, "avi": true, "mov": true, "msgbnd": true, "emevd": true,
	"toml": true, "ini": true, "cfg": true, "conf": true, "log": true, "csv": true, "xlsx": true,
	"docx": true, "pptx": true, "bin": true, "aar": true, "jar": true, "war": true,
}

var recognizedTLDs = map[string]bool{
	"com": true, "cn": true, "net": true, "org": true, "io": true, "ai": true, "co": true,
	"app": true, "dev": true, "club": true, "shop": true, "store": true, "top": true,
	"vip": true, "xyz": true, "me": true, "tv": true, "cc": true, "gg": true, "info": true,
	"biz": true, "tech": true, "online": true, "site": true, "pro": true, "cloud": true,
	"work": true, "design": true, "studio": true, "game": true, "games": true, "fun": true,
	"ink": true, "live": true, "ltd": true, "pub": true, "run": true, "so": false,
	"uk": true, "jp": true, "kr": true, "de": true, "fr": true, "us": true, "hk": true,
	"tw": true, "sg": true, "vn": true, "ca": true, "au": true, "edu": true, "gov": true,
}

var reExplicitDomainOrURL = regexp.MustCompile(`(?i)(?:https?://)?([a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)*\.([a-z]{2,12}))(?:/[^\s<>"'` + "`" + `]*)?`)

// ExtractExplicitDomainsFromQuery extracts explicit public domains/URLs mentioned in a user query
// (e.g. "craftastore.com和shopify哪个强" -> ["craftastore.com"]), filtering out filenames (.pdf/.json/.go)
// and code method calls (e.g. fmt.Println, strings.TrimSpace).
func ExtractExplicitDomainsFromQuery(rawQ string) []string {
	var out []string
	seen := make(map[string]bool)
	for _, idx := range reExplicitDomainOrURL.FindAllStringSubmatchIndex(rawQ, 12) {
		if len(idx) < 6 {
			continue
		}
		fullStart := idx[0]
		hostRaw := rawQ[idx[2]:idx[3]]
		tldRaw := rawQ[idx[4]:idx[5]]

		// Exclude email addresses (preceded by '@') or file paths preceded by '\' or '/' without http(s)://
		hasScheme := strings.HasPrefix(strings.ToLower(rawQ[fullStart:idx[1]]), "http://") ||
			strings.HasPrefix(strings.ToLower(rawQ[fullStart:idx[1]]), "https://")
		if fullStart > 0 && !hasScheme {
			prev := rawQ[fullStart-1]
			if prev == '@' || prev == '\\' || prev == '/' || (prev >= 'a' && prev <= 'z') || (prev >= 'A' && prev <= 'Z') || (prev >= '0' && prev <= '9') || prev == '_' {
				continue
			}
		}

		tldLower := strings.ToLower(tldRaw)
		if nonDomainFileExts[tldLower] {
			continue
		}
		// Reject code method calls like fmt.Println where TLD starts with uppercase without scheme and isn't all-uppercase query
		if !hasScheme && tldRaw != strings.ToLower(tldRaw) && tldRaw != strings.ToUpper(tldRaw) {
			continue
		}
		if !hasScheme && !recognizedTLDs[tldLower] {
			continue
		}

		hostLower := strings.TrimPrefix(strings.ToLower(hostRaw), "www.")
		if hostLower == "" || hostLower == "localhost" || seen[hostLower] {
			continue
		}
		seen[hostLower] = true
		out = append(out, hostLower)
	}
	return out
}

var (
	reNoiseBlocks  = regexp.MustCompile(`(?is)<(script|style|noscript|svg|iframe|nav|footer|header|aside|form)[^>]*>.*?</(script|style|noscript|svg|iframe|nav|footer|header|aside|form)>`)
	reAdContainers = regexp.MustCompile(`(?is)<(div|section|ul)[^>]+(class|id)=["'][^"']*(ad-|ads-|advert|sponsor|promo|banner|cookie|popup|sidebar|recommend-box)[^"']*["'][^>]*>.*?</(div|section|ul)>`)
	reBlockTags    = regexp.MustCompile(`(?i)</?(p|div|br|li|tr|h[1-6]|article|section|blockquote|pre|td|th)[^>]*>`)
	reAllTags      = regexp.MustCompile(`(?s)<[^>]+>`)
	reMultiSpace   = regexp.MustCompile(`[ \t\f\v]+`)
	reMultiLines   = regexp.MustCompile(`\n{3,}`)
	reTitleTag     = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
)

// ExtractCleanPageText purifies raw webpage HTML into compact, ad-stripped plain text
// in pure Go (< 5ms per page, zero CGO, safe for both Desktop and Android ECO mode).
func ExtractCleanPageText(rawHTML string, maxRunes int) (title string, body string) {
	if m := reTitleTag.FindStringSubmatch(rawHTML); len(m) > 1 {
		title = strings.TrimSpace(html.UnescapeString(reAllTags.ReplaceAllString(m[1], "")))
	}
	cleaned := reNoiseBlocks.ReplaceAllString(rawHTML, " ")
	cleaned = reAdContainers.ReplaceAllString(cleaned, " ")
	cleaned = reBlockTags.ReplaceAllString(cleaned, "\n")
	cleaned = reAllTags.ReplaceAllString(cleaned, " ")
	cleaned = html.UnescapeString(cleaned)
	cleaned = strings.ReplaceAll(cleaned, "\r\n", "\n")
	cleaned = reMultiSpace.ReplaceAllString(cleaned, " ")

	lines := strings.Split(cleaned, "\n")
	var kept []string
	for _, ln := range lines {
		t := strings.TrimSpace(ln)
		if len([]rune(t)) < 4 {
			continue
		}
		if isSpamLine(t) {
			continue
		}
		kept = append(kept, t)
	}
	joined := reMultiLines.ReplaceAllString(strings.Join(kept, "\n"), "\n\n")
	runes := []rune(joined)
	if maxRunes > 0 && len(runes) > maxRunes {
		joined = string(runes[:maxRunes])
	}
	return title, strings.TrimSpace(joined)
}

func isSpamLine(line string) bool {
	lower := strings.ToLower(line)
	spamMarkers := []string{
		"点击领取限时优惠",
		"立即咨询客服领券",
		"广告推广",
		"accept all cookies",
		"subscribe to our newsletter",
	}
	for _, m := range spamMarkers {
		if strings.Contains(lower, m) {
			return true
		}
	}
	return false
}
