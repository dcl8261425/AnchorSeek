// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package com.anchorseek.app.data

import android.content.ContentValues
import android.content.Context
import android.database.sqlite.SQLiteDatabase
import android.database.sqlite.SQLiteOpenHelper
import org.json.JSONArray
import org.json.JSONObject

class NativeSqliteStore(context: Context) :
    SQLiteOpenHelper(context, "anchorseek_memory.db", null, 2) {

    override fun onConfigure(db: SQLiteDatabase) {
        super.onConfigure(db)
        db.enableWriteAheadLogging()
    }

    override fun onCreate(db: SQLiteDatabase) {
        db.execSQL(
            """
            CREATE TABLE IF NOT EXISTS clusters (
                id TEXT PRIMARY KEY,
                domain_group TEXT NOT NULL,
                title TEXT NOT NULL,
                entities_json TEXT NOT NULL DEFAULT '[]',
                pains_json TEXT NOT NULL DEFAULT '[]',
                origin TEXT NOT NULL DEFAULT 'local',
                source_pack_id TEXT NOT NULL DEFAULT '',
                created_at_ms INTEGER NOT NULL,
                updated_at_ms INTEGER NOT NULL,
                deleted_at_ms INTEGER NOT NULL DEFAULT 0
            )
            """.trimIndent()
        )
        db.execSQL(
            """
            CREATE TABLE IF NOT EXISTS search_nodes (
                id TEXT PRIMARY KEY,
                cluster_id TEXT NOT NULL,
                parent_node_id TEXT NOT NULL DEFAULT '',
                sort_order INTEGER NOT NULL DEFAULT 10,
                role TEXT NOT NULL DEFAULT 'CHAPTER',
                raw_query TEXT NOT NULL,
                refined_query TEXT NOT NULL,
                chapter_title TEXT NOT NULL,
                step_note TEXT NOT NULL DEFAULT '',
                blocks_json TEXT NOT NULL DEFAULT '[]',
                verified_models_json TEXT NOT NULL DEFAULT '[]',
                checked_steps_json TEXT NOT NULL DEFAULT '[]',
                origin TEXT NOT NULL DEFAULT 'local',
                source_node_id TEXT NOT NULL DEFAULT '',
                created_at_ms INTEGER NOT NULL,
                updated_at_ms INTEGER NOT NULL,
                deleted_at_ms INTEGER NOT NULL DEFAULT 0
            )
            """.trimIndent()
        )
        db.execSQL(
            """
            CREATE TABLE IF NOT EXISTS trusted_hubs (
                hub_id TEXT PRIMARY KEY,
                index_url TEXT NOT NULL UNIQUE,
                hub_title TEXT NOT NULL,
                maintainer TEXT NOT NULL DEFAULT '',
                description TEXT NOT NULL DEFAULT '',
                home_url TEXT NOT NULL DEFAULT '',
                cached_index_json TEXT NOT NULL DEFAULT '{}',
                last_synced_ms INTEGER NOT NULL,
                added_at_ms INTEGER NOT NULL
            )
            """.trimIndent()
        )
        db.execSQL(
            """
            CREATE TABLE IF NOT EXISTS profile_state (
                singleton_id INTEGER PRIMARY KEY CHECK (singleton_id = 1),
                version INTEGER NOT NULL,
                state_json TEXT NOT NULL,
                updated_at_ms INTEGER NOT NULL
            )
            """.trimIndent()
        )
        val now = System.currentTimeMillis()
        val initProfile = JSONObject().apply {
            put("version", 1)
            put("core_slots", JSONArray())
            put("pending_seeds", JSONArray())
            put("updated_at_ms", now)
        }
        db.execSQL(
            "INSERT OR IGNORE INTO profile_state(singleton_id, version, state_json, updated_at_ms) VALUES (1, 1, ?, ?)",
            arrayOf<Any>(initProfile.toString(), now)
        )
        seedDefaultShowcases(db)
    }

    override fun onUpgrade(db: SQLiteDatabase, oldVersion: Int, newVersion: Int) {
        if (oldVersion < 2) {
            runCatching {
                db.execSQL("ALTER TABLE search_nodes ADD COLUMN source_node_id TEXT NOT NULL DEFAULT ''")
            }
            db.execSQL(
                """
                CREATE TABLE IF NOT EXISTS trusted_hubs (
                    hub_id TEXT PRIMARY KEY,
                    index_url TEXT NOT NULL UNIQUE,
                    hub_title TEXT NOT NULL,
                    maintainer TEXT NOT NULL DEFAULT '',
                    description TEXT NOT NULL DEFAULT '',
                    home_url TEXT NOT NULL DEFAULT '',
                    cached_index_json TEXT NOT NULL DEFAULT '{}',
                    last_synced_ms INTEGER NOT NULL,
                    added_at_ms INTEGER NOT NULL
                )
                """.trimIndent()
            )
        }
    }

    private fun seedDefaultShowcases(db: SQLiteDatabase) {
        val now = System.currentTimeMillis()
        // Seed Signature Showcase 1: 艾尔登法环 · 白面具支线 + 步骤 2 排障分支 (matching Android UI mockup 1:1!)
        val cEldenId = "01JFD00002ELDENRINGVARRE02"
        db.insert("clusters", null, ContentValues().apply {
            put("id", cEldenId)
            put("domain_group", "艾尔登法环")
            put("title", "白面具支线")
            put("entities_json", """[{"name":"梵雷的花束","memo":"王朝庙中段反入侵；禁提前杀蒙格"}]""")
            put("pains_json", "[]")
            put("origin", "imported")
            put("created_at_ms", now - 3600_000L)
            put("updated_at_ms", now)
            put("deleted_at_ms", 0L)
        })

        val mainNodeId = "01JFD00020VARREMAINFLOW001"
        val mainBlocks = JSONArray().apply {
            put(JSONObject().apply {
                put("block", "step_playbook")
                put("title", "主线步骤")
                put("steps", JSONArray().apply {
                    put(JSONObject().apply {
                        put("no", 1)
                        put("name", "引导之始初见对话")
                        put("act", "开局出门对话；击败接肢葛瑞克并进圆桌厅堂见过双指后搬离此处。")
                    })
                    put(JSONObject().apply {
                        put("no", 2)
                        put("name", "蔷薇教堂拿溃烂血指（湖之利耶尼亚）")
                        put("act", "湖之利耶尼亚蔷薇教堂正门对话，选「双指不对劲」获得溃烂血指。")
                    })
                    put(JSONObject().apply {
                        put("no", 3)
                        put("name", "入侵 3 次 或 蠕血废墟离线击败兽爪")
                        put("act", "离线玩家前往亚坛高原「蠕血废墟」击败兽爪马格纳斯即可替代联机。")
                    })
                    put(JSONObject().apply {
                        put("no", 4)
                        put("name", "染指头女巫血领纯血骑士勋章 -> 王朝庙中段反入侵拿梵雷的花束")
                        put("act", "传送至蒙格温王朝庙中段洞口触碰红符击败白面具拾取武器。")
                    })
                })
            })
            put(JSONObject().apply {
                put("block", "sources")
                put("items", JSONArray().apply {
                    put(JSONObject().apply {
                        put("id", "s1")
                        put("title", "White Mask Varre Questline")
                        put("url", "https://eldenring.wiki.fextralife.com/White+Mask+Varre")
                        put("domain", "fextralife.com")
                    })
                })
            })
        }

        db.insert("search_nodes", null, ContentValues().apply {
            put("id", mainNodeId)
            put("cluster_id", cEldenId)
            put("parent_node_id", "")
            put("sort_order", 10)
            put("role", "CHAPTER")
            put("raw_query", "如何完成艾尔登法环白面具任务获得他的武器")
            put("refined_query", "艾尔登法环 白面具梵雷 梵雷的花束 流程")
            put("chapter_title", "白面具支线主流程")
            put("blocks_json", mainBlocks.toString())
            put("checked_steps_json", "[1]")
            put("origin", "imported")
            put("created_at_ms", now - 3500_000L)
            put("updated_at_ms", now - 3500_000L)
            put("deleted_at_ms", 0L)
        })

        val branchBlocks = JSONArray().apply {
            put(JSONObject().apply {
                put("block", "step_playbook")
                put("title", "主线步骤")
                put("steps", JSONArray().apply {
                    put(JSONObject().apply { put("no", 1); put("name", "引导之始初见对话"); put("act", "已完成初见对话并击败接肢葛瑞克。") })
                    put(JSONObject().apply { put("no", 2); put("name", "蔷薇教堂拿溃烂血指（湖之利耶尼亚）"); put("act", "前往湖之利耶尼亚蔷薇教堂正门。") })
                })
                put("pitfalls", JSONArray().apply {
                    put(JSONObject().apply {
                        put("level", "FATAL")
                        put("q", "提前击杀鲜血君王蒙格")
                        put("a", "王朝庙中段红符永久消失，本周目无法获取梵雷的花束。")
                    })
                    put(JSONObject().apply {
                        put("level", "DESYNC")
                        put("q", "尚未进圆桌厅堂见双指")
                        put("a", "NPC 仍留在宁姆格福「引导之始」，见双指后才会搬到蔷薇教堂。")
                    })
                    put(JSONObject().apply {
                        put("level", "TIP")
                        put("q", "敌对状态")
                        put("a", "误砍红名，前往结缘教堂赎罪即可恢复。")
                    })
                })
            })
            put(JSONObject().apply {
                put("block", "sources")
                put("items", JSONArray().apply {
                    put(JSONObject().apply {
                        put("id", "s1")
                        put("title", "White Mask Varre Troubleshooting")
                        put("url", "https://eldenring.wiki.fextralife.com/White+Mask+Varre")
                        put("domain", "fextralife.com")
                    })
                })
            })
        }

        db.insert("search_nodes", null, ContentValues().apply {
            put("id", "01JFD00021VARREMISSINGBR02")
            put("cluster_id", cEldenId)
            put("parent_node_id", mainNodeId)
            put("sort_order", 11)
            put("role", "BRANCH")
            put("raw_query", "为什么我的白面具npc不见了？")
            put("refined_query", "艾尔登法环 白面具梵雷 NPC 不见了 消失原因")
            put("chapter_title", "排障：为什么白面具不见了？")
            put("blocks_json", branchBlocks.toString())
            put("checked_steps_json", "[1]")
            put("origin", "local")
            put("created_at_ms", now - 1000_000L)
            put("updated_at_ms", now)
            put("deleted_at_ms", 0L)
        })

        // Seed Showcase 2: 跨境独立站 (CraftAStore vs Shopify)
        val cStoreId = "01JFD00001CRAFTASTOREVS001"
        db.insert("clusters", null, ContentValues().apply {
            put("id", cStoreId)
            put("domain_group", "跨境独立站")
            put("title", "建站方案与迁站对比")
            put("entities_json", """[{"name":"Shopify","memo":"月付$39/年付$29"},{"name":"CraftAStore","memo":"买断制0%抽成"}]""")
            put("pains_json", """["问卷插件月租","第三方抽成"]""")
            put("origin", "local")
            put("created_at_ms", now - 86400_000L * 30)
            put("updated_at_ms", now - 7200_000L)
            put("deleted_at_ms", 0L)
        })
        val storeBlocks = JSONArray().apply {
            put(JSONObject().apply {
                put("block", "anchor_banner")
                put("reason", "已关联 30 天前「Shopify」历史锚点 · 自动生成迁站选型对比")
            })
            put(JSONObject().apply {
                put("block", "quick_verdict")
                put("title", "核心定论")
                put("summary", "买断制私域独立站系统，0% 平台交易抽成，原生内置多语种与一番赏抽赏组件。")
            })
            put(JSONObject().apply {
                put("block", "comparison_matrix")
                put("title", "建站方案与费用横向对比")
                put("cols", JSONArray(listOf("方案", "核心费用", "交易抽成")))
                put("rows", JSONArray().apply {
                    put(JSONObject().apply {
                        put("entity", "CraftAStore")
                        put("url", "https://craftastore.com")
                        put("cells", JSONObject().apply {
                            put("核心费用", JSONObject().put("val", "一次性买断 + 自有服务器"))
                            put("交易抽成", JSONObject().put("val", "0% 平台抽成"))
                        })
                    })
                    put(JSONObject().apply {
                        put("entity", "Shopify")
                        put("url", "https://www.shopify.com/pricing")
                        put("cells", JSONObject().apply {
                            put("核心费用", JSONObject().put("diff", JSONArray().apply {
                                put(JSONObject().put("m", "Gemini").put("v", "月付$39/年付$29").put("quote", "Basic plan: $39/mo monthly, $29/mo annually"))
                                put(JSONObject().put("m", "混元").put("v", "$29/月起").put("quote", "按年付折合月均起步价"))
                            }))
                            put("交易抽成", JSONObject().put("val", "0.6% ~ 2.0%"))
                        })
                    })
                })
            })
        }
        db.insert("search_nodes", null, ContentValues().apply {
            put("id", "01JFD00003CRAFTASTOREDIFF3")
            put("cluster_id", cStoreId)
            put("parent_node_id", "")
            put("sort_order", 10)
            put("role", "CHAPTER")
            put("raw_query", "CraftAStore")
            put("refined_query", "CraftAStore vs Shopify pricing")
            put("chapter_title", "CraftAStore · 迁站对比")
            put("blocks_json", storeBlocks.toString())
            put("checked_steps_json", "[]")
            put("origin", "local")
            put("created_at_ms", now - 7200_000L)
            put("updated_at_ms", now - 7200_000L)
            put("deleted_at_ms", 0L)
        })
    }

    fun listDomainTree(): List<DomainGroupView> {
        val db = readableDatabase
        val clusters = mutableListOf<ClusterRecord>()
        db.rawQuery(
            "SELECT id, domain_group, title, entities_json, pains_json, origin, source_pack_id, created_at_ms, updated_at_ms, deleted_at_ms FROM clusters WHERE deleted_at_ms = 0 ORDER BY updated_at_ms DESC",
            null
        ).use { c ->
            while (c.moveToNext()) {
                clusters.add(
                    ClusterRecord(
                        id = c.getString(0),
                        domainGroup = c.getString(1),
                        title = c.getString(2),
                        entitiesJson = c.getString(3),
                        painsJson = c.getString(4),
                        origin = c.getString(5),
                        sourcePackId = c.getString(6),
                        createdAtMs = c.getLong(7),
                        updatedAtMs = c.getLong(8),
                        deletedAtMs = c.getLong(9)
                    )
                )
            }
        }

        val nodesByCluster = mutableMapOf<String, MutableList<NodeRecord>>()
        db.rawQuery(
            "SELECT id, cluster_id, parent_node_id, sort_order, role, raw_query, refined_query, chapter_title, step_note, blocks_json, verified_models_json, checked_steps_json, origin, created_at_ms, updated_at_ms, deleted_at_ms FROM search_nodes WHERE deleted_at_ms = 0 ORDER BY sort_order ASC, created_at_ms ASC",
            null
        ).use { c ->
            while (c.moveToNext()) {
                val pId = c.getString(2).takeIf { it.isNotEmpty() }
                val nr = NodeRecord(
                    id = c.getString(0),
                    clusterId = c.getString(1),
                    parentNodeId = pId,
                    sortOrder = c.getInt(3),
                    role = c.getString(4),
                    rawQuery = c.getString(5),
                    refinedQuery = c.getString(6),
                    chapterTitle = c.getString(7),
                    stepNote = c.getString(8),
                    blocksJson = c.getString(9),
                    verifiedModelsJson = c.getString(10),
                    checkedStepsJson = c.getString(11),
                    origin = c.getString(12),
                    createdAtMs = c.getLong(13),
                    updatedAtMs = c.getLong(14),
                    deletedAtMs = c.getLong(15)
                )
                nodesByCluster.getOrPut(nr.clusterId) { mutableListOf() }.add(nr)
            }
        }

        val grouped = linkedMapOf<String, MutableList<Pair<ClusterRecord, List<NodeRecord>>>>()
        for (cl in clusters) {
            val nl = nodesByCluster[cl.id].orEmpty()
            grouped.getOrPut(cl.domainGroup) { mutableListOf() }.add(cl to nl)
        }
        return grouped.map { (grp, list) ->
            DomainGroupView(
                domainGroup = grp,
                totalNodes = list.sumOf { it.second.size },
                clusters = list
            )
        }
    }

    fun updateCheckedSteps(nodeId: String, checked: List<Int>) {
        val arr = JSONArray()
        checked.forEach { arr.put(it) }
        writableDatabase.update(
            "search_nodes",
            ContentValues().apply {
                put("checked_steps_json", arr.toString())
                put("updated_at_ms", System.currentTimeMillis())
            },
            "id = ?",
            arrayOf(nodeId)
        )
    }

    fun createEmptyCluster(domainGroup: String, clusterTitle: String = ""): ClusterRecord {
        val grp = IntentGuard.canonicalizeUserCreatedDomain(domainGroup)
        require(grp.isNotEmpty()) { "一级分类名不能为空" }
        val title = clusterTitle.trim().ifEmpty { grp }
        val now = System.currentTimeMillis()
        val db = writableDatabase

        db.rawQuery(
            "SELECT id, domain_group, title, entities_json, pains_json, origin, source_pack_id, created_at_ms, updated_at_ms, deleted_at_ms FROM clusters WHERE LOWER(TRIM(domain_group)) = LOWER(TRIM(?)) AND LOWER(TRIM(title)) = LOWER(TRIM(?)) AND deleted_at_ms = 0 LIMIT 1",
            arrayOf(grp, title)
        ).use { cur ->
            if (cur.moveToFirst()) {
                val cid = cur.getString(0)
                db.update("clusters", ContentValues().apply { put("updated_at_ms", now) }, "id = ?", arrayOf(cid))
                return ClusterRecord(
                    id = cid,
                    domainGroup = cur.getString(1),
                    title = cur.getString(2),
                    entitiesJson = cur.getString(3),
                    painsJson = cur.getString(4),
                    origin = cur.getString(5),
                    sourcePackId = cur.getString(6),
                    createdAtMs = cur.getLong(7),
                    updatedAtMs = now,
                    deletedAtMs = 0L
                )
            }
        }

        if (grp.equals(title, ignoreCase = true)) {
            db.rawQuery(
                "SELECT id, domain_group, title, entities_json, pains_json, origin, source_pack_id, created_at_ms, updated_at_ms, deleted_at_ms FROM clusters WHERE LOWER(TRIM(domain_group)) = LOWER(TRIM(?)) AND deleted_at_ms = 0",
                arrayOf(grp)
            ).use { cur ->
                if (cur.count == 1 && cur.moveToFirst()) {
                    return ClusterRecord(
                        id = cur.getString(0),
                        domainGroup = cur.getString(1),
                        title = cur.getString(2),
                        entitiesJson = cur.getString(3),
                        painsJson = cur.getString(4),
                        origin = cur.getString(5),
                        sourcePackId = cur.getString(6),
                        createdAtMs = cur.getLong(7),
                        updatedAtMs = cur.getLong(8),
                        deletedAtMs = 0L
                    )
                }
            }
        }

        val cid = UlidGen.next(now)
        db.insert("clusters", null, ContentValues().apply {
            put("id", cid)
            put("domain_group", grp)
            put("title", title)
            put("entities_json", "[]")
            put("pains_json", "[]")
            put("origin", "local")
            put("source_pack_id", "")
            put("created_at_ms", now)
            put("updated_at_ms", now)
            put("deleted_at_ms", 0L)
        })
        return ClusterRecord(
            id = cid,
            domainGroup = grp,
            title = title,
            createdAtMs = now,
            updatedAtMs = now
        )
    }

    fun saveSearchNode(
        rawQuery: String,
        refinedQuery: String,
        blocks: JSONArray,
        activeClusterId: String?,
        focusedNodeId: String?
    ): NodeRecord {
        val now = System.currentTimeMillis()
        val (forcedDomain, cleanRawQ) = IntentGuard.parseExplicitIntentPrefix(rawQuery)
        val effectiveRawQ = cleanRawQ.ifBlank { rawQuery.trim() }
        var rawDeltaDomain = ""
        var clusterTitle = effectiveRawQ.take(22)
        var deltaChapterTitle = ""
        var targetClusterId = activeClusterId.orEmpty()
        val isLockedBranch = !focusedNodeId.isNullOrEmpty() && !activeClusterId.isNullOrEmpty()
        val role = if (isLockedBranch) "BRANCH" else "CHAPTER"
        var stepNote = ""
        var verdictSummary = ""

        val visualBlocks = JSONArray()
        for (i in 0 until blocks.length()) {
            val b = BraceDepthScanner.normalizeBlockAliases(blocks.getJSONObject(i))
            val bType = b.optString("block")
            if (bType == "memory_delta") {
                rawDeltaDomain = b.optString("domain_group").trim()
                val candCluster = b.optString("cluster_title").trim()
                if (candCluster.isNotEmpty()) clusterTitle = candCluster
                deltaChapterTitle = b.optString("chapter_title").trim()
                if (targetClusterId.isEmpty()) targetClusterId = b.optString("cluster_id").trim()
                stepNote = b.optString("step_note").trim()
            } else {
                if (bType == "quick_verdict" && verdictSummary.isEmpty()) {
                    verdictSummary = b.optString("summary")
                }
                visualBlocks.put(b)
            }
        }

        var domainGroup = IntentGuard.canonicalizeDomainGroup(rawDeltaDomain, effectiveRawQ, verdictSummary)
        if (forcedDomain.isNotEmpty()) domainGroup = forcedDomain

        if (isLockedBranch) {
            targetClusterId = activeClusterId!!
        }

        val db = writableDatabase
        var clusterExists = false
        if (targetClusterId.isNotEmpty()) {
            db.rawQuery(
                "SELECT id, domain_group, title, entities_json, pains_json FROM clusters WHERE id = ? AND deleted_at_ms = 0 LIMIT 1",
                arrayOf(targetClusterId)
            ).use { cur ->
                if (cur.moveToFirst()) {
                    if (isLockedBranch) {
                        clusterExists = true
                    } else {
                        val cDom = cur.getString(1)
                        val cTitle = cur.getString(2)
                        val cEnt = cur.getString(3)
                        val cPain = cur.getString(4)
                        val nodeBlob = StringBuilder("$cTitle $cEnt $cPain")
                        db.rawQuery(
                            "SELECT raw_query, chapter_title FROM search_nodes WHERE cluster_id = ? AND deleted_at_ms = 0",
                            arrayOf(targetClusterId)
                        ).use { nc ->
                            while (nc.moveToNext()) {
                                nodeBlob.append(" ").append(nc.getString(0)).append(" ").append(nc.getString(1))
                            }
                        }
                        if (IntentGuard.isCompatibleClusterAttachment(cDom, cTitle, nodeBlob.toString(), domainGroup, clusterTitle, effectiveRawQ)) {
                            clusterExists = true
                        }
                    }
                }
            }
        }
        if (!clusterExists) {
            targetClusterId = ""
            db.rawQuery(
                "SELECT id FROM clusters WHERE LOWER(TRIM(domain_group)) = LOWER(TRIM(?)) AND LOWER(TRIM(title)) = LOWER(TRIM(?)) AND deleted_at_ms = 0 LIMIT 1",
                arrayOf(domainGroup, clusterTitle)
            ).use { cur ->
                if (cur.moveToFirst()) {
                    targetClusterId = cur.getString(0)
                    clusterExists = true
                }
            }
        }
        if (!clusterExists) {
            db.rawQuery(
                "SELECT c.id, c.domain_group, c.title FROM clusters c WHERE LOWER(TRIM(c.domain_group)) = LOWER(TRIM(?)) AND c.deleted_at_ms = 0 AND NOT EXISTS (SELECT 1 FROM search_nodes sn WHERE sn.cluster_id = c.id AND sn.deleted_at_ms = 0) ORDER BY c.updated_at_ms DESC LIMIT 1",
                arrayOf(domainGroup)
            ).use { cur ->
                if (cur.moveToFirst()) {
                    targetClusterId = cur.getString(0)
                    val existDom = cur.getString(1).trim()
                    val existTitle = cur.getString(2).trim()
                    if (existDom.equals(existTitle, ignoreCase = true) && clusterTitle.isNotBlank()) {
                        db.update("clusters", ContentValues().apply { put("title", clusterTitle.trim()) }, "id = ?", arrayOf(targetClusterId))
                    }
                    clusterExists = true
                }
            }
        }

        if (!clusterExists || targetClusterId.isEmpty()) {
            targetClusterId = UlidGen.next(now)
            db.insert("clusters", null, ContentValues().apply {
                put("id", targetClusterId)
                put("domain_group", domainGroup.trim())
                put("title", clusterTitle.trim())
                put("entities_json", "[]")
                put("pains_json", "[]")
                put("origin", "local")
                put("created_at_ms", now)
                put("updated_at_ms", now)
                put("deleted_at_ms", 0L)
            })
        } else {
            db.update("clusters", ContentValues().apply { put("updated_at_ms", now) }, "id = ?", arrayOf(targetClusterId))
        }

        val title = IntentGuard.chooseCleanChapterTitle(rawQuery, deltaChapterTitle, visualBlocks, role)
        val node = NodeRecord(
            id = UlidGen.next(now),
            clusterId = targetClusterId,
            parentNodeId = focusedNodeId,
            sortOrder = (now % 100000).toInt(),
            role = role,
            rawQuery = rawQuery,
            refinedQuery = refinedQuery,
            chapterTitle = title,
            stepNote = stepNote,
            blocksJson = visualBlocks.toString(),
            createdAtMs = now,
            updatedAtMs = now
        )

        db.insert("search_nodes", null, ContentValues().apply {
            put("id", node.id)
            put("cluster_id", node.clusterId)
            put("parent_node_id", node.parentNodeId.orEmpty())
            put("sort_order", node.sortOrder)
            put("role", node.role)
            put("raw_query", node.rawQuery)
            put("refined_query", node.refinedQuery)
            put("chapter_title", node.chapterTitle)
            put("step_note", node.stepNote)
            put("blocks_json", node.blocksJson)
            put("origin", "local")
            put("created_at_ms", now)
            put("updated_at_ms", now)
            put("deleted_at_ms", 0L)
        })
        return node
    }

    // Export sanitized AnchorPack/1.0 JSON (zero personal profile or raw colloquial leaks)
    fun exportSanitizedAnchorPackJson(clusterId: String): JSONObject {
        val tree = listDomainTree()
        val pair = tree.flatMap { it.clusters }.firstOrNull { it.first.id == clusterId }
            ?: throw IllegalArgumentException("未找到指定的意图簇")
        val (cl, nodes) = pair

        val nodesArr = JSONArray()
        for (n in nodes) {
            val cleanBlocks = JSONArray()
            val rawArr = JSONArray(n.blocksJson)
            for (i in 0 until rawArr.length()) {
                val b = JSONObject(rawArr.getJSONObject(i).toString())
                if (b.optString("block") == "memory_delta") continue
                b.remove("raw_q")
                cleanBlocks.put(b)
            }
            nodesArr.put(JSONObject().apply {
                put("node_id", n.id)
                put("parent_node_id", n.parentNodeId ?: JSONObject.NULL)
                put("sort_order", n.sortOrder)
                put("role", n.role)
                put("chapter_title", n.chapterTitle)
                put("step_note", n.stepNote)
                put("created_at_ms", n.createdAtMs)
                put("blocks", cleanBlocks)
            })
        }

        return JSONObject().apply {
            put("schema", "AnchorPack/1.0")
            put("pack_id", UlidGen.next())
            put("exported_at_ms", System.currentTimeMillis())
            put("domain_group", cl.domainGroup)
            put("cluster_title", cl.title)
            put("nodes", nodesArr)
        }
    }

    // Import sanitized AnchorPack/1.0 with `origin = "imported"` profile isolation
    fun importAnchorPackJson(pack: JSONObject): String {
        if (pack.optString("schema") == "AnchorBackup/1.0") {
            throw IllegalArgumentException("拒绝通过公开攻略入口导入私人全量备份包")
        }
        val nodes = pack.optJSONArray("nodes") ?: throw IllegalArgumentException("无效的 AnchorPack 节点列表")
        val now = System.currentTimeMillis()
        val newClusterId = UlidGen.next(now)
        val db = writableDatabase

        db.insert("clusters", null, ContentValues().apply {
            put("id", newClusterId)
            put("domain_group", pack.optString("domain_group", "导入攻略"))
            put("title", pack.optString("cluster_title", "未命名攻略"))
            put("entities_json", "[]")
            put("pains_json", "[]")
            put("origin", "imported") // Never pollutes owner profile!
            put("source_pack_id", pack.optString("pack_id"))
            put("created_at_ms", now)
            put("updated_at_ms", now)
            put("deleted_at_ms", 0L)
        })

        val idMap = mutableMapOf<String, String>()
        for (i in 0 until nodes.length()) {
            val oldId = nodes.getJSONObject(i).optString("node_id")
            idMap[oldId] = UlidGen.next(now + i)
        }

        for (i in 0 until nodes.length()) {
            val pn = nodes.getJSONObject(i)
            val newId = idMap[pn.optString("node_id")] ?: UlidGen.next()
            val oldParent = pn.optString("parent_node_id")
            val newParent = if (oldParent.isNotEmpty() && oldParent != "null") idMap[oldParent].orEmpty() else ""
            val chTitle = pn.optString("chapter_title", "章节 ${i + 1}")
            db.insert("search_nodes", null, ContentValues().apply {
                put("id", newId)
                put("cluster_id", newClusterId)
                put("parent_node_id", newParent)
                put("sort_order", pn.optInt("sort_order", (i + 1) * 10))
                put("role", pn.optString("role", "CHAPTER"))
                put("raw_query", chTitle)
                put("refined_query", chTitle)
                put("chapter_title", chTitle)
                put("step_note", pn.optString("step_note"))
                put("blocks_json", (pn.optJSONArray("blocks") ?: JSONArray()).toString())
                put("origin", "imported")
                put("created_at_ms", pn.optLong("created_at_ms", now))
                put("updated_at_ms", now)
                put("deleted_at_ms", 0L)
            })
        }
        return newClusterId
    }

    // Export SyncPayload/1.0 for encrypted LAN bidirectional merge with Windows/Mac/Linux Go client
    fun exportSyncPayload(deviceId: String, deviceName: String, providers: List<ProviderConfig>, forceClone: Boolean): JSONObject {
        val db = readableDatabase
        val cArr = JSONArray()
        db.rawQuery("SELECT id, domain_group, title, entities_json, pains_json, origin, source_pack_id, created_at_ms, updated_at_ms, deleted_at_ms FROM clusters", null).use { c ->
            while (c.moveToNext()) {
                cArr.put(JSONObject().apply {
                    put("id", c.getString(0))
                    put("domain_group", c.getString(1))
                    put("title", c.getString(2))
                    put("entities", JSONArray(c.getString(3)))
                    put("pain_points", JSONArray(c.getString(4)))
                    put("origin", c.getString(5))
                    put("source_pack_id", c.getString(6))
                    put("created_at_ms", c.getLong(7))
                    put("updated_at_ms", c.getLong(8))
                    put("deleted_at_ms", c.getLong(9))
                })
            }
        }
        val nArr = JSONArray()
        db.rawQuery("SELECT id, cluster_id, parent_node_id, sort_order, role, raw_query, refined_query, chapter_title, step_note, blocks_json, verified_models_json, checked_steps_json, origin, source_node_id, created_at_ms, updated_at_ms, deleted_at_ms FROM search_nodes", null).use { c ->
            while (c.moveToNext()) {
                nArr.put(JSONObject().apply {
                    put("id", c.getString(0))
                    put("cluster_id", c.getString(1))
                    val p = c.getString(2)
                    put("parent_node_id", if (p.isEmpty()) JSONObject.NULL else p)
                    put("sort_order", c.getInt(3))
                    put("role", c.getString(4))
                    put("raw_query", c.getString(5))
                    put("refined_query", c.getString(6))
                    put("chapter_title", c.getString(7))
                    put("step_note", c.getString(8))
                    put("blocks", JSONArray(c.getString(9)))
                    put("verified_models", JSONArray(c.getString(10)))
                    put("checked_steps", JSONArray(c.getString(11)))
                    put("origin", c.getString(12))
                    put("source_node_id", c.getString(13))
                    put("created_at_ms", c.getLong(14))
                    put("updated_at_ms", c.getLong(15))
                    put("deleted_at_ms", c.getLong(16))
                })
            }
        }
        val pArr = JSONArray()
        providers.forEach { p ->
            pArr.put(JSONObject().apply {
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

        return JSONObject().apply {
            put("schema", "AnchorSync/1.0")
            put("device_id", deviceId)
            put("device_name", deviceName)
            put("force_clone", forceClone)
            put("sent_at_ms", System.currentTimeMillis())
            put("providers", pArr)
            put("clusters", cArr)
            put("nodes", nArr)
        }
    }

    fun mergeSyncPayload(incoming: JSONObject): Pair<Int, Int> {
        val db = writableDatabase
        if (incoming.optBoolean("force_clone", false)) {
            db.delete("search_nodes", null, null)
            db.delete("clusters", null, null)
        }
        var mc = 0
        var mn = 0
        val clusters = incoming.optJSONArray("clusters") ?: JSONArray()
        for (i in 0 until clusters.length()) {
            val ic = clusters.getJSONObject(i)
            val id = ic.getString("id")
            val cur = db.rawQuery("SELECT updated_at_ms, deleted_at_ms FROM clusters WHERE id = ?", arrayOf(id))
            val exists = cur.moveToFirst()
            val localUpd = if (exists) cur.getLong(0) else -1L
            val localDel = if (exists) cur.getLong(1) else 0L
            cur.close()

            val inUpd = ic.optLong("updated_at_ms")
            val inDel = maxOf(localDel, ic.optLong("deleted_at_ms"))
            if (!exists || inUpd > localUpd || inDel > localDel) {
                db.insertWithOnConflict("clusters", null, ContentValues().apply {
                    put("id", id)
                    put("domain_group", ic.optString("domain_group"))
                    put("title", ic.optString("title"))
                    put("entities_json", (ic.optJSONArray("entities") ?: JSONArray()).toString())
                    put("pains_json", (ic.optJSONArray("pain_points") ?: JSONArray()).toString())
                    put("origin", ic.optString("origin", "local"))
                    put("source_pack_id", ic.optString("source_pack_id"))
                    put("created_at_ms", ic.optLong("created_at_ms"))
                    put("updated_at_ms", maxOf(inUpd, localUpd))
                    put("deleted_at_ms", inDel)
                }, SQLiteDatabase.CONFLICT_REPLACE)
                mc++
            }
        }

        val nodes = incoming.optJSONArray("nodes") ?: JSONArray()
        for (i in 0 until nodes.length()) {
            val nd = nodes.getJSONObject(i)
            val id = nd.getString("id")
            val cur = db.rawQuery("SELECT updated_at_ms, deleted_at_ms FROM search_nodes WHERE id = ?", arrayOf(id))
            val exists = cur.moveToFirst()
            val localUpd = if (exists) cur.getLong(0) else -1L
            val localDel = if (exists) cur.getLong(1) else 0L
            cur.close()

            val inUpd = nd.optLong("updated_at_ms")
            val inDel = maxOf(localDel, nd.optLong("deleted_at_ms"))
            if (!exists || inUpd > localUpd || inDel > localDel) {
                val pVal = nd.optString("parent_node_id").takeIf { it != "null" }.orEmpty()
                db.insertWithOnConflict("search_nodes", null, ContentValues().apply {
                    put("id", id)
                    put("cluster_id", nd.optString("cluster_id"))
                    put("parent_node_id", pVal)
                    put("sort_order", nd.optInt("sort_order", 10))
                    put("role", nd.optString("role", "CHAPTER"))
                    put("raw_query", nd.optString("raw_query"))
                    put("refined_query", nd.optString("refined_query"))
                    put("chapter_title", nd.optString("chapter_title"))
                    put("step_note", nd.optString("step_note"))
                    put("blocks_json", (nd.optJSONArray("blocks") ?: JSONArray()).toString())
                    put("verified_models_json", (nd.optJSONArray("verified_models") ?: JSONArray()).toString())
                    put("checked_steps_json", (nd.optJSONArray("checked_steps") ?: JSONArray()).toString())
                    put("origin", nd.optString("origin", "local"))
                    put("source_node_id", nd.optString("source_node_id"))
                    put("created_at_ms", nd.optLong("created_at_ms"))
                    put("updated_at_ms", maxOf(inUpd, localUpd))
                    put("deleted_at_ms", inDel)
                }, SQLiteDatabase.CONFLICT_REPLACE)
                mn++
            }
        }
        return mc to mn
    }

    fun searchAnchorsFts(keywords: List<String>, limit: Int = 6): JSONArray {
        val cleanKws = keywords.map { it.trim().lowercase() }.filter { it.length >= 2 && it !in IntentGuard.genericStopTokens }.distinct()
        if (cleanKws.isEmpty()) return JSONArray()
        val now = System.currentTimeMillis()
        val tree = listDomainTree()
        val scored = mutableListOf<Pair<Int, JSONObject>>()
        for (grp in tree) {
            for ((cl, nodes) in grp.clusters) {
                val nodeText = nodes.joinToString(" ") { "${it.rawQuery} ${it.chapterTitle}" }
                val blob = "${cl.title} ${cl.entitiesJson} ${cl.painsJson} $nodeText".lowercase()
                var sc = 0
                for (k in cleanKws) {
                    if (cl.title.lowercase().contains(k)) sc += 15
                    else if (blob.contains(k)) sc += 10
                }
                if (sc > 0) {
                    val daysAgo = ((now - cl.updatedAtMs) / 86_400_000L).coerceAtLeast(0L)
                    val cap = JSONObject().apply {
                        put("id", cl.id)
                        put("days_ago", daysAgo)
                        put("group", cl.domainGroup)
                        put("title", cl.title)
                    }
                    scored.add(sc to cap)
                }
            }
        }
        scored.sortByDescending { it.first }
        val out = JSONArray()
        scored.take(limit).forEach { out.put(it.second) }
        return out
    }

    fun lookupKnownEntityUrls(query: String): Map<String, String> {
        if (query.isBlank()) return emptyMap()
        val lq = query.lowercase()
        val out = linkedMapOf<String, String>()

        fun stripRemark(raw: String): String {
            var s = raw.trim()
            for (ch in listOf("(", "（")) {
                val idx = s.indexOf(ch)
                if (idx > 0) s = s.substring(0, idx).trim()
            }
            return s
        }

        fun matchesEntity(nameRaw: String): String? {
            val clean = stripRemark(nameRaw)
            if (clean.length < 2) return null
            val le = clean.lowercase()
            val isAscii = clean.all { it.code < 128 }
            if (isAscii) {
                if (clean.length < 3) return null
                var from = 0
                while (true) {
                    val pos = lq.indexOf(le, from)
                    if (pos == -1) return null
                    val end = pos + le.length
                    val leftOk = pos == 0 || !lq[pos - 1].isLetterOrDigit()
                    val rightOk = end == lq.length || !lq[end].isLetterOrDigit()
                    if (leftOk && rightOk) return le
                    from = pos + 1
                }
            }
            return if (lq.contains(le)) le else null
        }

        val db = readableDatabase
        db.rawQuery("SELECT blocks_json FROM search_nodes WHERE deleted_at_ms = 0", null).use { c ->
            while (c.moveToNext()) {
                val arr = runCatching { JSONArray(c.getString(0)) }.getOrNull() ?: continue
                for (i in 0 until arr.length()) {
                    val blk = arr.optJSONObject(i) ?: continue
                    if (blk.optString("block") != "comparison_matrix") continue
                    val rows = blk.optJSONArray("rows") ?: continue
                    for (rIdx in 0 until rows.length()) {
                        val r = rows.getJSONObject(rIdx)
                        val cu = UrlSanitizer.cleanUrl(r.optString("url"))
                        if (cu.isNotEmpty()) {
                            val key = matchesEntity(r.optString("entity"))
                            if (key != null && !out.containsKey(key)) out[key] = cu
                        }
                    }
                }
            }
        }
        return out
    }

    private fun autoTombstoneClusterIfEmpty(db: SQLiteDatabase, clusterId: String, now: Long) {
        if (clusterId.isBlank()) return
        var activeCount = 0
        db.rawQuery("SELECT COUNT(1) FROM search_nodes WHERE cluster_id = ? AND deleted_at_ms = 0", arrayOf(clusterId)).use { c ->
            if (c.moveToFirst()) activeCount = c.getInt(0)
        }
        if (activeCount == 0) {
            db.update(
                "clusters",
                ContentValues().apply {
                    put("deleted_at_ms", now)
                    put("updated_at_ms", now)
                },
                "id = ? AND deleted_at_ms = 0",
                arrayOf(clusterId)
            )
        }
    }

    private fun mergeEntitiesJsonLossless(dstJson: String, srcJson: String, preferSrc: Boolean): String {
        val dstArr = runCatching { JSONArray(dstJson) }.getOrDefault(JSONArray())
        val srcArr = runCatching { JSONArray(srcJson) }.getOrDefault(JSONArray())
        val map = linkedMapOf<String, JSONObject>()

        for (i in 0 until dstArr.length()) {
            val o = dstArr.optJSONObject(i) ?: continue
            val name = o.optString("name").trim()
            if (name.isEmpty()) continue
            map[name.lowercase()] = JSONObject(o.toString())
        }
        for (i in 0 until srcArr.length()) {
            val o = srcArr.optJSONObject(i) ?: continue
            val name = o.optString("name").trim()
            if (name.isEmpty()) continue
            val key = name.lowercase()
            val existing = map[key]
            if (existing == null) {
                map[key] = JSONObject(o.toString())
            } else {
                val srcUrl = UrlSanitizer.cleanUrl(o.optString("url"))
                val dstUrl = UrlSanitizer.cleanUrl(existing.optString("url"))
                if (dstUrl.isEmpty() && srcUrl.isNotEmpty()) existing.put("url", srcUrl)
                else if (preferSrc && srcUrl.isNotEmpty()) existing.put("url", srcUrl)

                val srcMemo = o.optString("memo").trim()
                val dstMemo = existing.optString("memo").trim()
                if (dstMemo.isEmpty() && srcMemo.isNotEmpty()) existing.put("memo", srcMemo)
                else if (preferSrc && srcMemo.isNotEmpty()) existing.put("memo", srcMemo)
            }
        }
        val out = JSONArray()
        map.values.forEach { out.put(it) }
        return out.toString()
    }

    fun mergeClusters(sourceClusterId: String, targetClusterId: String, newDomainGroup: String? = null, newTitle: String? = null) {
        if (sourceClusterId.isBlank() || targetClusterId.isBlank() || sourceClusterId == targetClusterId) return
        val db = writableDatabase
        val now = System.currentTimeMillis()
        db.beginTransaction()
        try {
            var srcEnt = "[]"
            var srcPains = "[]"
            var srcUpd = 0L
            db.rawQuery("SELECT entities_json, pains_json, updated_at_ms FROM clusters WHERE id = ? AND deleted_at_ms = 0", arrayOf(sourceClusterId)).use { c ->
                require(c.moveToFirst()) { "源课题不存在或已删除" }
                srcEnt = c.getString(0)
                srcPains = c.getString(1)
                srcUpd = c.getLong(2)
            }
            var dstEnt = "[]"
            var dstPains = "[]"
            var dstUpd = 0L
            var dstGrp = ""
            var dstTitle = ""
            db.rawQuery("SELECT entities_json, pains_json, updated_at_ms, domain_group, title FROM clusters WHERE id = ? AND deleted_at_ms = 0", arrayOf(targetClusterId)).use { c ->
                require(c.moveToFirst()) { "目标课题不存在或已删除" }
                dstEnt = c.getString(0)
                dstPains = c.getString(1)
                dstUpd = c.getLong(2)
                dstGrp = c.getString(3)
                dstTitle = c.getString(4)
            }

            var maxSort = 0
            db.rawQuery("SELECT COALESCE(MAX(sort_order), 0) FROM search_nodes WHERE cluster_id = ? AND deleted_at_ms = 0", arrayOf(targetClusterId)).use { c ->
                if (c.moveToFirst()) maxSort = c.getInt(0)
            }

            val srcNodeIds = mutableListOf<String>()
            db.rawQuery("SELECT id FROM search_nodes WHERE cluster_id = ? AND deleted_at_ms = 0 ORDER BY sort_order ASC, created_at_ms ASC", arrayOf(sourceClusterId)).use { c ->
                while (c.moveToNext()) srcNodeIds.add(c.getString(0))
            }
            srcNodeIds.forEachIndexed { idx, nid ->
                db.update(
                    "search_nodes",
                    ContentValues().apply {
                        put("cluster_id", targetClusterId)
                        put("sort_order", maxSort + (idx + 1) * 10)
                        put("updated_at_ms", now)
                    },
                    "id = ?",
                    arrayOf(nid)
                )
            }

            val mergedEnt = mergeEntitiesJsonLossless(dstEnt, srcEnt, srcUpd >= dstUpd)
            val painsSet = linkedSetOf<String>()
            for (raw in listOf(dstPains, srcPains)) {
                val arr = runCatching { JSONArray(raw) }.getOrDefault(JSONArray())
                for (i in 0 until arr.length()) {
                    val s = arr.optString(i).trim()
                    if (s.isNotEmpty()) painsSet.add(s)
                }
            }
            val mergedPainsArr = JSONArray()
            painsSet.toList().takeLast(20).forEach { mergedPainsArr.put(it) }

            db.update(
                "clusters",
                ContentValues().apply {
                    put("domain_group", newDomainGroup?.trim()?.takeIf { it.isNotEmpty() } ?: dstGrp)
                    put("title", newTitle?.trim()?.takeIf { it.isNotEmpty() } ?: dstTitle)
                    put("entities_json", mergedEnt)
                    put("pains_json", mergedPainsArr.toString())
                    put("updated_at_ms", now)
                },
                "id = ?",
                arrayOf(targetClusterId)
            )
            db.update(
                "clusters",
                ContentValues().apply {
                    put("deleted_at_ms", now)
                    put("updated_at_ms", now)
                },
                "id = ?",
                arrayOf(sourceClusterId)
            )
            db.setTransactionSuccessful()
        } finally {
            db.endTransaction()
        }
    }

    fun renameNode(nodeId: String, newTitle: String) {
        val nid = nodeId.trim()
        val title = newTitle.trim()
        if (nid.isEmpty() || title.isEmpty()) return
        val db = writableDatabase
        val now = System.currentTimeMillis()
        var cid = ""
        db.rawQuery("SELECT cluster_id FROM search_nodes WHERE id = ? AND deleted_at_ms = 0", arrayOf(nid)).use { c ->
            if (c.moveToFirst()) cid = c.getString(0)
        }
        db.update(
            "search_nodes",
            ContentValues().apply {
                put("chapter_title", title)
                put("updated_at_ms", now)
            },
            "id = ? AND deleted_at_ms = 0",
            arrayOf(nid)
        )
        if (cid.isNotEmpty()) {
            db.update("clusters", ContentValues().apply { put("updated_at_ms", now) }, "id = ?", arrayOf(cid))
        }
    }

    fun moveNodeToCluster(nodeId: String, targetClusterId: String) {
        if (nodeId.isBlank() || targetClusterId.isBlank()) return
        val db = writableDatabase
        val now = System.currentTimeMillis()
        db.beginTransaction()
        try {
            var srcClusterId = ""
            db.rawQuery("SELECT cluster_id FROM search_nodes WHERE id = ? AND deleted_at_ms = 0", arrayOf(nodeId)).use { c ->
                if (!c.moveToFirst()) return
                srcClusterId = c.getString(0)
            }
            if (srcClusterId == targetClusterId) return

            var maxSort = 0
            db.rawQuery("SELECT COALESCE(MAX(sort_order), 0) FROM search_nodes WHERE cluster_id = ? AND deleted_at_ms = 0", arrayOf(targetClusterId)).use { c ->
                if (c.moveToFirst()) maxSort = c.getInt(0)
            }
            val nextSort = maxSort + 10
            db.update(
                "search_nodes",
                ContentValues().apply {
                    put("cluster_id", targetClusterId)
                    put("parent_node_id", "")
                    put("role", "CHAPTER")
                    put("sort_order", nextSort)
                    put("updated_at_ms", now)
                },
                "id = ?",
                arrayOf(nodeId)
            )

            val childIds = mutableListOf<String>()
            db.rawQuery("SELECT id FROM search_nodes WHERE cluster_id = ? AND parent_node_id = ? AND deleted_at_ms = 0 ORDER BY sort_order ASC, created_at_ms ASC", arrayOf(srcClusterId, nodeId)).use { c ->
                while (c.moveToNext()) childIds.add(c.getString(0))
            }
            childIds.forEachIndexed { idx, cid ->
                db.update(
                    "search_nodes",
                    ContentValues().apply {
                        put("cluster_id", targetClusterId)
                        put("sort_order", nextSort + (idx + 1) * 2)
                        put("updated_at_ms", now)
                    },
                    "id = ?",
                    arrayOf(cid)
                )
            }
            db.update("clusters", ContentValues().apply { put("updated_at_ms", now) }, "id = ?", arrayOf(targetClusterId))
            autoTombstoneClusterIfEmpty(db, srcClusterId, now)
            db.setTransactionSuccessful()
        } finally {
            db.endTransaction()
        }
    }

    fun splitNodeToNewCluster(nodeId: String, newDomainGroup: String, newClusterTitle: String): String {
        val db = writableDatabase
        val now = System.currentTimeMillis()
        val newCid = UlidGen.next(now)
        db.beginTransaction()
        try {
            var srcClusterId = ""
            var chTitle = ""
            db.rawQuery("SELECT cluster_id, chapter_title FROM search_nodes WHERE id = ? AND deleted_at_ms = 0", arrayOf(nodeId)).use { c ->
                require(c.moveToFirst()) { "未找到待拆出的条目" }
                srcClusterId = c.getString(0)
                chTitle = c.getString(1)
            }
            db.insert("clusters", null, ContentValues().apply {
                put("id", newCid)
                put("domain_group", newDomainGroup.trim().ifEmpty { "未分类探索" })
                put("title", newClusterTitle.trim().ifEmpty { chTitle })
                put("entities_json", "[]")
                put("pains_json", "[]")
                put("origin", "local")
                put("created_at_ms", now)
                put("updated_at_ms", now)
                put("deleted_at_ms", 0L)
            })
            db.update(
                "search_nodes",
                ContentValues().apply {
                    put("cluster_id", newCid)
                    put("parent_node_id", "")
                    put("role", "CHAPTER")
                    put("sort_order", 10)
                    put("updated_at_ms", now)
                },
                "id = ?",
                arrayOf(nodeId)
            )
            val childIds = mutableListOf<String>()
            db.rawQuery("SELECT id FROM search_nodes WHERE cluster_id = ? AND parent_node_id = ? AND deleted_at_ms = 0 ORDER BY sort_order ASC, created_at_ms ASC", arrayOf(srcClusterId, nodeId)).use { c ->
                while (c.moveToNext()) childIds.add(c.getString(0))
            }
            childIds.forEachIndexed { idx, cid ->
                db.update(
                    "search_nodes",
                    ContentValues().apply {
                        put("cluster_id", newCid)
                        put("sort_order", 10 + (idx + 1) * 2)
                        put("updated_at_ms", now)
                    },
                    "id = ?",
                    arrayOf(cid)
                )
            }
            autoTombstoneClusterIfEmpty(db, srcClusterId, now)
            db.setTransactionSuccessful()
        } finally {
            db.endTransaction()
        }
        return newCid
    }

    fun renameCluster(clusterId: String, newDomainGroup: String, newTitle: String) {
        if (clusterId.isBlank()) return
        val now = System.currentTimeMillis()
        writableDatabase.update(
            "clusters",
            ContentValues().apply {
                if (newDomainGroup.isNotBlank()) put("domain_group", newDomainGroup.trim())
                if (newTitle.isNotBlank()) put("title", newTitle.trim())
                put("updated_at_ms", now)
            },
            "id = ? AND deleted_at_ms = 0",
            arrayOf(clusterId)
        )
    }

    fun softDeleteNode(nodeId: String) {
        if (nodeId.isBlank()) return
        val db = writableDatabase
        val now = System.currentTimeMillis()
        db.beginTransaction()
        try {
            var clusterId = ""
            db.rawQuery("SELECT cluster_id FROM search_nodes WHERE id = ?", arrayOf(nodeId)).use { c ->
                if (!c.moveToFirst()) return
                clusterId = c.getString(0)
            }
            db.update(
                "search_nodes",
                ContentValues().apply {
                    put("deleted_at_ms", now)
                    put("updated_at_ms", now)
                },
                "(id = ? OR parent_node_id = ?) AND deleted_at_ms = 0",
                arrayOf(nodeId, nodeId)
            )
            autoTombstoneClusterIfEmpty(db, clusterId, now)
            db.setTransactionSuccessful()
        } finally {
            db.endTransaction()
        }
    }

    fun softDeleteCluster(clusterId: String) {
        if (clusterId.isBlank()) return
        val db = writableDatabase
        val now = System.currentTimeMillis()
        db.update("search_nodes", ContentValues().apply { put("deleted_at_ms", now); put("updated_at_ms", now) }, "cluster_id = ? AND deleted_at_ms = 0", arrayOf(clusterId))
        db.update("clusters", ContentValues().apply { put("deleted_at_ms", now); put("updated_at_ms", now) }, "id = ?", arrayOf(clusterId))
    }

    fun listTrustedHubs(): List<TrustedHubRecord> {
        val out = mutableListOf<TrustedHubRecord>()
        readableDatabase.rawQuery(
            "SELECT hub_id, index_url, hub_title, maintainer, description, home_url, cached_index_json, last_synced_ms, added_at_ms FROM trusted_hubs ORDER BY added_at_ms ASC",
            null
        ).use { c ->
            while (c.moveToNext()) {
                out.add(
                    TrustedHubRecord(
                        hubId = c.getString(0),
                        indexUrl = c.getString(1),
                        hubTitle = c.getString(2),
                        maintainer = c.getString(3),
                        description = c.getString(4),
                        homeUrl = c.getString(5),
                        cachedIndexJson = c.getString(6),
                        lastSyncedMs = c.getLong(7),
                        addedAtMs = c.getLong(8)
                    )
                )
            }
        }
        return out
    }

    fun upsertTrustedHub(hub: TrustedHubRecord) {
        val db = writableDatabase
        val now = System.currentTimeMillis()
        var addedAt = hub.addedAtMs
        db.rawQuery("SELECT added_at_ms FROM trusted_hubs WHERE hub_id = ? OR index_url = ? LIMIT 1", arrayOf(hub.hubId, hub.indexUrl)).use { c ->
            if (c.moveToFirst() && c.getLong(0) > 0L) addedAt = c.getLong(0)
        }
        db.delete("trusted_hubs", "index_url = ? AND hub_id <> ?", arrayOf(hub.indexUrl, hub.hubId))
        db.insertWithOnConflict(
            "trusted_hubs",
            null,
            ContentValues().apply {
                put("hub_id", hub.hubId)
                put("index_url", hub.indexUrl)
                put("hub_title", hub.hubTitle)
                put("maintainer", hub.maintainer)
                put("description", hub.description)
                put("home_url", hub.homeUrl)
                put("cached_index_json", hub.cachedIndexJson)
                put("last_synced_ms", if (hub.lastSyncedMs > 0) hub.lastSyncedMs else now)
                put("added_at_ms", if (addedAt > 0) addedAt else now)
            },
            SQLiteDatabase.CONFLICT_REPLACE
        )
    }

    fun deleteTrustedHub(hubId: String) {
        if (hubId.isBlank()) return
        writableDatabase.delete("trusted_hubs", "hub_id = ?", arrayOf(hubId))
    }

    // Non-destructive AnchorHub/1.0 pack pull & incremental sync (preserves origin="local" branches & checked_steps_json!)
    fun syncImportedAnchorPack(pack: JSONObject, remoteUpdatedAtMs: Long = 0L): String {
        if (pack.optString("schema") == "AnchorBackup/1.0") {
            throw IllegalArgumentException("拒绝从公开订阅源导入私人备份文件")
        }
        val nodes = pack.optJSONArray("nodes") ?: throw IllegalArgumentException("意图包缺少章节节点")
        if (nodes.length() == 0) throw IllegalArgumentException("意图包为空")

        val now = System.currentTimeMillis()
        val syncStamp = maxOf(now, maxOf(remoteUpdatedAtMs, pack.optLong("exported_at_ms")))
        val packId = pack.optString("pack_id").trim()
        val db = writableDatabase
        db.beginTransaction()
        try {
            var existingClusterId = ""
            if (packId.isNotEmpty()) {
                db.rawQuery("SELECT id FROM clusters WHERE source_pack_id = ? AND deleted_at_ms = 0 ORDER BY updated_at_ms DESC LIMIT 1", arrayOf(packId)).use { c ->
                    if (c.moveToFirst()) existingClusterId = c.getString(0)
                }
            }

            if (existingClusterId.isEmpty()) {
                val newCid = UlidGen.next(now)
                db.insert("clusters", null, ContentValues().apply {
                    put("id", newCid)
                    put("domain_group", pack.optString("domain_group", "社区精选").ifBlank { "社区精选" })
                    put("title", pack.optString("cluster_title", "未命名攻略").ifBlank { "未命名攻略" })
                    put("entities_json", "[]")
                    put("pains_json", "[]")
                    put("origin", "imported")
                    put("source_pack_id", packId)
                    put("created_at_ms", now)
                    put("updated_at_ms", syncStamp)
                    put("deleted_at_ms", 0L)
                })
                val idMap = mutableMapOf<String, String>()
                for (i in 0 until nodes.length()) {
                    val srcId = nodes.getJSONObject(i).optString("node_id").ifBlank { "idx_$i" }
                    idMap[srcId] = UlidGen.next(now + i)
                }
                for (i in 0 until nodes.length()) {
                    val pn = nodes.getJSONObject(i)
                    val srcId = pn.optString("node_id")
                    val keyId = srcId.ifBlank { "idx_$i" }
                    val newId = idMap[keyId] ?: UlidGen.next()
                    val oldParent = pn.optString("parent_node_id")
                    val newParent = if (oldParent.isNotEmpty() && oldParent != "null") idMap[oldParent].orEmpty() else ""
                    val chTitle = pn.optString("chapter_title", "章节 ${i + 1}")
                    db.insert("search_nodes", null, ContentValues().apply {
                        put("id", newId)
                        put("cluster_id", newCid)
                        put("parent_node_id", newParent)
                        put("sort_order", pn.optInt("sort_order", (i + 1) * 10))
                        put("role", pn.optString("role", "CHAPTER"))
                        put("raw_query", chTitle)
                        put("refined_query", chTitle)
                        put("chapter_title", chTitle)
                        put("step_note", pn.optString("step_note"))
                        put("blocks_json", (pn.optJSONArray("blocks") ?: JSONArray()).toString())
                        put("origin", "imported")
                        put("source_node_id", srcId)
                        put("created_at_ms", pn.optLong("created_at_ms", now))
                        put("updated_at_ms", syncStamp)
                        put("deleted_at_ms", 0L)
                    })
                }
                db.setTransactionSuccessful()
                return newCid
            }

            // Incremental update preserving user's origin="local" branches and checked_steps_json
            val existingBySrc = mutableMapOf<String, String>()
            val existingByTitle = mutableMapOf<String, String>()
            var maxSort = 0
            db.rawQuery("SELECT id, origin, source_node_id, chapter_title, sort_order FROM search_nodes WHERE cluster_id = ? AND deleted_at_ms = 0", arrayOf(existingClusterId)).use { c ->
                while (c.moveToNext()) {
                    val lid = c.getString(0)
                    val orig = c.getString(1)
                    val sid = c.getString(2).trim()
                    val tit = c.getString(3).trim().lowercase()
                    val srt = c.getInt(4)
                    if (srt > maxSort) maxSort = srt
                    if (orig != "local") {
                        if (sid.isNotEmpty()) existingBySrc[sid] = lid
                        else if (tit.isNotEmpty() && !existingByTitle.containsKey(tit)) existingByTitle[tit] = lid
                    }
                }
            }

            val idMap = mutableMapOf<String, String>()
            val matchedLocalIds = Array(nodes.length()) { "" }
            val isExistingMatch = BooleanArray(nodes.length())
            val claimed = mutableSetOf<String>()

            for (i in 0 until nodes.length()) {
                val pn = nodes.getJSONObject(i)
                val sid = pn.optString("node_id").trim()
                val tit = pn.optString("chapter_title").trim().lowercase()
                val hit = (if (sid.isNotEmpty()) existingBySrc[sid] else null)?.takeIf { it !in claimed }
                    ?: (if (tit.isNotEmpty()) existingByTitle[tit] else null)?.takeIf { it !in claimed }
                if (hit != null) {
                    claimed.add(hit)
                    matchedLocalIds[i] = hit
                    isExistingMatch[i] = true
                    if (sid.isNotEmpty()) idMap[sid] = hit
                } else {
                    val fresh = UlidGen.next(now + i)
                    matchedLocalIds[i] = fresh
                    isExistingMatch[i] = false
                    if (sid.isNotEmpty()) idMap[sid] = fresh
                }
            }

            for (i in 0 until nodes.length()) {
                val pn = nodes.getJSONObject(i)
                val sid = pn.optString("node_id").trim()
                val oldParent = pn.optString("parent_node_id")
                val newParent = if (oldParent.isNotEmpty() && oldParent != "null") idMap[oldParent].orEmpty() else ""
                val chTitle = pn.optString("chapter_title", "章节 ${i + 1}")
                val blocksStr = (pn.optJSONArray("blocks") ?: JSONArray()).toString()
                if (isExistingMatch[i]) {
                    // Intentionally omit checked_steps_json so user's checkmarks survive!
                    db.update(
                        "search_nodes",
                        ContentValues().apply {
                            put("parent_node_id", newParent)
                            if (pn.optInt("sort_order", 0) > 0) put("sort_order", pn.optInt("sort_order"))
                            put("role", pn.optString("role", "CHAPTER"))
                            put("raw_query", chTitle)
                            put("refined_query", chTitle)
                            put("chapter_title", chTitle)
                            put("step_note", pn.optString("step_note"))
                            put("blocks_json", blocksStr)
                            put("source_node_id", sid)
                            put("updated_at_ms", syncStamp)
                        },
                        "id = ?",
                        arrayOf(matchedLocalIds[i])
                    )
                } else {
                    maxSort += 10
                    val srt = pn.optInt("sort_order", maxSort).let { if (it <= 0) maxSort else it }
                    db.insert("search_nodes", null, ContentValues().apply {
                        put("id", matchedLocalIds[i])
                        put("cluster_id", existingClusterId)
                        put("parent_node_id", newParent)
                        put("sort_order", srt)
                        put("role", pn.optString("role", "CHAPTER"))
                        put("raw_query", chTitle)
                        put("refined_query", chTitle)
                        put("chapter_title", chTitle)
                        put("step_note", pn.optString("step_note"))
                        put("blocks_json", blocksStr)
                        put("origin", "imported")
                        put("source_node_id", sid)
                        put("created_at_ms", pn.optLong("created_at_ms", now))
                        put("updated_at_ms", syncStamp)
                        put("deleted_at_ms", 0L)
                    })
                }
            }
            db.update("clusters", ContentValues().apply { put("updated_at_ms", syncStamp) }, "id = ?", arrayOf(existingClusterId))
            db.setTransactionSuccessful()
            return existingClusterId
        } finally {
            db.endTransaction()
        }
    }
}
