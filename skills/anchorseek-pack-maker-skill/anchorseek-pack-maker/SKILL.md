---
name: anchorseek-pack-maker
description: Research primary official docs, developer forums, and GitHub issues to distill dense, zero-fluff structured knowledge packs in AnchorPack/1.0 (.anchor.json, plus optional AnchorHub/1.0 index.json manifest) for 1-click import into AnchorSeek Desktop and Android. Use whenever the user asks to pack, export, distill, or save a topic or conversation for AnchorSeek, requests an .anchor.json file, or mentions "AnchorSeek知识包", "打个anchor包", "压成搜索卡", "导入我的搜索知识库", "生成.anchor.json", "AnchorPack", or "同步到AnchorHub".
license: Apache-2.0
---
# anchorseek-pack-maker

Research primary sources across English and multilingual technical communities, then compile verified parameters, comparison matrices, executable playbooks, and troubleshooting branches into schema-valid `AnchorPack/1.0` (`.anchor.json`) packs ready for 1-click import into [AnchorSeek](https://github.com/dcl8261425/AnchorSeek) (Windows, macOS, Linux, and Android).

## When to Use

- The user asks to research a software tool, workflow, game questline, financial comparison, hardware setup, or troubleshooting topic and export it as an `.anchor.json` pack for `AnchorSeek`.
- The user wants to distill insights already discussed in the current conversation into a structured `AnchorSeek` local SQLite knowledge pack ("压成卡导入我的知识库", "打个 anchor 包", "导出进 AnchorSeek").
- The user asks to add or update a pack inside a static GitHub `AnchorHub/1.0` (`index.json` + `packs/<slug>.anchor.json`) repository.

## Steps

### Step 1: Penetrate Primary Sources Before Structuring

1. Run targeted web searches and read full pages, prioritizing official manuals, developer forum replies, GitHub issues, and primary filings over secondary SEO summaries.
2. For overseas software, 3D/video tools, or open-source libraries, query in English against official domains (for example `site:forum.nomadsculpt.com`, `docs.blender.org`, official GitHub discussions) so local search-index gaps never degrade the card into generic advice.
3. Collect exact menu paths, numeric thresholds, version numbers, developer-confirmed bug boundaries, and verbatim `https://` source URLs. Never invent URLs or backfill unverified parameters from memory.

### Step 2: Plan the Intent Cluster Hierarchy (`CHAPTER` and `BRANCH`)

Organize the pack around how the user will retrieve it later via `Ctrl+K` local full-text search in `AnchorSeek`:

- `domain_group`: Concise top-level folder name in the left sidebar (for example `"Nomad Sculpt"`, `"DaVinci Resolve"`, `"3D打印与切片"`). Match the user's existing group name if mentioned.
- `cluster_title`: Specific sub-topic playbook title (for example `"笔刷机制与硬边折痕实战"`).
- `CHAPTER` nodes (`role: "CHAPTER"`, `parent_node_id: null`, `sort_order: 10, 20, 30...`): 1 to 6 self-contained main chapters covering distinct sub-questions.
- `BRANCH` nodes (`role: "BRANCH"`, `parent_node_id: "<parent_chapter_node_id>"`, `sort_order: 11, 12...`): Optional indented troubleshooting sub-branches (`└`) attached under a specific chapter for high-frequency failure modes ("为什么开了某开关还是失效？").

### Step 3: Author Strict `AnchorPack/1.0` JSON Without Filler

Build `<slug>.anchor.json` conforming strictly to `AnchorSeek`'s Go (`pkg/protocol/types.go`) and Android Kotlin (`NativeSqliteStore.kt`) importer schema:

```json
{
  "schema": "AnchorPack/1.0",
  "pack_id": "01JANCHORPACKDETERMINISTIC1",
  "exported_at_ms": 1797631800000,
  "domain_group": "一级分类名",
  "cluster_title": "二级课题名",
  "verified_models": ["Gemini"],
  "nodes": [
    {
      "node_id": "01JANCHORNODECHAPTER000001",
      "parent_node_id": null,
      "sort_order": 10,
      "role": "CHAPTER",
      "chapter_title": "清晰直击痛点的章节标题",
      "step_note": "悬停在左侧目录上显示的一句话章节摘要",
      "created_at_ms": 1797631200000,
      "blocks": [
        {
          "block": "anchor_banner",
          "mode": "ECO",
          "inherited_entities": ["核心实体A", "版本或官方源"],
          "reason": "一句话说明本章节核验的一手信源范围与解决的核心痛点"
        },
        {
          "block": "quick_verdict",
          "title": "核心定论标题",
          "summary": "2-4句高密度定论：直接给出结论、核心参数组合与决策分界线，零客套铺垫。",
          "facts": [
            { "k": "关键机制或阈值", "v": "具体参数、菜单路径或硬性边界", "sids": ["s1"] },
            { "k": "高危红线", "v": "导致翻车或损坏数据的具体触发条件", "sids": ["s2"] }
          ]
        },
        {
          "block": "comparison_matrix",
          "title": "横向对比与分工对照表",
          "cols": ["工具 / 方案", "核心作用", "关键参数与实战窍门", "官方出处"],
          "rows": [
            {
              "entity": "方案A",
              "url": "https://example.com/official-thread-1",
              "cells": {
                "工具 / 方案": { "val": "方案A" },
                "核心作用": { "val": "具体几何或工程作用" },
                "关键参数与实战窍门": {
                  "val": "主推参数与用法",
                  "diff": [
                    {
                      "m": "官方论坛实证",
                      "v": "一手参数结论",
                      "sid": "s1",
                      "quote": "Short verbatim quote from retrieved source",
                      "url": "https://example.com/official-thread-1"
                    },
                    {
                      "m": "常见误传",
                      "v": "容易踩坑的常规说法",
                      "sid": "s2",
                      "url": "https://example.com/source-2"
                    }
                  ]
                },
                "官方出处": { "val": "https://example.com/official-thread-1" }
              }
            }
          ]
        },
        {
          "block": "step_playbook",
          "title": "可执行操作清单与避坑排障",
          "steps": [
            {
              "no": 1,
              "name": "动作导向的步骤标题（含核心参数）",
              "act": "具体到菜单层级、按钮位置、数值输入方式与检验标准的操作说明。",
              "params": ["Menu -> Submenu -> Option", "Threshold = 20°"],
              "sids": ["s1"]
            }
          ],
          "pitfalls": [
            {
              "level": "FATAL",
              "q": "会导致成果损毁、死档或数据报错的致命操作",
              "a": "底层原因解释 + 唯一安全的规避铁律。",
              "sids": ["s2"]
            },
            {
              "level": "DESYNC",
              "q": "参数开了却没效果或界面反直觉的高频翻车点",
              "a": "隐藏前置开关或输入方式说明。",
              "sids": ["s1"]
            },
            {
              "level": "TIP",
              "q": "提升效率或手感的进阶贴士",
              "a": "具体组合技巧。",
              "sids": ["s1"]
            }
          ]
        },
        {
          "block": "sources",
          "items": [
            {
              "id": "s1",
              "title": "Retrieved Page or Thread Title",
              "url": "https://example.com/official-thread-1",
              "domain": "example.com",
              "via": ["Gemini"]
            }
          ]
        }
      ]
    }
  ]
}
```

### Step 4: Validate with `scripts/validate_anchor_pack.py`

Run the bundled validator before delivering the `.anchor.json` file (or `.zip` archive):

```bash
python3 scripts/validate_anchor_pack.py <slug>.anchor.json --emit-hub-entry
```

The validator checks:

1. `schema == "AnchorPack/1.0"` and non-empty `nodes[]` with deterministic 26-character uppercase IDs (`pack_id` and `node_id`) so incremental `SyncImportedAnchorPack` updates preserve local checkmarks and `BRANCH` notes.
2. Every `comparison_matrix` row populates `cells[col]` for every column in `cols`, preventing blank `-` table cells.
3. Zero generic filler steps (rejects low-signal padding such as `"熟悉界面"`, `"观看教程视频"`, or `"加入社区交流"`).
4. Zero internal `memory_delta` blocks leaked into shareable packs, and valid `http(s)://` URLs on all `sources` entries.
5. Prints a ready-to-paste `AnchorHub/1.0` `index.json` entry with exact `sha256` digest when `--emit-hub-entry` is passed.

## Gotchas

- **Zero Slot-Filling Padding (`steps[]` Anti-Fluff Rule)**: Never pad `step_playbook.steps[]` with generic truisms like "1. 熟悉界面", "2. 调整大小和强度", "3. 开始操作", "4. 去 YouTube 看教程", "5. 加入社区交流", or "定期保存文件". If a topic is purely conceptual or comparative and has no concrete menu/parameter sequence, set `"steps": []` and keep only `"pitfalls"` (or omit `step_playbook` entirely and let `quick_verdict` + `comparison_matrix` carry the facts). `AnchorSeek`'s renderer natively supports pitfalls-only cards without empty step boxes.
- **Canonical `MatrixRow.cells` Mapping**: Always key `row.cells` by the exact strings listed in `cols`. For URL columns named `"官网"`, `"官方出处"`, or `"URL"`, put the full `https://...` URL in both `row.url` and `row.cells[col].val` so `AnchorSeek` renders a compact clickable domain link and exports clean GFM Markdown (`[domain](url)`).
- **Pitfall Severity Levels**: Use only `"FATAL"` (red `必避大坑` for data loss, mesh/project corruption, questline lockouts, or compliance traps), `"DESYNC"` (amber `常见翻车` for hidden prerequisite toggles, counter-intuitive UI widgets, or version mismatches), and `"TIP"` (slate `实用贴士` for workflow accelerators).
- **Branch Parent Linkage**: When adding a `BRANCH` node (`role: "BRANCH"`), `parent_node_id` must match the exact `node_id` string of its parent `CHAPTER` in the same `nodes` array, and `sort_order` should sit right after the parent (for example parent `10`, branches `11`, `12`, next chapter `20`).
