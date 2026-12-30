package dev.bridge.app

import android.Manifest
import android.app.Activity
import android.content.ContextWrapper
import androidx.activity.result.IntentSenderRequest
import com.google.mlkit.vision.documentscanner.GmsDocumentScanning
import com.google.mlkit.vision.documentscanner.GmsDocumentScannerOptions
import com.google.mlkit.vision.documentscanner.GmsDocumentScanningResult
import dev.bridge.app.scan.DocumentScanProcessor
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.compose.setContent
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.Notes
import androidx.compose.material.icons.automirrored.outlined.OpenInNew
import androidx.compose.material.icons.automirrored.outlined.Send
import androidx.compose.material.icons.outlined.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.core.content.ContextCompat
import dev.bridge.app.crypto.BridgeIdentity
import dev.bridge.app.data.*
import dev.bridge.app.discovery.DiscoveredDevice
import dev.bridge.app.discovery.NsdDiscoveryManager
import dev.bridge.app.relay.RelayTunnelManager
import dev.bridge.app.server.BridgeHttpServer
import dev.bridge.app.server.WebShareServer
import dev.bridge.app.service.BridgeQuickTileService
import dev.bridge.app.service.BridgeTransferService
import dev.bridge.app.transfer.BridgeClient
import dev.bridge.app.transfer.ProtocolValidation
import okhttp3.OkHttpClient
import okhttp3.Request
import org.json.JSONObject
import dev.bridge.app.ui.BridgeModalDialog
import dev.bridge.app.ui.FileOpener
import dev.bridge.app.ui.MobileRemoteBrowseDialog
import dev.bridge.app.ui.MobileWebShareDialog
import dev.bridge.app.ui.QrCameraScanner
import dev.bridge.app.ui.generateQrBitmap
import dev.bridge.app.ui.theme.BridgeColors
import dev.bridge.app.ui.theme.BridgeFontMono
import dev.bridge.app.ui.theme.BridgeTheme
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

class MainActivity : ComponentActivity() {
    private lateinit var identity: BridgeIdentity
    private lateinit var repo: BridgeRepository
    private lateinit var client: BridgeClient
    private lateinit var server: BridgeHttpServer
    private lateinit var discovery: NsdDiscoveryManager
    private lateinit var relayManager: RelayTunnelManager
    private lateinit var webShareServer: WebShareServer

    private val incomingApprovalState = mutableStateOf<TransferRecord?>(null)
    private val quickActionRequestedState = mutableStateOf(false)
    private val pendingSharedUrisState = mutableStateOf<List<Uri>>(emptyList())
    private val pendingSharedTextState = mutableStateOf("")
    private val pendingSharedSubjectState = mutableStateOf("")
    private val pendingDirectTargetIdState = mutableStateOf<String?>(null)
    private val activityScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private lateinit var clipboardManager: ClipboardManager
    private var clipListener: ClipboardManager.OnPrimaryClipChangedListener? = null

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        identity = BridgeIdentity.loadOrCreate(this)
        repo = BridgeRepository(this)
        client = BridgeClient(identity, repo)
        clipboardManager = getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager

        server = BridgeHttpServer(
            context = this,
            identity = identity,
            repo = repo,
            onIncomingApproval = { tr ->
                runOnUiThread { incomingApprovalState.value = tr }
            },
            onClipboardReceived = { entry ->
                runOnUiThread {
                    repo.recordRemoteClipboardHash(entry.content)
                    clipboardManager.setPrimaryClip(ClipData.newPlainText("Bridge", entry.content))
                }
            },
            onPingReceived = { peerName, reason ->
                runOnUiThread { handleIncomingPing(peerName, reason) }
            },
        )
        server.start()
        relayManager = RelayTunnelManager(identity, repo, server)
        client.relayManager = relayManager
        webShareServer = WebShareServer(this, repo)

        clipListener = ClipboardManager.OnPrimaryClipChangedListener {
            val cfg = repo.getSettings()
            if (!cfg.clipboardSync || repo.clipboardPaused.value) return@OnPrimaryClipChangedListener
            val text = clipboardManager.primaryClip?.getItemAt(0)?.coerceToText(this)?.toString().orEmpty()
            if (text.isBlank()) return@OnPrimaryClipChangedListener
            if (repo.isRecentRemoteClipboard(text)) return@OnPrimaryClipChangedListener
            if (repo.checkClipboardSensitivity(text) != null) return@OnPrimaryClipChangedListener
            val peers = repo.trustedDevices.value.filter { !it.revoked && it.allowClipboard }
            if (peers.isEmpty()) return@OnPrimaryClipChangedListener
            activityScope.launch {
                peers.forEach { peer ->
                    runCatching { client.pushClipboard(text, peer) }
                }
            }
        }.also { clipboardManager.addPrimaryClipChangedListener(it) }

        val cfg = repo.getSettings()
        relayManager.configure(cfg.remoteRelayEnabled, cfg.relayServerUrl)
        discovery = NsdDiscoveryManager(this, identity.deviceId, cfg.deviceName, cfg.listenPort)
        BridgeTransferService.start(this)
        discovery.start()
        handleShareIntent(intent)

        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
            ContextCompat.checkSelfPermission(this, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        ) {
            requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), 101)
        }

        setContent {
            val appSettings by repo.settings.collectAsState()
            BridgeTheme(themeMode = appSettings.themeMode) {
                BridgeAppScreen(
                    identity = identity,
                    repo = repo,
                    client = client,
                    server = server,
                    discovery = discovery,
                    relayManager = relayManager,
                    webShareServer = webShareServer,
                    incomingApproval = incomingApprovalState.value,
                    pendingSharedUris = pendingSharedUrisState.value,
                    pendingSharedText = pendingSharedTextState.value,
                    pendingSharedSubject = pendingSharedSubjectState.value,
                    pendingDirectTargetId = pendingDirectTargetIdState.value,
                    quickActionRequested = quickActionRequestedState.value,
                    onClearIncomingApproval = { incomingApprovalState.value = null },
                    onClearQuickAction = { quickActionRequestedState.value = false },
                    onClearPendingShare = {
                        pendingSharedUrisState.value = emptyList()
                        pendingSharedTextState.value = ""
                        pendingSharedSubjectState.value = ""
                        pendingDirectTargetIdState.value = null
                    },
                )
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        handleShareIntent(intent)
    }

    private fun handleIncomingPing(peerName: String, reason: String) {
        BridgeTransferService.notifyAlert(this, "Bridge · Ping from $peerName", "Your phone was pinged ($reason).")
        runCatching {
            val uri = android.media.RingtoneManager.getDefaultUri(android.media.RingtoneManager.TYPE_RINGTONE)
                ?: android.media.RingtoneManager.getDefaultUri(android.media.RingtoneManager.TYPE_NOTIFICATION)
            val ringtone = android.media.RingtoneManager.getRingtone(this, uri)
            ringtone?.play()
            android.os.Handler(android.os.Looper.getMainLooper()).postDelayed({
                runCatching { ringtone?.stop() }
            }, 5_000L)
        }
        runCatching {
            val effect = android.os.VibrationEffect.createWaveform(longArrayOf(0, 350, 150, 350, 150, 350), -1)
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                val vm = getSystemService(Context.VIBRATOR_MANAGER_SERVICE) as android.os.VibratorManager
                vm.defaultVibrator.vibrate(effect)
            } else {
                @Suppress("DEPRECATION")
                val v = getSystemService(Context.VIBRATOR_SERVICE) as android.os.Vibrator
                v.vibrate(effect)
            }
        }
    }

    private fun handleShareIntent(intent: Intent?) {
        if (intent == null) return
        if (intent.action == BridgeQuickTileService.ACTION_QUICK_SEND) {
            quickActionRequestedState.value = true
            return
        }
        val directTarget = dev.bridge.app.share.DirectShareManager.extractTargetDeviceId(intent)
        when (intent.action) {
            Intent.ACTION_SEND -> {
                val uri = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                    intent.getParcelableExtra(Intent.EXTRA_STREAM, Uri::class.java)
                } else {
                    @Suppress("DEPRECATION")
                    intent.getParcelableExtra(Intent.EXTRA_STREAM)
                }
                val text = intent.getStringExtra(Intent.EXTRA_TEXT).orEmpty()
                val subject = intent.getStringExtra(Intent.EXTRA_SUBJECT).orEmpty()
                if (uri != null) {
                    pendingSharedUrisState.value = listOf(uri)
                    pendingSharedTextState.value = ""
                    pendingSharedSubjectState.value = subject
                    pendingDirectTargetIdState.value = directTarget
                } else if (text.isNotBlank()) {
                    pendingSharedUrisState.value = emptyList()
                    pendingSharedTextState.value = text
                    pendingSharedSubjectState.value = subject
                    pendingDirectTargetIdState.value = directTarget
                }
            }
            Intent.ACTION_SEND_MULTIPLE -> {
                val uris = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                    intent.getParcelableArrayListExtra(Intent.EXTRA_STREAM, Uri::class.java)
                } else {
                    @Suppress("DEPRECATION")
                    intent.getParcelableArrayListExtra(Intent.EXTRA_STREAM)
                }
                if (!uris.isNullOrEmpty()) {
                    pendingSharedUrisState.value = uris
                    pendingSharedTextState.value = ""
                    pendingSharedSubjectState.value = intent.getStringExtra(Intent.EXTRA_SUBJECT).orEmpty()
                    pendingDirectTargetIdState.value = directTarget
                }
            }
        }
    }

    override fun onDestroy() {
        clipListener?.let { clipboardManager.removePrimaryClipChangedListener(it) }
        activityScope.cancel()
        webShareServer.stopAll()
        relayManager.stop()
        discovery.stop()
        server.stop()
        super.onDestroy()
    }
}

@Composable
private fun BridgeAppScreen(
    identity: BridgeIdentity,
    repo: BridgeRepository,
    client: BridgeClient,
    server: BridgeHttpServer,
    discovery: NsdDiscoveryManager,
    relayManager: RelayTunnelManager,
    webShareServer: WebShareServer,
    incomingApproval: TransferRecord?,
    pendingSharedUris: List<Uri>,
    pendingSharedText: String,
    pendingSharedSubject: String,
    pendingDirectTargetId: String?,
    quickActionRequested: Boolean,
    onClearIncomingApproval: () -> Unit,
    onClearQuickAction: () -> Unit,
    onClearPendingShare: () -> Unit,
) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()

    var activeTab by remember { mutableIntStateOf(0) }
    val trustedDevices by repo.trustedDevices.collectAsState()
    val discoveredPeers by discovery.peers.collectAsState()
    val transfers by repo.transfers.collectAsState()
    val clipboardHistory by repo.clipboard.collectAsState()
    val pendingPairs by repo.pendingPairs.collectAsState()
    val inboxItems by repo.inboxItems.collectAsState()
    val handoffs by repo.handoffs.collectAsState()
    val automationRules by repo.automationRules.collectAsState()
    val automationRuns by repo.automationRuns.collectAsState()
    val auditLogs by repo.auditLogs.collectAsState()
    val settings by repo.settings.collectAsState()
    val clipboardPaused by repo.clipboardPaused.collectAsState()
    val relayConnected by relayManager.connected.collectAsState()

    val activeTrusted = remember(trustedDevices) { trustedDevices.filter { !it.revoked } }
    var selectedDeviceId by remember { mutableStateOf("") }
    val targetDevice = remember(activeTrusted, selectedDeviceId) {
        activeTrusted.firstOrNull { it.deviceId == selectedDeviceId } ?: activeTrusted.firstOrNull()
    }
    var statusBanner by remember { mutableStateOf("") }
    var showPairDialog by remember { mutableStateOf(false) }
    var pairPrefillAddr by remember { mutableStateOf("") }
    var showTextDialog by remember { mutableStateOf(false) }
    var showSettingsDialog by remember { mutableStateOf(false) }
    var showSearchDialog by remember { mutableStateOf(false) }
    var showHandoffDialog by remember { mutableStateOf(false) }
    var showWebShareDialog by remember { mutableStateOf(false) }
    var showRemoteBrowseDialog by remember { mutableStateOf(false) }
    var probeTick by remember { mutableIntStateOf(0) }
    val snackbarHostState = remember { SnackbarHostState() }

    LaunchedEffect(activeTrusted) {
        dev.bridge.app.share.DirectShareManager.syncShortcuts(context, activeTrusted)
    }

    val mediaPermission = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
        Manifest.permission.READ_MEDIA_IMAGES
    } else {
        Manifest.permission.READ_EXTERNAL_STORAGE
    }
    DisposableEffect(settings.autoSyncScreenshots) {
        val granted = ContextCompat.checkSelfPermission(context, mediaPermission) == PackageManager.PERMISSION_GRANTED
        if (!settings.autoSyncScreenshots || !granted) {
            onDispose { }
        } else {
            val obs = dev.bridge.app.sync.ScreenshotObserver(context) { uri, displayName ->
                val onlineMap = discovery.peers.value.associateBy { it.deviceId }
                val peers = repo.trustedDevices.value.filter { !it.revoked }
                val peer = peers.firstOrNull { it.favorite && onlineMap[it.deviceId]?.online == true }
                    ?: peers.firstOrNull { onlineMap[it.deviceId]?.online == true }
                    ?: targetDevice
                    ?: return@ScreenshotObserver
                scope.launch(Dispatchers.IO) {
                    runCatching { client.sendFiles(context.contentResolver, listOf(uri), peer) }
                        .onSuccess {
                            withContext(Dispatchers.Main) {
                                snackbarHostState.showSnackbar("Auto-sent $displayName to ${peer.name}")
                            }
                        }
                }
            }
            obs.start()
            onDispose { obs.stop() }
        }
    }

    LaunchedEffect(pendingDirectTargetId, pendingSharedUris, pendingSharedText, activeTrusted) {
        val targetId = pendingDirectTargetId ?: return@LaunchedEffect
        val peer = activeTrusted.firstOrNull { it.deviceId == targetId } ?: return@LaunchedEffect
        if (pendingSharedUris.isEmpty() && pendingSharedText.isBlank()) return@LaunchedEffect
        val urisToSend = pendingSharedUris.toList()
        val textToSend = pendingSharedText
        selectedDeviceId = peer.deviceId
        onClearPendingShare()
        activeTab = 2
        snackbarHostState.showSnackbar("Sending to ${peer.name}…")
        scope.launch(Dispatchers.IO) {
            runCatching {
                if (urisToSend.isNotEmpty()) {
                    client.sendFiles(context.contentResolver, urisToSend, peer)
                } else {
                    client.sendText(textToSend, peer)
                }
            }.onFailure { err ->
                withContext(Dispatchers.Main) {
                    statusBanner = err.message ?: "Direct Share failed"
                }
            }
        }
    }
    val showToast: (String) -> Unit = { msg ->
        scope.launch {
            snackbarHostState.currentSnackbarData?.dismiss()
            snackbarHostState.showSnackbar(msg, duration = SnackbarDuration.Short)
        }
    }

    // Direct TLS-verified /v1/health presence fallback so paired desktops stay Online even when mDNS misses.
    LaunchedEffect(activeTrusted, probeTick) {
        if (activeTrusted.isEmpty()) return@LaunchedEffect
        while (true) {
            withContext(Dispatchers.IO) {
                activeTrusted.forEach { dev ->
                    if (dev.lastIp.isBlank() || dev.port <= 0) return@forEach
                    val probed = client.probePeerInfo(dev.lastIp, dev.port, dev.deviceId)
                    if (probed != null) {
                        discovery.recordProbedPeer(probed.copy(name = dev.name, os = dev.os))
                    } else {
                        discovery.markProbedPeerOffline(dev.deviceId)
                    }
                }
            }
            kotlinx.coroutines.delay(15_000L)
        }
    }

    val pushCurrentClipboard: () -> Unit = {
        val peer = targetDevice
        if (peer == null) {
            statusBanner = "Pair a device before pushing clipboard text."
            showPairDialog = true
        } else if (!peer.allowClipboard) {
            statusBanner = "Allow clipboard sharing for ${peer.name} in Devices first."
            activeTab = 4
        } else {
            val clipboard = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
            val text = clipboard.primaryClip?.getItemAt(0)?.coerceToText(context)?.toString()?.trim().orEmpty()
            if (text.isBlank()) {
                statusBanner = "There is no text on the clipboard to push."
            } else {
                scope.launch(Dispatchers.IO) {
                    runCatching { client.pushClipboard(text, peer) }
                        .onSuccess {
                            withContext(Dispatchers.Main) {
                                activeTab = 3
                                statusBanner = "Clipboard pushed to ${peer.name}."
                            }
                        }
                        .onFailure { err ->
                            withContext(Dispatchers.Main) { statusBanner = err.message ?: "Clipboard push failed." }
                        }
                }
            }
        }
    }

    val filePicker = rememberLauncherForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) { uris ->
        val peer = targetDevice
        if (uris.isEmpty()) return@rememberLauncherForActivityResult
        uris.forEach { u ->
            runCatching {
                context.contentResolver.takePersistableUriPermission(u, Intent.FLAG_GRANT_READ_URI_PERMISSION)
            }
        }
        if (peer == null) {
            statusBanner = "Pair your MacBook first before sending files."
            showPairDialog = true
            return@rememberLauncherForActivityResult
        }
        statusBanner = ""
        activeTab = 2
        scope.launch(Dispatchers.IO) {
            runCatching { client.sendFiles(context.contentResolver, uris, peer) }
                .onFailure { err -> withContext(Dispatchers.Main) { statusBanner = err.message ?: "Send failed" } }
        }
    }

    val folderPicker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocumentTree()) { treeUri ->
        val peer = targetDevice
        if (treeUri == null) return@rememberLauncherForActivityResult
        if (peer == null) {
            statusBanner = "Pair a device first before sending a folder."
            showPairDialog = true
            return@rememberLauncherForActivityResult
        }
        statusBanner = ""
        activeTab = 2
        scope.launch(Dispatchers.IO) {
            runCatching { client.sendFolderTree(context.contentResolver, treeUri, peer) }
                .onFailure { err -> withContext(Dispatchers.Main) { statusBanner = err.message ?: "Folder send failed" } }
        }
    }

    var scanProgress by remember { mutableStateOf("") }
    val scanLauncher = rememberLauncherForActivityResult(ActivityResultContracts.StartIntentSenderForResult()) { result ->
        if (result.resultCode != Activity.RESULT_OK) {
            scanProgress = ""
            return@rememberLauncherForActivityResult
        }
        val scan = GmsDocumentScanningResult.fromActivityResultIntent(result.data)
        val pdf = scan?.pdf
        val peer = targetDevice
        if (pdf == null) {
            scanProgress = ""
            statusBanner = "The scanner did not return a PDF. Please try again."
            return@rememberLauncherForActivityResult
        }
        if (peer == null) {
            scanProgress = ""
            statusBanner = "Pair a device first before sending a scan."
            showPairDialog = true
            return@rememberLauncherForActivityResult
        }
        val pageUris = scan.pages.orEmpty().map { it.imageUri }
        scanProgress = "Reading text on this phone…"
        scope.launch(Dispatchers.IO) {
            runCatching {
                val processed = DocumentScanProcessor.process(context, pdf.uri, pageUris, pdf.pageCount)
                withContext(Dispatchers.Main) {
                    scanProgress = ""
                    activeTab = 2
                }
                client.sendScannedDocument(context.contentResolver, processed.pdfUri, processed.fileName, processed.ocrText, peer)
            }.onFailure { err ->
                withContext(Dispatchers.Main) {
                    scanProgress = ""
                    statusBanner = err.message ?: "Scan send failed"
                }
            }
        }
    }
    val startDocumentScan: () -> Unit = start@{
        val activity = context.findActivity()
        if (targetDevice == null) {
            statusBanner = "Pair a device first before scanning a document."
            showPairDialog = true
            return@start
        }
        if (activity == null) {
            statusBanner = "Document scanner could not start."
            return@start
        }
        statusBanner = ""
        val options = GmsDocumentScannerOptions.Builder()
            .setGalleryImportAllowed(true)
            .setPageLimit(30)
            .setResultFormats(GmsDocumentScannerOptions.RESULT_FORMAT_JPEG, GmsDocumentScannerOptions.RESULT_FORMAT_PDF)
            .setScannerMode(GmsDocumentScannerOptions.SCANNER_MODE_FULL)
            .build()
        GmsDocumentScanning.getClient(options).getStartScanIntent(activity)
            .addOnSuccessListener { sender -> scanLauncher.launch(IntentSenderRequest.Builder(sender).build()) }
            .addOnFailureListener { e ->
                statusBanner = "Document scanner unavailable (needs Google Play services): ${e.message.orEmpty()}"
            }
    }

    val tabs = listOf(
        "Home" to Icons.Outlined.Home,
        "Inbox" to Icons.Outlined.Inbox,
        "Transfers" to Icons.Outlined.SwapVert,
        "Clipboard" to Icons.Outlined.ContentPaste,
        "Devices" to Icons.Outlined.Devices,
    )

    Scaffold(
        containerColor = BridgeColors.Background,
        snackbarHost = {
            SnackbarHost(hostState = snackbarHostState) { data ->
                Surface(
                    modifier = Modifier.padding(horizontal = 16.dp, vertical = 10.dp),
                    shape = RoundedCornerShape(10.dp),
                    color = BridgeColors.Elevated,
                    border = BorderStroke(1.dp, BridgeColors.Border),
                ) {
                    Text(
                        text = data.visuals.message,
                        color = BridgeColors.TextPrimary,
                        fontSize = 12.sp,
                        modifier = Modifier.padding(horizontal = 14.dp, vertical = 10.dp),
                    )
                }
            }
        },
        bottomBar = {
            NavigationBar(containerColor = BridgeColors.Surface, tonalElevation = 0.dp) {
                tabs.forEachIndexed { idx, (label, icon) ->
                    NavigationBarItem(
                        selected = activeTab == idx,
                        onClick = { activeTab = idx },
                        icon = { Icon(icon, contentDescription = label, modifier = Modifier.size(20.dp)) },
                        label = { Text(label, fontSize = 10.sp, maxLines = 1, softWrap = false) },
                        colors = NavigationBarItemDefaults.colors(
                            selectedIconColor = BridgeColors.TextPrimary,
                            unselectedIconColor = BridgeColors.TextSecondary,
                            selectedTextColor = BridgeColors.TextPrimary,
                            unselectedTextColor = BridgeColors.TextSecondary,
                            indicatorColor = BridgeColors.Elevated,
                        ),
                    )
                }
            }
        },
    ) { padding ->
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(padding)
                .padding(horizontal = 18.dp, vertical = 14.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                    modifier = Modifier.weight(1f),
                ) {
                    BridgeLogoMark(size = 28.dp)
                    Text(
                        text = "bridge",
                        fontSize = 19.sp,
                        fontWeight = FontWeight.SemiBold,
                        color = BridgeColors.TextPrimary,
                        maxLines = 1,
                        softWrap = false,
                    )
                }
                Row(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Surface(
                        onClick = { showSearchDialog = true },
                        color = BridgeColors.Surface,
                        shape = RoundedCornerShape(8.dp),
                        border = BorderStroke(1.dp, BridgeColors.Border),
                        modifier = Modifier.size(38.dp),
                    ) {
                        Box(contentAlignment = Alignment.Center) {
                            Icon(Icons.Outlined.Search, contentDescription = "Search", modifier = Modifier.size(18.dp), tint = BridgeColors.TextPrimary)
                        }
                    }
                    Surface(
                        onClick = { showSettingsDialog = true },
                        color = BridgeColors.Surface,
                        shape = RoundedCornerShape(8.dp),
                        border = BorderStroke(1.dp, BridgeColors.Border),
                        modifier = Modifier.size(38.dp),
                    ) {
                        Box(contentAlignment = Alignment.Center) {
                            Icon(Icons.Outlined.Settings, contentDescription = "Settings", modifier = Modifier.size(18.dp), tint = BridgeColors.TextPrimary)
                        }
                    }
                    Button(
                        onClick = {
                            pairPrefillAddr = ""
                            showPairDialog = true
                        },
                        shape = RoundedCornerShape(8.dp),
                        colors = ButtonDefaults.buttonColors(containerColor = BridgeColors.TextPrimary, contentColor = BridgeColors.Background),
                        contentPadding = PaddingValues(horizontal = 14.dp, vertical = 8.dp),
                    ) {
                        Icon(Icons.Outlined.QrCode2, contentDescription = null, modifier = Modifier.size(16.dp))
                        Spacer(Modifier.width(6.dp))
                        Text("Pair", fontSize = 12.sp, fontWeight = FontWeight.SemiBold, maxLines = 1, softWrap = false)
                    }
                }
            }

            if (statusBanner.isNotBlank()) {
                Spacer(Modifier.height(10.dp))
                Surface(
                    color = BridgeColors.Surface,
                    shape = RoundedCornerShape(6.dp),
                    border = BorderStroke(1.dp, BridgeColors.Danger.copy(alpha = 0.6f)),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Row(
                        modifier = Modifier.padding(10.dp),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(statusBanner, fontSize = 12.sp, color = BridgeColors.Danger, modifier = Modifier.weight(1f))
                        IconButton(onClick = { statusBanner = "" }, modifier = Modifier.size(20.dp)) {
                            Icon(Icons.Outlined.Close, contentDescription = "Dismiss", tint = BridgeColors.TextSecondary)
                        }
                    }
                }
            }

            Spacer(Modifier.height(16.dp))

            when (activeTab) {
                0 -> HomeSection(
                    identity = identity,
                    trusted = activeTrusted,
                    discovered = discoveredPeers,
                    handoffs = handoffs,
                    relayReady = settings.remoteRelayEnabled && relayConnected,
                    classifyTransport = { repo.classifyTransport(it) },
                    selectedId = targetDevice?.deviceId.orEmpty(),
                    pendingSharedCount = pendingSharedUris.size,
                    pendingSharedText = pendingSharedText,
                    pendingSharedSubject = pendingSharedSubject,
                    onSelectDevice = { selectedDeviceId = it },
                    onPickFiles = { filePicker.launch(arrayOf("*/*")) },
                    onPickFolder = { folderPicker.launch(null) },
                    onScanDocument = startDocumentScan,
                    scanProgress = scanProgress,
                    onSendText = { showTextDialog = true },
                    onOpenHandoffDialog = { showHandoffDialog = true },
                    onOpenWebShareDialog = { showWebShareDialog = true },
                    onOpenRemoteBrowseDialog = { showRemoteBrowseDialog = true },
                    onOpenHandoff = { h ->
                        val updated = repo.markHandoffOpened(h.id) ?: h
                        if (updated.url.isNotBlank() && repo.isSafeHttpUrl(updated.url)) {
                            runCatching { context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(updated.url))) }
                        }
                    },
                    onSaveHandoffToInbox = { h -> repo.saveHandoffToInbox(h.id) },
                    onDismissHandoff = { h -> repo.dismissHandoff(h.id) },
                    onSendShared = {
                        val peer = targetDevice
                        if (peer == null) {
                            statusBanner = "Pair a target device before sending shared content."
                            showPairDialog = true
                        } else {
                            val urisToSend = pendingSharedUris
                            val textToSend = pendingSharedText
                            onClearPendingShare()
                            activeTab = 2
                            scope.launch(Dispatchers.IO) {
                                runCatching {
                                    if (urisToSend.isNotEmpty()) {
                                        client.sendFiles(context.contentResolver, urisToSend, peer)
                                    } else if (textToSend.isNotBlank()) {
                                        client.sendText(textToSend, peer)
                                    }
                                }.onFailure { err ->
                                    withContext(Dispatchers.Main) { statusBanner = err.message ?: "Share send failed" }
                                }
                            }
                        }
                    },
                    onSaveSharedToInbox = {
                        if (pendingSharedText.isNotBlank()) {
                            repo.createLocalInboxNote(
                                title = pendingSharedSubject,
                                body = pendingSharedText,
                                deviceName = settings.deviceName,
                            )
                            onClearPendingShare()
                            activeTab = 1
                        }
                    },
                    onDismissShared = onClearPendingShare,
                    onRefreshPeers = {
                        probeTick += 1
                        showToast("Refreshing device status…")
                    },
                    onPairDiscovered = { peer ->
                        pairPrefillAddr = "${peer.host}:${peer.port}"
                        showPairDialog = true
                    },
                )
                1 -> InboxSection(
                    items = inboxItems,
                    deviceName = settings.deviceName,
                    detectEntities = { it -> repo.detectLocalEntities(it.title, it.body, it.kind) },
                    onCreateNote = { title, body, tags ->
                        repo.createLocalInboxNote(title, body, tags, settings.deviceName)
                        showToast("Note saved to Inbox")
                    },
                    onTogglePin = { item ->
                        repo.toggleInboxPin(item.id, !item.pinned)
                        showToast(if (!item.pinned) "Pinned" else "Unpinned")
                    },
                    onToggleArchive = { item ->
                        repo.setInboxArchived(item.id, !item.archived)
                        showToast(if (!item.archived) "Archived" else "Moved back to Inbox")
                    },
                    onUpdateTags = { item, tags -> repo.updateInboxTags(item.id, tags) },
                    onTrash = { item ->
                        repo.trashInboxItem(item.id)
                        showToast("Moved to Trash")
                    },
                    onRestore = { item ->
                        repo.restoreInboxItem(item.id)
                        showToast("Restored to Inbox")
                    },
                    onEmptyTrash = {
                        repo.emptyInboxTrash()
                        showToast("Trash emptied")
                    },
                    onCopy = { text ->
                        val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
                        cm.setPrimaryClip(ClipData.newPlainText("Bridge", text))
                        showToast("Copied to clipboard")
                    },
                    onOpenUrl = { url ->
                        val parsed = runCatching { Uri.parse(url.trim()) }.getOrNull()
                        if (parsed != null && (parsed.scheme == "http" || parsed.scheme == "https")) {
                            runCatching { context.startActivity(Intent(Intent.ACTION_VIEW, parsed)) }
                        }
                    },
                    onOpenLocalFile = { ref, nameHint ->
                        FileOpener.openLocalReference(context, ref, nameHint)
                            .onFailure { err -> statusBanner = err.message ?: "Unable to open file" }
                    },
                    onShareLocalFile = { ref, nameHint ->
                        FileOpener.shareLocalReference(context, ref, nameHint)
                            .onFailure { err -> statusBanner = err.message ?: "Unable to share file" }
                    },
                    onShareText = { text, title ->
                        FileOpener.shareText(context, text, title)
                            .onFailure { err -> statusBanner = err.message ?: "Unable to share text" }
                    },
                )
                2 -> TransfersSection(
                    transfers = transfers,
                    onPause = { id -> client.pauseTransfer(id) },
                    onResume = { tr ->
                        val peer = activeTrusted.firstOrNull { it.deviceId == tr.peerDeviceId } ?: targetDevice
                        if (peer == null) {
                            statusBanner = "Target device is not paired."
                        } else {
                            scope.launch(Dispatchers.IO) {
                                runCatching { client.resumeTransfer(context.contentResolver, tr.id, peer) }
                                    .onFailure { err -> withContext(Dispatchers.Main) { statusBanner = err.message ?: "Resume failed" } }
                            }
                        }
                    },
                    onCancel = { tr ->
                        val peer = activeTrusted.firstOrNull { it.deviceId == tr.peerDeviceId }
                        scope.launch(Dispatchers.IO) { client.cancelTransfer(tr.id, peer) }
                    },
                    onOpenLocalFile = { ref, nameHint ->
                        FileOpener.openLocalReference(context, ref, nameHint)
                            .onFailure { err -> statusBanner = err.message ?: "Unable to open file" }
                    },
                    onCopyText = { text ->
                        val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
                        cm.setPrimaryClip(ClipData.newPlainText("Bridge", text))
                    },
                    onOpenUrl = { url ->
                        val parsed = runCatching { Uri.parse(url.trim()) }.getOrNull()
                        if (parsed != null && (parsed.scheme == "http" || parsed.scheme == "https")) {
                            runCatching { context.startActivity(Intent(Intent.ACTION_VIEW, parsed)) }
                        }
                    },
                )
                3 -> ClipboardSection(
                    clipboardEnabled = settings.clipboardSync,
                    paused = clipboardPaused,
                    target = targetDevice,
                    items = clipboardHistory,
                    onTogglePause = { repo.setClipboardPaused(!clipboardPaused) },
                    onPush = { text ->
                        val peer = targetDevice ?: return@ClipboardSection
                        scope.launch(Dispatchers.IO) {
                            runCatching { client.pushClipboard(text, peer) }
                                .onFailure { err -> withContext(Dispatchers.Main) { statusBanner = err.message ?: "Blocked" } }
                        }
                    },
                    onPushCopiedImage = {
                        val peer = targetDevice ?: return@ClipboardSection
                        val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
                        val clipUri = cm.primaryClip?.getItemAt(0)?.uri
                        if (clipUri == null) {
                            statusBanner = "No image found on clipboard."
                        } else {
                            scope.launch(Dispatchers.IO) {
                                runCatching {
                                    val mime = context.contentResolver.getType(clipUri).orEmpty().ifBlank { "image/png" }
                                    val bytes = context.contentResolver.openInputStream(clipUri)?.use { it.readBytes() }
                                        ?: error("Cannot read copied image")
                                    val ext = if (mime.contains("jpeg") || mime.contains("jpg")) ".jpg" else ".png"
                                    client.pushClipboardImage(peer, bytes, mime, "clipboard-${System.currentTimeMillis()}$ext")
                                }.onSuccess {
                                    withContext(Dispatchers.Main) { showToast("Image pushed to ${peer.name}") }
                                }.onFailure { err ->
                                    withContext(Dispatchers.Main) { statusBanner = err.message ?: "Image push failed" }
                                }
                            }
                        }
                    },
                    onCopy = { text ->
                        val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
                        cm.setPrimaryClip(ClipData.newPlainText("Bridge", text))
                    },
                )
                else -> DevicesSection(
                    identity = identity,
                    pending = pendingPairs,
                    trusted = activeTrusted,
                    discovered = discoveredPeers,
                    onConfirmPending = { repo.confirmPendingPair(it) },
                    onRejectPending = { repo.rejectPendingPair(it) },
                    onUpdateDevice = { repo.upsertTrustedDevice(it) },
                    onRevoke = { repo.revokeDevice(it) },
                    onPingDevice = { dev ->
                        scope.launch(Dispatchers.IO) {
                            runCatching { client.pingPeer(dev, "ring") }
                                .onSuccess {
                                    withContext(Dispatchers.Main) { showToast("Pinged ${dev.name}") }
                                }
                                .onFailure { err ->
                                    withContext(Dispatchers.Main) { showToast(err.message ?: "Ping failed") }
                                }
                        }
                    },
                    onPairPeer = { peer ->
                        pairPrefillAddr = "${peer.host}:${peer.port}"
                        showPairDialog = true
                    },
                )
            }
        }
    }

    if (quickActionRequested) {
        BridgeModalDialog(
            title = "Quick Send",
            subtitle = "Choose an action for your paired device",
            onDismiss = onClearQuickAction,
            footer = {
                TextButton(onClick = onClearQuickAction) {
                    Text("Cancel", color = BridgeColors.TextSecondary)
                }
                OutlinedButton(
                    onClick = {
                        onClearQuickAction()
                        startDocumentScan()
                    },
                    shape = RoundedCornerShape(8.dp),
                    border = BorderStroke(1.dp, BridgeColors.Border),
                ) {
                    Text("Scan to Mac", color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false)
                }
                Button(
                    onClick = {
                        onClearQuickAction()
                        pushCurrentClipboard()
                    },
                    shape = RoundedCornerShape(8.dp),
                    colors = ButtonDefaults.buttonColors(containerColor = BridgeColors.TextPrimary, contentColor = BridgeColors.Background),
                ) {
                    Text("Push Clipboard", fontWeight = FontWeight.SemiBold, maxLines = 1, softWrap = false)
                }
            },
        ) {
            Text(
                "Send your current clipboard text or launch the offline OCR document scanner straight to your paired computer.",
                color = BridgeColors.TextSecondary,
                fontSize = 13.sp,
                lineHeight = 19.sp,
            )
        }
    }

    if (showPairDialog) {
        PairDeviceModal(
            identity = identity,
            client = client,
            server = server,
            settings = settings,
            prefillAddr = pairPrefillAddr,
            onDismiss = { showPairDialog = false },
            onPaired = { dev, _, autoAccept ->
                val finalDev = if (autoAccept && !dev.autoAccept) {
                    dev.copy(autoAccept = true).also { repo.upsertTrustedDevice(it) }
                } else {
                    dev
                }
                selectedDeviceId = finalDev.deviceId
                statusBanner = ""
                if (autoAccept) {
                    showToast("Paired with ${finalDev.name} (auto-accept on)")
                } else {
                    showToast("Paired with ${finalDev.name}")
                }
            },
        )
    }

    if (showTextDialog) {
        SendTextModal(
            target = targetDevice,
            onDismiss = { showTextDialog = false },
            onSend = { text ->
                val peer = targetDevice ?: return@SendTextModal
                scope.launch(Dispatchers.IO) {
                    runCatching { client.sendText(text, peer) }
                        .onFailure { err -> withContext(Dispatchers.Main) { statusBanner = err.message ?: "Failed" } }
                }
            },
        )
    }

    if (showSettingsDialog) {
        SettingsModal(
            settings = settings,
            identity = identity,
            relayConnected = relayConnected,
            auditLogs = auditLogs,
            automationRules = automationRules,
            automationRuns = automationRuns,
            onToggleRule = { id, en -> repo.toggleAutomationRule(id, en) },
            onDeleteRule = { id -> repo.deleteAutomationRule(id) },
            onSaveRule = { r -> repo.saveAutomationRule(r) },
            onRespondRun = { id, ok -> repo.respondAutomationRun(id, ok) },
            onDismiss = { showSettingsDialog = false },
            onSave = { next ->
                repo.updateSettings(next)
                relayManager.configure(next.remoteRelayEnabled, next.relayServerUrl)
                showToast("Settings saved")
            },
        )
    }

    if (incomingApproval != null) {
        IncomingApprovalModal(
            transfer = incomingApproval,
            onRespond = { accept, chosenPolicy, alwaysAccept ->
                if (accept && alwaysAccept) {
                    val dev = trustedDevices.firstOrNull { it.deviceId == incomingApproval.peerDeviceId }
                    if (dev != null && !dev.autoAccept) {
                        repo.upsertTrustedDevice(dev.copy(autoAccept = true))
                        showToast("Auto-accept enabled for ${dev.name}")
                    }
                }
                val updated = incomingApproval.copy(
                    status = if (accept) "in_progress" else "rejected",
                    conflictPolicy = chosenPolicy,
                )
                repo.upsertTransfer(updated)
                repo.recordAuditLog(
                    eventType = if (accept) "transfer_accepted" else "transfer_rejected",
                    actorDeviceId = incomingApproval.peerDeviceId,
                    summary = "${if (accept) "Accepted" else "Rejected"} transfer ${incomingApproval.id} ($chosenPolicy)",
                    severity = if (accept) "info" else "warning",
                )
                onClearIncomingApproval()
            },
        )
    }

    if (showSearchDialog) {
        UniversalSearchModal(
            onQuery = { q, src -> repo.searchUniversal(q, src) },
            onSelectHit = { hit ->
                when (hit.sourceType) {
                    "inbox" -> activeTab = 1
                    "transfer" -> activeTab = 2
                    "clipboard" -> activeTab = 3
                    "device" -> activeTab = 4
                    else -> activeTab = 0
                }
            },
            onDismiss = { showSearchDialog = false },
        )
    }

    if (showHandoffDialog) {
        SendHandoffModal(
            target = targetDevice,
            initialUrl = if (pendingSharedText.trim().startsWith("http://") || pendingSharedText.trim().startsWith("https://")) pendingSharedText.trim() else "",
            initialTitle = pendingSharedSubject,
            onDismiss = { showHandoffDialog = false },
            onSend = { title, url, excerpt, note, tags ->
                val peer = targetDevice ?: return@SendHandoffModal
                scope.launch(Dispatchers.IO) {
                    runCatching { client.sendHandoff(peer, title, url, excerpt, note, tags) }
                        .onFailure { err -> withContext(Dispatchers.Main) { statusBanner = err.message ?: "Handoff failed" } }
                }
            },
        )
    }

    if (showWebShareDialog) {
        MobileWebShareDialog(
            webShareServer = webShareServer,
            onDismiss = { showWebShareDialog = false },
        )
    }

    if (showRemoteBrowseDialog) {
        MobileRemoteBrowseDialog(
            peer = targetDevice,
            client = client,
            onDismiss = { showRemoteBrowseDialog = false },
            onPulled = { activeTab = 2 },
        )
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun HomeSection(
    identity: BridgeIdentity,
    trusted: List<TrustedDevice>,
    discovered: List<DiscoveredDevice>,
    handoffs: List<HandoffPackageRecord>,
    relayReady: Boolean,
    classifyTransport: (String) -> String,
    selectedId: String,
    pendingSharedCount: Int,
    pendingSharedText: String,
    pendingSharedSubject: String,
    onSelectDevice: (String) -> Unit,
    onPickFiles: () -> Unit,
    onPickFolder: () -> Unit,
    onScanDocument: () -> Unit,
    scanProgress: String,
    onSendText: () -> Unit,
    onOpenHandoffDialog: () -> Unit,
    onOpenWebShareDialog: () -> Unit,
    onOpenRemoteBrowseDialog: () -> Unit,
    onOpenHandoff: (HandoffPackageRecord) -> Unit,
    onSaveHandoffToInbox: (HandoffPackageRecord) -> Unit,
    onDismissHandoff: (HandoffPackageRecord) -> Unit,
    onSendShared: () -> Unit,
    onSaveSharedToInbox: () -> Unit,
    onDismissShared: () -> Unit,
    onRefreshPeers: () -> Unit,
    onPairDiscovered: (DiscoveredDevice) -> Unit,
) {
    val onlineMap = remember(discovered) { discovered.associateBy { it.deviceId } }
    val onlineCount = trusted.count { onlineMap[it.deviceId]?.online == true }
    val trustedEndpoints = remember(trusted) { trusted.map { "${it.lastIp}:${it.port}" }.toSet() }
    val unpaired = discovered.filter { d ->
        trusted.none { it.deviceId == d.deviceId } && "${d.host}:${d.port}" !in trustedEndpoints
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState()),
        verticalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        Text("Everything, connected.", fontSize = 22.sp, fontWeight = FontWeight.SemiBold, color = BridgeColors.TextPrimary)
        Text("Send files. Share text. Connect your devices. Privately.", fontSize = 13.sp, color = BridgeColors.TextSecondary)

        if (pendingSharedCount > 0 || pendingSharedText.isNotBlank()) {
            Surface(
                color = BridgeColors.Elevated,
                shape = RoundedCornerShape(8.dp),
                border = BorderStroke(1.dp, BridgeColors.Success.copy(alpha = 0.6f)),
                modifier = Modifier.fillMaxWidth(),
            ) {
                Column(modifier = Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(
                        text = if (pendingSharedCount > 0) "Ready to share $pendingSharedCount item(s)" else (pendingSharedSubject.ifBlank { "Ready to share text" }),
                        fontSize = 13.sp,
                        fontWeight = FontWeight.SemiBold,
                        color = BridgeColors.TextPrimary,
                    )
                    if (pendingSharedText.isNotBlank()) {
                        Text(
                            text = pendingSharedText.take(120),
                            fontSize = 12.sp,
                            color = BridgeColors.TextSecondary,
                            maxLines = 2,
                        )
                    }
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        Button(
                            onClick = onSendShared,
                            shape = RoundedCornerShape(8.dp),
                            colors = ButtonDefaults.buttonColors(containerColor = BridgeColors.TextPrimary, contentColor = BridgeColors.Background),
                        ) {
                            Text("Send to Selected", fontSize = 12.sp, fontWeight = FontWeight.SemiBold, maxLines = 1, softWrap = false)
                        }
                        if (pendingSharedText.isNotBlank()) {
                            OutlinedButton(
                                onClick = onSaveSharedToInbox,
                                shape = RoundedCornerShape(8.dp),
                                border = BorderStroke(1.dp, BridgeColors.Border),
                            ) {
                                Text("Save to Inbox", fontSize = 12.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false)
                            }
                        }
                        OutlinedButton(
                            onClick = onDismissShared,
                            shape = RoundedCornerShape(8.dp),
                            border = BorderStroke(1.dp, BridgeColors.Border),
                        ) {
                            Text("Dismiss", fontSize = 12.sp, color = BridgeColors.TextSecondary, maxLines = 1, softWrap = false)
                        }
                    }
                }
            }
        }

        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Box(
                    modifier = Modifier
                        .size(8.dp)
                        .clip(CircleShape)
                        .background(if (onlineCount > 0) BridgeColors.Success else BridgeColors.TextSecondary),
                )
                Text("YOUR DEVICES · $onlineCount connected", fontSize = 11.sp, letterSpacing = 0.8.sp, color = BridgeColors.TextSecondary)
            }
            IconButton(
                onClick = onRefreshPeers,
                modifier = Modifier.size(28.dp),
            ) {
                Icon(
                    Icons.Outlined.Refresh,
                    contentDescription = "Refresh device status",
                    tint = BridgeColors.TextSecondary,
                    modifier = Modifier.size(16.dp),
                )
            }
        }

        if (trusted.isEmpty() && unpaired.isEmpty()) {
            Surface(
                color = BridgeColors.Surface,
                shape = RoundedCornerShape(8.dp),
                border = BorderStroke(1.dp, BridgeColors.Border),
                modifier = Modifier.fillMaxWidth(),
            ) {
                Text(
                    "No paired devices yet. Tap Pair above to scan your MacBook's QR code or enter its LAN IP.",
                    fontSize = 12.sp,
                    color = BridgeColors.TextSecondary,
                    modifier = Modifier.padding(16.dp),
                )
            }
        } else {
            trusted.forEach { dev ->
                val isSelected = dev.deviceId == selectedId
                val online = onlineMap[dev.deviceId]?.online == true
                Surface(
                    color = if (isSelected) BridgeColors.Elevated else BridgeColors.Surface,
                    shape = RoundedCornerShape(8.dp),
                    border = BorderStroke(1.dp, if (isSelected) BridgeColors.TextPrimary else BridgeColors.Border),
                    modifier = Modifier
                        .fillMaxWidth()
                        .clickable { onSelectDevice(dev.deviceId) },
                ) {
                    Row(
                        modifier = Modifier.padding(14.dp),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Column {
                            Text(dev.name, fontSize = 14.sp, fontWeight = FontWeight.Medium, color = BridgeColors.TextPrimary)
                            val pathLabel = when {
                                online -> classifyTransport(dev.lastIp)
                                relayReady -> "Relay Ready"
                                else -> "Saved"
                            }
                            val livePeer = onlineMap[dev.deviceId]
                            val batteryLabel = livePeer?.batteryLevel?.let { lvl ->
                                " · $lvl%${if (livePeer.charging == true) " ⚡" else ""}"
                            }.orEmpty()
                            Text("${if (online) "Online ($pathLabel)" else pathLabel} · ${dev.os} · ${dev.lastIp.ifBlank { "relay" }}$batteryLabel", fontSize = 11.sp, color = BridgeColors.TextSecondary)
                        }
                        Text(
                            if (isSelected) "Selected" else "Select",
                            fontSize = 11.sp,
                            color = if (isSelected) BridgeColors.Success else BridgeColors.TextSecondary,
                        )
                    }
                }
            }

            unpaired.forEach { peer ->
                Surface(
                    color = BridgeColors.Surface,
                    shape = RoundedCornerShape(8.dp),
                    border = BorderStroke(1.dp, BridgeColors.Border),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Row(
                        modifier = Modifier.padding(14.dp),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Column {
                            Text(peer.name, fontSize = 14.sp, fontWeight = FontWeight.Medium, color = BridgeColors.TextPrimary)
                            Text("Nearby (${peer.os}) · ${peer.host}:${peer.port}", fontSize = 11.sp, color = BridgeColors.Warning)
                        }
                        OutlinedButton(onClick = { onPairDiscovered(peer) }, border = BorderStroke(1.dp, BridgeColors.Border)) {
                            Text("Pair", fontSize = 12.sp, color = BridgeColors.TextPrimary)
                        }
                    }
                }
            }
        }

        Surface(
            color = BridgeColors.Surface,
            shape = RoundedCornerShape(8.dp),
            border = BorderStroke(1.dp, BridgeColors.Border),
            modifier = Modifier.fillMaxWidth(),
        ) {
            Column(
                modifier = Modifier.padding(20.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Text("Send to selected device", fontSize = 14.sp, fontWeight = FontWeight.Medium, color = BridgeColors.TextPrimary)
                Text("Files, photos, documents or text · SHA-256 verified", fontSize = 12.sp, color = BridgeColors.TextSecondary)
                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.CenterHorizontally),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Button(
                        onClick = onPickFiles,
                        shape = RoundedCornerShape(8.dp),
                        colors = ButtonDefaults.buttonColors(containerColor = BridgeColors.TextPrimary, contentColor = BridgeColors.Background),
                    ) {
                        Icon(Icons.Outlined.UploadFile, contentDescription = null, modifier = Modifier.size(16.dp))
                        Spacer(Modifier.width(6.dp))
                        Text("Select Files", fontSize = 12.sp, fontWeight = FontWeight.SemiBold, maxLines = 1, softWrap = false)
                    }
                    OutlinedButton(
                        onClick = onScanDocument,
                        enabled = scanProgress.isBlank(),
                        shape = RoundedCornerShape(8.dp),
                        border = BorderStroke(1.dp, BridgeColors.Border),
                    ) {
                        Icon(Icons.Outlined.DocumentScanner, contentDescription = null, modifier = Modifier.size(16.dp), tint = BridgeColors.TextPrimary)
                        Spacer(Modifier.width(6.dp))
                        Text("Scan Document", fontSize = 12.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false)
                    }
                    OutlinedButton(
                        onClick = onPickFolder,
                        shape = RoundedCornerShape(8.dp),
                        border = BorderStroke(1.dp, BridgeColors.Border),
                    ) {
                        Icon(Icons.Outlined.FolderOpen, contentDescription = null, modifier = Modifier.size(16.dp), tint = BridgeColors.TextPrimary)
                        Spacer(Modifier.width(6.dp))
                        Text("Select Folder", fontSize = 12.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false)
                    }
                    OutlinedButton(
                        onClick = onSendText,
                        shape = RoundedCornerShape(8.dp),
                        border = BorderStroke(1.dp, BridgeColors.Border),
                    ) {
                        Icon(Icons.AutoMirrored.Outlined.Send, contentDescription = null, modifier = Modifier.size(16.dp), tint = BridgeColors.TextPrimary)
                        Spacer(Modifier.width(6.dp))
                        Text("Send Text", fontSize = 12.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false)
                    }
                    OutlinedButton(
                        onClick = onOpenHandoffDialog,
                        shape = RoundedCornerShape(8.dp),
                        border = BorderStroke(1.dp, BridgeColors.Border),
                    ) {
                        Icon(Icons.AutoMirrored.Outlined.OpenInNew, contentDescription = null, modifier = Modifier.size(16.dp), tint = BridgeColors.TextPrimary)
                        Spacer(Modifier.width(6.dp))
                        Text("Handoff", fontSize = 12.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false)
                    }
                    OutlinedButton(
                        onClick = onOpenRemoteBrowseDialog,
                        shape = RoundedCornerShape(8.dp),
                        border = BorderStroke(1.dp, BridgeColors.Border),
                    ) {
                        Icon(Icons.Outlined.FolderShared, contentDescription = null, modifier = Modifier.size(16.dp), tint = BridgeColors.TextPrimary)
                        Spacer(Modifier.width(6.dp))
                        Text("Remote Files", fontSize = 12.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false)
                    }
                    OutlinedButton(
                        onClick = onOpenWebShareDialog,
                        shape = RoundedCornerShape(8.dp),
                        border = BorderStroke(1.dp, BridgeColors.Border),
                    ) {
                        Icon(Icons.Outlined.QrCode, contentDescription = null, modifier = Modifier.size(16.dp), tint = BridgeColors.TextPrimary)
                        Spacer(Modifier.width(6.dp))
                        Text("QR Share", fontSize = 12.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false)
                    }
                }
                if (scanProgress.isNotBlank()) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        CircularProgressIndicator(modifier = Modifier.size(14.dp), strokeWidth = 1.5.dp, color = BridgeColors.TextSecondary)
                        Text(scanProgress, fontSize = 12.sp, color = BridgeColors.TextSecondary)
                    }
                } else {
                    Text("Scans are cropped and read on this phone, then sent as a searchable PDF.", fontSize = 11.sp, color = BridgeColors.TextSecondary)
                }
            }
        }

        if (handoffs.isNotEmpty()) {
            Text("ACTIVE HANDOFFS", fontSize = 11.sp, letterSpacing = 0.8.sp, color = BridgeColors.TextSecondary)
            handoffs.take(3).forEach { h ->
                Surface(
                    color = BridgeColors.Surface,
                    shape = RoundedCornerShape(8.dp),
                    border = BorderStroke(1.dp, BridgeColors.Border),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(modifier = Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                            Text(h.title, fontSize = 13.sp, fontWeight = FontWeight.Medium, color = BridgeColors.TextPrimary, maxLines = 1, modifier = Modifier.weight(1f))
                            Text(h.direction.uppercase(), fontSize = 10.sp, color = if (h.direction == "receive") BridgeColors.Success else BridgeColors.TextSecondary)
                        }
                        if (h.url.isNotBlank()) {
                            Text(h.url, fontFamily = BridgeFontMono, fontSize = 11.sp, color = BridgeColors.TextSecondary, maxLines = 1)
                        }
                        if (h.note.isNotBlank()) {
                            Text(h.note, fontSize = 11.sp, color = BridgeColors.TextPrimary, maxLines = 2)
                        }
                        FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                            if (h.url.isNotBlank()) {
                                OutlinedButton(
                                    onClick = { onOpenHandoff(h) },
                                    shape = RoundedCornerShape(6.dp),
                                    border = BorderStroke(1.dp, BridgeColors.Border),
                                    contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                                ) { Text("Open Link", fontSize = 11.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false) }
                            }
                            OutlinedButton(
                                onClick = { onSaveHandoffToInbox(h) },
                                shape = RoundedCornerShape(6.dp),
                                border = BorderStroke(1.dp, BridgeColors.Border),
                                contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                            ) { Text("Save to Inbox", fontSize = 11.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false) }
                            OutlinedButton(
                                onClick = { onDismissHandoff(h) },
                                shape = RoundedCornerShape(6.dp),
                                border = BorderStroke(1.dp, BridgeColors.Border),
                                contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                            ) { Text("Dismiss", fontSize = 11.sp, color = BridgeColors.TextSecondary, maxLines = 1, softWrap = false) }
                        }
                    }
                }
            }
        }

        Text(
            "Private by design · No cloud required · ${identity.shortFingerprint()}",
            fontFamily = BridgeFontMono,
            fontSize = 11.sp,
            color = BridgeColors.TextSecondary,
        )
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun InboxSection(
    items: List<InboxItemRecord>,
    deviceName: String,
    detectEntities: (InboxItemRecord) -> BridgeRepository.LocalEntities,
    onCreateNote: (String, String, List<String>) -> Unit,
    onTogglePin: (InboxItemRecord) -> Unit,
    onToggleArchive: (InboxItemRecord) -> Unit,
    onUpdateTags: (InboxItemRecord, List<String>) -> Unit,
    onTrash: (InboxItemRecord) -> Unit,
    onRestore: (InboxItemRecord) -> Unit,
    onEmptyTrash: () -> Unit,
    onCopy: (String) -> Unit,
    onOpenUrl: (String) -> Unit,
    onOpenLocalFile: (String, String) -> Unit,
    onShareLocalFile: (String, String) -> Unit,
    onShareText: (String, String) -> Unit,
) {
    var viewMode by remember { mutableStateOf("all") }
    var query by remember { mutableStateOf("") }
    var showNewNote by remember { mutableStateOf(false) }
    var selectedItem by remember { mutableStateOf<InboxItemRecord?>(null) }

    val filtered = remember(items, viewMode, query) {
        val needle = query.trim().lowercase()
        items.filter { item ->
            val inView = when (viewMode) {
                "trash" -> item.deletedAt > 0L
                "archived" -> item.deletedAt == 0L && item.archived
                "pinned" -> item.deletedAt == 0L && item.pinned
                else -> item.deletedAt == 0L && !item.archived
            }
            if (!inView) return@filter false
            if (needle.isBlank()) return@filter true
            val hay = "${item.title}\n${item.body}\n${item.relPath}\n${item.sourceDeviceName}\n${item.tags.joinToString(" ")}".lowercase()
            needle in hay
        }
    }

    val fmt = remember { SimpleDateFormat("MM-dd HH:mm", Locale.US) }

    Column(modifier = Modifier.fillMaxSize(), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
            Text("Inbox", fontSize = 18.sp, fontWeight = FontWeight.SemiBold, color = BridgeColors.TextPrimary)
            if (viewMode == "trash") {
                OutlinedButton(
                    onClick = onEmptyTrash,
                    shape = RoundedCornerShape(8.dp),
                    border = BorderStroke(1.dp, BridgeColors.Danger.copy(alpha = 0.6f)),
                    contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                ) {
                    Text("Empty Trash", fontSize = 11.sp, color = BridgeColors.Danger, maxLines = 1, softWrap = false)
                }
            } else {
                Button(
                    onClick = { showNewNote = true },
                    shape = RoundedCornerShape(8.dp),
                    colors = ButtonDefaults.buttonColors(containerColor = BridgeColors.TextPrimary, contentColor = BridgeColors.Background),
                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 4.dp),
                ) {
                    Text("+ Note", fontSize = 11.sp, fontWeight = FontWeight.SemiBold, maxLines = 1, softWrap = false)
                }
            }
        }

        OutlinedTextField(
            value = query,
            onValueChange = { query = it },
            placeholder = { Text("Search inbox items or #tags...", fontSize = 12.sp) },
            singleLine = true,
            modifier = Modifier.fillMaxWidth(),
        )

        FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            listOf("all" to "All", "pinned" to "Pinned", "archived" to "Archived", "trash" to "Trash").forEach { (id, label) ->
                val selected = viewMode == id
                Surface(
                    onClick = { viewMode = id },
                    color = if (selected) BridgeColors.Elevated else BridgeColors.Surface,
                    shape = RoundedCornerShape(6.dp),
                    border = BorderStroke(1.dp, if (selected) BridgeColors.TextPrimary else BridgeColors.Border),
                ) {
                    Text(
                        text = label,
                        fontSize = 11.sp,
                        color = if (selected) BridgeColors.TextPrimary else BridgeColors.TextSecondary,
                        modifier = Modifier.padding(horizontal = 10.dp, vertical = 5.dp),
                        maxLines = 1,
                        softWrap = false,
                    )
                }
            }
        }

        if (filtered.isEmpty()) {
            Surface(color = BridgeColors.Surface, shape = RoundedCornerShape(8.dp), border = BorderStroke(1.dp, BridgeColors.Border), modifier = Modifier.fillMaxWidth()) {
                Text(
                    text = if (viewMode == "trash") "Trash is empty." else "No inbox items yet. Received files, links, notes, and clips appear here.",
                    fontSize = 12.sp,
                    color = BridgeColors.TextSecondary,
                    modifier = Modifier.padding(16.dp),
                )
            }
        } else {
            LazyColumn(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                items(filtered, key = { it.id }) { item ->
                    val trimmedBody = item.body.trim()
                    val isHttpUrl = trimmedBody.startsWith("http://") || trimmedBody.startsWith("https://")
                    val metaParts = buildList {
                        add(item.kind.uppercase())
                        add(item.sourceDeviceName.ifBlank { deviceName })
                        if (item.localPath.isNotBlank() && item.sizeBytes > 0L) {
                            add(formatBytes(item.sizeBytes))
                        }
                        add(fmt.format(Date(item.updatedAt)))
                    }
                    val ctx = LocalContext.current
                    val thumbnail by produceState<ImageBitmap?>(initialValue = null, item.localPath) {
                        value = if (item.localPath.isNotBlank()) {
                            withContext(Dispatchers.IO) {
                                FileOpener.loadThumbnailBitmap(ctx, item.localPath, item.title)?.asImageBitmap()
                            }
                        } else {
                            null
                        }
                    }
                    val badgeIcon = when {
                        item.title.endsWith(".pdf", ignoreCase = true) || item.relPath.endsWith(".pdf", ignoreCase = true) -> Icons.Outlined.PictureAsPdf
                        item.kind == "image" -> Icons.Outlined.Image
                        item.kind == "url" || isHttpUrl -> Icons.Outlined.Link
                        item.kind == "clipboard" -> Icons.Outlined.ContentCopy
                        item.localPath.isNotBlank() -> Icons.Outlined.Description
                        else -> Icons.AutoMirrored.Outlined.Notes
                    }
                    Surface(
                        onClick = { selectedItem = item },
                        color = BridgeColors.Surface,
                        shape = RoundedCornerShape(10.dp),
                        border = BorderStroke(1.dp, BridgeColors.Border),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Column(modifier = Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.spacedBy(10.dp),
                                verticalAlignment = Alignment.Top,
                            ) {
                                Surface(
                                    shape = RoundedCornerShape(8.dp),
                                    color = BridgeColors.Elevated,
                                    border = BorderStroke(1.dp, BridgeColors.Border),
                                    modifier = Modifier.size(40.dp),
                                ) {
                                    val thumb = thumbnail
                                    if (thumb != null) {
                                        Image(
                                            bitmap = thumb,
                                            contentDescription = item.title,
                                            contentScale = ContentScale.Crop,
                                            modifier = Modifier.fillMaxSize(),
                                        )
                                    } else {
                                        Box(contentAlignment = Alignment.Center) {
                                            Icon(
                                                badgeIcon,
                                                contentDescription = null,
                                                tint = BridgeColors.TextSecondary,
                                                modifier = Modifier.size(18.dp),
                                            )
                                        }
                                    }
                                }
                                Column(
                                    modifier = Modifier.weight(1f),
                                    verticalArrangement = Arrangement.spacedBy(3.dp),
                                ) {
                                    Row(
                                        modifier = Modifier.fillMaxWidth(),
                                        horizontalArrangement = Arrangement.SpaceBetween,
                                        verticalAlignment = Alignment.CenterVertically,
                                    ) {
                                        Text(
                                            item.title,
                                            fontSize = 13.sp,
                                            fontWeight = FontWeight.SemiBold,
                                            color = BridgeColors.TextPrimary,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                            modifier = Modifier.weight(1f).padding(end = 8.dp),
                                        )
                                        if (item.pinned) {
                                            Text("PINNED", fontSize = 10.sp, fontWeight = FontWeight.Medium, color = BridgeColors.Warning)
                                        }
                                    }
                                    Text(
                                        metaParts.joinToString(" · "),
                                        fontSize = 11.sp,
                                        color = BridgeColors.TextSecondary,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                    if (trimmedBody.isNotEmpty()) {
                                        Text(
                                            trimmedBody,
                                            fontSize = 12.sp,
                                            color = BridgeColors.TextSecondary,
                                            lineHeight = 16.sp,
                                            maxLines = 2,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    }
                                    if (item.tags.isNotEmpty()) {
                                        Text(
                                            item.tags.joinToString(" ") { "#$it" },
                                            fontSize = 10.sp,
                                            color = BridgeColors.Success,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    }
                                }
                            }
                            if (item.localPath.isNotBlank() || trimmedBody.isNotEmpty()) {
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.spacedBy(6.dp, Alignment.End),
                                    verticalAlignment = Alignment.CenterVertically,
                                ) {
                                    if (item.localPath.isNotBlank()) {
                                        OutlinedButton(
                                            onClick = { onShareLocalFile(item.localPath, item.title) },
                                            shape = RoundedCornerShape(6.dp),
                                            border = BorderStroke(1.dp, BridgeColors.Border),
                                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                                            modifier = Modifier.height(32.dp),
                                        ) {
                                            Icon(Icons.Outlined.Share, contentDescription = null, modifier = Modifier.size(13.dp), tint = BridgeColors.TextPrimary)
                                            Spacer(Modifier.width(4.dp))
                                            Text("Share", fontSize = 11.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false)
                                        }
                                        OutlinedButton(
                                            onClick = { onOpenLocalFile(item.localPath, item.title) },
                                            shape = RoundedCornerShape(6.dp),
                                            border = BorderStroke(1.dp, BridgeColors.Border),
                                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                                            modifier = Modifier.height(32.dp),
                                        ) {
                                            Icon(Icons.AutoMirrored.Outlined.OpenInNew, contentDescription = null, modifier = Modifier.size(13.dp), tint = BridgeColors.TextPrimary)
                                            Spacer(Modifier.width(4.dp))
                                            Text("Open", fontSize = 11.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false)
                                        }
                                    } else if (isHttpUrl) {
                                        OutlinedButton(
                                            onClick = { onShareText(trimmedBody, item.title) },
                                            shape = RoundedCornerShape(6.dp),
                                            border = BorderStroke(1.dp, BridgeColors.Border),
                                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                                            modifier = Modifier.height(32.dp),
                                        ) {
                                            Icon(Icons.Outlined.Share, contentDescription = null, modifier = Modifier.size(13.dp), tint = BridgeColors.TextPrimary)
                                            Spacer(Modifier.width(4.dp))
                                            Text("Share", fontSize = 11.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false)
                                        }
                                        OutlinedButton(
                                            onClick = { onCopy(trimmedBody) },
                                            shape = RoundedCornerShape(6.dp),
                                            border = BorderStroke(1.dp, BridgeColors.Border),
                                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                                            modifier = Modifier.height(32.dp),
                                        ) {
                                            Text("Copy", fontSize = 11.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false)
                                        }
                                        OutlinedButton(
                                            onClick = { onOpenUrl(trimmedBody) },
                                            shape = RoundedCornerShape(6.dp),
                                            border = BorderStroke(1.dp, BridgeColors.Border),
                                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                                            modifier = Modifier.height(32.dp),
                                        ) {
                                            Icon(Icons.AutoMirrored.Outlined.OpenInNew, contentDescription = null, modifier = Modifier.size(13.dp), tint = BridgeColors.TextPrimary)
                                            Spacer(Modifier.width(4.dp))
                                            Text("Open", fontSize = 11.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false)
                                        }
                                    } else {
                                        OutlinedButton(
                                            onClick = { onShareText(item.body, item.title) },
                                            shape = RoundedCornerShape(6.dp),
                                            border = BorderStroke(1.dp, BridgeColors.Border),
                                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                                            modifier = Modifier.height(32.dp),
                                        ) {
                                            Icon(Icons.Outlined.Share, contentDescription = null, modifier = Modifier.size(13.dp), tint = BridgeColors.TextPrimary)
                                            Spacer(Modifier.width(4.dp))
                                            Text("Share", fontSize = 11.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false)
                                        }
                                        OutlinedButton(
                                            onClick = { onCopy(item.body) },
                                            shape = RoundedCornerShape(6.dp),
                                            border = BorderStroke(1.dp, BridgeColors.Border),
                                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                                            modifier = Modifier.height(32.dp),
                                        ) {
                                            Text("Copy", fontSize = 11.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false)
                                        }
                                        OutlinedButton(
                                            onClick = { selectedItem = item },
                                            shape = RoundedCornerShape(6.dp),
                                            border = BorderStroke(1.dp, BridgeColors.Border),
                                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                                            modifier = Modifier.height(32.dp),
                                        ) {
                                            Icon(Icons.AutoMirrored.Outlined.OpenInNew, contentDescription = null, modifier = Modifier.size(13.dp), tint = BridgeColors.TextPrimary)
                                            Spacer(Modifier.width(4.dp))
                                            Text("Open", fontSize = 11.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false)
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
    }

    if (showNewNote) {
        var title by remember { mutableStateOf("") }
        var body by remember { mutableStateOf("") }
        var tagsRaw by remember { mutableStateOf("") }
        BridgeModalDialog(
            title = "New Inbox Note",
            subtitle = "Saved locally and indexed for Universal Search",
            onDismiss = { showNewNote = false },
            footer = {
                TextButton(onClick = { showNewNote = false }) { Text("Cancel", color = BridgeColors.TextSecondary) }
                Button(
                    onClick = {
                        if (body.isNotBlank() || title.isNotBlank()) {
                            onCreateNote(title, body, tagsRaw.split(',').map { it.trim() }.filter { it.isNotBlank() })
                            showNewNote = false
                        }
                    },
                    shape = RoundedCornerShape(8.dp),
                    colors = ButtonDefaults.buttonColors(containerColor = BridgeColors.TextPrimary, contentColor = BridgeColors.Background),
                ) { Text("Save", fontWeight = FontWeight.SemiBold) }
            },
        ) {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                OutlinedTextField(value = title, onValueChange = { title = it }, label = { Text("Title (optional)") }, singleLine = true, modifier = Modifier.fillMaxWidth(), shape = RoundedCornerShape(10.dp))
                OutlinedTextField(value = body, onValueChange = { body = it }, label = { Text("Note or URL") }, minLines = 3, modifier = Modifier.fillMaxWidth(), shape = RoundedCornerShape(10.dp))
                OutlinedTextField(value = tagsRaw, onValueChange = { tagsRaw = it }, label = { Text("Tags (comma separated)") }, singleLine = true, modifier = Modifier.fillMaxWidth(), shape = RoundedCornerShape(10.dp))
            }
        }
    }

    selectedItem?.let { current ->
        val latest = items.firstOrNull { it.id == current.id } ?: current
        var tagInput by remember(latest.id, latest.tags) { mutableStateOf(latest.tags.joinToString(", ")) }
        BridgeModalDialog(
            title = latest.title,
            subtitle = "${latest.kind.uppercase()} · ${latest.sourceDeviceName.ifBlank { deviceName }}",
            onDismiss = { selectedItem = null },
            footer = {
                TextButton(onClick = { selectedItem = null }) { Text("Close", color = BridgeColors.TextSecondary) }
                Button(
                    onClick = {
                        onUpdateTags(latest, tagInput.split(',').map { it.trim() }.filter { it.isNotBlank() })
                        selectedItem = null
                    },
                    shape = RoundedCornerShape(8.dp),
                    colors = ButtonDefaults.buttonColors(containerColor = BridgeColors.TextPrimary, contentColor = BridgeColors.Background),
                ) { Text("Done", fontWeight = FontWeight.SemiBold) }
            },
        ) {
            Column(modifier = Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                if (latest.localPath.isNotBlank()) {
                    Surface(color = BridgeColors.Background, shape = RoundedCornerShape(8.dp), border = BorderStroke(1.dp, BridgeColors.Border), modifier = Modifier.fillMaxWidth()) {
                        Text("Saved: ${latest.localPath} (${formatBytes(latest.sizeBytes)})", fontSize = 11.sp, color = BridgeColors.TextPrimary, modifier = Modifier.padding(10.dp))
                    }
                }
                if (latest.body.isNotBlank()) {
                    if (latest.localPath.isNotBlank()) {
                        SettingsSectionLabel("Recognised Text (OCR)")
                    }
                    Surface(color = BridgeColors.Background, shape = RoundedCornerShape(8.dp), border = BorderStroke(1.dp, BridgeColors.Border), modifier = Modifier.fillMaxWidth()) {
                        Text(latest.body, fontSize = 12.sp, color = BridgeColors.TextPrimary, lineHeight = 18.sp, modifier = Modifier.padding(12.dp))
                    }
                }
                val detected = remember(latest.id, latest.body) { detectEntities(latest) }
                val newTags = detected.suggestedTags.filter { it !in latest.tags }
                if (detected.emails.isNotEmpty() || detected.phones.isNotEmpty() || detected.dates.isNotEmpty() || newTags.isNotEmpty()) {
                    SettingsSectionLabel("Detected Locally")
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        detected.emails.forEach { em ->
                            Surface(onClick = { onCopy(em) }, color = BridgeColors.Background, shape = RoundedCornerShape(6.dp), border = BorderStroke(1.dp, BridgeColors.Border)) {
                                Text(em, fontSize = 10.sp, color = BridgeColors.TextPrimary, modifier = Modifier.padding(horizontal = 8.dp, vertical = 4.dp))
                            }
                        }
                        detected.phones.forEach { ph ->
                            Surface(onClick = { onCopy(ph) }, color = BridgeColors.Background, shape = RoundedCornerShape(6.dp), border = BorderStroke(1.dp, BridgeColors.Border)) {
                                Text(ph, fontSize = 10.sp, color = BridgeColors.TextPrimary, modifier = Modifier.padding(horizontal = 8.dp, vertical = 4.dp))
                            }
                        }
                        newTags.forEach { tag ->
                            Surface(
                                onClick = {
                                    onUpdateTags(latest, latest.tags + tag)
                                    tagInput = (latest.tags + tag).joinToString(", ")
                                },
                                color = BridgeColors.Background,
                                shape = RoundedCornerShape(6.dp),
                                border = BorderStroke(1.dp, BridgeColors.Success.copy(alpha = 0.6f)),
                            ) {
                                Text("+ #$tag", fontSize = 10.sp, color = BridgeColors.Success, modifier = Modifier.padding(horizontal = 8.dp, vertical = 4.dp))
                            }
                        }
                    }
                }
                OutlinedTextField(
                    value = tagInput,
                    onValueChange = { tagInput = it },
                    label = { Text("Tags (comma separated)") },
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth(),
                    shape = RoundedCornerShape(10.dp),
                )
                FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    OutlinedButton(
                        onClick = { onCopy(latest.body.ifBlank { latest.localPath.ifBlank { latest.title } }) },
                        shape = RoundedCornerShape(8.dp),
                        border = BorderStroke(1.dp, BridgeColors.Border),
                    ) { Text("Copy", fontSize = 11.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false) }
                    if (latest.localPath.isNotBlank()) {
                        OutlinedButton(
                            onClick = { onOpenLocalFile(latest.localPath, latest.title) },
                            shape = RoundedCornerShape(8.dp),
                            border = BorderStroke(1.dp, BridgeColors.Border),
                        ) { Text("Open File", fontSize = 11.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false) }
                        OutlinedButton(
                            onClick = { onShareLocalFile(latest.localPath, latest.title) },
                            shape = RoundedCornerShape(8.dp),
                            border = BorderStroke(1.dp, BridgeColors.Border),
                        ) { Text("Share", fontSize = 11.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false) }
                    } else if (latest.body.isNotBlank()) {
                        OutlinedButton(
                            onClick = { onShareText(latest.body, latest.title) },
                            shape = RoundedCornerShape(8.dp),
                            border = BorderStroke(1.dp, BridgeColors.Border),
                        ) { Text("Share", fontSize = 11.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false) }
                    }
                    val trimmedLatestBody = latest.body.trim()
                    if (trimmedLatestBody.startsWith("http://") || trimmedLatestBody.startsWith("https://")) {
                        OutlinedButton(
                            onClick = { onOpenUrl(trimmedLatestBody) },
                            shape = RoundedCornerShape(8.dp),
                            border = BorderStroke(1.dp, BridgeColors.Border),
                        ) { Text("Open Link", fontSize = 11.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false) }
                    }
                    if (latest.deletedAt == 0L) {
                        OutlinedButton(
                            onClick = { onTogglePin(latest) },
                            shape = RoundedCornerShape(8.dp),
                            border = BorderStroke(1.dp, BridgeColors.Border),
                        ) { Text(if (latest.pinned) "Unpin" else "Pin", fontSize = 11.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false) }
                        OutlinedButton(
                            onClick = { onToggleArchive(latest); selectedItem = null },
                            shape = RoundedCornerShape(8.dp),
                            border = BorderStroke(1.dp, BridgeColors.Border),
                        ) { Text(if (latest.archived) "Unarchive" else "Archive", fontSize = 11.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false) }
                        OutlinedButton(
                            onClick = { onTrash(latest); selectedItem = null },
                            shape = RoundedCornerShape(8.dp),
                            border = BorderStroke(1.dp, BridgeColors.Danger.copy(alpha = 0.6f)),
                        ) { Text("Trash", fontSize = 11.sp, color = BridgeColors.Danger, maxLines = 1, softWrap = false) }
                    } else {
                        OutlinedButton(
                            onClick = { onRestore(latest); selectedItem = null },
                            shape = RoundedCornerShape(8.dp),
                            border = BorderStroke(1.dp, BridgeColors.Border),
                        ) { Text("Restore", fontSize = 11.sp, color = BridgeColors.Success, maxLines = 1, softWrap = false) }
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun TransfersSection(
    transfers: List<TransferRecord>,
    onPause: (String) -> Unit,
    onResume: (TransferRecord) -> Unit,
    onCancel: (TransferRecord) -> Unit,
    onOpenLocalFile: (String, String) -> Unit,
    onCopyText: (String) -> Unit,
    onOpenUrl: (String) -> Unit,
) {
    var expandedId by remember { mutableStateOf<String?>(null) }

    Column(modifier = Modifier.fillMaxSize(), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
            Text("Transfers", fontSize = 18.sp, fontWeight = FontWeight.SemiBold, color = BridgeColors.TextPrimary)
            if (transfers.isNotEmpty()) {
                Text("Tap a transfer to view or open items", fontSize = 11.sp, color = BridgeColors.TextSecondary)
            }
        }
        if (transfers.isEmpty()) {
            Surface(color = BridgeColors.Surface, shape = RoundedCornerShape(8.dp), border = BorderStroke(1.dp, BridgeColors.Border), modifier = Modifier.fillMaxWidth()) {
                Text("No transfers yet. Received files are saved to Downloads/Bridge.", fontSize = 12.sp, color = BridgeColors.TextSecondary, modifier = Modifier.padding(16.dp))
            }
        } else {
            LazyColumn(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                items(transfers, key = { it.id }) { tr ->
                    val isExpanded = expandedId == tr.id
                    val pct = if (tr.totalBytes > 0) (tr.transferredBytes.toFloat() / tr.totalBytes).coerceIn(0f, 1f) else 1f
                    val pctLabel = "${(pct * 100).toInt()}%"
                    val speedLabel = if (tr.status == "in_progress" && tr.speedBytesPerSec > 0) {
                        val remBytes = (tr.totalBytes - tr.transferredBytes).coerceAtLeast(0L)
                        val etaSec = remBytes / tr.speedBytesPerSec
                        " · ${formatBytes(tr.speedBytesPerSec)}/s · ETA ${etaSec}s"
                    } else ""
                    val titleLabel = remember(tr.id, tr.items, tr.kind, tr.totalFiles) {
                        when {
                            tr.kind == "text" || tr.kind == "url" -> {
                                tr.items.firstOrNull()?.textContent
                                    ?.lineSequence()?.firstOrNull { it.isNotBlank() }
                                    ?.trim()?.take(64)
                                    ?.takeIf { it.isNotEmpty() }
                                    ?: "Shared ${tr.kind}"
                            }
                            tr.items.size == 1 -> tr.items[0].relPath.substringAfterLast('/').ifBlank { tr.items[0].relPath }
                            tr.items.size > 1 -> {
                                val first = tr.items[0].relPath.substringAfterLast('/').ifBlank { tr.items[0].relPath }
                                "$first + ${tr.items.size - 1} more"
                            }
                            else -> "${tr.totalFiles} item(s)"
                        }
                    }

                    Surface(
                        color = BridgeColors.Surface,
                        shape = RoundedCornerShape(8.dp),
                        border = BorderStroke(1.dp, if (isExpanded) BridgeColors.TextSecondary.copy(alpha = 0.6f) else BridgeColors.Border),
                        modifier = Modifier
                            .fillMaxWidth()
                            .clickable { expandedId = if (isExpanded) null else tr.id },
                    ) {
                        Column(modifier = Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                            Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                                Text(
                                    titleLabel,
                                    fontSize = 13.sp,
                                    fontWeight = FontWeight.SemiBold,
                                    color = BridgeColors.TextPrimary,
                                    maxLines = 1,
                                    modifier = Modifier.weight(1f).padding(end = 8.dp),
                                )
                                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                    Text(
                                        tr.status.uppercase(),
                                        fontSize = 11.sp,
                                        color = when (tr.status) {
                                            "completed" -> BridgeColors.Success
                                            "failed", "rejected", "cancelled" -> BridgeColors.Danger
                                            "paused", "interrupted" -> BridgeColors.Warning
                                            else -> BridgeColors.TextSecondary
                                        },
                                    )
                                    Icon(
                                        imageVector = if (isExpanded) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore,
                                        contentDescription = if (isExpanded) "Collapse" else "Expand",
                                        tint = BridgeColors.TextSecondary,
                                        modifier = Modifier.size(16.dp),
                                    )
                                }
                            }
                            Text(
                                "${if (tr.direction == "send") "To" else "From"} ${tr.peerName} · ${tr.totalFiles} item(s) · ${formatBytes(tr.transferredBytes)} / ${formatBytes(tr.totalBytes)} ($pctLabel)$speedLabel",
                                fontSize = 11.sp,
                                color = BridgeColors.TextSecondary,
                            )
                            if (tr.status != "completed" && tr.status != "cancelled" && tr.status != "rejected") {
                                LinearProgressIndicator(
                                    progress = { pct },
                                    modifier = Modifier.fillMaxWidth().height(4.dp),
                                    color = BridgeColors.Success,
                                    trackColor = BridgeColors.Elevated,
                                )
                            }
                            if (tr.errorMsg.isNotBlank()) {
                                Text(tr.errorMsg, fontSize = 11.sp, color = BridgeColors.Danger)
                            }
                            if (tr.direction == "send" && tr.status in listOf("in_progress", "pending_approval", "paused", "failed", "interrupted")) {
                                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                    if (tr.status == "in_progress" || tr.status == "pending_approval") {
                                        OutlinedButton(
                                            onClick = { onPause(tr.id) },
                                            shape = RoundedCornerShape(8.dp),
                                            border = BorderStroke(1.dp, BridgeColors.Border),
                                            contentPadding = PaddingValues(horizontal = 12.dp, vertical = 4.dp),
                                        ) {
                                            Text("Pause", fontSize = 11.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false)
                                        }
                                    }
                                    if (tr.status in listOf("paused", "failed", "interrupted")) {
                                        Button(
                                            onClick = { onResume(tr) },
                                            shape = RoundedCornerShape(8.dp),
                                            colors = ButtonDefaults.buttonColors(containerColor = BridgeColors.TextPrimary, contentColor = BridgeColors.Background),
                                            contentPadding = PaddingValues(horizontal = 12.dp, vertical = 4.dp),
                                        ) {
                                            Text("Resume", fontSize = 11.sp, fontWeight = FontWeight.SemiBold, maxLines = 1, softWrap = false)
                                        }
                                    }
                                    OutlinedButton(
                                        onClick = { onCancel(tr) },
                                        shape = RoundedCornerShape(8.dp),
                                        border = BorderStroke(1.dp, BridgeColors.Danger.copy(alpha = 0.5f)),
                                        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 4.dp),
                                    ) {
                                        Text("Cancel", fontSize = 11.sp, color = BridgeColors.Danger, maxLines = 1, softWrap = false)
                                    }
                                }
                            }

                            if (isExpanded && tr.items.isNotEmpty()) {
                                Spacer(Modifier.height(4.dp))
                                tr.items.forEach { item ->
                                    val openRef = if (tr.direction == "send") item.sourceUri else item.finalPath
                                    val isTextOnly = tr.kind == "text" || tr.kind == "url"
                                    val trimmedText = item.textContent.trim()
                                    val isHttpUrl = trimmedText.startsWith("http://") || trimmedText.startsWith("https://")

                                    Surface(
                                        color = BridgeColors.Elevated,
                                        shape = RoundedCornerShape(6.dp),
                                        border = BorderStroke(1.dp, BridgeColors.Border),
                                        modifier = Modifier.fillMaxWidth(),
                                    ) {
                                        Column(modifier = Modifier.padding(10.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                            Row(
                                                modifier = Modifier.fillMaxWidth(),
                                                horizontalArrangement = Arrangement.SpaceBetween,
                                                verticalAlignment = Alignment.CenterVertically,
                                            ) {
                                                Column(modifier = Modifier.weight(1f).padding(end = 8.dp)) {
                                                    Text(
                                                        text = if (isTextOnly) "Shared ${tr.kind.uppercase()}" else item.relPath,
                                                        fontSize = 12.sp,
                                                        fontWeight = FontWeight.Medium,
                                                        color = BridgeColors.TextPrimary,
                                                    )
                                                    Text(
                                                        text = "${formatBytes(item.sizeBytes)} · ${item.status}",
                                                        fontSize = 10.sp,
                                                        color = BridgeColors.TextSecondary,
                                                    )
                                                }
                                                if (!isTextOnly && openRef.isNotBlank()) {
                                                    OutlinedButton(
                                                        onClick = { onOpenLocalFile(openRef, item.relPath) },
                                                        shape = RoundedCornerShape(6.dp),
                                                        border = BorderStroke(1.dp, BridgeColors.Border),
                                                        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                                                    ) {
                                                        Icon(Icons.AutoMirrored.Outlined.OpenInNew, contentDescription = null, modifier = Modifier.size(13.dp), tint = BridgeColors.TextPrimary)
                                                        Spacer(Modifier.width(4.dp))
                                                        Text("Open", fontSize = 11.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false)
                                                    }
                                                }
                                            }

                                            if (trimmedText.isNotEmpty()) {
                                                if (!isTextOnly) {
                                                    Text("Recognised text (OCR)", fontSize = 10.sp, color = BridgeColors.TextSecondary)
                                                }
                                                Surface(
                                                    color = BridgeColors.Background,
                                                    shape = RoundedCornerShape(6.dp),
                                                    border = BorderStroke(1.dp, BridgeColors.Border),
                                                    modifier = Modifier.fillMaxWidth(),
                                                ) {
                                                    Text(
                                                        text = trimmedText.take(600),
                                                        fontFamily = BridgeFontMono,
                                                        fontSize = 11.sp,
                                                        color = BridgeColors.TextPrimary,
                                                        maxLines = 6,
                                                        modifier = Modifier.padding(8.dp),
                                                    )
                                                }
                                                FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                                    OutlinedButton(
                                                        onClick = { onCopyText(trimmedText) },
                                                        shape = RoundedCornerShape(6.dp),
                                                        border = BorderStroke(1.dp, BridgeColors.Border),
                                                        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                                                    ) {
                                                        Text("Copy Text", fontSize = 11.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false)
                                                    }
                                                    if (isTextOnly && isHttpUrl) {
                                                        OutlinedButton(
                                                            onClick = { onOpenUrl(trimmedText) },
                                                            shape = RoundedCornerShape(6.dp),
                                                            border = BorderStroke(1.dp, BridgeColors.Border),
                                                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                                                        ) {
                                                            Text("Open Link", fontSize = 11.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false)
                                                        }
                                                    }
                                                }
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun ClipboardSection(
    clipboardEnabled: Boolean,
    paused: Boolean,
    target: TrustedDevice?,
    items: List<ClipboardItem>,
    onTogglePause: () -> Unit,
    onPush: (String) -> Unit,
    onPushCopiedImage: () -> Unit,
    onCopy: (String) -> Unit,
) {
    val context = LocalContext.current
    val hasCopiedImage = remember(items.size, clipboardEnabled) {
        runCatching {
            val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
            val uri = cm.primaryClip?.getItemAt(0)?.uri ?: return@runCatching false
            context.contentResolver.getType(uri)?.startsWith("image/") == true
        }.getOrDefault(false)
    }
    var draft by remember { mutableStateOf("") }
    Column(modifier = Modifier.fillMaxSize(), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
            Column {
                Text("Clipboard", fontSize = 18.sp, fontWeight = FontWeight.SemiBold, color = BridgeColors.TextPrimary)
                Text(if (clipboardEnabled) "Opt-in active" else "Opt-in off (enable in Settings)", fontSize = 11.sp, color = BridgeColors.TextSecondary)
            }
            OutlinedButton(onClick = onTogglePause, border = BorderStroke(1.dp, BridgeColors.Border)) {
                Text(if (paused) "Resume" else "Pause", fontSize = 12.sp, color = BridgeColors.TextPrimary)
            }
        }

        OutlinedTextField(
            value = draft,
            onValueChange = { draft = it },
            label = { Text("Push clipboard to ${target?.name ?: "paired device"}") },
            modifier = Modifier.fillMaxWidth(),
            minLines = 2,
        )
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.End),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            if (hasCopiedImage) {
                OutlinedButton(
                    onClick = onPushCopiedImage,
                    enabled = target != null,
                    border = BorderStroke(1.dp, BridgeColors.Border),
                ) {
                    Text("Send Copied Image", fontSize = 12.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false)
                }
            }
            Button(
                onClick = {
                    if (draft.isNotBlank()) {
                        onPush(draft)
                        draft = ""
                    }
                },
                enabled = target != null && draft.isNotBlank(),
                colors = ButtonDefaults.buttonColors(containerColor = BridgeColors.TextPrimary, contentColor = BridgeColors.Background),
            ) {
                Text("Push Privately", fontSize = 12.sp, fontWeight = FontWeight.SemiBold, maxLines = 1, softWrap = false)
            }
        }

        LazyColumn(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            items(items, key = { it.id }) { item ->
                Surface(color = BridgeColors.Surface, shape = RoundedCornerShape(8.dp), border = BorderStroke(1.dp, BridgeColors.Border), modifier = Modifier.fillMaxWidth()) {
                    Column(modifier = Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                            Text("${item.contentType.uppercase()} · ${item.direction} · ${item.peerName}", fontSize = 11.sp, color = BridgeColors.TextSecondary)
                            TextButton(onClick = { onCopy(item.content) }) {
                                Text("Copy", fontSize = 11.sp, color = BridgeColors.TextPrimary)
                            }
                        }
                        Text(item.content, fontFamily = BridgeFontMono, fontSize = 12.sp, color = BridgeColors.TextPrimary)
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun DevicesSection(
    identity: BridgeIdentity,
    pending: List<PendingPairSession>,
    trusted: List<TrustedDevice>,
    discovered: List<DiscoveredDevice>,
    onConfirmPending: (String) -> Unit,
    onRejectPending: (String) -> Unit,
    onUpdateDevice: (TrustedDevice) -> Unit,
    onRevoke: (String) -> Unit,
    onPingDevice: (TrustedDevice) -> Unit,
    onPairPeer: (DiscoveredDevice) -> Unit,
) {
    val onlineMap = remember(discovered) { discovered.associateBy { it.deviceId } }
    val trustedEndpoints = remember(trusted) { trusted.map { "${it.lastIp}:${it.port}" }.toSet() }
    val nearbyUnpaired = discovered.filter { d ->
        trusted.none { it.deviceId == d.deviceId } && "${d.host}:${d.port}" !in trustedEndpoints
    }

    LazyColumn(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        item {
            Text("Devices", fontSize = 18.sp, fontWeight = FontWeight.SemiBold, color = BridgeColors.TextPrimary)
            Text("Local ID: ${identity.shortFingerprint()}", fontFamily = BridgeFontMono, fontSize = 11.sp, color = BridgeColors.TextSecondary)
        }

        items(pending, key = { it.sessionId }) { sess ->
            Surface(color = BridgeColors.Surface, shape = RoundedCornerShape(8.dp), border = BorderStroke(1.dp, BridgeColors.Warning), modifier = Modifier.fillMaxWidth()) {
                Column(modifier = Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text("Verify SAS for ${sess.peer.name}: ${sess.sas.take(3)} ${sess.sas.drop(3)}", fontSize = 14.sp, fontWeight = FontWeight.SemiBold, color = BridgeColors.TextPrimary)
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        OutlinedButton(onClick = { onRejectPending(sess.sessionId) }) {
                            Text("Reject", color = BridgeColors.Danger, maxLines = 1, softWrap = false)
                        }
                        Button(onClick = { onConfirmPending(sess.sessionId) }, colors = ButtonDefaults.buttonColors(containerColor = BridgeColors.TextPrimary, contentColor = BridgeColors.Background)) {
                            Text("Confirm & Trust", maxLines = 1, softWrap = false)
                        }
                    }
                }
            }
        }

        items(trusted, key = { it.deviceId }) { dev ->
            val livePeer = onlineMap[dev.deviceId]
            val batteryLabel = livePeer?.batteryLevel?.let { lvl ->
                " · $lvl%${if (livePeer.charging == true) " ⚡" else ""}"
            }.orEmpty()
            Surface(color = BridgeColors.Surface, shape = RoundedCornerShape(8.dp), border = BorderStroke(1.dp, BridgeColors.Border), modifier = Modifier.fillMaxWidth()) {
                Column(modifier = Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Text("${dev.name} (${dev.os})$batteryLabel", fontSize = 14.sp, fontWeight = FontWeight.Medium, color = BridgeColors.TextPrimary)
                    Text("${dev.lastIp}:${dev.port} · Pin ${dev.certSha256.take(16)}…", fontFamily = BridgeFontMono, fontSize = 11.sp, color = BridgeColors.TextSecondary)
                    FlowRow(
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        OutlinedButton(
                            onClick = { onPingDevice(dev) },
                            border = BorderStroke(1.dp, BridgeColors.Border),
                            contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                        ) {
                            Text("Ping", fontSize = 11.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false)
                        }
                        OutlinedButton(
                            onClick = { onUpdateDevice(dev.copy(autoAccept = !dev.autoAccept)) },
                            border = BorderStroke(1.dp, BridgeColors.Border),
                            contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                        ) {
                            Text("Auto-accept: ${if (dev.autoAccept) "On" else "Off"}", fontSize = 11.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false)
                        }
                        OutlinedButton(
                            onClick = { onUpdateDevice(dev.copy(allowClipboard = !dev.allowClipboard)) },
                            border = BorderStroke(1.dp, BridgeColors.Border),
                            contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                        ) {
                            Text("Clipboard: ${if (dev.allowClipboard) "On" else "Off"}", fontSize = 11.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false)
                        }
                        OutlinedButton(
                            onClick = { onRevoke(dev.deviceId) },
                            border = BorderStroke(1.dp, BridgeColors.Border),
                            contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                        ) {
                            Text("Revoke", fontSize = 11.sp, color = BridgeColors.Danger, maxLines = 1, softWrap = false)
                        }
                    }
                }
            }
        }

        items(nearbyUnpaired, key = { "disc-${it.deviceId}" }) { peer ->
            Surface(color = BridgeColors.Surface, shape = RoundedCornerShape(8.dp), border = BorderStroke(1.dp, BridgeColors.Border), modifier = Modifier.fillMaxWidth()) {
                Row(modifier = Modifier.padding(14.dp), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                    Column(modifier = Modifier.weight(1f).padding(end = 8.dp)) {
                        Text(peer.name, fontSize = 14.sp, fontWeight = FontWeight.Medium, color = BridgeColors.TextPrimary)
                        Text("${peer.host}:${peer.port}", fontSize = 11.sp, color = BridgeColors.TextSecondary)
                    }
                    Button(
                        onClick = { onPairPeer(peer) },
                        colors = ButtonDefaults.buttonColors(containerColor = BridgeColors.TextPrimary, contentColor = BridgeColors.Background),
                    ) {
                        Text("Pair", fontSize = 12.sp, maxLines = 1, softWrap = false)
                    }
                }
            }
        }
    }
}

@Composable
private fun PairDeviceModal(
    identity: BridgeIdentity,
    client: BridgeClient,
    server: BridgeHttpServer,
    settings: AppSettings,
    prefillAddr: String,
    onDismiss: () -> Unit,
    onPaired: (TrustedDevice, String, Boolean) -> Unit,
) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var mode by remember { mutableIntStateOf(if (prefillAddr.isNotBlank()) 2 else 0) }
    var uriInput by remember { mutableStateOf("") }
    var addrInput by remember { mutableStateOf(prefillAddr) }
    var pinInput by remember { mutableStateOf("") }
    var autoAcceptNewPeer by remember { mutableStateOf(true) }
    var errorMsg by remember { mutableStateOf("") }
    var pairedInfo by remember { mutableStateOf<Pair<TrustedDevice, String>?>(null) }
    var pendingManualPair by remember { mutableStateOf<Pair<TrustedDevice, String>?>(null) }
    var busy by remember { mutableStateOf(false) }

    val qrData = remember(mode) {
        val nonce = BridgeIdentity.randomNonceHex(16)
        val exp = System.currentTimeMillis() / 1000L + 300L
        server.registerSingleUseQrToken(nonce, exp)
        client.buildQrUri(server.localIpv4Endpoints(settings.listenPort), nonce, exp)
    }
    val qrBitmap = remember(qrData) { generateQrBitmap(qrData, 420) }

    var hasCameraPerm by remember {
        mutableStateOf(ContextCompat.checkSelfPermission(context, Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED)
    }
    val camPermLauncher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        hasCameraPerm = granted
    }
    LaunchedEffect(mode, hasCameraPerm) {
        if (mode == 0 && !hasCameraPerm) {
            camPermLauncher.launch(Manifest.permission.CAMERA)
        }
    }

    BridgeModalDialog(
        title = "Pair Device",
        subtitle = "Mutual TLS 1.3 · ECDSA P-256 certificate pinning",
        onDismiss = onDismiss,
        footer = {
            TextButton(onClick = onDismiss) {
                Text(if (pairedInfo != null) "Done" else "Close", color = BridgeColors.TextPrimary)
            }
        },
    ) {
        Column(modifier = Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                val success = pairedInfo
                val pending = pendingManualPair
                if (success != null) {
                    Text("Paired with ${success.first.name}", color = BridgeColors.Success, fontWeight = FontWeight.SemiBold)
                    Text("SAS Verification Code: ${success.second.take(3)} ${success.second.drop(3)}", fontFamily = BridgeFontMono, fontSize = 18.sp, color = BridgeColors.TextPrimary)
                } else if (pending != null) {
                    Text("Confirm SAS with ${pending.first.name}", color = BridgeColors.TextPrimary, fontWeight = FontWeight.SemiBold)
                    Text("Verify this 6-digit code matches the other device before trusting it:", fontSize = 12.sp, color = BridgeColors.TextSecondary)
                    Text("${pending.second.take(3)} ${pending.second.drop(3)}", fontFamily = BridgeFontMono, fontSize = 22.sp, color = BridgeColors.TextPrimary)
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
                        OutlinedButton(
                            onClick = { pendingManualPair = null },
                            modifier = Modifier.weight(1f),
                        ) {
                            Text("Cancel", color = BridgeColors.TextSecondary)
                        }
                        Button(
                            onClick = {
                                client.confirmManualPair(pending.first)
                                pairedInfo = pending
                                pendingManualPair = null
                                onPaired(pending.first, pending.second, autoAcceptNewPeer)
                            },
                            colors = ButtonDefaults.buttonColors(containerColor = BridgeColors.TextPrimary, contentColor = BridgeColors.Background),
                            modifier = Modifier.weight(1f),
                        ) {
                            Text("Trust Device")
                        }
                    }
                } else {
                    Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        listOf("Scan QR", "Show QR", "Manual IP").forEachIndexed { idx, label ->
                            FilterChip(
                                selected = mode == idx,
                                onClick = {
                                    mode = idx
                                    errorMsg = ""
                                    if (idx == 0 && !hasCameraPerm) camPermLauncher.launch(Manifest.permission.CAMERA)
                                },
                                label = { Text(label, fontSize = 11.sp) },
                            )
                        }
                    }

                    Surface(
                        color = BridgeColors.Background,
                        shape = RoundedCornerShape(10.dp),
                        border = BorderStroke(1.dp, BridgeColors.Border),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        SettingToggleRow(
                            title = "Auto-accept transfers from this device",
                            subtitle = "Skip per-file approval prompts after pairing",
                            checked = autoAcceptNewPeer,
                            onCheckedChange = { autoAcceptNewPeer = it },
                        )
                    }

                    when (mode) {
                        0 -> {
                            if (hasCameraPerm) {
                                QrCameraScanner { scannedUri ->
                                    if (!busy) {
                                        busy = true
                                        scope.launch(Dispatchers.IO) {
                                            runCatching { client.pairByQrUri(scannedUri) }
                                                .onSuccess { res ->
                                                    withContext(Dispatchers.Main) {
                                                        pairedInfo = res
                                                        onPaired(res.first, res.second, autoAcceptNewPeer)
                                                        busy = false
                                                    }
                                                }
                                                .onFailure { err ->
                                                    withContext(Dispatchers.Main) {
                                                        errorMsg = err.message ?: "Pairing failed"
                                                        busy = false
                                                    }
                                                }
                                        }
                                    }
                                }
                            } else {
                                Text("Camera permission needed to scan MacBook QR code, or paste URI below.", fontSize = 12.sp, color = BridgeColors.TextSecondary)
                            }
                            OutlinedTextField(
                                value = uriInput,
                                onValueChange = { uriInput = it },
                                label = { Text("Or paste bridge://pair URI") },
                                singleLine = true,
                                modifier = Modifier.fillMaxWidth(),
                            )
                            Button(
                                onClick = {
                                    busy = true
                                    errorMsg = ""
                                    scope.launch(Dispatchers.IO) {
                                        runCatching { client.pairByQrUri(uriInput) }
                                            .onSuccess { res ->
                                                withContext(Dispatchers.Main) {
                                                    pairedInfo = res
                                                    onPaired(res.first, res.second, autoAcceptNewPeer)
                                                    busy = false
                                                }
                                            }
                                            .onFailure { err ->
                                                withContext(Dispatchers.Main) {
                                                    errorMsg = err.message ?: "QR pairing failed"
                                                    busy = false
                                                }
                                            }
                                    }
                                },
                                enabled = !busy && uriInput.isNotBlank(),
                                colors = ButtonDefaults.buttonColors(containerColor = BridgeColors.TextPrimary, contentColor = BridgeColors.Background),
                                modifier = Modifier.fillMaxWidth(),
                            ) {
                                Text(if (busy) "Verifying…" else "Pair by URI")
                            }
                        }
                        1 -> {
                            Column(horizontalAlignment = Alignment.CenterHorizontally, modifier = Modifier.fillMaxWidth()) {
                                if (qrBitmap != null) {
                                    Image(bitmap = qrBitmap.asImageBitmap(), contentDescription = "QR Code", modifier = Modifier.size(190.dp))
                                }
                                Spacer(Modifier.height(6.dp))
                                Text(server.localIpv4Endpoints(settings.listenPort).joinToString(" · "), fontFamily = BridgeFontMono, fontSize = 11.sp, color = BridgeColors.TextSecondary)
                            }
                        }
                        else -> {
                            OutlinedTextField(
                                value = addrInput,
                                onValueChange = { addrInput = it },
                                label = { Text("MacBook IP:Port (e.g. 192.168.1.10:53317)") },
                                singleLine = true,
                                modifier = Modifier.fillMaxWidth(),
                            )
                            OutlinedTextField(
                                value = pinInput,
                                onValueChange = { pinInput = it },
                                label = { Text("Optional PIN") },
                                singleLine = true,
                                modifier = Modifier.fillMaxWidth(),
                            )
                            Button(
                                onClick = {
                                    busy = true
                                    errorMsg = ""
                                    scope.launch(Dispatchers.IO) {
                                        runCatching { client.pairManual(addrInput, pinInput) }
                                            .onSuccess { outcome ->
                                                withContext(Dispatchers.Main) {
                                                    val pair = outcome.device to outcome.sas
                                                    if (outcome.autoApproved) {
                                                        pairedInfo = pair
                                                        onPaired(outcome.device, outcome.sas, autoAcceptNewPeer)
                                                    } else {
                                                        pendingManualPair = pair
                                                    }
                                                    busy = false
                                                }
                                            }
                                            .onFailure { err ->
                                                withContext(Dispatchers.Main) {
                                                    errorMsg = err.message ?: "Manual pairing failed"
                                                    busy = false
                                                }
                                            }
                                    }
                                },
                                enabled = !busy && addrInput.isNotBlank(),
                                colors = ButtonDefaults.buttonColors(containerColor = BridgeColors.TextPrimary, contentColor = BridgeColors.Background),
                                modifier = Modifier.fillMaxWidth(),
                            ) {
                                Text(if (busy) "Handshaking…" else "Send Pairing Request")
                            }
                        }
                    }

                    if (errorMsg.isNotBlank()) {
                        Text(errorMsg, fontSize = 11.sp, color = BridgeColors.Danger)
                    }
                }
            }
        }
}

@Composable
private fun SendTextModal(target: TrustedDevice?, onDismiss: () -> Unit, onSend: (String) -> Unit) {
    var text by remember { mutableStateOf("") }
    BridgeModalDialog(
        title = "Send Text or URL",
        subtitle = "To: ${target?.name ?: "No paired device selected"}",
        onDismiss = onDismiss,
        footer = {
            TextButton(onClick = onDismiss) { Text("Cancel", color = BridgeColors.TextSecondary) }
            Button(
                onClick = {
                    if (text.isNotBlank()) {
                        onSend(text)
                        onDismiss()
                    }
                },
                enabled = target != null && text.isNotBlank(),
                shape = RoundedCornerShape(8.dp),
                colors = ButtonDefaults.buttonColors(containerColor = BridgeColors.TextPrimary, contentColor = BridgeColors.Background),
            ) { Text("Send", fontWeight = FontWeight.SemiBold) }
        },
    ) {
        OutlinedTextField(
            value = text,
            onValueChange = { text = it },
            label = { Text("Message or URL") },
            minLines = 3,
            modifier = Modifier.fillMaxWidth(),
            shape = RoundedCornerShape(10.dp),
        )
    }
}

@Composable
private fun SettingToggleRow(
    title: String,
    subtitle: String,
    checked: Boolean,
    onCheckedChange: (Boolean) -> Unit,
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clickable { onCheckedChange(!checked) }
            .padding(horizontal = 14.dp, vertical = 12.dp),
        horizontalArrangement = Arrangement.spacedBy(12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(
            modifier = Modifier.weight(1f),
            verticalArrangement = Arrangement.spacedBy(2.dp),
        ) {
            Text(
                title,
                fontSize = 13.sp,
                fontWeight = FontWeight.Medium,
                color = BridgeColors.TextPrimary,
            )
            Text(
                subtitle,
                fontSize = 11.sp,
                color = BridgeColors.TextSecondary,
                lineHeight = 15.sp,
            )
        }
        Switch(checked = checked, onCheckedChange = onCheckedChange)
    }
}

@Composable
private fun SettingsSectionLabel(text: String) {
    Text(
        text.uppercase(Locale.US),
        fontSize = 10.sp,
        fontWeight = FontWeight.SemiBold,
        letterSpacing = 0.8.sp,
        color = BridgeColors.TextSecondary,
        modifier = Modifier.padding(start = 2.dp),
    )
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun SettingsModal(
    settings: AppSettings,
    identity: BridgeIdentity,
    relayConnected: Boolean,
    auditLogs: List<AuditLogRecord>,
    automationRules: List<AutomationRuleRecord>,
    automationRuns: List<AutomationRunRecord>,
    onToggleRule: (String, Boolean) -> Unit,
    onDeleteRule: (String) -> Unit,
    onSaveRule: (AutomationRuleRecord) -> Unit,
    onRespondRun: (String, Boolean) -> Unit,
    onDismiss: () -> Unit,
    onSave: (AppSettings) -> Unit,
) {
    var name by remember { mutableStateOf(settings.deviceName) }
    var autoAccept by remember { mutableStateOf(settings.autoAcceptTrusted) }
    var clipSync by remember { mutableStateOf(settings.clipboardSync) }
    var autoSyncScreenshots by remember { mutableStateOf(settings.autoSyncScreenshots) }
    var notificationMirror by remember { mutableStateOf(settings.notificationMirrorEnabled) }
    var mirrorOnlyOtp by remember { mutableStateOf(settings.mirrorOnlyOtp) }
    var conflictPolicy by remember { mutableStateOf(settings.conflictPolicy) }
    val ctx = LocalContext.current
    val mediaPerm = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
        Manifest.permission.READ_MEDIA_IMAGES
    } else {
        Manifest.permission.READ_EXTERNAL_STORAGE
    }
    val mediaPermLauncher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        if (granted) {
            autoSyncScreenshots = true
        }
    }
    var relayEnabled by remember { mutableStateOf(settings.remoteRelayEnabled) }
    var relayUrl by remember { mutableStateOf(settings.relayServerUrl) }
    var testingRelay by remember { mutableStateOf(false) }
    var relayProbeText by remember { mutableStateOf("") }
    var relayProbeOk by remember { mutableStateOf(false) }
    val modalScope = rememberCoroutineScope()
    var themeMode by remember { mutableStateOf(settings.themeMode) }
    var tab by remember { mutableIntStateOf(0) }
    var fingerprintCopied by remember { mutableStateOf(false) }
    val policies = listOf(
        "rename" to "Rename",
        "skip" to "Skip",
        "replace" to "Replace",
        "keep_both" to "Keep Both",
    )
    val fmt = remember { SimpleDateFormat("MM-dd HH:mm", Locale.US) }

    Dialog(
        onDismissRequest = onDismiss,
        properties = DialogProperties(usePlatformDefaultWidth = false),
    ) {
        Surface(
            modifier = Modifier
                .fillMaxWidth(0.94f)
                .heightIn(max = 680.dp),
            shape = RoundedCornerShape(16.dp),
            color = BridgeColors.Surface,
            border = BorderStroke(1.dp, BridgeColors.Border),
        ) {
            Column(modifier = Modifier.fillMaxWidth()) {
                // Header
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(start = 18.dp, end = 10.dp, top = 16.dp, bottom = 12.dp),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Column(modifier = Modifier.weight(1f)) {
                        Text(
                            "Settings",
                            color = BridgeColors.TextPrimary,
                            fontSize = 18.sp,
                            fontWeight = FontWeight.SemiBold,
                        )
                        Text(
                            "Device identity, privacy & sync",
                            color = BridgeColors.TextSecondary,
                            fontSize = 11.sp,
                        )
                    }
                    IconButton(onClick = onDismiss) {
                        Icon(
                            Icons.Outlined.Close,
                            contentDescription = "Close settings",
                            tint = BridgeColors.TextSecondary,
                        )
                    }
                }

                // Equal-width Segmented Tab Bar
                Surface(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 18.dp),
                    shape = RoundedCornerShape(10.dp),
                    color = BridgeColors.Background,
                    border = BorderStroke(1.dp, BridgeColors.Border),
                ) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(3.dp),
                        horizontalArrangement = Arrangement.spacedBy(3.dp),
                    ) {
                        listOf(0 to "General", 1 to "Automate", 2 to "Audit Log").forEach { (idx, label) ->
                            val selected = tab == idx
                            Surface(
                                onClick = { tab = idx },
                                modifier = Modifier.weight(1f),
                                shape = RoundedCornerShape(7.dp),
                                color = if (selected) BridgeColors.Elevated else BridgeColors.Background,
                                border = if (selected) BorderStroke(1.dp, BridgeColors.Border) else null,
                            ) {
                                Box(
                                    modifier = Modifier.padding(vertical = 8.dp),
                                    contentAlignment = Alignment.Center,
                                ) {
                                    Text(
                                        label,
                                        fontSize = 12.sp,
                                        fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                                        color = if (selected) BridgeColors.TextPrimary else BridgeColors.TextSecondary,
                                        maxLines = 1,
                                        softWrap = false,
                                    )
                                }
                            }
                        }
                    }
                }

                Spacer(Modifier.height(12.dp))

                // Body
                Box(
                    modifier = Modifier
                        .weight(1f, fill = false)
                        .fillMaxWidth()
                        .padding(horizontal = 18.dp),
                ) {
                    if (tab == 0) {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .verticalScroll(rememberScrollState())
                                .padding(bottom = 14.dp),
                            verticalArrangement = Arrangement.spacedBy(14.dp),
                        ) {
                            // Device
                            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                SettingsSectionLabel("Device")
                                OutlinedTextField(
                                    value = name,
                                    onValueChange = { name = it },
                                    label = { Text("Device Name") },
                                    singleLine = true,
                                    modifier = Modifier.fillMaxWidth(),
                                    shape = RoundedCornerShape(10.dp),
                                )
                            }

                            // Appearance
                            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                SettingsSectionLabel("Appearance")
                                Surface(
                                    modifier = Modifier.fillMaxWidth(),
                                    shape = RoundedCornerShape(10.dp),
                                    color = BridgeColors.Background,
                                    border = BorderStroke(1.dp, BridgeColors.Border),
                                ) {
                                    Row(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .padding(3.dp),
                                        horizontalArrangement = Arrangement.spacedBy(3.dp),
                                    ) {
                                        listOf("system" to "System", "dark" to "Dark", "light" to "Light").forEach { (id, label) ->
                                            val selected = themeMode == id
                                            Surface(
                                                onClick = { themeMode = id },
                                                modifier = Modifier.weight(1f),
                                                shape = RoundedCornerShape(7.dp),
                                                color = if (selected) BridgeColors.Elevated else BridgeColors.Background,
                                                border = if (selected) BorderStroke(1.dp, BridgeColors.Border) else null,
                                            ) {
                                                Box(
                                                    modifier = Modifier.padding(vertical = 8.dp),
                                                    contentAlignment = Alignment.Center,
                                                ) {
                                                    Text(
                                                        label,
                                                        fontSize = 12.sp,
                                                        fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                                                        color = if (selected) BridgeColors.TextPrimary else BridgeColors.TextSecondary,
                                                        maxLines = 1,
                                                        softWrap = false,
                                                    )
                                                }
                                            }
                                        }
                                    }
                                }
                            }

                            // Transfers & Privacy
                            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                SettingsSectionLabel("Transfers & Privacy")
                                Surface(
                                    shape = RoundedCornerShape(12.dp),
                                    color = BridgeColors.Background,
                                    border = BorderStroke(1.dp, BridgeColors.Border),
                                    modifier = Modifier.fillMaxWidth(),
                                ) {
                                    Column(modifier = Modifier.fillMaxWidth()) {
                                        SettingToggleRow(
                                            title = "Auto-accept trusted transfers",
                                            subtitle = "Save files from paired devices without prompting",
                                            checked = autoAccept,
                                            onCheckedChange = { autoAccept = it },
                                        )
                                        HorizontalDivider(color = BridgeColors.Border)
                                        SettingToggleRow(
                                            title = "Clipboard sync",
                                            subtitle = "Opt-in · Share copied text & images with paired devices",
                                            checked = clipSync,
                                            onCheckedChange = { clipSync = it },
                                        )
                                        HorizontalDivider(color = BridgeColors.Border)
                                        SettingToggleRow(
                                            title = "Auto-sync screenshots",
                                            subtitle = "Opt-in · Send new screenshots to your online device",
                                            checked = autoSyncScreenshots,
                                            onCheckedChange = { enable ->
                                                if (!enable) {
                                                    autoSyncScreenshots = false
                                                } else if (ContextCompat.checkSelfPermission(ctx, mediaPerm) == PackageManager.PERMISSION_GRANTED) {
                                                    autoSyncScreenshots = true
                                                } else {
                                                    mediaPermLauncher.launch(mediaPerm)
                                                }
                                            },
                                        )
                                        HorizontalDivider(color = BridgeColors.Border)
                                        SettingToggleRow(
                                            title = "Mirror notifications to desktop",
                                            subtitle = "Opt-in · Stream alerts & 2FA OTP codes over mTLS",
                                            checked = notificationMirror,
                                            onCheckedChange = { enable -> notificationMirror = enable },
                                        )
                                        if (notificationMirror) {
                                            if (!dev.bridge.app.sync.BridgeNotificationListener.isNotificationAccessEnabled(ctx)) {
                                                OutlinedButton(
                                                    onClick = { dev.bridge.app.sync.BridgeNotificationListener.openNotificationAccessSettings(ctx) },
                                                    border = BorderStroke(1.dp, BridgeColors.Warning),
                                                    modifier = Modifier
                                                        .fillMaxWidth()
                                                        .padding(horizontal = 14.dp, vertical = 4.dp),
                                                ) {
                                                    Text("Grant Notification Access", fontSize = 12.sp, color = BridgeColors.Warning, maxLines = 1, softWrap = false)
                                                }
                                            }
                                            SettingToggleRow(
                                                title = "Only mirror 2FA / OTP codes",
                                                subtitle = "Skip regular chats & alerts for privacy",
                                                checked = mirrorOnlyOtp,
                                                onCheckedChange = { mirrorOnlyOtp = it },
                                            )
                                        }
                                        HorizontalDivider(color = BridgeColors.Border)
                                        SettingToggleRow(
                                            title = "Remote Relay",
                                            subtitle = "Opt-in · End-to-end TLS 1.3 passthrough off-LAN",
                                            checked = relayEnabled,
                                            onCheckedChange = { relayEnabled = it },
                                        )
                                        if (relayEnabled) {
                                            Column(
                                                modifier = Modifier
                                                    .fillMaxWidth()
                                                    .padding(start = 14.dp, end = 14.dp, bottom = 14.dp),
                                                verticalArrangement = Arrangement.spacedBy(8.dp),
                                            ) {
                                                OutlinedTextField(
                                                    value = relayUrl,
                                                    onValueChange = {
                                                        relayUrl = it
                                                        relayProbeText = ""
                                                    },
                                                    label = { Text("Relay Server URL (https://...)") },
                                                    singleLine = true,
                                                    modifier = Modifier.fillMaxWidth(),
                                                    shape = RoundedCornerShape(8.dp),
                                                )
                                                OutlinedButton(
                                                    enabled = !testingRelay && relayUrl.isNotBlank(),
                                                    onClick = {
                                                        testingRelay = true
                                                        relayProbeText = ""
                                                        modalScope.launch(Dispatchers.IO) {
                                                            val res = runCatching {
                                                                val probeClient = okhttp3.OkHttpClient.Builder()
                                                                    .connectTimeout(5, java.util.concurrent.TimeUnit.SECONDS)
                                                                    .readTimeout(5, java.util.concurrent.TimeUnit.SECONDS)
                                                                    .build()
                                                                val clean = relayUrl.trim().trimEnd('/')
                                                                val req = okhttp3.Request.Builder().url("$clean/v1/relay/health").get().build()
                                                                val start = System.currentTimeMillis()
                                                                probeClient.newCall(req).execute().use { r ->
                                                                    val ms = (System.currentTimeMillis() - start).coerceAtLeast(0L)
                                                                    if (!r.isSuccessful) {
                                                                        false to "HTTP ${r.code} from relay"
                                                                    } else {
                                                                        val o = org.json.JSONObject(r.body?.string().orEmpty())
                                                                        if (o.optString("status") == "ok" && o.optString("mode") == "zero-knowledge-tls13-passthrough") {
                                                                            true to "Reachable · ${ms}ms · TLS 1.3 Passthrough"
                                                                        } else {
                                                                            false to "Unexpected relay response"
                                                                        }
                                                                    }
                                                                }
                                                            }.getOrElse { err ->
                                                                false to (err.message ?: "Relay unreachable")
                                                            }
                                                            withContext(Dispatchers.Main) {
                                                                relayProbeOk = res.first
                                                                relayProbeText = res.second
                                                                testingRelay = false
                                                            }
                                                        }
                                                    },
                                                    border = BorderStroke(1.dp, BridgeColors.Border),
                                                    shape = RoundedCornerShape(8.dp),
                                                ) {
                                                    Text(
                                                        if (testingRelay) "Testing…" else "Test Relay",
                                                        fontSize = 12.sp,
                                                        color = BridgeColors.TextPrimary,
                                                        maxLines = 1,
                                                        softWrap = false,
                                                    )
                                                }
                                                if (relayProbeText.isNotBlank()) {
                                                    Text(
                                                        relayProbeText,
                                                        fontSize = 11.sp,
                                                        color = if (relayProbeOk) BridgeColors.Success else BridgeColors.Danger,
                                                    )
                                                }
                                                Row(
                                                    verticalAlignment = Alignment.CenterVertically,
                                                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                                                ) {
                                                    Box(
                                                        modifier = Modifier
                                                            .size(7.dp)
                                                            .clip(CircleShape)
                                                            .background(
                                                                if (relayConnected) BridgeColors.Success else BridgeColors.TextSecondary,
                                                            ),
                                                    )
                                                    Text(
                                                        text = if (relayConnected) {
                                                            "Connected to zero-knowledge relay"
                                                        } else {
                                                            "Disconnected · Save to connect"
                                                        },
                                                        fontSize = 11.sp,
                                                        color = if (relayConnected) BridgeColors.Success else BridgeColors.TextSecondary,
                                                    )
                                                }
                                            }
                                        }
                                    }
                                }
                            }

                            // Duplicate Files
                            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                SettingsSectionLabel("Duplicate Files")
                                Surface(
                                    shape = RoundedCornerShape(12.dp),
                                    color = BridgeColors.Background,
                                    border = BorderStroke(1.dp, BridgeColors.Border),
                                    modifier = Modifier.fillMaxWidth(),
                                ) {
                                    Column(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .padding(14.dp),
                                        verticalArrangement = Arrangement.spacedBy(10.dp),
                                    ) {
                                        Text(
                                            "When a received file already exists:",
                                            fontSize = 11.sp,
                                            color = BridgeColors.TextSecondary,
                                        )
                                        FlowRow(
                                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                                            verticalArrangement = Arrangement.spacedBy(8.dp),
                                        ) {
                                            policies.forEach { (policy, label) ->
                                                val selected = conflictPolicy == policy
                                                Surface(
                                                    onClick = { conflictPolicy = policy },
                                                    color = if (selected) BridgeColors.Elevated else BridgeColors.Surface,
                                                    shape = RoundedCornerShape(8.dp),
                                                    border = BorderStroke(
                                                        1.dp,
                                                        if (selected) BridgeColors.TextPrimary else BridgeColors.Border,
                                                    ),
                                                ) {
                                                    Text(
                                                        text = label,
                                                        fontSize = 12.sp,
                                                        fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal,
                                                        color = if (selected) BridgeColors.TextPrimary else BridgeColors.TextSecondary,
                                                        modifier = Modifier.padding(horizontal = 12.dp, vertical = 7.dp),
                                                        maxLines = 1,
                                                        softWrap = false,
                                                    )
                                                }
                                            }
                                        }
                                    }
                                }
                            }

                            // Security & Updates
                            val ctx = LocalContext.current
                            val scope = rememberCoroutineScope()
                            val currentVersion = remember(ctx) {
                                runCatching { ctx.packageManager.getPackageInfo(ctx.packageName, 0).versionName }.getOrNull() ?: "0.2.3"
                            }
                            var checkingUpdate by remember { mutableStateOf(false) }
                            var updateStatus by remember { mutableStateOf("") }
                            var updateUrl by remember { mutableStateOf<String?>(null) }

                            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                SettingsSectionLabel("Security & Updates")
                                Surface(
                                    shape = RoundedCornerShape(12.dp),
                                    color = BridgeColors.Background,
                                    border = BorderStroke(1.dp, BridgeColors.Border),
                                    modifier = Modifier.fillMaxWidth(),
                                ) {
                                    Column(modifier = Modifier.fillMaxWidth()) {
                                        Row(
                                            modifier = Modifier
                                                .fillMaxWidth()
                                                .padding(14.dp),
                                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                                            verticalAlignment = Alignment.CenterVertically,
                                        ) {
                                            Column(
                                                modifier = Modifier.weight(1f),
                                                verticalArrangement = Arrangement.spacedBy(3.dp),
                                            ) {
                                                Text(
                                                    "ECDSA P-256 Fingerprint",
                                                    fontSize = 12.sp,
                                                    fontWeight = FontWeight.Medium,
                                                    color = BridgeColors.TextPrimary,
                                                )
                                                Text(
                                                    identity.shortFingerprint(),
                                                    fontFamily = BridgeFontMono,
                                                    fontSize = 11.sp,
                                                    color = BridgeColors.TextSecondary,
                                                )
                                            }
                                            OutlinedButton(
                                                onClick = {
                                                    val cb = ctx.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
                                                    cb.setPrimaryClip(ClipData.newPlainText("Bridge Fingerprint", identity.shortFingerprint()))
                                                    fingerprintCopied = true
                                                },
                                                shape = RoundedCornerShape(8.dp),
                                                border = BorderStroke(1.dp, BridgeColors.Border),
                                                contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                                            ) {
                                                Text(
                                                    if (fingerprintCopied) "Copied" else "Copy",
                                                    fontSize = 11.sp,
                                                    color = if (fingerprintCopied) BridgeColors.Success else BridgeColors.TextPrimary,
                                                    maxLines = 1,
                                                    softWrap = false,
                                                )
                                            }
                                        }

                                        HorizontalDivider(color = BridgeColors.Border)

                                        Column(
                                            modifier = Modifier
                                                .fillMaxWidth()
                                                .padding(14.dp),
                                            verticalArrangement = Arrangement.spacedBy(8.dp),
                                        ) {
                                            Row(
                                                modifier = Modifier.fillMaxWidth(),
                                                horizontalArrangement = Arrangement.spacedBy(10.dp),
                                                verticalAlignment = Alignment.CenterVertically,
                                            ) {
                                                Column(
                                                    modifier = Modifier.weight(1f),
                                                    verticalArrangement = Arrangement.spacedBy(2.dp),
                                                ) {
                                                    Text(
                                                        "Bridge v$currentVersion",
                                                        fontSize = 13.sp,
                                                        fontWeight = FontWeight.Medium,
                                                        color = BridgeColors.TextPrimary,
                                                    )
                                                    Text(
                                                        "Checks GitHub Releases only when tapped",
                                                        fontSize = 11.sp,
                                                        color = BridgeColors.TextSecondary,
                                                    )
                                                }
                                                OutlinedButton(
                                                    enabled = !checkingUpdate,
                                                    onClick = {
                                                        checkingUpdate = true
                                                        updateStatus = ""
                                                        updateUrl = null
                                                        scope.launch(Dispatchers.IO) {
                                                            val result = runCatching {
                                                                val http = OkHttpClient.Builder()
                                                                    .connectTimeout(8, java.util.concurrent.TimeUnit.SECONDS)
                                                                    .readTimeout(8, java.util.concurrent.TimeUnit.SECONDS)
                                                                    .build()
                                                                val req = Request.Builder()
                                                                    .url("https://api.github.com/repos/Mohi1038/bridge/releases/latest")
                                                                    .header("Accept", "application/vnd.github+json")
                                                                    .header("User-Agent", "Bridge-Android/$currentVersion")
                                                                    .build()
                                                                http.newCall(req).execute().use { resp ->
                                                                    if (!resp.isSuccessful) error("HTTP ${resp.code}")
                                                                    val body = resp.body?.string().orEmpty()
                                                                    val json = JSONObject(body)
                                                                    val tag = json.optString("tag_name")
                                                                    val url = ProtocolValidation.safeReleaseUrl(json.optString("html_url"))
                                                                    Triple(tag, url, ProtocolValidation.isNewerVersion(currentVersion, tag))
                                                                }
                                                            }
                                                            withContext(Dispatchers.Main) {
                                                                checkingUpdate = false
                                                                result.onSuccess { (tag, url, isNewer) ->
                                                                    if (isNewer) {
                                                                        updateStatus = "$tag is available"
                                                                        updateUrl = url
                                                                    } else {
                                                                        updateStatus = "You're on the latest release (v$currentVersion)."
                                                                    }
                                                                }.onFailure { err ->
                                                                    updateStatus = "Update check failed: ${err.message ?: "network error"}"
                                                                }
                                                            }
                                                        }
                                                    },
                                                    shape = RoundedCornerShape(8.dp),
                                                    border = BorderStroke(1.dp, BridgeColors.Border),
                                                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                                                ) {
                                                    Text(
                                                        if (checkingUpdate) "Checking…" else "Check",
                                                        fontSize = 11.sp,
                                                        color = BridgeColors.TextPrimary,
                                                        maxLines = 1,
                                                        softWrap = false,
                                                    )
                                                }
                                            }
                                            if (updateStatus.isNotBlank()) {
                                                Row(
                                                    modifier = Modifier.fillMaxWidth(),
                                                    horizontalArrangement = Arrangement.SpaceBetween,
                                                    verticalAlignment = Alignment.CenterVertically,
                                                ) {
                                                    Text(
                                                        updateStatus,
                                                        fontSize = 11.sp,
                                                        color = if (updateUrl != null) BridgeColors.Warning else BridgeColors.TextSecondary,
                                                        modifier = Modifier.weight(1f),
                                                    )
                                                    val targetUrl = updateUrl
                                                    if (targetUrl != null) {
                                                        TextButton(
                                                            onClick = {
                                                                runCatching {
                                                                    ctx.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(targetUrl)).apply {
                                                                        addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                                                                    })
                                                                }
                                                            },
                                                            contentPadding = PaddingValues(horizontal = 6.dp, vertical = 0.dp),
                                                        ) {
                                                            Text("Open", fontSize = 11.sp, color = BridgeColors.TextPrimary)
                                                        }
                                                    }
                                                }
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    } else if (tab == 1) {
                        var rName by remember { mutableStateOf("") }
                        var rParam by remember { mutableStateOf("") }
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .verticalScroll(rememberScrollState())
                                .padding(bottom = 14.dp),
                            verticalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            val pendingRuns = automationRuns.filter { it.status == "pending_confirm" }
                            if (pendingRuns.isNotEmpty()) {
                                SettingsSectionLabel("Awaiting Confirmation")
                                pendingRuns.forEach { run ->
                                    Surface(
                                        color = BridgeColors.Elevated,
                                        shape = RoundedCornerShape(10.dp),
                                        border = BorderStroke(1.dp, BridgeColors.Warning.copy(alpha = 0.6f)),
                                        modifier = Modifier.fillMaxWidth(),
                                    ) {
                                        Column(
                                            modifier = Modifier.padding(12.dp),
                                            verticalArrangement = Arrangement.spacedBy(6.dp),
                                        ) {
                                            Text("Confirm: ${run.ruleName}", fontSize = 12.sp, fontWeight = FontWeight.Medium, color = BridgeColors.Warning)
                                            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                                OutlinedButton(onClick = { onRespondRun(run.id, true) }, contentPadding = PaddingValues(horizontal = 12.dp, vertical = 4.dp)) {
                                                    Text("Approve", fontSize = 11.sp, color = BridgeColors.TextPrimary)
                                                }
                                                OutlinedButton(onClick = { onRespondRun(run.id, false) }, contentPadding = PaddingValues(horizontal = 12.dp, vertical = 4.dp)) {
                                                    Text("Reject", fontSize = 11.sp, color = BridgeColors.Danger)
                                                }
                                            }
                                        }
                                    }
                                }
                            }

                            SettingsSectionLabel("Active Rules")
                            if (automationRules.isEmpty()) {
                                Surface(
                                    color = BridgeColors.Background,
                                    shape = RoundedCornerShape(10.dp),
                                    border = BorderStroke(1.dp, BridgeColors.Border),
                                    modifier = Modifier.fillMaxWidth(),
                                ) {
                                    Text(
                                        "No automation rules yet. Add an auto-tag rule below.",
                                        fontSize = 12.sp,
                                        color = BridgeColors.TextSecondary,
                                        modifier = Modifier.padding(14.dp),
                                    )
                                }
                            } else {
                                Surface(
                                    color = BridgeColors.Background,
                                    shape = RoundedCornerShape(12.dp),
                                    border = BorderStroke(1.dp, BridgeColors.Border),
                                    modifier = Modifier.fillMaxWidth(),
                                ) {
                                    Column(modifier = Modifier.fillMaxWidth()) {
                                        automationRules.forEachIndexed { idx, r ->
                                            if (idx > 0) HorizontalDivider(color = BridgeColors.Border)
                                            Row(
                                                modifier = Modifier
                                                    .fillMaxWidth()
                                                    .padding(horizontal = 14.dp, vertical = 10.dp),
                                                horizontalArrangement = Arrangement.spacedBy(12.dp),
                                                verticalAlignment = Alignment.CenterVertically,
                                            ) {
                                                Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                                                    Text(r.name, fontSize = 13.sp, fontWeight = FontWeight.Medium, color = BridgeColors.TextPrimary)
                                                    Text("${r.triggerType} → ${r.actionType}", fontSize = 11.sp, color = BridgeColors.TextSecondary)
                                                }
                                                Switch(checked = r.enabled, onCheckedChange = { onToggleRule(r.id, it) })
                                            }
                                        }
                                    }
                                }
                            }

                            SettingsSectionLabel("New Auto-Tag Rule")
                            OutlinedTextField(
                                value = rName,
                                onValueChange = { rName = it },
                                label = { Text("Rule Name") },
                                singleLine = true,
                                modifier = Modifier.fillMaxWidth(),
                                shape = RoundedCornerShape(10.dp),
                            )
                            OutlinedTextField(
                                value = rParam,
                                onValueChange = { rParam = it },
                                label = { Text("Tag to apply on Inbox arrival") },
                                singleLine = true,
                                modifier = Modifier.fillMaxWidth(),
                                shape = RoundedCornerShape(10.dp),
                            )
                            OutlinedButton(
                                onClick = {
                                    if (rName.isNotBlank() && rParam.isNotBlank()) {
                                        onSaveRule(AutomationRuleRecord(id = "", name = rName.trim(), enabled = true, triggerType = "inbox_added", actionType = "add_tag", actionParam = rParam.trim()))
                                        rName = ""
                                        rParam = ""
                                    }
                                },
                                shape = RoundedCornerShape(8.dp),
                                border = BorderStroke(1.dp, BridgeColors.Border),
                            ) {
                                Text("Add Rule", fontSize = 12.sp, color = BridgeColors.TextPrimary)
                            }
                        }
                    } else {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .verticalScroll(rememberScrollState())
                                .padding(bottom = 14.dp),
                            verticalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            SettingsSectionLabel("Recent Security Events")
                            if (auditLogs.isEmpty()) {
                                Surface(
                                    color = BridgeColors.Background,
                                    shape = RoundedCornerShape(10.dp),
                                    border = BorderStroke(1.dp, BridgeColors.Border),
                                    modifier = Modifier.fillMaxWidth(),
                                ) {
                                    Text(
                                        "No security audit events recorded yet.",
                                        fontSize = 12.sp,
                                        color = BridgeColors.TextSecondary,
                                        modifier = Modifier.padding(14.dp),
                                    )
                                }
                            } else {
                                auditLogs.take(40).forEach { entry ->
                                    Surface(
                                        color = BridgeColors.Background,
                                        shape = RoundedCornerShape(10.dp),
                                        border = BorderStroke(1.dp, BridgeColors.Border),
                                        modifier = Modifier.fillMaxWidth(),
                                    ) {
                                        Column(
                                            modifier = Modifier.padding(12.dp),
                                            verticalArrangement = Arrangement.spacedBy(3.dp),
                                        ) {
                                            Row(
                                                modifier = Modifier.fillMaxWidth(),
                                                horizontalArrangement = Arrangement.SpaceBetween,
                                                verticalAlignment = Alignment.CenterVertically,
                                            ) {
                                                Text(
                                                    entry.eventType,
                                                    fontSize = 12.sp,
                                                    fontWeight = FontWeight.Medium,
                                                    color = BridgeColors.TextPrimary,
                                                    modifier = Modifier.weight(1f).padding(end = 8.dp),
                                                    maxLines = 1,
                                                    overflow = TextOverflow.Ellipsis,
                                                )
                                                Text(
                                                    fmt.format(Date(entry.createdAt)),
                                                    fontSize = 10.sp,
                                                    color = BridgeColors.TextSecondary,
                                                )
                                            }
                                            Text(entry.summary, fontSize = 11.sp, color = BridgeColors.TextSecondary, lineHeight = 15.sp)
                                        }
                                    }
                                }
                            }
                        }
                    }
                }

                // Footer
                HorizontalDivider(color = BridgeColors.Border)
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 18.dp, vertical = 12.dp),
                    horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.End),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    TextButton(onClick = onDismiss) {
                        Text("Cancel", color = BridgeColors.TextSecondary, fontSize = 13.sp)
                    }
                    Button(
                        onClick = {
                            onSave(settings.copy(
                                deviceName = name.trim().ifBlank { settings.deviceName },
                                autoAcceptTrusted = autoAccept,
                                clipboardSync = clipSync,
                                autoSyncScreenshots = autoSyncScreenshots,
                                notificationMirrorEnabled = notificationMirror,
                                mirrorOnlyOtp = mirrorOnlyOtp,
                                conflictPolicy = conflictPolicy,
                                remoteRelayEnabled = relayEnabled,
                                relayServerUrl = relayUrl.trim(),
                                themeMode = themeMode,
                            ))
                            onDismiss()
                        },
                        shape = RoundedCornerShape(8.dp),
                        colors = ButtonDefaults.buttonColors(
                            containerColor = BridgeColors.TextPrimary,
                            contentColor = BridgeColors.Background,
                        ),
                    ) {
                        Text("Save", fontSize = 13.sp, fontWeight = FontWeight.SemiBold)
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun IncomingApprovalModal(transfer: TransferRecord, onRespond: (Boolean, String, Boolean) -> Unit) {
    var chosenPolicy by remember(transfer.id) { mutableStateOf(transfer.conflictPolicy.ifBlank { "rename" }) }
    var alwaysAccept by remember(transfer.id) { mutableStateOf(false) }
    val policies = listOf("rename", "skip", "replace", "keep_both")
    BridgeModalDialog(
        title = "Incoming from ${transfer.peerName}",
        subtitle = "${transfer.totalFiles} item(s) · ${formatBytes(transfer.totalBytes)}",
        onDismiss = { onRespond(false, chosenPolicy, false) },
        footer = {
            TextButton(onClick = { onRespond(false, chosenPolicy, false) }) { Text("Reject", color = BridgeColors.Danger) }
            Button(
                onClick = { onRespond(true, chosenPolicy, alwaysAccept) },
                shape = RoundedCornerShape(8.dp),
                colors = ButtonDefaults.buttonColors(containerColor = BridgeColors.TextPrimary, contentColor = BridgeColors.Background),
            ) {
                Text("Accept", fontWeight = FontWeight.SemiBold)
            }
        },
    ) {
        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
            transfer.items.take(5).forEach {
                Text("• ${it.relPath}", fontSize = 12.sp, color = BridgeColors.TextPrimary)
            }
            SettingsSectionLabel("Duplicate Handling")
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                policies.forEach { policy ->
                    val selected = chosenPolicy == policy
                    Surface(
                        onClick = { chosenPolicy = policy },
                        color = if (selected) BridgeColors.Elevated else BridgeColors.Background,
                        shape = RoundedCornerShape(8.dp),
                        border = BorderStroke(1.dp, if (selected) BridgeColors.TextPrimary else BridgeColors.Border),
                    ) {
                        Text(
                            text = policy.replace('_', ' '),
                            fontSize = 12.sp,
                            color = if (selected) BridgeColors.TextPrimary else BridgeColors.TextSecondary,
                            modifier = Modifier.padding(horizontal = 12.dp, vertical = 6.dp),
                            maxLines = 1,
                            softWrap = false,
                        )
                    }
                }
            }
            Surface(
                color = BridgeColors.Background,
                shape = RoundedCornerShape(10.dp),
                border = BorderStroke(1.dp, BridgeColors.Border),
                modifier = Modifier.fillMaxWidth(),
            ) {
                SettingToggleRow(
                    title = "Always auto-accept from ${transfer.peerName}",
                    subtitle = "Skip approval prompts for future files from this device",
                    checked = alwaysAccept,
                    onCheckedChange = { alwaysAccept = it },
                )
            }
        }
    }
}

@Composable
private fun UniversalSearchModal(
    onQuery: (String, String) -> List<UniversalSearchHit>,
    onSelectHit: (UniversalSearchHit) -> Unit,
    onDismiss: () -> Unit,
) {
    var query by remember { mutableStateOf("") }
    var sourceFilter by remember { mutableStateOf("all") }
    val hits = remember(query, sourceFilter) { onQuery(query, sourceFilter) }
    val filters = listOf(
        "all" to "All",
        "inbox" to "Inbox",
        "handoff" to "Handoff",
        "transfer" to "Transfers",
        "clipboard" to "Clipboard",
        "device" to "Devices",
    )

    Dialog(
        onDismissRequest = onDismiss,
        properties = DialogProperties(usePlatformDefaultWidth = false),
    ) {
        Surface(
            modifier = Modifier
                .fillMaxWidth(0.94f)
                .heightIn(max = 660.dp),
            shape = RoundedCornerShape(16.dp),
            color = BridgeColors.Surface,
            border = BorderStroke(1.dp, BridgeColors.Border),
        ) {
            Column(modifier = Modifier.fillMaxWidth()) {
                // Header
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(start = 18.dp, end = 10.dp, top = 16.dp, bottom = 12.dp),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Column(modifier = Modifier.weight(1f)) {
                        Text(
                            "Universal Search",
                            color = BridgeColors.TextPrimary,
                            fontSize = 18.sp,
                            fontWeight = FontWeight.SemiBold,
                        )
                        Text(
                            "Instant local FTS5 index across your device",
                            color = BridgeColors.TextSecondary,
                            fontSize = 11.sp,
                        )
                    }
                    IconButton(onClick = onDismiss) {
                        Icon(
                            Icons.Outlined.Close,
                            contentDescription = "Close search",
                            tint = BridgeColors.TextSecondary,
                        )
                    }
                }

                // Search bar & filter chips
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 18.dp),
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    OutlinedTextField(
                        value = query,
                        onValueChange = { query = it },
                        placeholder = {
                            Text(
                                "Search files, OCR text, links, clips, devices…",
                                fontSize = 13.sp,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        },
                        leadingIcon = {
                            Icon(
                                Icons.Outlined.Search,
                                contentDescription = null,
                                tint = BridgeColors.TextSecondary,
                                modifier = Modifier.size(18.dp),
                            )
                        },
                        trailingIcon = {
                            if (query.isNotEmpty()) {
                                IconButton(onClick = { query = "" }) {
                                    Icon(
                                        Icons.Outlined.Close,
                                        contentDescription = "Clear search",
                                        tint = BridgeColors.TextSecondary,
                                        modifier = Modifier.size(16.dp),
                                    )
                                }
                            }
                        },
                        singleLine = true,
                        shape = RoundedCornerShape(12.dp),
                        modifier = Modifier.fillMaxWidth(),
                    )

                    LazyRow(
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        items(filters) { (id, label) ->
                            val selected = sourceFilter == id
                            Surface(
                                onClick = { sourceFilter = id },
                                color = if (selected) BridgeColors.Elevated else BridgeColors.Background,
                                shape = RoundedCornerShape(8.dp),
                                border = BorderStroke(
                                    1.dp,
                                    if (selected) BridgeColors.TextPrimary else BridgeColors.Border,
                                ),
                            ) {
                                Text(
                                    text = label,
                                    fontSize = 12.sp,
                                    fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal,
                                    color = if (selected) BridgeColors.TextPrimary else BridgeColors.TextSecondary,
                                    modifier = Modifier.padding(horizontal = 12.dp, vertical = 6.dp),
                                    maxLines = 1,
                                    softWrap = false,
                                )
                            }
                        }
                    }

                    SettingsSectionLabel(
                        if (query.isBlank()) {
                            "Recent items (${hits.size})"
                        } else {
                            "${hits.size} result${if (hits.size == 1) "" else "s"}"
                        },
                    )
                }

                Spacer(Modifier.height(8.dp))

                // Results list
                Box(
                    modifier = Modifier
                        .weight(1f, fill = false)
                        .fillMaxWidth()
                        .heightIn(min = 180.dp)
                        .padding(horizontal = 18.dp),
                ) {
                    if (hits.isEmpty()) {
                        Surface(
                            color = BridgeColors.Background,
                            shape = RoundedCornerShape(12.dp),
                            border = BorderStroke(1.dp, BridgeColors.Border),
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(bottom = 14.dp),
                        ) {
                            Column(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(vertical = 28.dp, horizontal = 18.dp),
                                horizontalAlignment = Alignment.CenterHorizontally,
                                verticalArrangement = Arrangement.spacedBy(6.dp),
                            ) {
                                Icon(
                                    Icons.Outlined.Search,
                                    contentDescription = null,
                                    tint = BridgeColors.TextSecondary,
                                    modifier = Modifier.size(26.dp),
                                )
                                Text(
                                    "No matches found",
                                    fontSize = 13.sp,
                                    fontWeight = FontWeight.Medium,
                                    color = BridgeColors.TextPrimary,
                                )
                                Text(
                                    if (query.isBlank()) {
                                        "Received files, scanned OCR text, links, and clips will appear here."
                                    } else {
                                        "Try another keyword or switch the filter to All."
                                    },
                                    fontSize = 11.sp,
                                    color = BridgeColors.TextSecondary,
                                )
                            }
                        }
                    } else {
                        LazyColumn(
                            verticalArrangement = Arrangement.spacedBy(8.dp),
                            contentPadding = PaddingValues(bottom = 14.dp),
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            items(hits.take(40), key = { "${it.sourceType}:${it.id}" }) { hit ->
                                val badgeIcon = when (hit.sourceType) {
                                    "inbox" -> Icons.Outlined.Inbox
                                    "handoff" -> Icons.AutoMirrored.Outlined.OpenInNew
                                    "transfer" -> Icons.Outlined.SwapVert
                                    "clipboard" -> Icons.Outlined.ContentCopy
                                    "device" -> Icons.Outlined.Devices
                                    else -> Icons.Outlined.Search
                                }
                                Surface(
                                    onClick = {
                                        onSelectHit(hit)
                                        onDismiss()
                                    },
                                    color = BridgeColors.Background,
                                    shape = RoundedCornerShape(10.dp),
                                    border = BorderStroke(1.dp, BridgeColors.Border),
                                    modifier = Modifier.fillMaxWidth(),
                                ) {
                                    Row(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .padding(12.dp),
                                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                                        verticalAlignment = Alignment.Top,
                                    ) {
                                        Surface(
                                            shape = RoundedCornerShape(8.dp),
                                            color = BridgeColors.Elevated,
                                            border = BorderStroke(1.dp, BridgeColors.Border),
                                            modifier = Modifier.size(34.dp),
                                        ) {
                                            Box(contentAlignment = Alignment.Center) {
                                                Icon(
                                                    badgeIcon,
                                                    contentDescription = null,
                                                    tint = BridgeColors.TextPrimary,
                                                    modifier = Modifier.size(16.dp),
                                                )
                                            }
                                        }
                                        Column(
                                            modifier = Modifier.weight(1f),
                                            verticalArrangement = Arrangement.spacedBy(3.dp),
                                        ) {
                                            Row(
                                                modifier = Modifier.fillMaxWidth(),
                                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                                                verticalAlignment = Alignment.CenterVertically,
                                            ) {
                                                Text(
                                                    hit.title,
                                                    fontSize = 13.sp,
                                                    fontWeight = FontWeight.Medium,
                                                    color = BridgeColors.TextPrimary,
                                                    maxLines = 1,
                                                    overflow = TextOverflow.Ellipsis,
                                                    modifier = Modifier.weight(1f),
                                                )
                                                Surface(
                                                    shape = RoundedCornerShape(6.dp),
                                                    color = BridgeColors.Elevated,
                                                ) {
                                                    Text(
                                                        hit.sourceType.uppercase(Locale.US),
                                                        fontSize = 9.sp,
                                                        fontWeight = FontWeight.SemiBold,
                                                        color = BridgeColors.Success,
                                                        maxLines = 1,
                                                        softWrap = false,
                                                        modifier = Modifier.padding(horizontal = 6.dp, vertical = 2.dp),
                                                    )
                                                }
                                            }
                                            if (hit.snippet.isNotBlank()) {
                                                Text(
                                                    hit.snippet,
                                                    fontSize = 11.sp,
                                                    color = BridgeColors.TextSecondary,
                                                    lineHeight = 15.sp,
                                                    maxLines = 2,
                                                    overflow = TextOverflow.Ellipsis,
                                                )
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    }
                }

                // Footer
                HorizontalDivider(color = BridgeColors.Border)
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 18.dp, vertical = 10.dp),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        "Tap any result to jump there",
                        fontSize = 11.sp,
                        color = BridgeColors.TextSecondary,
                        modifier = Modifier.weight(1f),
                    )
                    TextButton(onClick = onDismiss) {
                        Text("Close", color = BridgeColors.TextSecondary, fontSize = 13.sp)
                    }
                }
            }
        }
    }
}

@Composable
private fun SendHandoffModal(
    target: TrustedDevice?,
    initialUrl: String = "",
    initialTitle: String = "",
    onDismiss: () -> Unit,
    onSend: (String, String, String, String, List<String>) -> Unit,
) {
    var title by remember { mutableStateOf(initialTitle) }
    var url by remember { mutableStateOf(initialUrl) }
    var excerpt by remember { mutableStateOf("") }
    var note by remember { mutableStateOf("") }
    var tagsRaw by remember { mutableStateOf("") }
    val validUrl = url.isBlank() || url.trim().startsWith("http://") || url.trim().startsWith("https://")

    BridgeModalDialog(
        title = "Send Handoff",
        subtitle = "To: ${target?.name ?: "Paired Device"}",
        onDismiss = onDismiss,
        footer = {
            TextButton(onClick = onDismiss) { Text("Cancel", color = BridgeColors.TextSecondary) }
            Button(
                onClick = {
                    if (validUrl && (title.isNotBlank() || url.isNotBlank() || excerpt.isNotBlank() || note.isNotBlank())) {
                        onSend(title, url, excerpt, note, tagsRaw.split(',').map { it.trim() }.filter { it.isNotBlank() })
                        onDismiss()
                    }
                },
                enabled = target != null && validUrl && (title.isNotBlank() || url.isNotBlank() || excerpt.isNotBlank() || note.isNotBlank()),
                shape = RoundedCornerShape(8.dp),
                colors = ButtonDefaults.buttonColors(containerColor = BridgeColors.TextPrimary, contentColor = BridgeColors.Background),
            ) { Text("Send", fontWeight = FontWeight.SemiBold) }
        },
    ) {
        Column(modifier = Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            OutlinedTextField(value = title, onValueChange = { title = it }, label = { Text("Title") }, singleLine = true, modifier = Modifier.fillMaxWidth(), shape = RoundedCornerShape(10.dp))
            OutlinedTextField(value = url, onValueChange = { url = it }, label = { Text("URL (http/https only)") }, singleLine = true, modifier = Modifier.fillMaxWidth(), shape = RoundedCornerShape(10.dp))
            if (!validUrl) {
                Text("Only http:// and https:// URLs are allowed.", fontSize = 11.sp, color = BridgeColors.Danger)
            }
            OutlinedTextField(value = excerpt, onValueChange = { excerpt = it }, label = { Text("Selected text / quote") }, minLines = 2, modifier = Modifier.fillMaxWidth(), shape = RoundedCornerShape(10.dp))
            OutlinedTextField(value = note, onValueChange = { note = it }, label = { Text("Personal note") }, singleLine = true, modifier = Modifier.fillMaxWidth(), shape = RoundedCornerShape(10.dp))
            OutlinedTextField(value = tagsRaw, onValueChange = { tagsRaw = it }, label = { Text("Tags (comma separated)") }, singleLine = true, modifier = Modifier.fillMaxWidth(), shape = RoundedCornerShape(10.dp))
        }
    }
}

@Composable
private fun BridgeLogoMark(size: androidx.compose.ui.unit.Dp) {
    val logoPrimary = BridgeColors.TextPrimary
    val logoAccent = BridgeColors.Success
    Surface(
        color = BridgeColors.Surface,
        shape = RoundedCornerShape(6.dp),
        border = BorderStroke(1.dp, BridgeColors.Border),
        modifier = Modifier.size(size),
    ) {
        Canvas(modifier = Modifier.fillMaxSize()) {
            val w = this.size.width
            val h = this.size.height
            val upper = Path().apply {
                moveTo(w * 0.22f, h * 0.43f)
                lineTo(w * 0.33f, h * 0.43f)
                lineTo(w * 0.48f, h * 0.29f)
                lineTo(w * 0.66f, h * 0.29f)
                lineTo(w * 0.72f, h * 0.35f)
                lineTo(w * 0.69f, h * 0.38f)
                lineTo(w * 0.51f, h * 0.38f)
                lineTo(w * 0.37f, h * 0.52f)
                lineTo(w * 0.27f, h * 0.52f)
                lineTo(w * 0.22f, h * 0.47f)
                close()
            }
            val lower = Path().apply {
                moveTo(w * 0.78f, h * 0.57f)
                lineTo(w * 0.67f, h * 0.57f)
                lineTo(w * 0.52f, h * 0.71f)
                lineTo(w * 0.34f, h * 0.71f)
                lineTo(w * 0.28f, h * 0.65f)
                lineTo(w * 0.31f, h * 0.62f)
                lineTo(w * 0.49f, h * 0.62f)
                lineTo(w * 0.63f, h * 0.48f)
                lineTo(w * 0.73f, h * 0.48f)
                lineTo(w * 0.78f, h * 0.53f)
                close()
            }
            drawPath(upper, color = logoPrimary)
            drawPath(lower, color = logoPrimary)
            drawCircle(logoAccent, radius = w * 0.052f, center = Offset(w * 0.50f, h * 0.50f))
        }
    }
}

private fun formatBytes(bytes: Long): String {
    if (bytes <= 0) return "0 B"
    val units = arrayOf("B", "KB", "MB", "GB")
    var v = bytes.toDouble()
    var idx = 0
    while (v >= 1024 && idx < units.lastIndex) {
        v /= 1024.0
        idx++
    }
    return if (idx == 0) "${v.toInt()} B" else "%.1f %s".format(v, units[idx])
}

/** Walks the ContextWrapper chain to find the hosting Activity (needed to launch the scanner). */
private fun Context.findActivity(): Activity? {
    var ctx: Context? = this
    while (ctx is ContextWrapper) {
        if (ctx is Activity) return ctx
        ctx = ctx.baseContext
    }
    return null
}
