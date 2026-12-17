// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package com.anchorseek.app.data

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import org.json.JSONArray
import org.json.JSONObject
import java.security.KeyStore
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

// AndroidKeystoreVault isolates all Official API keys inside Android hardware-backed Keystore
// (AES-256-GCM), completely separated from SQLite .db memory files.
class AndroidKeystoreVault(context: Context) {
    private val prefs = context.getSharedPreferences("anchorseek_hw_vault", Context.MODE_PRIVATE)
    private val alias = "anchorseek_master_aes256"

    private fun getOrCreateHardwareKey(): SecretKey {
        val ks = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        val existing = ks.getEntry(alias, null) as? KeyStore.SecretKeyEntry
        if (existing != null) return existing.secretKey

        val kg = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore")
        kg.init(
            KeyGenParameterSpec.Builder(
                alias,
                KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT
            )
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .setKeySize(256)
                .build()
        )
        return kg.generateKey()
    }

    fun loadProviders(): List<ProviderConfig> {
        val encB64 = prefs.getString("providers_gcm", null) ?: return defaultProviders()
        return try {
            val blob = Base64.decode(encB64, Base64.NO_WRAP)
            val iv = blob.copyOfRange(0, 12)
            val ct = blob.copyOfRange(12, blob.size)
            val cipher = Cipher.getInstance("AES/GCM/NoPadding")
            cipher.init(Cipher.DECRYPT_MODE, getOrCreateHardwareKey(), GCMParameterSpec(128, iv))
            val jsonStr = String(cipher.doFinal(ct), Charsets.UTF_8)
            val loaded = parseProvidersJson(JSONArray(jsonStr))
            val (migrated, changed) = migrateLegacyHunyuan(loaded)
            if (changed) saveProviders(migrated)
            migrated
        } catch (_: Exception) {
            defaultProviders()
        }
    }

    fun saveProviders(list: List<ProviderConfig>) {
        val arr = JSONArray()
        list.forEach { p ->
            arr.put(JSONObject().apply {
                put("provider_id", p.providerId)
                put("display_name", p.displayName)
                put("official_url", p.officialUrl)
                put("model_id", p.modelId)
                put("api_key", p.apiKey)
                put("has_native_web", p.hasNativeWeb)
                put("is_free_zero", p.isFreeZero)
                put("enabled", p.enabled)
                put("is_adjudicator", p.isAdjudicator)
                put("timeout_sec", p.effectiveTimeoutSec())
                put("updated_at_ms", p.updatedAtMs)
            })
        }
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.ENCRYPT_MODE, getOrCreateHardwareKey())
        val ct = cipher.doFinal(arr.toString().toByteArray(Charsets.UTF_8))
        val blob = cipher.iv + ct
        prefs.edit().putString("providers_gcm", Base64.encodeToString(blob, Base64.NO_WRAP)).apply()
    }

    fun mergeSyncedProviders(incomingArr: JSONArray, forceClone: Boolean) {
        val incoming = migrateLegacyHunyuan(parseProvidersJson(incomingArr)).first
        if (forceClone && incoming.isNotEmpty()) {
            saveProviders(incoming)
            return
        }
        val current = loadProviders().associateBy { it.providerId }.toMutableMap()
        for (rp in incoming) {
            val local = current[rp.providerId]
            if (local == null) {
                current[rp.providerId] = rp
            } else if (local.apiKey.isBlank() && rp.apiKey.isNotBlank()) {
                // Always fill an unconfigured local slot when peer sends a real API key, regardless of install clock!
                current[rp.providerId] = rp
            } else if (rp.updatedAtMs >= local.updatedAtMs) {
                val mergedKey = rp.apiKey.ifBlank { local.apiKey }
                current[rp.providerId] = rp.copy(apiKey = mergedKey)
            }
        }
        saveProviders(migrateLegacyHunyuan(current.values.toList()).first)
    }

    private fun migrateLegacyHunyuan(items: List<ProviderConfig>): Pair<List<ProviderConfig>, Boolean> {
        var changed = false
        val updated = items.map { p ->
            if (p.providerId != "hunyuan") {
                p
            } else {
                val uLower = p.officialUrl.trim().lowercase()
                val mLower = p.modelId.trim().lowercase()
                val kTrim = p.apiKey.trim()
                if (uLower.isEmpty() || (uLower.contains("api.hunyuan.cloud.tencent.com") &&
                        (mLower.isEmpty() || mLower == "hunyuan-turbos-latest" || mLower.startsWith("hy") || kTrim.isEmpty() || kTrim.startsWith("sk-")))
                ) {
                    changed = true
                    p.copy(
                        displayName = "混元 (TokenHub)",
                        officialUrl = TOKENHUB_DEFAULT_URL,
                        modelId = if (mLower.isEmpty() || mLower == "hunyuan-turbos-latest") TOKENHUB_DEFAULT_MODEL else p.modelId.trim()
                    )
                } else {
                    p
                }
            }
        }
        return updated to changed
    }

    private fun parseProvidersJson(arr: JSONArray): List<ProviderConfig> {
        val out = mutableListOf<ProviderConfig>()
        for (i in 0 until arr.length()) {
            val o = arr.getJSONObject(i)
            out.add(
                ProviderConfig(
                    providerId = o.getString("provider_id"),
                    displayName = o.getString("display_name"),
                    officialUrl = o.getString("official_url"),
                    modelId = o.getString("model_id"),
                    apiKey = o.optString("api_key"),
                    hasNativeWeb = o.optBoolean("has_native_web"),
                    isFreeZero = o.optBoolean("is_free_zero"),
                    enabled = o.optBoolean("enabled"),
                    isAdjudicator = o.optBoolean("is_adjudicator"),
                    updatedAtMs = o.optLong("updated_at_ms", 0L),
                    timeoutSec = o.optInt("timeout_sec", 180).let { if (it <= 0) 180 else it.coerceIn(30, 600) }
                )
            )
        }
        return out
    }

    companion object {
        const val TOKENHUB_DEFAULT_URL = "https://tokenhub.tencentmaas.com/v1/chat/completions"
        const val TOKENHUB_DEFAULT_MODEL = "hy4-flash"

        fun defaultProviders(): List<ProviderConfig> {
            // updatedAtMs = 0L on factory defaults so LAN Sync from an earlier-configured PC always wins!
            return listOf(
                ProviderConfig("glm_free", "智谱 GLM-4-Flash (永久¥0)", "https://open.bigmodel.cn/api/paas/v4/chat/completions", "glm-4-flash", "", false, true, true, false, 0L),
                ProviderConfig("gemini", "Gemini", "https://generativelanguage.googleapis.com/v1beta", "gemini-2.5-flash", "", true, false, true, true, 0L),
                ProviderConfig("qwen", "千问", "https://dashscope.aliyuncs.com/compatible-mode/v1/chat/completions", "qwen-plus", "", true, false, true, false, 0L),
                ProviderConfig("hunyuan", "混元 (TokenHub)", TOKENHUB_DEFAULT_URL, TOKENHUB_DEFAULT_MODEL, "", true, false, false, false, 0L),
                ProviderConfig("doubao", "豆包 (火山方舟)", "https://ark.cn-beijing.volces.com/api/v3/responses", "doubao-seed-1-6-250615", "", true, false, false, false, 0L),
                ProviderConfig("deepseek", "DeepSeek", "https://api.deepseek.com/chat/completions", "deepseek-chat", "", false, false, false, false, 0L),
                ProviderConfig("openai", "OpenAI", "https://api.openai.com/v1/responses", "gpt-4.1-mini", "", true, false, false, false, 0L),
                ProviderConfig("claude", "Claude", "https://api.anthropic.com/v1/messages", "claude-sonnet-4-20250514", "", true, false, false, false, 0L),
                ProviderConfig("ollama", "局域网/本地 Ollama (¥0)", "http://127.0.0.1:11434/v1/chat/completions", "qwen2.5:7b", "", false, true, false, false, 0L)
            )
        }
    }
}
