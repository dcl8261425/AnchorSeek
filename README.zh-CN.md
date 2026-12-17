# AnchorSeek · 反聊天、零广告的结构化意图簇搜索引擎

**[English](README.md)** | **简体中文** | **[日本語](README.ja.md)** | **[한국어](README.ko.md)**

[![License](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](LICENSE)
[![Release](https://img.shields.io/badge/Release-v1.1.4-4F46E5.svg)](Makefile)
[![Core](https://img.shields.io/badge/Core-Pure_Go_1.23_(Zero_CGO)-00ADD8.svg)](go.mod)
[![Android](https://img.shields.io/badge/Android-Native_Kotlin_%2B_Jetpack_Compose-3DDC84.svg)](android/)
[![Protocol](https://img.shields.io/badge/Protocol-AnchorSeekProtocol%2F1.0_%2B_AnchorHub%2F1.0-059669.svg)](docs/PROTOCOL_SPEC.md)

**AnchorSeek** 是一个跨 **Windows / macOS / Linux（单文件免安装，~13 MB）** 与 **原生 Android（Kotlin + Jetpack Compose）** 的反聊天（Anti-Chat）、零广告、支持多模型一手信源交叉核验、可导出**双魂 PDF** 并订阅**静态 GitHub 意图簇库**的本地搜索归档引擎。

## 为什么不做聊天框？

> **“和 AI 聊天确实能解决问题，但事后回溯的成本太高了。”**

绝大多数开源 AI 客户端都在重造一维线性聊天框（Chat UI）。但当你查软件参数、比平台费率、核对公司财报、记录连续几天的症状演变或排查故障时，线性聊天流非常低效：过两周想花 2 秒钟翻出某一步的具体配比或公差，要在几十轮对话长河里翻到眼花；而传统搜索引擎前两页又充斥着 SEO 软文和返利链接。

AnchorSeek 把边界划得很清楚：

- **坚决不做的事**：
  - 现场推导数学物理公式、生成长篇代码工程、闲聊陪聊 —— 这类纯推理与生成任务请直接交给通用对话模型或代码 IDE。
  - 在 AnchorSeek 输入 `你好`、`hi` 或空回车，**消耗 0 Token（`< 2ms` 本地拦截）**，直接展开你的本地意图簇归档桌面。
- **专注做透的事**：
  - **去软文、只认一手核验**：并发调用多家官方联网搜索或本机宽带直抓网页，遇到无官方费率出处的 SEO 返利软文直接标注“证据不足不予采信”，剥离所有 `utm_* / spm / aff` 追踪参数，排成**一页式结构化卡片**（核心定论 + 仅在事实冲突时亮红标的对比矩阵 + 可打勾步骤清单与避坑指南）。
  - **两级意图簇沉淀**：自动按 **「一级分类 -> 二级课题 -> 章节与排障子分支」** 归档到本地 SQLite，支持 `Ctrl+K` 0-Token 毫秒级穿透全文检索与拖拽合并整理。
  - **双魂 PDF 与静态 GitHub 意图库**：既能一键导出微信可直接阅读、拖回客户端 2 毫秒复活整棵树的**双魂 PDF**，也能通过 `AnchorHub/1.0` 订阅任意 GitHub 静态 `index.json` 攻略源，并在原作者更新时**保留你本地的排障追问与打勾进度做无损增量同步**。

## 界面预览（桌面端 & 原生 Android 端）

### 桌面端（Windows / macOS / Linux · 托盘常驻 + `Alt+Space` 全局呼出）
![AnchorSeek Desktop UI](docs/screenshots/anchorseek-pc-ui.jpg)

### 原生 Android 端（4x1 桌面微件 + 全局划词搜索 + 微信双魂 PDF 直接导入）
![AnchorSeek Android UI](docs/screenshots/anchorseek-android-ui.jpg)

## 三个真实场景看懂 AnchorSeek

### 1. 搜高水文重灾区词条 —— 自动剔除 SEO 软文，只列官方可核验费率
当你搜 **“如何快速赚钱”** 这类在传统搜索引擎和短视频平台遍地割韭菜软文的词条时：
- AnchorSeek 直接锚定公安部（`mps.gov.cn`）反诈通报与人社部公共就业服务口径，在核心定论第一句写明“未检出任何可核验的零投入保证高收益项目”，将刷单返利、先垫资后提现直接归入 `必避大坑`；
- 对网页里高频冒出的“短剧推广、试玩游戏、问卷平台”，因命中结果多为返利推广软文且无官方一手费率表，直接标记**不予采信**；
- 仅把可核验官方规则的渠道（闲鱼 `0.6%` 基础软件服务费单笔封顶 60 元、Upwork `0%~15%` 浮动抽成、美团众包官方声明 `0 元注册` 警惕以租代购）排成对比矩阵与防坑步骤。

### 2. 多模型交叉取证 —— 一致事实不贴满屏标签，仅在硬事实分歧时亮红标
当你同时勾选 **千问 (`qwen4-max`) + 混元 (`hy4 / hy4-flash`)**（或 **Gemini + OpenAI**）核对 SaaS 建站费率或跨市场科技股财报（例如对比 `英伟达 vs 腾讯控股` 或 `Shopify` 迁站成本）时：
- 一致的数据与官方链接干净合并，绝不每个句子挂一堆模型角标；
- 一旦遇到硬事实口径冲突（例如一个模型抓取到 `Shopify` 按月付费 `\$39/月` 而另一个按年付折算 `\$29/月起`，或对比财报时检出英伟达 `FY2027 Q3` 实际对应自然年 `2026 年 8–10 月` 的财年错位及不同财经站 TTM PE 差异），单元格立即亮出红色 **「分歧」胶囊**，点击即可查看双方网页原文引用与直达链接。

### 3. 像维护 Git 仓库一样给攻略“打排障补丁”与“无损增量同步”
1. 你在设置页的 **「探索订阅源 (GitHub 意图库)」** 订阅了社区维护的《艾尔登法环》或技术排障静态库，一键拉取《白面具支线》，按步骤打勾推进到第 2 步。
2. 卡关时，直接在步骤 2 右侧点 **「在此步追问排障」** 输入：*“为什么我的白面具 npc 不见了？”* —— 引擎自动携带当前章节前置上下文检索，列出提前击杀鲜血君王蒙格导致红符永久消失等原因，并在步骤 2 下缩进挂载你自己的 `↳ 排障：白面具NPC不见了` 子分支。
3. 一周后，GitHub 仓库原作者修订了步骤 3 并新增了配装章节。你在「探索订阅源」点 **「↻ 增量同步」**：原作者的新章节自动合入，而**你之前打过的步骤勾选项与你自己追问出来的排障子分支 100% 完好保留**。

## 3 分钟 `¥0` 零成本启动指南

AnchorSeek 没有中间商账号体系，不卖 Token，所有密钥经操作系统硬件级加密（Windows `DPAPI` / Android `Keystore`）保存在你本机：

1. **完全 `¥0` 永久免费路线（省钱 `ECO` 模式）**：
   - 前往智谱开放平台申请官方永久免费的 **`GLM-4-Flash`** API Key，填入右上角 **「⚙ 设置 -> 官方接口与免费/本地算力」**（或直接连接本机 `Ollama`），顶部切换至 **「省钱 ECO」**。引擎使用你本机网络直抓公开网页并去噪提纯，**0 元联网附加费**。
2. **新用户免费额度体验双模型深搜（深搜 `PRO` 模式）**：
   - **腾讯云 TokenHub (`hy4-flash` / `hy4`)**：默认已预置腾讯云 TokenHub 官方地址（`https://tokenhub.tencentmaas.com/v1/chat/completions`），开通即送每模型 100 万免费体验 Token（有效期 1 年），原生支持联网搜索与二阶段极速归并。
   - **阿里云百炼 (`qwen4-max` / `qwen-plus`)** 或 **Google Gemini (`gemini-2.5-flash`)**：填入官方 Key 即可开启 `/v1/responses` 真流式多轮深搜（实时显示 `正在执行第 N 轮网页深搜与核对...` 进度心跳，支持按渠道独立配置 `30~600s` 超时与随时一键取消）。

## 5 步零服务器自建你的 GitHub 意图簇订阅库 (`hub-template/`)

仓库与发行包内置了开箱即用的 **[`hub-template/`](hub-template/)** 静态建库模板（无需买服务器、无需写后端代码）：

1. 新建一个公开 GitHub 仓库，将 `hub-template/` 下的文件拷入仓库根目录。
2. 修改 `hub.meta.json` 中的库标题（`hub_title`）与维护者名称。
3. 在 AnchorSeek 中整理好任意课题，点击 **「设置 -> 导入/导出 -> 导出当前意图簇净身包 (.anchor.json)」**（自动 100% 剥离个人画像与口语原话），放进 `packs/` 目录。
4. 本地运行 `python3 scripts/build_index.py`（纯 Python 标准库零依赖，自动校验隐私安全并生成带 `SHA-256` 校验码与相对路径的 `index.json`），或直接 `git push` 由内置的 GitHub Actions 自动构建提交。
5. 把生成的 `https://raw.githubusercontent.com/<你的用户名>/<仓库名>/main/index.json`（或 GitHub Pages / 国内静态 CDN 镜像链接）发给任何人，粘贴进 AnchorSeek **「探索订阅源」** 即可订阅。

## 核心架构一览

| 模块 | 技术实现 |
| :--- | :--- |
| **零 CGO 单文件桌面内核** | 纯 Go 1.23（`modernc.org/sqlite` + `tetratelabs/wazero`），Windows 版原生集成 Win32 系统托盘、`Alt+Space` 全局热键与 Edge WebView2 独立窗口，无 Electron 百兆内存负担。 |
| **双算力与流式深搜心跳** | **省钱 `ECO`**（本机住宅 IP 搜抓 + 官网 `/llms.txt` 与首页 JSON-LD 一手直读探针）与 **深搜 `PRO`**（Gemini / OpenAI / Claude / 百炼 Qwen / 腾讯云 TokenHub 混元 / 火山豆包 / DeepSeek 官方接口）；`/v1/responses` 全程 SSE 流式输出并精确去重统计深搜轮次。 |
| **本地全文秒搜、0-Token 建簇与 Markdown 导出** | 左侧栏 `Ctrl+K` **0-Token `<2ms` 全文检索**（DOM `TreeWalker` 安全高亮）；支持 `+新建` 或搜索框输入 `意图 分类名` 0-Token 秒建空白目录、双击条目单独改名、拖拽合并课题，以及一键复制/导出通用 **GitHub-Flavored Markdown (`.md`)** 直贴 Obsidian / Notion / GitHub。 |
| **去中心化订阅源 (`AnchorHub/1.0`)** | 零中心服务器，仅拉取用户主动订阅的静态 `index.json`；相对路径自动适配任意镜像站，强制 DNS 级 `ip.Unmap()` SSRF 防护、`8 MiB` 体积上限与 `SHA-256` 校验；`SyncImportedAnchorPack` 按 `source_node_id` 无损增量更新并 100% 保留本地追问分支与打勾状态。 |
| **双魂章节 PDF (`0 KB` 字体膨胀)** | 视觉层调用系统原生矢量打印，安装包 **0 KB 字体膨胀**；数据层按 ISO-32000 规范在尾部注入 `zlib` + `SHA-256` 校验的 `AnchorPack/1.0` 数据块，阅读器正常打开，拖入客户端 `<2ms` 无损还原。 |
| **隐私主权与按需局域网同步** | 外部导入包强制标记 `origin="imported"` 绝不污染本地 3 槽位画像（支持历史快照一键回滚）；局域网同步仅在弹窗开启期间临时唤醒端口，基于 `X25519 + PBKDF2 + AES-256-GCM` 双向认证（连续 3 次输错口令立即熔断销毁），跨桌面与 Android 按 `ULID + 墓碑` 无冲突合并。 |

## 快速开始与编译

### 1. Windows / macOS / Linux 桌面端
直接下载 Releases 中的便携包解压双击 `AnchorSeek.exe` 即可运行（数据默认保存在系统用户配置目录，也可通过 `-data-dir ./data` 指定纯便携目录），或从源码构建：

```bash
# 运行全量单元测试（纯 Go 零 CGO）
CGO_ENABLED=0 go test -count=1 -v ./...

# 编译 Windows / macOS (Apple Silicon & Intel) / Linux 单文件版
make build-windows build-macos build-linux
```

### 2. 原生 Android 客户端（独立纯净分发）
直接下载 Releases 中已签名的 `AnchorSeek-v1.1.4-Android-Release.apk` 安装（纯原生 Kotlin + Jetpack Compose Material 3，支持 Android 8.0+），或用 Android Studio 打开 `android/` 目录执行 `./gradlew assembleRelease`：

- 安装后可将 **4x1 桌面搜索微件** 拖到主屏，支持全局划词 **“用 AnchorSeek 搜索”**、微信接收双魂 `.pdf` 直接导入意图库、局域网与电脑双向加密同步 API Key 与意图簇，以及直接订阅 GitHub 静态意图库。

## 仓库目录结构

```text
AnchorSeek/
├── cmd/anchorseek-desktop/   # 桌面端主程序（系统托盘 + Alt+Space 全局热键 + 本地 HTTP/SSE 服务）
├── pkg/
│   ├── protocol/             # AnchorSeekProtocol/1.0、AnchorHub/1.0 结构与容错流式 BraceDepthScanner
│   ├── engine/               # 0-Token 寒暄拦截、并发取证、历史锚点二次召回、二阶段裁判归并
│   ├── providers/            # 7 大官方原生联网 API + 智谱免费通道 + Ollama + OpenRouter 流式适配器
│   ├── websearch/            # 省钱模式直抓、官网 /llms.txt 探针与 AnchorHub/1.0 SSRF/SHA-256 拉取器
│   ├── sanitize/             # 广告追踪参数 (utm_*/aff/spm/gclid) 剥离与 URL 净化
│   ├── dualsoulpdf/          # 双魂 PDF (ISO-32000 增量尾注 + SHA-256 + zlib) 注入与无损提取
│   ├── store/                # SQLite 存储引擎（意图簇整理、trusted_hubs 订阅表、无损增量同步、画像快照）
│   ├── lansync/              # 按需局域网 X25519 + PBKDF2 + AES-256-GCM 双向合并与 3 次输错熔断
│   ├── wasmplugin/           # 纯 Go wazero WebAssembly 搜索插件零信任沙箱
│   ├── browserhist/          # 本地浏览器近 90 天搜索词只读临时副本透明预览提取器
│   └── keyring/              # Windows DPAPI / 本地 AES-256-GCM 系统密钥保险箱
├── mobile/                   # gomobile 跨端纯 Go 桥接层
├── ui/web/                   # 无框架纯净 HTML/CSS/JS 桌面端界面
├── android/                  # 原生 Android 工程（Kotlin + Jetpack Compose + Widget + 划词 + 订阅源）
├── hub-template/             # 5 分钟零服务器自建 GitHub 静态意图库模板（含 build_index.py 与 Actions）
├── community-anchors/        # 首次启动内置示例 .anchor.json 与双魂 .pdf
├── plugins/                  # WebAssembly 净水插件示例配置
└── docs/                     # 协议规范文档 (PROTOCOL_SPEC.md) 与双端界面截图
```

## 开源许可

本项目基于 **[Apache License 2.0](LICENSE)** 宽松开源协议发布，欢迎自由使用、修改、自建垂直领域意图库或二次开发。
