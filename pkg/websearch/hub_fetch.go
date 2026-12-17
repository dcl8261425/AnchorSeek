// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package websearch

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/anchorseek/anchorseek/pkg/protocol"
	"github.com/anchorseek/anchorseek/pkg/sanitize"
)

// MaxHubPayloadBytes strictly caps remote index.json and .anchor.json downloads at 8 MiB.
const MaxHubPayloadBytes = 8 * 1024 * 1024

// HubFetcher downloads decentralized static `AnchorHub/1.0` index.json feeds and `.anchor.json` packs
// with DNS-level `ip.Unmap()` SSRF protection, 8 MiB payload ceilings, and SHA-256 integrity checks.
type HubFetcher struct {
	httpClient *http.Client
}

// NewHubFetcher creates a production HubFetcher enforcing DNS-level `ip.Unmap()` SSRF protection.
func NewHubFetcher() *HubFetcher {
	dialer := &net.Dialer{
		Timeout:   8 * time.Second,
		KeepAlive: 15 * time.Second,
	}
	transport := &http.Transport{
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: 12 * time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return DialSSRFSafe(ctx, dialer, network, addr, net.DefaultResolver.LookupNetIP)
		},
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   18 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("重定向次数过多")
			}
			sch := strings.ToLower(req.URL.Scheme)
			if sch != "http" && sch != "https" {
				return errors.New("禁止非 http/https 重定向协议")
			}
			host := req.URL.Hostname()
			if IsForbiddenLocalHostName(host) {
				return errors.New("SSRF 防护：已拦截指向本地主机的重定向")
			}
			ips, err := net.DefaultResolver.LookupNetIP(req.Context(), "ip", host)
			if err != nil || len(ips) == 0 {
				return errors.New("重定向目标 DNS 解析失败")
			}
			for _, ip := range ips {
				if IsDisallowedTargetIP(ip) {
					return errors.New("SSRF 防护：已拦截指向内网或保留地址的重定向")
				}
			}
			return nil
		},
	}
	return &HubFetcher{httpClient: client}
}

// NewHubFetcherWithClient is strictly for unit/integration tests using httptest loopback servers.
func NewHubFetcherWithClient(customClient *http.Client) *HubFetcher {
	if customClient == nil {
		return NewHubFetcher()
	}
	return &HubFetcher{httpClient: customClient}
}

// ResolveHubPackURL resolves relative `./packs/foo.anchor.json` or `packs/foo.anchor.json` URLs
// against the user's subscribed `indexURL`, allowing seamless switching between GitHub Raw,
// GitHub Pages, jsDelivr, or mainland China CDN mirrors without modifying `index.json`.
func ResolveHubPackURL(indexURL, packURL string) (string, error) {
	rawBase := strings.TrimSpace(indexURL)
	rawRef := strings.TrimSpace(packURL)
	if rawBase == "" {
		return "", errors.New("订阅源 index.json 地址不能为空")
	}
	if rawRef == "" {
		return "", errors.New("意图包 pack_url 不能为空")
	}
	baseParsed, err := url.Parse(rawBase)
	if err != nil || (baseParsed.Scheme != "http" && baseParsed.Scheme != "https") || baseParsed.Host == "" {
		return "", fmt.Errorf("无效的订阅源地址 %q（仅支持 http/https）", rawBase)
	}
	refParsed, err := url.Parse(rawRef)
	if err != nil {
		return "", fmt.Errorf("无效的意图包地址 %q: %w", rawRef, err)
	}
	if refParsed.Scheme != "" && refParsed.Scheme != "http" && refParsed.Scheme != "https" {
		return "", fmt.Errorf("禁止非 http/https 协议: %q", refParsed.Scheme)
	}
	resolved := baseParsed.ResolveReference(refParsed)
	if (resolved.Scheme != "http" && resolved.Scheme != "https") || resolved.Host == "" {
		return "", fmt.Errorf("解析后的意图包地址无效: %q", resolved.String())
	}
	return resolved.String(), nil
}

// DeriveHubID generates a stable deterministic ID when a static index.json omits `hub_id`.
func DeriveHubID(indexURL string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(indexURL))))
	return "hub_" + hex.EncodeToString(sum[:8])
}

// FetchRawBytes downloads up to `maxBytes` from an http/https URL using the SSRF-hardened client.
func (hf *HubFetcher) FetchRawBytes(ctx context.Context, rawURL string, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 || maxBytes > MaxHubPayloadBytes {
		maxBytes = MaxHubPayloadBytes
	}
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("仅支持有效的 http/https 链接")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", residentialUA)
	req.Header.Set("Accept", "application/json, text/plain;q=0.9, */*;q=0.5")

	resp, err := hf.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("拉取远端资源失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("远端返回 HTTP %d (%s)", resp.StatusCode, u.Host)
	}

	limited := io.LimitReader(resp.Body, maxBytes+1)
	raw, err := io.ReadAll(limited)
	if err != nil {
		return nil, fmt.Errorf("读取响应体中断: %w", err)
	}
	if int64(len(raw)) > maxBytes {
		return nil, fmt.Errorf("远端文件超过安全体积上限（最大允许 %d MiB）", maxBytes/(1024*1024))
	}
	// Strip optional UTF-8 BOM emitted by Windows editors
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	return raw, nil
}

// FetchHubIndex fetches and validates a remote `AnchorHub/1.0` index.json feed.
func (hf *HubFetcher) FetchHubIndex(ctx context.Context, indexURL string) (protocol.HubIndex, string, error) {
	cleanIndexURL := strings.TrimSpace(indexURL)
	u, err := url.Parse(cleanIndexURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return protocol.HubIndex{}, "", errors.New("请输入以 https:// 或 http:// 开头的 index.json 链接")
	}
	u.Fragment = ""
	normalizedURL := u.String()

	raw, err := hf.FetchRawBytes(ctx, normalizedURL, MaxHubPayloadBytes)
	if err != nil {
		return protocol.HubIndex{}, "", err
	}

	var idx protocol.HubIndex
	if err := json.Unmarshal(raw, &idx); err != nil {
		return protocol.HubIndex{}, "", fmt.Errorf("解析 index.json 失败（请确认链接指向 Raw JSON 而非 HTML 网页）: %w", err)
	}
	if idx.Schema != protocol.HubSchema {
		return protocol.HubIndex{}, "", fmt.Errorf("协议不匹配：期望 schema=%q，实际为 %q", protocol.HubSchema, idx.Schema)
	}
	idx.HubTitle = strings.TrimSpace(idx.HubTitle)
	if idx.HubTitle == "" {
		return protocol.HubIndex{}, "", errors.New("订阅源 index.json 缺少 hub_title 标题")
	}
	idx.HubID = strings.TrimSpace(idx.HubID)
	if idx.HubID == "" {
		idx.HubID = DeriveHubID(normalizedURL)
	}
	idx.Maintainer = strings.TrimSpace(idx.Maintainer)
	idx.Description = strings.TrimSpace(idx.Description)
	if idx.HomeURL != "" {
		idx.HomeURL = sanitize.CleanURL(idx.HomeURL)
	}

	validPacks := make([]protocol.HubPackEntry, 0, len(idx.Packs))
	for _, p := range idx.Packs {
		p.PackID = strings.TrimSpace(p.PackID)
		p.ClusterTitle = strings.TrimSpace(p.ClusterTitle)
		p.DomainGroup = strings.TrimSpace(p.DomainGroup)
		p.PackURL = strings.TrimSpace(p.PackURL)
		if p.ClusterTitle == "" || p.PackURL == "" {
			continue
		}
		if _, err := ResolveHubPackURL(normalizedURL, p.PackURL); err != nil {
			continue
		}
		if p.DomainGroup == "" {
			p.DomainGroup = "社区精选"
		}
		if p.PackID == "" {
			sum := sha256.Sum256([]byte(normalizedURL + "::" + p.PackURL))
			p.PackID = "pack_" + hex.EncodeToString(sum[:10])
		}
		p.SHA256 = normalizeSHA256Hex(p.SHA256)
		validPacks = append(validPacks, p)
	}
	idx.Packs = validPacks
	return idx, normalizedURL, nil
}

// FetchHubAnchorPack resolves relative/absolute packURL against indexURL, downloads <= 8 MiB,
// verifies SHA-256 when declared, and validates the `AnchorPack/1.0` payload.
func (hf *HubFetcher) FetchHubAnchorPack(
	ctx context.Context,
	indexURL string,
	packURL string,
	expectedSHA256 string,
) (protocol.AnchorPack, string, error) {
	resolvedURL, err := ResolveHubPackURL(indexURL, packURL)
	if err != nil {
		return protocol.AnchorPack{}, "", err
	}
	raw, err := hf.FetchRawBytes(ctx, resolvedURL, MaxHubPayloadBytes)
	if err != nil {
		return protocol.AnchorPack{}, "", err
	}

	sum := sha256.Sum256(raw)
	actualHex := hex.EncodeToString(sum[:])
	wantHex := normalizeSHA256Hex(expectedSHA256)
	if wantHex != "" && !strings.EqualFold(actualHex, wantHex) {
		return protocol.AnchorPack{}, "", fmt.Errorf("SHA-256 完整性校验未通过：订阅索引声明为 %s，实际下载为 %s，已拦截导入", shortHash(wantHex), shortHash(actualHex))
	}

	var pack protocol.AnchorPack
	if err := json.Unmarshal(raw, &pack); err != nil {
		return protocol.AnchorPack{}, "", fmt.Errorf("解析 .anchor.json 失败: %w", err)
	}
	if pack.Schema == protocol.BackupSchema {
		return protocol.AnchorPack{}, "", errors.New("安全拦截：拒绝从公开订阅源导入私人冷备文件 (PRIVATE_DO_NOT_SHARE)")
	}
	if pack.Schema != "" && pack.Schema != protocol.PackSchema {
		return protocol.AnchorPack{}, "", fmt.Errorf("不支持的意图包协议版本: %q", pack.Schema)
	}
	if len(pack.Nodes) == 0 {
		return protocol.AnchorPack{}, "", errors.New("远端意图包为空（0 章节节点）")
	}
	if strings.TrimSpace(pack.PackID) == "" {
		pack.PackID = "pack_" + actualHex[:20]
	}
	return pack, actualHex, nil
}

func normalizeSHA256Hex(s string) string {
	t := strings.ToLower(strings.TrimSpace(s))
	t = strings.TrimPrefix(t, "sha256:")
	return strings.TrimSpace(t)
}

func shortHash(h string) string {
	if len(h) <= 12 {
		return h
	}
	return h[:12] + "…"
}
