// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package com.anchorseek.app.data

import android.net.Uri
import android.util.Base64
import org.json.JSONArray
import org.json.JSONObject
import java.security.SecureRandom

object UlidGen {
    private const val ALPHABET = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
    private val rng = SecureRandom()
    private var lastMs = 0L
    private var lastEntr = ByteArray(10)

    @Synchronized
    fun next(nowMs: Long = System.currentTimeMillis()): String {
        val entr = ByteArray(10)
        if (nowMs == lastMs) {
            System.arraycopy(lastEntr, 0, entr, 0, 10)
            for (i in 9 downTo 0) {
                val v = (entr[i].toInt() and 0xFF) + 1
                entr[i] = v.toByte()
                if (v <= 0xFF) break
            }
            lastEntr = entr
        } else {
            rng.nextBytes(entr)
            lastMs = nowMs
            lastEntr = entr.copyOf()
        }

        val out = CharArray(26)
        out[0] = ALPHABET[((nowMs ushr 45) and 0x1F).toInt()]
        out[1] = ALPHABET[((nowMs ushr 40) and 0x1F).toInt()]
        out[2] = ALPHABET[((nowMs ushr 35) and 0x1F).toInt()]
        out[3] = ALPHABET[((nowMs ushr 30) and 0x1F).toInt()]
        out[4] = ALPHABET[((nowMs ushr 25) and 0x1F).toInt()]
        out[5] = ALPHABET[((nowMs ushr 20) and 0x1F).toInt()]
        out[6] = ALPHABET[((nowMs ushr 15) and 0x1F).toInt()]
        out[7] = ALPHABET[((nowMs ushr 10) and 0x1F).toInt()]
        out[8] = ALPHABET[((nowMs ushr 5) and 0x1F).toInt()]
        out[9] = ALPHABET[(nowMs and 0x1F).toInt()]

        var hi = 0L
        for (i in 0..7) hi = (hi shl 8) or (entr[i].toLong() and 0xFFL)
        val lo = ((entr[8].toLong() and 0xFFL) shl 8) or (entr[9].toLong() and 0xFFL)

        out[10] = ALPHABET[((hi ushr 59) and 0x1F).toInt()]
        out[11] = ALPHABET[((hi ushr 54) and 0x1F).toInt()]
        out[12] = ALPHABET[((hi ushr 49) and 0x1F).toInt()]
        out[13] = ALPHABET[((hi ushr 44) and 0x1F).toInt()]
        out[14] = ALPHABET[((hi ushr 39) and 0x1F).toInt()]
        out[15] = ALPHABET[((hi ushr 34) and 0x1F).toInt()]
        out[16] = ALPHABET[((hi ushr 29) and 0x1F).toInt()]
        out[17] = ALPHABET[((hi ushr 24) and 0x1F).toInt()]
        out[18] = ALPHABET[((hi ushr 19) and 0x1F).toInt()]
        out[19] = ALPHABET[((hi ushr 14) and 0x1F).toInt()]
        out[20] = ALPHABET[((hi ushr 9) and 0x1F).toInt()]
        out[21] = ALPHABET[((hi ushr 4) and 0x1F).toInt()]
        out[22] = ALPHABET[(((hi and 0x0FL) shl 1) or ((lo ushr 15) and 0x01L)).toInt()]
        out[23] = ALPHABET[((lo ushr 10) and 0x1F).toInt()]
        out[24] = ALPHABET[((lo ushr 5) and 0x1F).toInt()]
        out[25] = ALPHABET[(lo and 0x1F).toInt()]
        return String(out)
    }
}

object UrlSanitizer {
    private val trackingPrefixes = listOf("utm_", "aff_", "spm_")
    private val trackingExact = setOf(
        "spm", "aff", "affiliate", "ref", "track", "cps",
        "gclid", "fbclid", "msclkid", "yclid", "twclid", "igshid",
        "mc_cid", "mc_eid", "clickid", "from_source", "vd_source", "mkt_tok"
    )

    private fun isTrackingParam(lowerKey: String): Boolean {
        return lowerKey in trackingExact || trackingPrefixes.any { lowerKey.startsWith(it) }
    }

    fun cleanUrl(raw: String?): String {
        val unescaped = raw?.trim()
            ?.replace("&amp;", "&")
            ?.replace("&#38;", "&")
            ?.trim()
            .orEmpty()
        if (unescaped.isEmpty()) return ""
        return try {
            val uri = Uri.parse(unescaped)
            val scheme = uri.scheme?.lowercase().orEmpty()
            if (scheme != "http" && scheme != "https") return ""

            val host = uri.host?.lowercase().orEmpty()
            val path = uri.path?.lowercase().orEmpty()

            // Unwrap Bing /ck/a u=a1<Base64URL> redirect links
            if (host.contains("bing.com") && path.startsWith("/ck/")) {
                val uParam = uri.getQueryParameter("u")?.trim().orEmpty()
                if (uParam.length > 2 && uParam.startsWith("a1", ignoreCase = true)) {
                    val b64 = uParam.substring(2).trimEnd('=')
                    val decoded = runCatching {
                        String(Base64.decode(b64, Base64.URL_SAFE or Base64.NO_PADDING or Base64.NO_WRAP), Charsets.UTF_8).trim()
                    }.getOrNull() ?: runCatching {
                        String(Base64.decode(b64, Base64.NO_PADDING or Base64.NO_WRAP), Charsets.UTF_8).trim()
                    }.getOrNull()
                    if (!decoded.isNullOrEmpty() && (decoded.startsWith("http://") || decoded.startsWith("https://"))) {
                        return cleanUrl(decoded)
                    }
                }
            }

            // Unwrap standard query redirect wrappers
            for (redirKey in listOf("url", "target", "uddg", "u", "dest", "redirect")) {
                val inner = uri.getQueryParameter(redirKey)?.trim().orEmpty()
                if (inner.startsWith("http://") || inner.startsWith("https://")) {
                    return cleanUrl(inner)
                }
            }

            val builder = uri.buildUpon().clearQuery().fragment(null)
            for (name in uri.queryParameterNames) {
                val lower = name.lowercase()
                if (isTrackingParam(lower)) continue
                for (v in uri.getQueryParameters(name)) {
                    builder.appendQueryParameter(name, v)
                }
            }
            builder.build().toString()
        } catch (_: Exception) {
            ""
        }
    }

    fun extractDomain(raw: String?): String {
        return try {
            Uri.parse(raw ?: "").host?.lowercase()?.removePrefix("www.").orEmpty()
        } catch (_: Exception) {
            ""
        }
    }
}

data class ClusterRecord(
    val id: String,
    val domainGroup: String,
    val title: String,
    val entitiesJson: String = "[]",
    val painsJson: String = "[]",
    val origin: String = "local",
    val sourcePackId: String = "",
    val createdAtMs: Long = System.currentTimeMillis(),
    val updatedAtMs: Long = System.currentTimeMillis(),
    val deletedAtMs: Long = 0L
)

data class NodeRecord(
    val id: String,
    val clusterId: String,
    val parentNodeId: String? = null,
    val sortOrder: Int = 10,
    val role: String = "CHAPTER", // CHAPTER | BRANCH
    val rawQuery: String,
    val refinedQuery: String,
    val chapterTitle: String,
    val stepNote: String = "",
    val blocksJson: String = "[]",
    val verifiedModelsJson: String = "[]",
    val checkedStepsJson: String = "[]",
    val origin: String = "local",
    val sourceNodeId: String = "",
    val createdAtMs: Long = System.currentTimeMillis(),
    val updatedAtMs: Long = System.currentTimeMillis(),
    val deletedAtMs: Long = 0L
)

data class DomainGroupView(
    val domainGroup: String,
    val totalNodes: Int,
    val clusters: List<Pair<ClusterRecord, List<NodeRecord>>>
)

data class ProviderConfig(
    val providerId: String,
    val displayName: String,
    val officialUrl: String,
    val modelId: String,
    val apiKey: String = "",
    val hasNativeWeb: Boolean = false,
    val isFreeZero: Boolean = false,
    val enabled: Boolean = false,
    val isAdjudicator: Boolean = false,
    val updatedAtMs: Long = System.currentTimeMillis(),
    val timeoutSec: Int = 180
) {
    fun effectiveTimeoutSec(): Int = if (timeoutSec <= 0) 180 else timeoutSec.coerceIn(30, 600)
}

// BraceDepthScanner: Zero-crash NDJSON extractor + tolerant field-alias normalizer matching Go pkg/protocol/scanner.go
object BraceDepthScanner {
    fun isCoreVisualBlock(blockType: String?): Boolean {
        return blockType == "quick_verdict" || blockType == "comparison_matrix" || blockType == "step_playbook"
    }

    fun hasRenderableVisualContent(blk: JSONObject): Boolean {
        return when (blk.optString("block")) {
            "quick_verdict" -> blk.optString("summary").isNotBlank() || (blk.optJSONArray("facts")?.length() ?: 0) > 0
            "comparison_matrix" -> (blk.optJSONArray("rows")?.length() ?: 0) > 0
            "step_playbook" -> (blk.optJSONArray("steps")?.length() ?: 0) > 0 || (blk.optJSONArray("pitfalls")?.length() ?: 0) > 0
            else -> false
        }
    }

    fun countCoreVisualBlocks(arr: JSONArray): Int {
        var count = 0
        for (i in 0 until arr.length()) {
            val obj = arr.optJSONObject(i) ?: continue
            val norm = normalizeBlockAliases(obj)
            if (isCoreVisualBlock(norm.optString("block")) && hasRenderableVisualContent(norm)) {
                count++
            }
        }
        return count
    }

    private fun firstNonBlank(obj: JSONObject, vararg keys: String): String {
        for (k in keys) {
            val v = obj.opt(k)
            if (v is String && v.isNotBlank() && !v.equals("null", ignoreCase = true)) {
                return v.trim()
            }
        }
        return ""
    }

    private fun firstArray(obj: JSONObject, vararg keys: String): JSONArray? {
        for (k in keys) {
            val arr = obj.optJSONArray(k)
            if (arr != null && arr.length() > 0) return arr
        }
        for (k in keys) {
            val arr = obj.optJSONArray(k)
            if (arr != null) return arr
        }
        return null
    }

    private fun mapCanonicalBlockType(rawType: String): String {
        return when (rawType.trim().lowercase()) {
            "quick_verdict", "verdict", "conclusion", "summary", "quick_summary", "core_verdict" -> "quick_verdict"
            "comparison_matrix", "matrix", "table", "comparison", "compare" -> "comparison_matrix"
            "step_playbook", "playbook", "steps", "procedure", "procedures", "guide", "pitfalls", "troubleshooting" -> "step_playbook"
            "memory_delta", "memory", "delta", "cluster_delta", "archive" -> "memory_delta"
            "anchor_banner", "banner", "anchor" -> "anchor_banner"
            "sources", "source", "references", "citations" -> "sources"
            else -> ""
        }
    }

    private fun inferBlockType(obj: JSONObject): String {
        val explicit = mapCanonicalBlockType(firstNonBlank(obj, "block", "type", "block_type", "card"))
        if (explicit.isNotEmpty()) return explicit
        return when {
            firstArray(obj, "rows", "matrix_rows") != null -> "comparison_matrix"
            firstArray(obj, "steps", "pitfalls", "procedure", "procedures", "warnings") != null -> "step_playbook"
            firstNonBlank(obj, "cluster_title", "domain_group", "cluster_op").isNotEmpty() -> "memory_delta"
            obj.optJSONArray("items")?.optJSONObject(0)?.has("url") == true -> "sources"
            firstNonBlank(obj, "summary", "verdict", "conclusion", "answer", "content", "text").isNotEmpty() -> "quick_verdict"
            else -> ""
        }
    }

    // Normalizes hallucinated LLM field aliases AND rescues legacy saved SQLite cards without data loss.
    fun normalizeBlockAliases(rawObj: JSONObject): JSONObject {
        val obj = JSONObject(rawObj.toString())
        val bType = inferBlockType(obj)
        if (bType.isNotEmpty()) {
            obj.put("block", bType)
        }

        when (bType) {
            "quick_verdict" -> {
                val title = firstNonBlank(obj, "title", "heading", "header").ifEmpty { "核心定论" }
                obj.put("title", title)

                var summary = firstNonBlank(
                    obj, "summary", "verdict", "conclusion", "answer", "content",
                    "text", "result", "desc", "description", "detail", "body", "value"
                )
                val rawFacts = firstArray(obj, "facts", "key_facts", "highlights", "points", "metrics", "items")
                val normFacts = JSONArray()
                if (rawFacts != null) {
                    for (idx in 0 until rawFacts.length()) {
                        val el = rawFacts.opt(idx)
                        when (el) {
                            is JSONObject -> {
                                val fk = firstNonBlank(el, "k", "key", "label", "name", "title", "dim", "dimension", "aspect")
                                val fv = firstNonBlank(el, "v", "val", "value", "content", "text", "desc", "detail", "summary")
                                if (fk.isNotEmpty() || fv.isNotEmpty()) {
                                    normFacts.put(JSONObject().apply {
                                        put("k", fk)
                                        put("v", fv)
                                        el.optJSONArray("sids")?.let { put("sids", it) }
                                    })
                                }
                            }
                            is String -> {
                                val clean = el.trim()
                                if (clean.isNotEmpty()) {
                                    val sepIdx = clean.indexOfFirst { it == '：' || it == ':' }
                                    if (sepIdx in 1..20) {
                                        normFacts.put(JSONObject().apply {
                                            put("k", clean.substring(0, sepIdx).trim())
                                            put("v", clean.substring(sepIdx + 1).trim())
                                        })
                                    } else {
                                        normFacts.put(JSONObject().apply {
                                            put("k", "")
                                            put("v", clean)
                                        })
                                    }
                                }
                            }
                        }
                    }
                }
                if (summary.isEmpty() && normFacts.length() == 0) {
                    val reserved = setOf("block", "type", "block_type", "card", "title", "heading", "header", "facts", "sids", "sid")
                    val extra = mutableListOf<String>()
                    val keys = obj.keys()
                    while (keys.hasNext()) {
                        val k = keys.next()
                        if (k in reserved) continue
                        val v = obj.opt(k)
                        if (v is String && v.isNotBlank()) extra.add(v.trim())
                    }
                    if (extra.isNotEmpty()) summary = extra.joinToString("；")
                }
                obj.put("summary", summary)
                obj.put("facts", normFacts)
            }

            "comparison_matrix" -> {
                obj.put("title", firstNonBlank(obj, "title", "heading", "name").ifEmpty { "方案与参数横向对比" })
                val rawRows = firstArray(obj, "rows", "items", "data", "options") ?: JSONArray()
                val rawCols = firstArray(obj, "cols", "columns", "headers")
                val normRows = JSONArray()
                val discoveredCols = linkedSetOf<String>()
                val reservedRowKeys = setOf("entity", "name", "title", "option", "item", "scheme", "url", "link", "website", "cells", "sids", "sid")

                for (rIdx in 0 until rawRows.length()) {
                    val r = rawRows.optJSONObject(rIdx) ?: continue
                    val entity = firstNonBlank(r, "entity", "name", "title", "option", "item", "scheme", "来源", "方案", "行动名称", "标的")
                    val url = firstNonBlank(r, "url", "link", "website")
                    val cells = JSONObject()
                    val srcCells = r.optJSONObject("cells")
                    if (srcCells != null) {
                        val ck = srcCells.keys()
                        while (ck.hasNext()) {
                            val colName = ck.next()
                            cells.put(colName, srcCells.opt(colName))
                            discoveredCols.add(colName)
                        }
                    } else {
                        val rk = r.keys()
                        while (rk.hasNext()) {
                            val k = rk.next()
                            if (k in reservedRowKeys) continue
                            val v = r.opt(k)
                            if (v != null && v !== JSONObject.NULL) {
                                cells.put(k, v)
                                discoveredCols.add(k)
                            }
                        }
                    }
                    if (entity.isNotEmpty() || cells.length() > 0) {
                        normRows.put(JSONObject().apply {
                            put("entity", entity.ifEmpty { "方案 ${rIdx + 1}" })
                            put("url", url)
                            put("cells", cells)
                        })
                    }
                }
                val normCols = if (rawCols != null && rawCols.length() > 0) {
                    rawCols
                } else {
                    JSONArray().apply {
                        put("方案")
                        discoveredCols.forEach { put(it) }
                    }
                }
                obj.put("cols", normCols)
                obj.put("rows", normRows)
            }

            "step_playbook" -> {
                obj.put("title", firstNonBlank(obj, "title", "heading", "name").ifEmpty { "主线步骤" })

                val rawSteps = firstArray(
                    obj, "steps", "procedure", "procedures", "flow",
                    "stages", "actions", "instructions", "playbook", "items", "list"
                ) ?: JSONArray()
                val normSteps = JSONArray()
                val stepMetaKeys = setOf("no", "step", "index", "order", "id", "sids", "sid", "params", "parameters", "tags", "metrics", "ratio")

                for (idx in 0 until rawSteps.length()) {
                    val el = rawSteps.opt(idx)
                    when (el) {
                        is String -> {
                            val clean = el.trim()
                            if (clean.isNotEmpty()) {
                                normSteps.put(JSONObject().apply {
                                    put("no", normSteps.length() + 1)
                                    put("name", clean.take(28))
                                    put("act", if (clean.length > 28) clean else "")
                                    put("params", JSONArray())
                                })
                            }
                        }
                        is JSONObject -> {
                            val rawNo = el.optInt("no", el.optInt("step", el.optInt("index", el.optInt("order", normSteps.length() + 1))))
                            val no = if (rawNo <= 0) normSteps.length() + 1 else rawNo
                            var name = firstNonBlank(el, "name", "title", "step_name", "step_title", "heading", "header", "label", "stage", "phase", "summary")
                            var act = firstNonBlank(el, "act", "action", "desc", "description", "detail", "details", "content", "text", "body", "instruction", "instructions", "how", "method", "operation", "guide", "note")

                            if (name.isEmpty() && act.isEmpty()) {
                                val extra = mutableListOf<String>()
                                val ks = el.keys()
                                while (ks.hasNext()) {
                                    val k = ks.next()
                                    if (k in stepMetaKeys) continue
                                    val v = el.opt(k)
                                    if (v is String && v.isNotBlank()) extra.add(v.trim())
                                }
                                if (extra.size == 1) {
                                    name = extra[0]
                                } else if (extra.size >= 2) {
                                    name = extra[0]
                                    act = extra.drop(1).joinToString("；")
                                }
                            } else if (name.isEmpty() && act.isNotEmpty()) {
                                if (act.length <= 26) {
                                    name = act
                                    act = ""
                                } else {
                                    name = "步骤 $no"
                                }
                            }
                            if (name == act) act = ""

                            val normParams = JSONArray()
                            val pArr = firstArray(el, "params", "parameters", "tags", "metrics")
                            if (pArr != null) {
                                for (pi in 0 until pArr.length()) {
                                    val pv = pArr.optString(pi).trim()
                                    if (pv.isNotEmpty() && !pv.equals("null", ignoreCase = true)) normParams.put(pv)
                                }
                            } else {
                                val pStr = firstNonBlank(el, "params", "parameters", "ratio", "metrics", "tags")
                                if (pStr.isNotEmpty()) {
                                    pStr.split('；', ';', '、', '|').map { it.trim() }.filter { it.isNotEmpty() }.forEach { normParams.put(it) }
                                }
                            }

                            if (name.isNotEmpty() || act.isNotEmpty()) {
                                normSteps.put(JSONObject().apply {
                                    put("no", no)
                                    put("name", name)
                                    put("act", act)
                                    put("params", normParams)
                                    el.optJSONArray("sids")?.let { put("sids", it) }
                                })
                            }
                        }
                    }
                }

                val rawPitfalls = firstArray(
                    obj, "pitfalls", "warnings", "tips", "cautions",
                    "notes", "faq", "faqs", "errors", "troubles", "avoid"
                ) ?: JSONArray()
                val normPitfalls = JSONArray()
                val pitMetaKeys = setOf("level", "severity", "type", "kind", "tag", "category", "sids", "sid", "id", "no", "index")

                for (pIdx in 0 until rawPitfalls.length()) {
                    val el = rawPitfalls.opt(pIdx)
                    when (el) {
                        is String -> {
                            val clean = el.trim()
                            if (clean.isNotEmpty()) {
                                normPitfalls.put(JSONObject().apply {
                                    put("level", "TIP")
                                    put("q", clean)
                                    put("a", "")
                                })
                            }
                        }
                        is JSONObject -> {
                            val rawLvl = firstNonBlank(el, "level", "severity", "type", "kind", "tag", "category").uppercase()
                            val normLvl = when (rawLvl) {
                                "FATAL", "ERROR", "DANGER", "CRITICAL", "HIGH", "MUST_AVOID", "必避大坑", "致命" -> "FATAL"
                                "DESYNC", "WARN", "WARNING", "CAUTION", "COMMON", "MEDIUM", "常见翻车", "警告" -> "DESYNC"
                                else -> "TIP"
                            }
                            var q = firstNonBlank(
                                el, "q", "question", "title", "name", "label", "heading", "header",
                                "issue", "risk", "warning", "problem", "pitfall", "error", "trap",
                                "point", "topic", "summary", "symptom", "cause"
                            )
                            var a = firstNonBlank(
                                el, "a", "answer", "solution", "fix", "resolve", "resolution",
                                "act", "action", "desc", "description", "detail", "details",
                                "content", "text", "body", "advice", "tip", "note", "reason",
                                "explanation", "guide", "suggestion", "measure", "prevention"
                            )

                            if (q.isEmpty() && a.isEmpty()) {
                                val extra = mutableListOf<String>()
                                val ks = el.keys()
                                while (ks.hasNext()) {
                                    val k = ks.next()
                                    if (k in pitMetaKeys) continue
                                    val v = el.opt(k)
                                    if (v is String && v.isNotBlank() && !v.equals("null", ignoreCase = true)) {
                                        extra.add(v.trim())
                                    }
                                }
                                if (extra.size == 1) {
                                    q = extra[0]
                                } else if (extra.size >= 2) {
                                    q = extra[0]
                                    a = extra.drop(1).joinToString("；")
                                }
                            }
                            if (q == a) a = ""

                            // Strictly drop empty pitfall shells so blank colored cards never render!
                            if (q.isNotEmpty() || a.isNotEmpty()) {
                                normPitfalls.put(JSONObject().apply {
                                    put("level", normLvl)
                                    put("q", q)
                                    put("a", a)
                                    el.optJSONArray("sids")?.let { put("sids", it) }
                                })
                            }
                        }
                    }
                }

                obj.put("steps", normSteps)
                obj.put("pitfalls", normPitfalls)
            }

            "memory_delta" -> {
                val dg = firstNonBlank(obj, "domain_group", "domain", "group", "category", "topic_group")
                val ct = firstNonBlank(obj, "cluster_title", "title", "cluster", "topic", "subject")
                val cht = firstNonBlank(obj, "chapter_title", "node_title")
                if (cht.isNotEmpty()) obj.put("chapter_title", cht)
                val sn = firstNonBlank(obj, "step_note", "note", "summary", "memo")
                if (dg.isNotEmpty()) obj.put("domain_group", dg)
                if (ct.isNotEmpty()) obj.put("cluster_title", ct)
                if (sn.isNotEmpty()) obj.put("step_note", sn)
            }
        }
        return obj
    }

    fun parseBlocks(rawText: String): JSONArray {
        val stripped = stripThink(rawText)
        val out = JSONArray()
        val nonCoreRawSlices = mutableListOf<String>()
        var coreCount = 0
        var i = 0
        val n = stripped.length
        while (i < n) {
            if (stripped[i] != '{') {
                i++
                continue
            }
            val start = i
            var depth = 0
            var inStr = false
            var esc = false
            var end = -1
            for (j in start until n) {
                val ch = stripped[j]
                if (inStr) {
                    if (esc) esc = false
                    else if (ch == '\\') esc = true
                    else if (ch == '"') inStr = false
                    continue
                }
                when (ch) {
                    '"' -> inStr = true
                    '{' -> depth++
                    '}' -> {
                        depth--
                        if (depth == 0) {
                            end = j
                            break
                        }
                    }
                }
            }
            val rawSlice = if (end != -1) stripped.substring(start, end + 1) else stripped.substring(start)
            val candidate = if (end != -1) rawSlice else repairTruncated(rawSlice)
            try {
                val rawObj = JSONObject(candidate.replace(Regex(",\\s*([}\\]])"), "$1"))
                val norm = normalizeBlockAliases(rawObj)
                val bType = norm.optString("block")
                if (bType.isNotEmpty()) {
                    if (isCoreVisualBlock(bType)) {
                        if (hasRenderableVisualContent(norm)) {
                            out.put(norm)
                            coreCount++
                        }
                    } else {
                        out.put(norm)
                        nonCoreRawSlices.add(rawSlice)
                    }
                }
            } catch (_: Exception) {
            }
            if (end == -1) break
            i = end + 1
        }

        if (coreCount == 0) {
            var residual = stripped
            for (slice in nonCoreRawSlices) {
                if (slice.isNotEmpty()) {
                    residual = residual.replaceFirst(slice, "")
                }
            }
            val clean = residual.replace("```json", "").replace("```ndjson", "").replace("```", "").trim()
            if (clean.isNotEmpty() && !clean.startsWith("{")) {
                val merged = JSONArray()
                merged.put(JSONObject().apply {
                    put("block", "quick_verdict")
                    put("title", "检索摘要（模型非结构化降级展示）")
                    put("summary", clean)
                    put("facts", JSONArray())
                })
                for (k in 0 until out.length()) {
                    merged.put(out.getJSONObject(k))
                }
                return merged
            }
        }
        return out
    }

    fun stripThink(s: String): String {
        return s.replace(Regex("(?s)<think>.*?</think>"), "")
            .replace(Regex("(?s)<think>.*$"), "")
            .trim()
    }

    private fun repairTruncated(partial: String): String {
        val stack = ArrayDeque<Char>()
        var inStr = false
        var esc = false
        for (ch in partial) {
            if (inStr) {
                if (esc) esc = false
                else if (ch == '\\') esc = true
                else if (ch == '"') inStr = false
                continue
            }
            when (ch) {
                '"' -> inStr = true
                '{' -> stack.addLast('}')
                '[' -> stack.addLast(']')
                '}', ']' -> if (stack.lastOrNull() == ch) stack.removeLast()
            }
        }
        val sb = StringBuilder(partial.trimEnd(' ', '\n', '\r', '\t', ',', ':'))
        if (inStr) sb.append('"')
        while (stack.isNotEmpty()) sb.append(stack.removeLast())
        return sb.toString()
    }
}

data class TrustedHubRecord(
    val hubId: String,
    val indexUrl: String,
    val hubTitle: String,
    val maintainer: String = "",
    val description: String = "",
    val homeUrl: String = "",
    val cachedIndexJson: String = "{}",
    val lastSyncedMs: Long = System.currentTimeMillis(),
    val addedAtMs: Long = System.currentTimeMillis()
)
