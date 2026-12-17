# AnchorSeek Core Protocol Specification (`AnchorSeekProtocol/1.0`)

AnchorSeek replaces unstructured conversational chat logs with a deterministic, fault-tolerant streaming **NDJSON** block protocol, a privacy-sanitized **AnchorPack** interchange format, an ISO-32000 compliant **Dual-Soul PDF** trailer, and an on-demand **LAN X25519 Encrypted Sync** protocol.

## 1. Design Boundaries

1. **Zero-Chat Information Boundary**: AnchorSeek is strictly an internet retrieval, multi-source cross-verification, and step-playbook engine. Greeting inputs (`"你好"`, `"hello"`, empty Enter) are intercepted locally in `< 2ms` with `0` token cost and routed to the Local Intent Cluster Portal.
2. **Fault-Tolerant Streaming (`BraceDepthScanner`)**:
   - Strips `<think>...</think>` reasoning blocks on the fly.
   - Strips Markdown ` ```json ... ``` ` wrappers automatically.
   - Tracks brace depth (`{` / `}`) strictly outside JSON string literals and `\"` escapes so multi-line or concatenated JSON objects stream progressively as soon as each block closes.
   - Repairs common non-strict LLM quirks (trailing commas `,}` / `,]`, truncated EOF braces) and falls back to a clean `quick_verdict` card if a local small model outputs plain prose — **guaranteeing zero white-screen parse crashes**.
3. **Class-A Conflict Tagging Only**:
   - Consensus facts across models are merged into clean `val` strings with zero badge noise.
   - `diff: [{m, v, sid, quote, url}]` is emitted **only** when models disagree on Class-A hard facts (prices, fees, version prerequisites, quest failure triggers, regulatory policies).

## 2. Streaming NDJSON Block Schema (`AnchorSeekProtocol/1.0`)

Each search response streams up to 5 UI blocks followed by 1 silent `memory_delta` block:

### 2.1 `anchor_banner`
```json
{
  "block": "anchor_banner",
  "mode": "PRO",
  "inherited_cluster_id": "01JFA8...",
  "inherited_entities": ["艾尔登法环", "白面具梵雷"],
  "reason": "继承当前章节上下文：步骤2 蔷薇教堂入侵任务",
  "raw_q": "为什么我的白面具npc不见了？",
  "refined_q": "为什么我的白面具npc不见了？ | Elden Ring White Mask Varre missing Rose Church"
}
```

### 2.2 `quick_verdict`
```json
{
  "block": "quick_verdict",
  "title": "白面具梵雷消失的 4 种任务状态自检",
  "summary": "大概率是触发了进度转移或提前击杀了鲜血君王蒙格，并非游戏恶性 Bug。",
  "facts": [
    {"k": "首要排查", "v": "是否尚未在圆桌厅堂见过「双指」", "sids": ["s1"]},
    {"k": "不可逆断线", "v": "提前击杀鲜血君王蒙格会导致入侵红符永久失效", "sids": ["s2"]}
  ]
}
```

### 2.3 `comparison_matrix` (Standard & Cross-Month Historical Anchor Diff)
When `is_anchor_diff: true`, the matrix compares a newly searched entity against an older entity recalled from local SQLite long-term anchors (e.g., searching `CraftAStore` 30 days after `Shopify`):
```json
{
  "block": "comparison_matrix",
  "is_anchor_diff": true,
  "linked_cluster_id": "01JE00SHOPIFY...",
  "link_reason": "关联 30 天前独立站锚点：Shopify",
  "title": "CraftAStore 与历史在用方案 Shopify 迁站对比",
  "cols": ["平台", "基础月费", "平台抽佣", "数据自主权"],
  "rows": [
    {
      "entity": "Shopify (30天前锚点)",
      "url": "https://www.shopify.com",
      "cells": {
        "基础月费": {
          "diff": [
            {"m": "Gemini", "v": "月付 $39 / 年付折合 $29", "sid": "s1", "quote": "Basic plan $39 USD/mo billed monthly, $29 USD/mo billed yearly"},
            {"m": "混元", "v": "$29/月起", "sid": "s2", "quote": "Shopify Basic 基础版每月 29 美元起"}
          ]
        },
        "平台抽佣": {"val": "第三方支付加收 0.5% - 2%"},
        "数据自主权": {"val": "SaaS 托管，风控封店不可逆"}
      }
    }
  ]
}
```

### 2.4 `step_playbook`
```json
{
  "block": "step_playbook",
  "title": "逐步排查与补救流程",
  "steps": [
    {"no": 1, "name": "回引导之始检查原位", "act": "传送回宁姆格福【引导之始】赐福点...", "params": ["赐福点：引导之始"], "sids": ["s1"]}
  ],
  "pitfalls": [
    {"level": "FATAL", "q": "已经提前打死了鲜血君王蒙格怎么办？", "a": "本局周目内王朝白面具三次红符入侵将彻底关闭，只能进入下一周目（NG+）或由联机好友丢取。", "sids": ["s2"]}
  ]
}
```

### 2.5 `sources`
All URLs pass through `pkg/sanitize.CleanURL`, stripping `utm_*`, `spm`, `aff`, `affiliate`, `ref`, `gclid`, `fbclid`, `msclkid`, `yclid`, and blocking `javascript:` / `data:` / `vbscript:` / `file:` schemes.

### 2.6 `memory_delta` (Piggybacked Zero-Extra-Call Persistence)
Consumed silently by the local SQLite store to mount `CHAPTER` or `BRANCH` nodes under `DomainGroup -> IntentCluster`, update entity digests, and submit confidence-gated patches to the 3-slot `ProfileState`.

## 3. Dual-Soul PDF Wire Format (`ANCHORSEEK_DUALSOUL_V1`)

1. **Visual Soul (0 KB Bundled CJK Font)**: Rendered natively by the OS print stack (Windows Edge WebView2 `--print-to-pdf`, macOS/Linux headless Chromium/WebKit, Android `PdfDocument` Canvas).
2. **Data Soul (ISO-32000 Incremental Trailer)**:
   - Serializes `AnchorPack/1.0` JSON (`origin` sanitized, zero personal profile or API keys).
   - Computes `SHA-256(rawJSON)` hex digest and compresses `rawJSON` with `zlib` (`BestCompression`) + Base64.
   - Appends indirect `/EmbeddedFile` object `99999 0 obj` + magic comment envelope:
     `%ANCHORSEEK_DUALSOUL_V1_BEGIN:<sha256_hex>|<base64_zlib>:ANCHORSEEK_DUALSOUL_V1_END`
   - Any PDF reader (WeChat, Adobe, Preview, Chrome) displays the visual guidebook normally; dragging into AnchorSeek PC or choosing **"用其他应用打开 -> 导入 AnchorSeek 意图库"** on Android extracts and mounts the interactive chapter tree in `< 2ms` with zero OCR loss.

## 4. On-Demand LAN Sync Wire Protocol (`AnchorSync/1.0`)

- **Discovery**: Ephemeral UDP broadcast on port `47788` (`ANCHORSEEK_LAN_V1`) active **only** while the user opens the Sync dialog (Android explicitly acquires/releases `WifiManager.MulticastLock`, plus manual `IP:Port` fallback for AP-isolated routers).
- **Handshake & Encryption**:
  1. Ephemeral `X25519` ECDH public key exchange (`32` bytes each) + random `16`-byte salt.
  2. `sharedSecret = X25519(priv, peerPub)`, `pwKey = PBKDF2-HMAC-SHA256(password, salt, 60000, 32)`.
  3. Session key `sessionKey = SHA-256(sharedSecret || pwKey || "ANCHORSEEK-LAN-AES256GCM-V1")`.
  4. Mutual `HMAC-SHA256` challenge verification (`CLIENT_AUTH_V1` / `SERVER_AUTH_V1`) **before** transmitting any database record.
  5. **3-Strike Session Fuse**: 3 failed password handshakes immediately close the listener and invalidate the temporary session.
- **Conflict-Free Merge**: Entities carry monotonic `ULID` primary keys, `updated_at_ms`, and `deleted_at_ms` tombstones so deletions never resurrect across PC and Android.

## 5. Decentralized Static Intent Hub Protocol (`AnchorHub/1.0`)

AnchorSeek operates with **zero central servers** and **zero pre-bundled commercial feeds**. Users subscribe exclusively to static `index.json` URLs they choose to trust (hosted on GitHub Raw, GitHub Pages, Cloudflare Pages, or any static mirror):

1. **Static `index.json` Feed Schema (`AnchorHub/1.0`)**:
   ```json
   {
     "schema": "AnchorHub/1.0",
     "hub_id": "anchorseek-starter-hub",
     "hub_title": "AnchorSeek 开源实证意图库示例源",
     "maintainer": "AnchorSeek Community",
     "updated_at_ms": 1797592800000,
     "packs": [
       {
         "pack_id": "01JFD00008MINIFIGCRAFTPK08",
         "domain_group": "乐高与积木人仔收藏",
         "cluster_title": "第三方定制人仔工艺与工坊消歧实证",
         "node_count": 2,
         "updated_at_ms": 1797592800000,
         "pack_url": "./packs/minifigure-uv-pad-resin-craft.anchor.json",
         "sha256": "e1c97e0590dcbf4d921256548421e240a2b4d4273a3abca64419472e14ae1cf2"
       }
     ]
   }
   ```
2. **Mirror-Agnostic Relative URLs & Fetch Security**:
   - Relative `pack_url` paths (`./packs/xxx.anchor.json`) resolve dynamically against the subscribed `index_url` base so users can switch between `raw.githubusercontent.com`, GitHub Pages, or CDN mirrors without modifying `index.json`.
   - Production fetches enforce DNS-level `ip.Unmap()` SSRF protection, an `8 MiB` hard payload cap, `SHA-256` integrity verification against `entry.sha256`, `PRIVATE_DO_NOT_SHARE` backup rejection, and `sanitize.CleanURL` stripping on all imported block URLs.
3. **Non-Destructive Incremental Sync (`SyncImportedAnchorPack`)**:
   - Each imported node stores `source_node_id = packNode.node_id` alongside `origin = "imported"`.
   - When an upstream maintainer updates an existing `pack_id`, `SyncImportedAnchorPack` updates `origin == "imported"` chapters in-place (preserving their local primary key IDs and the user's `checked_steps_json` checkmarks), appends newly added upstream chapters, **100% preserves all `origin == "local"` user troubleshooting sub-branches**, and never mutates the user's personal `ProfileState`.
