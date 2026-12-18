#!/usr/bin/env python3
# Copyright 2026 AnchorSeek Contributors | SPDX-License-Identifier: Apache-2.0
"""Zero-dependency validator and AnchorHub/1.0 manifest helper for AnchorPack/1.0 (.anchor.json)."""

import argparse
import hashlib
import json
import os
import re
import sys

ALLOWED_BLOCKS = {
    "anchor_banner",
    "quick_verdict",
    "comparison_matrix",
    "step_playbook",
    "sources",
}
ALLOWED_ROLES = {"CHAPTER", "BRANCH"}
ALLOWED_PITFALL_LEVELS = {"FATAL", "DESYNC", "TIP"}
FLUFF_STEP_PATTERNS = [
    re.compile(r"^(熟悉界面|了解界面|认识界面)$"),
    re.compile(r"(观看教程视频|去\s*youtube\s*学习|YouTube\s*等平台上可能存在)", re.IGNORECASE),
    re.compile(r"^(社区交流|加入社区|不了解社区资源)$"),
    re.compile(r"^(定期保存项目|未定期保存项目)$"),
]


def fail(errors, msg):
    errors.append(msg)


def validate_pack(path: str) -> tuple[dict, list[str], list[str]]:
    errors: list[str] = []
    warnings: list[str] = []

    with open(path, "r", encoding="utf-8") as f:
        raw = f.read()

    try:
        pack = json.loads(raw)
    except json.JSONDecodeError as exc:
        return {}, [f"Invalid JSON syntax: {exc}"], []

    if pack.get("schema") != "AnchorPack/1.0":
        fail(errors, f"schema must be 'AnchorPack/1.0', got {pack.get('schema')!r}")

    pack_id = str(pack.get("pack_id") or "").strip()
    if not pack_id or len(pack_id) < 8:
        fail(errors, "pack_id must be a non-empty deterministic identifier (>= 8 chars)")

    if not str(pack.get("domain_group") or "").strip():
        fail(errors, "domain_group is required")
    if not str(pack.get("cluster_title") or "").strip():
        fail(errors, "cluster_title is required")

    nodes = pack.get("nodes")
    if not isinstance(nodes, list) or len(nodes) == 0:
        fail(errors, "nodes must be a non-empty array")
        return pack, errors, warnings

    node_ids = set()
    chapter_ids = set()
    for idx, nd in enumerate(nodes, 1):
        nid = str(nd.get("node_id") or "").strip()
        if not nid:
            fail(errors, f"nodes[{idx}] missing node_id")
        elif nid in node_ids:
            fail(errors, f"duplicate node_id: {nid}")
        else:
            node_ids.add(nid)

        role = str(nd.get("role") or "CHAPTER").strip()
        if role not in ALLOWED_ROLES:
            fail(errors, f"nodes[{idx}] invalid role {role!r} (expected CHAPTER or BRANCH)")
        if role == "CHAPTER":
            chapter_ids.add(nid)

    for idx, nd in enumerate(nodes, 1):
        role = str(nd.get("role") or "CHAPTER").strip()
        parent_id = nd.get("parent_node_id")
        if role == "BRANCH":
            if not parent_id or parent_id not in chapter_ids:
                fail(errors, f"BRANCH nodes[{idx}] parent_node_id {parent_id!r} must reference an existing CHAPTER node_id")
        if not str(nd.get("chapter_title") or "").strip():
            fail(errors, f"nodes[{idx}] missing chapter_title")

        blocks = nd.get("blocks")
        if not isinstance(blocks, list) or len(blocks) == 0:
            fail(errors, f"nodes[{idx}] blocks must be a non-empty array")
            continue

        has_core = False
        source_ids = set()
        for b in blocks:
            if b.get("block") == "sources":
                for it in b.get("items") or []:
                    sid = str(it.get("id") or "").strip()
                    url = str(it.get("url") or "").strip()
                    if sid:
                        source_ids.add(sid)
                    if not (url.startswith("https://") or url.startswith("http://")):
                        fail(errors, f"nodes[{idx}] source {sid!r} has non-HTTP(S) url: {url!r}")

        for b_idx, blk in enumerate(blocks, 1):
            btype = blk.get("block")
            if btype == "memory_delta":
                fail(errors, f"nodes[{idx}].blocks[{b_idx}] contains internal 'memory_delta'; strip it from shareable .anchor.json")
                continue
            if btype not in ALLOWED_BLOCKS:
                fail(errors, f"nodes[{idx}].blocks[{b_idx}] unknown block type: {btype!r}")
                continue

            if btype in {"quick_verdict", "comparison_matrix", "step_playbook"}:
                has_core = True

            if btype == "quick_verdict":
                if not str(blk.get("summary") or "").strip():
                    fail(errors, f"nodes[{idx}] quick_verdict missing summary")

            elif btype == "comparison_matrix":
                cols = blk.get("cols") or []
                rows = blk.get("rows") or []
                if not cols or not rows:
                    fail(errors, f"nodes[{idx}] comparison_matrix requires non-empty cols and rows")
                for r_idx, row in enumerate(rows, 1):
                    cells = row.get("cells") or {}
                    for col in cols:
                        c = cells.get(col)
                        val = c.get("val") if isinstance(c, dict) else c
                        diffs = c.get("diff") if isinstance(c, dict) else None
                        if not str(val or "").strip() and not diffs:
                            warnings.append(f"nodes[{idx}] matrix row {r_idx} missing cell value for column {col!r}")

            elif btype == "step_playbook":
                steps = blk.get("steps") or []
                pitfalls = blk.get("pitfalls") or []
                if not steps and not pitfalls:
                    fail(errors, f"nodes[{idx}] step_playbook must contain at least one step or pitfall")
                for st in steps:
                    text_probe = f"{st.get('name', '')} {st.get('act', '')}".strip()
                    for pat in FLUFF_STEP_PATTERNS:
                        if pat.search(str(st.get("name") or "").strip()) or pat.search(text_probe):
                            fail(errors, f"nodes[{idx}] step {st.get('no')} flagged as generic slot-filling fluff: {st.get('name')!r}")
                for pf in pitfalls:
                    lvl = str(pf.get("level") or "TIP").upper()
                    if lvl not in ALLOWED_PITFALL_LEVELS:
                        fail(errors, f"nodes[{idx}] pitfall has invalid level {lvl!r} (expected FATAL, DESYNC, or TIP)")

        if not has_core:
            fail(errors, f"nodes[{idx}] has no core visual block (quick_verdict, comparison_matrix, or step_playbook)")
        if not source_ids:
            warnings.append(f"nodes[{idx}] has no sources block items")

    return pack, errors, warnings


def build_hub_entry(path: str, pack: dict) -> dict:
    with open(path, "rb") as f:
        digest = hashlib.sha256(f.read()).hexdigest()
    first_summary = ""
    for nd in pack.get("nodes") or []:
        for blk in nd.get("blocks") or []:
            if blk.get("block") == "quick_verdict" and blk.get("summary"):
                first_summary = blk["summary"]
                break
        if first_summary:
            break
    fname = os.path.basename(path)
    return {
        "pack_id": pack.get("pack_id"),
        "domain_group": pack.get("domain_group"),
        "cluster_title": pack.get("cluster_title"),
        "summary": first_summary[:180] + ("…" if len(first_summary) > 180 else ""),
        "tags": [pack.get("domain_group"), pack.get("cluster_title")],
        "verified_models": pack.get("verified_models") or ["Gemini"],
        "node_count": len(pack.get("nodes") or []),
        "updated_at_ms": pack.get("exported_at_ms") or 0,
        "pack_url": f"./packs/{fname}",
        "sha256": digest,
    }


def main() -> None:
    ap = argparse.ArgumentParser(description="Validate an AnchorPack/1.0 (.anchor.json) file.")
    ap.add_argument("file", help="Path to <slug>.anchor.json")
    ap.add_argument("--emit-hub-entry", action="store_true", help="Print AnchorHub/1.0 index.json entry with SHA-256")
    args = ap.parse_args()

    pack, errors, warnings = validate_pack(args.file)
    for w in warnings:
        print(f"WARNING: {w}")
    if errors:
        for e in errors:
            print(f"ERROR:   {e}", file=sys.stderr)
        sys.exit(1)

    print(f"OK: {os.path.basename(args.file)} passed AnchorPack/1.0 validation ({len(pack['nodes'])} chapters/branches).")
    if args.emit_hub_entry:
        print("\nAnchorHub/1.0 HubPackEntry snippet:")
        print(json.dumps(build_hub_entry(args.file, pack), ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
