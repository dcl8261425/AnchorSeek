# AnchorSeek — Anti-Chat, Zero-Ad Structured Intent Cluster Search Engine

**English** | **[简体中文](README.zh-CN.md)** | **[日本語](README.ja.md)** | **[한국어](README.ko.md)**

[![License](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](LICENSE)
[![Release](https://img.shields.io/badge/Release-v1.1.4-4F46E5.svg)](Makefile)
[![Core](https://img.shields.io/badge/Core-Pure_Go_1.23_(Zero_CGO)-00ADD8.svg)](go.mod)
[![Android](https://img.shields.io/badge/Android-Native_Kotlin_%2B_Jetpack_Compose-3DDC84.svg)](android/)
[![Protocol](https://img.shields.io/badge/Protocol-AnchorSeekProtocol%2F1.0_%2B_AnchorHub%2F1.0-059669.svg)](docs/PROTOCOL_SPEC.md)

**AnchorSeek** is a local-first, anti-chat, zero-ad structured search and playbook engine for **Windows / macOS / Linux** (single portable pure-Go binary, ~13 MB) and **Native Android** (Kotlin + Jetpack Compose). It cross-verifies primary web sources across multiple official search-enabled LLMs, organizes findings into a two-level **Intent Cluster** SQLite library, exports **Dual-Soul PDFs** that restore into interactive chapter trees in `< 2ms`, and subscribes to static **GitHub Intent Hubs** (`AnchorHub/1.0`) with lossless incremental sync.

## Why Not Another Chat UI?

> **"Chatting with AI solves the problem in the moment, but the cost of retrieving that exact answer two weeks later is way too high."**

Most open-source AI clients rebuild 1D linear chat boxes. Linear chat is great for open-ended brainstorming or coding, but painful for deterministic reference knowledge — software parameters, fee audits, financial comparisons, symptom timelines, or multi-step SOPs: two weeks later, finding one exact tolerance number buried across 60 chat turns takes minutes, while traditional search engines flood page one with affiliate SEO slop.

AnchorSeek draws a hard product boundary:

- **What AnchorSeek refuses to do**:
  - Open-ended small talk, deriving physics equations from scratch, or scaffolding software repositories — hand pure reasoning and code generation to your coding IDE or conversational assistant.
  - Typing `hi`, `hello`, or pressing Enter on an empty box consumes **0 tokens (`< 2ms` local interception)** and opens your local Intent Cluster archive portal directly.
- **What AnchorSeek focuses on**:
  - **Rejecting SEO Slop & Stripping Tracking Tails**: Queries official web-search APIs or fetches pages directly from your residential IP, flags affiliate clickbait that lacks primary official documentation as unverified, strips `utm_* / aff / spm / gclid` parameters, and renders a single clean structured page (**Core Verdict + Conflict-Highlighted Comparison Matrix + Checkable Step Playbook & Pitfalls**).
  - **Two-Level Local Intent Clusters**: Archives every verified answer under **`Domain Group -> Topic Cluster -> Chapters & Troubleshooting Branches`** in local SQLite, with `Ctrl+K` 0-token `< 2ms` full-text search and drag-and-drop cluster merging.
  - **Dual-Soul PDFs & Decentralized GitHub Intent Hubs**: Export any cluster as a vector PDF readable in any PDF viewer that simultaneously unpacks back into a live chapter tree in `< 2ms`, or subscribe to static GitHub `index.json` feeds and pull upstream updates **without overwriting your local checkmarks or troubleshooting notes**.

## Interface Preview (Desktop & Native Android)

### Desktop (Windows / macOS / Linux · System Tray + `Alt+Space` Global Hotkey)
![AnchorSeek Desktop UI](docs/screenshots/anchorseek-pc-ui.jpg)

### Native Android (4x1 Home Screen Widget + Text-Selection Search + Direct Dual-Soul PDF Import)
![AnchorSeek Android UI](docs/screenshots/anchorseek-android-ui.jpg)

## Three Real-World Workflows

### 1. High-Spam Search Queries — Filtering Out Affiliate Clickbait
When searching topics notorious for affiliate SEO spam (such as *"fastest ways to earn extra income"* or platform fee comparisons):
- AnchorSeek anchors directly on primary government anti-fraud advisories and official platform fee schedules, stating upfront that no verifiable zero-investment guaranteed-return scheme exists;
- Common SEO bait (*"short-drama affiliate programs, paid survey farms, game-testing apps"*) lacking verifiable primary fee disclosures are explicitly flagged as **unverified and excluded**;
- Only channels with auditable official rules (e.g., Upwork `0%–15%` variable service fee, Fiverr `20%` flat commission, secondhand marketplace `0.6%` base fee caps, and zero-deposit official gig portals) make it into the comparison table alongside red `FATAL` scam warnings.

### 2. Multi-Model Cross-Verification — Zero Badge Clutter, Red Alerts Only on Hard Conflicts
When you enable two or more search engines concurrently (e.g., **Gemini + OpenAI** or **Qwen + Hunyuan**) to audit SaaS pricing or public company filings (`NVIDIA vs Tencent` or `Shopify` migration):
- Consensus facts merge cleanly into a single cell without plastering model badges across every sentence;
- **Only** Class-A factual conflicts — such as one engine quoting a `\$39/mo` monthly rate while another quotes `\$29/mo` billed annually, or differing P/E ratios caused by `NVIDIA FY2027` fiscal-calendar offsets vs. calendar quarters — light up a clickable red **`Conflict`** pill revealing each model's exact quoted webpage excerpt and source link.

### 3. Git-Style Troubleshooting Branches & Lossless Incremental Hub Sync
1. Open **Settings -> Explore Hubs (GitHub Intent Libraries)**, paste a static GitHub `index.json` feed URL, pull an *Elden Ring — White Mask Varré* or Linux ops playbook, and check off Steps 1 and 2 as you progress.
2. Stuck on Step 2? Click **Ask / Troubleshoot on This Step** and type: *"Why is the White Mask NPC missing at Rose Church?"* — AnchorSeek automatically binds the exact chapter + step context, diagnoses the 4 desync triggers (including the irreversible `[FATAL]` lockout if Mohg, Lord of Blood is defeated early), and indents `↳ Troubleshooting: White Mask NPC Missing` right under Step 2.
3. A week later, the upstream GitHub maintainer updates Step 3 and adds a new DLC chapter. Click **↻ Incremental Sync**: upstream edits and new chapters merge in via `source_node_id` while **100% preserving your local step checkmarks and your personal troubleshooting sub-branches**.

## 3-Minute Zero-Cost Quick Start

AnchorSeek has **no middleman account system** and sells zero tokens. API keys are encrypted locally via OS hardware/system keyrings (Windows `DPAPI` / Android `Keystore` / local `AES-256-GCM`) and never touch SQLite:

1. **`\$0` Permanent Free Route (`ECO` Mode)**:
   - Connect local **`Ollama`** (no key required) or paste a free official API key (such as Zhipu **`GLM-4-Flash`** or Google Gemini free tier) in **Settings -> Official APIs & Free/Local Compute**, then switch the top bar to **`ECO`**. AnchorSeek fetches public web pages and `/llms.txt` directly over your own network at `\$0` search surcharge.
2. **Multi-Engine Deep Search (`PRO` Mode)**:
   - Supports 7 native web-search APIs out of the box: **Google Gemini** (`google_search`), **OpenAI** (`/v1/responses` `web_search`), **Anthropic Claude** (`web_search_20250305`), **Alibaba Model Studio Qwen** (`/compatible-mode/v1/responses`), **Tencent Cloud TokenHub** (`hy4-flash` / `hy4`, includes 1M free trial tokens on new accounts), **Volcengine Doubao**, and **DeepSeek** (adjudicator), plus **OpenRouter**.
   - `/v1/responses` streams over real-time SSE with deduplicated multi-round web-search heartbeats, per-provider configurable timeouts (`30–600s`, default `180s`), and instant cancellation.

## Publish Your Own Zero-Server GitHub Intent Hub in 5 Steps (`hub-template/`)

Every release and repository clone bundles **[`hub-template/`](hub-template/)**, a zero-backend static publisher kit:

1. Create a new public GitHub repository and copy the contents of `hub-template/` into its root.
2. Edit `hub.meta.json` (`hub_id`, `hub_title`, `maintainer`, `description`).
3. Export any cluster from AnchorSeek via **Settings -> Import/Export -> Export Sanitized AnchorPack (`.anchor.json`)** (automatically strips all personal profile slots and raw colloquial queries) and drop the file into `packs/`.
4. Run `python3 scripts/build_index.py` locally (zero external dependencies; enforces privacy checks and writes relative `./packs/...` paths + `SHA-256` digests into `index.json`), or simply `git push` to let the bundled `.github/workflows/publish-hub.yml` Action build and commit `index.json` automatically.
5. Share your `https://raw.githubusercontent.com/<user>/<repo>/main/index.json` (or GitHub Pages / CDN mirror URL) — anyone can subscribe in AnchorSeek with one click.

## Core Architecture

| Module | Implementation |
| :--- | :--- |
| **Zero-CGO Single-File Desktop Core** | Pure Go 1.23 (`modernc.org/sqlite` + `tetratelabs/wazero`). Native Win32 system tray, `Alt+Space` global hotkey, and Edge WebView2 app shell without bundling a 150 MB Electron runtime. |
| **Dual Compute & SSE Deep-Search Heartbeats** | **`ECO` Mode** (local SERP extraction + first-pass official domain `/llms.txt` & JSON-LD probe) and **`PRO` Mode** (7 native official web-search APIs + two-stage adjudication with deduplicated SSE search-round counters). |
| **0-Token Instant Search, Organize & Markdown Export** | Left sidebar `Ctrl+K` **0-token `< 2ms` full-text filter** with XSS-safe DOM `TreeWalker` highlighting; `+New` or `意图 <Category>` 0-token local folder creation, double-click single-entry rename, drag-and-drop cluster merging, and 1-click **GFM Markdown (`.md`)** copy/export for Obsidian, Notion, and GitHub. |
| **Decentralized Static Hubs (`AnchorHub/1.0`)** | Zero central server; mirror-agnostic relative `pack_url` resolution, DNS-level `ip.Unmap()` SSRF protection, `8 MiB` payload cap, `SHA-256` verification, and non-destructive `SyncImportedAnchorPack` preserving local branches & checkmarks. |
| **Dual-Soul PDF (`0 KB` Font Bloat)** | Visual layer uses OS-native vector PDF printing (`0 KB` bundled CJK font bloat); data layer appends an ISO-32000 `zlib` + `SHA-256` `AnchorPack/1.0` trailer restored in `< 2ms`. |
| **Privacy Sovereignty & On-Demand LAN Sync** | External packs carry `origin="imported"` isolation so they never mutate your 3-slot local profile (with 1-click snapshot rollback). Ephemeral LAN sync uses `X25519 + PBKDF2 + AES-256-GCM` mutual auth with a **3-strike wrong-password session fuse** and conflict-free `ULID + tombstone` bidirectional merge across PC and Android. |

## Build & Installation

### 1. Windows / macOS / Linux Desktop
Download the portable archive from Releases and run `AnchorSeek.exe` directly, or build from source with Go 1.23+ (zero CGO required):

```bash
# Run all unit tests
CGO_ENABLED=0 go test -count=1 -v ./...

# Cross-compile Windows, macOS (Apple Silicon & Intel), and Linux binaries
make build-windows build-macos build-linux
```

### 2. Native Android Client
Download the signed `AnchorSeek-v1.1.4-Android-Release.apk` from Releases (supports Android 8.0+, `minSdk = 26`), or build `android/` via Android Studio / `./gradlew assembleRelease`. Pin the **4x1 Search Widget** to your home screen, trigger **Search with AnchorSeek** from any text selection menu, import Dual-Soul `.pdf` files directly from chat apps, or sync bidirectionally with your desktop over local Wi-Fi.

## Repository Layout

```text
AnchorSeek/
├── cmd/anchorseek-desktop/   # Desktop entrypoint (Win32 tray + Alt+Space hotkey + local HTTP/SSE server)
├── pkg/
│   ├── protocol/             # AnchorSeekProtocol/1.0, AnchorHub/1.0 schemas & fault-tolerant BraceDepthScanner
│   ├── engine/               # 0-token greeting guard, parallel retrieval, anchor recall & Stage-2 adjudication
│   ├── providers/            # 7 official native web-search APIs + GLM-4-Flash + Ollama + OpenRouter adapters
│   ├── websearch/            # ECO local SERP/page extractor, /llms.txt probe & SSRF-safe HubFetcher
│   ├── sanitize/             # Affiliate/tracking parameter stripper (utm_*/aff/spm/gclid) & URL cleaner
│   ├── dualsoulpdf/          # ISO-32000 Dual-Soul PDF trailer injector & <2ms lossless extractor
│   ├── store/                # SQLite engine (cluster organizer, trusted_hubs, lossless sync, profile snapshots)
│   ├── lansync/              # On-demand X25519 + PBKDF2 + AES-256-GCM LAN sync with 3-strike fuse
│   ├── wasmplugin/           # Pure-Go wazero WebAssembly zero-trust search plugin sandbox
│   ├── browserhist/          # Opt-in read-only local browser 90-day search keyword preview extractor
│   └── keyring/              # Windows DPAPI / local AES-256-GCM hardware-backed key vault
├── mobile/                   # gomobile cross-platform pure-Go bridge
├── ui/web/                   # Framework-free pure HTML/CSS/JS desktop interface
├── android/                  # Native Android app (Kotlin + Jetpack Compose + 4x1 Widget + Hub Sync)
├── hub-template/             # 5-minute zero-server GitHub static Intent Hub starter kit
├── community-anchors/        # Built-in first-launch sample .anchor.json & Dual-Soul .pdf packs
├── plugins/                  # Sample declarative & WebAssembly clean-search plugins
└── docs/                     # Protocol specification (PROTOCOL_SPEC.md) & UI screenshots
```

## License

Released under the **[Apache License 2.0](LICENSE)**. Free for personal, academic, and commercial customization.
