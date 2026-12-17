// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package com.anchorseek.app.data

import org.json.JSONArray
import org.json.JSONObject

// IntentGuard enforces 1:1 parity with Go's pkg/store/intent_guard.go:
// 1. Canonicalizes Personal Health / Clinical queries to "个人健康"
// 2. Rejects cross-domain LLM cluster_id hallucinations (e.g. preventing health queries from landing in painting/hobby/side-hustle clusters)
// 3. Prevents generic comparison-table headers ("权威循证来源对比") from polluting sidebar chapter titles
// 4. Tokenizes CJK 2/3-grams while filtering generic stop-words ("个人", "对比", "权威")
object IntentGuard {
    private val reExplicitPrefixColon = Regex("""^(?:此为|这是|属于|归入|分类为)\s*([^:：]{2,14}?)(?:意图|分类|领域|类目|方向)?\s*[:：]\s*(.+)$""")
    private val reExplicitBracket = Regex("""^(?:【([^】]{2,14})】|\[([^\]]{2,14})\])\s*(.+)$""")
    private val reCreateVerbCmd = Regex("""^(?:新建|创建|添加|新增|建立)\s*(?:意图簇|意图分类|意图|分类|课题|目录|文件夹)\s*[:：]?\s*(.+)$""")
    private val reDirectIntentCmd = Regex("""^意图\s*[:：]?\s*([^?？!！。，,；;]{2,24})$""")
    private val rePureThisIsIntent = Regex("""^(?:此为|这是|属于|归入|分类为)\s*([^:：?？!！。，,]{2,16}?)\s*(?:意图簇|意图分类|意图|分类)\s*[:：]?$""")
    private val rePureBracketOnly = Regex("""^(?:【([^】?？!！]{2,16})】|\[([^\]?？!！]{2,16})\])$""")
    private val reTrailingIntent = Regex("""^([^:：?？!！。，,\s]{2,12}?)意图$""")

    private val nonFolderIntentStems = setOf(
        "搜索", "用户", "查询", "购买", "商业", "真实", "恶意", "主观",
        "犯罪", "战略", "写作", "设计", "作者", "出题", "对话"
    )

    private val queryQuestionOrTechCues = listOf(
        "如何", "怎么", "什么", "哪些", "哪个", "为什么", "多少", "哪里",
        "对比", "推荐", "教程", "攻略", "步骤", "价格", "费用", "区别", "怎么办", "好不好",
        "识别", "理解", "分类器", "检测", "分析", "预测", "路由", "模型", "算法", "论文", "数据集"
    )

    private val trashDomainNames = setOf(
        "日常检索", "杂项", "生活", "其他", "未分类", "未分类探索", "默认", "综合", "通用"
    )

    private val healthDomainAliases = setOf(
        "个人健康", "医疗健康", "医学健康", "健康医疗", "健康与医疗", "医疗与健康",
        "疾病与健康", "症状与健康", "寻医问药", "个人健康管理", "健康管理", "健康咨询",
        "临床医学", "循证医学", "症状自查", "日常健康"
    )

    private val strongHealthKeywords = listOf(
        "个人健康", "喉咙", "咽喉", "咽异感", "异物感", "梅核气", "癔球症",
        "吞咽困难", "吞咽痛", "咽痛", "咽炎", "扁桃体", "耳鼻喉", "消化内科",
        "胃镜", "鼻咽镜", "喉镜", "红旗征", "胃食管反流", "反流", "烧心",
        "发烧", "发热", "咳嗽", "咳痰", "胸闷", "气短", "心悸", "头晕", "头痛",
        "腹痛", "腹泻", "便秘", "皮疹", "过敏", "失眠", "体检", "血压", "血糖",
        "血脂", "尿酸", "甲状腺", "结节", "半月板", "慢性病", "首诊科室", "就医",
        "诊疗手册", "默沙东", "丁香医生", "globus pharyngeus", "dysphagia", "mayo clinic", "msdmanuals"
    )

    val genericStopTokens = setOf(
        "个人", "问题", "对比", "横向", "权威", "来源", "信源", "循证", "官方", "方案",
        "指南", "流程", "步骤", "管理", "共识", "如何", "怎么", "为什么", "什么", "哪些",
        "明显", "减少", "减轻", "或者", "时候", "意图", "检索", "核心", "定论", "分析",
        "使用", "方法", "技法", "技巧", "推荐", "最新", "区别", "哪个", "以及", "可以",
        "吃饭", "健康", "作品", "主流", "品牌", "专用", "基础", "关键", "口径", "实证"
    )

    private const val cjkFuncChars = "的了和与在是对或及把被让给向从到为以于而但又也都很更最不无没吃有看用做去来上下左右中大小多少"

    fun canonicalizeUserCreatedDomain(rawDomain: String): String {
        var d = rawDomain.trim()
        for (suf in listOf("意图簇", "意图分类", "意图", "分类")) {
            if (d.length > suf.length + 1 && d.endsWith(suf)) {
                d = d.removeSuffix(suf).trim()
            }
        }
        if (d in healthDomainAliases) return "个人健康"
        return d
    }

    private fun splitUserDomainAndTopic(rawBody: String): Pair<String, String> {
        val s = rawBody.trim().trim('"', '\'', '“', '”', '‘', '’')
        for (sep in listOf("/", "·", ">", "|")) {
            val idx = s.indexOf(sep)
            if (idx > 0) {
                val left = canonicalizeUserCreatedDomain(s.substring(0, idx))
                val right = s.substring(idx + sep.length).trim()
                if (left.isNotEmpty()) {
                    return left to right.ifEmpty { left }
                }
            }
        }
        val dom = canonicalizeUserCreatedDomain(s)
        return dom to dom
    }

    private fun stripCategoryLabelEcho(s: String): String {
        var out = s.trim()
        var changed = true
        val suffixes = listOf("意图簇", "意图分类", "意图", "分类", "问题", "领域", "类目", "方向", "专题", "条目", "目录")
        while (changed) {
            changed = false
            for (suf in suffixes) {
                if (out.endsWith(suf)) {
                    out = out.removeSuffix(suf).trim()
                    changed = true
                }
            }
        }
        return out
    }

    fun parseDirectCreateIntentCommand(rawQuery: String): Pair<String, String>? {
        val q = rawQuery.trim().trim('"', '\'', '“', '”', '‘', '’')
        if (q.isEmpty() || q.contains('?') || q.contains('？')) return null

        reCreateVerbCmd.find(q)?.let { m ->
            val (dom, title) = splitUserDomainAndTopic(m.groupValues[1])
            if (dom.length in 2..20) return dom to title
        }

        reDirectIntentCmd.find(q)?.let { m ->
            val body = m.groupValues[1].trim()
            val bodyLower = body.lowercase()
            if (queryQuestionOrTechCues.none { bodyLower.contains(it) }) {
                val (dom, title) = splitUserDomainAndTopic(body)
                if (dom.length in 2..18) return dom to title
            }
        }

        rePureThisIsIntent.find(q)?.let { m ->
            val dom = canonicalizeUserCreatedDomain(m.groupValues[1])
            if (dom.length in 2..18) return dom to dom
        }

        rePureBracketOnly.find(q)?.let { m ->
            val rawDom = m.groupValues[1].ifBlank { m.groupValues[2] }.trim()
            val dom = canonicalizeUserCreatedDomain(rawDom)
            if (dom.length in 2..18) return dom to dom
        }

        reTrailingIntent.find(q)?.let { m ->
            val stem = m.groupValues[1].trim()
            val stemLower = stem.lowercase()
            if (stem !in nonFolderIntentStems && queryQuestionOrTechCues.none { stemLower.contains(it) }) {
                val dom = canonicalizeUserCreatedDomain(stem)
                if (dom.length in 2..12) return dom to dom
            }
        }

        reExplicitPrefixColon.find(q)?.let { m ->
            val dom = canonicalizeUserCreatedDomain(m.groupValues[1])
            val rest = m.groupValues[2].trim()
            val strippedRest = stripCategoryLabelEcho(rest)
            val strippedDom = stripCategoryLabelEcho(dom)
            if (dom.isNotEmpty() && (
                    strippedRest.isEmpty() ||
                    strippedRest.equals(dom, ignoreCase = true) ||
                    strippedRest.equals(strippedDom, ignoreCase = true) ||
                    canonicalizeUserCreatedDomain(strippedRest).equals(dom, ignoreCase = true)
                )
            ) {
                return dom to dom
            }
        }
        return null
    }

    fun parseExplicitIntentPrefix(rawQuery: String): Pair<String, String> {
        val q = rawQuery.trim()
        reExplicitPrefixColon.find(q)?.let { m ->
            val dom = m.groupValues[1].trim()
            val rest = m.groupValues[2].trim()
            if (dom.isNotEmpty() && rest.isNotEmpty()) {
                return canonicalizeDomainGroup(dom, rest, "") to rest
            }
        }
        reExplicitBracket.find(q)?.let { m ->
            val dom = m.groupValues[1].ifBlank { m.groupValues[2] }.trim()
            val rest = m.groupValues[3].trim()
            if (dom.isNotEmpty() && rest.isNotEmpty()) {
                return canonicalizeDomainGroup(dom, rest, "") to rest
            }
        }
        return "" to q
    }

    fun hasStrongHealthIntent(rawQuery: String, summary: String): Boolean {
        val lq = rawQuery.lowercase()
        if (strongHealthKeywords.any { lq.contains(it) }) return true

        val mildCues = listOf("喉", "咽", "痛", "疼", "痒", "肿", "咳", "胃", "肠", "肝", "肾", "肺", "心", "血", "病", "症", "医", "药", "健康", "诊")
        if (summary.isNotBlank() && mildCues.any { lq.contains(it) }) {
            val ls = summary.lowercase()
            var hits = 0
            for (kw in strongHealthKeywords) {
                if (ls.contains(kw)) {
                    hits++
                    if (hits >= 2) return true
                }
            }
        }
        return false
    }

    fun canonicalizeDomainGroup(rawDomain: String, rawQuery: String, summary: String): String {
        val d = rawDomain.trim().removeSuffix("意图").trim()
        if (d in healthDomainAliases) return "个人健康"
        if (hasStrongHealthIntent(rawQuery, summary)) return "个人健康"
        if (d.isEmpty() || d in trashDomainNames) return "通用实证检索"
        return d
    }

    private fun stripGenericDomainAffixes(d: String): String {
        var s = d.trim().lowercase()
        for (aff in listOf("个人", "日常", "常见", "通用", "相关", "问题", "领域", "专题", "指南", "攻略")) {
            s = s.replace(aff, "")
        }
        return s.trim()
    }

    fun domainsAreCompatible(candDomain: String, targetDomain: String): Boolean {
        val c1 = canonicalizeDomainGroup(candDomain, "", "")
        val c2 = canonicalizeDomainGroup(targetDomain, "", "")
        if (c1.equals(c2, ignoreCase = true)) return true
        val s1 = stripGenericDomainAffixes(c1)
        val s2 = stripGenericDomainAffixes(c2)
        if (s1.isEmpty() || s2.isEmpty()) return false
        if (s1 == s2) return true
        if (s1.length >= 2 && s2.length >= 2 && (s1.contains(s2) || s2.contains(s1))) return true
        return false
    }

    private fun isCjk(ch: Char): Boolean {
        val ub = Character.UnicodeBlock.of(ch)
        return ub === Character.UnicodeBlock.CJK_UNIFIED_IDEOGRAPHS ||
            ub === Character.UnicodeBlock.CJK_UNIFIED_IDEOGRAPHS_EXTENSION_A ||
            ub === Character.UnicodeBlock.CJK_UNIFIED_IDEOGRAPHS_EXTENSION_B
    }

    fun extractMeaningfulSearchTokens(text: String): List<String> {
        val cleanText = parseExplicitIntentPrefix(text).second.lowercase()
        val seen = linkedSetOf<String>()

        fun addTok(t: String) {
            val ct = t.trim()
            if (ct.isNotEmpty() && ct !in genericStopTokens) seen.add(ct)
        }

        val asciiSb = StringBuilder()
        fun flushAscii() {
            if (asciiSb.length >= 3) {
                val w = asciiSb.toString()
                if (w !in setOf("the", "and", "for", "with", "http", "https", "www", "com", "org")) {
                    addTok(w)
                }
            }
            asciiSb.clear()
        }

        val cjkRun = StringBuilder()
        fun emitSeg(s: String) {
            val n = s.length
            if (n in 2..4) addTok(s)
            if (n >= 3) {
                for (i in 0..n - 2) addTok(s.substring(i, i + 2))
            }
            if (n >= 4) {
                for (i in 0..n - 3) addTok(s.substring(i, i + 3))
            }
        }
        fun flushCjk() {
            if (cjkRun.length >= 2) {
                val seg = StringBuilder()
                for (ch in cjkRun) {
                    if (cjkFuncChars.indexOf(ch) >= 0) {
                        if (seg.length >= 2) emitSeg(seg.toString())
                        seg.clear()
                    } else {
                        seg.append(ch)
                    }
                }
                if (seg.length >= 2) emitSeg(seg.toString())
            }
            cjkRun.clear()
        }

        for (ch in cleanText) {
            when {
                ch in 'a'..'z' || ch in '0'..'9' -> {
                    flushCjk()
                    asciiSb.append(ch)
                }
                isCjk(ch) -> {
                    flushAscii()
                    cjkRun.append(ch)
                }
                else -> {
                    flushAscii()
                    flushCjk()
                }
            }
        }
        flushAscii()
        flushCjk()
        return seen.toList()
    }

    fun isCompatibleClusterAttachment(
        candDomain: String,
        candTitle: String,
        candCorpusBlob: String,
        targetDomain: String,
        targetClusterTitle: String,
        rawQuery: String
    ): Boolean {
        if (!domainsAreCompatible(candDomain, targetDomain)) return false
        val t1 = candTitle.trim().lowercase()
        val t2 = targetClusterTitle.trim().lowercase()
        if (t1.isNotEmpty() && t2.isNotEmpty() && (t1 == t2 || t1.contains(t2) || t2.contains(t1))) {
            return true
        }
        val domLower = "$candDomain $targetDomain".lowercase()
        val blobLower = candCorpusBlob.lowercase()
        for (tok in extractMeaningfulSearchTokens("$rawQuery $targetClusterTitle")) {
            if (domLower.contains(tok)) continue
            if (blobLower.contains(tok)) return true
        }
        return false
    }

    fun isGenericMetaTableTitle(title: String): Boolean {
        val t = title.trim()
        if (t.isEmpty()) return true
        val genericPrefixes = listOf(
            "权威循证来源", "权威信源", "循证来源对比", "信源对比", "来源对比",
            "主流方案横向对比", "方案与费用横向对比", "方案横向对比", "横向对比", "核心定论",
            "方案与参数横向对比", "主线步骤"
        )
        return genericPrefixes.any { t == it || t.startsWith(it) }
    }

    fun chooseCleanChapterTitle(
        rawQuery: String,
        deltaChapterTitle: String,
        visualBlocks: JSONArray,
        role: String
    ): String {
        val cleanQ = parseExplicitIntentPrefix(rawQuery).second.ifBlank { rawQuery.trim() }
        if (role == "BRANCH") {
            if (cleanQ.startsWith("排障")) return cleanQ.take(30)
            if (deltaChapterTitle.isNotBlank() && !isGenericMetaTableTitle(deltaChapterTitle)) {
                val ct = deltaChapterTitle.trim()
                return (if (ct.startsWith("排障")) ct else "排障：$ct").take(30)
            }
            return "排障：${cleanQ.take(26)}"
        }
        if (deltaChapterTitle.isNotBlank() && !isGenericMetaTableTitle(deltaChapterTitle)) {
            return deltaChapterTitle.trim().take(30)
        }
        for (i in 0 until visualBlocks.length()) {
            val b = visualBlocks.optJSONObject(i) ?: continue
            if (b.optString("block") == "step_playbook") {
                val bt = b.optString("title").trim()
                if (bt.isNotEmpty() && !isGenericMetaTableTitle(bt)) return bt.take(30)
            }
        }
        return cleanQ.take(30)
    }
}
