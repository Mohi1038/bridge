package dev.bridge.app.data

import android.content.ContentValues
import android.content.Context
import android.database.sqlite.SQLiteDatabase
import android.database.sqlite.SQLiteOpenHelper
import org.json.JSONArray

/**
 * SQLite persistence for Android transfers, per-item chunk bitmaps, and security audit logs.
 */
class BridgeDbHelper(context: Context) : SQLiteOpenHelper(context, DB_NAME, null, DB_VERSION) {
    companion object {
        private const val DB_NAME = "bridge_android.db"
        private const val DB_VERSION = 4
    }

    override fun onConfigure(db: SQLiteDatabase) {
        super.onConfigure(db)
        db.setForeignKeyConstraintsEnabled(true)
        db.enableWriteAheadLogging()
    }

    override fun onCreate(db: SQLiteDatabase) {
        db.execSQL(
            """
            CREATE TABLE IF NOT EXISTS transfers (
                id TEXT PRIMARY KEY,
                direction TEXT NOT NULL,
                kind TEXT NOT NULL,
                peer_device_id TEXT NOT NULL,
                peer_name TEXT NOT NULL,
                peer_addr TEXT NOT NULL DEFAULT '',
                status TEXT NOT NULL,
                conflict_policy TEXT NOT NULL DEFAULT 'rename',
                total_bytes INTEGER NOT NULL,
                transferred_bytes INTEGER NOT NULL DEFAULT 0,
                total_files INTEGER NOT NULL,
                error_msg TEXT NOT NULL DEFAULT '',
                created_at INTEGER NOT NULL
            );
            """.trimIndent()
        )
        db.execSQL(
            """
            CREATE TABLE IF NOT EXISTS transfer_items (
                transfer_id TEXT NOT NULL REFERENCES transfers(id) ON DELETE CASCADE,
                item_index INTEGER NOT NULL,
                rel_path TEXT NOT NULL,
                size_bytes INTEGER NOT NULL,
                sha256_expected TEXT NOT NULL,
                chunk_size INTEGER NOT NULL,
                total_chunks INTEGER NOT NULL,
                received_chunks_json TEXT NOT NULL DEFAULT '[]',
                source_uri TEXT NOT NULL DEFAULT '',
                staging_path TEXT NOT NULL DEFAULT '',
                final_path TEXT NOT NULL DEFAULT '',
                text_content TEXT NOT NULL DEFAULT '',
                status TEXT NOT NULL DEFAULT 'pending',
                PRIMARY KEY (transfer_id, item_index)
            );
            """.trimIndent()
        )
        db.execSQL(
            """
            CREATE TABLE IF NOT EXISTS audit_logs (
                id INTEGER PRIMARY KEY AUTOINCREMENT,
                event_type TEXT NOT NULL,
                actor_device_id TEXT NOT NULL DEFAULT '',
                summary TEXT NOT NULL,
                severity TEXT NOT NULL DEFAULT 'info',
                created_at INTEGER NOT NULL
            );
            """.trimIndent()
        )
        db.execSQL("CREATE INDEX IF NOT EXISTS idx_transfers_created ON transfers(created_at DESC);")
        db.execSQL("CREATE INDEX IF NOT EXISTS idx_audit_created ON audit_logs(created_at DESC);")
        createInboxTable(db)
        createHandoffsTable(db)
        createAutomationsTables(db)
    }

    override fun onUpgrade(db: SQLiteDatabase, oldVersion: Int, newVersion: Int) {
        if (oldVersion < 2) {
            createInboxTable(db)
        }
        if (oldVersion < 3) {
            createHandoffsTable(db)
        }
        if (oldVersion < 4) {
            createAutomationsTables(db)
        }
    }

    private fun createAutomationsTables(db: SQLiteDatabase) {
        db.execSQL(
            """
            CREATE TABLE IF NOT EXISTS automation_rules (
                id TEXT PRIMARY KEY,
                name TEXT NOT NULL,
                description TEXT NOT NULL DEFAULT '',
                enabled INTEGER NOT NULL DEFAULT 0,
                require_confirm INTEGER NOT NULL DEFAULT 0,
                trigger_type TEXT NOT NULL,
                cond_device_id TEXT NOT NULL DEFAULT '',
                cond_kind TEXT NOT NULL DEFAULT '',
                cond_contains TEXT NOT NULL DEFAULT '',
                action_type TEXT NOT NULL,
                action_param TEXT NOT NULL DEFAULT '',
                created_at INTEGER NOT NULL,
                updated_at INTEGER NOT NULL
            );
            """.trimIndent()
        )
        db.execSQL(
            """
            CREATE TABLE IF NOT EXISTS automation_runs (
                id TEXT PRIMARY KEY,
                rule_id TEXT NOT NULL,
                rule_name TEXT NOT NULL,
                trigger_type TEXT NOT NULL,
                target_id TEXT NOT NULL DEFAULT '',
                target_ref TEXT NOT NULL DEFAULT '',
                action_type TEXT NOT NULL,
                action_param TEXT NOT NULL DEFAULT '',
                status TEXT NOT NULL,
                summary TEXT NOT NULL DEFAULT '',
                created_at INTEGER NOT NULL
            );
            """.trimIndent()
        )
        db.execSQL("CREATE INDEX IF NOT EXISTS idx_auto_runs_created ON automation_runs(created_at DESC);")
    }

    private fun createHandoffsTable(db: SQLiteDatabase) {
        db.execSQL(
            """
            CREATE TABLE IF NOT EXISTS handoffs (
                id TEXT PRIMARY KEY,
                direction TEXT NOT NULL,
                content_type TEXT NOT NULL,
                source_device_id TEXT NOT NULL DEFAULT '',
                source_device_name TEXT NOT NULL DEFAULT '',
                destination_device_id TEXT NOT NULL DEFAULT '',
                title TEXT NOT NULL,
                url TEXT NOT NULL DEFAULT '',
                selected_text TEXT NOT NULL DEFAULT '',
                note TEXT NOT NULL DEFAULT '',
                file_ref TEXT NOT NULL DEFAULT '',
                tags_json TEXT NOT NULL DEFAULT '[]',
                status TEXT NOT NULL DEFAULT 'active',
                created_at INTEGER NOT NULL,
                updated_at INTEGER NOT NULL
            );
            """.trimIndent()
        )
        db.execSQL("CREATE INDEX IF NOT EXISTS idx_handoffs_updated ON handoffs(updated_at DESC);")
    }

    private fun createInboxTable(db: SQLiteDatabase) {
        db.execSQL(
            """
            CREATE TABLE IF NOT EXISTS inbox_items (
                id TEXT PRIMARY KEY,
                kind TEXT NOT NULL,
                title TEXT NOT NULL,
                body TEXT NOT NULL DEFAULT '',
                rel_path TEXT NOT NULL DEFAULT '',
                local_path TEXT NOT NULL DEFAULT '',
                sha256 TEXT NOT NULL DEFAULT '',
                mime_type TEXT NOT NULL DEFAULT '',
                size_bytes INTEGER NOT NULL DEFAULT 0,
                source_device_id TEXT NOT NULL DEFAULT '',
                source_device_name TEXT NOT NULL DEFAULT '',
                source_app TEXT NOT NULL DEFAULT '',
                transfer_id TEXT NOT NULL DEFAULT '',
                tags_json TEXT NOT NULL DEFAULT '[]',
                pinned INTEGER NOT NULL DEFAULT 0,
                archived INTEGER NOT NULL DEFAULT 0,
                deleted_at INTEGER NOT NULL DEFAULT 0,
                created_at INTEGER NOT NULL,
                updated_at INTEGER NOT NULL
            );
            """.trimIndent()
        )
        db.execSQL("CREATE INDEX IF NOT EXISTS idx_inbox_created ON inbox_items(pinned DESC, updated_at DESC);")
        db.execSQL("CREATE INDEX IF NOT EXISTS idx_inbox_sha256 ON inbox_items(sha256);")
    }

    fun recoverInterruptedTransfers() {
        val cv = ContentValues().apply {
            put("status", "paused")
            put("error_msg", "Interrupted by restart — tap Resume")
        }
        writableDatabase.update("transfers", cv, "status IN ('in_progress', 'queued')", null)
    }

    fun upsertTransfer(tr: TransferRecord) {
        val db = writableDatabase
        db.beginTransaction()
        try {
            val tValues = ContentValues().apply {
                put("id", tr.id)
                put("direction", tr.direction)
                put("kind", tr.kind)
                put("peer_device_id", tr.peerDeviceId)
                put("peer_name", tr.peerName)
                put("peer_addr", tr.peerAddr)
                put("status", tr.status)
                put("conflict_policy", tr.conflictPolicy)
                put("total_bytes", tr.totalBytes)
                put("transferred_bytes", tr.transferredBytes)
                put("total_files", tr.totalFiles)
                put("error_msg", tr.errorMsg)
                put("created_at", tr.createdAt)
            }
            db.insertWithOnConflict("transfers", null, tValues, SQLiteDatabase.CONFLICT_REPLACE)

            tr.items.forEach { item ->
                val chunksArr = JSONArray()
                item.receivedChunks.sorted().forEach { chunksArr.put(it) }
                val iValues = ContentValues().apply {
                    put("transfer_id", tr.id)
                    put("item_index", item.itemIndex)
                    put("rel_path", item.relPath)
                    put("size_bytes", item.sizeBytes)
                    put("sha256_expected", item.sha256Expected)
                    put("chunk_size", item.chunkSize)
                    put("total_chunks", item.totalChunks)
                    put("received_chunks_json", chunksArr.toString())
                    put("source_uri", item.sourceUri)
                    put("staging_path", item.stagingPath)
                    put("final_path", item.finalPath)
                    put("text_content", item.textContent)
                    put("status", item.status)
                }
                db.insertWithOnConflict("transfer_items", null, iValues, SQLiteDatabase.CONFLICT_REPLACE)
            }
            db.setTransactionSuccessful()
        } finally {
            db.endTransaction()
        }
    }

    fun loadTransfers(limit: Int = 100): List<TransferRecord> {
        val db = readableDatabase
        val out = mutableListOf<TransferRecord>()
        db.rawQuery(
            "SELECT id, direction, kind, peer_device_id, peer_name, peer_addr, status, conflict_policy, total_bytes, transferred_bytes, total_files, error_msg, created_at FROM transfers ORDER BY created_at DESC LIMIT ?",
            arrayOf(limit.toString()),
        ).use { c ->
            while (c.moveToNext()) {
                val id = c.getString(0)
                out.add(
                    TransferRecord(
                        id = id,
                        direction = c.getString(1),
                        kind = c.getString(2),
                        peerDeviceId = c.getString(3),
                        peerName = c.getString(4),
                        peerAddr = c.getString(5),
                        status = c.getString(6),
                        conflictPolicy = c.getString(7),
                        totalBytes = c.getLong(8),
                        transferredBytes = c.getLong(9),
                        totalFiles = c.getInt(10),
                        errorMsg = c.getString(11),
                        createdAt = c.getLong(12),
                        items = loadItems(db, id),
                    )
                )
            }
        }
        return out
    }

    private fun loadItems(db: SQLiteDatabase, transferId: String): List<TransferItemState> {
        val items = mutableListOf<TransferItemState>()
        db.rawQuery(
            "SELECT item_index, rel_path, size_bytes, sha256_expected, chunk_size, total_chunks, received_chunks_json, source_uri, staging_path, final_path, text_content, status FROM transfer_items WHERE transfer_id = ? ORDER BY item_index ASC",
            arrayOf(transferId),
        ).use { c ->
            while (c.moveToNext()) {
                val received = mutableSetOf<Int>()
                val arr = runCatching { JSONArray(c.getString(6)) }.getOrNull()
                if (arr != null) {
                    for (i in 0 until arr.length()) received.add(arr.getInt(i))
                }
                items.add(
                    TransferItemState(
                        itemIndex = c.getInt(0),
                        relPath = c.getString(1),
                        sizeBytes = c.getLong(2),
                        sha256Expected = c.getString(3),
                        chunkSize = c.getLong(4),
                        totalChunks = c.getInt(5),
                        receivedChunks = received,
                        sourceUri = c.getString(7),
                        stagingPath = c.getString(8),
                        finalPath = c.getString(9),
                        textContent = c.getString(10),
                        status = c.getString(11),
                    )
                )
            }
        }
        return items
    }

    fun recordAuditLog(eventType: String, actorDeviceId: String, summary: String, severity: String) {
        val db = writableDatabase
        val cv = ContentValues().apply {
            put("event_type", eventType)
            put("actor_device_id", actorDeviceId)
            put("summary", summary)
            put("severity", severity)
            put("created_at", System.currentTimeMillis())
        }
        db.insert("audit_logs", null, cv)
        db.execSQL("DELETE FROM audit_logs WHERE id NOT IN (SELECT id FROM audit_logs ORDER BY id DESC LIMIT 500)")
    }

    fun loadAuditLogs(limit: Int = 50): List<AuditLogRecord> {
        val out = mutableListOf<AuditLogRecord>()
        readableDatabase.rawQuery(
            "SELECT id, event_type, actor_device_id, summary, severity, created_at FROM audit_logs ORDER BY id DESC LIMIT ?",
            arrayOf(limit.toString()),
        ).use { c ->
            while (c.moveToNext()) {
                out.add(
                    AuditLogRecord(
                        id = c.getLong(0),
                        eventType = c.getString(1),
                        actorDeviceId = c.getString(2),
                        summary = c.getString(3),
                        severity = c.getString(4),
                        createdAt = c.getLong(5),
                    )
                )
            }
        }
        return out
    }

    fun findActiveInboxBySha(sha: String, kind: String): InboxItemRecord? {
        if (sha.isBlank()) return null
        readableDatabase.rawQuery(
            """
            SELECT id, kind, title, body, rel_path, local_path, sha256, mime_type, size_bytes,
                   source_device_id, source_device_name, source_app, transfer_id, tags_json,
                   pinned, archived, deleted_at, created_at, updated_at
            FROM inbox_items WHERE sha256 = ? AND kind = ? AND deleted_at = 0 ORDER BY updated_at DESC LIMIT 1
            """.trimIndent(),
            arrayOf(sha, kind),
        ).use { c ->
            return if (c.moveToFirst()) readInboxRow(c) else null
        }
    }

    fun upsertInboxItem(item: InboxItemRecord) {
        val arr = JSONArray()
        item.tags.forEach { arr.put(it) }
        val cv = ContentValues().apply {
            put("id", item.id)
            put("kind", item.kind)
            put("title", item.title)
            put("body", item.body)
            put("rel_path", item.relPath)
            put("local_path", item.localPath)
            put("sha256", item.sha256)
            put("mime_type", item.mimeType)
            put("size_bytes", item.sizeBytes)
            put("source_device_id", item.sourceDeviceId)
            put("source_device_name", item.sourceDeviceName)
            put("source_app", item.sourceApp)
            put("transfer_id", item.transferId)
            put("tags_json", arr.toString())
            put("pinned", if (item.pinned) 1 else 0)
            put("archived", if (item.archived) 1 else 0)
            put("deleted_at", item.deletedAt)
            put("created_at", item.createdAt)
            put("updated_at", item.updatedAt)
        }
        writableDatabase.insertWithOnConflict("inbox_items", null, cv, SQLiteDatabase.CONFLICT_REPLACE)
    }

    fun loadInboxItems(limit: Int = 300): List<InboxItemRecord> {
        val out = mutableListOf<InboxItemRecord>()
        readableDatabase.rawQuery(
            """
            SELECT id, kind, title, body, rel_path, local_path, sha256, mime_type, size_bytes,
                   source_device_id, source_device_name, source_app, transfer_id, tags_json,
                   pinned, archived, deleted_at, created_at, updated_at
            FROM inbox_items ORDER BY pinned DESC, updated_at DESC LIMIT ?
            """.trimIndent(),
            arrayOf(limit.toString()),
        ).use { c ->
            while (c.moveToNext()) out.add(readInboxRow(c))
        }
        return out
    }

    fun setInboxPinned(id: String, pinned: Boolean) {
        val cv = ContentValues().apply {
            put("pinned", if (pinned) 1 else 0)
            put("updated_at", System.currentTimeMillis())
        }
        writableDatabase.update("inbox_items", cv, "id = ?", arrayOf(id))
    }

    fun setInboxArchived(id: String, archived: Boolean) {
        val cv = ContentValues().apply {
            put("archived", if (archived) 1 else 0)
            put("updated_at", System.currentTimeMillis())
        }
        writableDatabase.update("inbox_items", cv, "id = ?", arrayOf(id))
    }

    fun updateInboxTags(id: String, tags: List<String>) {
        val arr = JSONArray()
        tags.forEach { arr.put(it) }
        val cv = ContentValues().apply {
            put("tags_json", arr.toString())
            put("updated_at", System.currentTimeMillis())
        }
        writableDatabase.update("inbox_items", cv, "id = ?", arrayOf(id))
    }

    fun softDeleteInboxItem(id: String) {
        val now = System.currentTimeMillis()
        val cv = ContentValues().apply {
            put("deleted_at", now)
            put("pinned", 0)
            put("updated_at", now)
        }
        writableDatabase.update("inbox_items", cv, "id = ?", arrayOf(id))
    }

    fun restoreInboxItem(id: String) {
        val cv = ContentValues().apply {
            put("deleted_at", 0L)
            put("archived", 0)
            put("updated_at", System.currentTimeMillis())
        }
        writableDatabase.update("inbox_items", cv, "id = ?", arrayOf(id))
    }

    fun emptyInboxTrash() {
        writableDatabase.delete("inbox_items", "deleted_at > 0", null)
    }

    fun purgeExpiredTrash(cutoffMs: Long) {
        writableDatabase.delete("inbox_items", "deleted_at > 0 AND deleted_at < ?", arrayOf(cutoffMs.toString()))
    }

    private fun readInboxRow(c: android.database.Cursor): InboxItemRecord {
        val tags = mutableListOf<String>()
        val arr = runCatching { JSONArray(c.getString(13)) }.getOrNull()
        if (arr != null) {
            for (i in 0 until arr.length()) tags.add(arr.getString(i))
        }
        return InboxItemRecord(
            id = c.getString(0),
            kind = c.getString(1),
            title = c.getString(2),
            body = c.getString(3),
            relPath = c.getString(4),
            localPath = c.getString(5),
            sha256 = c.getString(6),
            mimeType = c.getString(7),
            sizeBytes = c.getLong(8),
            sourceDeviceId = c.getString(9),
            sourceDeviceName = c.getString(10),
            sourceApp = c.getString(11),
            transferId = c.getString(12),
            tags = tags,
            pinned = c.getInt(14) != 0,
            archived = c.getInt(15) != 0,
            deletedAt = c.getLong(16),
            createdAt = c.getLong(17),
            updatedAt = c.getLong(18),
        )
    }

    fun upsertHandoff(h: HandoffPackageRecord) {
        val arr = JSONArray()
        h.tags.forEach { arr.put(it) }
        val cv = ContentValues().apply {
            put("id", h.id)
            put("direction", h.direction)
            put("content_type", h.contentType)
            put("source_device_id", h.sourceDeviceId)
            put("source_device_name", h.sourceDeviceName)
            put("destination_device_id", h.destinationDeviceId)
            put("title", h.title)
            put("url", h.url)
            put("selected_text", h.selectedText)
            put("note", h.note)
            put("file_ref", h.fileRef)
            put("tags_json", arr.toString())
            put("status", h.status)
            put("created_at", h.createdAt)
            put("updated_at", h.updatedAt)
        }
        writableDatabase.insertWithOnConflict("handoffs", null, cv, SQLiteDatabase.CONFLICT_REPLACE)
    }

    fun loadHandoffs(limit: Int = 100): List<HandoffPackageRecord> {
        val out = mutableListOf<HandoffPackageRecord>()
        readableDatabase.rawQuery(
            """
            SELECT id, direction, content_type, source_device_id, source_device_name, destination_device_id,
                   title, url, selected_text, note, file_ref, tags_json, status, created_at, updated_at
            FROM handoffs WHERE status != 'dismissed' ORDER BY updated_at DESC LIMIT ?
            """.trimIndent(),
            arrayOf(limit.toString()),
        ).use { c ->
            while (c.moveToNext()) {
                val tags = mutableListOf<String>()
                val arr = runCatching { JSONArray(c.getString(11)) }.getOrNull()
                if (arr != null) {
                    for (i in 0 until arr.length()) tags.add(arr.getString(i))
                }
                out.add(
                    HandoffPackageRecord(
                        id = c.getString(0),
                        direction = c.getString(1),
                        contentType = c.getString(2),
                        sourceDeviceId = c.getString(3),
                        sourceDeviceName = c.getString(4),
                        destinationDeviceId = c.getString(5),
                        title = c.getString(6),
                        url = c.getString(7),
                        selectedText = c.getString(8),
                        note = c.getString(9),
                        fileRef = c.getString(10),
                        tags = tags,
                        status = c.getString(12),
                        createdAt = c.getLong(13),
                        updatedAt = c.getLong(14),
                    )
                )
            }
        }
        return out
    }

    fun updateHandoffStatus(id: String, status: String) {
        val cv = ContentValues().apply {
            put("status", status)
            put("updated_at", System.currentTimeMillis())
        }
        writableDatabase.update("handoffs", cv, "id = ?", arrayOf(id))
    }

    fun upsertAutomationRule(r: AutomationRuleRecord) {
        val cv = ContentValues().apply {
            put("id", r.id)
            put("name", r.name)
            put("description", r.description)
            put("enabled", if (r.enabled) 1 else 0)
            put("require_confirm", if (r.requireConfirm) 1 else 0)
            put("trigger_type", r.triggerType)
            put("cond_device_id", r.condDeviceId)
            put("cond_kind", r.condKind)
            put("cond_contains", r.condContains)
            put("action_type", r.actionType)
            put("action_param", r.actionParam)
            put("created_at", r.createdAt)
            put("updated_at", r.updatedAt)
        }
        writableDatabase.insertWithOnConflict("automation_rules", null, cv, SQLiteDatabase.CONFLICT_REPLACE)
    }

    fun loadAutomationRules(): List<AutomationRuleRecord> {
        val out = mutableListOf<AutomationRuleRecord>()
        readableDatabase.rawQuery(
            "SELECT id, name, description, enabled, require_confirm, trigger_type, cond_device_id, cond_kind, cond_contains, action_type, action_param, created_at, updated_at FROM automation_rules ORDER BY created_at ASC",
            null,
        ).use { c ->
            while (c.moveToNext()) {
                out.add(
                    AutomationRuleRecord(
                        id = c.getString(0),
                        name = c.getString(1),
                        description = c.getString(2),
                        enabled = c.getInt(3) != 0,
                        requireConfirm = c.getInt(4) != 0,
                        triggerType = c.getString(5),
                        condDeviceId = c.getString(6),
                        condKind = c.getString(7),
                        condContains = c.getString(8),
                        actionType = c.getString(9),
                        actionParam = c.getString(10),
                        createdAt = c.getLong(11),
                        updatedAt = c.getLong(12),
                    )
                )
            }
        }
        return out
    }

    fun toggleAutomationRule(id: String, enabled: Boolean) {
        val cv = ContentValues().apply {
            put("enabled", if (enabled) 1 else 0)
            put("updated_at", System.currentTimeMillis())
        }
        writableDatabase.update("automation_rules", cv, "id = ?", arrayOf(id))
    }

    fun deleteAutomationRule(id: String) {
        writableDatabase.delete("automation_rules", "id = ?", arrayOf(id))
    }

    fun recordAutomationRun(run: AutomationRunRecord) {
        val cv = ContentValues().apply {
            put("id", run.id)
            put("rule_id", run.ruleId)
            put("rule_name", run.ruleName)
            put("trigger_type", run.triggerType)
            put("target_id", run.targetId)
            put("target_ref", run.targetRef)
            put("action_type", run.actionType)
            put("action_param", run.actionParam)
            put("status", run.status)
            put("summary", run.summary)
            put("created_at", run.createdAt)
        }
        writableDatabase.insertWithOnConflict("automation_runs", null, cv, SQLiteDatabase.CONFLICT_REPLACE)
        writableDatabase.execSQL("DELETE FROM automation_runs WHERE id NOT IN (SELECT id FROM automation_runs ORDER BY created_at DESC LIMIT 200)")
    }

    fun updateAutomationRunStatus(id: String, status: String, summary: String) {
        val cv = ContentValues().apply {
            put("status", status)
            put("summary", summary)
        }
        writableDatabase.update("automation_runs", cv, "id = ?", arrayOf(id))
    }

    fun loadAutomationRuns(limit: Int = 50): List<AutomationRunRecord> {
        val out = mutableListOf<AutomationRunRecord>()
        readableDatabase.rawQuery(
            "SELECT id, rule_id, rule_name, trigger_type, target_id, target_ref, action_type, action_param, status, summary, created_at FROM automation_runs ORDER BY created_at DESC LIMIT ?",
            arrayOf(limit.toString()),
        ).use { c ->
            while (c.moveToNext()) {
                out.add(
                    AutomationRunRecord(
                        id = c.getString(0),
                        ruleId = c.getString(1),
                        ruleName = c.getString(2),
                        triggerType = c.getString(3),
                        targetId = c.getString(4),
                        targetRef = c.getString(5),
                        actionType = c.getString(6),
                        actionParam = c.getString(7),
                        status = c.getString(8),
                        summary = c.getString(9),
                        createdAt = c.getLong(10),
                    )
                )
            }
        }
        return out
    }
}
