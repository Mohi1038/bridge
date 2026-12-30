package dev.bridge.app.data

import android.content.Context
import android.os.Build
import dev.bridge.app.crypto.BridgeIdentity
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import org.json.JSONArray
import org.json.JSONObject
import java.io.File

/**
 * Thread-safe persistent repository for trusted devices, SQLite-backed transfers & chunk bitmaps,
 * clipboard history, anti-loop hash ring buffer, and security audit logs on Android.
 */
class BridgeRepository(private val context: Context) {
    private val lock = Any()
    private val dbHelper = BridgeDbHelper(context)
    private val devicesFile = File(context.filesDir, "trusted_devices.json")
    private val settingsFile = File(context.filesDir, "settings.json")
    private val clipboardFile = File(context.filesDir, "clipboard.json")

    private val recentRemoteClipHashes = ArrayDeque<String>(16)

    private val _trustedDevices = MutableStateFlow<List<TrustedDevice>>(emptyList())
    val trustedDevices: StateFlow<List<TrustedDevice>> = _trustedDevices.asStateFlow()

    private val _transfers = MutableStateFlow<List<TransferRecord>>(emptyList())
    val transfers: StateFlow<List<TransferRecord>> = _transfers.asStateFlow()

    private val _clipboard = MutableStateFlow<List<ClipboardItem>>(emptyList())
    val clipboard: StateFlow<List<ClipboardItem>> = _clipboard.asStateFlow()

    private val _pendingPairs = MutableStateFlow<List<PendingPairSession>>(emptyList())
    val pendingPairs: StateFlow<List<PendingPairSession>> = _pendingPairs.asStateFlow()

    private val _settings = MutableStateFlow(loadSettings())
    val settings: StateFlow<AppSettings> = _settings.asStateFlow()

    private val _clipboardPaused = MutableStateFlow(false)
    val clipboardPaused: StateFlow<Boolean> = _clipboardPaused.asStateFlow()

    private val _auditLogs = MutableStateFlow<List<AuditLogRecord>>(emptyList())
    val auditLogs: StateFlow<List<AuditLogRecord>> = _auditLogs.asStateFlow()

    private val _inboxItems = MutableStateFlow<List<InboxItemRecord>>(emptyList())
    val inboxItems: StateFlow<List<InboxItemRecord>> = _inboxItems.asStateFlow()

    private val _handoffs = MutableStateFlow<List<HandoffPackageRecord>>(emptyList())
    val handoffs: StateFlow<List<HandoffPackageRecord>> = _handoffs.asStateFlow()

    private val _automationRules = MutableStateFlow<List<AutomationRuleRecord>>(emptyList())
    val automationRules: StateFlow<List<AutomationRuleRecord>> = _automationRules.asStateFlow()

    private val _automationRuns = MutableStateFlow<List<AutomationRunRecord>>(emptyList())
    val automationRuns: StateFlow<List<AutomationRunRecord>> = _automationRuns.asStateFlow()

    private val seenAutomationKeys = HashSet<String>()

    val stagingDir: File = File(context.filesDir, "bridge_staging").apply { mkdirs() }

    init {
        synchronized(lock) {
            _trustedDevices.value = loadDevices()
            _clipboard.value = loadClipboard()
            dbHelper.recoverInterruptedTransfers()
            dbHelper.purgeExpiredTrash(System.currentTimeMillis() - 30L * 24 * 60 * 60 * 1000)
            _transfers.value = dbHelper.loadTransfers()
            _auditLogs.value = dbHelper.loadAuditLogs()
            _inboxItems.value = dbHelper.loadInboxItems()
            _handoffs.value = dbHelper.loadHandoffs()
            seedDefaultAutomationTemplatesLocked()
            _automationRules.value = dbHelper.loadAutomationRules()
            _automationRuns.value = dbHelper.loadAutomationRuns()
        }
    }

    fun getSettings(): AppSettings = _settings.value

    fun updateSettings(next: AppSettings) {
        synchronized(lock) {
            _settings.value = next
            val obj = JSONObject().apply {
                put("deviceName", next.deviceName)
                put("listenPort", next.listenPort)
                put("conflictPolicy", next.conflictPolicy)
                put("autoAcceptTrusted", next.autoAcceptTrusted)
                put("clipboardSync", next.clipboardSync)
                put("autoSyncScreenshots", next.autoSyncScreenshots)
                put("notificationMirrorEnabled", next.notificationMirrorEnabled)
                put("mirrorOnlyOtp", next.mirrorOnlyOtp)
                put("quietMode", next.quietMode)
                put("remoteRelayEnabled", next.remoteRelayEnabled)
                put("relayServerUrl", next.relayServerUrl)
                put("themeMode", next.themeMode.takeIf { it in setOf("system", "dark", "light") } ?: "system")
            }
            settingsFile.writeText(obj.toString())
        }
    }

    fun setClipboardPaused(paused: Boolean) {
        _clipboardPaused.value = paused
    }

    fun upsertTrustedDevice(dev: TrustedDevice) {
        synchronized(lock) {
            val next = _trustedDevices.value.filterNot { it.deviceId == dev.deviceId } + dev
            _trustedDevices.value = next.sortedByDescending { it.lastSeenAt }
            saveDevices(_trustedDevices.value)
        }
    }

    fun getTrustedDevice(deviceId: String): TrustedDevice? =
        _trustedDevices.value.firstOrNull { it.deviceId == deviceId }

    fun revokeDevice(deviceId: String) {
        synchronized(lock) {
            val next = _trustedDevices.value.map {
                if (it.deviceId == deviceId) it.copy(revoked = true, autoAccept = false, allowClipboard = false) else it
            }
            _trustedDevices.value = next
            saveDevices(next)
            recordAuditLog("device_revoked", deviceId, "Revoked trusted device ${deviceId.take(12)}", "critical")
        }
    }

    fun removeDevice(deviceId: String) {
        synchronized(lock) {
            val next = _trustedDevices.value.filterNot { it.deviceId == deviceId }
            _trustedDevices.value = next
            saveDevices(next)
        }
    }

    fun addPendingPair(session: PendingPairSession) {
        synchronized(lock) {
            _pendingPairs.value = _pendingPairs.value.filterNot { it.sessionId == session.sessionId } + session
            recordAuditLog("pair_pending", session.peer.deviceId, "Pending SAS verification for ${session.peer.name}", "info")
        }
    }

    fun confirmPendingPair(sessionId: String): TrustedDevice? {
        synchronized(lock) {
            val sess = _pendingPairs.value.firstOrNull { it.sessionId == sessionId } ?: return null
            _pendingPairs.value = _pendingPairs.value.filterNot { it.sessionId == sessionId }
            upsertTrustedDevice(sess.peer)
            recordAuditLog("pair_confirmed", sess.peer.deviceId, "Confirmed SAS pairing with ${sess.peer.name}", "info")
            return sess.peer
        }
    }

    fun rejectPendingPair(sessionId: String) {
        synchronized(lock) {
            val sess = _pendingPairs.value.firstOrNull { it.sessionId == sessionId }
            _pendingPairs.value = _pendingPairs.value.filterNot { it.sessionId == sessionId }
            if (sess != null) {
                recordAuditLog("pair_rejected", sess.peer.deviceId, "Rejected pairing from ${sess.peer.name}", "warning")
            }
        }
    }

    fun upsertTransfer(tr: TransferRecord, persistToDb: Boolean = true) {
        synchronized(lock) {
            val existingIdx = _transfers.value.indexOfFirst { it.id == tr.id }
            _transfers.value = if (existingIdx >= 0) {
                _transfers.value.toMutableList().apply { this[existingIdx] = tr }
            } else {
                listOf(tr) + _transfers.value
            }
            if (persistToDb) {
                dbHelper.upsertTransfer(tr)
            }
        }
    }

    fun getTransfer(id: String): TransferRecord? = _transfers.value.firstOrNull { it.id == id }

    fun recordRemoteClipboardHash(content: String) {
        val hash = BridgeIdentity.sha256Hex(content.toByteArray(Charsets.UTF_8))
        synchronized(lock) {
            if (recentRemoteClipHashes.size >= 16) recentRemoteClipHashes.removeFirst()
            recentRemoteClipHashes.addLast(hash)
        }
    }

    fun isRecentRemoteClipboard(content: String): Boolean {
        val hash = BridgeIdentity.sha256Hex(content.toByteArray(Charsets.UTF_8))
        synchronized(lock) {
            return hash in recentRemoteClipHashes
        }
    }

    fun addClipboardItem(item: ClipboardItem) {
        synchronized(lock) {
            val next = (listOf(item) + _clipboard.value).take(100)
            _clipboard.value = next
            saveClipboard(next)
        }
    }

    fun recordAuditLog(eventType: String, actorDeviceId: String, summary: String, severity: String = "info") {
        synchronized(lock) {
            dbHelper.recordAuditLog(eventType, actorDeviceId, summary, severity)
            _auditLogs.value = dbHelper.loadAuditLogs()
        }
    }

    fun createLocalInboxNote(title: String, body: String, tags: List<String> = emptyList(), deviceName: String = "Android"): InboxItemRecord {
        val cleanBody = body.trim()
        val cleanTitle = title.trim().ifBlank { deriveInboxTitle(cleanBody, "Untitled note") }
        val kind = if (title.isBlank() && classifyClipboardType(cleanBody) == "url") "url" else "note"
        val now = System.currentTimeMillis()
        val item = InboxItemRecord(
            id = java.util.UUID.randomUUID().toString(),
            kind = kind,
            title = cleanTitle,
            body = cleanBody,
            sha256 = BridgeIdentity.sha256Hex("$cleanTitle\n$cleanBody".toByteArray(Charsets.UTF_8)),
            mimeType = "text/plain",
            sizeBytes = cleanBody.length.toLong(),
            sourceDeviceName = deviceName,
            sourceApp = "Bridge",
            tags = normalizeTags(tags),
            createdAt = now,
            updatedAt = now,
        )
        upsertInboxWithDedup(item)
        return item
    }

    fun createLocalInboxFile(
        fileName: String,
        localPath: String,
        sha256: String,
        mimeType: String,
        sizeBytes: Long,
        tags: List<String> = listOf("browser-drop"),
        deviceName: String = "Browser Drop",
    ): InboxItemRecord {
        val now = System.currentTimeMillis()
        val kind = when {
            mimeType.startsWith("image/") -> "image"
            mimeType.startsWith("application/pdf") || mimeType.startsWith("text/") -> "document"
            else -> "file"
        }
        val item = InboxItemRecord(
            id = java.util.UUID.randomUUID().toString(),
            kind = kind,
            title = fileName,
            relPath = fileName,
            localPath = localPath,
            sha256 = sha256,
            mimeType = mimeType,
            sizeBytes = sizeBytes,
            sourceDeviceName = deviceName,
            sourceApp = "Browser Drop",
            tags = normalizeTags(tags),
            createdAt = now,
            updatedAt = now,
        )
        upsertInboxWithDedup(item)
        return item
    }

    fun ingestTransferToInbox(tr: TransferRecord) {
        if (tr.direction != "receive" || tr.status != "completed") return
        val now = System.currentTimeMillis()
        tr.items.forEach { it ->
            if (it.status == "skipped") return@forEach
            val item = if (tr.kind == "text" || tr.kind == "url") {
                val k = classifyClipboardType(it.textContent).let { ct -> if (ct == "text") "text" else ct }
                InboxItemRecord(
                    id = java.util.UUID.randomUUID().toString(),
                    kind = k,
                    title = deriveInboxTitle(it.textContent, "Shared $k"),
                    body = it.textContent,
                    sha256 = BridgeIdentity.sha256Hex(it.textContent.toByteArray(Charsets.UTF_8)),
                    mimeType = "text/plain",
                    sizeBytes = it.textContent.length.toLong(),
                    sourceDeviceId = tr.peerDeviceId,
                    sourceDeviceName = tr.peerName,
                    transferId = tr.id,
                    createdAt = now,
                    updatedAt = now,
                )
            } else {
                InboxItemRecord(
                    id = java.util.UUID.randomUUID().toString(),
                    kind = classifyFileKind(it.relPath),
                    title = File(it.relPath).name.ifBlank { it.relPath },
                    relPath = it.relPath,
                    localPath = it.finalPath,
                    sha256 = it.sha256Expected,
                    sizeBytes = it.sizeBytes,
                    sourceDeviceId = tr.peerDeviceId,
                    sourceDeviceName = tr.peerName,
                    transferId = tr.id,
                    createdAt = now,
                    updatedAt = now,
                )
            }
            upsertInboxWithDedup(item)
        }
    }

    fun ingestClipboardToInbox(entry: ClipboardItem) {
        val kind = if (entry.contentType == "text") "clipboard" else entry.contentType
        val item = InboxItemRecord(
            id = java.util.UUID.randomUUID().toString(),
            kind = kind,
            title = deriveInboxTitle(entry.content, "Clipboard item"),
            body = entry.content,
            sha256 = BridgeIdentity.sha256Hex(entry.content.toByteArray(Charsets.UTF_8)),
            mimeType = "text/plain",
            sizeBytes = entry.content.length.toLong(),
            sourceDeviceId = entry.peerDeviceId,
            sourceDeviceName = entry.peerName,
            createdAt = entry.createdAt,
            updatedAt = entry.createdAt,
        )
        upsertInboxWithDedup(item)
    }

    private fun upsertInboxWithDedup(item: InboxItemRecord) {
        synchronized(lock) {
            val existing = dbHelper.findActiveInboxBySha(item.sha256, item.kind)
            val merged = if (existing != null) {
                existing.copy(
                    updatedAt = item.updatedAt,
                    sourceDeviceId = item.sourceDeviceId,
                    sourceDeviceName = item.sourceDeviceName,
                    localPath = item.localPath.ifBlank { existing.localPath },
                    transferId = item.transferId.ifBlank { existing.transferId },
                    archived = false,
                )
            } else {
                item
            }
            dbHelper.upsertInboxItem(merged)
            _inboxItems.value = dbHelper.loadInboxItems()
        }
        evaluateAutomations(
            triggerType = "inbox_added",
            targetId = item.id,
            deviceId = item.sourceDeviceId,
            kind = item.kind,
            searchText = "${item.title}\n${item.relPath}\n${item.body}",
            targetRef = item.localPath.ifBlank { item.body },
        )
    }

    fun toggleInboxPin(id: String, pinned: Boolean) {
        synchronized(lock) {
            dbHelper.setInboxPinned(id, pinned)
            _inboxItems.value = dbHelper.loadInboxItems()
        }
    }

    fun setInboxArchived(id: String, archived: Boolean) {
        synchronized(lock) {
            dbHelper.setInboxArchived(id, archived)
            _inboxItems.value = dbHelper.loadInboxItems()
        }
    }

    fun updateInboxTags(id: String, tags: List<String>) {
        synchronized(lock) {
            dbHelper.updateInboxTags(id, normalizeTags(tags))
            _inboxItems.value = dbHelper.loadInboxItems()
        }
    }

    fun trashInboxItem(id: String) {
        synchronized(lock) {
            dbHelper.softDeleteInboxItem(id)
            _inboxItems.value = dbHelper.loadInboxItems()
        }
    }

    fun restoreInboxItem(id: String) {
        synchronized(lock) {
            dbHelper.restoreInboxItem(id)
            _inboxItems.value = dbHelper.loadInboxItems()
        }
    }

    fun emptyInboxTrash() {
        synchronized(lock) {
            dbHelper.emptyInboxTrash()
            _inboxItems.value = dbHelper.loadInboxItems()
        }
    }

    fun isSafeHttpUrl(rawUrl: String): Boolean {
        val trimmed = rawUrl.trim()
        if (trimmed.isBlank()) return true
        val uri = runCatching { android.net.Uri.parse(trimmed) }.getOrNull() ?: return false
        val scheme = uri.scheme?.lowercase().orEmpty()
        return (scheme == "http" || scheme == "https") && !uri.host.isNullOrBlank()
    }

    fun upsertHandoff(pkg: HandoffPackageRecord) {
        require(isSafeHttpUrl(pkg.url)) { "Only http:// and https:// URLs are permitted" }
        synchronized(lock) {
            dbHelper.upsertHandoff(pkg)
            _handoffs.value = dbHelper.loadHandoffs()
        }
    }

    fun acceptIncomingHandoff(pkg: HandoffPackageRecord): HandoffPackageRecord {
        require(isSafeHttpUrl(pkg.url)) { "Rejected handoff with disallowed URL scheme" }
        val normalized = pkg.copy(
            direction = "receive",
            status = "active",
            tags = normalizeTags(pkg.tags),
            updatedAt = System.currentTimeMillis(),
        )
        upsertHandoff(normalized)
        recordAuditLog("handoff_received", normalized.sourceDeviceId, "Received handoff \"${normalized.title}\"", "info")
        evaluateAutomations(
            triggerType = "handoff_received",
            targetId = normalized.id,
            deviceId = normalized.sourceDeviceId,
            kind = normalized.contentType,
            searchText = "${normalized.title}\n${normalized.url}\n${normalized.selectedText}\n${normalized.note}",
            targetRef = normalized.url.ifBlank { normalized.fileRef },
        )
        return normalized
    }

    fun markHandoffOpened(id: String): HandoffPackageRecord? {
        synchronized(lock) {
            dbHelper.updateHandoffStatus(id, "opened")
            _handoffs.value = dbHelper.loadHandoffs()
            return _handoffs.value.firstOrNull { it.id == id }
        }
    }

    fun dismissHandoff(id: String) {
        synchronized(lock) {
            dbHelper.updateHandoffStatus(id, "dismissed")
            _handoffs.value = dbHelper.loadHandoffs()
        }
    }

    fun saveHandoffToInbox(id: String) {
        val h = _handoffs.value.firstOrNull { it.id == id } ?: return
        val body = listOf(h.url, h.selectedText, h.note).filter { it.isNotBlank() }.joinToString("\n\n")
        val kind = when {
            h.url.isNotBlank() && h.selectedText.isBlank() && h.note.isBlank() -> "url"
            h.fileRef.isNotBlank() -> classifyFileKind(h.fileRef)
            else -> "note"
        }
        val now = System.currentTimeMillis()
        upsertInboxWithDedup(
            InboxItemRecord(
                id = java.util.UUID.randomUUID().toString(),
                kind = kind,
                title = h.title,
                body = body,
                localPath = h.fileRef,
                sha256 = BridgeIdentity.sha256Hex("${h.title}\n$body\n${h.fileRef}".toByteArray(Charsets.UTF_8)),
                sourceDeviceId = h.sourceDeviceId,
                sourceDeviceName = h.sourceDeviceName,
                sourceApp = "Handoff",
                tags = h.tags,
                createdAt = now,
                updatedAt = now,
            )
        )
    }

    fun searchUniversal(query: String, sourceType: String = "all"): List<UniversalSearchHit> {
        val tokens = query.trim().lowercase().split(Regex("\\s+")).filter { it.isNotBlank() }
        val hits = mutableListOf<UniversalSearchHit>()

        fun matches(hay: String): Boolean {
            if (tokens.isEmpty()) return true
            val low = hay.lowercase()
            return tokens.all { it in low }
        }

        if (sourceType == "all" || sourceType == "inbox") {
            _inboxItems.value.filter { it.deletedAt == 0L }.forEach { it ->
                val hay = "${it.title}\n${it.body}\n${it.relPath}\n${it.sourceDeviceName}\n${it.tags.joinToString(" ")}"
                if (matches(hay)) {
                    hits.add(
                        UniversalSearchHit(
                            id = it.id,
                            sourceType = "inbox",
                            title = it.title,
                            snippet = it.body.ifBlank { it.relPath }.take(140),
                            deviceName = it.sourceDeviceName,
                            targetRef = it.body.ifBlank { it.localPath },
                            createdAt = it.updatedAt,
                        )
                    )
                }
            }
        }
        if (sourceType == "all" || sourceType == "handoff") {
            _handoffs.value.filter { it.status != "dismissed" }.forEach { h ->
                val hay = "${h.title}\n${h.url}\n${h.selectedText}\n${h.note}\n${h.sourceDeviceName}\n${h.tags.joinToString(" ")}"
                if (matches(hay)) {
                    hits.add(
                        UniversalSearchHit(
                            id = h.id,
                            sourceType = "handoff",
                            title = h.title,
                            snippet = listOf(h.url, h.selectedText, h.note).filter { it.isNotBlank() }.joinToString(" · ").take(140),
                            deviceName = h.sourceDeviceName,
                            targetRef = h.url.ifBlank { h.fileRef },
                            createdAt = h.updatedAt,
                        )
                    )
                }
            }
        }
        if (sourceType == "all" || sourceType == "transfer") {
            _transfers.value.forEach { tr ->
                val firstRel = tr.items.firstOrNull()?.relPath.orEmpty()
                val hay = "${tr.peerName}\n$firstRel\n${tr.status}"
                if (matches(hay)) {
                    hits.add(
                        UniversalSearchHit(
                            id = tr.id,
                            sourceType = "transfer",
                            title = firstRel.ifBlank { "${tr.direction} (${tr.peerName})" },
                            snippet = "${tr.status} · ${tr.totalFiles} item(s)",
                            deviceName = tr.peerName,
                            createdAt = tr.createdAt,
                        )
                    )
                }
            }
        }
        if (sourceType == "all" || sourceType == "clipboard") {
            _clipboard.value.forEach { c ->
                if (matches("${c.content}\n${c.peerName}\n${c.contentType}")) {
                    hits.add(
                        UniversalSearchHit(
                            id = c.id,
                            sourceType = "clipboard",
                            title = deriveInboxTitle(c.content, "Clipboard"),
                            snippet = c.content.take(140),
                            deviceName = c.peerName,
                            targetRef = c.content,
                            createdAt = c.createdAt,
                        )
                    )
                }
            }
        }
        if (sourceType == "all" || sourceType == "device") {
            _trustedDevices.value.filter { !it.revoked }.forEach { d ->
                if (matches("${d.name}\n${d.os}\n${d.lastIp}")) {
                    hits.add(
                        UniversalSearchHit(
                            id = d.deviceId,
                            sourceType = "device",
                            title = d.name,
                            snippet = "${d.os} · ${d.lastIp}:${d.port}",
                            deviceName = d.name,
                            targetRef = d.deviceId,
                            createdAt = d.lastSeenAt,
                        )
                    )
                }
            }
        }
        return hits.sortedByDescending { it.createdAt }.take(40)
    }

    private fun normalizeTags(raw: List<String>): List<String> =
        raw.map { it.trim().lowercase().removePrefix("#") }.filter { it.isNotBlank() }.distinct()

    private fun deriveInboxTitle(body: String, fallback: String): String {
        val firstLine = body.lineSequence().map { it.trim() }.firstOrNull { it.isNotBlank() } ?: return fallback
        return if (firstLine.length > 72) firstLine.take(72) + "..." else firstLine
    }

    private fun classifyFileKind(relPath: String): String {
        val ext = relPath.substringAfterLast('.', "").lowercase()
        return when (ext) {
            "png", "jpg", "jpeg", "webp", "gif", "heic", "svg" -> "image"
            "pdf", "doc", "docx", "md", "txt", "csv", "xlsx", "pptx" -> "document"
            "kt", "java", "go", "ts", "tsx", "js", "py", "rs", "json", "yaml", "yml" -> "code"
            else -> "file"
        }
    }

    fun checkClipboardSensitivity(text: String): String? {
        if (Regex("-----BEGIN [A-Z ]*PRIVATE KEY-----").containsMatchIn(text)) {
            return "Private key material blocked"
        }
        if (Regex("(?i)\\b(sk-[a-zA-Z0-9_-]{16,}|ghp_[a-zA-Z0-9]{20,}|github_pat_[a-zA-Z0-9_]{20,}|AKIA[0-9A-Z]{16}|AIza[0-9A-Za-z_-]{20,}|xox[baprs]-[0-9a-zA-Z-]{10,})\\b").containsMatchIn(text)) {
            return "API token or secret key blocked"
        }
        if (Regex("\\beyJ[A-Za-z0-9_-]{10,}\\.eyJ[A-Za-z0-9_-]{10,}\\.[A-Za-z0-9_-]{10,}\\b").containsMatchIn(text)) {
            return "JWT bearer token blocked"
        }
        if (Regex("(?i)(otp|verification code|one-time|2fa|passcode)[^\\n]{0,30}\\b\\d{4,8}\\b|\\b\\d{4,8}\\b[^\\n]{0,30}(otp|verification code|one-time|2fa|passcode)").containsMatchIn(text)) {
            return "One-time verification code blocked"
        }
        val cardMatch = Regex("\\b(?:\\d[ -]*?){13,19}\\b").find(text)?.value
        if (cardMatch != null && passesLuhn(cardMatch)) {
            return "Payment card number blocked"
        }
        return null
    }

    private fun passesLuhn(raw: String): Boolean {
        val digits = raw.filter { it in '0'..'9' }.map { it - '0' }
        if (digits.size !in 13..19) return false
        var sum = 0
        var alt = false
        for (i in digits.indices.reversed()) {
            var d = digits[i]
            if (alt) {
                d *= 2
                if (d > 9) d -= 9
            }
            sum += d
            alt = !alt
        }
        return sum % 10 == 0
    }

    fun classifyClipboardType(text: String): String {
        val trimmed = text.trim()
        if (!trimmed.contains(" ") && (trimmed.startsWith("https://") || trimmed.startsWith("http://"))) return "url"
        if (trimmed.contains("\n") && (trimmed.contains("{") || trimmed.contains("fun ") || trimmed.contains("func "))) return "code"
        return "text"
    }

    private fun loadSettings(): AppSettings {
        val defaultName = "${Build.MANUFACTURER} ${Build.MODEL}".trim().ifBlank { "Android Device" }
        if (!settingsFile.exists()) return AppSettings(deviceName = defaultName)
        return runCatching {
            val o = JSONObject(settingsFile.readText())
            AppSettings(
                deviceName = o.optString("deviceName", defaultName).ifBlank { defaultName },
                listenPort = o.optInt("listenPort", 53317),
                conflictPolicy = o.optString("conflictPolicy", "rename"),
                autoAcceptTrusted = o.optBoolean("autoAcceptTrusted", false),
                clipboardSync = o.optBoolean("clipboardSync", false),
                autoSyncScreenshots = o.optBoolean("autoSyncScreenshots", false),
                notificationMirrorEnabled = o.optBoolean("notificationMirrorEnabled", false),
                mirrorOnlyOtp = o.optBoolean("mirrorOnlyOtp", false),
                quietMode = o.optBoolean("quietMode", false),
                remoteRelayEnabled = o.optBoolean("remoteRelayEnabled", false),
                relayServerUrl = o.optString("relayServerUrl", ""),
                themeMode = o.optString("themeMode", "system").takeIf { it in setOf("system", "dark", "light") } ?: "system",
            )
        }.getOrElse { AppSettings(deviceName = defaultName) }
    }

    fun classifyTransport(host: String): String {
        val clean = host.trim()
        if (clean.contains("relay.bridge.internal") || clean == "relay") return "Relay"
        val parts = clean.split(".")
        if (parts.size == 4) {
            val a = parts[0].toIntOrNull() ?: -1
            val b = parts[1].toIntOrNull() ?: -1
            if (a == 100 && b in 64..127) return "VPN"
        }
        return "LAN"
    }

    private fun loadDevices(): List<TrustedDevice> {
        if (!devicesFile.exists()) return emptyList()
        return runCatching {
            val arr = JSONArray(devicesFile.readText())
            (0 until arr.length()).map { idx ->
                val o = arr.getJSONObject(idx)
                TrustedDevice(
                    deviceId = o.getString("deviceId"),
                    name = o.getString("name"),
                    os = o.optString("os", "unknown"),
                    publicKeyB64 = o.getString("publicKeyB64"),
                    certSha256 = o.getString("certSha256"),
                    lastIp = o.optString("lastIp", ""),
                    port = o.optInt("port", 53317),
                    favorite = o.optBoolean("favorite", false),
                    autoAccept = o.optBoolean("autoAccept", false),
                    allowClipboard = o.optBoolean("allowClipboard", false),
                    revoked = o.optBoolean("revoked", false),
                    pairedAt = o.optLong("pairedAt", 0L),
                    lastSeenAt = o.optLong("lastSeenAt", 0L),
                )
            }
        }.getOrElse { emptyList() }
    }

    private fun saveDevices(list: List<TrustedDevice>) {
        val arr = JSONArray()
        list.forEach { d ->
            arr.put(JSONObject().apply {
                put("deviceId", d.deviceId)
                put("name", d.name)
                put("os", d.os)
                put("publicKeyB64", d.publicKeyB64)
                put("certSha256", d.certSha256)
                put("lastIp", d.lastIp)
                put("port", d.port)
                put("favorite", d.favorite)
                put("autoAccept", d.autoAccept)
                put("allowClipboard", d.allowClipboard)
                put("revoked", d.revoked)
                put("pairedAt", d.pairedAt)
                put("lastSeenAt", d.lastSeenAt)
            })
        }
        devicesFile.writeText(arr.toString())
    }

    private fun loadClipboard(): List<ClipboardItem> {
        if (!clipboardFile.exists()) return emptyList()
        return runCatching {
            val arr = JSONArray(clipboardFile.readText())
            (0 until arr.length()).map { idx ->
                val o = arr.getJSONObject(idx)
                ClipboardItem(
                    id = o.getString("id"),
                    peerDeviceId = o.getString("peerDeviceId"),
                    peerName = o.getString("peerName"),
                    direction = o.getString("direction"),
                    contentType = o.getString("contentType"),
                    content = o.getString("content"),
                    createdAt = o.optLong("createdAt", 0L),
                )
            }
        }.getOrElse { emptyList() }
    }

    private fun saveClipboard(list: List<ClipboardItem>) {
        val arr = JSONArray()
        list.forEach { c ->
            arr.put(JSONObject().apply {
                put("id", c.id)
                put("peerDeviceId", c.peerDeviceId)
                put("peerName", c.peerName)
                put("direction", c.direction)
                put("contentType", c.contentType)
                put("content", c.content)
                put("createdAt", c.createdAt)
            })
        }
        clipboardFile.writeText(arr.toString())
    }

    data class LocalEntities(
        val emails: List<String>,
        val phones: List<String>,
        val dates: List<String>,
        val suggestedTags: List<String>,
    )

    fun detectLocalEntities(title: String, body: String, kind: String): LocalEntities {
        val text = "$title\n$body"
        val emails = Regex("\\b[A-Za-z0-9._%+\\-]+@[A-Za-z0-9.\\-]+\\.[A-Za-z]{2,}\\b").findAll(text).map { it.value }.distinct().take(6).toList()
        val phones = Regex("(?:\\+\\d{1,3}[\\s.-]?)?(?:\\(\\d{2,4}\\)[\\s.-]?|\\d{3}[\\s.-])\\d{3,4}[\\s.-]\\d{4}\\b").findAll(text).map { it.value }.distinct().take(6).toList()
        val dates = Regex("\\b(?:\\d{4}-\\d{2}-\\d{2}|(?:Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Oct|Nov|Dec)[a-z]*\\s+\\d{1,2}(?:,\\s*\\d{4})?)\\b").findAll(text).map { it.value }.distinct().take(6).toList()
        val tags = mutableSetOf<String>()
        if (kind == "url" || text.contains("http://") || text.contains("https://")) tags.add("link")
        if (emails.isNotEmpty() || phones.isNotEmpty()) tags.add("contact")
        if (dates.isNotEmpty()) tags.add("schedule")
        if (kind == "code") tags.add("code")
        val low = text.lowercase()
        if ("invoice" in low || "receipt" in low || "payment" in low) tags.add("finance")
        return LocalEntities(emails, phones, dates, tags.toList())
    }

    private fun seedDefaultAutomationTemplatesLocked() {
        if (dbHelper.loadAutomationRules().isNotEmpty()) return
        val now = System.currentTimeMillis()
        listOf(
            AutomationRuleRecord(
                id = "tpl-tag-pdf",
                name = "Tag incoming PDFs as #document",
                description = "Labels received PDF files in Bridge Inbox.",
                enabled = false,
                triggerType = "inbox_added",
                condKind = "document",
                condContains = ".pdf",
                actionType = "add_tag",
                actionParam = "document",
                createdAt = now,
                updatedAt = now,
            ),
            AutomationRuleRecord(
                id = "tpl-pin-links",
                name = "Tag & pin incoming links",
                description = "Labels received web links as #reading.",
                enabled = false,
                triggerType = "inbox_added",
                condKind = "url",
                actionType = "add_tag",
                actionParam = "reading",
                createdAt = now,
                updatedAt = now,
            ),
            AutomationRuleRecord(
                id = "tpl-save-handoffs",
                name = "Auto-save incoming Handoffs to Inbox",
                description = "Saves Handoff links and notes into Bridge Inbox automatically.",
                enabled = false,
                triggerType = "handoff_received",
                actionType = "save_to_inbox",
                createdAt = now,
                updatedAt = now,
            ),
        ).forEach { dbHelper.upsertAutomationRule(it) }
    }

    fun saveAutomationRule(rule: AutomationRuleRecord) {
        val allowedTriggers = setOf("inbox_added", "handoff_received", "clipboard_received")
        val allowedActions = setOf("add_tag", "pin_inbox", "save_to_inbox")
        require(rule.name.isNotBlank()) { "Rule name required" }
        require(rule.triggerType in allowedTriggers) { "Unsupported trigger" }
        require(rule.actionType in allowedActions) { "Disallowed action" }
        synchronized(lock) {
            val saved = rule.copy(
                id = rule.id.ifBlank { java.util.UUID.randomUUID().toString() },
                updatedAt = System.currentTimeMillis(),
            )
            dbHelper.upsertAutomationRule(saved)
            _automationRules.value = dbHelper.loadAutomationRules()
        }
    }

    fun toggleAutomationRule(id: String, enabled: Boolean) {
        synchronized(lock) {
            dbHelper.toggleAutomationRule(id, enabled)
            _automationRules.value = dbHelper.loadAutomationRules()
        }
    }

    fun deleteAutomationRule(id: String) {
        synchronized(lock) {
            dbHelper.deleteAutomationRule(id)
            _automationRules.value = dbHelper.loadAutomationRules()
        }
    }

    fun respondAutomationRun(runId: String, approve: Boolean) {
        synchronized(lock) {
            val run = _automationRuns.value.firstOrNull { it.id == runId } ?: return
            if (!approve) {
                dbHelper.updateAutomationRunStatus(runId, "rejected", "Rejected by user")
            } else {
                val ok = executeAutomationActionLocked(run.actionType, run.actionParam, run.triggerType, run.targetId)
                dbHelper.updateAutomationRunStatus(
                    runId,
                    if (ok) "success" else "failed",
                    if (ok) "Approved & executed ${run.actionType}" else "Target unavailable",
                )
            }
            _automationRuns.value = dbHelper.loadAutomationRuns()
        }
    }

    private fun evaluateAutomations(
        triggerType: String,
        targetId: String,
        deviceId: String,
        kind: String,
        searchText: String,
        targetRef: String,
    ) {
        val lowText = searchText.lowercase()
        val matchingRules = _automationRules.value.filter { rule ->
            rule.enabled &&
                rule.triggerType == triggerType &&
                (rule.condDeviceId.isBlank() || rule.condDeviceId == deviceId) &&
                (rule.condKind.isBlank() || rule.condKind.equals(kind, ignoreCase = true)) &&
                (rule.condContains.isBlank() || rule.condContains.lowercase() in lowText)
        }
        if (matchingRules.isEmpty()) return

        synchronized(lock) {
            matchingRules.forEach { rule ->
                val seenKey = "${rule.id}:$targetId"
                if (seenKey in seenAutomationKeys) return@forEach
                if (seenAutomationKeys.size > 500) seenAutomationKeys.clear()
                seenAutomationKeys.add(seenKey)

                val runId = java.util.UUID.randomUUID().toString()
                if (rule.requireConfirm) {
                    dbHelper.recordAutomationRun(
                        AutomationRunRecord(
                            id = runId,
                            ruleId = rule.id,
                            ruleName = rule.name,
                            triggerType = triggerType,
                            targetId = targetId,
                            targetRef = targetRef,
                            actionType = rule.actionType,
                            actionParam = rule.actionParam,
                            status = "pending_confirm",
                            summary = "Awaiting confirmation for ${rule.actionType}",
                        )
                    )
                } else {
                    val ok = executeAutomationActionLocked(rule.actionType, rule.actionParam, triggerType, targetId)
                    dbHelper.recordAutomationRun(
                        AutomationRunRecord(
                            id = runId,
                            ruleId = rule.id,
                            ruleName = rule.name,
                            triggerType = triggerType,
                            targetId = targetId,
                            targetRef = targetRef,
                            actionType = rule.actionType,
                            actionParam = rule.actionParam,
                            status = if (ok) "success" else "failed",
                            summary = if (ok) "Executed ${rule.actionType}" else "Target unavailable",
                        )
                    )
                }
            }
            _automationRuns.value = dbHelper.loadAutomationRuns()
        }
    }

    private fun executeAutomationActionLocked(actionType: String, actionParam: String, triggerType: String, targetId: String): Boolean {
        return when (actionType) {
            "add_tag" -> {
                val it = _inboxItems.value.firstOrNull { it.id == targetId } ?: return false
                val tag = actionParam.trim().lowercase().removePrefix("#")
                if (tag.isBlank()) return false
                dbHelper.updateInboxTags(it.id, (it.tags + tag).distinct())
                _inboxItems.value = dbHelper.loadInboxItems()
                true
            }
            "pin_inbox" -> {
                dbHelper.setInboxPinned(targetId, true)
                _inboxItems.value = dbHelper.loadInboxItems()
                true
            }
            "save_to_inbox" -> {
                if (triggerType == "handoff_received") {
                    val h = _handoffs.value.firstOrNull { it.id == targetId } ?: return false
                    val body = listOf(h.url, h.selectedText, h.note).filter { it.isNotBlank() }.joinToString("\n\n")
                    val now = System.currentTimeMillis()
                    dbHelper.upsertInboxItem(
                        InboxItemRecord(
                            id = java.util.UUID.randomUUID().toString(),
                            kind = if (h.url.isNotBlank() && h.note.isBlank()) "url" else "note",
                            title = h.title,
                            body = body,
                            sha256 = BridgeIdentity.sha256Hex("${h.title}\n$body".toByteArray(Charsets.UTF_8)),
                            sourceDeviceId = h.sourceDeviceId,
                            sourceDeviceName = h.sourceDeviceName,
                            sourceApp = "Handoff",
                            tags = h.tags,
                            createdAt = now,
                            updatedAt = now,
                        )
                    )
                    _inboxItems.value = dbHelper.loadInboxItems()
                    true
                } else {
                    false
                }
            }
            else -> false
        }
    }
}
