package dev.bridge.app

import android.Manifest
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.pm.PackageManager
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
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.Send
import androidx.compose.material.icons.outlined.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.content.ContextCompat
import dev.bridge.app.crypto.BridgeIdentity
import dev.bridge.app.data.*
import dev.bridge.app.discovery.DiscoveredDevice
import dev.bridge.app.discovery.NsdDiscoveryManager
import dev.bridge.app.server.BridgeHttpServer
import dev.bridge.app.service.BridgeTransferService
import dev.bridge.app.transfer.BridgeClient
import dev.bridge.app.ui.QrCameraScanner
import dev.bridge.app.ui.generateQrBitmap
import dev.bridge.app.ui.theme.BridgeColors
import dev.bridge.app.ui.theme.BridgeTheme
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

class MainActivity : ComponentActivity() {
    private lateinit var identity: BridgeIdentity
    private lateinit var repo: BridgeRepository
    private lateinit var client: BridgeClient
    private lateinit var server: BridgeHttpServer
    private lateinit var discovery: NsdDiscoveryManager

    private val incomingApprovalState = mutableStateOf<TransferRecord?>(null)

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        identity = BridgeIdentity.loadOrCreate(this)
        repo = BridgeRepository(this)
        client = BridgeClient(identity, repo)

        server = BridgeHttpServer(
            context = this,
            identity = identity,
            repo = repo,
            onIncomingApproval = { tr ->
                runOnUiThread { incomingApprovalState.value = tr }
            },
            onClipboardReceived = { entry ->
                runOnUiThread {
                    val cm = getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
                    cm.setPrimaryClip(ClipData.newPlainText("Bridge", entry.content))
                }
            },
        )
        server.start()

        val cfg = repo.getSettings()
        discovery = NsdDiscoveryManager(this, identity.deviceId, cfg.deviceName, cfg.listenPort)
        BridgeTransferService.start(this)
        discovery.start()

        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
            ContextCompat.checkSelfPermission(this, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        ) {
            requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), 101)
        }

        setContent {
            BridgeTheme {
                BridgeAppScreen(
                    identity = identity,
                    repo = repo,
                    client = client,
                    server = server,
                    discovery = discovery,
                    incomingApproval = incomingApprovalState.value,
                    onClearIncomingApproval = { incomingApprovalState.value = null },
                )
            }
        }
    }

    override fun onDestroy() {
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
    incomingApproval: TransferRecord?,
    onClearIncomingApproval: () -> Unit,
) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()

    var activeTab by remember { mutableIntStateOf(0) }
    val trustedDevices by repo.trustedDevices.collectAsState()
    val discoveredPeers by discovery.peers.collectAsState()
    val transfers by repo.transfers.collectAsState()
    val clipboardHistory by repo.clipboard.collectAsState()
    val pendingPairs by repo.pendingPairs.collectAsState()
    val settings by repo.settings.collectAsState()
    val clipboardPaused by repo.clipboardPaused.collectAsState()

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

    val filePicker = rememberLauncherForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) { uris ->
        val peer = targetDevice
        if (uris.isEmpty()) return@rememberLauncherForActivityResult
        if (peer == null) {
            statusBanner = "Pair your MacBook first before sending files."
            showPairDialog = true
            return@rememberLauncherForActivityResult
        }
        statusBanner = ""
        activeTab = 1
        scope.launch(Dispatchers.IO) {
            runCatching { client.sendFiles(context.contentResolver, uris, peer) }
                .onFailure { err -> withContext(Dispatchers.Main) { statusBanner = err.message ?: "Send failed" } }
        }
    }

    val tabs = listOf(
        "Home" to Icons.Outlined.Home,
        "Transfers" to Icons.Outlined.SwapVert,
        "Clipboard" to Icons.Outlined.ContentPaste,
        "Devices" to Icons.Outlined.Devices,
    )

    Scaffold(
        containerColor = BridgeColors.Background,
        bottomBar = {
            NavigationBar(containerColor = BridgeColors.Surface, tonalElevation = 0.dp) {
                tabs.forEachIndexed { idx, (label, icon) ->
                    NavigationBarItem(
                        selected = activeTab == idx,
                        onClick = { activeTab = idx },
                        icon = { Icon(icon, contentDescription = label, modifier = Modifier.size(20.dp)) },
                        label = { Text(label, fontSize = 11.sp) },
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
                    selectedId = targetDevice?.deviceId.orEmpty(),
                    onSelectDevice = { selectedDeviceId = it },
                    onPickFiles = { filePicker.launch(arrayOf("*/*")) },
                    onSendText = { showTextDialog = true },
                    onPairDiscovered = { peer ->
                        pairPrefillAddr = "${peer.host}:${peer.port}"
                        showPairDialog = true
                    },
                )
                1 -> TransfersSection(transfers = transfers)
                2 -> ClipboardSection(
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
                    onPairPeer = { peer ->
                        pairPrefillAddr = "${peer.host}:${peer.port}"
                        showPairDialog = true
                    },
                )
            }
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
            onPaired = { dev, sas ->
                selectedDeviceId = dev.deviceId
                statusBanner = ""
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
            onDismiss = { showSettingsDialog = false },
            onSave = { repo.updateSettings(it) },
        )
    }

    if (incomingApproval != null) {
        IncomingApprovalModal(
            transfer = incomingApproval,
            onRespond = { accept ->
                val updated = incomingApproval.copy(status = if (accept) "in_progress" else "rejected")
                repo.upsertTransfer(updated)
                onClearIncomingApproval()
            },
        )
    }
}

@Composable
private fun HomeSection(
    identity: BridgeIdentity,
    trusted: List<TrustedDevice>,
    discovered: List<DiscoveredDevice>,
    selectedId: String,
    onSelectDevice: (String) -> Unit,
    onPickFiles: () -> Unit,
    onSendText: () -> Unit,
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

        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Box(
                modifier = Modifier
                    .size(8.dp)
                    .clip(CircleShape)
                    .background(if (onlineCount > 0) BridgeColors.Success else BridgeColors.TextSecondary),
            )
            Text("YOUR DEVICES · $onlineCount connected", fontSize = 11.sp, letterSpacing = 0.8.sp, color = BridgeColors.TextSecondary)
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
                            Text("${if (online) "Online" else "Saved"} · ${dev.os} · ${dev.lastIp}:${dev.port}", fontSize = 11.sp, color = BridgeColors.TextSecondary)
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
                Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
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
                        onClick = onSendText,
                        shape = RoundedCornerShape(8.dp),
                        border = BorderStroke(1.dp, BridgeColors.Border),
                    ) {
                        Icon(Icons.AutoMirrored.Outlined.Send, contentDescription = null, modifier = Modifier.size(16.dp), tint = BridgeColors.TextPrimary)
                        Spacer(Modifier.width(6.dp))
                        Text("Send Text", fontSize = 12.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false)
                    }
                }
            }
        }

        Text(
            "Private by design · No cloud required · ${identity.shortFingerprint()}",
            fontFamily = FontFamily.Monospace,
            fontSize = 11.sp,
            color = BridgeColors.TextSecondary,
        )
    }
}

@Composable
private fun TransfersSection(transfers: List<TransferRecord>) {
    Column(modifier = Modifier.fillMaxSize(), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        Text("Transfers", fontSize = 18.sp, fontWeight = FontWeight.SemiBold, color = BridgeColors.TextPrimary)
        if (transfers.isEmpty()) {
            Surface(color = BridgeColors.Surface, shape = RoundedCornerShape(8.dp), border = BorderStroke(1.dp, BridgeColors.Border), modifier = Modifier.fillMaxWidth()) {
                Text("No transfers yet. Received files are saved to Downloads/Bridge.", fontSize = 12.sp, color = BridgeColors.TextSecondary, modifier = Modifier.padding(16.dp))
            }
        } else {
            LazyColumn(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                items(transfers, key = { it.id }) { tr ->
                    val pct = if (tr.totalBytes > 0) (tr.transferredBytes.toFloat() / tr.totalBytes).coerceIn(0f, 1f) else 1f
                    Surface(color = BridgeColors.Surface, shape = RoundedCornerShape(8.dp), border = BorderStroke(1.dp, BridgeColors.Border), modifier = Modifier.fillMaxWidth()) {
                        Column(modifier = Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                            Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                                Text("${if (tr.direction == "send") "To" else "From"} ${tr.peerName}", fontSize = 13.sp, fontWeight = FontWeight.Medium, color = BridgeColors.TextPrimary)
                                Text(tr.status.uppercase(), fontSize = 11.sp, color = if (tr.status == "completed") BridgeColors.Success else BridgeColors.TextSecondary)
                            }
                            Text("${tr.totalFiles} item(s) · ${formatBytes(tr.totalBytes)}", fontSize = 11.sp, color = BridgeColors.TextSecondary)
                            if (tr.status != "completed") {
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
    onCopy: (String) -> Unit,
) {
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
        Button(
            onClick = {
                if (draft.isNotBlank()) {
                    onPush(draft)
                    draft = ""
                }
            },
            enabled = target != null && draft.isNotBlank(),
            colors = ButtonDefaults.buttonColors(containerColor = BridgeColors.TextPrimary, contentColor = BridgeColors.Background),
            modifier = Modifier.align(Alignment.End),
        ) {
            Text("Push Privately", fontSize = 12.sp, fontWeight = FontWeight.SemiBold)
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
                        Text(item.content, fontFamily = FontFamily.Monospace, fontSize = 12.sp, color = BridgeColors.TextPrimary)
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
    onPairPeer: (DiscoveredDevice) -> Unit,
) {
    val trustedEndpoints = remember(trusted) { trusted.map { "${it.lastIp}:${it.port}" }.toSet() }
    val nearbyUnpaired = discovered.filter { d ->
        trusted.none { it.deviceId == d.deviceId } && "${d.host}:${d.port}" !in trustedEndpoints
    }

    LazyColumn(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        item {
            Text("Devices", fontSize = 18.sp, fontWeight = FontWeight.SemiBold, color = BridgeColors.TextPrimary)
            Text("Local ID: ${identity.shortFingerprint()}", fontFamily = FontFamily.Monospace, fontSize = 11.sp, color = BridgeColors.TextSecondary)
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
            Surface(color = BridgeColors.Surface, shape = RoundedCornerShape(8.dp), border = BorderStroke(1.dp, BridgeColors.Border), modifier = Modifier.fillMaxWidth()) {
                Column(modifier = Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Text("${dev.name} (${dev.os})", fontSize = 14.sp, fontWeight = FontWeight.Medium, color = BridgeColors.TextPrimary)
                    Text("${dev.lastIp}:${dev.port} · Pin ${dev.certSha256.take(16)}…", fontFamily = FontFamily.Monospace, fontSize = 11.sp, color = BridgeColors.TextSecondary)
                    FlowRow(
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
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
    onPaired: (TrustedDevice, String) -> Unit,
) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var mode by remember { mutableIntStateOf(if (prefillAddr.isNotBlank()) 2 else 0) }
    var uriInput by remember { mutableStateOf("") }
    var addrInput by remember { mutableStateOf(prefillAddr) }
    var pinInput by remember { mutableStateOf("") }
    var errorMsg by remember { mutableStateOf("") }
    var pairedInfo by remember { mutableStateOf<Pair<TrustedDevice, String>?>(null) }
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

    AlertDialog(
        onDismissRequest = onDismiss,
        containerColor = BridgeColors.Surface,
        title = { Text("Pair Device", color = BridgeColors.TextPrimary, fontSize = 16.sp, fontWeight = FontWeight.SemiBold) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                val success = pairedInfo
                if (success != null) {
                    Text("Paired with ${success.first.name}", color = BridgeColors.Success, fontWeight = FontWeight.SemiBold)
                    Text("SAS Verification Code: ${success.second.take(3)} ${success.second.drop(3)}", fontFamily = FontFamily.Monospace, fontSize = 18.sp, color = BridgeColors.TextPrimary)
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
                                                        onPaired(res.first, res.second)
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
                                                    onPaired(res.first, res.second)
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
                                Text(server.localIpv4Endpoints(settings.listenPort).joinToString(" · "), fontFamily = FontFamily.Monospace, fontSize = 11.sp, color = BridgeColors.TextSecondary)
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
                                            .onSuccess { res ->
                                                withContext(Dispatchers.Main) {
                                                    pairedInfo = res
                                                    onPaired(res.first, res.second)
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
        },
        confirmButton = {
            TextButton(onClick = onDismiss) {
                Text(if (pairedInfo != null) "Done" else "Close", color = BridgeColors.TextPrimary)
            }
        },
    )
}

@Composable
private fun SendTextModal(target: TrustedDevice?, onDismiss: () -> Unit, onSend: (String) -> Unit) {
    var text by remember { mutableStateOf("") }
    AlertDialog(
        onDismissRequest = onDismiss,
        containerColor = BridgeColors.Surface,
        title = { Text("Send Text or URL", color = BridgeColors.TextPrimary, fontSize = 16.sp) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text("To: ${target?.name ?: "No paired device selected"}", fontSize = 12.sp, color = BridgeColors.TextSecondary)
                OutlinedTextField(
                    value = text,
                    onValueChange = { text = it },
                    label = { Text("Message or URL") },
                    minLines = 3,
                    modifier = Modifier.fillMaxWidth(),
                )
            }
        },
        confirmButton = {
            Button(
                onClick = {
                    if (text.isNotBlank()) {
                        onSend(text)
                        onDismiss()
                    }
                },
                enabled = target != null && text.isNotBlank(),
                colors = ButtonDefaults.buttonColors(containerColor = BridgeColors.TextPrimary, contentColor = BridgeColors.Background),
            ) { Text("Send") }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) { Text("Cancel", color = BridgeColors.TextSecondary) }
        },
    )
}

@Composable
private fun SettingsModal(
    settings: AppSettings,
    identity: BridgeIdentity,
    onDismiss: () -> Unit,
    onSave: (AppSettings) -> Unit,
) {
    var name by remember { mutableStateOf(settings.deviceName) }
    var autoAccept by remember { mutableStateOf(settings.autoAcceptTrusted) }
    var clipSync by remember { mutableStateOf(settings.clipboardSync) }

    AlertDialog(
        onDismissRequest = onDismiss,
        containerColor = BridgeColors.Surface,
        title = { Text("Settings", color = BridgeColors.TextPrimary, fontSize = 16.sp) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                OutlinedTextField(value = name, onValueChange = { name = it }, label = { Text("Device Name") }, singleLine = true)
                Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                    Text("Auto-accept trusted transfers", fontSize = 12.sp, color = BridgeColors.TextPrimary)
                    Switch(checked = autoAccept, onCheckedChange = { autoAccept = it })
                }
                Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                    Text("Clipboard sync (opt-in)", fontSize = 12.sp, color = BridgeColors.TextPrimary)
                    Switch(checked = clipSync, onCheckedChange = { clipSync = it })
                }
                Text("Ed25519 Fingerprint:\n${identity.shortFingerprint()}", fontFamily = FontFamily.Monospace, fontSize = 11.sp, color = BridgeColors.TextSecondary)
            }
        },
        confirmButton = {
            Button(
                onClick = {
                    onSave(settings.copy(deviceName = name.trim().ifBlank { settings.deviceName }, autoAcceptTrusted = autoAccept, clipboardSync = clipSync))
                    onDismiss()
                },
                colors = ButtonDefaults.buttonColors(containerColor = BridgeColors.TextPrimary, contentColor = BridgeColors.Background),
            ) { Text("Save") }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) { Text("Cancel", color = BridgeColors.TextSecondary) }
        },
    )
}

@Composable
private fun IncomingApprovalModal(transfer: TransferRecord, onRespond: (Boolean) -> Unit) {
    AlertDialog(
        onDismissRequest = { onRespond(false) },
        containerColor = BridgeColors.Surface,
        title = { Text("Incoming from ${transfer.peerName}", color = BridgeColors.TextPrimary, fontSize = 16.sp) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Text("${transfer.totalFiles} item(s) · ${formatBytes(transfer.totalBytes)}", fontSize = 12.sp, color = BridgeColors.TextSecondary)
                transfer.items.take(5).forEach {
                    Text("• ${it.relPath}", fontSize = 12.sp, color = BridgeColors.TextPrimary)
                }
            }
        },
        confirmButton = {
            Button(onClick = { onRespond(true) }, colors = ButtonDefaults.buttonColors(containerColor = BridgeColors.TextPrimary, contentColor = BridgeColors.Background)) {
                Text("Accept")
            }
        },
        dismissButton = {
            TextButton(onClick = { onRespond(false) }) { Text("Reject", color = BridgeColors.Danger) }
        },
    )
}

@Composable
private fun BridgeLogoMark(size: androidx.compose.ui.unit.Dp) {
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
            drawPath(upper, color = BridgeColors.TextPrimary)
            drawPath(lower, color = BridgeColors.TextPrimary)
            drawCircle(BridgeColors.Success, radius = w * 0.052f, center = Offset(w * 0.50f, h * 0.50f))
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
