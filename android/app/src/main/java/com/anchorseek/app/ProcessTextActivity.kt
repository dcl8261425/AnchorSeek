// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package com.anchorseek.app

import android.app.Activity
import android.content.Intent
import android.os.Bundle

// ProcessTextActivity receives global text selection ("复制 | 全选 | 用 AnchorSeek 搜索")
// from any Android app and routes it straight into MainActivity's zero-chat search pipeline.
class ProcessTextActivity : Activity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val selected = intent?.getCharSequenceExtra(Intent.EXTRA_PROCESS_TEXT)?.toString()?.trim().orEmpty()
        if (selected.isNotEmpty()) {
            startActivity(Intent(this, MainActivity::class.java).apply {
                flags = Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP
                putExtra("EXTERNAL_SEARCH_QUERY", selected)
            })
        }
        finish()
    }
}
