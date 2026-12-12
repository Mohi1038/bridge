package dev.bridge.app.scan

import android.content.Context
import android.net.Uri
import com.google.android.gms.tasks.Tasks
import com.google.mlkit.vision.common.InputImage
import com.google.mlkit.vision.text.TextRecognition
import com.google.mlkit.vision.text.latin.TextRecognizerOptions
import java.io.File
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import java.util.concurrent.TimeUnit

/**
 * Result of processing a finished document scan: a stable on-device PDF copy plus
 * the text recognised locally from its pages.
 */
data class ProcessedScan(
    val pdfUri: Uri,
    val fileName: String,
    val pageCount: Int,
    val ocrText: String,
)

/**
 * Turns scanner output (page images + generated PDF) into a sendable, searchable document.
 *
 * Privacy: OCR runs with the bundled ML Kit Latin model, entirely on-device. Page images
 * and recognised text never leave the phone except inside the user's own end-to-end
 * TLS 1.3 transfer to a trusted device.
 */
object DocumentScanProcessor {
    /** Keep in sync with the receiver cap (core intel.MaxExtractedBytes = 64 KiB). */
    const val MAX_OCR_BYTES = 60 * 1024
    private const val SCAN_DIR = "scans"
    private const val MAX_RETAINED_SCANS = 20
    private const val OCR_TIMEOUT_SEC = 30L

    /** Must be called off the main thread. */
    fun process(context: Context, pdfUri: Uri, pageImageUris: List<Uri>, pageCount: Int): ProcessedScan {
        val (stableUri, name) = persistPdf(context, pdfUri)
        val text = recognizePages(context, pageImageUris)
        return ProcessedScan(stableUri, name, pageCount.coerceAtLeast(pageImageUris.size), text)
    }

    /** Copies the scanner's temporary PDF into app-private files storage with a readable name. */
    private fun persistPdf(context: Context, source: Uri): Pair<Uri, String> {
        val dir = File(context.filesDir, SCAN_DIR).apply { mkdirs() }
        pruneOldScans(dir)
        val stamp = SimpleDateFormat("yyyy-MM-dd HH.mm.ss", Locale.US).format(Date())
        val name = "Scan $stamp.pdf"
        val out = File(dir, name)
        val input = context.contentResolver.openInputStream(source) ?: error("Scanned PDF is not readable")
        input.use { inp -> out.outputStream().use { inp.copyTo(it, 256 * 1024) } }
        return Uri.fromFile(out) to name
    }

    private fun pruneOldScans(dir: File) {
        val files = dir.listFiles()?.sortedByDescending { it.lastModified() } ?: return
        files.drop(MAX_RETAINED_SCANS).forEach { it.delete() }
    }

    private fun recognizePages(context: Context, pages: List<Uri>): String {
        if (pages.isEmpty()) return ""
        val recognizer = TextRecognition.getClient(TextRecognizerOptions.DEFAULT_OPTIONS)
        try {
            val sb = StringBuilder()
            for ((idx, uri) in pages.withIndex()) {
                val text = runCatching {
                    val image = InputImage.fromFilePath(context, uri)
                    Tasks.await(recognizer.process(image), OCR_TIMEOUT_SEC, TimeUnit.SECONDS).text
                }.getOrDefault("").trim()
                if (text.isEmpty()) continue
                if (sb.isNotEmpty()) sb.append("\n\n")
                if (pages.size > 1) sb.append("[Page ${idx + 1}]\n")
                sb.append(text)
                if (sb.length > MAX_OCR_BYTES) break // already over the byte cap; exact trim below
            }
            return truncateUtf8(sb.toString(), MAX_OCR_BYTES)
        } finally {
            recognizer.close()
        }
    }

    /** Truncates to at most [maxBytes] UTF-8 bytes without splitting a code point. */
    fun truncateUtf8(s: String, maxBytes: Int): String {
        val bytes = s.toByteArray(Charsets.UTF_8)
        if (bytes.size <= maxBytes) return s
        var end = maxBytes
        while (end > 0 && (bytes[end].toInt() and 0xC0) == 0x80) end--
        return String(bytes, 0, end, Charsets.UTF_8)
    }
}
