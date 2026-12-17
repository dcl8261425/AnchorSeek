// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package com.anchorseek.app

import android.content.Intent
import android.net.Uri
import android.os.Bundle
import android.widget.Toast
import androidx.activity.ComponentActivity
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.compose.setContent
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.core.content.FileProvider
import com.anchorseek.app.data.AndroidKeystoreVault
import com.anchorseek.app.data.DualSoulPdfManager
import com.anchorseek.app.data.MarkdownExporter
import com.anchorseek.app.data.LanSyncEngine
import com.anchorseek.app.data.MultiModelEngine
import com.anchorseek.app.data.NativeSqliteStore
import com.anchorseek.app.ui.AnchorSeekMobileApp
import org.json.JSONObject
import java.io.File

class MainActivity : ComponentActivity() {
    private lateinit var store: NativeSqliteStore
    private lateinit var vault: AndroidKeystoreVault
    private lateinit var engine: MultiModelEngine
    private lateinit var lanSync: LanSyncEngine

    private var externalSearchTrigger by mutableStateOf<String?>(null)
    private var openDrawerTrigger by mutableStateOf(false)
    private var openClusterIdTrigger by mutableStateOf<String?>(null)
    private var refreshTick by mutableIntStateOf(0)

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        store = NativeSqliteStore(applicationContext)
        vault = AndroidKeystoreVault(applicationContext)
        engine = MultiModelEngine(store, vault)
        lanSync = LanSyncEngine(applicationContext, store, vault)

        consumeIntent(intent)

        setContent {
            val importPicker = rememberLauncherForActivityResult(
                contract = ActivityResultContracts.OpenDocument()
            ) { uri: Uri? ->
                if (uri != null) {
                    runCatching {
                        val bytes = contentResolver.openInputStream(uri)?.use { it.readBytes() }
                            ?: error("读取失败")
                        val pack = if (bytes.size >= 5 && String(bytes, 0, 5, Charsets.ISO_8859_1) == "%PDF-") {
                            DualSoulPdfManager.extractAnchorPackFromPdfBytes(bytes)
                        } else {
                            JSONObject(String(bytes, Charsets.UTF_8))
                        }
                        val cid = store.importAnchorPackJson(pack)
                        openClusterIdTrigger = cid
                        refreshTick++
                        Toast.makeText(this, "✓ 导入成功：${pack.optString("cluster_title")}", Toast.LENGTH_SHORT).show()
                    }.onFailure {
                        Toast.makeText(this, "导入失败：${it.message}", Toast.LENGTH_LONG).show()
                    }
                }
            }

            LaunchedEffect(refreshTick) {}

            AnchorSeekMobileApp(
                store = store,
                vault = vault,
                engine = engine,
                lanSync = lanSync,
                externalQuery = externalSearchTrigger,
                onConsumedExternalQuery = { externalSearchTrigger = null },
                openDrawerInitially = openDrawerTrigger,
                onConsumedDrawerTrigger = { openDrawerTrigger = false },
                targetClusterId = openClusterIdTrigger,
                onConsumedTargetCluster = { openClusterIdTrigger = null },
                refreshTick = refreshTick,
                onPickImportFile = { importPicker.launch(arrayOf("application/pdf", "application/json", "*/*")) },
                onExportDualSoulPdf = { clusterId -> exportAndShareDualSoulPdf(clusterId) },
                onExportMarkdown = { clusterId, nodeId -> exportAndShareMarkdown(clusterId, nodeId) }
            )
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        consumeIntent(intent)
    }

    override fun onDestroy() {
        lanSync.stopSession()
        super.onDestroy()
    }

    private fun consumeIntent(i: Intent?) {
        if (i == null) return
        i.getStringExtra("EXTERNAL_SEARCH_QUERY")?.takeIf { it.isNotBlank() }?.let {
            externalSearchTrigger = it
        }
        if (i.getBooleanExtra("OPEN_CLUSTER_DRAWER", false)) {
            openDrawerTrigger = true
        }
        i.getStringExtra("OPEN_CLUSTER_ID")?.takeIf { it.isNotBlank() }?.let {
            openClusterIdTrigger = it
        }
    }

    private fun exportAndShareDualSoulPdf(clusterId: String) {
        runCatching {
            val pack = store.exportSanitizedAnchorPackJson(clusterId)
            val pdfBytes = DualSoulPdfManager.buildDualSoulPdf(pack)
            val exportDir = File(cacheDir, "exports").apply { mkdirs() }
            val safeName = "${pack.optString("domain_group")}-${pack.optString("cluster_title")}"
                .replace(Regex("[^a-zA-Z0-9\\u4e00-\\u9fa5_-]"), "_")
            val pdfFile = File(exportDir, "$safeName.pdf")
            pdfFile.writeBytes(pdfBytes)

            val shareUri = FileProvider.getUriForFile(this, "$packageName.fileprovider", pdfFile)
            val shareIntent = Intent(Intent.ACTION_SEND).apply {
                type = "application/pdf"
                putExtra(Intent.EXTRA_STREAM, shareUri)
                addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
            }
            startActivity(Intent.createChooser(shareIntent, "分享双魂章节 PDF（微信直开 / 拖回无损导入）"))
        }.onFailure {
            Toast.makeText(this, "PDF 导出失败：${it.message}", Toast.LENGTH_LONG).show()
        }
    }

    private fun exportAndShareMarkdown(clusterId: String, nodeId: String? = null) {
        runCatching {
            val pair = store.listDomainTree().flatMap { it.clusters }.firstOrNull { it.first.id == clusterId }
                ?: error("未找到指定的意图簇")
            val (cl, nodes) = pair
            val mdText: String
            val rawBaseName: String
            if (!nodeId.isNullOrBlank()) {
                val nd = nodes.firstOrNull { it.id == nodeId } ?: error("未找到指定条目")
                mdText = MarkdownExporter.formatNodeMarkdown(cl.domainGroup, cl.title, nd, topLevel = true)
                rawBaseName = "${cl.domainGroup}-${nd.chapterTitle}"
            } else {
                mdText = MarkdownExporter.formatClusterMarkdown(cl, nodes)
                rawBaseName = "${cl.domainGroup}-${cl.title}"
            }
            val exportDir = File(cacheDir, "exports").apply { mkdirs() }
            val safeName = rawBaseName.replace(Regex("[^a-zA-Z0-9\u4e00-\u9fa5_-]"), "_").take(64).ifBlank { "AnchorSeek_Export" }
            val mdFile = File(exportDir, "$safeName.md")
            mdFile.writeText(mdText, Charsets.UTF_8)

            val shareUri = FileProvider.getUriForFile(this, "$packageName.fileprovider", mdFile)
            val shareIntent = Intent(Intent.ACTION_SEND).apply {
                type = "text/markdown"
                putExtra(Intent.EXTRA_STREAM, shareUri)
                putExtra(Intent.EXTRA_TEXT, mdText)
                addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
            }
            startActivity(Intent.createChooser(shareIntent, "导出 / 分享 Markdown (.md · Obsidian/Notion 通用)"))
        }.onFailure {
            Toast.makeText(this, "Markdown 导出失败：${it.message}", Toast.LENGTH_LONG).show()
        }
    }
}
