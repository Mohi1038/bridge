package dev.bridge.app

import dev.bridge.app.server.MultipartStreamParser
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.io.OutputStream

class WebShareMultipartTest {

    @Test
    fun extractsBoundaryQuotedAndUnquoted() {
        assertEquals(
            "----BridgeBound123",
            MultipartStreamParser.extractBoundary("multipart/form-data; boundary=----BridgeBound123"),
        )
        assertEquals(
            "abc-def",
            MultipartStreamParser.extractBoundary("multipart/form-data; charset=utf-8; boundary=\"abc-def\""),
        )
        assertNull(MultipartStreamParser.extractBoundary("application/x-www-form-urlencoded"))
    }

    @Test
    fun sanitizesTraversalAndPathSeparators() {
        assertEquals("photo.png", MultipartStreamParser.sanitizeFileName("../../DCIM/photo.png"))
        assertEquals("report.pdf", MultipartStreamParser.sanitizeFileName("C:\\Users\\test\\report.pdf"))
        assertEquals("upload.bin", MultipartStreamParser.sanitizeFileName("../.."))
    }

    @Test
    fun parsesMultipleBinaryAndTextPartsFaithfully() {
        val boundary = "BridgeTestBoundary"
        val binaryPayload = byteArrayOf(0x00, 0x01, 0x0D, 0x0A, 0x2D, 0x2D, 0x7F, 0xFF.toByte())
        val textFilePayload = "Hello\r\n--BridgeTestBoundary-not-the-end\r\nWorld".toByteArray(Charsets.UTF_8)

        val streamBytes = ByteArrayOutputStream().apply {
            fun w(s: String) = write(s.toByteArray(Charsets.ISO_8859_1))
            w("--$boundary\r\n")
            w("Content-Disposition: form-data; name=\"note\"\r\n\r\n")
            w("ignored form field\r\n")
            w("--$boundary\r\n")
            w("Content-Disposition: form-data; name=\"files\"; filename=\"../evil/sample.bin\"\r\n")
            w("Content-Type: application/octet-stream\r\n\r\n")
            write(binaryPayload)
            w("\r\n--$boundary\r\n")
            w("Content-Disposition: form-data; name=\"files\"; filename=\"note.txt\"\r\n")
            w("Content-Type: text/plain\r\n\r\n")
            write(textFilePayload)
            w("\r\n--$boundary--\r\n")
        }.toByteArray()

        val saved = mutableListOf<Pair<MultipartStreamParser.UploadedPart, ByteArray>>()
        val count = MultipartStreamParser.parse(
            input = ByteArrayInputStream(streamBytes),
            boundary = boundary,
            maxTotalBytes = 1024 * 1024,
        ) { part ->
            val buf = ByteArrayOutputStream()
            object : OutputStream() {
                override fun write(b: Int) = buf.write(b)
                override fun write(b: ByteArray, off: Int, len: Int) = buf.write(b, off, len)
                override fun close() {
                    saved.add(part to buf.toByteArray())
                }
            }
        }

        assertEquals(2, count)
        assertEquals(2, saved.size)
        assertEquals("sample.bin", saved[0].first.fileName)
        assertEquals("application/octet-stream", saved[0].first.contentType)
        assertArrayEquals(binaryPayload, saved[0].second)
        assertEquals("note.txt", saved[1].first.fileName)
        assertEquals("text/plain", saved[1].first.contentType)
        assertArrayEquals(textFilePayload, saved[1].second)
    }
}
