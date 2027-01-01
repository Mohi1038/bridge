package dev.bridge.app.sync

import android.app.Notification
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.provider.Settings
import android.service.notification.NotificationListenerService
import android.service.notification.StatusBarNotification
import dev.bridge.app.crypto.BridgeIdentity
import dev.bridge.app.data.BridgeRepository
import dev.bridge.app.transfer.BridgeClient
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.Executors

/**
 * Mirrors Android notifications (and detected 2FA/OTP codes) to paired desktop devices
 * over mTLS 1.3 when explicitly opted in by the user.
 */
class BridgeNotificationListener : NotificationListenerService() {

    private val executor = Executors.newSingleThreadExecutor()
    private val recentKeys = ConcurrentHashMap<String, Long>()

    override fun onNotificationPosted(sbn: StatusBarNotification?) {
        if (sbn == null) return
        if (sbn.packageName == packageName) return
        val notif = sbn.notification ?: return
        if (sbn.isOngoing || (notif.flags and Notification.FLAG_GROUP_SUMMARY) != 0) return

        val extras = notif.extras ?: return
        val title = extras.getCharSequence(Notification.EXTRA_TITLE)?.toString()?.trim().orEmpty()
        val bigText = extras.getCharSequence(Notification.EXTRA_BIG_TEXT)?.toString()?.trim().orEmpty()
        val body = bigText.ifBlank { extras.getCharSequence(Notification.EXTRA_TEXT)?.toString()?.trim().orEmpty() }
        if (title.isBlank() && body.isBlank()) return

        val dedupeKey = "${sbn.packageName}|$title|$body"
        val now = System.currentTimeMillis()
        val prev = recentKeys.put(dedupeKey, now)
        if (prev != null && now - prev < 5_000L) return
        if (recentKeys.size > 128) {
            recentKeys.entries.removeIf { now - it.value > 30_000L }
        }

        val ctx = applicationContext
        executor.execute {
            runCatching {
                val repo = BridgeRepository(ctx)
                val cfg = repo.getSettings()
                if (!cfg.notificationMirrorEnabled) return@execute
                val otp = OtpExtractor.extract(title, body)
                if (cfg.mirrorOnlyOtp && otp == null) return@execute

                val peers = repo.trustedDevices.value.filter { !it.revoked }
                if (peers.isEmpty()) return@execute

                val appName = runCatching {
                    val info = ctx.packageManager.getApplicationInfo(sbn.packageName, 0)
                    ctx.packageManager.getApplicationLabel(info).toString()
                }.getOrDefault(sbn.packageName)

                val identity = BridgeIdentity.loadOrCreate(ctx)
                val client = BridgeClient(identity, repo)
                peers.forEach { peer ->
                    runCatching {
                        client.pushNotification(
                            peer = peer,
                            appPackage = sbn.packageName,
                            appName = appName,
                            title = title.take(200),
                            body = body.take(800),
                            otpCode = otp.orEmpty(),
                            postedAt = sbn.postTime,
                        )
                    }
                }
            }
        }
    }

    override fun onDestroy() {
        executor.shutdownNow()
        super.onDestroy()
    }

    companion object {
        fun isNotificationAccessEnabled(context: Context): Boolean {
            val enabled = Settings.Secure.getString(context.contentResolver, "enabled_notification_listeners").orEmpty()
            val expected = ComponentName(context, BridgeNotificationListener::class.java).flattenToString()
            return enabled.split(':').any { it.equals(expected, ignoreCase = true) }
        }

        fun openNotificationAccessSettings(context: Context) {
            runCatching {
                val intent = Intent(Settings.ACTION_NOTIFICATION_LISTENER_SETTINGS).apply {
                    addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                }
                context.startActivity(intent)
            }
        }
    }
}
