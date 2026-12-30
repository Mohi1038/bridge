package dev.bridge.app.server

import java.io.ByteArrayOutputStream
import java.io.InputStream
import java.io.OutputStream

/**
 * Streaming RFC 2046 multipart/form-data parser that handles large binary uploads
 * without buffering entire files into memory.
 */
object MultipartStreamParser {

    data class UploadedPart(
        val fieldName: String,
        val fileName: String,
        val contentType: String,
    )

    fun extractBoundary(contentTypeHeader: String): String? {
        if (!contentTypeHeader.lowercase().contains("multipart/form-data")) return null
        val params = contentTypeHeader.split(';').map { it.trim() }
        val boundaryParam = params.firstOrNull { it.lowercase().startsWith("boundary=") } ?: return null
        val raw = boundaryParam.substringAfter('=').trim().trim('"')
        return raw.takeIf { it.isNotEmpty() && it.length <= 200 }
    }

    fun sanitizeFileName(raw: String): String {
        val leaf = raw.replace('\\', '/').substringAfterLast('/').trim()
        val cleaned = leaf
            .replace(Regex("[\\r\\n\\t\\u0000]"), "")
            .replace("..", "")
            .trim('.', ' ')
        if (cleaned.isEmpty()) return "upload.bin"
        return cleaned.take(180)
    }

    /**
     * Parses a multipart stream from [input], calling [onFilePart] for every file part.
     * The callback receives the part metadata and returns an [OutputStream] to write raw
     * bytes into (which this parser closes cleanly via `use`). Return `null` to skip the part.
     */
    fun parse(
        input: InputStream,
        boundary: String,
        maxTotalBytes: Long,
        onFilePart: (UploadedPart) -> OutputStream?,
    ): Int {
        val delimiter = "--$boundary".toByteArray(Charsets.ISO_8859_1)
        val crlfDelimiter = "\r\n--$boundary".toByteArray(Charsets.ISO_8859_1)
        val counted = LimitedInputStream(input, maxTotalBytes)

        // Advance to the opening boundary line.
        val preamble = readLineBytes(counted, 65536) ?: return 0
        if (!startsWith(preamble, delimiter)) {
            var found = false
            while (true) {
                val line = readLineBytes(counted, 65536) ?: break
                if (startsWith(line, delimiter)) {
                    found = true
                    break
                }
            }
            if (!found) return 0
        }

        var partsSaved = 0
        var lastLine = preamble
        while (true) {
            // Check if closing boundary (`--boundary--`) was reached.
            if (isClosingBoundary(lastLine, delimiter)) break

            // Read part headers until blank line.
            val headers = mutableMapOf<String, String>()
            while (true) {
                val hdrLine = readLineBytes(counted, 16384) ?: return partsSaved
                if (hdrLine.isEmpty()) break
                val lineStr = String(hdrLine, Charsets.UTF_8)
                val idx = lineStr.indexOf(':')
                if (idx > 0) {
                    headers[lineStr.substring(0, idx).trim().lowercase()] = lineStr.substring(idx + 1).trim()
                }
            }

            val disp = headers["content-disposition"].orEmpty()
            val fieldName = extractQuotedParam(disp, "name").orEmpty()
            val rawFileName = extractQuotedParam(disp, "filename")
            val contentType = headers["content-type"].orEmpty().ifBlank { "application/octet-stream" }

            val outStream = if (rawFileName != null) {
                onFilePart(
                    UploadedPart(
                        fieldName = fieldName,
                        fileName = sanitizeFileName(rawFileName),
                        contentType = contentType,
                    ),
                )
            } else {
                null
            }

            val closingAfterPart = if (outStream != null) {
                outStream.use { copyUntilBoundary(counted, crlfDelimiter, it) }
            } else {
                copyUntilBoundary(counted, crlfDelimiter, null)
            }
            if (outStream != null && rawFileName != null) {
                partsSaved++
            }
            if (closingAfterPart == null) break
            lastLine = closingAfterPart
        }
        return partsSaved
    }

    private fun isClosingBoundary(line: ByteArray, delimiter: ByteArray): Boolean {
        if (line.size < delimiter.size + 2) return false
        return startsWith(line, delimiter) &&
            line[delimiter.size] == '-'.code.toByte() &&
            line[delimiter.size + 1] == '-'.code.toByte()
    }

    private fun startsWith(data: ByteArray, prefix: ByteArray): Boolean {
        if (data.size < prefix.size) return false
        for (i in prefix.indices) {
            if (data[i] != prefix[i]) return false
        }
        return true
    }

    private fun extractQuotedParam(header: String, key: String): String? {
        val pattern = Regex("""(?i)\b${Regex.escape(key)}=("([^"]*)"|([^;\s]*))""")
        val m = pattern.find(header) ?: return null
        return m.groups[2]?.value ?: m.groups[3]?.value
    }

    /**
     * Reads bytes until `\r\n` (or `\n`), stripping the line ending. Returns null on EOF with 0 bytes read.
     */
    private fun readLineBytes(input: InputStream, maxLen: Int): ByteArray? {
        val out = ByteArrayOutputStream()
        var readAny = false
        while (true) {
            val b = input.read()
            if (b == -1) {
                return if (readAny) out.toByteArray() else null
            }
            readAny = true
            if (b == '\n'.code) {
                val arr = out.toByteArray()
                return if (arr.isNotEmpty() && arr[arr.size - 1] == '\r'.code.toByte()) {
                    arr.copyOf(arr.size - 1)
                } else {
                    arr
                }
            }
            if (out.size() < maxLen) {
                out.write(b)
            }
        }
    }

    /**
     * Streams bytes from [input] into [out] until [crlfBoundary] (`\r\n--boundary`) is matched.
     * Returns the full boundary tail line (starting with `--boundary`) so callers can detect `--`.
     */
    private fun copyUntilBoundary(
        input: InputStream,
        crlfBoundary: ByteArray,
        out: OutputStream?,
    ): ByteArray? {
        val kmp = buildLps(crlfBoundary)
        val pending = ByteArray(crlfBoundary.size)
        var matchLen = 0
        val writeBuf = ByteArray(16 * 1024)
        var writePos = 0

        fun flushBuf() {
            if (writePos > 0) {
                out?.write(writeBuf, 0, writePos)
                writePos = 0
            }
        }

        fun emitByte(b: Byte) {
            if (out == null) return
            writeBuf[writePos++] = b
            if (writePos == writeBuf.size) flushBuf()
        }

        while (true) {
            val next = input.read()
            if (next == -1) {
                for (i in 0 until matchLen) emitByte(pending[i])
                flushBuf()
                return null
            }
            val byteVal = next.toByte()
            while (matchLen > 0 && byteVal != crlfBoundary[matchLen]) {
                val fallback = kmp[matchLen - 1]
                val flushedCount = matchLen - fallback
                for (i in 0 until flushedCount) emitByte(pending[i])
                if (fallback > 0) {
                    System.arraycopy(pending, flushedCount, pending, 0, fallback)
                }
                matchLen = fallback
            }
            if (byteVal == crlfBoundary[matchLen]) {
                pending[matchLen++] = byteVal
                if (matchLen == crlfBoundary.size) {
                    val rest = readLineBytes(input, 1024)
                    val trimmed = rest?.let { String(it, Charsets.ISO_8859_1).trimEnd(' ', '\t') }.orEmpty()
                    if (trimmed.isEmpty() || trimmed == "--") {
                        flushBuf()
                        val delim = crlfBoundary.copyOfRange(2, crlfBoundary.size) // strip leading \r\n
                        return delim + (rest ?: ByteArray(0))
                    }
                    // Not a real boundary (e.g. `-not-the-end` inside file body); emit literal bytes and continue.
                    for (b in crlfBoundary) emitByte(b)
                    if (rest != null) {
                        for (b in rest) emitByte(b)
                        emitByte('\r'.code.toByte())
                        emitByte('\n'.code.toByte())
                    }
                    matchLen = 0
                }
            } else {
                emitByte(byteVal)
            }
        }
    }

    private fun buildLps(pattern: ByteArray): IntArray {
        val lps = IntArray(pattern.size)
        var len = 0
        var i = 1
        while (i < pattern.size) {
            if (pattern[i] == pattern[len]) {
                lps[i++] = ++len
            } else if (len > 0) {
                len = lps[len - 1]
            } else {
                lps[i++] = 0
            }
        }
        return lps
    }

    private class LimitedInputStream(
        private val delegate: InputStream,
        private val maxBytes: Long,
    ) : InputStream() {
        private var consumed = 0L

        override fun read(): Int {
            if (consumed >= maxBytes) throw IllegalStateException("Upload exceeds maximum allowed size")
            val b = delegate.read()
            if (b != -1) consumed++
            return b
        }

        override fun read(b: ByteArray, off: Int, len: Int): Int {
            if (consumed >= maxBytes) throw IllegalStateException("Upload exceeds maximum allowed size")
            val allowed = minOf(len.toLong(), maxBytes - consumed).toInt()
            val n = delegate.read(b, off, allowed)
            if (n > 0) consumed += n
            return n
        }
    }
}
