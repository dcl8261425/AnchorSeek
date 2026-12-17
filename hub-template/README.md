# AnchorHub/1.0 · 5 分钟零服务器自建意图簇订阅库模板

这是 **AnchorSeek v1.1.0+** 内置的去中心化静态意图库开库模板（`AnchorHub/1.0`）。无需购买任何云服务器或域名，依靠纯静态文件（GitHub Raw / GitHub Pages / Cloudflare Pages / 任意静态 CDN 镜像）即可维护一个**支持他人订阅、SHA-256 完整性校验、且保留订阅者本地追问与打勾进度的无损增量更新库**。

## 5 步发布你自己的公开意图库

1. **新建仓库**：把本 `hub-template/` 目录下的所有文件上传到一个新的公开 GitHub 仓库（例如 `your-name/my-anchor-hub`）。
2. **修改库名**：编辑 `hub.meta.json` 中的 `hub_id`、`hub_title`、`maintainer` 与 `description`。
3. **放入攻略包**：在 AnchorSeek 客户端整理好任意课题后，点击 **「设置 -> 导入/导出 -> 导出当前意图簇净身包 (.anchor.json)」**（系统已自动 100% 剔除你的个人画像与原始口语搜索词），把 `.anchor.json` 文件丢进 `packs/` 文件夹。
4. **生成 `index.json`**：
   - **方式 A（全自动）**：直接 `git push` 到 GitHub，内置的 `.github/workflows/publish-hub.yml` 会自动校验隐私安全、计算每个包的 `SHA-256` 并把最新的 `index.json` 提交回仓库。
   - **方式 B（本地一行命令）**：运行 `python3 scripts/build_index.py`（纯 Python 标准库，零第三方依赖），再把生成的 `index.json` 一起 `git push`。
5. **分享订阅链接**：把仓库的 Raw 地址发给朋友或社群：
   ```text
   https://raw.githubusercontent.com/<你的用户名>/<仓库名>/main/index.json
   ```
   （因为 `index.json` 内采用 `./packs/xxx.anchor.json` 相对路径，国内用户把前缀换成任意静态加速镜像或 GitHub Pages 域名同样直接可用，无需改动 `index.json` 一行代码。）

## 当你后续更新某个攻略包时会发生什么？

只要保持 `.anchor.json` 内的 `pack_id` 不变（在原意图簇上继续补充章节后重新导出，或直接编辑原 JSON 的章节并重新运行 `build_index.py`）：
- 已订阅你仓库的用户在 AnchorSeek 点 **「全部刷新」** 时，该卡片会自动亮起绿色 **「↻ 增量同步（有更新 · 保留本地追问）」** 按钮；
- 点击后，AnchorSeek 会通过 `source_node_id` 原地更新你修订的既有章节、追加你新增的章节，同时 **100% 保留用户自己在步骤下打的勾 (`checked_steps`) 以及用户自己追问挂载的本地排障子分支 (`origin="local"`)**。
