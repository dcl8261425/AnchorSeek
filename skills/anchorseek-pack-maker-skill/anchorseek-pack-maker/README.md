# anchorseek-pack-maker (Official Agent Skill for AnchorSeek)

Turn any AI coding or research assistant (Gemini, Claude Code, Cursor, Windsurf, Codex) into a zero-fluff **`AnchorPack/1.0` (`.anchor.json`)** knowledge distiller for [**AnchorSeek**](https://github.com/dcl8261425/AnchorSeek).

Instead of losing hard-won technical research inside endless chat scrollbars—or burning expensive per-call Pro API tokens—use your existing AI subscription to penetrate primary English/multilingual developer forums, validate the output against `AnchorPack/1.0`, and import the resulting `.anchor.json` directly into your local `AnchorSeek` SQLite engine (`< 2ms` `Ctrl+K` local search + encrypted LAN sync to Android).

## Directory Contents

- `SKILL.md`: Portable Agent Skill specification enforcing primary-source verification, exact `AnchorPack/1.0` block schemas (`quick_verdict`, `comparison_matrix`, `step_playbook`, `sources`), and strict anti-filler rules (zero `"1. 熟悉界面 / 4. 去 YouTube 看教程"` slot-filling padding).
- `scripts/validate_anchor_pack.py`: Zero-dependency Python 3 schema & anti-fluff validator + `AnchorHub/1.0` SHA-256 `index.json` entry generator.
- `examples/nomad-sculpt-brushes-and-crease.anchor.json`: Reference 2-chapter knowledge pack verified against official `forum.nomadsculpt.com` developer threads.

## Installation

### 1. Gemini / Web Skills Manager
Upload `SKILL.md` (or this entire folder/ZIP) in your Skills Manager.

### 2. Claude Code / Codex / Agent Skills CLI
Copy the `anchorseek-pack-maker/` folder into your project or global skills directory:

```bash
mkdir -p ~/.claude/skills
cp -R anchorseek-pack-maker ~/.claude/skills/
```

Or inside your `AnchorSeek` repository (`skills/anchorseek-pack-maker`), install via `npx skills`:

```bash
npx skills add dcl8261425/AnchorSeek --skill anchorseek-pack-maker
```

## Quick Usage

Ask your AI assistant:

> 帮我深搜一下 Nomad Sculpt 的 Voxel Remesh、DynTopo 和 Multiresolution 三种拓扑什么时候该切哪个、怎么防破面，打个 `.anchor.json` 包给我导入 AnchorSeek 知识库。

Validate any generated pack locally and emit its `AnchorHub/1.0` subscription snippet:

```bash
python3 anchorseek-pack-maker/scripts/validate_anchor_pack.py \
  anchorseek-pack-maker/examples/nomad-sculpt-brushes-and-crease.anchor.json \
  --emit-hub-entry
```

Then drag or select the `.anchor.json` file inside **AnchorSeek -> 导入** on Windows, macOS, Linux, or Android.

## License

Apache-2.0
