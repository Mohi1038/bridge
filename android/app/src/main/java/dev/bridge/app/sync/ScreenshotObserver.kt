package dev.bridge.app.sync

import android.content.Context
import android.database.ContentObserver
import android.net.Uri
import android.os.Handler
import android.os.Looper
import android.provider.MediaStore
import java.util.concurrent.Executors

/**
 * Watches MediaStore for newly captured screenshots when opt-in Auto-Screenshot Sync is enabled.
 * Seeds existing media IDs on start so older screenshots are never re-sent.
 */
class ScreenshotObserver(
    private val context: Context,
    private val onNewScreenshot: (uri: Uri, displayName: String) -> Unit,
) {
    private val executor = Executors.newSingleThreadExecutor()
    private val handler = Handler(Looper.getMainLooper())
    private val seenIds = mutableSetOf<Long>()
    private var observer: ContentObserver? = null
    @Volatile
    private var started = false

    fun start() {
        if (started) return
        started = true
        executor.execute { seedExisting() }
        val obs = object : ContentObserver(handler) {
            override fun onChange(selfChange: Boolean, uri: Uri?) {
                // Wait briefly for Android to finish flushing the screenshot file.
                handler.postDelayed({
                    if (!started) return@postDelayed
                    executor.execute { checkLatestScreenshots() }
                }, 700L)
            }
        }
        observer = obs
        runCatching {
            context.contentResolver.registerContentObserver(
                MediaStore.Images.Media.EXTERNAL_CONTENT_URI,
                true,
                obs,
            )
        }
    }

    fun stop() {
        started = false
        observer?.let { obs ->
            runCatching { context.contentResolver.unregisterContentObserver(obs) }
        }
        observer = null
        executor.shutdownNow()
    }

    private fun seedExisting() {
        runCatching {
            val projection = arrayOf(MediaStore.Images.Media._ID)
            context.contentResolver.query(
                MediaStore.Images.Media.EXTERNAL_CONTENT_URI,
                projection,
                null,
                null,
                "${MediaStore.Images.Media.DATE_ADDED} DESC",
            )?.use { cursor ->
                var count = 0
                while (cursor.moveToNext() && count < 200) {
                    synchronized(seenIds) { seenIds.add(cursor.getLong(0)) }
                    count++
                }
            }
        }
    }

    private fun checkLatestScreenshots() {
        runCatching {
            val projection = arrayOf(
                MediaStore.Images.Media._ID,
                MediaStore.Images.Media.DISPLAY_NAME,
                MediaStore.Images.Media.RELATIVE_PATH,
                MediaStore.Images.Media.SIZE,
            )
            context.contentResolver.query(
                MediaStore.Images.Media.EXTERNAL_CONTENT_URI,
                projection,
                null,
                null,
                "${MediaStore.Images.Media.DATE_ADDED} DESC",
            )?.use { cursor ->
                var checked = 0
                while (cursor.moveToNext() && checked < 10) {
                    checked++
                    val id = cursor.getLong(0)
                    val name = cursor.getString(1).orEmpty()
                    val relPath = cursor.getString(2).orEmpty()
                    val size = cursor.getLong(3)
                    if (size <= 0L) continue
                    val alreadySeen = synchronized(seenIds) { !seenIds.add(id) }
                    if (alreadySeen) continue
                    val isScreenshot = name.contains("screenshot", ignoreCase = true) ||
                        relPath.contains("screenshot", ignoreCase = true)
                    if (!isScreenshot) continue
                    val contentUri = Uri.withAppendedPath(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, id.toString())
                    handler.post {
                        if (started) onNewScreenshot(contentUri, name.ifBlank { "screenshot-$id.png" })
                    }
                }
            }
        }
    }
}
