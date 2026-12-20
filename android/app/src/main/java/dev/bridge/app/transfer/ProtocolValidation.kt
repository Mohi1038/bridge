package dev.bridge.app.transfer

import dev.bridge.app.data.QrPairingPayload
import java.net.URI
import java.net.URLDecoder
import java.nio.charset.StandardCharsets

/**
 * Pure-JVM protocol validation helpers shared across Android runtime and JUnit tests,
 * mirroring the Go core engine's `transfer.ValidateTransferID`, `transfer.SanitizeRelativePath`,
 * and `pairing.ParseQR`.
 */
object ProtocolValidation {
    private val windowsReservedNames = setOf(
        "CON", "PRN", "AUX", "NUL",
        "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
        "LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9",
    )

    fun isValidTransferId(id: String): Boolean {
        if (id.length < 8 || id.length > 64) return false
        for (c in id) {
            val isAlphaNum = (c in 'a'..'z') || (c in 'A'..'Z') || (c in '0'..'9')
            if (!isAlphaNum && c != '-' && c != '_') return false
        }
        return true
    }

    fun sanitizeRelativePath(raw: String): String? {
        if (raw.isEmpty() || raw.contains('\u0000')) return null
        val normalized = raw.replace('\\', '/')
        if (normalized.startsWith('/')) return null
        if (normalized.length >= 2 && normalized[1] == ':') return null

        val clean = mutableListOf<String>()
        for (segment in normalized.split('/')) {
            if (segment.isEmpty() || segment == ".") continue
            if (segment == "..") return null
            if (segment.any { it.code < 32 }) return null
            val dotIdx = segment.lastIndexOf('.')
            val baseName = if (dotIdx > 0) segment.substring(0, dotIdx) else segment
            if (baseName.uppercase() in windowsReservedNames) return null
            clean.add(segment)
        }
        return if (clean.isEmpty()) null else clean.joinToString("/")
    }

    fun parseQrUri(rawUri: String, nowEpochSec: Long = System.currentTimeMillis() / 1000L): QrPairingPayload {
        val uri = try {
            URI(rawUri.trim())
        } catch (e: Exception) {
            throw IllegalArgumentException("Invalid bridge://pair URI", e)
        }
        require(uri.scheme == "bridge" && uri.host == "pair") { "Invalid bridge://pair URI" }
        val params = parseQuery(uri.rawQuery.orEmpty())
        val exp = params["exp"]?.toLongOrNull() ?: 0L
        if (exp > 0L && nowEpochSec > exp) {
            error("QR pairing token has expired")
        }
        val eps = params["ep"].orEmpty().split(",").map { it.trim() }.filter { it.isNotEmpty() }
        val devId = params["id"].orEmpty()
        val cert = params["cert"].orEmpty()
        val pk = params["pk"].orEmpty()
        require(devId.isNotBlank() && cert.isNotBlank() && pk.isNotBlank() && eps.isNotEmpty()) {
            "QR URI missing required identity or endpoints"
        }
        return QrPairingPayload(
            deviceId = devId,
            name = params["name"].takeUnless { it.isNullOrBlank() } ?: "Desktop",
            os = params["os"].takeUnless { it.isNullOrBlank() } ?: "darwin",
            publicKeyB64 = pk,
            certSha256 = cert,
            endpoints = eps,
            nonce = params["nonce"].orEmpty(),
            expiresAt = exp,
        )
    }

    private const val CANONICAL_RELEASES_URL = "https://github.com/Mohi1038/bridge/releases/latest"
    private const val RELEASES_PREFIX = "https://github.com/Mohi1038/bridge/releases"

    fun isNewerVersion(current: String, latest: String): Boolean {
        val cur = parseSemver(current) ?: return false
        val lat = parseSemver(latest) ?: return false
        for (i in 0..2) {
            if (lat[i] != cur[i]) return lat[i] > cur[i]
        }
        return false
    }

    fun safeReleaseUrl(raw: String?): String {
        val trimmed = raw?.trim().orEmpty()
        return if (trimmed.startsWith(RELEASES_PREFIX)) trimmed else CANONICAL_RELEASES_URL
    }

    private fun parseSemver(raw: String): IntArray? {
        var clean = raw.trim().removePrefix("v").removePrefix("V")
        val suffixIdx = clean.indexOfFirst { it == '-' || it == '+' }
        if (suffixIdx >= 0) clean = clean.substring(0, suffixIdx)
        val parts = clean.split('.')
        if (parts.size !in 2..3) return null
        val out = IntArray(3)
        for (i in parts.indices) {
            val num = parts[i].toIntOrNull() ?: return null
            if (num < 0) return null
            out[i] = num
        }
        return out
    }

    private fun parseQuery(rawQuery: String): Map<String, String> {
        if (rawQuery.isBlank()) return emptyMap()
        val out = linkedMapOf<String, String>()
        for (pair in rawQuery.split('&')) {
            if (pair.isEmpty()) continue
            val idx = pair.indexOf('=')
            val keyRaw = if (idx >= 0) pair.substring(0, idx) else pair
            val valRaw = if (idx >= 0) pair.substring(idx + 1) else ""
            val key = URLDecoder.decode(keyRaw, StandardCharsets.UTF_8.name())
            val value = URLDecoder.decode(valRaw, StandardCharsets.UTF_8.name())
            out[key] = value
        }
        return out
    }
}
