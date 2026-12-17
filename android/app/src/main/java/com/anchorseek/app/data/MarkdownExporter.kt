// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package com.anchorseek.app.data

import org.json.JSONArray
import org.json.JSONObject
import java.net.URI
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

object MarkdownExporter {
    private fun escapeCell(s: String): String {
        val cleaned = s.replace("\r\n", " ").replace("\n", " ").replace("\r", " ")
            .replace("|", "\\|").trim()
        return cleaned.ifEmpty { "-" }
    }

    private fun shortHost(rawUrl: String): String {
        return runCatching {
            val h = URI(rawUrl.trim()).host ?: return rawUrl.trim()
            h.lowercase().removePrefix("www.")
        }.getOrDefault(rawUrl.trim())
    }

    private fun formatTime(ms: Long): String {
        if (ms <= 0L) return ""
        return runCatching {
            SimpleDateFormat("yyyy-MM-dd HH:mm", Locale.getDefault()).format(Date(ms))
        }.getOrDefault("")
    }

    private fun formatMatrixCell(row: JSONObject, colName: String, colIdx: Int): String {
        val cellsObj = row.optJSONObject("cells")
        val cell = cellsObj?.optJSONObject(colName)
        val diffs = cell?.optJSONArray("diff")
        if (diffs != null && diffs.length() > 0) {
            val parts = mutableListOf<String>()
            for (i in 0 until diffs.length()) {
                val d = diffs.optJSONObject(i) ?: continue
                val m = d.optString("m").trim()
                val v = d.optString("v").trim()
                if (m.isNotEmpty() && v.isNotEmpty()) parts.add("$m: $v")
                else if (v.isNotEmpty()) parts.add(v)
            }
            if (parts.isNotEmpty()) {
                return escapeCell("⚡ 分歧：${parts.joinToString(" / ")}")
            }
        }

        if (colName == "官网" || colName == "官网/出处" || colName.equals("url", ignoreCase = true)) {
            val u = row.optString("url").trim().ifEmpty { cell?.optString("val").orEmpty().trim() }
            if (u.startsWith("http://", ignoreCase = true) || u.startsWith("https://", ignoreCase = true)) {
                return escapeCell("[${shortHost(u)}]($u)")
            }
            return escapeCell(u)
        }

        if (colIdx == 0) {
            val v = cell?.optString("val").orEmpty().trim().ifEmpty { row.optString("entity").trim() }
            if (v.isNotEmpty()) return escapeCell(v)
        }

        val v = cell?.optString("val").orEmpty().trim().ifEmpty {
            cellsObj?.optString(colName).orEmpty().trim()
        }
        return escapeCell(v)
    }

    private fun pitfallBadge(level: String): String = when (level.trim().uppercase()) {
        "FATAL" -> "必避大坑"
        "DESYNC" -> "常见翻车"
        else -> "实用贴士"
    }

    fun formatNodeMarkdown(
        domainGroup: String,
        clusterTitle: String,
        node: NodeRecord,
        topLevel: Boolean = true
    ): String {
        val h1 = if (topLevel) "#" else "##"
        val h2 = if (topLevel) "##" else "###"
        val h3 = if (topLevel) "###" else "####"
        val sb = StringBuilder()

        val title = node.chapterTitle.trim().ifEmpty { node.rawQuery.trim() }.ifEmpty { "未命名条目" }
        sb.append("$h1 $title\n\n")

        val meta = mutableListOf<String>()
        if (domainGroup.isNotBlank()) {
            val dg = domainGroup.trim()
            val ct = clusterTitle.trim()
            meta.add(if (ct.isNotEmpty() && !ct.equals(dg, ignoreCase = true)) "分类：$dg · $ct" else "分类：$dg")
        }
        formatTime(node.createdAtMs).takeIf { it.isNotEmpty() }?.let { meta.add("记录时间：$it") }
        node.rawQuery.trim().takeIf { it.isNotEmpty() && it != title }?.let { meta.add("原始检索：$it") }
        if (meta.isNotEmpty()) {
            sb.append("> ${meta.joinToString(" | ")}\n\n")
        }

        val checkedSet = runCatching {
            val arr = JSONArray(node.checkedStepsJson)
            (0 until arr.length()).map { arr.getInt(it) }.toSet()
        }.getOrDefault(emptySet())

        val rawArr = runCatching { JSONArray(node.blocksJson) }.getOrDefault(JSONArray())
        val sources = mutableListOf<JSONObject>()

        for (bi in 0 until rawArr.length()) {
            val rawObj = rawArr.optJSONObject(bi) ?: continue
            val blk = BraceDepthScanner.normalizeBlockAliases(rawObj)
            when (blk.optString("block")) {
                "quick_verdict" -> {
                    val vt = blk.optString("title").trim().ifEmpty { "核心定论" }
                    sb.append("$h2 📌 $vt\n\n")
                    val sum = blk.optString("summary").trim()
                    if (sum.isNotEmpty()) sb.append("$sum\n\n")
                    val facts = blk.optJSONArray("facts")
                    if (facts != null && facts.length() > 0) {
                        for (fi in 0 until facts.length()) {
                            val f = facts.optJSONObject(fi) ?: continue
                            val k = f.optString("k").trim()
                            val v = f.optString("v").trim()
                            if (k.isNotEmpty() && v.isNotEmpty()) sb.append("- **$k**：$v\n")
                            else if (k.isNotEmpty() || v.isNotEmpty()) sb.append("- ${k.ifEmpty { v }}\n")
                        }
                        sb.append("\n")
                    }
                }

                "comparison_matrix" -> {
                    val rows = blk.optJSONArray("rows") ?: continue
                    if (rows.length() == 0) continue
                    val colsArr = blk.optJSONArray("cols")
                    val cols = mutableListOf<String>()
                    if (colsArr != null && colsArr.length() > 0) {
                        for (ci in 0 until colsArr.length()) cols.add(colsArr.optString(ci))
                    } else {
                        cols.add("方案")
                        for (ri in 0 until rows.length()) {
                            val cObj = rows.optJSONObject(ri)?.optJSONObject("cells") ?: continue
                            val keys = cObj.keys()
                            while (keys.hasNext()) {
                                val k = keys.next()
                                if (k !in cols) cols.add(k)
                            }
                        }
                    }
                    val mt = blk.optString("title").trim().ifEmpty { "方案横向对比" }
                    sb.append("$h2 ⊞ $mt\n\n")
                    sb.append("| ${cols.joinToString(" | ") { escapeCell(it) }} |\n")
                    sb.append("| ${cols.joinToString(" | ") { ":---" }} |\n")
                    for (ri in 0 until rows.length()) {
                        val r = rows.optJSONObject(ri) ?: continue
                        val lineCells = cols.mapIndexed { idx, cn -> formatMatrixCell(r, cn, idx) }
                        sb.append("| ${lineCells.joinToString(" | ")} |\n")
                    }
                    sb.append("\n")
                }

                "step_playbook" -> {
                    val steps = blk.optJSONArray("steps") ?: JSONArray()
                    val pfs = blk.optJSONArray("pitfalls") ?: JSONArray()
                    if (steps.length() == 0 && pfs.length() == 0) continue
                    val pt = blk.optString("title").trim().ifEmpty {
                        if (steps.length() > 0) "执行步骤" else "避坑指南与常见问题"
                    }
                    sb.append("$h2 ☰ $pt\n\n")
                    if (steps.length() > 0) {
                        for (si in 0 until steps.length()) {
                            val st = steps.optJSONObject(si) ?: continue
                            val no = st.optInt("no", si + 1)
                            val chk = if (no in checkedSet) "x" else " "
                            val name = st.optString("name").trim()
                            val act = st.optString("act").trim()
                            if (name.isEmpty() && act.isEmpty()) continue
                            val pArr = st.optJSONArray("params")
                            val pTags = mutableListOf<String>()
                            if (pArr != null) {
                                for (pi in 0 until pArr.length()) {
                                    val pv = pArr.optString(pi).trim()
                                    if (pv.isNotEmpty()) pTags.add("`$pv`")
                                }
                            }
                            val pSuffix = if (pTags.isNotEmpty()) " （${pTags.joinToString(" · ")}）" else ""
                            if (name.isNotEmpty()) {
                                sb.append("- [$chk] **$no. $name**${if (act.isNotEmpty()) "：$act" else ""}$pSuffix\n")
                            } else {
                                sb.append("- [$chk] **$no.** $act$pSuffix\n")
                            }
                        }
                        sb.append("\n")
                    }
                    if (pfs.length() > 0) {
                        if (steps.length() > 0) sb.append("$h3 避坑指南与常见问题\n\n")
                        for (pi in 0 until pfs.length()) {
                            val pf = pfs.optJSONObject(pi) ?: continue
                            val q = pf.optString("q").trim()
                            val a = pf.optString("a").trim()
                            if (q.isEmpty() && a.isEmpty()) continue
                            val b = pitfallBadge(pf.optString("level"))
                            if (q.isNotEmpty() && a.isNotEmpty()) sb.append("- **[$b] $q**：$a\n")
                            else sb.append("- **[$b]** $q$a\n")
                        }
                        sb.append("\n")
                    }
                }

                "sources" -> {
                    val items = blk.optJSONArray("items")
                    if (items != null) {
                        for (si in 0 until items.length()) {
                            items.optJSONObject(si)?.let { sources.add(it) }
                        }
                    }
                }
            }
        }

        if (sources.isNotEmpty()) {
            sb.append("$h2 来源参考\n\n")
            sources.forEachIndexed { idx, s ->
                val u = s.optString("url").trim()
                val lbl = s.optString("title").trim()
                    .ifEmpty { s.optString("domain").trim() }
                    .ifEmpty { shortHost(u) }
                    .ifEmpty { "信源 ${idx + 1}" }
                if (u.isNotEmpty()) sb.append("${idx + 1}. [$lbl]($u)\n")
                else sb.append("${idx + 1}. $lbl\n")
            }
            sb.append("\n")
        }

        return sb.toString().trim() + "\n"
    }

    fun formatClusterMarkdown(cluster: ClusterRecord, nodes: List<NodeRecord>): String {
        val sb = StringBuilder()
        val grp = cluster.domainGroup.trim()
        val ct = cluster.title.trim()
        val head = when {
            grp.isNotEmpty() && ct.isNotEmpty() && !grp.equals(ct, ignoreCase = true) -> "$grp · $ct"
            grp.isNotEmpty() -> grp
            ct.isNotEmpty() -> ct
            else -> "AnchorSeek 意图簇归档"
        }

        sb.append("# $head\n\n")
        sb.append("> 导出自 AnchorSeek 本地意图库 | 共 ${nodes.size} 条记录 | 导出时间：${formatTime(System.currentTimeMillis())}\n\n")
        if (nodes.isEmpty()) {
            sb.append("_当前意图分类尚无检索条目。_\n")
            return sb.toString()
        }

        sb.append("## 目录与时间脉络\n\n")
        var chIdx = 0
        nodes.forEach { nd ->
            val isBranch = nd.role == "BRANCH" || !nd.parentNodeId.isNullOrEmpty()
            val ts = formatTime(nd.createdAtMs).let { if (it.isNotEmpty()) "$it · " else "" }
            val nt = nd.chapterTitle.trim().ifEmpty { nd.rawQuery.trim() }
            if (isBranch) {
                sb.append("  - ↳ $ts**$nt**\n")
            } else {
                chIdx++
                sb.append("- **${"%02d".format(chIdx)}** · $ts**$nt**\n")
            }
        }
        sb.append("\n")

        var chNum = 0
        nodes.forEach { nd ->
            val isBranch = nd.role == "BRANCH" || !nd.parentNodeId.isNullOrEmpty()
            val dispTitle = if (isBranch) {
                if (nd.chapterTitle.startsWith("↳")) nd.chapterTitle else "↳ ${nd.chapterTitle}"
            } else {
                chNum++
                "${"%02d".format(chNum)} · ${nd.chapterTitle}"
            }
            sb.append(formatNodeMarkdown(grp, ct, nd.copy(chapterTitle = dispTitle), topLevel = false))
            sb.append("\n")
        }

        return sb.toString().trim() + "\n"
    }
}
