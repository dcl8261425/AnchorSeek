# AnchorSeek · チャットUIを捨てた、広告ゼロの構造化インテント・クラスター検索エンジン

**[English](README.md)** | **[简体中文](README.zh-CN.md)** | **日本語** | **[한국어](README.ko.md)**

[![License](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](LICENSE)
[![Release](https://img.shields.io/badge/Release-v1.1.4-4F46E5.svg)](Makefile)
[![Core](https://img.shields.io/badge/Core-Pure_Go_1.23_(Zero_CGO)-00ADD8.svg)](go.mod)
[![Android](https://img.shields.io/badge/Android-Native_Kotlin_%2B_Jetpack_Compose-3DDC84.svg)](android/)
[![Protocol](https://img.shields.io/badge/Protocol-AnchorSeekProtocol%2F1.0_%2B_AnchorHub%2F1.0-059669.svg)](docs/PROTOCOL_SPEC.md)

**AnchorSeek** は、**Windows / macOS / Linux（単一バイナリ・インストール不要・約13MB）** および **ネイティブ Android（Kotlin + Jetpack Compose）** で動作する、アンチチャット（Anti-Chat）・広告ゼロのローカル優先検索＆プレイブック整理エンジンです。複数の公式Web検索対応LLMで一次情報を並列クロス検証し、結果を2階層の**インテント・クラスター（意図クラスター）**としてローカル SQLite に蓄積。2ミリ秒でインタラクティブな章ツリーを完全復元できる**二魂 PDF（Dual-Soul PDF）**の出力や、**GitHub 静的インテントHub（`AnchorHub/1.0`）**の購読・無損失差分同期に対応しています。

## なぜ「チャット画面」を作らないのか？

多くのオープンソース AI クライアントは対話型チャット UI を再現しています。しかし、技術手順の調査、SaaS やプラットフォームの手数料比較、企業決算の突合、トラブルシューティングにおいて直線的なチャット履歴は非常に非効率です。15回目の追加質問をする頃には2回目の前提条件が流れてしまい、従来の検索エンジンはアフィリエイト目的の SEO 記事ばかり。調べた結論を共有しようにも長いチャット画面のスクリーンショットを撮るしかありません。

AnchorSeek は役割の境界を明確に切っています：

- **あえてやらないこと**：
  - 雑談、数式のゼロからの演繹、大規模コードの生成 —— こうした純粋な推論やコーディングは既存の対話型 AI や専用 IDE に任せてください。
  - 検索欄に `こんにちは`、`hi`、または空のまま Enter を押した場合、**トークン消費ゼロ（`< 2ms` ローカル即時判定）**でローカルのアーカイブ画面を開きます。
- **徹底してやり抜くこと**：
  - **SEO アフィリエイト記事の排除と一次情報の検証**：公式 Web 検索 API または自宅回線からの直接取得を実行し、公式料金表などの裏付けがないアフィリエイト記事は「一次根拠なし・不採用」と明記。`utm_* / aff / spm / gclid` 等の追跡パラメータをすべて除去し、**1ページの構造化カード（核心結論 + 事実が食い違う箇所のみ赤く警告する比較マトリクス + チェックリスト付き手順＆落とし穴カード）**に整形します。
  - **2階層インテント・クラスター蓄積**：**「大分類 -> トピッククラスター -> 章＆トラブル解決サブブランチ」**としてローカル SQLite に自動整理。`Ctrl+K` による 0トークン・ミリ秒単位の全文横断検索やドラッグ＆ドロップ統合に対応。
  - **二魂 PDF と GitHub 静的インテントHub**：通常の PDF リーダーで綺麗に読め、AnchorSeek に戻せば `< 2ms` でツリーごと復活する**二魂 PDF**、およびローカルのチェック状態や追記ブランチを消さずに上流の更新だけを取り込める **`AnchorHub/1.0`** を搭載しています。

## 画面プレビュー（デスクトップ版 ＆ ネイティブ Android 版）

### デスクトップ版（Windows / macOS / Linux · トレイ常駐 + `Alt+Space` グローバル呼出）
![AnchorSeek Desktop UI](docs/screenshots/anchorseek-pc-ui.jpg)

### ネイティブ Android 版（4x1 ホームウィジェット + テキスト選択検索 + 二魂 PDF 直接インポート）
![AnchorSeek Android UI](docs/screenshots/anchorseek-android-ui.jpg)

## 3つの実運用シナリオ

### 1. アフィリエイト記事だらけの検索ワード —— 根拠のない誘導記事を切り捨て、公式規約のみを比較
「副業で早く稼ぐ方法」や各種プラットフォーム手数料など、従来の検索ではスパム記事が上位を占めるクエリを検索した場合：
- 警察庁・公的機関の詐欺注意喚起や各サービスの公式料金ページを一次根拠として固定し、「初期費用ゼロで高収益を保証する検証可能な案件は存在しない」と結論カード冒頭で明示。前払い・タスク報酬型の詐欺手口を `必避（FATAL）` として警告します；
- 検索結果に大量に出現する「ショート動画アフィリエイト、アンケートサイト、ゲーム試遊案件」などは、公式の手数料テーブルが確認できないため**不採用**として除外；
- 公式規約で検証できる手数料（Upwork `0%〜15%` 変動手数料、Fiverr `20%`、フリマアプリの基本手数料や公的求人窓口など）だけを比較表と手順カードにまとめます。

### 2. マルチモデル並列クロス検証 —— 一致事項はノイズなし、事実の食い違いだけ赤バッジ表示
**Gemini + OpenAI**（または **Qwen + Hunyuan**）など複数の検索エンジンを同時に有効にして、SaaS 料金や上場企業の決算（`NVIDIA vs テンセント` や `Shopify` 移行コストなど）を検証する場合：
- 両モデルで一致した数値や公式 URL は1つのセルにすっきり統合し、文ごとにモデル名のタグを並べる視覚ノイズを出しません；
- 月払い `\$39/月` と年払い換算 `\$29/月〜` の条件差や、`NVIDIA FY2027 Q3`（会計年度が暦年より約11ヶ月先行）と暦年四半期のズレによる PER 算出差など、**ハードファクト（価格・規約・会計基準）に食い違いが生じたセルにのみ赤い「相違（Conflict）」ピル**が点灯。クリックすると各モデルが取得した Web 原文の引用とリンクを即座に照合できます。

### 3. Git のように攻略ツリーへ「トラブル解決パッチ」を当て、無損失で差分同期
1. **「設定 -> 購読ソース探索 (GitHub インテントライブラリ)」** からコミュニティの静的 `index.json` を購読し、『エルデンリング・白面のヴァレーイベント』やサーバー構築手順をワンクリックで取得。ステップ1・2にチェックを入れながら進めます。
2. ステップ2で詰まったら、その行の **「この手順で質問・トラブル解決」** を押して *「バラ教会に白面の NPC がいないのはなぜ？」* と入力。エンジンが現在の章とステップの文脈を自動付与して検索し、「血の君主モーグを先に倒すと侵入サインが永久消滅する」等の原因を特定して、ステップ2の直下に `↳ 排障：白面NPC消失チェック` サブブランチをぶら下げます。
3. 後日、GitHub リポジトリの作者がステップ3を改訂し新章を追加した際、**「↻ 差分同期」** を押すと `source_node_id` によって上流の更新分だけがマージされ、**自分が付けたチェックマークとローカルで追加したトラブル解決ブランチは 100% そのまま保持されます**。

## 3分で始めるゼロコスト導入ガイド

AnchorSeek に中間アカウント基盤はなく、トークンの転売も行いません。API キーは OS のハードウェア／システム領域（Windows `DPAPI` / Android `Keystore` / ローカル `AES-256-GCM`）で暗号化保管され、SQLite 履歴データベースには一切書き込まれません。

1. **完全 `¥0` 無料ルート（節約 `ECO` モード）**：
   - ローカルの **`Ollama`**（APIキー不要）または無料枠のある公式 API（Google Gemini 無料枠や Zhipu **`GLM-4-Flash`** など）を **「⚙ 設定 -> 公式API・無料/ローカル演算」** に設定し、上部スイッチを **`ECO`** に切り替えます。自宅回線から直接公開ページと `/llms.txt` を取得・浄化するため、検索 API の追加課金は一切かかりません。
2. **公式ネイティブ Web 検索による並列深掘り（`PRO` モード）**：
   - **Google Gemini** (`google_search`)、**OpenAI** (`/v1/responses` `web_search`)、**Anthropic Claude** (`web_search_20250305`)、**Alibaba Qwen**、**Tencent Cloud TokenHub** (`hy4-flash` / `hy4`)、**Volcengine Doubao**、**DeepSeek**（裁定モデル）および **OpenRouter** に標準対応。
   - `/v1/responses` はリアルタイム SSE ストリーミングで多段階 Web 検索の進行ラウンドを重複なく表示し、プロバイダ別のタイムアウト設定（`30〜600秒`、標準 `180秒`）と即時キャンセルに対応しています。

## サーバー不要・5ステップで自分の GitHub インテントHubを公開 (`hub-template/`)

リポジトリと配布パッケージには、バックエンド不要の静的公開テンプレート **[`hub-template/`](hub-template/)** が同梱されています：

1. 新しい公開 GitHub リポジトリを作成し、`hub-template/` の中身をルートに配置します。
2. `hub.meta.json` のタイトル（`hub_title`）とメンテナ名を編集します。
3. AnchorSeek で整理したクラスターを **「設定 -> インポート/エクスポート -> 公開用クリーンパック出力 (`.anchor.json`)」**（個人プロファイルや生の口語クエリは自動 100% 除去）で書き出し、`packs/` フォルダに入れます。
4. ローカルで `python3 scripts/build_index.py`（標準ライブラリのみ・外部依存ゼロ、プライバシー検査と `SHA-256` ハッシュ計算を実行）を走らせるか、そのまま `git push` して同梱の GitHub Actions に `index.json` を自動生成させます。
5. 生成された `https://raw.githubusercontent.com/<ユーザー名>/<リポジトリ名>/main/index.json`（または GitHub Pages / CDN ミラー URL）を共有すれば、誰でも AnchorSeek から購読・差分同期できます。

## コアアーキテクチャ

| モジュール | 技術仕様 |
| :--- | :--- |
| **Zero-CGO 単一バイナリ設計** | Pure Go 1.23（`modernc.org/sqlite` + `tetratelabs/wazero`）。Windows では Win32 トレイ常駐、`Alt+Space` ホットキー、Edge WebView2 ウィンドウをネイティブ統合し、Electron のような肥大化を排除。 |
| **デュアル演算 ＆ SSE 深掘りハートビート** | **`ECO` モード**（ローカル SERP 抽出 + 公式サイト `/llms.txt` ＆ JSON-LD 直読プローブ）と **`PRO` モード**（7大公式ネイティブ検索 API + 2段階裁定統合・SSE 検索ラウンド重複排除カウンタ）。 |
| **0トークン即時全文検索 ＆ D&D 整理** | 左サイドバー `Ctrl+K` による **0トークン `< 2ms` 全文検索**（タイトル・比較表セル・手順・ドメインを横断し DOM `TreeWalker` で安全にハイライト）。ドラッグ＆ドロップ統合時に `entities_json` 公式 URL 記憶を無損失マージ。 |
| **分散型静的Hub (`AnchorHub/1.0`)** | 中央サーバーゼロ。ミラー互換の相対 `pack_url` 解決、DNS レベル `ip.Unmap()` SSRF 防御、`8 MiB` 上限、`SHA-256` 検証、ローカル追記とチェック状態を保持する `SyncImportedAnchorPack` を実装。 |
| **二魂 PDF (`0 KB` フォント肥大化ゼロ)** | 視覚層は OS 標準ベクター PDF 印刷を利用し内蔵フォント容量 `0 KB`；データ層は ISO-32000 準拠の `zlib` + `SHA-256` `AnchorPack/1.0` トレーラを末尾に付与し `< 2ms` で完全復元。 |
| **プライバシー主権 ＆ オンデマンド LAN 同期** | 外部パックは `origin="imported"` として隔離され、個人の3スロット記憶を汚染しません（スナップショットロールバック対応）。LAN 同期は画面を開いた時だけ一時ポートを起動し、`X25519 + PBKDF2 + AES-256-GCM` 相互認証（パスワード3回失敗で即時遮断）と `ULID + Tombstone` で PC・Android 間を競合なく双方向統合します。 |

## ビルドとインストール

### 1. Windows / macOS / Linux デスクトップ版
Releases からポータブル版をダウンロードして `AnchorSeek.exe` を起動するか、Go 1.23+ でソースからビルドできます（CGO 不要）：

```bash
# 全ユニットテストの実行
CGO_ENABLED=0 go test -count=1 -v ./...

# Windows / macOS (Apple Silicon & Intel) / Linux 向けクロスビルド
make build-windows build-macos build-linux
```

### 2. ネイティブ Android クライアント
Releases から署名済みの `AnchorSeek-v1.1.4-Android-Release.apk`（Android 8.0+ / `minSdk = 26` 対応）をダウンロードしてインストールするか、Android Studio で `android/` を開いて `./gradlew assembleRelease` を実行します。**4x1 検索ウィジェット**、ブラウザやチャット上のテキスト選択からの **「AnchorSeek で検索」**、二魂 `.pdf` の直接インポート、Wi-Fi 経由の PC 双方向暗号化同期に対応しています。

## ライセンス

本プロジェクトは **[Apache License 2.0](LICENSE)** のもとで公開されています。個人利用・学術利用・商用カスタマイズを問わず自由に利用・改変・再配布が可能です。
