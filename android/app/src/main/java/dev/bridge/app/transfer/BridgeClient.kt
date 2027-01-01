package dev.bridge.app.transfer

import android.content.ContentResolver
import android.content.ContentValues
import android.content.Context
import android.net.Uri
import android.os.Environment
import android.provider.DocumentsContract
import android.provider.MediaStore
import android.provider.OpenableColumns
import dev.bridge.app.crypto.BridgeIdentity
import dev.bridge.app.crypto.VerifiedPeerCert
import dev.bridge.app.data.BridgeRepository
import dev.bridge.app.data.ClipboardItem
import dev.bridge.app.data.HandoffPackageRecord
import dev.bridge.app.data.QrPairingPayload
import dev.bridge.app.data.RemoteEntryRecord
import dev.bridge.app.data.RemoteFolderListingRecord
import dev.bridge.app.data.RemoteFolderRootRecord
import dev.bridge.app.data.TransferItemState
import dev.bridge.app.data.TransferRecord
import dev.bridge.app.data.TrustedDevice
import dev.bridge.app.discovery.DiscoveredDevice
import dev.bridge.app.relay.RelayTunnelManager
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.io.InputStream
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.Socket
import java.net.URLEncoder
import java.security.MessageDigest
import java.util.UUID
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicReference
import javax.net.SocketFactory

/**
 * Outbound BRIDGE/1 client for QR/manual pairing, resumable chunked file & folder transfers,
 * pause/resume/cancel lifecycle, exponential-backoff retries, text/URL sharing, and clipboard pushes.
 */
class BridgeClient(
    private val identity: BridgeIdentity,
    private val repo: BridgeRepository,
) {
    companion object {
        const val CHUNK_SIZE = 4 * 1024 * 1024
        private const val MAX_CHUNK_RETRIES = 4
    }

    private val cancelReasons = ConcurrentHashMap<String, String>() // transferId -> "paused" | "cancelled"
    @Volatile var relayManager: RelayTunnelManager? = null

    private fun peerBaseUrl(peer: TrustedDevice): String =
        if (peer.lastIp.isNotBlank() && peer.port > 0) "https://${peer.lastIp}:${peer.port}" else "https://relay.bridge.internal:443"

    /**
     * Probes a paired peer's direct LAN/VPN `/v1/health` endpoint over pinned TLS 1.3
     * so devices show Online even on routers where mDNS multicast is flaky or blocked.
     */
    fun probePeerHealth(host: String, port: Int, expectedDeviceId: String): Boolean =
        probePeerInfo(host, port, expectedDeviceId) != null

    fun probePeerInfo(host: String, port: Int, expectedDeviceId: String): DiscoveredDevice? {
        val cleanHost = host.trim()
        if (cleanHost.isEmpty() || port <= 0 || expectedDeviceId.isBlank()) return null
        return runCatching {
            var verifiedPeer: VerifiedPeerCert? = null
            val (sslCtx, tm) = identity.buildPinnedSSLContext(expectedDeviceId, null) { verifiedPeer = it }
            val probeClient = OkHttpClient.Builder()
                .sslSocketFactory(sslCtx.socketFactory, tm)
                .hostnameVerifier { _, _ -> true }
                .connectTimeout(2, TimeUnit.SECONDS)
                .readTimeout(2, TimeUnit.SECONDS)
                .callTimeout(2, TimeUnit.SECONDS)
                .build()
            val req = Request.Builder()
                .url("https://$cleanHost:$port/v1/health")
                .get()
                .build()
            probeClient.newCall(req).execute().use { resp ->
                if (!resp.isSuccessful) return@use null
                val body = resp.body?.string().orEmpty()
                val obj = JSONObject(body)
                val reportedId = obj.optString("deviceId")
                if (!verifiedPeer?.deviceId.equals(expectedDeviceId, ignoreCase = true) ||
                    !reportedId.equals(expectedDeviceId, ignoreCase = true)
                ) {
                    return@use null
                }
                val batteryLevel = if (obj.has("batteryLevel") && !obj.isNull("batteryLevel")) {
                    obj.optInt("batteryLevel").takeIf { it in 0..100 }
                } else null
                val charging = if (obj.has("charging") && !obj.isNull("charging")) {
                    obj.optBoolean("charging")
                } else null
                DiscoveredDevice(
                    deviceId = reportedId,
                    name = obj.optString("name", "Device"),
                    os = obj.optString("os", "desktop"),
                    host = cleanHost,
                    port = port,
                    online = true,
                    batteryLevel = batteryLevel,
                    charging = charging,
                )
            }
        }.getOrNull()
    }

    fun pingPeer(peer: TrustedDevice, reason: String = "ring") {
        val client = tlsClient(peer.deviceId, null)
        val payload = JSONObject().put("reason", reason)
        val req = Request.Builder()
            .url("${peerBaseUrl(peer)}/v1/ping")
            .post(payload.toString().toRequestBody("application/json".toMediaType()))
            .build()
        client.newCall(req).execute().use { r ->
            if (!r.isSuccessful) error("Ping failed (${r.code})")
        }
    }

    data class RelayProbeResult(
        val reachable: Boolean,
        val latencyMs: Long,
        val mode: String = "",
        val error: String = "",
    )

    fun probeRelayServer(rawUrl: String): RelayProbeResult {
        val base = rawUrl.trim().trimEnd('/')
        if (!base.startsWith("https://") && !base.startsWith("http://")) {
            return RelayProbeResult(reachable = false, latencyMs = 0L, error = "URL must start with https:// or http://")
        }
        return runCatching {
            val probeClient = OkHttpClient.Builder()
                .connectTimeout(5, TimeUnit.SECONDS)
                .readTimeout(5, TimeUnit.SECONDS)
                .callTimeout(5, TimeUnit.SECONDS)
                .build()
            val req = Request.Builder().url("$base/v1/relay/health").get().build()
            val start = System.currentTimeMillis()
            probeClient.newCall(req).execute().use { resp ->
                val latency = (System.currentTimeMillis() - start).coerceAtLeast(0L)
                if (!resp.isSuccessful) {
                    return@use RelayProbeResult(reachable = false, latencyMs = latency, error = "HTTP ${resp.code} from relay")
                }
                val obj = JSONObject(resp.body?.string().orEmpty())
                val status = obj.optString("status")
                val mode = obj.optString("mode")
                if (status == "ok" && mode == "zero-knowledge-tls13-passthrough") {
                    RelayProbeResult(reachable = true, latencyMs = latency, mode = mode)
                } else {
                    RelayProbeResult(reachable = false, latencyMs = latency, mode = mode, error = "Unexpected mode: $mode")
                }
            }
        }.getOrElse { err ->
            RelayProbeResult(reachable = false, latencyMs = 0L, error = err.message ?: "Relay unreachable")
        }
    }

    fun pushNotification(
        peer: TrustedDevice,
        appPackage: String,
        appName: String,
        title: String,
        body: String,
        otpCode: String,
        postedAt: Long,
    ) {
        val client = tlsClient(peer.deviceId, null)
        val payload = JSONObject().apply {
            put("appPackage", appPackage)
            put("appName", appName)
            put("title", title)
            put("body", body)
            if (otpCode.isNotBlank()) put("otpCode", otpCode)
            put("postedAt", postedAt)
        }
        val req = Request.Builder()
            .url("${peerBaseUrl(peer)}/v1/notifications")
            .post(payload.toString().toRequestBody("application/json".toMediaType()))
            .build()
        client.newCall(req).execute().use { r ->
            if (!r.isSuccessful) error("Notification mirror rejected (${r.code})")
        }
    }

    private fun tlsClient(
        expectedDeviceId: String?,
        expectedCertSha256: String?,
        onPeerVerified: ((VerifiedPeerCert) -> Unit)? = null,
    ): OkHttpClient {
        val (sslCtx, tm) = identity.buildPinnedSSLContext(expectedDeviceId, expectedCertSha256, onPeerVerified)
        val builder = OkHttpClient.Builder()
            .sslSocketFactory(sslCtx.socketFactory, tm)
            .hostnameVerifier { _, _ -> true }
            .dispatcher(okhttp3.Dispatcher().apply {
                maxRequests = 16
                maxRequestsPerHost = 6
            })
            .connectTimeout(10, TimeUnit.SECONDS)
            .readTimeout(60, TimeUnit.SECONDS)
            .writeTimeout(60, TimeUnit.SECONDS)

        if (!expectedDeviceId.isNullOrBlank()) {
            builder.socketFactory(object : SocketFactory() {
                override fun createSocket(): Socket = FallbackRelaySocket(expectedDeviceId)
                override fun createSocket(host: String, port: Int): Socket = connectDirectOrRelay(host, port, expectedDeviceId)
                override fun createSocket(host: String, port: Int, localHost: InetAddress, localPort: Int): Socket =
                    connectDirectOrRelay(host, port, expectedDeviceId)
                override fun createSocket(host: InetAddress, port: Int): Socket =
                    connectDirectOrRelay(host.hostAddress ?: "", port, expectedDeviceId)
                override fun createSocket(address: InetAddress, port: Int, localAddress: InetAddress, localPort: Int): Socket =
                    connectDirectOrRelay(address.hostAddress ?: "", port, expectedDeviceId)
            })
        }
        return builder.build()
    }

    private fun connectDirectOrRelay(host: String, port: Int, peerDeviceId: String): Socket {
        if (host != "relay.bridge.internal") {
            val s = Socket()
            val direct = runCatching {
                s.connect(InetSocketAddress(host, port), 2200)
                s
            }
            if (direct.isSuccess) return direct.getOrThrow()
            runCatching { s.close() }
        }
        val rm = relayManager
        if (rm != null && repo.getSettings().remoteRelayEnabled) {
            return rm.openTunnelSocket(peerDeviceId)
        }
        throw java.io.IOException("Direct connection to $host:$port failed and remote relay is disabled")
    }

    private inner class FallbackRelaySocket(private val peerDeviceId: String) : Socket() {
        private var relayDelegate: Socket? = null

        override fun connect(endpoint: java.net.SocketAddress?, timeout: Int) {
            val inet = endpoint as? InetSocketAddress
            val host = inet?.hostString.orEmpty()
            if (host != "relay.bridge.internal" && inet != null) {
                val direct = runCatching { super.connect(endpoint, 2200) }
                if (direct.isSuccess) return
            }
            val rm = relayManager
            if (rm != null && repo.getSettings().remoteRelayEnabled) {
                relayDelegate = rm.openTunnelSocket(peerDeviceId)
                return
            }
            throw java.io.IOException("Direct connection failed and remote relay is disabled")
        }

        override fun getInputStream() = relayDelegate?.inputStream ?: super.getInputStream()
        override fun getOutputStream() = relayDelegate?.outputStream ?: super.getOutputStream()
        override fun isConnected() = relayDelegate?.isConnected ?: super.isConnected()
        override fun isClosed() = relayDelegate?.isClosed ?: super.isClosed()
        override fun close() {
            relayDelegate?.close() ?: super.close()
        }
    }

    fun buildQrUri(endpoints: List<String>, nonce: String, expiresAtSec: Long): String {
        val cfg = repo.getSettings()
        fun enc(v: String) = URLEncoder.encode(v, "UTF-8")
        return "bridge://pair?v=1&id=${enc(identity.deviceId)}&name=${enc(cfg.deviceName)}&os=android" +
            "&pk=${enc(identity.publicKeyB64)}&cert=${enc(identity.certSha256)}" +
            "&ep=${enc(endpoints.joinToString(","))}" +
            "&nonce=${enc(nonce)}&exp=$expiresAtSec"
    }

    fun parseQrUri(rawUri: String): QrPairingPayload = ProtocolValidation.parseQrUri(rawUri)

    data class PairOutcome(
        val device: TrustedDevice,
        val sas: String,
        val autoApproved: Boolean,
    )

    fun pairByQrUri(rawUri: String): Pair<TrustedDevice, String> {
        val qr = parseQrUri(rawUri)
        var lastErr: Throwable? = null
        for (ep in qr.endpoints) {
            val res = runCatching {
                pairWithEndpoint(ep, qr.deviceId, qr.certSha256, qr.nonce, "", persistIfUnapproved = true)
            }
            if (res.isSuccess) {
                val out = res.getOrThrow()
                return out.device to out.sas
            }
            lastErr = res.exceptionOrNull()
        }
        throw IllegalStateException("Could not reach peer endpoints (${qr.endpoints.joinToString()}): ${lastErr?.message}")
    }

    fun pairManual(hostPort: String, pin: String = ""): PairOutcome =
        pairWithEndpoint(hostPort.trim(), null, null, "", pin.trim(), persistIfUnapproved = false)

    fun confirmManualPair(device: TrustedDevice) {
        repo.upsertTrustedDevice(device)
        repo.recordAuditLog("pair_approved", device.deviceId, "Confirmed SAS and paired with ${device.name}", "info")
    }

    private fun pairWithEndpoint(
        hostPort: String,
        expectedDeviceId: String?,
        expectedCertSha256: String?,
        qrToken: String,
        pin: String,
        persistIfUnapproved: Boolean,
    ): PairOutcome {
        val cfg = repo.getSettings()
        val nonce = BridgeIdentity.randomNonceHex(16)
        val verifiedPeerRef = AtomicReference<VerifiedPeerCert?>(null)
        val client = tlsClient(expectedDeviceId, expectedCertSha256) { verifiedPeerRef.set(it) }
        val payload = JSONObject().apply {
            put("deviceId", identity.deviceId)
            put("name", cfg.deviceName)
            put("os", "android")
            put("publicKeyB64", identity.publicKeyB64)
            put("certSha256", identity.certSha256)
            put("nonce", nonce)
            if (qrToken.isNotBlank()) put("qrToken", qrToken)
            if (pin.isNotBlank()) put("pin", pin)
            put("port", cfg.listenPort)
        }
        val req = Request.Builder()
            .url("https://$hostPort/v1/pair/request")
            .post(payload.toString().toRequestBody("application/json".toMediaType()))
            .build()

        val (respJson, peerCert) = client.newCall(req).execute().use { resp ->
            val raw = resp.body?.string().orEmpty()
            if (!resp.isSuccessful) error("Pairing rejected (${resp.code}): $raw")
            val cert = resp.handshake?.peerCertificates?.firstOrNull() as? java.security.cert.X509Certificate
            JSONObject(raw) to cert
        }

        val peerId = respJson.getString("deviceId")
        val peerPubB64 = respJson.getString("publicKeyB64")
        val peerCertHash = respJson.getString("certSha256")
        val verifiedPeer = verifiedPeerRef.get() ?: peerCert?.let { BridgeIdentity.extractPeerIdentity(it) }
        if (verifiedPeer == null ||
            verifiedPeer.deviceId != peerId.lowercase() ||
            !verifiedPeer.certSha256.equals(peerCertHash, ignoreCase = true) ||
            verifiedPeer.publicKeyB64 != peerPubB64
        ) {
            throw IllegalStateException("Peer TLS certificate does not match pairing response")
        }

        val peerNonce = respJson.getString("nonce")
        val autoApproved = respJson.optBoolean("autoApproved", false) || persistIfUnapproved
        val sas = BridgeIdentity.deriveSAS(identity.deviceId, peerId, nonce, peerNonce)
        val parts = hostPort.split(":")
        val dev = TrustedDevice(
            deviceId = peerId,
            name = respJson.optString("name", "Desktop"),
            os = respJson.optString("os", "darwin"),
            publicKeyB64 = peerPubB64,
            certSha256 = peerCertHash,
            lastIp = parts.firstOrNull().orEmpty(),
            port = parts.getOrNull(1)?.toIntOrNull() ?: 53317,
            lastSeenAt = System.currentTimeMillis(),
        )
        if (autoApproved) {
            repo.upsertTrustedDevice(dev)
            repo.recordAuditLog("pair_approved", dev.deviceId, "Paired with ${dev.name}", "info")
        } else {
            repo.recordAuditLog("pair_pending", dev.deviceId, "Awaiting SAS confirmation for ${dev.name}", "info")
        }
        return PairOutcome(dev, sas, autoApproved)
    }

    fun pauseTransfer(transferId: String) {
        cancelReasons[transferId] = "paused"
        repo.getTransfer(transferId)?.let {
            repo.upsertTransfer(it.copy(status = "paused", errorMsg = ""))
        }
    }

    fun cancelTransfer(transferId: String, peer: TrustedDevice?) {
        cancelReasons[transferId] = "cancelled"
        val tr = repo.getTransfer(transferId) ?: return
        if (peer != null && !peer.revoked) {
            runCatching {
                val client = tlsClient(peer.deviceId, null)
                val req = Request.Builder()
                    .url("${peerBaseUrl(peer)}/v1/transfers/$transferId/cancel")
                    .post(ByteArray(0).toRequestBody(null))
                    .build()
                client.newCall(req).execute().close()
            }
        }
        repo.upsertTransfer(tr.copy(status = "cancelled", errorMsg = "Cancelled"))
    }

    fun sendFiles(resolver: ContentResolver, uris: List<Uri>, peer: TrustedDevice) {
        val entries = uris.map { uri -> uri to resolveFileName(resolver, uri) }
        executeTransferEntries(resolver, entries, kind = "file", peer = peer)
    }

    /**
     * Sends a scanned PDF together with its locally recognised text so the receiver can
     * index it in Inbox / Universal Search. The PDF bytes remain SHA-256 verified as usual.
     */
    fun sendScannedDocument(
        resolver: ContentResolver,
        pdfUri: Uri,
        fileName: String,
        ocrText: String,
        peer: TrustedDevice,
    ) {
        executeTransferEntries(
            resolver,
            listOf(pdfUri to fileName),
            kind = "file",
            peer = peer,
            textContents = mapOf(0 to ocrText),
        )
    }

    fun sendFolderTree(resolver: ContentResolver, treeUri: Uri, peer: TrustedDevice) {
        val rootDocId = DocumentsContract.getTreeDocumentId(treeUri)
        val rootName = resolveTreeDocName(resolver, treeUri, rootDocId).ifBlank { "SharedFolder" }
        val entries = mutableListOf<Pair<Uri, String>>()
        walkDocumentTree(resolver, treeUri, rootDocId, rootName, entries)
        if (entries.isEmpty()) error("Selected folder has no files")
        executeTransferEntries(resolver, entries, kind = "folder", peer = peer)
    }

    fun resumeTransfer(resolver: ContentResolver, transferId: String, peer: TrustedDevice) {
        val existing = repo.getTransfer(transferId) ?: error("Transfer not found")
        cancelReasons.remove(transferId)
        val active = existing.copy(status = "in_progress", errorMsg = "")
        repo.upsertTransfer(active)
        streamTransfer(resolver, active, peer)
    }

    private fun executeTransferEntries(
        resolver: ContentResolver,
        entries: List<Pair<Uri, String>>,
        kind: String,
        peer: TrustedDevice,
        textContents: Map<Int, String> = emptyMap(),
    ) {
        val transferId = UUID.randomUUID().toString()
        cancelReasons.remove(transferId)
        val items = entries.mapIndexed { idx, (uri, relPath) ->
            val size = queryFileSize(resolver, uri)
            val totalChunks = if (size == 0L) 1 else ((size + CHUNK_SIZE - 1) / CHUNK_SIZE).toInt()
            TransferItemState(
                itemIndex = idx,
                relPath = relPath,
                sizeBytes = size,
                sha256Expected = "",
                chunkSize = CHUNK_SIZE.toLong(),
                totalChunks = totalChunks,
                sourceUri = uri.toString(),
                textContent = textContents[idx].orEmpty(),
            )
        }
        val totalBytes = items.sumOf { it.sizeBytes }
        val tr = TransferRecord(
            id = transferId,
            direction = "send",
            kind = kind,
            peerDeviceId = peer.deviceId,
            peerName = peer.name,
            peerAddr = "${peer.lastIp}:${peer.port}",
            status = "in_progress",
            conflictPolicy = repo.getSettings().conflictPolicy,
            totalBytes = totalBytes,
            totalFiles = items.size,
            items = items,
        )
        repo.upsertTransfer(tr)
        streamTransfer(resolver, tr, peer)
    }

    private fun streamTransfer(resolver: ContentResolver, trInitial: TransferRecord, peer: TrustedDevice) {
        var tr = trInitial
        val client = tlsClient(peer.deviceId, null)
        val baseUrl = peerBaseUrl(peer)

        try {
            val itemsJson = JSONArray()
            tr.items.forEach { item ->
                itemsJson.put(JSONObject().apply {
                    put("itemIndex", item.itemIndex)
                    put("relPath", item.relPath)
                    put("sizeBytes", item.sizeBytes)
                    put("sha256Expected", item.sha256Expected)
                    put("chunkSize", item.chunkSize)
                    put("totalChunks", item.totalChunks)
                    // Optional searchable text layer for binary files (e.g. on-device OCR of a scan).
                    // Older receivers ignore unknown/unused fields, so this stays protocol-compatible.
                    if (tr.kind != "text" && tr.kind != "url" && item.textContent.isNotEmpty()) {
                        put("textContent", item.textContent)
                        val ext = item.relPath.substringAfterLast('.', "").lowercase()
                        android.webkit.MimeTypeMap.getSingleton().getMimeTypeFromExtension(ext)?.let { put("mimeType", it) }
                    }
                })
            }
            val initBody = JSONObject().apply {
                put("transferId", tr.id)
                put("senderDeviceId", identity.deviceId)
                put("senderName", repo.getSettings().deviceName)
                put("kind", tr.kind)
                put("conflictPolicy", tr.conflictPolicy)
                put("items", itemsJson)
            }
            val initReq = Request.Builder()
                .url("$baseUrl/v1/transfers/init")
                .post(initBody.toString().toRequestBody("application/json".toMediaType()))
                .build()
            var initResp = client.newCall(initReq).execute().use { r ->
                if (!r.isSuccessful) error("Init failed (${r.code}): ${r.body?.string()}")
                JSONObject(r.body?.string().orEmpty())
            }

            if (initResp.optString("status") == "pending_approval") {
                tr = tr.copy(status = "pending_approval")
                repo.upsertTransfer(tr)
                waitForApproval(client, baseUrl, tr.id)
                val statusReq = Request.Builder().url("$baseUrl/v1/transfers/${tr.id}/status").get().build()
                initResp = client.newCall(statusReq).execute().use { r ->
                    if (!r.isSuccessful) error("Status failed (${r.code})")
                    JSONObject(r.body?.string().orEmpty())
                }
            }

            // Build missing chunk map per item so resume skips already committed chunks
            val missingByItem = mutableMapOf<Int, Set<Int>>()
            val respItems = initResp.optJSONArray("items")
            if (respItems != null) {
                for (i in 0 until respItems.length()) {
                    val obj = respItems.getJSONObject(i)
                    val itemIdx = obj.getInt("itemIndex")
                    val arr = obj.getJSONArray("missingChunks")
                    val set = (0 until arr.length()).map { arr.getInt(it) }.toSet()
                    missingByItem[itemIdx] = set
                }
            }

            val sentTotal = java.util.concurrent.atomic.AtomicLong(
                tr.items.sumOf { item ->
                    val missingCount = missingByItem[item.itemIndex]?.size ?: item.totalChunks
                    val doneChunks = (item.totalChunks - missingCount).coerceAtLeast(0)
                    (doneChunks.toLong() * item.chunkSize).coerceAtMost(item.sizeBytes)
                },
            )
            tr = tr.copy(status = "in_progress", transferredBytes = sentTotal.get())
            repo.upsertTransfer(tr)

            val started = System.currentTimeMillis()
            val lastDbSaveMs = java.util.concurrent.atomic.AtomicLong(0L)
            val commitDigests = JSONArray()
            val pool = java.util.concurrent.Executors.newFixedThreadPool(4)
            val inFlight = java.util.concurrent.Semaphore(4)
            val firstError = java.util.concurrent.atomic.AtomicReference<Throwable?>(null)
            val progressLock = Any()

            try {
                for (item in tr.items) {
                    val missing = missingByItem[item.itemIndex] ?: (0 until item.totalChunks).toSet()
                    val md = MessageDigest.getInstance("SHA-256")
                    val futures = mutableListOf<java.util.concurrent.Future<*>>()
                    val uri = Uri.parse(item.sourceUri)
                    resolver.openInputStream(uri)?.use { inp ->
                        val buf = ByteArray(CHUNK_SIZE)
                        var chunkIdx = 0
                        while (true) {
                            cancelReasons[tr.id]?.let { reason ->
                                repo.upsertTransfer(tr.copy(status = reason))
                                return
                            }
                            firstError.get()?.let { throw it }
                            val read = readFully(inp, buf)
                            if (read <= 0 && chunkIdx > 0) break
                            val slice = if (read <= 0) ByteArray(0) else buf.copyOf(read)
                            md.update(slice)
                            if (chunkIdx in missing) {
                                val currentIdx = chunkIdx
                                val chunkHash = BridgeIdentity.sha256Hex(slice)
                                inFlight.acquire()
                                val f = pool.submit {
                                    try {
                                        if (firstError.get() != null || cancelReasons.containsKey(tr.id)) return@submit
                                        putChunkWithRetry(client, baseUrl, tr.id, item.itemIndex, currentIdx, slice, chunkHash)
                                        synchronized(item.receivedChunks) {
                                            item.receivedChunks.add(currentIdx)
                                        }
                                        val totalNow = sentTotal.addAndGet(slice.size.toLong())
                                        val elapsedSec = ((System.currentTimeMillis() - started).coerceAtLeast(100L)) / 1000.0
                                        val now = System.currentTimeMillis()
                                        val prevSave = lastDbSaveMs.get()
                                        val persist = (now - prevSave) > 400L || currentIdx == item.totalChunks - 1
                                        if (persist) lastDbSaveMs.set(now)
                                        synchronized(progressLock) {
                                            tr = tr.copy(
                                                status = "in_progress",
                                                transferredBytes = totalNow.coerceAtMost(tr.totalBytes),
                                                speedBytesPerSec = (totalNow / elapsedSec).toLong(),
                                            )
                                            repo.upsertTransfer(tr, persistToDb = persist)
                                        }
                                    } catch (t: Throwable) {
                                        firstError.compareAndSet(null, t)
                                    } finally {
                                        inFlight.release()
                                    }
                                }
                                futures.add(f)
                            }
                            chunkIdx++
                            if (read < CHUNK_SIZE) break
                        }
                    } ?: error("Could not read ${item.relPath}")

                    futures.forEach { it.get() }
                    firstError.get()?.let { throw it }
                    val wholeFileSha = md.digest().joinToString("") { "%02x".format(it) }
                    commitDigests.put(JSONObject().put("itemIndex", item.itemIndex).put("sha256", wholeFileSha))
                }
            } finally {
                pool.shutdownNow()
            }

            val commitBody = JSONObject().put("itemDigests", commitDigests).toString()
            val commitReq = Request.Builder()
                .url("$baseUrl/v1/transfers/${tr.id}/commit")
                .post(commitBody.toRequestBody("application/json".toMediaType()))
                .build()
            client.newCall(commitReq).execute().use { r ->
                if (!r.isSuccessful) error("Commit failed (${r.code}): ${r.body?.string()}")
            }
            repo.upsertTransfer(tr.copy(status = "completed", transferredBytes = tr.totalBytes))
        } catch (t: Throwable) {
            val reason = cancelReasons[tr.id]
            if (reason != null) {
                repo.upsertTransfer(tr.copy(status = reason))
            } else {
                repo.upsertTransfer(tr.copy(status = "failed", errorMsg = t.message ?: "Transfer failed"))
                throw t
            }
        }
    }

    private fun putChunkWithRetry(
        client: OkHttpClient,
        baseUrl: String,
        transferId: String,
        itemIdx: Int,
        chunkIdx: Int,
        slice: ByteArray,
        chunkHash: String,
    ) {
        var backoff = 200L
        var lastErr: Throwable? = null
        for (attempt in 0 until MAX_CHUNK_RETRIES) {
            if (cancelReasons.containsKey(transferId)) return
            val req = Request.Builder()
                .url("$baseUrl/v1/transfers/$transferId/chunks/$itemIdx/$chunkIdx")
                .header("X-Chunk-SHA256", chunkHash)
                .put(slice.toRequestBody("application/octet-stream".toMediaType()))
                .build()
            val res = runCatching {
                client.newCall(req).execute().use { r ->
                    if (!r.isSuccessful) {
                        val msg = r.body?.string().orEmpty()
                        if (r.code == 403 || r.code == 409) {
                            throw IllegalStateException("Chunk $chunkIdx rejected (${r.code}): $msg")
                        }
                        error("Chunk $chunkIdx failed (${r.code}): $msg")
                    }
                }
            }
            if (res.isSuccess) return
            val err = res.exceptionOrNull()
            if (err is IllegalStateException && err.message?.contains("rejected") == true) throw err
            lastErr = err
            Thread.sleep(backoff)
            backoff *= 2
        }
        throw lastErr ?: IllegalStateException("Chunk $chunkIdx failed after retries")
    }

    fun sendText(text: String, peer: TrustedDevice) {
        val transferId = UUID.randomUUID().toString()
        val data = text.toByteArray(Charsets.UTF_8)
        val kind = if (repo.classifyClipboardType(text) == "url") "url" else "text"
        val hash = BridgeIdentity.sha256Hex(data)
        val item = TransferItemState(0, "message.txt", data.size.toLong(), hash, CHUNK_SIZE.toLong(), 1, textContent = text)
        val tr = TransferRecord(
            id = transferId,
            direction = "send",
            kind = kind,
            peerDeviceId = peer.deviceId,
            peerName = peer.name,
            status = "in_progress",
            totalBytes = data.size.toLong(),
            totalFiles = 1,
            items = listOf(item),
        )
        repo.upsertTransfer(tr)

        val client = tlsClient(peer.deviceId, null)
        val baseUrl = peerBaseUrl(peer)
        val initBody = JSONObject().apply {
            put("transferId", transferId)
            put("senderDeviceId", identity.deviceId)
            put("senderName", repo.getSettings().deviceName)
            put("kind", kind)
            put("items", JSONArray().put(JSONObject().apply {
                put("itemIndex", 0)
                put("relPath", "message.txt")
                put("sizeBytes", data.size)
                put("sha256Expected", hash)
                put("chunkSize", CHUNK_SIZE)
                put("totalChunks", 1)
                put("textContent", text)
            }))
        }
        val initReq = Request.Builder()
            .url("$baseUrl/v1/transfers/init")
            .post(initBody.toString().toRequestBody("application/json".toMediaType()))
            .build()
        val initResp = client.newCall(initReq).execute().use { r ->
            if (!r.isSuccessful) error("Send text failed (${r.code})")
            JSONObject(r.body?.string().orEmpty())
        }
        if (initResp.optString("status") == "pending_approval") {
            waitForApproval(client, baseUrl, transferId)
        }
        val commitReq = Request.Builder().url("$baseUrl/v1/transfers/$transferId/commit").post(ByteArray(0).toRequestBody(null)).build()
        client.newCall(commitReq).execute().use { r ->
            if (!r.isSuccessful) error("Commit text failed (${r.code})")
        }
        repo.upsertTransfer(tr.copy(status = "completed", transferredBytes = data.size.toLong()))
    }

    fun pushClipboard(text: String, peer: TrustedDevice) {
        val blocked = repo.checkClipboardSensitivity(text)
        if (blocked != null) {
            repo.recordAuditLog("clipboard_blocked", peer.deviceId, "Blocked sensitive clipboard push: $blocked", "warning")
            error(blocked)
        }
        val client = tlsClient(peer.deviceId, null)
        val payload = JSONObject().apply {
            put("senderDeviceId", identity.deviceId)
            put("senderName", repo.getSettings().deviceName)
            put("content", text)
            put("contentType", repo.classifyClipboardType(text))
            put("sentAt", System.currentTimeMillis())
        }
        val req = Request.Builder()
            .url("${peerBaseUrl(peer)}/v1/clipboard")
            .post(payload.toString().toRequestBody("application/json".toMediaType()))
            .build()
        client.newCall(req).execute().use { r ->
            if (!r.isSuccessful) error("Clipboard rejected (${r.code}): ${r.body?.string()}")
        }
        repo.addClipboardItem(
            ClipboardItem(
                id = UUID.randomUUID().toString(),
                peerDeviceId = peer.deviceId,
                peerName = peer.name,
                direction = "sent",
                contentType = repo.classifyClipboardType(text),
                content = text,
            )
        )
    }

    fun pushClipboardImage(
        peer: TrustedDevice,
        imageBytes: ByteArray,
        mimeType: String = "image/png",
        fileName: String = "clipboard.png",
    ) {
        require(imageBytes.isNotEmpty() && imageBytes.size <= 8 * 1024 * 1024) {
            "Clipboard image must be between 1 byte and 8 MiB"
        }
        val client = tlsClient(peer.deviceId, null)
        val payload = JSONObject().apply {
            put("senderDeviceId", identity.deviceId)
            put("senderName", repo.getSettings().deviceName)
            put("content", fileName)
            put("contentType", "image")
            put("imageBase64", android.util.Base64.encodeToString(imageBytes, android.util.Base64.NO_WRAP))
            put("mimeType", mimeType)
            put("fileName", fileName)
            put("sentAt", System.currentTimeMillis())
        }
        val req = Request.Builder()
            .url("${peerBaseUrl(peer)}/v1/clipboard")
            .post(payload.toString().toRequestBody("application/json".toMediaType()))
            .build()
        client.newCall(req).execute().use { r ->
            if (!r.isSuccessful) error("Clipboard image rejected (${r.code}): ${r.body?.string()}")
        }
        repo.addClipboardItem(
            ClipboardItem(
                id = UUID.randomUUID().toString(),
                peerDeviceId = peer.deviceId,
                peerName = peer.name,
                direction = "sent",
                contentType = "image",
                content = fileName,
            )
        )
    }

    fun sendHandoff(
        peer: TrustedDevice,
        title: String,
        url: String,
        selectedText: String,
        note: String,
        tags: List<String> = emptyList(),
    ): HandoffPackageRecord {
        val cleanUrl = url.trim()
        require(repo.isSafeHttpUrl(cleanUrl)) { "Only http:// and https:// URLs are allowed for Handoff" }
        val cleanTitle = title.trim().ifBlank { cleanUrl.ifBlank { selectedText.trim().take(72).ifBlank { "Shared Handoff" } } }
        val now = System.currentTimeMillis()
        val pkg = HandoffPackageRecord(
            id = UUID.randomUUID().toString(),
            direction = "send",
            contentType = if (cleanUrl.isNotBlank()) "url" else "context",
            sourceDeviceId = identity.deviceId,
            sourceDeviceName = repo.getSettings().deviceName,
            destinationDeviceId = peer.deviceId,
            title = cleanTitle,
            url = cleanUrl,
            selectedText = selectedText.trim(),
            note = note.trim(),
            tags = tags.map { it.trim().lowercase().removePrefix("#") }.filter { it.isNotBlank() }.distinct(),
            status = "active",
            createdAt = now,
            updatedAt = now,
        )
        val client = tlsClient(peer.deviceId, null)
        val tagsArr = JSONArray()
        pkg.tags.forEach { tag -> tagsArr.put(tag) }
        val payload = JSONObject().apply {
            put("id", pkg.id)
            put("contentType", pkg.contentType)
            put("sourceDeviceId", pkg.sourceDeviceId)
            put("sourceDeviceName", pkg.sourceDeviceName)
            put("destinationDeviceId", pkg.destinationDeviceId)
            put("title", pkg.title)
            put("url", pkg.url)
            put("selectedText", pkg.selectedText)
            put("note", pkg.note)
            put("tags", tagsArr)
            put("createdAt", pkg.createdAt)
        }
        val req = Request.Builder()
            .url("${peerBaseUrl(peer)}/v1/handoff")
            .post(payload.toString().toRequestBody("application/json".toMediaType()))
            .build()
        client.newCall(req).execute().use { r ->
            if (!r.isSuccessful) error("Handoff rejected (${r.code}): ${r.body?.string()}")
        }
        repo.upsertHandoff(pkg)
        repo.recordAuditLog("handoff_sent", peer.deviceId, "Sent handoff \"${pkg.title}\" to ${peer.name}", "info")
        return pkg
    }

    fun browsePeerRoots(peer: TrustedDevice): List<RemoteFolderRootRecord> {
        val client = tlsClient(peer.deviceId, null)
        val req = Request.Builder().url("${peerBaseUrl(peer)}/v1/browse/roots").get().build()
        client.newCall(req).execute().use { r ->
            if (!r.isSuccessful) error("Browse roots failed (${r.code}): ${r.body?.string()}")
            val obj = JSONObject(r.body?.string().orEmpty())
            val arr = obj.optJSONArray("roots") ?: JSONArray()
            val out = mutableListOf<RemoteFolderRootRecord>()
            for (i in 0 until arr.length()) {
                val item = arr.optJSONObject(i) ?: continue
                out.add(
                    RemoteFolderRootRecord(
                        id = item.optString("id"),
                        name = item.optString("name"),
                        readOnly = item.optBoolean("readOnly", true),
                    )
                )
            }
            return out
        }
    }

    fun browsePeerFolder(peer: TrustedDevice, folderId: String, subPath: String = ""): RemoteFolderListingRecord {
        val client = tlsClient(peer.deviceId, null)
        val encId = URLEncoder.encode(folderId, "UTF-8")
        val encSub = URLEncoder.encode(subPath, "UTF-8")
        val req = Request.Builder()
            .url("${peerBaseUrl(peer)}/v1/browse/$encId/list?subPath=$encSub")
            .get()
            .build()
        client.newCall(req).execute().use { r ->
            if (!r.isSuccessful) error("Browse folder failed (${r.code}): ${r.body?.string()}")
            val obj = JSONObject(r.body?.string().orEmpty())
            val arr = obj.optJSONArray("entries") ?: JSONArray()
            val entries = mutableListOf<RemoteEntryRecord>()
            for (i in 0 until arr.length()) {
                val e = arr.optJSONObject(i) ?: continue
                entries.add(
                    RemoteEntryRecord(
                        name = e.optString("name"),
                        relPath = e.optString("relPath"),
                        isDir = e.optBoolean("isDir", false),
                        sizeBytes = e.optLong("sizeBytes", 0L),
                        modifiedAt = e.optLong("modifiedAt", 0L),
                    )
                )
            }
            return RemoteFolderListingRecord(
                folderId = obj.optString("folderId", folderId),
                folderName = obj.optString("folderName", "Shared Folder"),
                subPath = obj.optString("subPath", subPath),
                entries = entries,
            )
        }
    }

    fun pullPeerFile(context: Context, peer: TrustedDevice, folderId: String, relPath: String): String {
        val cleanName = relPath.substringAfterLast('/').trim().ifBlank { "pulled-file" }
        val encId = URLEncoder.encode(folderId, "UTF-8")
        val encRel = URLEncoder.encode(relPath, "UTF-8")
        val client = tlsClient(peer.deviceId, null).newBuilder()
            .readTimeout(0, TimeUnit.MILLISECONDS)
            .build()
        val req = Request.Builder()
            .url("${peerBaseUrl(peer)}/v1/browse/$encId/pull?relPath=$encRel")
            .get()
            .build()

        client.newCall(req).execute().use { r ->
            if (!r.isSuccessful) error("Pull failed (${r.code}): ${r.body?.string()}")
            val expectedSha = r.header("X-Bridge-SHA256").orEmpty().trim().lowercase()
            val bodyStream = r.body?.byteStream() ?: error("Empty response stream")
            val stageFile = File(repo.stagingDir, "pull-${UUID.randomUUID()}.bridgepart")
            val md = MessageDigest.getInstance("SHA-256")
            var totalBytes = 0L

            try {
                stageFile.outputStream().use { out ->
                    val buf = ByteArray(256 * 1024)
                    while (true) {
                        val n = bodyStream.read(buf)
                        if (n <= 0) break
                        md.update(buf, 0, n)
                        out.write(buf, 0, n)
                        totalBytes += n
                    }
                }
                val actualSha = md.digest().joinToString("") { "%02x".format(it) }
                if (expectedSha.isNotEmpty() && !actualSha.equals(expectedSha, ignoreCase = true)) {
                    error("SHA-256 verification failed on pulled file")
                }

                val savedRef = savePulledToDownloads(context, stageFile, cleanName)
                val tr = TransferRecord(
                    id = "pull-${UUID.randomUUID()}",
                    direction = "receive",
                    kind = "file",
                    peerDeviceId = peer.deviceId,
                    peerName = peer.name,
                    peerAddr = "${peer.lastIp}:${peer.port}",
                    status = "completed",
                    totalBytes = totalBytes,
                    transferredBytes = totalBytes,
                    totalFiles = 1,
                    items = listOf(
                        TransferItemState(
                            itemIndex = 0,
                            relPath = cleanName,
                            sizeBytes = totalBytes,
                            sha256Expected = actualSha,
                            chunkSize = CHUNK_SIZE.toLong(),
                            totalChunks = 1,
                            finalPath = savedRef,
                            status = "completed",
                        )
                    ),
                )
                repo.upsertTransfer(tr)
                repo.ingestTransferToInbox(tr)
                repo.recordAuditLog("remote_file_pulled", peer.deviceId, "Pulled \"$cleanName\" from ${peer.name}", "info")
                return savedRef
            } finally {
                stageFile.delete()
            }
        }
    }

    private fun savePulledToDownloads(context: Context, stageFile: File, fileName: String): String {
        val resolver = context.contentResolver
        val displayName = "${fileName.substringBeforeLast('.', fileName)}-${System.currentTimeMillis() % 10000}" +
            fileName.substringAfterLast('.', "").let { if (it.isNotEmpty() && fileName.contains('.')) ".$it" else "" }
        val targetName = run {
            val values = ContentValues().apply {
                put(MediaStore.Downloads.DISPLAY_NAME, fileName)
                put(MediaStore.Downloads.RELATIVE_PATH, "Download/Bridge")
                put(MediaStore.Downloads.IS_PENDING, 1)
            }
            val uri = resolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values)
                ?: resolver.insert(
                    MediaStore.Downloads.EXTERNAL_CONTENT_URI,
                    values.apply { put(MediaStore.Downloads.DISPLAY_NAME, displayName) }
                )
            if (uri != null) {
                resolver.openOutputStream(uri)?.use { out ->
                    stageFile.inputStream().use { inp -> inp.copyTo(out) }
                }
                val done = ContentValues().apply { put(MediaStore.Downloads.IS_PENDING, 0) }
                resolver.update(uri, done, null, null)
                return uri.toString()
            }
            displayName
        }
        val fallbackDir = File(context.getExternalFilesDir(Environment.DIRECTORY_DOWNLOADS), "Bridge").apply { mkdirs() }
        val dst = File(fallbackDir, targetName)
        stageFile.copyTo(dst, overwrite = true)
        return dst.absolutePath
    }

    private fun waitForApproval(client: OkHttpClient, baseUrl: String, transferId: String) {
        val deadline = System.currentTimeMillis() + 300_000L
        while (System.currentTimeMillis() < deadline) {
            if (cancelReasons.containsKey(transferId)) return
            Thread.sleep(650L)
            val req = Request.Builder().url("$baseUrl/v1/transfers/$transferId/status").get().build()
            val status = runCatching {
                client.newCall(req).execute().use { r ->
                    if (!r.isSuccessful) "" else JSONObject(r.body?.string().orEmpty()).optString("status")
                }
            }.getOrDefault("")
            if (status == "in_progress" || status == "completed") return
            if (status == "rejected" || status == "cancelled") error("Transfer $status by receiver")
        }
        error("Receiver approval timed out")
    }

    private fun walkDocumentTree(
        resolver: ContentResolver,
        treeUri: Uri,
        parentDocId: String,
        prefix: String,
        out: MutableList<Pair<Uri, String>>,
    ) {
        val childrenUri = DocumentsContract.buildChildDocumentsUriUsingTree(treeUri, parentDocId)
        val projection = arrayOf(
            DocumentsContract.Document.COLUMN_DOCUMENT_ID,
            DocumentsContract.Document.COLUMN_DISPLAY_NAME,
            DocumentsContract.Document.COLUMN_MIME_TYPE,
        )
        resolver.query(childrenUri, projection, null, null, null)?.use { c ->
            while (c.moveToNext()) {
                val docId = c.getString(0)
                val name = c.getString(1) ?: "item"
                val mime = c.getString(2) ?: ""
                val rel = "$prefix/$name"
                if (mime == DocumentsContract.Document.MIME_TYPE_DIR) {
                    walkDocumentTree(resolver, treeUri, docId, rel, out)
                } else {
                    val fileUri = DocumentsContract.buildDocumentUriUsingTree(treeUri, docId)
                    out.add(fileUri to rel)
                }
            }
        }
    }

    private fun resolveTreeDocName(resolver: ContentResolver, treeUri: Uri, docId: String): String {
        val docUri = DocumentsContract.buildDocumentUriUsingTree(treeUri, docId)
        resolver.query(docUri, arrayOf(DocumentsContract.Document.COLUMN_DISPLAY_NAME), null, null, null)?.use { c ->
            if (c.moveToFirst()) return c.getString(0).orEmpty()
        }
        return ""
    }

    private fun resolveFileName(resolver: ContentResolver, uri: Uri): String {
        resolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use { c ->
            if (c.moveToFirst()) return c.getString(0)
        }
        return uri.lastPathSegment ?: "bridge-file.bin"
    }

    private fun queryFileSize(resolver: ContentResolver, uri: Uri): Long {
        resolver.query(uri, arrayOf(OpenableColumns.SIZE), null, null, null)?.use { c ->
            if (c.moveToFirst() && !c.isNull(0)) {
                val sz = c.getLong(0)
                if (sz >= 0L) return sz
            }
        }
        return runCatching {
            resolver.openAssetFileDescriptor(uri, "r")?.use { it.length } ?: -1L
        }.getOrDefault(-1L).let { if (it >= 0L) it else computeSizeAndSha256(resolver, uri).first }
    }

    private fun computeSizeAndSha256(resolver: ContentResolver, uri: Uri): Pair<Long, String> {
        val md = MessageDigest.getInstance("SHA-256")
        var total = 0L
        resolver.openInputStream(uri)?.use { inp ->
            val buf = ByteArray(256 * 1024)
            while (true) {
                val n = inp.read(buf)
                if (n <= 0) break
                md.update(buf, 0, n)
                total += n
            }
        } ?: error("Cannot read selected file")
        return total to md.digest().joinToString("") { "%02x".format(it) }
    }

    private fun readFully(inp: InputStream, buf: ByteArray): Int {
        var off = 0
        while (off < buf.size) {
            val n = inp.read(buf, off, buf.size - off)
            if (n < 0) break
            off += n
        }
        return off
    }
}
