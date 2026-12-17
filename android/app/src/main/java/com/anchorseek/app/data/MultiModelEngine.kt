// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package com.anchorseek.app.data

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject
import java.io.BufferedReader
import java.io.InputStreamReader
import java.net.HttpURLConnection
import java.net.InetAddress
import java.net.URL
import java.net.URLEncoder

class MultiModelEngine(
    private val store: NativeSqliteStore,
    private val vault: AndroidKeystoreVault
) {
    private val greetings = setOf("你好", "您好", "hi", "hello", "hey", "在吗", "在不在", "早", "嗨", "晚上好")

    // Strictly 1:1 parity with Desktop Go pkg/engine/prompts.go!
    private val systemPromptGather = """
你是 AnchorSeek（无广告纯结构化互联网检索引擎）的事实取证节点（非聊天助手、非代码生成器、非公式推导家教）。
取证铁律：
1. 简称与俗称自动对齐：遇到玩家简称、行业黑话或口语别称（如“法环白面具”、“大树守卫”、“独立站抽佣”、“丙烯缓干剂”），检索与核对时必须同时覆盖官方标准全称与英文原名（如“白面具梵雷 / White Mask Varré”、“Acrylic Retarder / Thinner Ratio”），严禁只做死板字面匹配。
2. 官方一手直读铁证最高优先：若输入上下文中包含【官方一手直读铁证】（来自目标域名 /llms.txt 或官网首页的实抓数据），该产品的商业模式（如买断制 vs SaaS 订阅）、费率、配比参数必须严格以一手直读内容为准，严禁张冠李戴套用其他同类产品的价格或模板参数！
3. 去伪存真与严禁无证辟谣（最高红线）：
   - 彻底剔除竞价软文、SEO 内容农场废话与推广返利话术，提取客观价格、配比参数、费率门槛、具体操作步骤、前置要求、致命避坑条件及真实出处 URL。
   - 若检索结果残缺、被站点反爬拦截或未搜到确切记录，必须如实报告“当前检索证据不足，未检出完整可靠词条”，绝对禁止凭空断言“该角色/功能/产品不存在”，绝对禁止编造参数或虚构后台操作菜单。
""".trimIndent()

    // Strictly 1:1 parity with Desktop Go pkg/engine/prompts.go SystemPromptNDJSONRenderer (includes exact JSON keys!)
    private val systemPromptRenderer = """
你是 AnchorSeek（反聊天框·无广告意图簇搜索引擎）的结构化单页排版与意图归档内核。
绝对禁止输出寒暄废话、解释文字或 Markdown 代码块围栏！你必须且只能按行输出顶层 NDJSON（每行一个独立闭合的 JSON 对象），严格遵守零脑补铁律：

【零脑补与按需出块死律】
- 所有事实、报价、配比、步骤、英文原名必须 100% 源自上游已提供的取证证据。若上游报告证据不足，仅在 quick_verdict 中客观提示“当前检索源未覆盖完整词条，建议补充官方全称/网址或增加交叉模型重搜”，严禁反向编造“该事物不存在/系误传”的伪辟谣结论！
- 严禁输出 sources 块！一手信源底栏完全由客户端底层代码按真实抓取与 API 引用元数据自动注入，你只需在 sids 中引用上游提供的信源编号（如 "s1", "s2"），在 comparison_matrix.rows[].url 中也仅允许填写上游真实信源池中已核验的官网 URL（无则留空 ""，严禁凭记忆默写网址）。

仅允许按需输出以下 5 种 block 类型（字段名必须严格一致，严禁自造字段名）：

1. (可选首行) 命中历史锚点或跨月对比时输出:
{"block":"anchor_banner","mode":"ECO或PRO","inherited_cluster_id":"簇ID","inherited_entities":["历史关联实体"],"reason":"关联原因说明","raw_q":"原始词","refined_q":"精炼检索词"}

2. 核心定论卡 (必填，字段必须为 title, summary, facts[{k,v,sids}]):
{"block":"quick_verdict","title":"核心定论","summary":"客观准确的事实总结（严禁浮夸武断措辞与营销话术）","facts":[{"k":"关键维度","v":"客观数值或结论","sids":["s1"]}]}

3. 多方案/平台/介质横向或双列对比矩阵表 (按需：仅当存在 ≥2 个真实可比对象/介质/档位，或命中历史替代方案时输出；无对比对象时严禁硬凑表格):
- 多家结论一致时单元格填 {"val":"客观数据"}，绝不乱贴模型标签；
- 仅当不同模型在事实/报价/配比上出现【A类真冲突】时填 {"diff":[{"m":"模型A","v":"主张A","sid":"s1","quote":"原文依据"},{"m":"模型B","v":"主张B","sid":"s2","quote":"原文依据"}]}；
格式:
{"block":"comparison_matrix","title":"对比表标题","is_anchor_diff":false,"linked_cluster_id":"","link_reason":"","cols":["方案","官网","核心参数","关键门槛"],"rows":[{"entity":"名称","url":"https://已核验官网或空串","cells":{"核心参数":{"val":"..."}}}]}

4. 分步章节攻略与避坑指南卡 (按需：仅当用户询问攻略/做法/调配/配置流程且上游证据含真实可执行步骤时输出；steps 元素必须含 no, name, act, params；pitfalls 元素必须含 level, q, a！):
- pitfalls[].level 必须使用枚举值 "FATAL"（必避大坑）、"DESYNC"（常见翻车）或 "TIP"（实用贴士），且 q（避坑问题标题）与 a（具体原因与解法）严禁留空！
格式:
{"block":"step_playbook","title":"流程标题","steps":[{"no":1,"name":"步骤名","act":"具体操作细节与量化比例","params":["关键参数/比例/温度"],"sids":["s1"]}],"pitfalls":[{"level":"FATAL","q":"常见翻车点标题","a":"具体翻车后果与直接解法","sids":["s1"]}]}

5. 尾行静默记忆增量 (必填，用于本地 SQLite 自动维护两级意图簇树):
- domain_group 必须是准确的一级领域名：身体症状、咽喉不适、疾病鉴别、体检与心理营养类必须统一填 "个人健康"（严禁塞入涂装、收藏、兼职等无关分类！）；其他如 "微缩模型涂装技法"、"美股与港股上市公司财报"、"跨境独立站"、"艾尔登法环"、"家常菜谱"。
- chapter_title 必须是概括本轮具体提问的一句话短标题（10~24字，严禁填“权威循证来源对比”等空泛表头）。
- cluster_title 必须是具体独立主题（如 "丙烯缓干剂与稀释比例"、"白面具支线"、"建站方案与迁站对比"）。
- 归簇死律：只有当历史锚点非空且与本轮问题【领域完全相同 + 具体课题完全一致】时才填其真实 cluster_id；跨领域新问题（如搜完涂装改搜健康症状）或同大类不同独立课题，cluster_id 必须填空字符串 ""！
格式:
{"block":"memory_delta","keywords":["核心词1","核心词2"],"cluster_op":"ATTACH_OR_CREATE","domain_group":"一级域","cluster_id":"匹配的真实历史簇ID或空串","cluster_title":"具体意图簇标题","chapter_title":"本轮具体问题目录短标题","parent_node_id":null,"node_role":"CHAPTER或BRANCH","step_note":"本步一句话摘要","entities":[{"name":"核心实体","memo":"关键参数摘要"}],"pain_points":["关注痛点"]}
""".trimIndent()

    data class GroundedCallResult(
        val providerName: String,
        val text: String,
        val sources: List<JSONObject>
    )

    fun isGreetingOrEmpty(query: String): Boolean {
        val c = query.trim().trim('!', '！', '?', '？', '.', '。', ',', '，', '~', '～').lowercase()
        return c.isEmpty() || c in greetings
    }

    suspend fun executeSearch(
        rawQuery: String,
        mode: String, // ECO | PRO
        activeClusterId: String?,
        focusedNodeId: String?,
        focusedLabel: String?,
        onProgress: ((String) -> Unit)? = null
    ): NodeRecord = withContext(Dispatchers.IO) {
        val allProvs = vault.loadProviders()
        val usable = allProvs.filter { it.enabled && (it.providerId == "ollama" || it.apiKey.isNotBlank()) }
        require(usable.isNotEmpty()) {
            "请先点击右上角 ⚙ 配置并勾选至少 1 个模型 API Key（如永久¥0免费的智谱 GLM-4-Flash 或千问/混元/Gemini）"
        }

        val (forcedDomain, cleanRawQ) = IntentGuard.parseExplicitIntentPrefix(rawQuery)
        val effectiveQ = cleanRawQ.ifBlank { rawQuery }
        val expandedQ = if (effectiveQ in setOf("个人健康问题", "个人健康", "健康问题")) "个人健康管理 核心指标 常见症状红旗征自查与国家基本公共卫生体检指南 WHO 卫健委" else effectiveQ
        val hasBranchFocus = !focusedNodeId.isNullOrBlank() && !focusedLabel.isNullOrBlank()
        val refinedQ = if (hasBranchFocus) "$focusedLabel $expandedQ" else expandedQ
        val anyUseNativeWeb = mode == "PRO" && usable.any { it.hasNativeWeb }

        // 1. Direct Domain + Local Known Entity Official Site Probe (/llms.txt + Homepage)
        val knownUrls = store.lookupKnownEntityUrls(rawQuery)
        val directDocs = probeDirectOfficialDomains(rawQuery, knownUrls)
        val collectedSources = mutableListOf<JSONObject>()
        val localDocs = mutableListOf<Pair<String, String>>()

        for (dd in directDocs) {
            collectedSources.add(dd.first)
            localDocs.add(dd.first.optString("url") to dd.second)
        }

        // 2. ECO Mode local residential-IP clean web fetch
        if (!anyUseNativeWeb) {
            onProgress?.invoke("省钱 ECO：正在直抓公开网页并剥离推广参数...")
            val ecoHits = fetchCleanLocalWebSnippets(refinedQ)
            for (hit in ecoHits) {
                collectedSources.add(hit.first)
                localDocs.add(hit.first.optString("url") to hit.second)
            }
            require(localDocs.isNotEmpty()) {
                "当前网络未能抓取到有效网页证据（可能被站点反爬拦截），已中止盲编；建议补充官网域名或切换「深搜 PRO」重试"
            }
        }

        ensureActive()

        var reindexedSources = deduplicateAndReindexSources(collectedSources)
        val urlToSid = (0 until reindexedSources.length()).associate {
            val obj = reindexedSources.getJSONObject(it)
            obj.optString("url") to obj.optString("id")
        }
        val localWebContext = localDocs.joinToString("\n\n") { (u, txt) ->
            val sid = urlToSid[UrlSanitizer.cleanUrl(u)] ?: "s1"
            "[$sid] ($u):\n$txt"
        }

        var anchorCapsules = store.searchAnchorsFts(IntentGuard.extractMeaningfulSearchTokens(effectiveQ), 6)

        val rawBlocks: JSONArray = if (usable.size == 1 && !anyUseNativeWeb) {
            val p = usable.first()
            onProgress?.invoke("${p.displayName} 正在基于净水网页提纯结构化卡片...")
            val recalled = store.searchAnchorsFts(IntentGuard.extractMeaningfulSearchTokens("$rawQuery $localWebContext"), 6)
            anchorCapsules = mergeCapsules(recalled, anchorCapsules)
            val res = callSingleProvider(
                p = p,
                sys = systemPromptRenderer,
                usr = buildSingleStageUserPrompt(rawQuery, refinedQ, if (hasBranchFocus) focusedLabel else null, localWebContext, reindexedSources, anchorCapsules),
                useNativeWeb = false,
                disableThinking = true,
                onProgress = onProgress
            )
            BraceDepthScanner.parseBlocks(res.text)
        } else if (usable.size == 1 && anyUseNativeWeb) {
            val p = usable.first()
            onProgress?.invoke("深搜 PRO：正在调用 ${p.displayName} 官方联网引擎取证...")
            val step1 = callSingleProvider(
                p = p,
                sys = systemPromptGather,
                usr = "用户检索：$rawQuery\n精炼目标：$refinedQ\n${if (localWebContext.isNotBlank()) "【官方一手直读铁证】：\n$localWebContext\n" else ""}请联网检索并如实列出客观事实、量化配比/价格门槛、具体操作步骤（若属操作/调配问题）、常见翻车避坑点与出处 URL。",
                useNativeWeb = true,
                disableThinking = false,
                onProgress = onProgress
            )
            ensureActive()
            val step1Sources = step1.sources.ifEmpty { extractFallbackUrlsFromText(step1.text, p.displayName) }
            collectedSources.addAll(step1Sources)
            reindexedSources = deduplicateAndReindexSources(collectedSources)

            val recalled = store.searchAnchorsFts(IntentGuard.extractMeaningfulSearchTokens("$rawQuery ${step1.text}"), 6)
            anchorCapsules = mergeCapsules(recalled, anchorCapsules)

            onProgress?.invoke("${p.displayName} 联网取证完毕，正在排版结构化卡片...")
            val step2 = callSingleProvider(
                p = p,
                sys = systemPromptRenderer,
                usr = "历史锚点目录：$anchorCapsules\n用户问题：$rawQuery\n已取回联网证据：\n${step1.text}\n已核验真实信源池（切勿输出 sources 块）：$reindexedSources\n请严格基于证据按需输出 NDJSON（字段必须严格包含 summary / steps[no,name,act] / pitfalls[level,q,a]）与末尾 memory_delta。",
                useNativeWeb = false,
                disableThinking = true,
                onProgress = null
            )
            BraceDepthScanner.parseBlocks(step2.text)
        } else {
            val names = usable.joinToString(" + ") { it.displayName }
            onProgress?.invoke("深搜 PRO：并发请求 $names 交叉取证中...")
            val errors = mutableListOf<String>()
            val gathered = coroutineScope {
                usable.map { p ->
                    async {
                        runCatching {
                            val useNative = mode == "PRO" && p.hasNativeWeb
                            val r = callSingleProvider(
                                p = p,
                                sys = systemPromptGather,
                                usr = "检索问题：$refinedQ\n${if (localWebContext.isNotBlank()) "【官方一手直读铁证】：\n$localWebContext\n" else ""}请如实列出客观事实、量化比例/价格门槛、具体操作步骤、常见翻车原因及解法与出处 URL。",
                                useNativeWeb = useNative,
                                disableThinking = false,
                                onProgress = onProgress
                            )
                            val srcs = if (useNative && r.sources.isEmpty()) extractFallbackUrlsFromText(r.text, p.displayName) else r.sources
                            r.copy(sources = srcs)
                        }.onFailure { err ->
                            synchronized(errors) { errors.add("${p.displayName}: ${err.message?.take(60)}") }
                        }.getOrNull()
                    }
                }.awaitAll().filterNotNull()
            }
            ensureActive()
            require(gathered.isNotEmpty()) {
                "所选模型请求均未成功（${errors.joinToString("；")}）"
            }
            val corpusSb = StringBuilder(rawQuery)
            for (g in gathered) {
                collectedSources.addAll(g.sources)
                corpusSb.append(" ").append(g.text)
            }
            reindexedSources = deduplicateAndReindexSources(collectedSources)
            val recalled = store.searchAnchorsFts(IntentGuard.extractMeaningfulSearchTokens(corpusSb.toString()), 6)
            anchorCapsules = mergeCapsules(recalled, anchorCapsules)

            val adj = usable.firstOrNull { it.isAdjudicator && gathered.any { g -> g.providerName == it.displayName } }
                ?: usable.firstOrNull { it.isAdjudicator }
                ?: usable.first()
            onProgress?.invoke("已完成 ${gathered.size} 路取证，正在由 ${adj.displayName} 交叉核对生成卡片...")
            val mergedSummary = gathered.joinToString("\n\n") { "=== [${it.providerName}] ===\n${it.text}" }
            val mergedRes = callSingleProvider(
                p = adj,
                sys = systemPromptRenderer,
                usr = "历史锚点目录：$anchorCapsules\n用户问题：$rawQuery\n多家取证汇总：\n$mergedSummary\n已核验真实信源池（切勿输出 sources 块）：$reindexedSources\n请语义归并并按需输出 NDJSON（仅对真分歧使用 diff 标注各自模型；字段必须严格包含 summary / steps[no,name,act] / pitfalls[level,q,a]）与末尾 memory_delta。",
                useNativeWeb = false,
                disableThinking = true,
                onProgress = null
            )
            BraceDepthScanner.parseBlocks(mergedRes.text)
        }

        ensureActive()

        // Filter out any rogue LLM-authored sources block, normalize field aliases, and verify core visual cards > 0!
        val cleanBlocks = JSONArray()
        for (i in 0 until rawBlocks.length()) {
            val b = BraceDepthScanner.normalizeBlockAliases(rawBlocks.getJSONObject(i))
            if (b.optString("block") == "sources") continue
            cleanBlocks.put(b)
        }
        require(BraceDepthScanner.countCoreVisualBlocks(cleanBlocks) > 0) {
            "模型未产出有效的结构化内容卡片，已拦截空白落盘，请重试或切换模型"
        }
        if (reindexedSources.length() > 0) {
            cleanBlocks.put(JSONObject().apply {
                put("block", "sources")
                put("items", reindexedSources)
            })
        }

        store.saveSearchNode(
            rawQuery = rawQuery,
            refinedQuery = refinedQ,
            blocks = cleanBlocks,
            activeClusterId = if (hasBranchFocus) activeClusterId else null,
            focusedNodeId = if (hasBranchFocus) focusedNodeId else null
        )
    }

    private fun buildSingleStageUserPrompt(
        rawQ: String,
        refinedQ: String,
        focus: String?,
        webCtx: String,
        sources: JSONArray,
        anchors: JSONArray
    ): String {
        val sb = StringBuilder()
        sb.append("历史锚点目录：").append(anchors.toString()).append("\n")
        if (!focus.isNullOrBlank()) sb.append("所属排障步骤上下文：").append(focus).append("\n")
        sb.append("用户原始检索：").append(rawQ).append("\n精炼目标：").append(refinedQ).append("\n")
        if (webCtx.isNotBlank()) sb.append("已核验网页与一手官网证据：\n").append(webCtx).append("\n")
        sb.append("真实信源池（切勿输出 sources 块）：").append(sources.toString()).append("\n")
        sb.append("请严格按 NDJSON 按需输出结构化单页块（必填 quick_verdict 含 summary）与末尾 memory_delta。")
        return sb.toString()
    }

    private val excludedAggregatorRoots = listOf(
        "github.com", "zhihu.com", "bilibili.com", "csdn.net", "reddit.com",
        "wikipedia.org", "fextralife.com", "moegirl.org.cn", "baidu.com", "google.com", "bing.com"
    )
    private val blockedExts = setOf(
        "pdf", "json", "go", "js", "ts", "py", "md", "exe", "apk", "zip", "html", "css", "kt", "kts", "java", "txt", "xml"
    )

    private fun probeDirectOfficialDomains(rawQ: String, knownUrls: Map<String, String>): List<Pair<JSONObject, String>> {
        val domains = linkedSetOf<String>()
        val reDom = Regex("""(?i)(?:https?://)?([a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)*\.([a-z]{2,10}))""")
        for (m in reDom.findAll(rawQ)) {
            val host = m.groupValues[1].lowercase().removePrefix("www.")
            val tld = m.groupValues[2].lowercase()
            if (tld in blockedExts || host == "localhost") continue
            if (excludedAggregatorRoots.any { host == it || host.endsWith(".$it") }) continue
            domains.add(host)
            if (domains.size >= 3) break
        }
        for ((_, u) in knownUrls) {
            if (domains.size >= 3) break
            val host = UrlSanitizer.extractDomain(u)
            if (host.isNotEmpty() && host != "localhost" && excludedAggregatorRoots.none { host == it || host.endsWith(".$it") }) {
                domains.add(host)
            }
        }

        val out = mutableListOf<Pair<JSONObject, String>>()
        for (dom in domains.take(3)) {
            if (!isPublicDomainSafe(dom)) continue
            val llms = fetchDirectText("https://$dom/llms.txt", rejectHtml = true)
            val homeHtml = fetchDirectText("https://$dom/", rejectHtml = false)
            val homeClean = if (homeHtml.isNotEmpty()) extractHomepageSummary(homeHtml) else ""
            if (llms.isEmpty() && homeClean.isEmpty()) continue
            val combined = buildString {
                if (llms.isNotEmpty()) append("【官方 /llms.txt 一手声明】:\n").append(llms.take(2800)).append("\n")
                if (homeClean.isNotEmpty()) append("【官网首页结构化信息】:\n").append(homeClean.take(2400))
            }
            val src = JSONObject().apply {
                put("title", "$dom [官方一手直读铁证]")
                put("url", "https://$dom")
                put("domain", dom)
                put("via", JSONArray().put("官网一手直读"))
            }
            out.add(src to combined)
        }
        return out
    }

    private fun isPublicDomainSafe(host: String): Boolean {
        val h = host.lowercase().trim().trimEnd('.')
        if (h.isEmpty() || h == "localhost" || h.endsWith(".localhost") || h.endsWith(".local") || h.endsWith(".internal")) return false
        return try {
            val addrs = InetAddress.getAllByName(h)
            addrs.isNotEmpty() && addrs.none { addr ->
                addr.isLoopbackAddress || addr.isSiteLocalAddress || addr.isLinkLocalAddress || addr.isMulticastAddress || addr.isAnyLocalAddress
            }
        } catch (_: Exception) {
            false
        }
    }

    private fun fetchDirectText(urlStr: String, rejectHtml: Boolean): String {
        return try {
            val conn = (URL(urlStr).openConnection() as HttpURLConnection).apply {
                instanceFollowRedirects = false
                connectTimeout = 4000
                readTimeout = 4500
                setRequestProperty("User-Agent", "Mozilla/5.0 (Linux; Android 15) AppleWebKit/537.36 Chrome/131.0.0.0 Mobile Safari/537.36")
            }
            if (conn.responseCode != 200) return ""
            val ct = conn.contentType?.lowercase().orEmpty()
            if (rejectHtml && ct.contains("text/html")) return ""
            val text = conn.inputStream.bufferedReader(Charsets.UTF_8).use { it.readText() }.trim()
            if (rejectHtml) {
                val head = text.take(512).lowercase()
                if (head.contains("<!doctype html") || head.contains("<html")) return ""
            }
            text
        } catch (_: Exception) {
            ""
        }
    }

    private fun extractHomepageSummary(rawHtml: String): String {
        val title = Regex("(?is)<title[^>]*>(.*?)</title>").find(rawHtml)?.groupValues?.get(1)
            ?.replace(Regex("<[^>]+>"), " ")?.trim().orEmpty()
        val ld = Regex("""(?is)<script[^>]*type\s*=\s*["']application/ld\+json["'][^>]*>(.*?)</script>""")
            .find(rawHtml)?.groupValues?.get(1)?.replace(Regex("\\s+"), " ")?.trim()?.take(600).orEmpty()
        val body = rawHtml
            .replace(Regex("(?is)<(script|style|noscript|svg|nav|footer)[^>]*>.*?</\\1>"), " ")
            .replace(Regex("<[^>]+>"), " ")
            .replace(Regex("\\s+"), " ")
            .trim()
            .take(2000)
        if (body.length < 60 && ld.isEmpty()) return ""
        return listOfNotNull(
            title.takeIf { it.isNotEmpty() }?.let { "标题: $it" },
            ld.takeIf { it.isNotEmpty() }?.let { "JSON-LD: $it" },
            body.takeIf { it.isNotEmpty() }?.let { "正文: $it" }
        ).joinToString("\n")
    }

    private fun fetchCleanLocalWebSnippets(query: String): List<Pair<JSONObject, String>> {
        return try {
            val u = URL("https://www.bing.com/search?q=" + URLEncoder.encode(query, "UTF-8"))
            val conn = (u.openConnection() as HttpURLConnection).apply {
                connectTimeout = 5000
                readTimeout = 6000
                setRequestProperty("User-Agent", "Mozilla/5.0 (Linux; Android 15) AppleWebKit/537.36 Chrome/131.0.0.0 Mobile Safari/537.36")
            }
            val html = conn.inputStream.bufferedReader().use { it.readText() }
            val parts = html.split(Regex("""(?i)(?=<li\b[^>]*\bb_algo\b)""")).drop(1)
            val h2Re = Regex("""(?is)<h2[^>]*>.*?<a[^>]+href=["']([^"']+)["'][^>]*>(.*?)</a>.*?</h2>""")
            val pRe = Regex("""(?is)<p[^>]*>(.*?)</p>""")
            val out = mutableListOf<Pair<JSONObject, String>>()
            for (blk in parts) {
                val m = h2Re.find(blk) ?: continue
                val cleanUrl = UrlSanitizer.cleanUrl(m.groupValues[1])
                if (cleanUrl.isEmpty() || cleanUrl.contains("bing.com/aclick") || cleanUrl.contains("bing.com/ck/")) continue
                val title = m.groupValues[2].replace(Regex("<[^>]+>"), "").trim()
                val snippet = pRe.find(blk)?.groupValues?.get(1)
                    ?.replace(Regex("<[^>]+>"), " ")?.replace(Regex("\\s+"), " ")?.trim()?.take(300).orEmpty()
                if (title.isEmpty() || snippet.isEmpty()) continue
                val srcObj = JSONObject().apply {
                    put("title", title)
                    put("url", cleanUrl)
                    put("domain", UrlSanitizer.extractDomain(cleanUrl))
                    put("via", JSONArray().put("本机净水直抓"))
                }
                out.add(srcObj to "$title\n$snippet")
                if (out.size >= 5) break
            }
            out
        } catch (_: Exception) {
            emptyList()
        }
    }

    private fun isPureReasoningModel(modelId: String): Boolean {
        val m = modelId.trim().lowercase()
        return m.startsWith("qwq") || m.contains("thinking") || m.contains("reasoner") || m.startsWith("o1") || m.startsWith("o3")
    }

    private fun isQwenHybridThinkingModel(modelId: String): Boolean {
        if (isPureReasoningModel(modelId)) return false
        val m = modelId.trim().lowercase()
        return listOf("qwen3", "qwen4", "qwen-max", "qwen-plus", "qwen-turbo", "qwen-flash").any { m.startsWith(it) }
    }

    private fun isTokenHubUrl(rawUrl: String): Boolean {
        val u = rawUrl.trim().lowercase()
        return u.contains("tencentmaas.com") || u.contains("tencentcloudmaas.com") || u.contains("//tokenhub.") || u.contains("//tokenhub-")
    }

    private fun isHunyuanTokenHubThinkingModel(modelId: String): Boolean {
        val m = modelId.trim().lowercase()
        if (m.startsWith("hy-mt") || m.startsWith("hy-role") || m.startsWith("hy-image")) return false
        return m.startsWith("hy4") || m.startsWith("hy3")
    }

    private fun callSingleProvider(
        p: ProviderConfig,
        sys: String,
        usr: String,
        useNativeWeb: Boolean,
        disableThinking: Boolean,
        onProgress: ((String) -> Unit)? = null
    ): GroundedCallResult {
        val trimmedUrl = p.officialUrl.trim().trimEnd('/')
        if (p.providerId != "gemini" && p.providerId != "claude" && trimmedUrl.lowercase().endsWith("/responses")) {
            return callResponsesEndpoint(p, trimmedUrl, sys, usr, useNativeWeb, disableThinking, onProgress)
        }

        return when (p.providerId) {
            "gemini" -> {
                val endpoint = "$trimmedUrl/models/${p.modelId}:generateContent?key=${p.apiKey}"
                val body = JSONObject().apply {
                    put("systemInstruction", JSONObject().put("parts", JSONArray().put(JSONObject().put("text", sys))))
                    put("contents", JSONArray().put(JSONObject().put("role", "user").put("parts", JSONArray().put(JSONObject().put("text", usr)))))
                    if (useNativeWeb) put("tools", JSONArray().put(JSONObject().put("google_search", JSONObject())))
                }
                val raw = postJson(endpoint, body.toString(), emptyMap(), p.effectiveTimeoutSec())
                val root = JSONObject(raw)
                val cand = root.optJSONArray("candidates")?.optJSONObject(0)
                val parts = cand?.optJSONObject("content")?.optJSONArray("parts") ?: JSONArray()
                val txt = (0 until parts.length()).joinToString("") { parts.getJSONObject(it).optString("text") }
                require(BraceDepthScanner.stripThink(txt).isNotEmpty()) { "${p.displayName} 返回了空响应" }
                val srcs = mutableListOf<JSONObject>()
                val chunks = cand?.optJSONObject("groundingMetadata")?.optJSONArray("groundingChunks") ?: JSONArray()
                for (i in 0 until chunks.length()) {
                    val web = chunks.getJSONObject(i).optJSONObject("web") ?: continue
                    val cu = UrlSanitizer.cleanUrl(web.optString("uri"))
                    if (cu.isNotEmpty()) {
                        val dom = UrlSanitizer.extractDomain(cu)
                        srcs.add(JSONObject().put("title", web.optString("title").ifBlank { dom }).put("url", cu).put("domain", dom))
                    }
                }
                GroundedCallResult(p.displayName, txt, srcs)
            }

            "claude" -> {
                val body = JSONObject().apply {
                    put("model", p.modelId)
                    put("max_tokens", 4096)
                    put("system", sys)
                    put("messages", JSONArray().put(JSONObject().put("role", "user").put("content", usr)))
                    if (useNativeWeb) put("tools", JSONArray().put(JSONObject().put("type", "web_search_20250305").put("name", "web_search")))
                }
                val raw = postJson(p.officialUrl, body.toString(), mapOf("x-api-key" to p.apiKey, "anthropic-version" to "2023-06-01"), p.effectiveTimeoutSec())
                val content = JSONObject(raw).optJSONArray("content") ?: JSONArray()
                val srcs = mutableListOf<JSONObject>()
                val sb = StringBuilder()
                for (i in 0 until content.length()) {
                    val item = content.getJSONObject(i)
                    if (item.optString("type") == "text") sb.append(item.optString("text"))
                    val cits = item.optJSONArray("citations") ?: JSONArray()
                    for (k in 0 until cits.length()) {
                        val c = cits.getJSONObject(k)
                        val cu = UrlSanitizer.cleanUrl(c.optString("url"))
                        if (cu.isNotEmpty()) {
                            val dom = UrlSanitizer.extractDomain(cu)
                            srcs.add(JSONObject().put("title", c.optString("title").ifBlank { dom }).put("url", cu).put("domain", dom))
                        }
                    }
                }
                val txt = sb.toString()
                require(BraceDepthScanner.stripThink(txt).isNotEmpty()) { "${p.displayName} 返回了空响应" }
                GroundedCallResult(p.displayName, txt, srcs)
            }

            "openai", "doubao" -> callResponsesEndpoint(p, p.officialUrl, sys, usr, useNativeWeb, disableThinking, onProgress)

            "qwen" -> {
                val isBailianCompat = (trimmedUrl.contains("dashscope") || trimmedUrl.contains("maas.aliyuncs.com")) &&
                    trimmedUrl.lowercase().endsWith("/compatible-mode/v1/chat/completions")
                if (useNativeWeb && isBailianCompat) {
                    val respUrl = trimmedUrl.substring(0, trimmedUrl.length - "/compatible-mode/v1/chat/completions".length) + "/compatible-mode/v1/responses"
                    val viaResp = runCatching { callResponsesEndpoint(p, respUrl, sys, usr, true, disableThinking, onProgress) }.getOrNull()
                    if (viaResp != null) return viaResp
                }
                callOpenAiCompatNonStream(p, sys, usr, useNativeWeb, disableThinking)
            }

            else -> {
                if (useNativeWeb && isTokenHubUrl(trimmedUrl) && trimmedUrl.lowercase().endsWith("/v1/chat/completions")) {
                    val respUrl = trimmedUrl.substring(0, trimmedUrl.length - "/v1/chat/completions".length) + "/v1/responses"
                    val viaResp = runCatching { callResponsesEndpoint(p, respUrl, sys, usr, true, disableThinking, onProgress) }.getOrNull()
                    viaResp ?: callOpenAiCompatNonStream(p, sys, usr, true, disableThinking)
                } else {
                    callOpenAiCompatNonStream(p, sys, usr, useNativeWeb, disableThinking)
                }
            }
        }
    }

    // Supports true SSE streaming (`"stream": true`) with deduplicated multi-round web_search progress heartbeats
    // plus seamless JSON fallback, matching Desktop Go pkg/providers/registry.go 1:1!
    private fun callResponsesEndpoint(
        p: ProviderConfig,
        endpoint: String,
        sys: String,
        usr: String,
        useNativeWeb: Boolean,
        disableThinking: Boolean = false,
        onProgress: ((String) -> Unit)? = null
    ): GroundedCallResult {
        val tokenHub = isTokenHubUrl(endpoint)
        val body = JSONObject().apply {
            put("model", p.modelId)
            put("instructions", sys)
            put("input", usr)
            put("stream", true)
            if (useNativeWeb) {
                put("tools", JSONArray().put(JSONObject().put("type", "web_search")))
                if (!tokenHub && (p.providerId == "openai" || p.providerId == "qwen")) {
                    put("include", JSONArray().put("web_search_call.action.sources"))
                }
            }
            if (p.providerId == "qwen" && isQwenHybridThinkingModel(p.modelId)) {
                put("reasoning", JSONObject().put("effort", "low"))
            } else if (tokenHub && isHunyuanTokenHubThinkingModel(p.modelId) && disableThinking) {
                put("reasoning", JSONObject().put("effort", "no_think"))
            }
        }

        val conn = (URL(endpoint).openConnection() as HttpURLConnection).apply {
            requestMethod = "POST"
            connectTimeout = 15000
            readTimeout = p.effectiveTimeoutSec().coerceIn(30, 600) * 1000
            doOutput = true
            setRequestProperty("Content-Type", "application/json; charset=utf-8")
            setRequestProperty("Accept", "text/event-stream, application/json")
            setRequestProperty("Authorization", "Bearer ${p.apiKey}")
        }
        conn.outputStream.use { it.write(body.toString().toByteArray(Charsets.UTF_8)) }

        val code = conn.responseCode
        if (code !in 200..299) {
            val errTxt = runCatching { conn.errorStream?.bufferedReader(Charsets.UTF_8)?.use { it.readText() }.orEmpty() }.getOrDefault("")
            conn.disconnect()
            throw RuntimeException("${p.displayName} HTTP $code: ${errTxt.take(180)}")
        }

        val ct = conn.contentType?.lowercase().orEmpty()
        try {
            if (ct.contains("text/event-stream")) {
                return parseResponsesSseStream(conn.inputStream.bufferedReader(Charsets.UTF_8), p, onProgress)
            }
            val raw = conn.inputStream.bufferedReader(Charsets.UTF_8).use { it.readText() }.trim()
            if (raw.startsWith("event:") || raw.startsWith("data:")) {
                return parseResponsesSseStream(raw.reader().buffered(), p, onProgress)
            }
            return parseResponsesJsonObject(JSONObject(raw), p.displayName)
        } finally {
            conn.disconnect()
        }
    }

    private fun parseResponsesSseStream(
        reader: BufferedReader,
        p: ProviderConfig,
        onProgress: ((String) -> Unit)?
    ): GroundedCallResult {
        val deltaSb = StringBuilder()
        val fallbackItemSb = StringBuilder()
        var completedResult: GroundedCallResult? = null
        val srcs = mutableListOf<JSONObject>()
        val seenKeys = mutableSetOf<String>()
        var pendingUnnamedAdded = false
        var searchRound = 0

        fun addSrc(rawUrl: String?, rawTitle: String?) {
            val cu = UrlSanitizer.cleanUrl(rawUrl)
            if (cu.isEmpty()) return
            val dom = UrlSanitizer.extractDomain(cu)
            val title = rawTitle?.trim().takeUnless { it.isNullOrEmpty() } ?: dom
            srcs.add(JSONObject().put("title", title).put("url", cu).put("domain", dom))
        }

        reader.useLines { lines ->
            for (rawLine in lines) {
                val line = rawLine.trim()
                if (!line.startsWith("data:")) continue
                val data = line.removePrefix("data:").trim()
                if (data.isEmpty() || data == "[DONE]") continue
                val evt = runCatching { JSONObject(data) }.getOrNull() ?: continue
                val type = evt.optString("type")
                val item = evt.optJSONObject("item")

                when {
                    type == "error" || type == "response.failed" -> {
                        val msg = evt.optJSONObject("error")?.optString("message")
                            ?.ifBlank { evt.optJSONObject("response")?.optJSONObject("error")?.optString("message") }
                            ?: "远端终止响应"
                        throw RuntimeException("${p.displayName}: $msg")
                    }
                    type == "response.output_item.added" && item?.optString("type") == "web_search_call" -> {
                        val idKey = item.optString("id").ifBlank { evt.optString("item_id") }.trim()
                        val idxKey = if (evt.has("output_index")) "idx:${evt.optInt("output_index", -1)}" else ""
                        val dup = (idKey.isNotEmpty() && "id:$idKey" in seenKeys) || (idxKey.isNotEmpty() && idxKey in seenKeys)
                        if (idKey.isNotEmpty()) seenKeys.add("id:$idKey")
                        if (idxKey.isNotEmpty()) seenKeys.add(idxKey)
                        pendingUnnamedAdded = idKey.isEmpty() && idxKey.isEmpty()
                        if (!dup) {
                            searchRound++
                            onProgress?.invoke("${p.displayName} 正在执行第 $searchRound 轮网页深搜与核对...")
                        }
                    }
                    type == "response.web_search_call.searching" -> {
                        val idKey = evt.optString("item_id").ifBlank { item?.optString("id").orEmpty() }.trim()
                        val idxKey = if (evt.has("output_index")) "idx:${evt.optInt("output_index", -1)}" else ""
                        var dup = (idKey.isNotEmpty() && "id:$idKey" in seenKeys) || (idxKey.isNotEmpty() && idxKey in seenKeys)
                        if (idKey.isEmpty() && idxKey.isEmpty() && pendingUnnamedAdded) {
                            dup = true
                            pendingUnnamedAdded = false
                        }
                        if (idKey.isNotEmpty()) seenKeys.add("id:$idKey")
                        if (idxKey.isNotEmpty()) seenKeys.add(idxKey)
                        if (!dup) {
                            searchRound++
                            onProgress?.invoke("${p.displayName} 正在执行第 $searchRound 轮网页深搜与核对...")
                        }
                    }
                    type == "response.output_text.delta" -> {
                        deltaSb.append(evt.optString("delta"))
                    }
                    type == "response.output_text.annotation.added" -> {
                        val ann = evt.optJSONObject("annotation")
                        if (ann != null) {
                            addSrc(ann.optString("url"), ann.optString("title").ifBlank { ann.optString("name") })
                        }
                    }
                    type == "response.output_item.done" && item != null -> {
                        if (item.optString("type") == "web_search_call") {
                            val sArr = item.optJSONObject("action")?.optJSONArray("sources") ?: JSONArray()
                            for (k in 0 until sArr.length()) {
                                val s = sArr.getJSONObject(k)
                                addSrc(s.optString("url"), s.optString("title"))
                            }
                        } else if (item.optString("type") == "message" || item.optString("type").isEmpty()) {
                            val cArr = item.optJSONArray("content") ?: JSONArray()
                            for (k in 0 until cArr.length()) {
                                val c = cArr.getJSONObject(k)
                                val cType = c.optString("type")
                                if (cType.isEmpty() || cType == "output_text" || cType == "text") {
                                    fallbackItemSb.append(c.optString("text"))
                                }
                                val anns = c.optJSONArray("annotations") ?: JSONArray()
                                for (a in 0 until anns.length()) {
                                    val ann = anns.getJSONObject(a)
                                    addSrc(ann.optString("url"), ann.optString("title").ifBlank { ann.optString("name") })
                                }
                            }
                        }
                    }
                    type == "response.completed" || type == "response.done" -> {
                        val respObj = evt.optJSONObject("response")
                        if (respObj != null) {
                            completedResult = runCatching { parseResponsesJsonObject(respObj, p.displayName) }.getOrNull()
                            completedResult?.sources?.forEach { s -> addSrc(s.optString("url"), s.optString("title")) }
                        }
                    }
                }
            }
        }

        var finalTxt = deltaSb.toString()
        if (completedResult != null && completedResult!!.text.length > finalTxt.length) {
            finalTxt = completedResult!!.text
        }
        if (finalTxt.isBlank()) {
            finalTxt = fallbackItemSb.toString()
        }
        require(BraceDepthScanner.stripThink(finalTxt).isNotEmpty()) { "${p.displayName} Responses 未返回有效正文" }
        return GroundedCallResult(p.displayName, finalTxt, srcs)
    }

    private fun parseResponsesJsonObject(jo: JSONObject, displayName: String): GroundedCallResult {
        val out = jo.optJSONArray("output") ?: JSONArray()
        val msgSb = StringBuilder()
        val srcs = mutableListOf<JSONObject>()
        for (idx in 0 until out.length()) {
            val outItem = out.getJSONObject(idx)
            when (outItem.optString("type")) {
                "web_search_call" -> {
                    val actSrcs = outItem.optJSONObject("action")?.optJSONArray("sources") ?: JSONArray()
                    for (k in 0 until actSrcs.length()) {
                        val s = actSrcs.getJSONObject(k)
                        val cu = UrlSanitizer.cleanUrl(s.optString("url"))
                        if (cu.isNotEmpty()) {
                            val dom = UrlSanitizer.extractDomain(cu)
                            srcs.add(JSONObject().put("title", s.optString("title").ifBlank { dom }).put("url", cu).put("domain", dom))
                        }
                    }
                }
                "message", "" -> {
                    val cArr = outItem.optJSONArray("content") ?: JSONArray()
                    for (k in 0 until cArr.length()) {
                        val c = cArr.getJSONObject(k)
                        val cType = c.optString("type")
                        if (cType.isEmpty() || cType == "output_text" || cType == "text") {
                            msgSb.append(c.optString("text"))
                        }
                        val anns = c.optJSONArray("annotations") ?: JSONArray()
                        for (a in 0 until anns.length()) {
                            val ann = anns.getJSONObject(a)
                            val cu = UrlSanitizer.cleanUrl(ann.optString("url"))
                            if (cu.isNotEmpty()) {
                                val dom = UrlSanitizer.extractDomain(cu)
                                srcs.add(JSONObject().put("title", ann.optString("title").ifBlank { dom }).put("url", cu).put("domain", dom))
                            }
                        }
                    }
                }
            }
        }
        val finalTxt = msgSb.toString().ifBlank { jo.optString("output_text") }
        require(BraceDepthScanner.stripThink(finalTxt).isNotEmpty()) { "$displayName Responses 未返回有效正文" }
        return GroundedCallResult(displayName, finalTxt, srcs)
    }

    private fun callOpenAiCompatNonStream(
        p: ProviderConfig,
        sys: String,
        usr: String,
        useNativeWeb: Boolean,
        disableThinking: Boolean
    ): GroundedCallResult {
        val tokenHub = isTokenHubUrl(p.officialUrl)
        val tokenHubHyThinking = tokenHub && isHunyuanTokenHubThinkingModel(p.modelId)
        val pureReasoner = isPureReasoningModel(p.modelId)
        val qwenHybrid = (!tokenHub && p.providerId == "qwen" && isQwenHybridThinkingModel(p.modelId)) ||
            (tokenHub && isQwenHybridThinkingModel(p.modelId))
        val body = JSONObject().apply {
            put("model", p.modelId)
            put("messages", JSONArray().apply {
                put(JSONObject().put("role", "system").put("content", sys))
                put(JSONObject().put("role", "user").put("content", usr))
            })
            when {
                tokenHubHyThinking -> {
                    if (disableThinking) {
                        put("reasoning_effort", "no_think")
                        put("temperature", 0.2)
                    }
                }
                qwenHybrid -> {
                    put("enable_thinking", false)
                    put("temperature", 0.2)
                }
                !pureReasoner -> {
                    put("temperature", 0.2)
                }
            }
            if (useNativeWeb) {
                when {
                    tokenHub -> put("web_search_options", JSONObject().put("enable", true))
                    p.providerId == "qwen" -> {
                        put("enable_search", true)
                        put("search_options", JSONObject().put("forced_search", true).put("enable_source", true).put("search_strategy", "max"))
                    }
                    p.providerId == "hunyuan" -> {
                        put("enable_enhancement", true)
                        put("force_search_enhancement", true)
                        put("search_info", true)
                    }
                }
            }
        }
        val headers = if (p.apiKey.isNotBlank()) mapOf("Authorization" to "Bearer ${p.apiKey}") else emptyMap()
        val raw = postJson(p.officialUrl, body.toString(), headers, p.effectiveTimeoutSec())
        val root = JSONObject(raw)
        val firstMsg = root.optJSONArray("choices")?.optJSONObject(0)?.optJSONObject("message")
        val txt = firstMsg?.optString("content").orEmpty()
        require(BraceDepthScanner.stripThink(txt).isNotEmpty()) { "${p.displayName} 未返回有效正文" }

        val srcs = mutableListOf<JSONObject>()
        fun collectSearchArray(arr: JSONArray?) {
            if (arr == null) return
            for (i in 0 until arr.length()) {
                val sr = arr.optJSONObject(i) ?: continue
                val cu = UrlSanitizer.cleanUrl(sr.optString("url"))
                if (cu.isNotEmpty()) {
                    val dom = UrlSanitizer.extractDomain(cu)
                    val label = sr.optString("title").ifBlank { sr.optString("name") }.ifBlank { sr.optString("site") }.ifBlank { dom }
                    srcs.add(JSONObject().put("title", label).put("url", cu).put("domain", dom))
                }
            }
        }
        collectSearchArray(firstMsg?.optJSONArray("search_results"))
        collectSearchArray(root.optJSONArray("search_results"))
        collectSearchArray(root.optJSONObject("search_info")?.optJSONArray("search_results"))
        return GroundedCallResult(p.displayName, txt, srcs)
    }

    private fun extractFallbackUrlsFromText(text: String, providerName: String): List<JSONObject> {
        val re = Regex("""https?://[\x21-\x7e]+""")
        val trailing = charArrayOf('.', ',', ';', ':', '!', '?', '\'', '"', ')', ']', '}', '>', '）', '】', '》', '」', '』', '、', '。', '，', '；')
        val out = mutableListOf<JSONObject>()
        for (m in re.findAll(text).take(15)) {
            val rawMatch = m.value.substringBefore("<").substringBefore(">").substringBefore("\"").substringBefore("'").substringBefore("`")
            val trimmed = rawMatch.trimEnd(*trailing)
            val cu = UrlSanitizer.cleanUrl(trimmed)
            if (cu.isNotEmpty()) {
                val dom = UrlSanitizer.extractDomain(cu)
                out.add(JSONObject().put("title", dom).put("url", cu).put("domain", dom).put("via", JSONArray().put(providerName)))
            }
        }
        return out
    }

    private fun deduplicateAndReindexSources(items: List<JSONObject>): JSONArray {
        val seen = linkedMapOf<String, JSONObject>()
        for (it in items) {
            val cu = UrlSanitizer.cleanUrl(it.optString("url"))
            if (cu.isEmpty()) continue
            val dom = it.optString("domain").ifBlank { UrlSanitizer.extractDomain(cu) }
            val title = it.optString("title").ifBlank { dom }
            val existing = seen[cu]
            if (existing == null) {
                seen[cu] = JSONObject().apply {
                    put("title", title)
                    put("url", cu)
                    put("domain", dom)
                    put("via", it.optJSONArray("via") ?: JSONArray())
                }
            } else if (existing.optString("title") == dom && title != dom) {
                existing.put("title", title)
            }
        }
        val out = JSONArray()
        var idx = 1
        for ((_, obj) in seen) {
            obj.put("id", "s$idx")
            out.put(obj)
            idx++
        }
        return out
    }

    private fun IntentGuard.extractMeaningfulSearchTokens(corpus: String): List<String> {
        val lower = corpus.lowercase()
        val seeds = mutableListOf("独立站", "建站", "shopify", "wordpress", "woocommerce", "艾尔登法环", "白面具", "菜谱", "涂装", "缓干剂")
        for (grp in store.listDomainTree()) {
            seeds.add(grp.domainGroup)
            for ((cl, _) in grp.clusters) {
                seeds.add(cl.title)
            }
        }
        return seeds.map { it.trim() }.filter { it.length >= 2 && lower.contains(it.lowercase()) }.distinct()
    }

    private fun mergeCapsules(primary: JSONArray, secondary: JSONArray): JSONArray {
        val seen = mutableSetOf<String>()
        val out = JSONArray()
        for (arr in listOf(primary, secondary)) {
            for (i in 0 until arr.length()) {
                val obj = arr.getJSONObject(i)
                val id = obj.optString("id")
                if (id.isNotEmpty() && seen.add(id)) out.put(obj)
            }
        }
        return out
    }

    private fun postJson(urlStr: String, body: String, headers: Map<String, String>, timeoutSec: Int = 180): String {
        val conn = (URL(urlStr).openConnection() as HttpURLConnection).apply {
            requestMethod = "POST"
            connectTimeout = 15000
            readTimeout = timeoutSec.coerceIn(30, 600) * 1000
            doOutput = true
            setRequestProperty("Content-Type", "application/json; charset=utf-8")
            headers.forEach { (k, v) -> setRequestProperty(k, v) }
        }
        conn.outputStream.use { it.write(body.toByteArray(Charsets.UTF_8)) }
        val stream = if (conn.responseCode in 200..299) conn.inputStream else conn.errorStream
        val text = BufferedReader(InputStreamReader(stream, Charsets.UTF_8)).use { it.readText() }
        if (conn.responseCode !in 200..299) {
            throw RuntimeException("HTTP ${conn.responseCode}: ${text.take(180)}")
        }
        return text
    }
}
