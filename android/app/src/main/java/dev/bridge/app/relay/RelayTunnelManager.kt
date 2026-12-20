package dev.bridge.app.relay

import android.net.Uri
import android.util.Base64
import dev.bridge.app.crypto.BridgeIdentity
import dev.bridge.app.data.BridgeRepository
import dev.bridge.app.server.BridgeHttpServer
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import org.json.JSONObject
import java.io.ByteArrayOutputStream
import java.net.InetSocketAddress
import java.net.Socket
import java.net.URLEncoder
import javax.net.ssl.SSLParameters
import javax.net.ssl.SSLSocket
import javax.net.ssl.SSLSocketFactory

/**
 * Opt-in zero-knowledge Relay Client for Android.
 * Authenticates via ECDSA P-256 signatures (`bridge-relay-v1`) and bridges opaque end-to-end
 * TLS 1.3 mTLS byte streams between trusted devices across different networks.
 */
class RelayTunnelManager(
    private val identity: BridgeIdentity,
    private val repo: BridgeRepository,
    private val server: BridgeHttpServer,
) {
    private val lock = Any()
    private var workerThread: Thread? = null
    @Volatile private var activeControlSocket: Socket? = null
    @Volatile private var currentEnabled = false
    @Volatile private var currentUrl = ""

    private val _connected = MutableStateFlow(false)
    val connected: StateFlow<Boolean> = _connected.asStateFlow()

    fun configure(enabled: Boolean, rawUrl: String) {
        val cleanUrl = normalizeUrl(rawUrl)
        synchronized(lock) {
            if (currentEnabled == enabled && currentUrl == cleanUrl && (!enabled || workerThread?.isAlive == true)) {
                return
            }
            currentEnabled = false
            runCatching { activeControlSocket?.close() }
            activeControlSocket = null
            workerThread?.interrupt()
            workerThread = null
            _connected.value = false

            currentEnabled = enabled
            currentUrl = cleanUrl
            if (!enabled || cleanUrl.isBlank()) return

            workerThread = Thread({ listenLoop(cleanUrl) }, "bridge-relay-control").apply {
                isDaemon = true
                start()
            }
        }
    }

    fun stop() {
        configure(false, "")
    }

    fun openTunnelSocket(targetDeviceId: String): Socket {
        val baseUrl = currentUrl
        check(currentEnabled && baseUrl.isNotBlank()) { "Remote relay is disabled" }
        val encTarget = URLEncoder.encode(targetDeviceId, "UTF-8")
        return dialAndUpgrade(baseUrl, "/v1/relay/connect?target=$encTarget", "bridge-relay-stream/1", "connect", targetDeviceId)
    }

    private fun listenLoop(baseUrl: String) {
        var backoffMs = 1000L
        while (currentEnabled && currentUrl == baseUrl && !Thread.currentThread().isInterrupted) {
            runCatching {
                val sock = dialAndUpgrade(baseUrl, "/v1/relay/listen", "bridge-relay-control/1", "listen", "")
                activeControlSocket = sock
                _connected.value = true
                backoffMs = 1000L
                sock.use { s ->
                    val inp = s.inputStream
                    val lineBuf = ByteArrayOutputStream()
                    while (currentEnabled) {
                        val b = inp.read()
                        if (b == -1) break
                        if (b == '\n'.code) {
                            val line = lineBuf.toString(Charsets.UTF_8.name()).trim()
                            lineBuf.reset()
                            if (line.isNotEmpty()) handleControlFrame(baseUrl, line)
                        } else {
                            if (lineBuf.size() < 8192) lineBuf.write(b)
                        }
                    }
                }
            }
            _connected.value = false
            activeControlSocket = null
            if (!currentEnabled) break
            try {
                Thread.sleep(backoffMs)
                backoffMs = (backoffMs * 2).coerceAtMost(12_000L)
            } catch (_: InterruptedException) {
                break
            }
        }
    }

    private fun handleControlFrame(baseUrl: String, rawJson: String) {
        val obj = runCatching { JSONObject(rawJson) }.getOrNull() ?: return
        if (obj.optString("type") != "incoming") return
        val sessionId = obj.optString("sessionId")
        val fromPeerId = obj.optString("fromDeviceId")
        if (sessionId.isBlank() || fromPeerId.isBlank()) return

        val trusted = repo.getTrustedDevice(fromPeerId)
        if (trusted == null || trusted.revoked) return

        Thread({
            runCatching {
                val encSid = URLEncoder.encode(sessionId, "UTF-8")
                val streamSock = dialAndUpgrade(baseUrl, "/v1/relay/accept?session=$encSid", "bridge-relay-stream/1", "accept", sessionId)
                server.acceptRelayedSocket(streamSock)
            }
        }, "bridge-relay-accept").start()
    }

    private fun dialAndUpgrade(
        baseUrl: String,
        requestPath: String,
        proto: String,
        action: String,
        targetId: String,
    ): Socket {
        val uri = Uri.parse(baseUrl)
        val useTls = uri.scheme == "https" || uri.scheme == "wss"
        val host = uri.host ?: error("Invalid relay host")
        val port = if (uri.port > 0) uri.port else if (useTls) 443 else 80

        val raw = Socket()
        raw.connect(InetSocketAddress(host, port), 8000)
        val sock: Socket = if (useTls) {
            val ssl = (SSLSocketFactory.getDefault() as SSLSocketFactory).createSocket(raw, host, port, true) as SSLSocket
            ssl.sslParameters = SSLParameters().apply {
                serverNames = listOf(javax.net.ssl.SNIHostName(host))
                endpointIdentificationAlgorithm = "HTTPS"
            }
            ssl.startHandshake()
            ssl
        } else {
            raw
        }

        try {
            val nonce = BridgeIdentity.randomNonceHex(16)
            val tsStr = System.currentTimeMillis().toString()
            val canonical = "bridge-relay-v1|$action|${identity.deviceId}|$targetId|$tsStr|$nonce"
            val sigB64 = Base64.encodeToString(identity.signAsn1(canonical.toByteArray(Charsets.UTF_8)), Base64.NO_WRAP)
            val hostHeader = if ((useTls && port == 443) || (!useTls && port == 80)) host else "$host:$port"

            val reqHeaders = buildString {
                append("GET $requestPath HTTP/1.1\r\n")
                append("Host: $hostHeader\r\n")
                append("Connection: Upgrade\r\n")
                append("Upgrade: $proto\r\n")
                append("X-Bridge-Action: $action\r\n")
                append("X-Bridge-Device-ID: ${identity.deviceId}\r\n")
                append("X-Bridge-Target-ID: $targetId\r\n")
                append("X-Bridge-PubKey: ${identity.publicKeyB64}\r\n")
                append("X-Bridge-Timestamp: $tsStr\r\n")
                append("X-Bridge-Nonce: $nonce\r\n")
                append("X-Bridge-Signature: $sigB64\r\n")
                append("\r\n")
            }
            sock.outputStream.write(reqHeaders.toByteArray(Charsets.UTF_8))
            sock.outputStream.flush()

            // Read HTTP/1.1 101 response byte-by-byte up to \r\n\r\n so ZERO TLS stream bytes are over-buffered!
            val inp = sock.inputStream
            val hdrBuf = ByteArrayOutputStream()
            var state = 0
            while (true) {
                val b = inp.read()
                if (b == -1) error("Relay closed connection during upgrade")
                hdrBuf.write(b)
                if (hdrBuf.size() > 16384) error("Relay response header too large")
                state = when {
                    (state == 0 || state == 2) && b == '\r'.code -> state + 1
                    (state == 1 || state == 3) && b == '\n'.code -> state + 1
                    b == '\r'.code -> 1
                    else -> 0
                }
                if (state == 4) break
            }
            val statusLine = hdrBuf.toString(Charsets.UTF_8.name()).lineSequence().firstOrNull().orEmpty()
            if (!statusLine.contains(" 101 ")) {
                error("Relay rejected upgrade: $statusLine")
            }
            return sock
        } catch (t: Throwable) {
            runCatching { sock.close() }
            throw t
        }
    }

    private fun normalizeUrl(raw: String): String {
        var s = raw.trim().trimEnd('/')
        if (s.isBlank()) return ""
        if (s.startsWith("ws://")) s = "http://" + s.removePrefix("ws://")
        else if (s.startsWith("wss://")) s = "https://" + s.removePrefix("wss://")
        else if (!s.startsWith("http://") && !s.startsWith("https://")) s = "https://$s"
        return s
    }
}
