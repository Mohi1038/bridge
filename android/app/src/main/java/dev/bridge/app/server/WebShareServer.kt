package dev.bridge.app.server

import android.content.ContentResolver
import android.content.ContentValues
import android.content.Context
import android.net.Uri
import android.os.Environment
import android.provider.MediaStore
import android.provider.OpenableColumns
import dev.bridge.app.crypto.BridgeIdentity
import dev.bridge.app.data.BridgeRepository
import org.json.JSONObject
import java.io.BufferedInputStream
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.FileOutputStream
import java.io.OutputStream
import java.security.DigestOutputStream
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
            val segs = path.trim('/').split('/')
            if (segs.size < 2 || segs[0] != "s") {
                writeText(out, 404, "text/plain", "Not found")
                return
            }
            val remoteIp = s.inetAddress?.hostAddress ?: "unknown"
            val token = segs[1]
            val link = links[token]
            if (link == null || !link.isActive()) {
                writeHtml(out, 410, renderHtml("Link expired", "<p class='sub'>This temporary Bridge link is no longer active.</p>"))
                stopIfIdle()
                return
            }

            val isStreamingUpload = method == "POST" && segs.size == 3 && segs[2] == "upload"
            val body = if (isStreamingUpload) {
                ByteArray(0)
            } else {
                val contentLen = headers["content-length"]?.toIntOrNull()?.coerceIn(0, 512 * 1024) ?: 0
                val buf = ByteArray(contentLen)
                var off = 0
                while (off < contentLen) {
                    val n = inp.read(buf, off, contentLen - off)
                    if (n <= 0) break
                    off += n
                }
                buf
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
                    "<p class='err' role='alert'>Incorrect PIN. Please try again.</p>"
                } else ""
                val form = """
                    <p class='sub'>Enter PIN to access "${escapeHtml(link.title)}".</p>
                    $errBanner
                    <form method='post' action='/s/${escapeHtml(token)}/auth'>
                      <input name='pin' type='password' placeholder='Access PIN' required autofocus class='field'/>
                      <button type='submit' class='btn'>Unlock</button>
                    </form>
                """.trimIndent()
                writeHtml(out, 200, renderHtml("PIN Required", form))
                return
            }

            if (method == "GET" && segs.size == 2) {
                val devName = escapeHtml(repo.getSettings().deviceName)
                if (link.mode == "download") {
                    val sb = StringBuilder()
                    sb.append("<p class='sub'>Shared from $devName over local Wi-Fi.</p>")
                    if (link.textContent.isNotEmpty()) {
                        sb.append("<pre class='note'>${escapeHtml(link.textContent)}</pre>")
                    }
                    if (link.sourceUri != null) {
                        sb.append("<a href='/s/${escapeHtml(token)}/file' class='btn'>Download ${escapeHtml(link.fileName)}</a>")
                    }
                    writeHtml(out, 200, renderHtml(escapeHtml(link.title), sb.toString()))
                } else {
                    val dropHtml = """
                        <p class='sub'>Send files or a note directly to $devName's Bridge Inbox—no app required.</p>
                        <form method='post' action='/s/${escapeHtml(token)}/upload' enctype='multipart/form-data' style='margin-bottom:16px'>
                          <input class='field' type='file' name='files' multiple required/>
                          <button type='submit' class='btn'>Upload Files to $devName</button>
                        </form>
                        <hr style='border:0;border-top:1px solid var(--border);margin:14px 0'/>
                        <form method='post' action='/s/${escapeHtml(token)}/note'>
                          <textarea name='text' rows='3' required placeholder='Or paste a link or note...' class='field'></textarea>
                          <button type='submit' class='btn'>Send Note to Inbox</button>
                        </form>
                    """.trimIndent()
                    writeHtml(out, 200, renderHtml(escapeHtml(link.title), dropHtml))
                }
                return
            }

            if (isStreamingUpload && link.mode == "receive") {
                val boundary = MultipartStreamParser.extractBoundary(headers["content-type"].orEmpty())
                if (boundary == null) {
                    writeHtml(out, 400, renderHtml("Invalid Upload", "<p class='err'>Expected multipart/form-data upload.</p>"))
                    return
                }
                val allowed = synchronized(lock) {
                    if (!link.isActive()) false else {
                        link.usedCount++
                        true
                    }
                }
                if (!allowed) {
                    writeHtml(out, 410, renderHtml("Upload limit reached", "<p class='err'>This temporary upload link is no longer active.</p>"))
                    stopIfIdle()
                    return
                }
                val savedNames = mutableListOf<String>()
                val uploadRes = runCatching {
                    s.soTimeout = 120_000
                    val maxBytes = 512L * 1024L * 1024L
                    MultipartStreamParser.parse(inp, boundary, maxBytes) { part ->
                        val tempFile = File.createTempFile("ws-", ".part", repo.stagingDir)
                        val digest = MessageDigest.getInstance("SHA-256")
                        val fileOut = DigestOutputStream(FileOutputStream(tempFile), digest)
                        object : OutputStream() {
                            private var size = 0L
                            override fun write(b: Int) {
                                fileOut.write(b)
                                size++
                            }
                            override fun write(b: ByteArray, off: Int, len: Int) {
                                fileOut.write(b, off, len)
                                size += len
                            }
                            override fun close() {
                                fileOut.close()
                                if (size > 0L) {
                                    val shaHex = digest.digest().joinToString("") { "%02x".format(it) }
                                    val savedPath = saveUploadedFile(tempFile, part.fileName, part.contentType)
                                    if (savedPath != null) {
                                        repo.createLocalInboxFile(
                                            fileName = part.fileName,
                                            localPath = savedPath,
                                            sha256 = shaHex,
                                            mimeType = part.contentType,
                                            sizeBytes = size,
                                            tags = listOf("browser-drop"),
                                            deviceName = "Browser Drop",
                                        )
                                        savedNames.add(part.fileName)
                                    }
                                }
                                tempFile.delete()
                            }
                        }
                    }
                }
                if (uploadRes.isFailure) {
                    writeHtml(out, 400, renderHtml("Upload Failed", "<p class='err'>${escapeHtml(uploadRes.exceptionOrNull()?.message ?: "Upload interrupted.")}</p>"))
                } else if (savedNames.isEmpty()) {
                    writeHtml(out, 400, renderHtml("No Files Selected", "<p class='err'>Choose at least one non-empty file to upload.</p>"))
                } else {
                    val listItems = savedNames.joinToString("") { "<div class='sub' style='margin:4px 0'>• ${escapeHtml(it)}</div>" }
                    val html = "<p class='ok' style='margin-bottom:10px'>Uploaded ${savedNames.size} file(s) to Bridge Inbox.</p>$listItems<a href='/s/${escapeHtml(token)}' class='btn' style='margin-top:14px'>Send More</a>"
                    writeHtml(out, 200, renderHtml("Upload Complete", html))
                }
                stopIfIdle()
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
                    writeHtml(out, 200, renderHtml("Delivered", "<p class='ok'>Saved to Bridge Inbox.</p>"))
                } else {
                    writeHtml(out, 400, renderHtml("Empty Note", "<p class='err'>Note cannot be empty.</p>"))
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
        <title>bridge · $heading</title>
        <style>
          :root{color-scheme:dark light;--bg:#090909;--surface:#151515;--border:#292929;--border-strong:#3E3E3E;--text:#F5F5F5;--muted:#9A9A9A;--ok:#2E9E6B;--err:#D65A5A;--accent-bg:#F5F5F5;--accent-fg:#090909;--shadow:0 18px 50px rgba(0,0,0,.45)}
          @media (prefers-color-scheme:light){:root{--bg:#F6F7F9;--surface:#FFFFFF;--border:#E4E7EC;--border-strong:#C9CFD8;--text:#111418;--muted:#5C6470;--ok:#1C7D52;--err:#C03939;--accent-bg:#111418;--accent-fg:#FFFFFF;--shadow:0 16px 42px rgba(17,20,24,.08)}}
          *{box-sizing:border-box}
          body{margin:0;min-height:100dvh;background:var(--bg);color:var(--text);font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Inter,Roboto,sans-serif;display:flex;align-items:center;justify-content:center;padding:20px;-webkit-font-smoothing:antialiased}
          main{width:100%;max-width:460px;background:var(--surface);border:1px solid var(--border);border-radius:14px;padding:24px;box-shadow:var(--shadow)}
          .brand{display:flex;align-items:center;gap:8px;border-bottom:1px solid var(--border);padding-bottom:14px;margin-bottom:18px}
          .mark{width:24px;height:24px;border-radius:6px;background:var(--accent-bg);color:var(--accent-fg);display:inline-flex;align-items:center;justify-content:center;flex-shrink:0}
          .brand-name{font-size:16px;font-weight:600;letter-spacing:-.025em}
          h1{font-size:18px;font-weight:600;letter-spacing:-.015em;margin:0 0 8px;word-break:break-word}
          .sub{color:var(--muted);font-size:13px;line-height:1.45;margin:0 0 14px}
          .ok{color:var(--ok);font-size:13px;margin:0}
          .err{color:var(--err);font-size:12px;margin:0 0 10px}
          .field{width:100%;padding:10px 12px;background:var(--bg);color:var(--text);border:1px solid var(--border);border-radius:8px;margin-bottom:10px;font-size:13px;font-family:inherit}
          .field:focus{outline:none;border-color:var(--border-strong)}
          .btn{display:block;width:100%;text-align:center;padding:10px 14px;background:var(--accent-bg);color:var(--accent-fg);border:0;border-radius:8px;text-decoration:none;font-weight:600;font-size:13px;cursor:pointer;margin-top:4px}
          .note{background:var(--bg);border:1px solid var(--border);border-radius:8px;padding:12px;white-space:pre-wrap;word-break:break-word;font-size:12px;font-family:ui-monospace,SFMono-Regular,Menlo,monospace;margin:0 0 12px;max-height:260px;overflow:auto}
          .foot{margin-top:20px;padding-top:14px;border-top:1px solid var(--border);font-size:11px;color:var(--muted);text-align:center}
          .foot a{color:var(--text);text-decoration:none;font-weight:500}
        </style></head>
        <body>
          <main>
            <div class='brand'>
              <span class='mark' aria-hidden='true'><svg width='14' height='14' viewBox='0 0 24 24' fill='none' stroke='currentColor' stroke-width='2.2' stroke-linecap='round' stroke-linejoin='round'><path d='M5 17C7.5 11 11.5 11 14 17'/><path d='M10 7C12.5 13 16.5 13 19 7'/></svg></span>
              <span class='brand-name'>bridge</span>
            </div>
            <h1>$heading</h1>
            $innerHtml
            <div class='foot'>Powered by <a href='https://mohi1038.github.io/bridge/' target='_blank' rel='noopener noreferrer'>Bridge</a> · Local LAN transfer · Zero cloud</div>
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

    private fun saveUploadedFile(tempFile: File, fileName: String, contentType: String): String? {
        val resolver = context.contentResolver
        val values = ContentValues().apply {
            put(MediaStore.Downloads.DISPLAY_NAME, fileName)
            put(MediaStore.Downloads.MIME_TYPE, contentType.ifBlank { "application/octet-stream" })
            put(MediaStore.Downloads.RELATIVE_PATH, "${Environment.DIRECTORY_DOWNLOADS}/Bridge")
            put(MediaStore.Downloads.IS_PENDING, 1)
        }
        val uri = resolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values) ?: return null
        return runCatching {
            resolver.openOutputStream(uri)?.use { outStream ->
                tempFile.inputStream().use { inStream -> inStream.copyTo(outStream, 128 * 1024) }
            } ?: error("Could not open MediaStore stream")
            val done = ContentValues().apply { put(MediaStore.Downloads.IS_PENDING, 0) }
            resolver.update(uri, done, null, null)
            uri.toString()
        }.onFailure {
            resolver.delete(uri, null, null)
        }.getOrNull()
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
