package dev.bridge.app.data

data class TrustedDevice(
    val deviceId: String,
    val name: String,
    val os: String,
    val publicKeyB64: String,
    val certSha256: String,
    val lastIp: String,
    val port: Int,
    val favorite: Boolean = false,
    val autoAccept: Boolean = false,
    val allowClipboard: Boolean = false,
    val revoked: Boolean = false,
    val pairedAt: Long = System.currentTimeMillis(),
    val lastSeenAt: Long = System.currentTimeMillis(),
)

data class TransferItemState(
    val itemIndex: Int,
    val relPath: String,
    val sizeBytes: Long,
    val sha256Expected: String,
    val chunkSize: Long,
    val totalChunks: Int,
    val receivedChunks: MutableSet<Int> = mutableSetOf(),
    val sourceUri: String = "",
    val stagingPath: String = "",
    var finalPath: String = "",
    var textContent: String = "",
    var status: String = "pending",
) {
    fun missingChunks(): List<Int> = (0 until totalChunks).filter { it !in receivedChunks }
}

data class TransferRecord(
    val id: String,
    val direction: String, // "send" | "receive"
    val kind: String,      // "file" | "folder" | "text" | "url"
    val peerDeviceId: String,
    val peerName: String,
    val peerAddr: String = "",
    val status: String,    // "pending_approval" | "in_progress" | "paused" | "completed" | "failed" | "cancelled" | "rejected"
    val conflictPolicy: String = "rename",
    val totalBytes: Long,
    val transferredBytes: Long = 0L,
    val totalFiles: Int,
    val speedBytesPerSec: Long = 0L,
    val errorMsg: String = "",
    val createdAt: Long = System.currentTimeMillis(),
    val items: List<TransferItemState> = emptyList(),
)

data class ClipboardItem(
    val id: String,
    val peerDeviceId: String,
    val peerName: String,
    val direction: String,   // "sent" | "received"
    val contentType: String, // "text" | "url" | "code"
    val content: String,
    val createdAt: Long = System.currentTimeMillis(),
)

data class PendingPairSession(
    val sessionId: String,
    val peer: TrustedDevice,
    val sas: String,
    val expiresAt: Long,
)

data class AppSettings(
    val deviceName: String,
    val listenPort: Int = 53317,
    val conflictPolicy: String = "rename",
    val autoAcceptTrusted: Boolean = false,
    val clipboardSync: Boolean = false,
    val autoSyncScreenshots: Boolean = false,
    val notificationMirrorEnabled: Boolean = false,
    val mirrorOnlyOtp: Boolean = false,
    val quietMode: Boolean = false,
    val remoteRelayEnabled: Boolean = false,
    val relayServerUrl: String = "",
    val themeMode: String = "system", // "system" | "dark" | "light"
)

data class QrPairingPayload(
    val deviceId: String,
    val name: String,
    val os: String,
    val publicKeyB64: String,
    val certSha256: String,
    val endpoints: List<String>,
    val nonce: String,
    val expiresAt: Long,
)

data class AuditLogRecord(
    val id: Long,
    val eventType: String,
    val actorDeviceId: String,
    val summary: String,
    val severity: String,
    val createdAt: Long,
)

data class InboxItemRecord(
    val id: String,
    val kind: String,
    val title: String,
    val body: String = "",
    val relPath: String = "",
    val localPath: String = "",
    val sha256: String = "",
    val mimeType: String = "",
    val sizeBytes: Long = 0L,
    val sourceDeviceId: String = "",
    val sourceDeviceName: String = "",
    val sourceApp: String = "",
    val transferId: String = "",
    val tags: List<String> = emptyList(),
    val pinned: Boolean = false,
    val archived: Boolean = false,
    val deletedAt: Long = 0L,
    val createdAt: Long = System.currentTimeMillis(),
    val updatedAt: Long = System.currentTimeMillis(),
)

data class HandoffPackageRecord(
    val id: String,
    val direction: String,   // "send" | "receive"
    val contentType: String, // "url" | "document" | "context"
    val sourceDeviceId: String = "",
    val sourceDeviceName: String = "",
    val destinationDeviceId: String = "",
    val title: String,
    val url: String = "",
    val selectedText: String = "",
    val note: String = "",
    val fileRef: String = "",
    val tags: List<String> = emptyList(),
    val status: String = "active", // "active" | "opened" | "dismissed"
    val createdAt: Long = System.currentTimeMillis(),
    val updatedAt: Long = System.currentTimeMillis(),
)

data class UniversalSearchHit(
    val id: String,
    val sourceType: String, // "inbox" | "handoff" | "transfer" | "clipboard" | "device"
    val title: String,
    val snippet: String,
    val deviceName: String,
    val targetRef: String = "",
    val createdAt: Long = 0L,
)

data class AutomationRuleRecord(
    val id: String,
    val name: String,
    val description: String = "",
    val enabled: Boolean = false,
    val requireConfirm: Boolean = false,
    val triggerType: String, // "inbox_added" | "handoff_received" | "clipboard_received"
    val condDeviceId: String = "",
    val condKind: String = "",
    val condContains: String = "",
    val actionType: String,  // "add_tag" | "pin_inbox" | "save_to_inbox"
    val actionParam: String = "",
    val createdAt: Long = System.currentTimeMillis(),
    val updatedAt: Long = System.currentTimeMillis(),
)

data class AutomationRunRecord(
    val id: String,
    val ruleId: String,
    val ruleName: String,
    val triggerType: String,
    val targetId: String = "",
    val targetRef: String = "",
    val actionType: String,
    val actionParam: String = "",
    val status: String, // "success" | "pending_confirm" | "rejected" | "failed"
    val summary: String = "",
    val createdAt: Long = System.currentTimeMillis(),
)

data class RemoteFolderRootRecord(
    val id: String,
    val name: String,
    val readOnly: Boolean = true,
)

data class RemoteEntryRecord(
    val name: String,
    val relPath: String,
    val isDir: Boolean,
    val sizeBytes: Long,
    val modifiedAt: Long = 0L,
)

data class RemoteFolderListingRecord(
    val folderId: String,
    val folderName: String,
    val subPath: String,
    val entries: List<RemoteEntryRecord>,
)
