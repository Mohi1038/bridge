package dev.bridge.app.server

import android.content.ContentResolver
import android.content.Context
import android.net.Uri
import android.provider.OpenableColumns
import dev.bridge.app.crypto.BridgeIdentity
import dev.bridge.app.data.BridgeRepository
import org.json.JSONObject
import java.io.BufferedInputStream
import java.io.ByteArrayOutputStream
import java.io.OutputStream
import java.net.Inet4Address
import java.net.NetworkInterface
import java.net.ServerSocket
import java.net.Socket
import java.net.URLDecoder
import java.net.URLEncoder
import java.security.MessageDigest
import java.security.SecureRandom
import java.util.Base64
import java.util.UUID
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.Executors
import javax.crypto.Mac
import javax.crypto.spec.SecretKeySpec

data class MobileShareLink(
    val id: String,
    val token: String,
    val mode: String, // "download" | "receive"
    val title: String,
    val url: String,
    val hasPin: Boolean,
    val fileName: String = "",
    val sizeBytes: Long = 0L,
    val maxUses: Int = 0,
    val usedCount: Int = 0,
    val expiresAt: Long,
    val revoked: Boolean = false,
)

/**
 * On-demand temporary LAN HTTP web-share & Browser Drop server for Android.
 * Dormant (no open socket) whenever zero active links exist.
 */
class WebShareServer(
    private val context: Context,
    private val repo: BridgeRepository,
) {
    private data class InternalLink(
        val id: String,
        val token: String,
        val mode: String,
        val title: String,
        val sourceUri: Uri?,
        val fileName: String,
        val sizeBytes: Long,
        val textContent: String,
        val pinHash: String,
        val maxUses: Int,
        @Volatile var usedCount: Int = 0,
        val expiresAt: Long,
        @Volatile var revoked: Boolean = false,
        var url: String = "",
    ) {
        fun isActive(now: Long = System.currentTimeMillis()): Boolean =
            !revoked && now < expiresAt && (maxUses <= 0 || usedCount < maxUses)

        fun toPublic(): MobileShareLink = MobileShareLink(
            id = id,
            token = token,
            mode = mode,
            title = title,
            url = url,
            hasPin = pinHash.isNotEmpty(),
            fileName = fileName,
            sizeBytes = sizeBytes,
            maxUses = maxUses,
            usedCount = usedCount,
            expiresAt = expiresAt,
            revoked = revoked,
        )
    }

    private val executor = Executors.newFixedThreadPool(8)
    private val links = ConcurrentHashMap<String, InternalLink>()
    private val pinAttempts = ConcurrentHashMap<String, MutableList<Long>>()
    private val cookieSecret = ByteArray(32).also { SecureRandom().nextBytes(it) }
    private val lock = Any()
    private var serverSocket: ServerSocket? = null
    private var boundPort: Int = 0

    fun createLink(
        mode: String,
        uri: Uri?,
        textContent: String,
        pin: String,
        ttlMinutes: Int = 30,
        maxUses: Int = 0,
    ): MobileShareLink {
        val cleanMode = if (mode == "receive") "receive" else "download"
        var fileName = ""
        var sizeBytes = 0L
        if (cleanMode == "download") {
            if (uri != null) {
                val (n, s) = queryDisplayMeta(context.contentResolver, uri)
                fileName = n
                sizeBytes = s
            }
            require(uri != null || textContent.isNotBlank()) { "Pick a file or enter text to share." }
        }
        val tokenBytes = ByteArray(24).also { SecureRandom().nextBytes(it) }
        val token = Base64.getUrlEncoder().withoutPadding().encodeToString(tokenBytes)
        val cleanPin = pin.trim()
        val pinHash = if (cleanPin.isEmpty()) "" else BridgeIdentity.sha256Hex("bridge-pin|$token|$cleanPin".toByteArray())
        val deviceName = repo.getSettings().deviceName
        val title = when {
            cleanMode == "receive" -> "Drop to $deviceName"
            fileName.isNotBlank() -> fileName
            else -> "Shared note"
        }
        val link = InternalLink(
            id = UUID.randomUUID().toString(),
            token = token,
            mode = cleanMode,
            title = title,
            sourceUri = uri,
            fileName = fileName,
            sizeBytes = sizeBytes,
            textContent = textContent.trim(),
            pinHash = pinHash,
            maxUses = maxUses.coerceAtLeast(0),
            expiresAt = System.currentTimeMillis() + ttlMinutes.coerceIn(1, 1440) * 60_000L,
        )

        val port = synchronized(lock) { ensureServerLocked() }
        val host = firstLanIpv4()
        link.url = "http://$host:$port/s/$token"
        links[token] = link
        repo.recordAuditLog("webshare_created", "local", "Created $cleanMode QR link \"$title\"", "info")
        return link.toPublic()
    }

    fun listActiveLinks(): List<MobileShareLink> {
        val now = System.currentTimeMillis()
        val active = links.values.filter { it.isActive(now) }.map { it.toPublic() }
        if (active.isEmpty()) stopIfIdle()
        return active
    }

    fun revokeLink(token: String) {
        links[token]?.let {
            it.revoked = true
            repo.recordAuditLog("webshare_revoked", "local", "Revoked QR link \"${it.title}\"", "info")
        }
        stopIfIdle()
    }

    fun stopAll() {
        synchronized(lock) {
            runCatching { serverSocket?.close() }
            serverSocket = null
            boundPort = 0
        }
    }

    private fun stopIfIdle() {
        val now = System.currentTimeMillis()
        synchronized(lock) {
            if (links.values.none { it.isActive(now) }) {
                runCatching { serverSocket?.close() }
                serverSocket = null
                boundPort = 0
            }
        }
    }

    private fun ensureServerLocked(): Int {
        val existing = serverSocket
        if (existing != null && !existing.isClosed && boundPort > 0) return boundPort
        val ss = ServerSocket(0)
        serverSocket = ss
        boundPort = ss.localPort
        executor.execute {
            while (!ss.isClosed) {
                val sock = runCatching { ss.accept() }.getOrNull() ?: break
                executor.execute { handleClient(sock) }
            }
        }
        return boundPort
    }

    private fun handleClient(sock: Socket) {
        sock.use { s ->
            s.soTimeout = 20_000
            val inp = BufferedInputStream(s.getInputStream(), 32 * 1024)
            val out = s.getOutputStream()
            val headerBytes = ByteArrayOutputStream()
            var prev = -1
            var crlf = 0
            while (true) {
                val b = inp.read()
                if (b == -1) return
                headerBytes.write(b)
                if (headerBytes.size() > 32768) return
                if (prev == '\r'.code && b == '\n'.code) {
                    crlf++
                    if (crlf == 2) break
                } else if (b != '\r'.code) {
                    crlf = 0
                }
                prev = b
            }
            val lines = headerBytes.toString(Charsets.UTF_8.name()).split("\r\n").filter { it.isNotEmpty() }
            if (lines.isEmpty()) return
            val reqLine = lines[0].split(" ")
            if (reqLine.size < 2) return
            val method = reqLine[0].uppercase()
            val fullTarget = reqLine[1]
            val path = fullTarget.substringBefore('?')
            val query = fullTarget.substringAfter('?', "")
            val headers = mutableMapOf<String, String>()
            for (i in 1 until lines.size) {
                val idx = lines[i].indexOf(':')
                if (idx > 0) headers[lines[i].substring(0, idx).trim().lowercase()] = lines[i].substring(idx + 1).trim()
            }
            val contentLen = headers["content-length"]?.toIntOrNull()?.coerceIn(0, 512 * 1024) ?: 0
            val body = ByteArray(contentLen)
            var off = 0
            while (off < contentLen) {
                val n = inp.read(body, off, contentLen - off)
                if (n <= 0) break
                off += n
            }

            val segs = path.trim('/').split('/')
            if (segs.size < 2 || segs[0] != "s") {
                writeText(out, 404, "text/plain", "Not found")
                return
            }
            val remoteIp = s.inetAddress?.hostAddress ?: "unknown"
            val token = segs[1]
            val link = links[token]
            if (link == null || !link.isActive()) {
                writeHtml(out, 410, renderHtml("Link expired", "<p style='color:#999'>This temporary Bridge link is no longer active.</p>"))
                stopIfIdle()
                return
            }

            if (method == "POST" && segs.size == 3 && segs[2] == "auth") {
                if (!allowPinAttempt(remoteIp)) {
                    writeText(out, 429, "text/plain", "Too many PIN attempts; wait 60 seconds")
                    return
                }
                val formBody = body.toString(Charsets.UTF_8)
                val pin = parseQueryParam(formBody, "pin").trim()
                val pinMatches = link.pinHash.isEmpty() || MessageDigest.isEqual(
                    BridgeIdentity.sha256Hex("bridge-pin|$token|$pin".toByteArray()).toByteArray(),
                    link.pinHash.toByteArray(),
                )
                if (!pinMatches) {
                    writeRedirect(out, "/s/${URLEncoder.encode(token, "UTF-8")}?err=1")
                    return
                }
                val expSec = link.expiresAt / 1000L
                val sig = signSession(token, expSec)
                val cookieVal = "bridge_share_auth=$expSec.$sig; Path=/s/$token; HttpOnly; SameSite=Strict"
                writeRedirect(out, "/s/${URLEncoder.encode(token, "UTF-8")}", cookieVal)
                return
            }

            val authed = isPinAuthorized(headers["cookie"].orEmpty(), link)
            if (!authed) {
                val errBanner = if (parseQueryParam(query, "err") == "1") {
                    "<p style='color:#D65A5A;font-size:12px;margin:0 0 8px'>Incorrect PIN. Please try again.</p>"
                } else ""
                val form = """
                    <p style='color:#999;font-size:13px'>Enter PIN to access "${escapeHtml(link.title)}".</p>
                    $errBanner
                    <form method='post' action='/s/${escapeHtml(token)}/auth'>
                      <input name='pin' type='password' placeholder='Access PIN' required autofocus
                        style='width:100%;padding:10px;background:#090909;color:#F5F5F5;border:1px solid #292929;border-radius:6px;margin-bottom:10px'/>
                      <button type='submit' style='width:100%;padding:10px;background:#F5F5F5;color:#090909;border:0;border-radius:6px;font-weight:600'>Unlock</button>
                    </form>
                """.trimIndent()
                writeHtml(out, 200, renderHtml("PIN Required", form))
                return
            }

            if (method == "GET" && segs.size == 2) {
                val devName = escapeHtml(repo.getSettings().deviceName)
                if (link.mode == "download") {
                    val sb = StringBuilder()
                    sb.append("<p style='color:#999;font-size:13px'>Shared from $devName over local Wi-Fi.</p>")
                    if (link.textContent.isNotEmpty()) {
                        sb.append("<pre style='background:#090909;border:1px solid #292929;border-radius:6px;padding:12px;white-space:pre-wrap;word-break:break-word;font-size:12px'>${escapeHtml(link.textContent)}</pre>")
                    }
                    if (link.sourceUri != null) {
                        sb.append("<a href='/s/${escapeHtml(token)}/file' style='display:block;text-align:center;padding:10px;background:#F5F5F5;color:#090909;border-radius:6px;text-decoration:none;font-weight:600;font-size:13px;margin-top:12px'>Download ${escapeHtml(link.fileName)}</a>")
                    }
                    writeHtml(out, 200, renderHtml(escapeHtml(link.title), sb.toString()))
                } else {
                    val dropHtml = """
                        <p style='color:#999;font-size:13px'>Send a note or link directly to $devName's Bridge Inbox.</p>
                        <form method='post' action='/s/${escapeHtml(token)}/note'>
                          <textarea name='text' rows='4' required placeholder='Paste link or note...'
                            style='width:100%;padding:10px;background:#090909;color:#F5F5F5;border:1px solid #292929;border-radius:6px;margin-bottom:10px'></textarea>
                          <button type='submit' style='width:100%;padding:10px;background:#F5F5F5;color:#090909;border:0;border-radius:6px;font-weight:600'>Send to Inbox</button>
                        </form>
                    """.trimIndent()
                    writeHtml(out, 200, renderHtml(escapeHtml(link.title), dropHtml))
                }
                return
            }

            if (method == "GET" && segs.size == 3 && segs[2] == "file" && link.mode == "download" && link.sourceUri != null) {
                synchronized(lock) {
                    if (!link.isActive()) {
                        writeText(out, 410, "text/plain", "Download limit reached")
                        return
                    }
                    link.usedCount++
                }
                val stream = context.contentResolver.openInputStream(link.sourceUri)
                if (stream == null) {
                    writeText(out, 404, "text/plain", "File unavailable")
                    return
                }
                stream.use { inpStream ->
                    val encName = URLEncoder.encode(link.fileName, "UTF-8").replace("+", "%20")
                    val hdr = buildString {
                        append("HTTP/1.1 200 OK\r\n")
                        append("Content-Type: application/octet-stream\r\n")
                        if (link.sizeBytes > 0) append("Content-Length: ${link.sizeBytes}\r\n")
                        append("Content-Disposition: attachment; filename*=UTF-8''$encName\r\n")
                        append("Content-Security-Policy: default-src 'none'; sandbox\r\n")
                        append("X-Content-Type-Options: nosniff\r\n")
                        append("X-Frame-Options: DENY\r\n")
                        append("Referrer-Policy: no-referrer\r\n")
                        append("Connection: close\r\n\r\n")
                    }
                    out.write(hdr.toByteArray(Charsets.US_ASCII))
                    val buf = ByteArray(128 * 1024)
                    while (true) {
                        val n = inpStream.read(buf)
                        if (n <= 0) break
                        out.write(buf, 0, n)
                    }
                    out.flush()
                }
                stopIfIdle()
                return
            }

            if (method == "POST" && segs.size == 3 && segs[2] == "note" && link.mode == "receive") {
                val formBody = body.toString(Charsets.UTF_8)
                val note = parseQueryParam(formBody, "text").trim()
                if (note.isNotEmpty()) {
                    val allowed = synchronized(lock) {
                        if (!link.isActive()) false else {
                            link.usedCount++
                            true
                        }
                    }
                    if (!allowed) {
                        writeText(out, 410, "text/plain", "Upload limit reached")
                        return
                    }
                    val title = note.lineSequence().firstOrNull { it.isNotBlank() }?.take(60) ?: "Browser Drop"
                    repo.createLocalInboxNote(title, note, listOf("browser-drop"), "Browser Drop")
                    writeHtml(out, 200, renderHtml("Delivered", "<p style='color:#2E9E6B;font-size:13px'>Saved to Bridge Inbox.</p>"))
                } else {
                    writeHtml(out, 400, renderHtml("Empty Note", "<p style='color:#D65A5A'>Note cannot be empty.</p>"))
                }
                stopIfIdle()
                return
            }

            writeText(out, 404, "text/plain", "Not found")
        }
    }

    private fun renderHtml(heading: String, innerHtml: String): String = """
        <!doctype html><html lang='en'><head><meta charset='utf-8'>
        <meta name='viewport' content='width=device-width,initial-scale=1'>
        <title>bridge · $heading</title></head>
        <body style='margin:0;min-height:100vh;background:#090909;color:#F5F5F5;font-family:-apple-system,BlinkMacSystemFont,sans-serif;display:flex;align-items:center;justify-content:center;padding:20px'>
          <main style='width:100%;max-width:460px;background:#151515;border:1px solid #292929;border-radius:8px;padding:20px'>
            <div style='font-size:15px;font-weight:600;border-bottom:1px solid #292929;padding-bottom:10px;margin-bottom:14px'>bridge</div>
            <h1 style='font-size:17px;margin:0 0 8px'>$heading</h1>
            $innerHtml
          </main>
        </body></html>
    """.trimIndent()

    private fun allowPinAttempt(remoteIp: String): Boolean {
        val now = System.currentTimeMillis()
        val cutoff = now - 60_000L
        val bucket = pinAttempts.computeIfAbsent(remoteIp) { mutableListOf() }
        synchronized(bucket) {
            bucket.removeAll { it <= cutoff }
            if (bucket.size >= 5) return false
            bucket.add(now)
            return true
        }
    }

    private fun signSession(token: String, expSec: Long): String {
        val mac = Mac.getInstance("HmacSHA256")
        mac.init(SecretKeySpec(cookieSecret, "HmacSHA256"))
        return mac.doFinal("bridge-webshare-v1|$token|$expSec".toByteArray(Charsets.UTF_8))
            .joinToString("") { "%02x".format(it) }
    }

    private fun isPinAuthorized(cookieHeader: String, link: InternalLink): Boolean {
        if (link.pinHash.isEmpty()) return true
        val cookieVal = cookieHeader.split(';')
            .map { it.trim() }
            .firstOrNull { it.startsWith("bridge_share_auth=") }
            ?.removePrefix("bridge_share_auth=")
            ?: return false
        val parts = cookieVal.split('.', limit = 2)
        if (parts.size != 2) return false
        val expSec = parts[0].toLongOrNull() ?: return false
        if (System.currentTimeMillis() / 1000L > expSec) return false
        val expected = signSession(link.token, expSec)
        return MessageDigest.isEqual(parts[1].toByteArray(Charsets.UTF_8), expected.toByteArray(Charsets.UTF_8))
    }

    private fun writeRedirect(out: OutputStream, location: String, setCookie: String? = null) {
        val hdr = buildString {
            append("HTTP/1.1 303 See Other\r\n")
            append("Location: $location\r\n")
            if (setCookie != null) append("Set-Cookie: $setCookie\r\n")
            append("X-Content-Type-Options: nosniff\r\n")
            append("X-Frame-Options: DENY\r\n")
            append("Referrer-Policy: no-referrer\r\n")
            append("Content-Length: 0\r\n")
            append("Connection: close\r\n\r\n")
        }
        out.write(hdr.toByteArray(Charsets.US_ASCII))
        out.flush()
    }

    private fun writeHtml(out: OutputStream, status: Int, html: String) =
        writeText(out, status, "text/html; charset=utf-8", html)

    private fun writeText(out: OutputStream, status: Int, contentType: String, body: String) {
        val bytes = body.toByteArray(Charsets.UTF_8)
        val reason = when (status) {
            200 -> "OK"
            400 -> "Bad Request"
            410 -> "Gone"
            429 -> "Too Many Requests"
            else -> "Not Found"
        }
        val csp = if (contentType.startsWith("text/html")) {
            "Content-Security-Policy: default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'\r\n"
        } else {
            "Content-Security-Policy: default-src 'none'\r\n"
        }
        val hdr = "HTTP/1.1 $status $reason\r\nContent-Type: $contentType\r\nContent-Length: ${bytes.size}\r\n${csp}X-Content-Type-Options: nosniff\r\nX-Frame-Options: DENY\r\nReferrer-Policy: no-referrer\r\nConnection: close\r\n\r\n"
        out.write(hdr.toByteArray(Charsets.US_ASCII))
        out.write(bytes)
        out.flush()
    }

    private fun parseQueryParam(encoded: String, key: String): String {
        if (encoded.isBlank()) return ""
        for (pair in encoded.split('&')) {
            val idx = pair.indexOf('=')
            val k = if (idx >= 0) pair.substring(0, idx) else pair
            if (URLDecoder.decode(k, "UTF-8") == key) {
                return if (idx >= 0) URLDecoder.decode(pair.substring(idx + 1), "UTF-8") else ""
            }
        }
        return ""
    }

    private fun escapeHtml(s: String): String =
        s.replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;").replace("\"", "&quot;").replace("'", "&#39;")

    private fun queryDisplayMeta(resolver: ContentResolver, uri: Uri): Pair<String, Long> {
        var name = uri.lastPathSegment ?: "shared-file"
        var size = 0L
        resolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE), null, null, null)?.use { c ->
            if (c.moveToFirst()) {
                name = c.getString(0) ?: name
                size = c.getLong(1)
            }
        }
        return name to size
    }

    private fun firstLanIpv4(): String {
        runCatching {
            val ifaces = NetworkInterface.getNetworkInterfaces()
            while (ifaces.hasMoreElements()) {
                val iface = ifaces.nextElement()
                if (!iface.isUp || iface.isLoopback) continue
                val addrs = iface.inetAddresses
                while (addrs.hasMoreElements()) {
                    val addr = addrs.nextElement()
                    if (addr is Inet4Address && !addr.isLoopbackAddress) {
                        return addr.hostAddress ?: "127.0.0.1"
                    }
                }
            }
        }
        return "127.0.0.1"
    }
}
