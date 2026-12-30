package dev.bridge.app.server

import android.content.ContentValues
import android.content.Context
import android.os.Environment
import android.provider.MediaStore
import dev.bridge.app.crypto.BridgeIdentity
import dev.bridge.app.data.BridgeRepository
import dev.bridge.app.data.ClipboardItem
import dev.bridge.app.data.HandoffPackageRecord
import dev.bridge.app.data.PendingPairSession
import dev.bridge.app.data.TransferItemState
import dev.bridge.app.data.TransferRecord
import dev.bridge.app.data.TrustedDevice
import dev.bridge.app.service.BridgeTransferService
import dev.bridge.app.transfer.ProtocolValidation
import org.json.JSONArray
import org.json.JSONObject
import java.io.BufferedInputStream
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.InputStream
import java.io.OutputStream
import java.io.RandomAccessFile
import java.net.Inet4Address
import java.net.NetworkInterface
import java.security.MessageDigest
import java.security.cert.X509Certificate
import java.util.UUID
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.Executors
import java.util.concurrent.Semaphore
import javax.net.ssl.SSLServerSocket
import javax.net.ssl.SSLSocket

/**
 * Embedded TLS 1.3 mTLS server on Android implementing the BRIDGE/1 wire protocol
 * for receiving files, text, pairing requests, and clipboard pushes from MacBook/desktop peers.
 */
class BridgeHttpServer(
    private val context: Context,
    private val identity: BridgeIdentity,
    private val repo: BridgeRepository,
    private val onIncomingApproval: (TransferRecord) -> Unit,
    private val onClipboardReceived: (ClipboardItem) -> Unit,
    private val onPingReceived: (peerName: String, reason: String) -> Unit = { _, _ -> },
) {
    private val executor = Executors.newFixedThreadPool(16)
    private val chunkSemaphore = Semaphore(4)
    private val activeTokens = ConcurrentHashMap<String, Long>()
    private val pairRateBuckets = ConcurrentHashMap<String, MutableList<Long>>()
    private var serverSocket: SSLServerSocket? = null
    @Volatile
    private var running = false

    private fun allowPairAttempt(remoteIp: String): Boolean {
        val now = System.currentTimeMillis()
        val cutoff = now - 60_000L
        val bucket = pairRateBuckets.computeIfAbsent(remoteIp) { mutableListOf() }
        synchronized(bucket) {
            bucket.removeAll { it <= cutoff }
            if (bucket.size >= 8) return false
            bucket.add(now)
            return true
        }
    }

    fun registerSingleUseQrToken(nonce: String, expiresAtSec: Long) {
        activeTokens[nonce] = expiresAtSec
    }

    fun localIpv4Endpoints(port: Int): List<String> {
        val eps = mutableListOf<String>()
        runCatching {
            val ifaces = NetworkInterface.getNetworkInterfaces()
            while (ifaces.hasMoreElements()) {
                val iface = ifaces.nextElement()
                if (!iface.isUp || iface.isLoopback) continue
                val addrs = iface.inetAddresses
                while (addrs.hasMoreElements()) {
                    val addr = addrs.nextElement()
                    if (addr is Inet4Address && !addr.isLoopbackAddress) {
                        eps.add("${addr.hostAddress}:$port")
                    }
                }
            }
        }
        return eps.ifEmpty { listOf("127.0.0.1:$port") }
    }

    fun start(port: Int = repo.getSettings().listenPort) {
        if (running) return
        running = true
        executor.execute {
            runCatching {
                val ssf = identity.buildServerSocketFactory()
                val ss = ssf.createServerSocket(port) as SSLServerSocket
                ss.enabledProtocols = arrayOf("TLSv1.3")
                ss.wantClientAuth = true
                serverSocket = ss
                while (running) {
                    val sock = ss.accept() as SSLSocket
                    executor.execute { handleSocket(sock) }
                }
            }
        }
    }

    fun stop() {
        running = false
        runCatching { serverSocket?.close() }
        serverSocket = null
    }

    fun acceptRelayedSocket(rawSocket: java.net.Socket) {
        if (!running) {
            runCatching { rawSocket.close() }
            return
        }
        executor.execute {
            runCatching {
                val (ctx, _) = identity.buildPinnedSSLContext(null, null)
                val sslSock = ctx.socketFactory.createSocket(rawSocket, "bridge.relay", 443, true) as SSLSocket
                sslSock.useClientMode = false
                sslSock.enabledProtocols = arrayOf("TLSv1.3")
                sslSock.wantClientAuth = true
                handleSocket(sslSock, isRelayed = true)
            }.onFailure {
                runCatching { rawSocket.close() }
            }
        }
    }

    private fun handleSocket(sock: SSLSocket, isRelayed: Boolean = false) {
        sock.use { s ->
            s.soTimeout = 30_000
            runCatching {
                s.startHandshake()
                val input = BufferedInputStream(s.inputStream, 64 * 1024)
                val out = s.outputStream
                val remoteIp = if (isRelayed) "" else (s.inetAddress.hostAddress ?: "")
                val peerCert = runCatching {
                    s.session.peerCertificates.firstOrNull() as? X509Certificate
                }.getOrNull()

                while (running) {
                    val req = readHttpRequest(input) ?: break
                    dispatch(req, remoteIp, peerCert, out)
                    if (req.headers["connection"]?.equals("close", ignoreCase = true) == true) break
                }
            }
        }
    }

    private data class HttpRequest(
        val method: String,
        val path: String,
        val headers: Map<String, String>,
        val body: ByteArray,
    )

    private fun readHttpRequest(input: BufferedInputStream): HttpRequest? {
        val headerBuf = ByteArrayOutputStream()
        var prev = -1
        var cur: Int
        var crlfCount = 0
        while (true) {
            cur = input.read()
            if (cur == -1) return null
            headerBuf.write(cur)
            if (headerBuf.size() > 65536) return null
            if (prev == '\r'.code && cur == '\n'.code) {
                crlfCount++
                if (crlfCount == 2) break
            } else if (cur != '\r'.code) {
                crlfCount = 0
            }
            prev = cur
        }

        val headerStr = headerBuf.toString(Charsets.UTF_8.name())
        val lines = headerStr.split("\r\n").filter { it.isNotEmpty() }
        if (lines.isEmpty()) return null
        val parts = lines[0].split(" ")
        if (parts.size < 2) return null
        val method = parts[0].uppercase()
        val rawPath = parts[1].substringBefore('?')

        val headers = mutableMapOf<String, String>()
        for (i in 1 until lines.size) {
            val idx = lines[i].indexOf(':')
            if (idx > 0) {
                headers[lines[i].substring(0, idx).trim().lowercase()] = lines[i].substring(idx + 1).trim()
            }
        }

        val contentLen = headers["content-length"]?.toIntOrNull() ?: 0
        if (contentLen < 0 || contentLen > 16 * 1024 * 1024) return null
        val body = ByteArray(contentLen)
        var offset = 0
        while (offset < contentLen) {
            val n = input.read(body, offset, contentLen - offset)
            if (n < 0) return null
            offset += n
        }
        return HttpRequest(method, rawPath, headers, body)
    }

    private fun dispatch(req: HttpRequest, remoteIp: String, peerCert: X509Certificate?, out: OutputStream) {
        val path = req.path
        when {
            req.method == "GET" && path == "/v1/health" -> handleHealth(out)
            req.method == "POST" && path == "/v1/pair/request" -> handlePairRequest(req, remoteIp, peerCert, out)
            else -> {
                val trusted = authenticateTrustedPeer(peerCert, remoteIp)
                if (trusted == null) {
                    writeJson(out, 403, JSONObject().put("error", "device is not trusted or revoked"))
                    return
                }
                when {
                    req.method == "POST" && path == "/v1/transfers/init" -> handleTransferInit(req, trusted, out)
                    req.method == "GET" && path.startsWith("/v1/transfers/") && path.endsWith("/status") -> {
                        val id = path.removePrefix("/v1/transfers/").removeSuffix("/status")
                        handleTransferStatus(id, trusted, out)
                    }
                    req.method == "PUT" && path.startsWith("/v1/transfers/") && path.contains("/chunks/") -> {
                        val segs = path.removePrefix("/v1/transfers/").split("/")
                        if (segs.size == 4 && segs[1] == "chunks") {
                            handlePutChunk(segs[0], segs[2].toIntOrNull() ?: -1, segs[3].toIntOrNull() ?: -1, req, trusted, out)
                        } else {
                            writeJson(out, 404, JSONObject().put("error", "not found"))
                        }
                    }
                    req.method == "POST" && path.startsWith("/v1/transfers/") && path.endsWith("/commit") -> {
                        val id = path.removePrefix("/v1/transfers/").removeSuffix("/commit")
                        handleCommit(id, req, trusted, out)
                    }
                    req.method == "POST" && path.startsWith("/v1/transfers/") && path.endsWith("/cancel") -> {
                        val id = path.removePrefix("/v1/transfers/").removeSuffix("/cancel")
                        handleCancel(id, trusted, out)
                    }
                    req.method == "POST" && path == "/v1/clipboard" -> handleClipboard(req, trusted, out)
                    req.method == "POST" && path == "/v1/handoff" -> handleHandoff(req, trusted, out)
                    req.method == "POST" && path == "/v1/ping" -> handlePing(req, trusted, out)
                    else -> writeJson(out, 404, JSONObject().put("error", "endpoint not found"))
                }
            }
        }
    }

    private fun authenticateTrustedPeer(peerCert: X509Certificate?, remoteIp: String): TrustedDevice? {
        if (peerCert == null) return null
        val verified = BridgeIdentity.extractPeerIdentity(peerCert) ?: return null
        var dev = repo.getTrustedDevice(verified.deviceId) ?: return null
        if (dev.revoked) return null
        if (dev.publicKeyB64.isNotBlank() && dev.publicKeyB64 != verified.publicKeyB64) return null
        val certRotated = !dev.certSha256.equals(verified.certSha256, ignoreCase = true)
        val ipChanged = remoteIp.isNotBlank() && remoteIp != dev.lastIp
        if (certRotated || ipChanged) {
            dev = dev.copy(
                certSha256 = verified.certSha256,
                lastIp = if (remoteIp.isNotBlank()) remoteIp else dev.lastIp,
                lastSeenAt = System.currentTimeMillis(),
            )
            repo.upsertTrustedDevice(dev)
            if (certRotated) {
                repo.recordAuditLog("cert_pin_rotated", dev.deviceId, "Updated rotated X.509 certificate pin for verified P-256 device key", "info")
            }
        }
        return dev
    }

    private fun handleHealth(out: OutputStream) {
        val cfg = repo.getSettings()
        val obj = JSONObject().apply {
            put("protocolVersion", "BRIDGE/1")
            put("deviceId", identity.deviceId)
            put("name", cfg.deviceName)
            put("os", "android")
            put("publicKeyB64", identity.publicKeyB64)
            put("certSha256", identity.certSha256)
            put("port", cfg.listenPort)
            readBatteryState()?.let { (lvl, chg) ->
                put("batteryLevel", lvl)
                put("charging", chg)
            }
        }
        writeJson(out, 200, obj)
    }

    private fun readBatteryState(): Pair<Int, Boolean>? = runCatching {
        val intent = context.registerReceiver(null, android.content.IntentFilter(android.content.Intent.ACTION_BATTERY_CHANGED))
            ?: return@runCatching null
        val level = intent.getIntExtra(android.os.BatteryManager.EXTRA_LEVEL, -1)
        val scale = intent.getIntExtra(android.os.BatteryManager.EXTRA_SCALE, -1)
        if (level < 0 || scale <= 0) return@runCatching null
        val pct = ((level * 100f) / scale).toInt().coerceIn(0, 100)
        val status = intent.getIntExtra(android.os.BatteryManager.EXTRA_STATUS, -1)
        val charging = status == android.os.BatteryManager.BATTERY_STATUS_CHARGING ||
            status == android.os.BatteryManager.BATTERY_STATUS_FULL
        pct to charging
    }.getOrNull()

    private fun handlePing(req: HttpRequest, peer: TrustedDevice, out: OutputStream) {
        val body = runCatching { JSONObject(req.body.toString(Charsets.UTF_8)) }.getOrNull()
        val reason = body?.optString("reason").orEmpty().ifBlank { "ring" }
        repo.recordAuditLog("device_ping", peer.deviceId, "Ping ($reason) received from ${peer.name}", "info")
        onPingReceived(peer.name, reason)
        writeJson(out, 200, JSONObject().put("ok", true))
    }

    private fun handlePairRequest(req: HttpRequest, remoteIp: String, peerCert: X509Certificate?, out: OutputStream) {
        if (!allowPairAttempt(remoteIp)) {
            repo.recordAuditLog("pair_rate_limited", remoteIp, "Rate-limited pairing attempts from $remoteIp", "warning")
            writeJson(out, 429, JSONObject().put("error", "too many pairing attempts; try again later"))
            return
        }
        val body = runCatching { JSONObject(req.body.toString(Charsets.UTF_8)) }.getOrNull()
        if (body == null) {
            writeJson(out, 400, JSONObject().put("error", "invalid json"))
            return
        }
        val devId = body.optString("deviceId")
        val name = body.optString("name", "Desktop")
        val os = body.optString("os", "darwin")
        val pubB64 = body.optString("publicKeyB64")
        val certHash = body.optString("certSha256")
        val peerNonce = body.optString("nonce")
        val qrToken = body.optString("qrToken")
        val port = body.optInt("port", 53317)

        if (peerCert == null) {
            writeJson(out, 401, JSONObject().put("error", "client TLS certificate required for pairing"))
            return
        }
        val verified = BridgeIdentity.extractPeerIdentity(peerCert)
        if (verified == null ||
            verified.deviceId != devId.lowercase() ||
            !verified.certSha256.equals(certHash, ignoreCase = true) ||
            verified.publicKeyB64 != pubB64
        ) {
            writeJson(out, 401, JSONObject().put("error", "identity mismatch with TLS cert"))
            return
        }

        var autoApproved = false
        if (qrToken.isNotBlank()) {
            val exp = activeTokens.remove(qrToken)
            if (exp == null || System.currentTimeMillis() / 1000L > exp) {
                writeJson(out, 403, JSONObject().put("error", "invalid or expired QR token"))
                return
            }
            autoApproved = true
        }

        val localNonce = BridgeIdentity.randomNonceHex(16)
        val sas = BridgeIdentity.deriveSAS(identity.deviceId, devId, localNonce, peerNonce)
        val sessionId = BridgeIdentity.randomNonceHex(12)
        val peer = TrustedDevice(
            deviceId = devId,
            name = name,
            os = os,
            publicKeyB64 = pubB64,
            certSha256 = certHash,
            lastIp = remoteIp,
            port = port,
            lastSeenAt = System.currentTimeMillis(),
        )

        if (autoApproved) {
            repo.upsertTrustedDevice(peer)
            repo.recordAuditLog("pair_approved", peer.deviceId, "Paired via QR with ${peer.name}", "info")
        } else {
            repo.addPendingPair(
                PendingPairSession(
                    sessionId = sessionId,
                    peer = peer,
                    sas = sas,
                    expiresAt = System.currentTimeMillis() + 300_000L,
                )
            )
        }

        val cfg = repo.getSettings()
        writeJson(
            out,
            200,
            JSONObject().apply {
                put("deviceId", identity.deviceId)
                put("name", cfg.deviceName)
                put("os", "android")
                put("publicKeyB64", identity.publicKeyB64)
                put("certSha256", identity.certSha256)
                put("nonce", localNonce)
                put("sas", sas)
                put("autoApproved", autoApproved)
                put("sessionId", sessionId)
            }
        )
    }

    private fun handleTransferInit(req: HttpRequest, peer: TrustedDevice, out: OutputStream) {
        val body = runCatching { JSONObject(req.body.toString(Charsets.UTF_8)) }.getOrNull()
        if (body == null) {
            writeJson(out, 400, JSONObject().put("error", "invalid json"))
            return
        }
        val transferId = body.optString("transferId")
        if (!ProtocolValidation.isValidTransferId(transferId)) {
            writeJson(out, 400, JSONObject().put("error", "invalid transferId"))
            return
        }
        val existing = repo.getTransfer(transferId)
        if (existing != null) {
            if (existing.peerDeviceId != peer.deviceId) {
                writeJson(out, 403, JSONObject().put("error", "transfer belongs to another peer"))
                return
            }
            writeJson(out, 200, buildInitResponse(existing))
            return
        }

        val kind = body.optString("kind", "file")
        val cfg = repo.getSettings()
        val policy = body.optString("conflictPolicy").ifBlank { cfg.conflictPolicy }
        val itemsArr = body.optJSONArray("items") ?: JSONArray()
        val stageDir = File(repo.stagingDir, transferId).apply { mkdirs() }
        val items = mutableListOf<TransferItemState>()
        var totalBytes = 0L

        for (i in 0 until itemsArr.length()) {
            val o = itemsArr.getJSONObject(i)
            val safeRel = ProtocolValidation.sanitizeRelativePath(o.optString("relPath"))
            if (safeRel == null) {
                writeJson(out, 400, JSONObject().put("error", "unsafe relative path"))
                return
            }
            val sizeBytes = o.optLong("sizeBytes", 0L)
            totalBytes += sizeBytes
            items.add(
                TransferItemState(
                    itemIndex = o.optInt("itemIndex", i),
                    relPath = safeRel,
                    sizeBytes = sizeBytes,
                    sha256Expected = o.optString("sha256Expected").lowercase(),
                    chunkSize = o.optLong("chunkSize", 4L * 1024 * 1024),
                    totalChunks = o.optInt("totalChunks", 1),
                    stagingPath = File(stageDir, "item-$i.bridgepart").absolutePath,
                    textContent = o.optString("textContent", ""),
                )
            )
        }

        val autoAccept = peer.autoAccept || cfg.autoAcceptTrusted
        val status = if (autoAccept) "in_progress" else "pending_approval"
        val tr = TransferRecord(
            id = transferId,
            direction = "receive",
            kind = kind,
            peerDeviceId = peer.deviceId,
            peerName = peer.name,
            status = status,
            conflictPolicy = policy,
            totalBytes = totalBytes,
            totalFiles = items.size,
            items = items,
        )
        repo.upsertTransfer(tr)
        if (autoAccept && (kind == "text" || kind == "url")) {
            val doneItems = tr.items.map { it.copy(status = "completed") }
            val completed = tr.copy(status = "completed", transferredBytes = tr.totalBytes, items = doneItems)
            repo.upsertTransfer(completed)
            repo.ingestTransferToInbox(completed)
            writeJson(out, 200, buildInitResponse(completed))
            return
        }
        if (status == "pending_approval") {
            onIncomingApproval(tr)
            if (!cfg.quietMode) {
                BridgeTransferService.notifyAlert(context, "Bridge · Approval Needed", "${peer.name} wants to send ${items.size} item(s)")
            }
        }
        writeJson(out, 200, buildInitResponse(tr))
    }

    private fun handleTransferStatus(id: String, peer: TrustedDevice, out: OutputStream) {
        if (!ProtocolValidation.isValidTransferId(id)) {
            writeJson(out, 400, JSONObject().put("error", "invalid transferId"))
            return
        }
        val tr = repo.getTransfer(id)
        if (tr == null) {
            writeJson(out, 404, JSONObject().put("error", "transfer not found"))
            return
        }
        if (tr.peerDeviceId != peer.deviceId) {
            writeJson(out, 403, JSONObject().put("error", "forbidden"))
            return
        }
        writeJson(
            out,
            200,
            buildInitResponse(tr).apply {
                put("transferredBytes", tr.transferredBytes)
                put("totalBytes", tr.totalBytes)
            }
        )
    }

    private fun handlePutChunk(
        transferId: String,
        itemIndex: Int,
        chunkIndex: Int,
        req: HttpRequest,
        peer: TrustedDevice,
        out: OutputStream,
    ) {
        if (!ProtocolValidation.isValidTransferId(transferId)) {
            writeJson(out, 400, JSONObject().put("error", "invalid transferId"))
            return
        }
        val tr = repo.getTransfer(transferId)
        if (tr == null) {
            writeJson(out, 404, JSONObject().put("error", "transfer not found"))
            return
        }
        if (tr.peerDeviceId != peer.deviceId) {
            writeJson(out, 403, JSONObject().put("error", "forbidden"))
            return
        }
        if (tr.status == "rejected" || tr.status == "cancelled") {
            writeJson(out, 409, JSONObject().put("error", "transfer rejected or cancelled"))
            return
        }
        if (tr.status == "pending_approval") {
            writeJson(out, 202, JSONObject().put("error", "awaiting receiver approval"))
            return
        }
        val item = tr.items.getOrNull(itemIndex)
        if (item == null || chunkIndex < 0 || chunkIndex >= item.totalChunks) {
            writeJson(out, 400, JSONObject().put("error", "invalid item/chunk index"))
            return
        }
        val expectedHash = req.headers["x-chunk-sha256"]?.lowercase().orEmpty()
        chunkSemaphore.acquire()
        try {
            val actualHash = BridgeIdentity.sha256Hex(req.body)
            if (expectedHash.isNotBlank() && expectedHash != actualHash) {
                writeJson(out, 422, JSONObject().put("error", "chunk sha256 mismatch"))
                return
            }

            RandomAccessFile(File(item.stagingPath), "rw").use { raf ->
                raf.seek(chunkIndex.toLong() * item.chunkSize)
                raf.write(req.body)
            }
        } finally {
            chunkSemaphore.release()
        }
        val newlyAdded: Boolean
        val receivedCount: Int
        synchronized(item.receivedChunks) {
            newlyAdded = item.receivedChunks.add(chunkIndex)
            receivedCount = item.receivedChunks.size
        }
        val delta = if (newlyAdded) req.body.size.toLong() else 0L
        synchronized(tr) {
            val fresh = repo.getTransfer(transferId) ?: tr
            repo.upsertTransfer(fresh.copy(status = "in_progress", transferredBytes = fresh.transferredBytes + delta))
        }
        writeJson(
            out,
            200,
            JSONObject().apply {
                put("verified", true)
                put("receivedChunks", receivedCount)
                put("totalChunks", item.totalChunks)
            }
        )
    }

    private fun handleCommit(transferId: String, req: HttpRequest, peer: TrustedDevice, out: OutputStream) {
        if (!ProtocolValidation.isValidTransferId(transferId)) {
            writeJson(out, 400, JSONObject().put("error", "invalid transferId"))
            return
        }
        val tr = repo.getTransfer(transferId)
        if (tr == null || tr.peerDeviceId != peer.deviceId) {
            writeJson(out, 404, JSONObject().put("error", "transfer not found"))
            return
        }
        if (tr.status == "completed") {
            val savedPaths = JSONArray()
            tr.items.forEach { if (it.finalPath.isNotBlank()) savedPaths.put(it.finalPath) }
            writeJson(
                out,
                200,
                JSONObject().apply {
                    put("transferId", tr.id)
                    put("status", "completed")
                    put("savedPaths", savedPaths)
                }
            )
            return
        }
        if (tr.status != "in_progress") {
            writeJson(out, 409, JSONObject().put("error", "transfer cannot be committed in status: ${tr.status}"))
            return
        }
        val commitDigests = mutableMapOf<Int, String>()
        if (req.body.isNotEmpty()) {
            val bodyJson = runCatching { JSONObject(req.body.toString(Charsets.UTF_8)) }.getOrNull()
            val arr = bodyJson?.optJSONArray("itemDigests")
            if (arr != null) {
                for (i in 0 until arr.length()) {
                    val o = arr.optJSONObject(i) ?: continue
                    val idx = o.optInt("itemIndex", -1)
                    val sha = o.optString("sha256").trim()
                    if (idx >= 0 && sha.isNotEmpty()) commitDigests[idx] = sha
                }
            }
        }
        val savedPaths = JSONArray()
        for (item in tr.items) {
            if (tr.kind == "text" || tr.kind == "url") {
                item.status = "completed"
                continue
            }
            val stage = File(item.stagingPath)
            if (item.missingChunks().isNotEmpty()) {
                writeJson(out, 409, JSONObject().put("error", "missing chunks"))
                return
            }
            val manifestSha = item.sha256Expected
            val commitSha = commitDigests[item.itemIndex].orEmpty()
            if (manifestSha.isNotBlank() && commitSha.isNotBlank() && !manifestSha.equals(commitSha, ignoreCase = true)) {
                repo.upsertTransfer(tr.copy(status = "failed", errorMsg = "Commit digest conflicts with manifest digest"))
                writeJson(out, 422, JSONObject().put("error", "Commit digest conflicts with manifest digest"))
                return
            }
            val expectedSha = manifestSha.ifBlank { commitSha }
            val actualSha = fileSha256(stage)
            if (expectedSha.isNotBlank() && !actualSha.equals(expectedSha, ignoreCase = true)) {
                repo.upsertTransfer(tr.copy(status = "failed", errorMsg = "SHA-256 verification failed"))
                writeJson(out, 422, JSONObject().put("error", "SHA-256 mismatch"))
                return
            }
            val saved = saveToDownloads(stage, item.relPath, expectedSha, tr.conflictPolicy)
            if (saved == null) {
                item.status = "skipped"
                continue
            }
            item.finalPath = saved
            item.status = "completed"
            savedPaths.put(saved)
        }
        File(repo.stagingDir, transferId).deleteRecursively()
        val completed = tr.copy(status = "completed", transferredBytes = tr.totalBytes)
        repo.upsertTransfer(completed)
        repo.ingestTransferToInbox(completed)
        if (!repo.getSettings().quietMode) {
            BridgeTransferService.notifyAlert(context, "Bridge · Transfer Received", "Saved ${tr.totalFiles} item(s) from ${peer.name}")
        }
        writeJson(
            out,
            200,
            JSONObject().apply {
                put("transferId", tr.id)
                put("status", "completed")
                put("savedPaths", savedPaths)
            }
        )
    }

    private fun handleCancel(transferId: String, peer: TrustedDevice, out: OutputStream) {
        if (!ProtocolValidation.isValidTransferId(transferId)) {
            writeJson(out, 400, JSONObject().put("error", "invalid transferId"))
            return
        }
        val tr = repo.getTransfer(transferId)
        if (tr != null && tr.peerDeviceId == peer.deviceId) {
            repo.upsertTransfer(tr.copy(status = "cancelled", errorMsg = "Cancelled by peer"))
            File(repo.stagingDir, transferId).deleteRecursively()
        }
        writeJson(out, 200, JSONObject().put("cancelled", true))
    }

    private fun handleClipboard(req: HttpRequest, peer: TrustedDevice, out: OutputStream) {
        val cfg = repo.getSettings()
        if (!cfg.clipboardSync || !peer.allowClipboard) {
            writeJson(out, 403, JSONObject().put("error", "clipboard sync disabled for this device"))
            return
        }
        val body = runCatching { JSONObject(req.body.toString(Charsets.UTF_8)) }.getOrNull()
        val contentType = body?.optString("contentType").orEmpty()
        val imageB64 = body?.optString("imageBase64").orEmpty()
        if (contentType == "image" && imageB64.isNotBlank()) {
            val rawImg = runCatching { android.util.Base64.decode(imageB64, android.util.Base64.DEFAULT) }.getOrNull()
            if (rawImg == null || rawImg.isEmpty() || rawImg.size > 8 * 1024 * 1024) {
                writeJson(out, 413, JSONObject().put("error", "invalid or oversized clipboard image (max 8 MiB)"))
                return
            }
            val (mime, ext) = sniffImageMagic(rawImg) ?: run {
                writeJson(out, 415, JSONObject().put("error", "only PNG and JPEG clipboard images are supported"))
                return
            }
            val rawName = body?.optString("fileName").orEmpty().ifBlank { "clipboard-${System.currentTimeMillis()}$ext" }
            val safeName = MultipartStreamParser.sanitizeFileName(rawName)
            val tmpFile = File.createTempFile("clip-", ext, repo.stagingDir)
            val savedPath = try {
                tmpFile.writeBytes(rawImg)
                val shaHex = BridgeIdentity.sha256Hex(rawImg)
                saveToDownloads(tmpFile, safeName, shaHex, "rename")
            } finally {
                tmpFile.delete()
            }
            if (savedPath == null) {
                writeJson(out, 500, JSONObject().put("error", "failed to save clipboard image"))
                return
            }
            val entry = ClipboardItem(
                id = UUID.randomUUID().toString(),
                peerDeviceId = peer.deviceId,
                peerName = peer.name,
                direction = "received",
                contentType = "image",
                content = savedPath,
            )
            repo.addClipboardItem(entry)
            repo.createLocalInboxFile(
                fileName = safeName,
                localPath = savedPath,
                sha256 = BridgeIdentity.sha256Hex(rawImg),
                mimeType = mime,
                sizeBytes = rawImg.size.toLong(),
                tags = listOf("clipboard"),
                deviceName = peer.name,
            )
            android.os.Handler(android.os.Looper.getMainLooper()).post {
                runCatching {
                    val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as android.content.ClipboardManager
                    cm.setPrimaryClip(android.content.ClipData.newUri(context.contentResolver, "Bridge Image", android.net.Uri.parse(savedPath)))
                }
            }
            writeJson(out, 200, JSONObject().put("id", entry.id).put("received", true))
            return
        }
        val content = body?.optString("content").orEmpty()
        if (content.isBlank()) {
            writeJson(out, 400, JSONObject().put("error", "empty content"))
            return
        }
        val entry = ClipboardItem(
            id = UUID.randomUUID().toString(),
            peerDeviceId = peer.deviceId,
            peerName = peer.name,
            direction = "received",
            contentType = repo.classifyClipboardType(content),
            content = content,
        )
        repo.recordRemoteClipboardHash(content)
        repo.addClipboardItem(entry)
        repo.ingestClipboardToInbox(entry)
        onClipboardReceived(entry)
        writeJson(out, 200, JSONObject().put("id", entry.id).put("received", true))
    }

    private fun sniffImageMagic(bytes: ByteArray): Pair<String, String>? {
        if (bytes.size >= 8 &&
            bytes[0] == 0x89.toByte() && bytes[1] == 0x50.toByte() &&
            bytes[2] == 0x4E.toByte() && bytes[3] == 0x47.toByte() &&
            bytes[4] == 0x0D.toByte() && bytes[5] == 0x0A.toByte() &&
            bytes[6] == 0x1A.toByte() && bytes[7] == 0x0A.toByte()
        ) {
            return "image/png" to ".png"
        }
        if (bytes.size >= 3 && bytes[0] == 0xFF.toByte() && bytes[1] == 0xD8.toByte() && bytes[2] == 0xFF.toByte()) {
            return "image/jpeg" to ".jpg"
        }
        return null
    }

    private fun handleHandoff(req: HttpRequest, peer: TrustedDevice, out: OutputStream) {
        val body = runCatching { JSONObject(req.body.toString(Charsets.UTF_8)) }.getOrNull()
        if (body == null) {
            writeJson(out, 400, JSONObject().put("error", "invalid json"))
            return
        }
        val url = body.optString("url")
        if (!repo.isSafeHttpUrl(url)) {
            writeJson(out, 400, JSONObject().put("error", "disallowed URL scheme (http/https only)"))
            return
        }
        val tagsList = mutableListOf<String>()
        val arr = body.optJSONArray("tags")
        if (arr != null) {
            for (i in 0 until arr.length()) tagsList.add(arr.optString(i))
        }
        val pkg = HandoffPackageRecord(
            id = body.optString("id").ifBlank { UUID.randomUUID().toString() },
            direction = "receive",
            contentType = body.optString("contentType", if (url.isNotBlank()) "url" else "context"),
            sourceDeviceId = peer.deviceId,
            sourceDeviceName = peer.name,
            destinationDeviceId = identity.deviceId,
            title = body.optString("title").ifBlank { url.ifBlank { "Shared Handoff" } },
            url = url.trim(),
            selectedText = body.optString("selectedText"),
            note = body.optString("note"),
            fileRef = body.optString("fileRef"),
            tags = tagsList,
            createdAt = body.optLong("createdAt", System.currentTimeMillis()),
        )
        val saved = repo.acceptIncomingHandoff(pkg)
        if (!repo.getSettings().quietMode) {
            BridgeTransferService.notifyAlert(context, "Bridge Handoff", "${saved.title} · from ${peer.name}")
        }
        writeJson(
            out,
            200,
            JSONObject().apply {
                put("id", saved.id)
                put("title", saved.title)
                put("status", saved.status)
            },
        )
    }

    private fun saveToDownloads(stagedFile: File, relPath: String, expectedSha: String, conflictPolicy: String): String? {
        val cleanName = File(relPath).name
        val subDir = File(relPath).parent?.replace("\\", "/")?.trim('/') ?: ""
        val relativeCollection = if (subDir.isNotBlank()) "${Environment.DIRECTORY_DOWNLOADS}/Bridge/$subDir" else "${Environment.DIRECTORY_DOWNLOADS}/Bridge"
        val resolver = context.contentResolver

        val existingUri = findMediaStoreDownload(relativeCollection, cleanName)
        var targetDisplayName = cleanName

        if (existingUri != null) {
            when (conflictPolicy.lowercase()) {
                "skip" -> {
                    stagedFile.delete()
                    return null
                }
                "keep_both" -> {
                    val existingSha = runCatching {
                        resolver.openInputStream(existingUri)?.use { streamSha256(it) }
                    }.getOrNull()
                    if (existingSha != null && existingSha.equals(expectedSha, ignoreCase = true)) {
                        stagedFile.delete()
                        return null
                    }
                    targetDisplayName = uniqueName(cleanName, "bridge-${System.currentTimeMillis() / 1000}")
                }
                "replace" -> {
                    runCatching { resolver.delete(existingUri, null, null) }
                }
                else -> {
                    var counter = 1
                    var candidate = uniqueName(cleanName, counter.toString())
                    while (findMediaStoreDownload(relativeCollection, candidate) != null && counter < 999) {
                        counter++
                        candidate = uniqueName(cleanName, counter.toString())
                    }
                    targetDisplayName = candidate
                }
            }
        }

        val values = ContentValues().apply {
            put(MediaStore.Downloads.DISPLAY_NAME, targetDisplayName)
            put(MediaStore.Downloads.RELATIVE_PATH, relativeCollection)
            put(MediaStore.Downloads.IS_PENDING, 1)
        }
        val uri = resolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values)
        if (uri != null) {
            resolver.openOutputStream(uri)?.use { out ->
                stagedFile.inputStream().use { inp -> inp.copyTo(out) }
            }
            values.clear()
            values.put(MediaStore.Downloads.IS_PENDING, 0)
            resolver.update(uri, values, null, null)
            stagedFile.delete()
            return "$relativeCollection/$targetDisplayName"
        }
        val fallbackDir = File(context.getExternalFilesDir(Environment.DIRECTORY_DOWNLOADS), "Bridge/$subDir").apply { mkdirs() }
        val dst = File(fallbackDir, targetDisplayName)
        stagedFile.copyTo(dst, overwrite = true)
        stagedFile.delete()
        return dst.absolutePath
    }

    private fun findMediaStoreDownload(relativePath: String, displayName: String): android.net.Uri? {
        val resolver = context.contentResolver
        val normalizedRel = if (relativePath.endsWith("/")) relativePath else "$relativePath/"
        val projection = arrayOf(MediaStore.Downloads._ID)
        val selection = "${MediaStore.Downloads.DISPLAY_NAME} = ? AND (${MediaStore.Downloads.RELATIVE_PATH} = ? OR ${MediaStore.Downloads.RELATIVE_PATH} = ?)"
        val args = arrayOf(displayName, relativePath, normalizedRel)
        resolver.query(MediaStore.Downloads.EXTERNAL_CONTENT_URI, projection, selection, args, null)?.use { c ->
            if (c.moveToFirst()) {
                val id = c.getLong(0)
                return android.content.ContentUris.withAppendedId(MediaStore.Downloads.EXTERNAL_CONTENT_URI, id)
            }
        }
        return null
    }

    private fun uniqueName(name: String, tag: String): String {
        val dot = name.lastIndexOf('.')
        return if (dot > 0) "${name.substring(0, dot)} ($tag)${name.substring(dot)}" else "$name ($tag)"
    }

    private fun streamSha256(inp: InputStream): String {
        val md = MessageDigest.getInstance("SHA-256")
        val buf = ByteArray(128 * 1024)
        while (true) {
            val n = inp.read(buf)
            if (n <= 0) break
            md.update(buf, 0, n)
        }
        return md.digest().joinToString("") { "%02x".format(it) }
    }

    private fun buildInitResponse(tr: TransferRecord): JSONObject {
        val arr = JSONArray()
        tr.items.forEach { it ->
            val missing = JSONArray().apply { it.missingChunks().forEach { idx -> put(idx) } }
            arr.put(JSONObject().apply {
                put("itemIndex", it.itemIndex)
                put("status", it.status)
                put("missingChunks", missing)
                put("receivedCount", it.receivedChunks.size)
                put("totalChunks", it.totalChunks)
            })
        }
        return JSONObject().apply {
            put("transferId", tr.id)
            put("status", tr.status)
            put("items", arr)
        }
    }

    private fun fileSha256(file: File): String {
        val md = MessageDigest.getInstance("SHA-256")
        file.inputStream().use { inp ->
            val buf = ByteArray(256 * 1024)
            while (true) {
                val n = inp.read(buf)
                if (n <= 0) break
                md.update(buf, 0, n)
            }
        }
        return md.digest().joinToString("") { "%02x".format(it) }
    }

    private fun writeJson(out: OutputStream, status: Int, obj: JSONObject) {
        val bytes = obj.toString().toByteArray(Charsets.UTF_8)
        val reason = when (status) {
            200 -> "OK"
            202 -> "Accepted"
            400 -> "Bad Request"
            401 -> "Unauthorized"
            403 -> "Forbidden"
            404 -> "Not Found"
            409 -> "Conflict"
            422 -> "Unprocessable Entity"
            429 -> "Too Many Requests"
            else -> "Error"
        }
        val header = "HTTP/1.1 $status $reason\r\nContent-Type: application/json\r\nContent-Length: ${bytes.size}\r\nConnection: keep-alive\r\n\r\n"
        out.write(header.toByteArray(Charsets.US_ASCII))
        out.write(bytes)
        out.flush()
    }
}
