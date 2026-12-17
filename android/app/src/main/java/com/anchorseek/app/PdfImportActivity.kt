// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package com.anchorseek.app

import android.app.Activity
import android.content.Intent
import android.net.Uri
import android.os.Bundle
import android.widget.Toast
import com.anchorseek.app.data.DualSoulPdfManager
import com.anchorseek.app.data.NativeSqliteStore
import org.json.JSONObject

// PdfImportActivity handles WeChat / Telegram / Files "用其他应用打开 -> 导入 AnchorSeek 意图库"
// extracting the lossless AnchorPack/1.0 JSON embedded inside a Dual-Soul PDF in < 2ms.
class PdfImportActivity : Activity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val uri: Uri? = when (intent?.action) {
            Intent.ACTION_VIEW -> intent.data
            Intent.ACTION_SEND -> @Suppress("DEPRECATION") intent.getParcelableExtra(Intent.EXTRA_STREAM)
            else -> null
        }

        if (uri != null) {
            try {
                val bytes = contentResolver.openInputStream(uri)?.use { it.readBytes() }
                    ?: throw IllegalArgumentException("无法读取文件内容")
                val pack: JSONObject = if (bytes.size >= 5 && String(bytes, 0, 5, Charsets.ISO_8859_1) == "%PDF-") {
                    DualSoulPdfManager.extractAnchorPackFromPdfBytes(bytes)
                } else {
                    JSONObject(String(bytes, Charsets.UTF_8))
                }
                val store = NativeSqliteStore(applicationContext)
                val importedClusterId = store.importAnchorPackJson(pack)
                Toast.makeText(this, "✓ 已无损导入双魂意图簇：${pack.optString("cluster_title")}", Toast.LENGTH_SHORT).show()

                startActivity(Intent(this, MainActivity::class.java).apply {
                    flags = Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP
                    putExtra("OPEN_CLUSTER_ID", importedClusterId)
                })
            } catch (e: Exception) {
                Toast.makeText(this, "导入提示：${e.message}", Toast.LENGTH_LONG).show()
            }
        }
        finish()
    }
}
