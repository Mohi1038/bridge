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
        private const val DB_VERSION = 1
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
    }

    override fun onUpgrade(db: SQLiteDatabase, oldVersion: Int, newVersion: Int) {
        // Versioned migrations go here cleanly when DB_VERSION increments.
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
}
