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
