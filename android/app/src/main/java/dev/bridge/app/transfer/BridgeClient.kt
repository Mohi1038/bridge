package dev.bridge.app.transfer

import android.content.ContentResolver
import android.net.Uri
import android.provider.OpenableColumns
import dev.bridge.app.crypto.BridgeIdentity
import dev.bridge.app.data.BridgeRepository
import dev.bridge.app.data.ClipboardItem
import dev.bridge.app.data.QrPairingPayload
import dev.bridge.app.data.TransferItemState
import dev.bridge.app.data.TransferRecord
import dev.bridge.app.data.TrustedDevice
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import org.json.JSONArray
import org.json.JSONObject
import java.net.URLEncoder
import java.security.MessageDigest
import java.util.UUID
import java.util.concurrent.TimeUnit

/**
 * Outbound BRIDGE/1 client for QR pairing, manual IP pairing, chunked file transfers,
 * text/URL sharing, and clipboard pushes over pinned TLS 1.3.
 */
class BridgeClient(
    private val identity: BridgeIdentity,
    private val repo: BridgeRepository,
) {
    companion object {
        const val CHUNK_SIZE = 4 * 1024 * 1024
    }

    private fun tlsClient(expectedDeviceId: String?, expectedCertSha256: String?): OkHttpClient {
        val (sslCtx, tm) = identity.buildPinnedSSLContext(expectedDeviceId, expectedCertSha256)
        return OkHttpClient.Builder()
            .sslSocketFactory(sslCtx.socketFactory, tm)
            .hostnameVerifier { _, _ -> true } // Verified strictly via bridge:// SAN & Cert SHA-256 pin
            .connectTimeout(10, TimeUnit.SECONDS)
            .readTimeout(60, TimeUnit.SECONDS)
            .writeTimeout(60, TimeUnit.SECONDS)
            .build()
    }

    fun buildQrUri(endpoints: List<String>, nonce: String, expiresAtSec: Long): String {
        val cfg = repo.getSettings()
        fun enc(v: String) = URLEncoder.encode(v, "UTF-8")
        return "bridge://pair?v=1&id=${enc(identity.deviceId)}&name=${enc(cfg.deviceName)}&os=android" +
            "&pk=${enc(identity.publicKeyB64)}&cert=${enc(identity.certSha256)}" +
            "&ep=${enc(endpoints.joinToString(","))}" +
            "&nonce=${enc(nonce)}&exp=$expiresAtSec"
    }

    fun parseQrUri(rawUri: String): QrPairingPayload {
        val uri = Uri.parse(rawUri.trim())
        require(uri.scheme == "bridge" && uri.host == "pair") { "Invalid bridge://pair URI" }
        val exp = uri.getQueryParameter("exp")?.toLongOrNull() ?: 0L
        if (exp > 0 && System.currentTimeMillis() / 1000L > exp) {
            error("QR pairing token has expired")
        }
        val eps = uri.getQueryParameter("ep").orEmpty().split(",").map { it.trim() }.filter { it.isNotEmpty() }
        val devId = uri.getQueryParameter("id").orEmpty()
        val cert = uri.getQueryParameter("cert").orEmpty()
        val pk = uri.getQueryParameter("pk").orEmpty()
        require(devId.isNotBlank() && cert.isNotBlank() && pk.isNotBlank() && eps.isNotEmpty()) {
            "QR URI missing required identity or endpoints"
        }
        return QrPairingPayload(
            deviceId = devId,
            name = uri.getQueryParameter("name") ?: "Desktop",
            os = uri.getQueryParameter("os") ?: "darwin",
            publicKeyB64 = pk,
            certSha256 = cert,
            endpoints = eps,
            nonce = uri.getQueryParameter("nonce").orEmpty(),
            expiresAt = exp,
        )
    }

    fun pairByQrUri(rawUri: String): Pair<TrustedDevice, String> {
        val qr = parseQrUri(rawUri)
        var lastErr: Throwable? = null
        for (ep in qr.endpoints) {
            val res = runCatching {
                pairWithEndpoint(ep, qr.deviceId, qr.certSha256, qr.nonce, "")
            }
            if (res.isSuccess) return res.getOrThrow()
            lastErr = res.exceptionOrNull()
        }
        throw IllegalStateException("Could not reach MacBook endpoints (${qr.endpoints.joinToString()}): ${lastErr?.message}")
    }

    fun pairManual(hostPort: String, pin: String = ""): Pair<TrustedDevice, String> =
        pairWithEndpoint(hostPort.trim(), null, null, "", pin.trim())

    private fun pairWithEndpoint(
        hostPort: String,
        expectedDeviceId: String?,
        expectedCertSha256: String?,
        qrToken: String,
        pin: String,
    ): Pair<TrustedDevice, String> {
        val cfg = repo.getSettings()
        val nonce = BridgeIdentity.randomNonceHex(16)
        val client = tlsClient(expectedDeviceId, expectedCertSha256)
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

        val respJson = client.newCall(req).execute().use { resp ->
            val raw = resp.body?.string().orEmpty()
            if (!resp.isSuccessful) error("Pairing rejected (${resp.code}): $raw")
            JSONObject(raw)
        }

        val peerId = respJson.getString("deviceId")
        val peerNonce = respJson.getString("nonce")
        val sas = BridgeIdentity.deriveSAS(identity.deviceId, peerId, nonce, peerNonce)
        val parts = hostPort.split(":")
        val dev = TrustedDevice(
            deviceId = peerId,
            name = respJson.optString("name", "Desktop"),
            os = respJson.optString("os", "darwin"),
            publicKeyB64 = respJson.getString("publicKeyB64"),
            certSha256 = respJson.getString("certSha256"),
            lastIp = parts.firstOrNull().orEmpty(),
            port = parts.getOrNull(1)?.toIntOrNull() ?: 53317,
            lastSeenAt = System.currentTimeMillis(),
        )
        repo.upsertTrustedDevice(dev)
        return dev to sas
    }

    fun sendFiles(resolver: ContentResolver, uris: List<Uri>, peer: TrustedDevice) {
        val transferId = UUID.randomUUID().toString()
        val specs = uris.mapIndexed { idx, uri ->
            val name = resolveFileName(resolver, uri)
            val (size, sha) = computeSizeAndSha256(resolver, uri)
            val totalChunks = if (size == 0L) 1 else ((size + CHUNK_SIZE - 1) / CHUNK_SIZE).toInt()
            Triple(uri, TransferItemState(idx, name, size, sha, CHUNK_SIZE.toLong(), totalChunks), sha)
        }
        val totalBytes = specs.sumOf { it.second.sizeBytes }
        val tr = TransferRecord(
            id = transferId,
            direction = "send",
            kind = "file",
            peerDeviceId = peer.deviceId,
            peerName = peer.name,
            peerAddr = "${peer.lastIp}:${peer.port}",
            status = "in_progress",
            totalBytes = totalBytes,
            totalFiles = specs.size,
            items = specs.map { it.second },
        )
        repo.upsertTransfer(tr)

        val client = tlsClient(peer.deviceId, peer.certSha256)
        val baseUrl = "https://${peer.lastIp}:${peer.port}"

        try {
            val itemsJson = JSONArray()
            specs.forEach { (_, item, _) ->
                itemsJson.put(JSONObject().apply {
                    put("itemIndex", item.itemIndex)
                    put("relPath", item.relPath)
                    put("sizeBytes", item.sizeBytes)
                    put("sha256Expected", item.sha256Expected)
                    put("chunkSize", item.chunkSize)
                    put("totalChunks", item.totalChunks)
                })
            }
            val initBody = JSONObject().apply {
                put("transferId", transferId)
                put("senderDeviceId", identity.deviceId)
                put("senderName", repo.getSettings().deviceName)
                put("kind", "file")
                put("items", itemsJson)
            }
            val initReq = Request.Builder()
                .url("$baseUrl/v1/transfers/init")
                .post(initBody.toString().toRequestBody("application/json".toMediaType()))
                .build()
            val initResp = client.newCall(initReq).execute().use { r ->
                if (!r.isSuccessful) error("Init failed (${r.code}): ${r.body?.string()}")
                JSONObject(r.body?.string().orEmpty())
            }

            if (initResp.optString("status") == "pending_approval") {
                repo.upsertTransfer(tr.copy(status = "pending_approval"))
                waitForApproval(client, baseUrl, transferId)
            }

            var sentTotal = 0L
            val started = System.currentTimeMillis()
            for ((uri, item, _) in specs) {
                resolver.openInputStream(uri)?.use { inp ->
                    val buf = ByteArray(CHUNK_SIZE)
                    var chunkIdx = 0
                    while (true) {
                        val read = readFully(inp, buf)
                        if (read <= 0 && chunkIdx > 0) break
                        val slice = if (read <= 0) ByteArray(0) else buf.copyOf(read)
                        val chunkHash = BridgeIdentity.sha256Hex(slice)
                        val putReq = Request.Builder()
                            .url("$baseUrl/v1/transfers/$transferId/chunks/${item.itemIndex}/$chunkIdx")
                            .header("X-Chunk-SHA256", chunkHash)
                            .put(slice.toRequestBody("application/octet-stream".toMediaType()))
                            .build()
                        client.newCall(putReq).execute().use { r ->
                            if (!r.isSuccessful) error("Chunk $chunkIdx failed (${r.code})")
                        }
                        sentTotal += slice.size
                        val elapsedSec = ((System.currentTimeMillis() - started).coerceAtLeast(100L)) / 1000.0
                        repo.upsertTransfer(
                            tr.copy(
                                status = "in_progress",
                                transferredBytes = sentTotal.coerceAtMost(totalBytes),
                                speedBytesPerSec = (sentTotal / elapsedSec).toLong(),
                            )
                        )
                        chunkIdx++
                        if (read < CHUNK_SIZE) break
                    }
                } ?: error("Could not read ${item.relPath}")
            }

            val commitReq = Request.Builder()
                .url("$baseUrl/v1/transfers/$transferId/commit")
                .post(ByteArray(0).toRequestBody(null))
                .build()
            client.newCall(commitReq).execute().use { r ->
                if (!r.isSuccessful) error("Commit failed (${r.code}): ${r.body?.string()}")
            }
            repo.upsertTransfer(tr.copy(status = "completed", transferredBytes = totalBytes))
        } catch (t: Throwable) {
            repo.upsertTransfer(tr.copy(status = "failed", errorMsg = t.message ?: "Transfer failed"))
            throw t
        }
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

        val client = tlsClient(peer.deviceId, peer.certSha256)
        val baseUrl = "https://${peer.lastIp}:${peer.port}"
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
        if (blocked != null) error(blocked)
        val client = tlsClient(peer.deviceId, peer.certSha256)
        val payload = JSONObject().apply {
            put("senderDeviceId", identity.deviceId)
            put("senderName", repo.getSettings().deviceName)
            put("content", text)
            put("contentType", repo.classifyClipboardType(text))
            put("sentAt", System.currentTimeMillis())
        }
        val req = Request.Builder()
            .url("https://${peer.lastIp}:${peer.port}/v1/clipboard")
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

    private fun waitForApproval(client: OkHttpClient, baseUrl: String, transferId: String) {
        val deadline = System.currentTimeMillis() + 300_000L
        while (System.currentTimeMillis() < deadline) {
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

    private fun resolveFileName(resolver: ContentResolver, uri: Uri): String {
        resolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use { c ->
            if (c.moveToFirst()) return c.getString(0)
        }
        return uri.lastPathSegment ?: "bridge-file.bin"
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

    private fun readFully(inp: java.io.InputStream, buf: ByteArray): Int {
        var off = 0
        while (off < buf.size) {
            val n = inp.read(buf, off, buf.size - off)
            if (n < 0) break
            off += n
        }
        return off
    }
}
