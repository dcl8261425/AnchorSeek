#!/usr/bin/env python3
# Copyright 2026 AnchorSeek Contributors
# SPDX-License-Identifier: Apache-2.0
"""
Zero-dependency static `AnchorHub/1.0` index generator.

Drop exported `.anchor.json` files into `packs/`, edit `hub.meta.json`, and run:
    python3 scripts/build_index.py

Outputs `index.json` with relative `./packs/<file>.anchor.json` URLs (compatible with
GitHub Raw, GitHub Pages, jsDelivr, Cloudflare Pages, and mainland China CDN mirrors)
plus strict SHA-256 checksums and privacy leak guards.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import sys
import time
from pathlib import Path


def extract_pack_summary(nodes: list[dict]) -> str:
    for nd in nodes:
        for blk in nd.get("blocks") or []:
            if blk.get("block") == "quick_verdict" and str(blk.get("summary") or "").strip():
                s = " ".join(str(blk["summary"]).split())
                return s[:160] + ("…" if len(s) > 160 else "")
    titles = [str(nd.get("chapter_title") or "").strip() for nd in nodes if str(nd.get("chapter_title") or "").strip()]
    joined = " / ".join(titles[:3])
    return joined[:160]


def extract_pack_tags(pack: dict, nodes: list[dict]) -> list[str]:
    seen: set[str] = set()
    tags: list[str] = []

    def add(raw: str) -> None:
        t = str(raw or "").strip()
        if not t or len(t) > 28:
            return
        low = t.lower()
        if low not in seen:
            seen.add(low)
            tags.append(t)

    add(pack.get("domain_group", ""))
    for nd in nodes:
        for blk in nd.get("blocks") or []:
            if blk.get("block") == "comparison_matrix":
                for row in blk.get("rows") or []:
                    ent = str(row.get("entity") or "").split("(")[0].split("（")[0].strip()
                    add(ent)
                    if len(tags) >= 5:
                        return tags
    return tags[:5]


def verify_and_index_pack(pack_path: Path, packs_rel_prefix: str) -> dict:
    raw_bytes = pack_path.read_bytes()
    if len(raw_bytes) > 8 * 1024 * 1024:
        raise ValueError(f"{pack_path.name} exceeds 8 MiB AnchorHub/1.0 safety limit")

    data = json.loads(raw_bytes.decode("utf-8-sig"))
    schema = data.get("schema", "")
    if schema == "AnchorBackup/1.0" or data.get("scope") == "PRIVATE_DO_NOT_SHARE":
        raise ValueError(
            f"PRIVACY BLOCK: {pack_path.name} is a PRIVATE_DO_NOT_SHARE personal backup! "
            "Only export sanitized .anchor.json packs into packs/."
        )
    if schema and schema != "AnchorPack/1.0":
        raise ValueError(f"{pack_path.name} has unsupported schema: {schema!r}")

    nodes = data.get("nodes") or []
    if not nodes:
        raise ValueError(f"{pack_path.name} has zero nodes")

    # Verify zero memory_delta leaks inside blocks
    for nd in nodes:
        for blk in nd.get("blocks") or []:
            if blk.get("block") == "memory_delta":
                raise ValueError(f"PRIVACY BLOCK: {pack_path.name} contains raw memory_delta block")

    sha256_hex = hashlib.sha256(raw_bytes).hexdigest()
    pack_id = str(data.get("pack_id") or "").strip() or f"pack_{sha256_hex[:20]}"
    exported_ms = int(data.get("exported_at_ms") or int(pack_path.stat().st_mtime * 1000))

    return {
        "pack_id": pack_id,
        "domain_group": str(data.get("domain_group") or "社区精选").strip(),
        "cluster_title": str(data.get("cluster_title") or pack_path.stem).strip(),
        "summary": extract_pack_summary(nodes),
        "tags": extract_pack_tags(data, nodes),
        "verified_models": [str(m).strip() for m in (data.get("verified_models") or []) if str(m).strip()],
        "node_count": len(nodes),
        "updated_at_ms": exported_ms,
        "pack_url": f"{packs_rel_prefix}/{pack_path.name}",
        "sha256": sha256_hex,
    }


def main() -> int:
    parser = argparse.ArgumentParser(description="Build AnchorHub/1.0 static index.json")
    default_root = Path(__file__).resolve().parent.parent
    parser.add_argument("--root", type=Path, default=default_root, help="Hub repository root directory")
    args = parser.parse_args()

    root: Path = args.root.resolve()
    meta_file = root / "hub.meta.json"
    packs_dir = root / "packs"
    out_file = root / "index.json"

    if not meta_file.is_file():
        print(f"Error: missing {meta_file}", file=sys.stderr)
        return 1
    packs_dir.mkdir(parents=True, exist_ok=True)

    meta = json.loads(meta_file.read_text(encoding="utf-8"))
    pack_files = sorted(packs_dir.glob("*.anchor.json"))

    entries = [verify_and_index_pack(pf, "./packs") for pf in pack_files]
    entries.sort(key=lambda item: (item["updated_at_ms"], item["cluster_title"]), reverse=True)

    latest_pack_ms = max((e["updated_at_ms"] for e in entries), default=int(time.time() * 1000))
    hub_index = {
        "schema": "AnchorHub/1.0",
        "hub_id": str(meta.get("hub_id") or "custom-anchor-hub").strip(),
        "hub_title": str(meta.get("hub_title") or "Custom AnchorSeek Hub").strip(),
        "maintainer": str(meta.get("maintainer") or "").strip(),
        "description": str(meta.get("description") or "").strip(),
        "home_url": str(meta.get("home_url") or "").strip(),
        "updated_at_ms": max(int(time.time() * 1000), latest_pack_ms),
        "packs": entries,
    }

    out_file.write_text(json.dumps(hub_index, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(f"[AnchorHub/1.0] Built {out_file} ({len(entries)} verified packs).")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
