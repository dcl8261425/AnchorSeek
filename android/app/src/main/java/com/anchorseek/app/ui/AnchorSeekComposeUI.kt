// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package com.anchorseek.app.ui

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.net.Uri
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.anchorseek.app.data.*
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.net.HttpURLConnection
import java.net.URI
import java.net.URL
import java.security.MessageDigest
import org.json.JSONArray
import org.json.JSONObject

// Palette strictly matching the approved Android Jetpack Compose Material 3 UI mockup 1:1
private val BgCanvas = Color(0xFFF8FAFC)
private val BgCard = Color(0xFFFFFFFF)
private val BorderLight = Color(0xFFE2E8F0)
private val BorderMid = Color(0xFFCBD5E1)
private val TextPrimary = Color(0xFF0F172A)
private val TextSecondary = Color(0xFF475569)
private val TextMuted = Color(0xFF64748B)
private val EmeraldMain = Color(0xFF10B981)
private val EmeraldSoft = Color(0xFFECFDF5)
private val IndigoMain = Color(0xFF4F46E5)
private val IndigoSoft = Color(0xFFEEF2FF)
private val FatalBg = Color(0xFFFEF2F2)
private val FatalBorder = Color(0xFFFECACA)
private val FatalBadge = Color(0xFFDC2626)
private val DesyncBg = Color(0xFFFFFBEB)
private val DesyncBorder = Color(0xFFFDE68A)
private val DesyncBadge = Color(0xFFD97706)
private val TipBg = Color(0xFFF8FAFC)
private val TipBadge = Color(0xFF64748B)

@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
fun AnchorSeekMobileApp(
    store: NativeSqliteStore,
    vault: AndroidKeystoreVault,
    engine: MultiModelEngine,
    lanSync: LanSyncEngine,
    externalQuery: String?,
    onConsumedExternalQuery: () -> Unit,
    openDrawerInitially: Boolean,
    onConsumedDrawerTrigger: () -> Unit,
    targetClusterId: String?,
    onConsumedTargetCluster: () -> Unit,
    refreshTick: Int,
    onPickImportFile: () -> Unit,
    onExportDualSoulPdf: (String) -> Unit,
    onExportMarkdown: (String, String?) -> Unit = { _, _ -> }
) {
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    val focusManager = LocalFocusManager.current

    var tree by remember(refreshTick) { mutableStateOf(store.listDomainTree()) }
    var providersTick by remember { mutableIntStateOf(0) }
    val allProviders = remember(providersTick, refreshTick) { vault.loadProviders() }
    val readyProviders = remember(allProviders) {
        allProviders.filter { it.providerId == "ollama" || it.apiKey.isNotBlank() }
    }

    var mode by remember {
        mutableStateOf(
            if (readyProviders.any { it.enabled && it.hasNativeWeb }) "PRO" else "ECO"
        )
    }

    var activeCluster by remember {
        mutableStateOf(tree.firstOrNull()?.clusters?.firstOrNull()?.first)
    }
    var activeNode by remember {
        mutableStateOf(tree.firstOrNull()?.clusters?.firstOrNull()?.second?.lastOrNull())
    }

    var queryInput by remember { mutableStateOf(activeNode?.rawQuery ?: "为什么我的白面具npc不见了？") }
    var focusedBranchStepLabel by remember { mutableStateOf<String?>(null) }
    var isSearching by remember { mutableStateOf(false) }
    var searchJob by remember { mutableStateOf<Job?>(null) }
    var statusMessage by remember { mutableStateOf<String?>(null) }
    var showGreetingPortal by remember { mutableStateOf(false) }

    var showClusterSheet by remember { mutableStateOf(false) }
    var showLanSyncSheet by remember { mutableStateOf(false) }
    var showSettingsSheet by remember { mutableStateOf(false) }
    var showExploreHubsSheet by remember { mutableStateOf(false) }
    var conflictEvidenceDialog by remember { mutableStateOf<JSONArray?>(null) }
    var localSearchQuery by remember { mutableStateOf("") }
    var orgClusterTarget by remember { mutableStateOf<ClusterRecord?>(null) }
    var orgNodeTarget by remember { mutableStateOf<Pair<ClusterRecord, NodeRecord>?>(null) }
    var showCreateClusterDialog by remember { mutableStateOf(false) }

    fun copyMarkdownToClipboard(md: String, toastMsg: String) {
        val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager
        cm?.setPrimaryClip(ClipData.newPlainText("AnchorSeek Markdown", md))
        statusMessage = "✓ $toastMsg"
    }

    fun reloadTree(selectClusterId: String? = null, selectNodeId: String? = null) {
        tree = store.listDomainTree()
        if (selectNodeId != null) {
            val foundPair = tree.flatMap { it.clusters }.firstOrNull { (_, nl) -> nl.any { it.id == selectNodeId } }
            if (foundPair != null) {
                activeCluster = foundPair.first
                activeNode = foundPair.second.firstOrNull { it.id == selectNodeId }
                queryInput = activeNode?.rawQuery.orEmpty()
                return
            }
        }
        if (selectClusterId != null) {
            val found = tree.flatMap { it.clusters }.firstOrNull { it.first.id == selectClusterId }
            if (found != null) {
                activeCluster = found.first
                activeNode = found.second.lastOrNull()
                queryInput = activeNode?.rawQuery.orEmpty()
            }
        } else if (activeNode != null) {
            val stillExists = tree.flatMap { it.clusters }.any { (_, nl) -> nl.any { it.id == activeNode?.id } }
            if (!stillExists) {
                val firstPair = tree.firstOrNull()?.clusters?.firstOrNull()
                activeCluster = firstPair?.first
                activeNode = firstPair?.second?.lastOrNull()
                if (activeNode != null) queryInput = activeNode!!.rawQuery
            }
        }
    }

    fun submitQuery(qText: String, replaceBrokenNodeId: String? = null) {
        val q = qText.trim()
        focusManager.clearFocus()
        if (engine.isGreetingOrEmpty(q)) {
            showGreetingPortal = true
            statusMessage = "0 Token 拦截寒暄 · 已展开本地意图簇归档桌面"
            return
        }
        val directCreate = IntentGuard.parseDirectCreateIntentCommand(q)
        if (directCreate != null && replaceBrokenNodeId == null) {
            val created = store.createEmptyCluster(directCreate.first, directCreate.second)
            reloadTree(created.id)
            showGreetingPortal = false
            focusedBranchStepLabel = null
            val lbl = if (created.title.equals(created.domainGroup, ignoreCase = true)) created.domainGroup else "${created.domainGroup} · ${created.title}"
            statusMessage = "✓ 已在本地就绪意图分类「$lbl」（0 Token · 可移入其他条目或直接检索）"
            return
        }
        searchJob?.cancel()
        showGreetingPortal = false
        isSearching = true
        statusMessage = if (mode == "ECO") "省钱 ECO：本机净水直抓并提纯卡片..." else "深搜 PRO：准备启动官方引擎核验..."

        searchJob = scope.launch {
            try {
                val hasFocusBranch = focusedBranchStepLabel != null && replaceBrokenNodeId == null
                val saved = engine.executeSearch(
                    rawQuery = q,
                    mode = mode,
                    activeClusterId = if (hasFocusBranch) activeCluster?.id else null,
                    focusedNodeId = if (hasFocusBranch) activeNode?.id else null,
                    focusedLabel = if (hasFocusBranch) focusedBranchStepLabel else null,
                    onProgress = { msg ->
                        scope.launch(Dispatchers.Main.immediate) {
                            statusMessage = msg
                        }
                    }
                )
                if (replaceBrokenNodeId != null && replaceBrokenNodeId != saved.id) {
                    runCatching { store.softDeleteNode(replaceBrokenNodeId) }
                }
                reloadTree()
                val pair = tree.flatMap { it.clusters }.firstOrNull { it.first.id == saved.clusterId }
                activeCluster = pair?.first
                activeNode = saved
                queryInput = saved.rawQuery
                focusedBranchStepLabel = null
                statusMessage = null
            } catch (_: CancellationException) {
                statusMessage = "已取消当前检索"
            } catch (err: Throwable) {
                statusMessage = "检索提示：${err.message}"
            } finally {
                isSearching = false
            }
        }
    }

    LaunchedEffect(externalQuery) {
        if (!externalQuery.isNullOrBlank()) {
            queryInput = externalQuery
            onConsumedExternalQuery()
            submitQuery(externalQuery)
        }
    }
    LaunchedEffect(openDrawerInitially) {
        if (openDrawerInitially) {
            showClusterSheet = true
            onConsumedDrawerTrigger()
        }
    }
    LaunchedEffect(targetClusterId) {
        if (!targetClusterId.isNullOrBlank()) {
            reloadTree(targetClusterId)
            onConsumedTargetCluster()
        }
    }

    MaterialTheme {
        Scaffold(
            containerColor = BgCanvas,
            topBar = {
                Surface(color = BgCard, shadowElevation = 0.dp) {
                    Column {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .statusBarsPadding()
                                .padding(horizontal = 14.dp, vertical = 10.dp),
                            verticalAlignment = Alignment.CenterVertically
                        ) {
                            Text(
                                text = "☰",
                                fontSize = 19.sp,
                                color = TextPrimary,
                                modifier = Modifier
                                    .clip(RoundedCornerShape(6.dp))
                                    .clickable { showClusterSheet = true }
                                    .padding(end = 10.dp, top = 2.dp, bottom = 2.dp)
                            )
                            Text(
                                text = activeCluster?.let { "${it.domainGroup} · ${it.title}" } ?: "AnchorSeek 意图库",
                                fontSize = 16.sp,
                                fontWeight = FontWeight.Bold,
                                color = TextPrimary,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f)
                            )
                            Spacer(Modifier.width(6.dp))
                            Box(
                                modifier = Modifier
                                    .clip(RoundedCornerShape(999.dp))
                                    .background(if (mode == "ECO") EmeraldMain else IndigoMain)
                                    .clickable { mode = if (mode == "ECO") "PRO" else "ECO" }
                                    .padding(horizontal = 9.dp, vertical = 3.dp)
                            ) {
                                Text(
                                    text = if (mode == "ECO") "省钱 ECO" else "深搜 PRO",
                                    color = Color.White,
                                    fontSize = 11.sp,
                                    fontWeight = FontWeight.Bold
                                )
                            }
                            Spacer(Modifier.width(8.dp))
                            OutlinedButton(
                                onClick = { activeCluster?.id?.let(onExportDualSoulPdf) },
                                shape = RoundedCornerShape(8.dp),
                                border = BorderStroke(1.dp, BorderMid),
                                contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                                modifier = Modifier.height(31.dp)
                            ) {
                                Text("导出 PDF", fontSize = 11.5.sp, color = TextPrimary, fontWeight = FontWeight.Medium)
                            }
                            Spacer(Modifier.width(6.dp))
                            Text(
                                text = "⚙",
                                fontSize = 18.sp,
                                color = TextSecondary,
                                modifier = Modifier
                                    .clickable { showSettingsSheet = true }
                                    .padding(4.dp)
                            )
                        }

                        // Rounded Search Bar with direct Search / Stop pill button
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(start = 14.dp, end = 14.dp, bottom = 8.dp)
                                .clip(RoundedCornerShape(10.dp))
                                .background(BgCanvas)
                                .border(1.dp, BorderMid, RoundedCornerShape(10.dp))
                                .padding(start = 12.dp, end = 8.dp, top = 1.dp, bottom = 1.dp),
                            verticalAlignment = Alignment.CenterVertically
                        ) {
                            Text("⌕", fontSize = 16.sp, color = TextMuted)
                            Spacer(Modifier.width(6.dp))
                            TextField(
                                value = queryInput,
                                onValueChange = { queryInput = it },
                                placeholder = {
                                    Text(
                                        focusedBranchStepLabel?.let { "在「$it」下追问排障..." } ?: "搜索方案、攻略步骤或在此簇追问...",
                                        fontSize = 13.5.sp,
                                        color = TextMuted
                                    )
                                },
                                singleLine = true,
                                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
                                keyboardActions = KeyboardActions(onSearch = { submitQuery(queryInput) }),
                                colors = TextFieldDefaults.colors(
                                    focusedContainerColor = Color.Transparent,
                                    unfocusedContainerColor = Color.Transparent,
                                    focusedIndicatorColor = Color.Transparent,
                                    unfocusedIndicatorColor = Color.Transparent
                                ),
                                modifier = Modifier.weight(1f)
                            )
                            if (queryInput.isNotEmpty() && !isSearching) {
                                Text(
                                    text = "✕",
                                    fontSize = 14.sp,
                                    color = TextMuted,
                                    modifier = Modifier
                                        .clickable {
                                            queryInput = ""
                                            focusedBranchStepLabel = null
                                        }
                                        .padding(horizontal = 6.dp, vertical = 4.dp)
                                )
                            }
                            Box(
                                modifier = Modifier
                                    .clip(RoundedCornerShape(7.dp))
                                    .background(if (isSearching) FatalBadge else if (mode == "ECO") EmeraldMain else IndigoMain)
                                    .clickable {
                                        if (isSearching) {
                                            searchJob?.cancel()
                                        } else {
                                            submitQuery(queryInput)
                                        }
                                    }
                                    .padding(horizontal = 10.dp, vertical = 6.dp)
                            ) {
                                Text(
                                    text = if (isSearching) "停止" else "搜索",
                                    color = Color.White,
                                    fontSize = 12.sp,
                                    fontWeight = FontWeight.Bold
                                )
                            }
                        }

                        // Compact 1-line Configured Engine Quick Toggle Strip (mirrors Desktop Top Bar checkboxes!)
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .horizontalScroll(rememberScrollState())
                                .padding(start = 14.dp, end = 14.dp, bottom = 9.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(6.dp)
                        ) {
                            if (readyProviders.isEmpty()) {
                                Surface(
                                    color = IndigoSoft,
                                    shape = RoundedCornerShape(999.dp),
                                    border = BorderStroke(1.dp, Color(0xFFC7D2FE)),
                                    modifier = Modifier.clickable { showSettingsSheet = true }
                                ) {
                                    Text(
                                        text = "⚙ 点击配置模型 API Key 或用局域网从电脑一键同步",
                                        color = IndigoMain,
                                        fontSize = 11.sp,
                                        fontWeight = FontWeight.SemiBold,
                                        modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp)
                                    )
                                }
                            } else {
                                if (focusedBranchStepLabel != null) {
                                    Surface(
                                        color = IndigoSoft,
                                        shape = RoundedCornerShape(999.dp),
                                        border = BorderStroke(1.dp, Color(0xFFC7D2FE)),
                                        modifier = Modifier.clickable { focusedBranchStepLabel = null }
                                    ) {
                                        Text(
                                            text = "↳ 锁定：$focusedBranchStepLabel ✕",
                                            color = IndigoMain,
                                            fontSize = 11.sp,
                                            fontWeight = FontWeight.Bold,
                                            modifier = Modifier.padding(horizontal = 9.dp, vertical = 3.dp)
                                        )
                                    }
                                }
                                readyProviders.forEach { p ->
                                    val shortName = p.displayName
                                        .replace(" (永久¥0)", "")
                                        .replace(" (TokenHub)", "")
                                        .replace(" (火山方舟)", "")
                                        .replace("局域网/本地 ", "")
                                    Surface(
                                        color = if (p.enabled) IndigoSoft else BgCanvas,
                                        shape = RoundedCornerShape(999.dp),
                                        border = BorderStroke(1.dp, if (p.enabled) IndigoMain else BorderLight),
                                        modifier = Modifier.clickable {
                                            val updated = allProviders.map {
                                                if (it.providerId == p.providerId) {
                                                    it.copy(enabled = !it.enabled, updatedAtMs = System.currentTimeMillis())
                                                } else it
                                            }
                                            vault.saveProviders(updated)
                                            providersTick++
                                        }
                                    ) {
                                        Text(
                                            text = if (p.enabled) "✓ $shortName" else shortName,
                                            color = if (p.enabled) IndigoMain else TextMuted,
                                            fontSize = 11.sp,
                                            fontWeight = if (p.enabled) FontWeight.Bold else FontWeight.Medium,
                                            modifier = Modifier.padding(horizontal = 9.dp, vertical = 3.dp)
                                        )
                                    }
                                }
                            }
                            if (activeNode != null || activeCluster != null) {
                                Surface(
                                    color = EmeraldSoft,
                                    shape = RoundedCornerShape(999.dp),
                                    border = BorderStroke(1.dp, Color(0xFFA7F3D0)),
                                    modifier = Modifier.clickable {
                                        val cl = activeCluster
                                        val nd = activeNode
                                        if (nd != null) {
                                            val md = MarkdownExporter.formatNodeMarkdown(cl?.domainGroup.orEmpty(), cl?.title.orEmpty(), nd, topLevel = true)
                                            copyMarkdownToClipboard(md, "已复制「${nd.chapterTitle.take(14)}」Markdown")
                                        } else if (cl != null) {
                                            val nodes = tree.flatMap { it.clusters }.firstOrNull { it.first.id == cl.id }?.second.orEmpty()
                                            val md = MarkdownExporter.formatClusterMarkdown(cl, nodes)
                                            copyMarkdownToClipboard(md, "已复制整簇「${cl.title}」Markdown")
                                        }
                                    }
                                ) {
                                    Text(
                                        text = "📋 复制 MD",
                                        color = Color(0xFF065F46),
                                        fontSize = 11.sp,
                                        fontWeight = FontWeight.Bold,
                                        modifier = Modifier.padding(horizontal = 9.dp, vertical = 3.dp)
                                    )
                                }
                                if (activeCluster != null) {
                                    Surface(
                                        color = BgCanvas,
                                        shape = RoundedCornerShape(999.dp),
                                        border = BorderStroke(1.dp, BorderMid),
                                        modifier = Modifier.clickable {
                                            activeCluster?.id?.let { cid -> onExportMarkdown(cid, null) }
                                        }
                                    ) {
                                        Text(
                                            text = "📝 导出 .md",
                                            color = TextPrimary,
                                            fontSize = 11.sp,
                                            fontWeight = FontWeight.SemiBold,
                                            modifier = Modifier.padding(horizontal = 9.dp, vertical = 3.dp)
                                        )
                                    }
                                }
                            }
                        }
                        HorizontalDivider(color = BorderLight)
                    }
                }
            }
        ) { innerPadding ->
            LazyColumn(
                modifier = Modifier
                    .fillMaxSize()
                    .padding(innerPadding)
                    .padding(horizontal = 14.dp),
                contentPadding = PaddingValues(vertical = 14.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp)
            ) {
                if (statusMessage != null || isSearching) {
                    item {
                        Surface(
                            color = IndigoSoft,
                            shape = RoundedCornerShape(9.dp),
                            border = BorderStroke(1.dp, Color(0xFFC7D2FE)),
                            modifier = Modifier.fillMaxWidth()
                        ) {
                            Row(
                                modifier = Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
                                verticalAlignment = Alignment.CenterVertically
                            ) {
                                Text(
                                    text = statusMessage ?: "检索中...",
                                    color = IndigoMain,
                                    fontSize = 12.5.sp,
                                    fontWeight = FontWeight.Medium,
                                    modifier = Modifier.weight(1f)
                                )
                                if (isSearching) {
                                    Spacer(Modifier.width(8.dp))
                                    Text(
                                        text = "取消",
                                        color = FatalBadge,
                                        fontSize = 12.sp,
                                        fontWeight = FontWeight.Bold,
                                        modifier = Modifier
                                            .clickable { searchJob?.cancel() }
                                            .padding(horizontal = 4.dp, vertical = 2.dp)
                                    )
                                } else {
                                    Spacer(Modifier.width(8.dp))
                                    Text(
                                        text = "✕",
                                        color = TextMuted,
                                        fontSize = 12.sp,
                                        modifier = Modifier
                                            .clickable { statusMessage = null }
                                            .padding(horizontal = 4.dp, vertical = 2.dp)
                                    )
                                }
                            }
                        }
                    }
                }

                if (showGreetingPortal) {
                    item {
                        Text("本地历史意图簇归档桌面", fontWeight = FontWeight.Bold, fontSize = 15.sp, color = TextPrimary)
                    }
                    tree.flatMap { g -> g.clusters.map { g.domainGroup to it } }.forEach { (grp, pair) ->
                        item {
                            Surface(
                                color = BgCard,
                                shape = RoundedCornerShape(12.dp),
                                border = BorderStroke(1.dp, BorderLight),
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .clickable {
                                        activeCluster = pair.first
                                        activeNode = pair.second.lastOrNull()
                                        queryInput = activeNode?.rawQuery.orEmpty()
                                        showGreetingPortal = false
                                    }
                            ) {
                                Column(Modifier.padding(14.dp)) {
                                    Text(grp, fontSize = 11.5.sp, color = IndigoMain, fontWeight = FontWeight.Bold)
                                    Text(pair.first.title, fontSize = 15.sp, fontWeight = FontWeight.Bold, color = TextPrimary)
                                    Text(
                                        pair.second.joinToString(" → ") { it.chapterTitle },
                                        fontSize = 12.sp,
                                        color = TextMuted,
                                        modifier = Modifier.padding(top = 4.dp)
                                    )
                                }
                            }
                        }
                    }
                } else if (activeNode != null) {
                    val node = activeNode!!
                    val rawBlocksArr = runCatching { JSONArray(node.blocksJson) }.getOrDefault(JSONArray())
                    val normalizedBlocks = (0 until rawBlocksArr.length()).mapNotNull { idx ->
                        rawBlocksArr.optJSONObject(idx)?.let { BraceDepthScanner.normalizeBlockAliases(it) }
                    }
                    val checkedSet = runCatching {
                        val arr = JSONArray(node.checkedStepsJson)
                        (0 until arr.length()).map { arr.getInt(it) }.toSet()
                    }.getOrDefault(emptySet())

                    var primaryDomainPill: Pair<String, String>? = null
                    var renderedVisualCount = 0

                    for (b in normalizedBlocks) {
                        if (b.optString("block") == "sources") {
                            val first = b.optJSONArray("items")?.optJSONObject(0)
                            if (first != null) {
                                primaryDomainPill = first.optString("domain", "一手出处") to first.optString("url")
                            }
                        }
                    }

                    for (blk in normalizedBlocks) {
                        when (blk.optString("block")) {
                            "anchor_banner" -> {
                                val reason = blk.optString("reason")
                                if (reason.isNotBlank()) {
                                    item {
                                        Surface(
                                            color = Color(0xFFEFF6FF),
                                            shape = RoundedCornerShape(10.dp),
                                            border = BorderStroke(1.dp, Color(0xFFDBEAFE)),
                                            modifier = Modifier.fillMaxWidth()
                                        ) {
                                            Text(
                                                text = "⚓ $reason",
                                                color = Color(0xFF1E40AF),
                                                fontSize = 12.5.sp,
                                                fontWeight = FontWeight.Medium,
                                                modifier = Modifier.padding(11.dp)
                                            )
                                        }
                                    }
                                }
                            }

                            "quick_verdict" -> {
                                if (BraceDepthScanner.hasRenderableVisualContent(blk)) {
                                    renderedVisualCount++
                                    item {
                                        QuickVerdictCard(blk = blk)
                                    }
                                }
                            }

                            "comparison_matrix" -> {
                                if (BraceDepthScanner.hasRenderableVisualContent(blk)) {
                                    renderedVisualCount++
                                    item {
                                        ComparisonMatrixCard(
                                            blk = blk,
                                            onShowConflictDiff = { diffs -> conflictEvidenceDialog = diffs }
                                        )
                                    }
                                }
                            }

                            "step_playbook" -> {
                                if (BraceDepthScanner.hasRenderableVisualContent(blk)) {
                                    renderedVisualCount++
                                    item {
                                        StepPlaybookAndBranchCard(
                                            blk = blk,
                                            checkedSteps = checkedSet,
                                            onToggleStep = { stepNo ->
                                                val next = if (stepNo in checkedSet) checkedSet - stepNo else checkedSet + stepNo
                                                store.updateCheckedSteps(node.id, next.toList())
                                                reloadTree()
                                                activeNode = node.copy(checkedStepsJson = JSONArray(next.toList()).toString())
                                            },
                                            onFocusStepBranch = { stepLabel ->
                                                focusedBranchStepLabel = stepLabel
                                                queryInput = ""
                                            }
                                        )
                                    }
                                }
                            }
                        }
                    }

                    if (renderedVisualCount == 0 && !isSearching) {
                        item {
                            Surface(
                                color = BgCard,
                                shape = RoundedCornerShape(14.dp),
                                border = BorderStroke(1.dp, BorderLight),
                                modifier = Modifier.fillMaxWidth()
                            ) {
                                Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                                    Text("该历史记录由旧版生成时缺少正文键值", fontSize = 14.5.sp, fontWeight = FontWeight.Bold, color = TextPrimary)
                                    Text(
                                        "点击下方按钮即可使用修复后的 v1.1.1 结构化协议重新检索并自动替换此空白条目。",
                                        fontSize = 12.5.sp,
                                        color = TextSecondary
                                    )
                                    Button(
                                        onClick = { submitQuery(node.rawQuery, replaceBrokenNodeId = node.id) },
                                        colors = ButtonDefaults.buttonColors(containerColor = IndigoMain),
                                        modifier = Modifier.fillMaxWidth()
                                    ) {
                                        Text("↻ 重新提纯「${node.rawQuery.take(18)}」", fontSize = 13.sp, fontWeight = FontWeight.Bold)
                                    }
                                }
                            }
                        }
                    }

                    if (primaryDomainPill != null) {
                        item {
                            Box(Modifier.fillMaxWidth(), contentAlignment = Alignment.Center) {
                                Surface(
                                    color = EmeraldSoft,
                                    shape = RoundedCornerShape(999.dp),
                                    border = BorderStroke(1.dp, Color(0xFFA7F3D0)),
                                    modifier = Modifier.clickable {
                                        val u = UrlSanitizer.cleanUrl(primaryDomainPill.second)
                                        if (u.isNotEmpty()) {
                                            context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(u)))
                                        }
                                    }
                                ) {
                                    Row(
                                        modifier = Modifier.padding(horizontal = 14.dp, vertical = 7.dp),
                                        verticalAlignment = Alignment.CenterVertically
                                    ) {
                                        Box(
                                            modifier = Modifier
                                                .size(16.dp)
                                                .clip(CircleShape)
                                                .background(EmeraldMain),
                                            contentAlignment = Alignment.Center
                                        ) {
                                            Text("✓", color = Color.White, fontSize = 10.sp, fontWeight = FontWeight.Bold)
                                        }
                                        Spacer(Modifier.width(7.dp))
                                        Text(
                                            text = "${primaryDomainPill.first} · 净水无广告直达",
                                            color = Color(0xFF065F46),
                                            fontSize = 12.sp,
                                            fontWeight = FontWeight.SemiBold
                                        )
                                    }
                                }
                            }
                        }
                    }
                } else if (activeCluster != null && !isSearching) {
                    val cl = activeCluster!!
                    val lbl = if (cl.title.equals(cl.domainGroup, ignoreCase = true)) cl.domainGroup else "${cl.domainGroup} · ${cl.title}"
                    item {
                        Surface(
                            color = EmeraldSoft,
                            shape = RoundedCornerShape(14.dp),
                            border = BorderStroke(1.dp, Color(0xFFA7F3D0)),
                            modifier = Modifier.fillMaxWidth()
                        ) {
                            Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                Text("📁 本地空白意图分类已就绪（0 Token）", fontSize = 12.5.sp, color = Color(0xFF065F46), fontWeight = FontWeight.SemiBold)
                                Text("当前分类：「$lbl」", fontSize = 15.sp, fontWeight = FontWeight.Bold, color = Color(0xFF064E3B))
                                Text("• 整理条目：在左上角 ☰ 目录中点任意条目的 ⋮ → 选择「移入『$lbl』」\n• 直接检索：在上方搜索框直接输入具体问题（或「【${cl.domainGroup}】具体问题」），结果将自动归入此分类", fontSize = 12.5.sp, color = Color(0xFF065F46), lineHeight = 18.sp)
                            }
                        }
                    }
                }
            }
        }

        // Bottom Sheet 1: 2-Level Intent Cluster Tree + 0-Token Full-Text Search & Organize Actions
        if (showClusterSheet) {
            val kws = remember(localSearchQuery) {
                localSearchQuery.trim().lowercase().split(Regex("\\s+")).filter { it.isNotEmpty() }
            }
            ModalBottomSheet(
                onDismissRequest = { showClusterSheet = false },
                containerColor = BgCard
            ) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 18.dp, vertical = 6.dp)
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.SpaceBetween
                    ) {
                        Text("AnchorSeek 意图簇", fontSize = 17.sp, fontWeight = FontWeight.Bold, color = TextPrimary)
                        OutlinedButton(
                            onClick = { showCreateClusterDialog = true },
                            shape = RoundedCornerShape(999.dp),
                            border = BorderStroke(1.dp, EmeraldMain),
                            contentPadding = PaddingValues(horizontal = 12.dp, vertical = 3.dp),
                            modifier = Modifier.height(30.dp)
                        ) {
                            Text("+ 新建分类 (0 Token)", fontSize = 11.5.sp, color = Color(0xFF065F46), fontWeight = FontWeight.Bold)
                        }
                    }
                    Spacer(Modifier.height(8.dp))
                    OutlinedTextField(
                        value = localSearchQuery,
                        onValueChange = { localSearchQuery = it },
                        placeholder = { Text("搜索本地库（标题 / 表格 / 步骤 / 信源）...", fontSize = 12.5.sp) },
                        singleLine = true,
                        trailingIcon = {
                            if (localSearchQuery.isNotEmpty()) {
                                TextButton(onClick = { localSearchQuery = "" }) { Text("清空", fontSize = 11.5.sp) }
                            }
                        },
                        modifier = Modifier.fillMaxWidth()
                    )
                    Spacer(Modifier.height(10.dp))

                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .heightIn(max = 380.dp)
                            .verticalScroll(rememberScrollState())
                    ) {
                        tree.forEach { grp ->
                            val filteredPairs = grp.clusters.mapNotNull { (cl, nodes) ->
                                if (kws.isEmpty()) {
                                    cl to nodes
                                } else {
                                    val hitNodes = nodes.filter { nd ->
                                        val blob = "${grp.domainGroup} ${cl.title} ${cl.entitiesJson} ${nd.chapterTitle} ${nd.rawQuery} ${nd.refinedQuery} ${nd.blocksJson}".lowercase()
                                        kws.all { blob.contains(it) }
                                    }
                                    if (hitNodes.isNotEmpty()) cl to hitNodes else null
                                }
                            }
                            if (filteredPairs.isEmpty()) return@forEach

                            Row(
                                modifier = Modifier.fillMaxWidth().padding(vertical = 4.dp),
                                verticalAlignment = Alignment.CenterVertically
                            ) {
                                Text(
                                    text = "▾ 📁 ${grp.domainGroup} (${filteredPairs.sumOf { it.second.size }})",
                                    fontSize = 14.sp,
                                    fontWeight = FontWeight.Bold,
                                    color = TextPrimary,
                                    modifier = Modifier.weight(1f)
                                )
                                if (grp.clusters.size == 1) {
                                    Text(
                                        text = "⋮",
                                        fontSize = 16.sp,
                                        color = TextMuted,
                                        modifier = Modifier
                                            .clickable { orgClusterTarget = grp.clusters.first().first }
                                            .padding(horizontal = 8.dp, vertical = 2.dp)
                                    )
                                }
                            }
                            filteredPairs.forEach { (cl, nodes) ->
                                if (grp.clusters.size > 1) {
                                    Row(
                                        modifier = Modifier.fillMaxWidth().padding(start = 10.dp, top = 2.dp),
                                        verticalAlignment = Alignment.CenterVertically
                                    ) {
                                        Text(cl.title, fontSize = 12.sp, color = TextMuted, modifier = Modifier.weight(1f))
                                        Text(
                                            text = "⋮",
                                            fontSize = 15.sp,
                                            color = TextMuted,
                                            modifier = Modifier
                                                .clickable { orgClusterTarget = cl }
                                                .padding(horizontal = 8.dp, vertical = 2.dp)
                                        )
                                    }
                                }
                                if (nodes.isEmpty() && kws.isEmpty()) {
                                    Row(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .padding(start = 12.dp, top = 2.dp, bottom = 4.dp)
                                            .clip(RoundedCornerShape(8.dp))
                                            .background(if (activeCluster?.id == cl.id && activeNode == null) EmeraldSoft else Color.Transparent)
                                            .clickable {
                                                activeCluster = cl
                                                activeNode = null
                                                queryInput = ""
                                                focusedBranchStepLabel = null
                                                showGreetingPortal = false
                                                showClusterSheet = false
                                            }
                                            .padding(horizontal = 10.dp, vertical = 7.dp),
                                        verticalAlignment = Alignment.CenterVertically
                                    ) {
                                        Text(
                                            text = "└ 空白分类 · 点此检索或将其他条目 ⋮ 移入",
                                            fontSize = 12.5.sp,
                                            color = TextMuted,
                                            modifier = Modifier.weight(1f)
                                        )
                                    }
                                }
                                var chNum = 0
                                nodes.forEach { nd ->
                                    val isBranch = nd.role == "BRANCH" || nd.parentNodeId != null
                                    if (!isBranch) chNum++
                                    val isSelected = nd.id == activeNode?.id
                                    val snippet = remember(kws, nd.id) {
                                        val deepMiss = kws.firstOrNull { !nd.chapterTitle.lowercase().contains(it) }
                                        if (deepMiss == null) "" else {
                                            val idx = nd.blocksJson.lowercase().indexOf(deepMiss)
                                            if (idx < 0) "" else {
                                                val stIdx = (idx - 10).coerceAtLeast(0)
                                                val edIdx = (idx + deepMiss.length + 22).coerceAtMost(nd.blocksJson.length)
                                                "↳ …" + nd.blocksJson.substring(stIdx, edIdx).replace(Regex("""[{}\[\]"]"""), " ").replace(Regex("\\s+"), " ").trim() + "…"
                                            }
                                        }
                                    }
                                    Row(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .padding(start = if (isBranch) 22.dp else 12.dp, top = 2.dp, bottom = 2.dp)
                                            .clip(RoundedCornerShape(8.dp))
                                            .background(if (isSelected) EmeraldSoft else Color.Transparent)
                                            .clickable {
                                                activeCluster = cl
                                                activeNode = nd
                                                queryInput = nd.rawQuery
                                                focusedBranchStepLabel = null
                                                showGreetingPortal = false
                                                showClusterSheet = false
                                            }
                                            .padding(horizontal = 10.dp, vertical = 7.dp),
                                        verticalAlignment = Alignment.CenterVertically
                                    ) {
                                        Column(modifier = Modifier.weight(1f)) {
                                            Text(
                                                text = if (isBranch) "↳ ${nd.chapterTitle}" else "${"%02d".format(chNum)} ${nd.chapterTitle}",
                                                fontSize = 13.5.sp,
                                                color = if (isSelected) Color(0xFF065F46) else TextSecondary,
                                                fontWeight = if (isSelected) FontWeight.Bold else FontWeight.Normal
                                            )
                                            if (snippet.isNotEmpty()) {
                                                Text(snippet, fontSize = 11.sp, color = TextMuted, maxLines = 1)
                                            }
                                        }
                                        if (isSelected) {
                                            Box(
                                                Modifier
                                                    .size(7.dp)
                                                    .clip(CircleShape)
                                                    .background(EmeraldMain)
                                            )
                                        }
                                        Text(
                                            text = "⋮",
                                            fontSize = 15.sp,
                                            color = TextMuted,
                                            modifier = Modifier
                                                .clickable { orgNodeTarget = cl to nd }
                                                .padding(start = 8.dp, end = 4.dp)
                                        )
                                    }
                                }
                            }
                        }
                    }

                    Spacer(Modifier.height(14.dp))
                    OutlinedButton(
                        onClick = {
                            showClusterSheet = false
                            showExploreHubsSheet = true
                        },
                        shape = RoundedCornerShape(999.dp),
                        border = BorderStroke(1.dp, IndigoMain),
                        modifier = Modifier.fillMaxWidth().padding(bottom = 8.dp)
                    ) {
                        Text("探索订阅源 (GitHub 意图库 · 无损增量同步)", color = IndigoMain, fontSize = 13.sp, fontWeight = FontWeight.SemiBold)
                    }
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(bottom = 24.dp),
                        horizontalArrangement = Arrangement.spacedBy(10.dp)
                    ) {
                        OutlinedButton(
                            onClick = {
                                showClusterSheet = false
                                showLanSyncSheet = true
                            },
                            shape = RoundedCornerShape(999.dp),
                            border = BorderStroke(1.dp, BorderMid),
                            modifier = Modifier.weight(1f)
                        ) {
                            Text("局域网配对同步", color = TextPrimary, fontSize = 13.sp)
                        }
                        Button(
                            onClick = {
                                showClusterSheet = false
                                onPickImportFile()
                            },
                            shape = RoundedCornerShape(999.dp),
                            colors = ButtonDefaults.buttonColors(containerColor = EmeraldMain),
                            modifier = Modifier.weight(1f)
                        ) {
                            Text("导入双魂 PDF", color = Color.White, fontSize = 13.sp, fontWeight = FontWeight.Bold)
                        }
                    }
                }
            }
        }

        // Bottom Sheet 2: On-Demand LAN Sync (MulticastLock + X25519 + Manual IP Fallback)
        if (showLanSyncSheet) {
            DisposableEffect(Unit) {
                onDispose { lanSync.stopSession() }
            }
            LanSyncBottomSheet(
                lanSync = lanSync,
                onDismiss = {
                    lanSync.stopSession()
                    providersTick++
                    showLanSyncSheet = false
                },
                onSynced = {
                    providersTick++
                    reloadTree()
                }
            )
        }

        // Bottom Sheet 3: Hardware Keystore API Settings
        if (showSettingsSheet) {
            SettingsBottomSheet(
                vault = vault,
                onDismiss = {
                    providersTick++
                    showSettingsSheet = false
                }
            )
        }

        // Bottom Sheet 4: Decentralized Static Intent Hubs (`AnchorHub/1.0`)
        if (showExploreHubsSheet) {
            ExploreHubsBottomSheet(
                store = store,
                onDismiss = { showExploreHubsSheet = false },
                onSyncedCluster = { cid ->
                    showExploreHubsSheet = false
                    reloadTree(cid)
                }
            )
        }

        if (showCreateClusterDialog) {
            var newGroup by remember { mutableStateOf("") }
            var newTitle by remember { mutableStateOf("") }
            AlertDialog(
                onDismissRequest = { showCreateClusterDialog = false },
                title = { Text("新建本地意图分类（0 Token）", fontSize = 15.5.sp, fontWeight = FontWeight.Bold) },
                text = {
                    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        Text("秒建空白目录（二级课题可留空）；也可直接在顶栏搜「意图 个人健康」秒建。", fontSize = 12.sp, color = TextMuted)
                        OutlinedTextField(value = newGroup, onValueChange = { newGroup = it }, label = { Text("一级分类名（如：个人健康）") }, singleLine = true)
                        OutlinedTextField(value = newTitle, onValueChange = { newTitle = it }, label = { Text("二级课题名（选填）") }, singleLine = true)
                    }
                },
                confirmButton = {
                    Button(
                        onClick = {
                            if (newGroup.isNotBlank()) {
                                val created = store.createEmptyCluster(newGroup, newTitle)
                                showCreateClusterDialog = false
                                showClusterSheet = false
                                showGreetingPortal = false
                                reloadTree(created.id)
                            }
                        },
                        colors = ButtonDefaults.buttonColors(containerColor = EmeraldMain)
                    ) { Text("确认创建") }
                },
                dismissButton = {
                    TextButton(onClick = { showCreateClusterDialog = false }) { Text("取消") }
                }
            )
        }

        if (orgClusterTarget != null) {
            val targetCl = orgClusterTarget!!
            val otherClusters = remember(tree, targetCl.id) {
                tree.flatMap { it.clusters.map { p -> p.first } }.filter { it.id != targetCl.id }
            }
            var editGroup by remember(targetCl.id) { mutableStateOf(targetCl.domainGroup) }
            var editTitle by remember(targetCl.id) { mutableStateOf(targetCl.title) }
            var mergeIntoId by remember(targetCl.id) { mutableStateOf(otherClusters.firstOrNull()?.id.orEmpty()) }

            AlertDialog(
                onDismissRequest = { orgClusterTarget = null },
                title = { Text("整理课题：${targetCl.title}", fontSize = 15.5.sp, fontWeight = FontWeight.Bold) },
                text = {
                    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        OutlinedTextField(value = editGroup, onValueChange = { editGroup = it }, label = { Text("一级分类名") }, singleLine = true)
                        OutlinedTextField(value = editTitle, onValueChange = { editTitle = it }, label = { Text("二级课题名") }, singleLine = true)
                        Button(
                            onClick = {
                                store.renameCluster(targetCl.id, editGroup, editTitle)
                                orgClusterTarget = null
                                reloadTree(targetCl.id)
                            },
                            colors = ButtonDefaults.buttonColors(containerColor = IndigoMain),
                            modifier = Modifier.fillMaxWidth()
                        ) { Text("保存重命名") }

                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
                            OutlinedButton(
                                onClick = {
                                    val nodes = tree.flatMap { it.clusters }.firstOrNull { it.first.id == targetCl.id }?.second.orEmpty()
                                    val md = MarkdownExporter.formatClusterMarkdown(targetCl, nodes)
                                    copyMarkdownToClipboard(md, "已复制整簇「${targetCl.title}」Markdown")
                                    orgClusterTarget = null
                                },
                                modifier = Modifier.weight(1f)
                            ) { Text("📋 复制整簇 MD", fontSize = 11.5.sp) }
                            OutlinedButton(
                                onClick = {
                                    val cid = targetCl.id
                                    orgClusterTarget = null
                                    onExportMarkdown(cid, null)
                                },
                                modifier = Modifier.weight(1f)
                            ) { Text("📝 导出 .md", fontSize = 11.5.sp) }
                        }

                        if (otherClusters.isNotEmpty()) {
                            Text("或将本课题无损并入：", fontSize = 12.sp, color = TextMuted)
                            otherClusters.take(5).forEach { oc ->
                                OutlinedButton(
                                    onClick = {
                                        mergeIntoId = oc.id
                                        store.mergeClusters(targetCl.id, mergeIntoId)
                                        orgClusterTarget = null
                                        reloadTree(mergeIntoId)
                                    },
                                    modifier = Modifier.fillMaxWidth()
                                ) { Text("⇄ 并入「${oc.domainGroup} · ${oc.title}」", fontSize = 12.sp) }
                            }
                        }
                        TextButton(
                            onClick = {
                                store.softDeleteCluster(targetCl.id)
                                orgClusterTarget = null
                                reloadTree()
                            },
                            modifier = Modifier.fillMaxWidth()
                        ) { Text("🗑 删除整簇", color = FatalBadge) }
                    }
                },
                confirmButton = {
                    TextButton(onClick = { orgClusterTarget = null }) { Text("取消") }
                }
            )
        }

        if (orgNodeTarget != null) {
            val (srcCl, nd) = orgNodeTarget!!
            val otherClusters = remember(tree, srcCl.id) {
                tree.flatMap { it.clusters.map { p -> p.first } }.filter { it.id != srcCl.id }
            }
            var editNodeTitle by remember(nd.id) { mutableStateOf(nd.chapterTitle) }
            var splitGroup by remember(nd.id) { mutableStateOf(srcCl.domainGroup) }
            var splitTitle by remember(nd.id) { mutableStateOf(nd.chapterTitle) }

            AlertDialog(
                onDismissRequest = { orgNodeTarget = null },
                title = { Text("整理条目：${nd.chapterTitle}", fontSize = 15.sp, fontWeight = FontWeight.Bold) },
                text = {
                    Column(
                        modifier = Modifier.verticalScroll(rememberScrollState()),
                        verticalArrangement = Arrangement.spacedBy(8.dp)
                    ) {
                        OutlinedTextField(value = editNodeTitle, onValueChange = { editNodeTitle = it }, label = { Text("条目标题（单独改名）") }, singleLine = true)
                        Button(
                            onClick = {
                                if (editNodeTitle.isNotBlank()) {
                                    store.renameNode(nd.id, editNodeTitle)
                                    orgNodeTarget = null
                                    reloadTree(selectClusterId = srcCl.id, selectNodeId = nd.id)
                                }
                            },
                            colors = ButtonDefaults.buttonColors(containerColor = IndigoMain),
                            modifier = Modifier.fillMaxWidth()
                        ) { Text("✎ 保存条目重命名") }

                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
                            OutlinedButton(
                                onClick = {
                                    val md = MarkdownExporter.formatNodeMarkdown(srcCl.domainGroup, srcCl.title, nd, topLevel = true)
                                    copyMarkdownToClipboard(md, "已复制「${nd.chapterTitle.take(14)}」Markdown")
                                    orgNodeTarget = null
                                },
                                modifier = Modifier.weight(1f)
                            ) { Text("📋 复制本条 MD", fontSize = 11.5.sp) }
                            OutlinedButton(
                                onClick = {
                                    val cid = srcCl.id
                                    val nid = nd.id
                                    orgNodeTarget = null
                                    onExportMarkdown(cid, nid)
                                },
                                modifier = Modifier.weight(1f)
                            ) { Text("📝 导出 .md", fontSize = 11.5.sp) }
                        }

                        HorizontalDivider(color = BorderLight)
                        OutlinedTextField(value = splitGroup, onValueChange = { splitGroup = it }, label = { Text("拆出所属分类") }, singleLine = true)
                        OutlinedTextField(value = splitTitle, onValueChange = { splitTitle = it }, label = { Text("拆出新课题名") }, singleLine = true)
                        Button(
                            onClick = {
                                val newCid = store.splitNodeToNewCluster(nd.id, splitGroup, splitTitle)
                                orgNodeTarget = null
                                reloadTree(newCid)
                            },
                            colors = ButtonDefaults.buttonColors(containerColor = EmeraldMain),
                            modifier = Modifier.fillMaxWidth()
                        ) { Text("⑂ 拆出为并列 / 独立新课题") }

                        if (otherClusters.isNotEmpty()) {
                            Text("或移动到现有课题：", fontSize = 12.sp, color = TextMuted)
                            otherClusters.take(5).forEach { oc ->
                                OutlinedButton(
                                    onClick = {
                                        store.moveNodeToCluster(nd.id, oc.id)
                                        orgNodeTarget = null
                                        reloadTree(oc.id)
                                    },
                                    modifier = Modifier.fillMaxWidth()
                                ) { Text("⇥ 移入「${oc.domainGroup} · ${oc.title}」", fontSize = 12.sp) }
                            }
                        }
                        TextButton(
                            onClick = {
                                store.softDeleteNode(nd.id)
                                orgNodeTarget = null
                                reloadTree()
                            },
                            modifier = Modifier.fillMaxWidth()
                        ) { Text("🗑 删除此条目", color = FatalBadge) }
                    }
                },
                confirmButton = {
                    TextButton(onClick = { orgNodeTarget = null }) { Text("取消") }
                }
            )
        }

        // Class-A Conflict Evidence Dialog
        if (conflictEvidenceDialog != null) {
            val diffs = conflictEvidenceDialog!!
            AlertDialog(
                onDismissRequest = { conflictEvidenceDialog = null },
                title = { Text("🔍 多模型分歧来源依据", fontSize = 16.sp, fontWeight = FontWeight.Bold) },
                text = {
                    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        for (i in 0 until diffs.length()) {
                            val d = diffs.getJSONObject(i)
                            Surface(color = BgCanvas, shape = RoundedCornerShape(8.dp)) {
                                Column(Modifier.padding(10.dp)) {
                                    Text("${d.optString("m")}：${d.optString("v")}", fontWeight = FontWeight.Bold, color = FatalBadge)
                                    val q = d.optString("quote")
                                    if (q.isNotBlank()) Text("“$q”", fontSize = 12.sp, color = TextSecondary)
                                }
                            }
                        }
                    }
                },
                confirmButton = {
                    TextButton(onClick = { conflictEvidenceDialog = null }) { Text("关闭") }
                }
            )
        }
    }
}

@Composable
private fun QuickVerdictCard(blk: JSONObject) {
    val title = blk.optString("title").ifBlank { "核心定论" }
    val summary = blk.optString("summary")
    val facts = blk.optJSONArray("facts") ?: JSONArray()

    Surface(
        color = BgCard,
        shape = RoundedCornerShape(14.dp),
        border = BorderStroke(1.dp, BorderLight),
        modifier = Modifier.fillMaxWidth()
    ) {
        Column(Modifier.padding(15.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text("📌 $title", fontSize = 12.5.sp, color = TextMuted, fontWeight = FontWeight.SemiBold)
            if (summary.isNotBlank()) {
                Text(summary, fontSize = 14.5.sp, fontWeight = FontWeight.Bold, color = TextPrimary, lineHeight = 21.sp)
            }
            if (facts.length() > 0) {
                Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    for (i in 0 until facts.length()) {
                        val f = facts.optJSONObject(i) ?: continue
                        val k = f.optString("k")
                        val v = f.optString("v")
                        if (k.isBlank() && v.isBlank()) continue
                        Surface(
                            color = BgCanvas,
                            shape = RoundedCornerShape(8.dp),
                            border = BorderStroke(1.dp, BorderLight),
                            modifier = Modifier.fillMaxWidth()
                        ) {
                            Text(
                                text = if (k.isNotBlank() && v.isNotBlank()) "$k：$v" else k.ifBlank { v },
                                fontSize = 12.3.sp,
                                color = TextSecondary,
                                lineHeight = 18.sp,
                                modifier = Modifier.padding(horizontal = 10.dp, vertical = 6.dp)
                            )
                        }
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun StepPlaybookAndBranchCard(
    blk: JSONObject,
    checkedSteps: Set<Int>,
    onToggleStep: (Int) -> Unit,
    onFocusStepBranch: (String) -> Unit
) {
    val steps = blk.optJSONArray("steps") ?: JSONArray()
    val pitfalls = blk.optJSONArray("pitfalls") ?: JSONArray()
    val hasSteps = steps.length() > 0
    val rawTitle = blk.optString("title").trim()
    val cardTitle = when {
        hasSteps -> rawTitle.ifBlank { "主线步骤" }
        rawTitle.isNotBlank() && rawTitle != "主线步骤" -> rawTitle
        else -> "避坑指南与常见问题"
    }

    Surface(
        color = BgCard,
        shape = RoundedCornerShape(16.dp),
        border = BorderStroke(1.dp, BorderLight),
        modifier = Modifier.fillMaxWidth()
    ) {
        Column(Modifier.padding(16.dp)) {
            Text(
                text = cardTitle,
                fontSize = 15.sp,
                fontWeight = FontWeight.Bold,
                color = TextPrimary
            )
            Spacer(Modifier.height(10.dp))

            for (i in 0 until steps.length()) {
                val st = steps.optJSONObject(i) ?: continue
                val no = st.optInt("no", i + 1)
                val stepName = st.optString("name")
                val act = st.optString("act")
                if (stepName.isBlank() && act.isBlank()) continue
                val isChecked = no in checkedSteps
                val isActiveStep = !isChecked && (i == 0 || (no - 1) in checkedSteps)

                Surface(
                    color = if (isActiveStep) BgCard else Color.Transparent,
                    shape = RoundedCornerShape(10.dp),
                    border = if (isActiveStep) BorderStroke(1.2.dp, BorderMid) else null,
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(vertical = 3.dp)
                ) {
                    Column(Modifier.padding(horizontal = 10.dp, vertical = 9.dp)) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Box(
                                modifier = Modifier
                                    .size(20.dp)
                                    .clip(CircleShape)
                                    .background(if (isChecked) EmeraldMain else if (isActiveStep) EmeraldSoft else BgCanvas)
                                    .border(1.dp, if (isChecked || isActiveStep) EmeraldMain else BorderMid, CircleShape)
                                    .clickable { onToggleStep(no) },
                                contentAlignment = Alignment.Center
                            ) {
                                if (isChecked) {
                                    Text("✓", color = Color.White, fontSize = 11.sp, fontWeight = FontWeight.Bold)
                                } else if (isActiveStep) {
                                    Box(Modifier.size(8.dp).clip(CircleShape).background(EmeraldMain))
                                }
                            }
                            Spacer(Modifier.width(10.dp))
                            Text(
                                text = "$no. ${stepName.ifBlank { "步骤 $no" }}",
                                fontSize = 13.8.sp,
                                fontWeight = FontWeight.Bold,
                                color = TextPrimary,
                                modifier = Modifier.weight(1f)
                            )
                            Text(
                                text = "↳ 排障",
                                fontSize = 11.sp,
                                color = IndigoMain,
                                modifier = Modifier
                                    .clickable { onFocusStepBranch("步骤 $no · ${stepName.ifBlank { act.take(12) }}") }
                                    .padding(4.dp)
                            )
                        }
                        if (act.isNotBlank()) {
                            Text(
                                text = act,
                                fontSize = 12.5.sp,
                                color = TextSecondary,
                                lineHeight = 18.sp,
                                modifier = Modifier.padding(start = 30.dp, top = 4.dp)
                            )
                        }
                        val paramsArr = st.optJSONArray("params")
                        if (paramsArr != null && paramsArr.length() > 0) {
                            FlowRow(
                                modifier = Modifier.padding(start = 30.dp, top = 6.dp),
                                horizontalArrangement = Arrangement.spacedBy(6.dp),
                                verticalArrangement = Arrangement.spacedBy(4.dp)
                            ) {
                                for (pIdx in 0 until paramsArr.length()) {
                                    val pv = paramsArr.optString(pIdx).trim()
                                    if (pv.isEmpty()) continue
                                    Surface(
                                        color = BgCanvas,
                                        shape = RoundedCornerShape(6.dp),
                                        border = BorderStroke(1.dp, BorderLight)
                                    ) {
                                        Text(
                                            text = pv,
                                            fontSize = 11.sp,
                                            color = TextSecondary,
                                            fontWeight = FontWeight.Medium,
                                            modifier = Modifier.padding(horizontal = 7.dp, vertical = 2.dp)
                                        )
                                    }
                                }
                            }
                        }
                    }
                }
            }

            if (pitfalls.length() > 0) {
                if (hasSteps) Spacer(Modifier.height(10.dp))
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(start = if (hasSteps) 12.dp else 0.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp)
                ) {
                    if (hasSteps) {
                        Text(
                            text = "↳ 避坑指南与常见问题",
                            fontSize = 12.5.sp,
                            fontWeight = FontWeight.Bold,
                            color = TextPrimary
                        )
                    }
                    for (pIdx in 0 until pitfalls.length()) {
                        val pf = pitfalls.optJSONObject(pIdx) ?: continue
                        val q = pf.optString("q").trim()
                        val a = pf.optString("a").trim()
                        if (q.isEmpty() && a.isEmpty()) continue

                        val lvl = pf.optString("level", "TIP").uppercase()
                        val (bg, bd, badgeBg, badgeText) = when (lvl) {
                            "FATAL" -> listOf(FatalBg, FatalBorder, FatalBadge, "必避大坑")
                            "DESYNC" -> listOf(DesyncBg, DesyncBorder, DesyncBadge, "常见翻车")
                            else -> listOf(TipBg, BorderLight, TipBadge, "实用贴士")
                        }
                        Surface(
                            color = bg as Color,
                            shape = RoundedCornerShape(10.dp),
                            border = BorderStroke(1.dp, bd as Color),
                            modifier = Modifier.fillMaxWidth()
                        ) {
                            Column(Modifier.padding(11.dp)) {
                                if (q.isNotEmpty() && a.isNotEmpty()) {
                                    Row(verticalAlignment = Alignment.CenterVertically) {
                                        Box(
                                            modifier = Modifier
                                                .clip(RoundedCornerShape(4.dp))
                                                .background(badgeBg as Color)
                                                .padding(horizontal = 6.dp, vertical = 2.dp)
                                        ) {
                                            Text(badgeText as String, color = Color.White, fontSize = 10.5.sp, fontWeight = FontWeight.Bold)
                                        }
                                        Spacer(Modifier.width(7.dp))
                                        Text(q, fontSize = 12.8.sp, fontWeight = FontWeight.Bold, color = TextPrimary)
                                    }
                                    Spacer(Modifier.height(4.dp))
                                    Text(a, fontSize = 12.3.sp, color = TextSecondary, lineHeight = 18.sp)
                                } else {
                                    Row(verticalAlignment = Alignment.Top) {
                                        Box(
                                            modifier = Modifier
                                                .padding(top = 1.dp)
                                                .clip(RoundedCornerShape(4.dp))
                                                .background(badgeBg as Color)
                                                .padding(horizontal = 6.dp, vertical = 2.dp)
                                        ) {
                                            Text(badgeText as String, color = Color.White, fontSize = 10.5.sp, fontWeight = FontWeight.Bold)
                                        }
                                        Spacer(Modifier.width(7.dp))
                                        Text(q.ifEmpty { a }, fontSize = 12.5.sp, color = TextPrimary, lineHeight = 18.sp)
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun ComparisonMatrixCard(blk: JSONObject, onShowConflictDiff: (JSONArray) -> Unit) {
    val cols = blk.optJSONArray("cols") ?: JSONArray()
    val rows = blk.optJSONArray("rows") ?: JSONArray()

    Surface(
        color = BgCard,
        shape = RoundedCornerShape(14.dp),
        border = BorderStroke(1.dp, BorderLight),
        modifier = Modifier.fillMaxWidth()
    ) {
        Column(Modifier.padding(15.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Text(blk.optString("title", "方案与参数横向对比"), fontSize = 15.sp, fontWeight = FontWeight.Bold, color = TextPrimary)
            for (rIdx in 0 until rows.length()) {
                val r = rows.optJSONObject(rIdx) ?: continue
                val cells = r.optJSONObject("cells") ?: JSONObject()
                val firstColKey = cols.optString(0)
                val firstRaw = if (firstColKey.isNotEmpty()) cells.opt(firstColKey) else null
                val rowHeading = when (firstRaw) {
                    is JSONObject -> firstRaw.optString("val").ifBlank { r.optString("entity") }
                    null, JSONObject.NULL -> r.optString("entity")
                    else -> firstRaw.toString().ifBlank { r.optString("entity") }
                }
                Surface(color = BgCanvas, shape = RoundedCornerShape(10.dp), border = BorderStroke(1.dp, BorderLight), modifier = Modifier.fillMaxWidth()) {
                    Column(Modifier.padding(11.dp), verticalArrangement = Arrangement.spacedBy(5.dp)) {
                        Text(rowHeading, fontWeight = FontWeight.Bold, fontSize = 14.sp, color = TextPrimary)
                        for (cIdx in 1 until cols.length()) {
                            val col = cols.getString(cIdx)
                            val rawCell = cells.opt(col)
                            val cellObj = rawCell as? JSONObject
                            val diff = cellObj?.optJSONArray("diff")
                            if (diff != null && diff.length() > 0) {
                                val txt = (0 until diff.length()).joinToString(" vs ") {
                                    val d = diff.getJSONObject(it)
                                    "${d.optString("m")}: ${d.optString("v")}"
                                }
                                Surface(
                                    color = FatalBg,
                                    shape = RoundedCornerShape(6.dp),
                                    border = BorderStroke(1.dp, FatalBorder),
                                    modifier = Modifier.clickable { onShowConflictDiff(diff) }
                                ) {
                                    Text(
                                        text = "$col 分歧 · $txt",
                                        color = FatalBadge,
                                        fontSize = 12.sp,
                                        fontWeight = FontWeight.SemiBold,
                                        modifier = Modifier.padding(horizontal = 8.dp, vertical = 4.dp)
                                    )
                                }
                            } else {
                                val scalarVal = when {
                                    cellObj != null -> cellObj.optString("val")
                                    rawCell != null && rawCell !== JSONObject.NULL -> rawCell.toString()
                                    (col == "官网" || col.equals("url", ignoreCase = true)) -> r.optString("url")
                                    else -> ""
                                }
                                if (scalarVal.isNotEmpty()) {
                                    Text("$col：$scalarVal", fontSize = 12.5.sp, color = TextSecondary, lineHeight = 18.sp)
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun LanSyncBottomSheet(
    lanSync: LanSyncEngine,
    onDismiss: () -> Unit,
    onSynced: () -> Unit
) {
    val scope = rememberCoroutineScope()
    var password by remember { mutableStateOf("") }
    var manualAddr by remember { mutableStateOf("") }
    var listening by remember { mutableStateOf(false) }
    var forceClone by remember { mutableStateOf(false) }
    var peersTick by remember { mutableIntStateOf(0) }
    var status by remember { mutableStateOf("") }

    ModalBottomSheet(onDismissRequest = onDismiss, containerColor = BgCard) {
        Column(Modifier.padding(horizontal = 18.dp, vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Text("双端局域网直连加密同步", fontSize = 16.5.sp, fontWeight = FontWeight.Bold)
            Text(
                "本面板开启时自动申请 MulticastLock 扫描桌面端；X25519 + AES-256-GCM 双向校验，连续 3 次错密自动熔断关闭端口。",
                fontSize = 12.sp,
                color = TextMuted
            )
            OutlinedTextField(
                value = password,
                onValueChange = { password = it },
                label = { Text("双端一致的同步口令") },
                visualTransformation = PasswordVisualTransformation(),
                singleLine = true,
                modifier = Modifier.fillMaxWidth()
            )
            Button(
                onClick = {
                    if (listening) {
                        lanSync.stopSession()
                        listening = false
                    } else if (password.isNotBlank()) {
                        lanSync.startOnDemandSession(scope, password) { peersTick++ }
                        listening = true
                    }
                },
                colors = ButtonDefaults.buttonColors(containerColor = if (listening) FatalBadge else EmeraldMain),
                modifier = Modifier.fillMaxWidth()
            ) {
                Text(if (listening) "停止监听并释放 MulticastLock" else "开启等待发现与自动扫描")
            }

            if (listening) {
                val ips = lanSync.localLanIps().joinToString(" / ").ifEmpty { "本机 Wi-Fi" }
                Text("本机临时地址：$ips : ${lanSync.listeningPort}", fontSize = 12.5.sp, color = EmeraldMain, fontWeight = FontWeight.Bold)
            }

            val peerList = remember(peersTick, listening) { lanSync.peers.values.toList() }
            if (lanSync.fused.get()) {
                Text("⚠ 连续 3 次口令错误，当前临时端口已自动熔断销毁！", color = FatalBadge, fontWeight = FontWeight.Bold)
            } else {
                peerList.forEach { p ->
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(8.dp))
                            .background(BgCanvas)
                            .clickable {
                                manualAddr = "${p.ip}:${p.tcpPort}"
                                scope.launch {
                                    status = runCatching { lanSync.connectAndSync(manualAddr, password, forceClone) }
                                        .onSuccess { onSynced() }
                                        .getOrElse { "失败：${it.message}" }
                                }
                            }
                            .padding(10.dp),
                        horizontalArrangement = Arrangement.SpaceBetween
                    ) {
                        Text("${p.deviceName} (${p.platform})", fontWeight = FontWeight.SemiBold)
                        Text("${p.ip}:${p.tcpPort}", color = IndigoMain, fontSize = 12.5.sp)
                    }
                }
            }

            OutlinedTextField(
                value = manualAddr,
                onValueChange = { manualAddr = it },
                label = { Text("手动输入对端 IP:端口 兜底直连") },
                singleLine = true,
                modifier = Modifier.fillMaxWidth()
            )
            Row(verticalAlignment = Alignment.CenterVertically) {
                Checkbox(checked = forceClone, onCheckedChange = { forceClone = it })
                Text("强制以本机数据克隆覆盖对端", fontSize = 12.5.sp)
                Spacer(Modifier.weight(1f))
                Button(
                    onClick = {
                        scope.launch {
                            status = runCatching { lanSync.connectAndSync(manualAddr, password, forceClone) }
                                .onSuccess { onSynced() }
                                .getOrElse { "同步失败：${it.message}" }
                        }
                    },
                    colors = ButtonDefaults.buttonColors(containerColor = IndigoMain)
                ) {
                    Text("直连同步")
                }
            }
            if (status.isNotBlank()) {
                Text(status, fontSize = 12.5.sp, fontWeight = FontWeight.Bold, color = IndigoMain)
            }
            Spacer(Modifier.height(18.dp))
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun SettingsBottomSheet(vault: AndroidKeystoreVault, onDismiss: () -> Unit) {
    var list by remember { mutableStateOf(vault.loadProviders()) }

    ModalBottomSheet(onDismissRequest = onDismiss, containerColor = BgCard) {
        LazyColumn(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 18.dp),
            contentPadding = PaddingValues(bottom = 28.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp)
        ) {
            item {
                Text("官方接口与免费算力配置（Android Keystore 硬件加密）", fontSize = 15.5.sp, fontWeight = FontWeight.Bold)
            }
            items(list.size) { idx ->
                val p = list[idx]
                Surface(color = BgCanvas, shape = RoundedCornerShape(10.dp), border = BorderStroke(1.dp, BorderLight)) {
                    Column(Modifier.padding(10.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Checkbox(
                                checked = p.enabled,
                                onCheckedChange = { chk ->
                                    list = list.toMutableList().also { it[idx] = p.copy(enabled = chk, updatedAtMs = System.currentTimeMillis()) }
                                }
                            )
                            Text(p.displayName, fontWeight = FontWeight.Bold, fontSize = 13.5.sp, modifier = Modifier.weight(1f))
                            RadioButton(
                                selected = p.isAdjudicator,
                                onClick = {
                                    list = list.mapIndexed { i, item -> item.copy(isAdjudicator = i == idx) }
                                }
                            )
                            Text("裁判", fontSize = 11.5.sp, color = TextMuted)
                        }
                        OutlinedTextField(
                            value = p.modelId,
                            onValueChange = { m ->
                                list = list.toMutableList().also { it[idx] = p.copy(modelId = m, updatedAtMs = System.currentTimeMillis()) }
                            },
                            label = { Text("模型 ID") },
                            singleLine = true,
                            modifier = Modifier.fillMaxWidth()
                        )
                        OutlinedTextField(
                            value = p.officialUrl,
                            onValueChange = { u ->
                                list = list.toMutableList().also { it[idx] = p.copy(officialUrl = u, updatedAtMs = System.currentTimeMillis()) }
                            },
                            label = { Text("接口地址 (Base/Endpoint URL)") },
                            singleLine = true,
                            modifier = Modifier.fillMaxWidth()
                        )
                        OutlinedTextField(
                            value = p.effectiveTimeoutSec().toString(),
                            onValueChange = { ts ->
                                val parsed = ts.filter { it.isDigit() }.toIntOrNull() ?: 180
                                list = list.toMutableList().also { it[idx] = p.copy(timeoutSec = parsed.coerceIn(30, 600), updatedAtMs = System.currentTimeMillis()) }
                            },
                            label = { Text("单轮超时上限 (秒，30~600，旗舰模型建议300~600)") },
                            singleLine = true,
                            modifier = Modifier.fillMaxWidth()
                        )
                        if (p.providerId != "ollama") {
                            OutlinedTextField(
                                value = p.apiKey,
                                onValueChange = { k ->
                                    list = list.toMutableList().also { it[idx] = p.copy(apiKey = k, updatedAtMs = System.currentTimeMillis()) }
                                },
                                label = { Text("官方 API Key") },
                                visualTransformation = PasswordVisualTransformation(),
                                singleLine = true,
                                modifier = Modifier.fillMaxWidth()
                            )
                        }
                    }
                }
            }
            item {
                Button(
                    onClick = {
                        vault.saveProviders(list)
                        onDismiss()
                    },
                    colors = ButtonDefaults.buttonColors(containerColor = IndigoMain),
                    modifier = Modifier.fillMaxWidth()
                ) {
                    Text("加密保存至 Android Keystore")
                }
            }
        }
    }
}

private fun fetchUrlBytesSafe(targetUrl: String, maxBytes: Int = 8 * 1024 * 1024): ByteArray {
    val parsed = URI(targetUrl.trim())
    val scheme = parsed.scheme?.lowercase().orEmpty()
    require(scheme == "http" || scheme == "https") { "仅支持 http/https 链接" }
    val host = parsed.host?.lowercase().orEmpty()
    require(host.isNotEmpty() && host != "localhost" && !host.endsWith(".local")) { "已拦截本地保留主机地址" }
    val conn = (URL(parsed.toString()).openConnection() as HttpURLConnection).apply {
        connectTimeout = 10_000
        readTimeout = 15_000
        requestMethod = "GET"
        setRequestProperty("Accept", "application/json, text/plain;q=0.9, */*;q=0.5")
    }
    try {
        val code = conn.responseCode
        require(code in 200..299) { "远端返回 HTTP $code" }
        val raw = conn.inputStream.use { it.readBytes() }
        require(raw.size <= maxBytes) { "远端文件超过 8 MiB 安全上限" }
        return raw
    } finally {
        conn.disconnect()
    }
}

private fun sha256Hex(bytes: ByteArray): String {
    val digest = MessageDigest.getInstance("SHA-256").digest(bytes)
    return digest.joinToString("") { "%02x".format(it) }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun ExploreHubsBottomSheet(
    store: NativeSqliteStore,
    onDismiss: () -> Unit,
    onSyncedCluster: (String) -> Unit
) {
    val scope = rememberCoroutineScope()
    var hubs by remember { mutableStateOf(store.listTrustedHubs()) }
    var inputUrl by remember { mutableStateOf("") }
    var filterKw by remember { mutableStateOf("") }
    var msg by remember { mutableStateOf("") }

    ModalBottomSheet(onDismissRequest = onDismiss, containerColor = BgCard) {
        LazyColumn(
            modifier = Modifier.fillMaxWidth().padding(horizontal = 18.dp),
            contentPadding = PaddingValues(bottom = 28.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp)
        ) {
            item {
                Text("探索订阅源 (GitHub 静态意图库)", fontSize = 16.5.sp, fontWeight = FontWeight.Bold, color = TextPrimary)
                Text(
                    "零中心服务器静态协议 (AnchorHub/1.0)：支持 SHA-256 校验与保留本地排障追问及打勾进度的无损增量同步。",
                    fontSize = 12.sp,
                    color = TextMuted
                )
            }
            item {
                OutlinedTextField(
                    value = inputUrl,
                    onValueChange = { inputUrl = it },
                    label = { Text("粘贴 GitHub Raw / Pages 的 index.json 链接") },
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth()
                )
                Spacer(Modifier.height(6.dp))
                Button(
                    onClick = {
                        val u = inputUrl.trim()
                        if (u.isEmpty()) return@Button
                        scope.launch {
                            msg = "正在拉取并校验订阅索引..."
                            runCatching {
                                withContext(Dispatchers.IO) {
                                    val raw = fetchUrlBytesSafe(u)
                                    val idx = JSONObject(String(raw, Charsets.UTF_8))
                                    require(idx.optString("schema") == "AnchorHub/1.0") { "协议不匹配：非 AnchorHub/1.0 index.json" }
                                    val title = idx.optString("hub_title").trim()
                                    require(title.isNotEmpty()) { "订阅源缺少 hub_title" }
                                    val hid = idx.optString("hub_id").trim().ifEmpty { "hub_" + sha256Hex(u.toByteArray()).take(16) }
                                    store.upsertTrustedHub(
                                        TrustedHubRecord(
                                            hubId = hid,
                                            indexUrl = u,
                                            hubTitle = title,
                                            maintainer = idx.optString("maintainer"),
                                            description = idx.optString("description"),
                                            homeUrl = idx.optString("home_url"),
                                            cachedIndexJson = idx.toString()
                                        )
                                    )
                                    title
                                }
                            }.onSuccess { title ->
                                hubs = store.listTrustedHubs()
                                inputUrl = ""
                                msg = "✓ 已订阅「$title」"
                            }.onFailure { err ->
                                msg = "订阅失败：${err.message}"
                            }
                        }
                    },
                    colors = ButtonDefaults.buttonColors(containerColor = IndigoMain),
                    modifier = Modifier.fillMaxWidth()
                ) {
                    Text("添加订阅源")
                }
                if (msg.isNotEmpty()) {
                    Spacer(Modifier.height(4.dp))
                    Text(msg, fontSize = 12.5.sp, color = IndigoMain, fontWeight = FontWeight.SemiBold)
                }
            }
            if (hubs.isNotEmpty()) {
                item {
                    OutlinedTextField(
                        value = filterKw,
                        onValueChange = { filterKw = it },
                        placeholder = { Text("筛选订阅源内的攻略标题或分类...", fontSize = 12.5.sp) },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth()
                    )
                }
            }
            hubs.forEach { hub ->
                val idxObj = runCatching { JSONObject(hub.cachedIndexJson) }.getOrDefault(JSONObject())
                val packsArr = idxObj.optJSONArray("packs") ?: JSONArray()
                item {
                    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth()) {
                        Text("📦 ${hub.hubTitle}", fontWeight = FontWeight.Bold, fontSize = 14.sp, modifier = Modifier.weight(1f))
                        TextButton(onClick = {
                            store.deleteTrustedHub(hub.hubId)
                            hubs = store.listTrustedHubs()
                        }) { Text("退订", fontSize = 12.sp, color = FatalBadge) }
                    }
                }
                for (i in 0 until packsArr.length()) {
                    val pk = packsArr.optJSONObject(i) ?: continue
                    val title = pk.optString("cluster_title")
                    val grp = pk.optString("domain_group", "社区精选")
                    val summary = pk.optString("summary")
                    val blob = "$grp $title $summary".lowercase()
                    if (filterKw.isNotBlank() && !blob.contains(filterKw.trim().lowercase())) continue
                    item {
                        Surface(color = BgCanvas, shape = RoundedCornerShape(10.dp), border = BorderStroke(1.dp, BorderLight)) {
                            Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(5.dp)) {
                                Text("$grp · $title", fontWeight = FontWeight.Bold, fontSize = 13.8.sp, color = TextPrimary)
                                if (summary.isNotBlank()) Text(summary, fontSize = 12.2.sp, color = TextSecondary, maxLines = 2)
                                Button(
                                    onClick = {
                                        scope.launch {
                                            msg = "正在拉取并校验「$title」..."
                                            runCatching {
                                                withContext(Dispatchers.IO) {
                                                    val resolvedUrl = URI(hub.indexUrl).resolve(pk.optString("pack_url")).toString()
                                                    val raw = fetchUrlBytesSafe(resolvedUrl)
                                                    val wantSha = pk.optString("sha256").trim().removePrefix("sha256:")
                                                    if (wantSha.isNotEmpty()) {
                                                        val gotSha = sha256Hex(raw)
                                                        require(gotSha.equals(wantSha, ignoreCase = true)) { "SHA-256 校验未通过，已拦截导入" }
                                                    }
                                                    val packJson = JSONObject(String(raw, Charsets.UTF_8))
                                                    store.syncImportedAnchorPack(packJson, pk.optLong("updated_at_ms"))
                                                }
                                            }.onSuccess { cid ->
                                                onSyncedCluster(cid)
                                            }.onFailure { err ->
                                                msg = "拉取失败：${err.message}"
                                            }
                                        }
                                    },
                                    colors = ButtonDefaults.buttonColors(containerColor = EmeraldMain),
                                    modifier = Modifier.fillMaxWidth()
                                ) {
                                    Text("⬇ 拉取 / 无损增量同步到本地", fontSize = 12.5.sp)
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}
