package dev.bridge.app.ui

import android.content.ContentUris
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.provider.MediaStore
import android.webkit.MimeTypeMap
import androidx.core.content.FileProvider
import java.io.File

/**
 * Safely opens a sent or received local file reference (content:// URI, file:// scan cache URI,
 * absolute path, or MediaStore Download/Bridge/... relative path) in an external viewer app.
 */
object FileOpener {
    fun openLocalReference(context: Context, rawRef: String, fileNameHint: String): Result<Unit> = runCatching {
        val ref = rawRef.trim()
        require(ref.isNotEmpty()) { "File location is not available." }

        val viewUri: Uri = when {
            ref.startsWith("content://") -> Uri.parse(ref)
            ref.startsWith("file://") -> {
                val path = Uri.parse(ref).path ?: error("Invalid file URI")
                val file = ensureAppOwnedFile(context, File(path))
                require(file.exists()) { "File is no longer in local cache: ${file.name}" }
                FileProvider.getUriForFile(context, "${context.packageName}.fileprovider", file)
            }
            ref.startsWith("/") -> {
                val file = ensureAppOwnedFile(context, File(ref))
                require(file.exists()) { "File not found: ${file.name}" }
                FileProvider.getUriForFile(context, "${context.packageName}.fileprovider", file)
            }
            else -> {
                resolveMediaStoreDownload(context, ref)
                    ?: error("File not found in Downloads ($fileNameHint)")
            }
        }

        val mime = context.contentResolver.getType(viewUri)
            ?.takeIf { it.isNotBlank() && it != "application/octet-stream" }
            ?: guessMimeFromName(fileNameHint.ifBlank { ref })

        val intent = Intent(Intent.ACTION_VIEW).apply {
            setDataAndType(viewUri, mime)
            addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_ACTIVITY_NEW_TASK)
        }
        context.startActivity(Intent.createChooser(intent, fileNameHint.substringAfterLast('/').ifBlank { "Open file" }).apply {
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        })
    }

    private fun ensureAppOwnedFile(context: Context, file: File): File {
        val canon = file.canonicalFile
        val allowedRoots = listOfNotNull(
            context.cacheDir,
            context.filesDir,
            context.externalCacheDir,
            context.getExternalFilesDir(null),
        ).map { it.canonicalPath }
        val permitted = allowedRoots.any { root ->
            canon.path == root || canon.path.startsWith("$root${File.separator}")
        }
        require(permitted) { "Refusing to open file outside Bridge app storage." }
        return canon
    }

    private fun resolveMediaStoreDownload(context: Context, relRef: String): Uri? {
        val clean = relRef.trim().trim('/')
        val slash = clean.lastIndexOf('/')
        if (slash <= 0) return null
        val dir = clean.substring(0, slash)
        val displayName = clean.substring(slash + 1)
        val dirWithSlash = "$dir/"

        val projection = arrayOf(MediaStore.Downloads._ID)
        val selection = "${MediaStore.Downloads.DISPLAY_NAME} = ? AND (${MediaStore.Downloads.RELATIVE_PATH} = ? OR ${MediaStore.Downloads.RELATIVE_PATH} = ?)"
        val args = arrayOf(displayName, dir, dirWithSlash)
        context.contentResolver.query(
            MediaStore.Downloads.EXTERNAL_CONTENT_URI,
            projection,
            selection,
            args,
            "${MediaStore.Downloads.DATE_MODIFIED} DESC",
        )?.use { c ->
            if (c.moveToFirst()) {
                val id = c.getLong(0)
                return ContentUris.withAppendedId(MediaStore.Downloads.EXTERNAL_CONTENT_URI, id)
            }
        }
        return null
    }

    private fun guessMimeFromName(name: String): String {
        val ext = name.substringAfterLast('.', "").lowercase()
        if (ext.isNotEmpty()) {
            MimeTypeMap.getSingleton().getMimeTypeFromExtension(ext)?.let { return it }
        }
        return "*/*"
    }
}
