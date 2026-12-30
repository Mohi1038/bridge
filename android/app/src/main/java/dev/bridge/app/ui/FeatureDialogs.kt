package dev.bridge.app.ui

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.net.Uri
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.bridge.app.data.RemoteEntryRecord
import dev.bridge.app.data.RemoteFolderRootRecord
import dev.bridge.app.data.TrustedDevice
import dev.bridge.app.server.MobileShareLink
import dev.bridge.app.server.WebShareServer
import dev.bridge.app.transfer.BridgeClient
import dev.bridge.app.ui.theme.BridgeColors
import dev.bridge.app.ui.theme.BridgeFontMono
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun MobileWebShareDialog(
    webShareServer: WebShareServer,
    onDismiss: () -> Unit,
) {
    val context = LocalContext.current
    var mode by remember { mutableStateOf("download") }
    var pickedUri by remember { mutableStateOf<Uri?>(null) }
    var textDraft by remember { mutableStateOf("") }
    var pinDraft by remember { mutableStateOf("") }
    var burnAfterOne by remember { mutableStateOf(false) }
    var currentLink by remember { mutableStateOf<MobileShareLink?>(null) }
    var activeLinks by remember { mutableStateOf(webShareServer.listActiveLinks()) }
    var errorMsg by remember { mutableStateOf("") }

    val picker = rememberLauncherForActivityResult(ActivityResultContracts.GetContent()) { uri ->
        if (uri != null) pickedUri = uri
    }

    AlertDialog(
        onDismissRequest = onDismiss,
        containerColor = BridgeColors.Surface,
        title = {
            Text("Temporary LAN QR & Drop", fontSize = 16.sp, fontWeight = FontWeight.SemiBold, color = BridgeColors.TextPrimary)
        },
        text = {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Text(
                    "Share with an iPhone, iPad, or guest browser on your Wi-Fi without installing Bridge.",
                    fontSize = 11.sp,
                    color = BridgeColors.TextSecondary,
                )

                Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
                    listOf("download" to "Share via QR", "receive" to "Browser Drop").forEach { (id, label) ->
                        val selected = mode == id
                        Surface(
                            onClick = {
                                mode = id
                                currentLink = null
                                errorMsg = ""
                            },
                            color = if (selected) BridgeColors.Elevated else BridgeColors.Background,
                            shape = RoundedCornerShape(6.dp),
                            border = BorderStroke(1.dp, if (selected) BridgeColors.TextPrimary else BridgeColors.Border),
                            modifier = Modifier.weight(1f),
                        ) {
                            Box(contentAlignment = Alignment.Center, modifier = Modifier.padding(vertical = 8.dp)) {
                                Text(label, fontSize = 11.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false)
                            }
                        }
                    }
                }

                if (errorMsg.isNotBlank()) {
                    Text(errorMsg, fontSize = 11.sp, color = BridgeColors.Danger)
                }

                val link = currentLink
                if (link != null) {
                    val qrBmp = remember(link.url) { generateQrBitmap(link.url, 420) }
                    Column(
                        horizontalAlignment = Alignment.CenterHorizontally,
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        if (qrBmp != null) {
                            Surface(color = BridgeColors.TextPrimary, shape = RoundedCornerShape(8.dp)) {
                                Image(
                                    bitmap = qrBmp.asImageBitmap(),
                                    contentDescription = "Temporary LAN Share QR",
                                    modifier = Modifier.size(168.dp).padding(6.dp),
                                )
                            }
                        }
                        Text(link.title, fontSize = 13.sp, fontWeight = FontWeight.SemiBold, color = BridgeColors.TextPrimary)
                        Text(link.url, fontFamily = BridgeFontMono, fontSize = 11.sp, color = BridgeColors.TextSecondary)
                        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                            Button(
                                onClick = {
                                    val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
                                    cm.setPrimaryClip(ClipData.newPlainText("Bridge QR Link", link.url))
                                },
                                colors = ButtonDefaults.buttonColors(containerColor = BridgeColors.TextPrimary, contentColor = BridgeColors.Background),
                            ) { Text("Copy URL", fontSize = 11.sp, maxLines = 1, softWrap = false) }
                            OutlinedButton(
                                onClick = {
                                    webShareServer.revokeLink(link.token)
                                    currentLink = null
                                    activeLinks = webShareServer.listActiveLinks()
                                },
                                border = BorderStroke(1.dp, BridgeColors.Danger.copy(alpha = 0.6f)),
                            ) { Text("Revoke", fontSize = 11.sp, color = BridgeColors.Danger, maxLines = 1, softWrap = false) }
                        }
                    }
                } else {
                    if (mode == "download") {
                        OutlinedButton(
                            onClick = { picker.launch("*/*") },
                            border = BorderStroke(1.dp, BridgeColors.Border),
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Text(
                                text = if (pickedUri != null) "File selected (tap to change)" else "Select File to Share",
                                fontSize = 12.sp,
                                color = BridgeColors.TextPrimary,
                            )
                        }
                        OutlinedTextField(
                            value = textDraft,
                            onValueChange = { textDraft = it },
                            label = { Text("Or note / URL text", fontSize = 11.sp) },
                            maxLines = 3,
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                    OutlinedTextField(
                        value = pinDraft,
                        onValueChange = { pinDraft = it },
                        label = { Text("Optional PIN (blank = instant open)", fontSize = 11.sp) },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                    )
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.SpaceBetween, modifier = Modifier.fillMaxWidth()) {
                        Text("Burn after 1st use (30m expiry)", fontSize = 11.sp, color = BridgeColors.TextSecondary)
                        Switch(checked = burnAfterOne, onCheckedChange = { burnAfterOne = it })
                    }
                    Button(
                        onClick = {
                            runCatching {
                                webShareServer.createLink(
                                    mode = mode,
                                    uri = if (mode == "download") pickedUri else null,
                                    textContent = if (mode == "download") textDraft else "",
                                    pin = pinDraft,
                                    ttlMinutes = 30,
                                    maxUses = if (burnAfterOne) 1 else 0,
                                )
                            }.onSuccess { created ->
                                currentLink = created
                                activeLinks = webShareServer.listActiveLinks()
                                errorMsg = ""
                            }.onFailure { err ->
                                errorMsg = err.message ?: "Unable to start QR link"
                            }
                        },
                        colors = ButtonDefaults.buttonColors(containerColor = BridgeColors.TextPrimary, contentColor = BridgeColors.Background),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Text(if (mode == "receive") "Start Browser Drop QR" else "Generate Expiring QR Link", fontSize = 12.sp, fontWeight = FontWeight.SemiBold)
                    }
                }

                if (activeLinks.isNotEmpty()) {
                    Text("ACTIVE LINKS (${activeLinks.size})", fontSize = 10.sp, color = BridgeColors.TextSecondary)
                    activeLinks.forEach { item ->
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text(item.title, fontSize = 11.sp, color = BridgeColors.TextPrimary, maxLines = 1, modifier = Modifier.weight(1f))
                            TextButton(onClick = {
                                webShareServer.revokeLink(item.token)
                                if (currentLink?.token == item.token) currentLink = null
                                activeLinks = webShareServer.listActiveLinks()
                            }) {
                                Text("Revoke", fontSize = 11.sp, color = BridgeColors.Danger)
                            }
                        }
                    }
                }
            }
        },
        confirmButton = {
            TextButton(onClick = onDismiss) { Text("Close", color = BridgeColors.TextPrimary) }
        },
    )
}

@Composable
fun MobileRemoteBrowseDialog(
    peer: TrustedDevice?,
    client: BridgeClient,
    onDismiss: () -> Unit,
    onPulled: (String) -> Unit,
) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()

    var loading by remember { mutableStateOf(false) }
    var roots by remember { mutableStateOf<List<RemoteFolderRootRecord>>(emptyList()) }
    var activeFolder by remember { mutableStateOf<RemoteFolderRootRecord?>(null) }
    var subPath by remember { mutableStateOf("") }
    var entries by remember { mutableStateOf<List<RemoteEntryRecord>>(emptyList()) }
    var pullingPath by remember { mutableStateOf("") }
    var statusMsg by remember { mutableStateOf("") }
    var errorMsg by remember { mutableStateOf("") }

    fun loadRoots() {
        val target = peer ?: return
        loading = true
        errorMsg = ""
        activeFolder = null
        subPath = ""
        scope.launch(Dispatchers.IO) {
            runCatching { client.browsePeerRoots(target) }
                .onSuccess { list -> withContext(Dispatchers.Main) { roots = list; loading = false } }
                .onFailure { err -> withContext(Dispatchers.Main) { errorMsg = err.message ?: "Unable to connect"; loading = false } }
        }
    }

    fun openFolder(folder: RemoteFolderRootRecord, nextSub: String) {
        val target = peer ?: return
        loading = true
        errorMsg = ""
        scope.launch(Dispatchers.IO) {
            runCatching { client.browsePeerFolder(target, folder.id, nextSub) }
                .onSuccess { listing ->
                    withContext(Dispatchers.Main) {
                        activeFolder = folder
                        subPath = listing.subPath
                        entries = listing.entries
                        loading = false
                    }
                }
                .onFailure { err ->
                    withContext(Dispatchers.Main) {
                        errorMsg = err.message ?: "Unable to list folder"
                        loading = false
                    }
                }
        }
    }

    LaunchedEffect(peer?.deviceId) {
        if (peer != null) loadRoots()
    }

    AlertDialog(
        onDismissRequest = onDismiss,
        containerColor = BridgeColors.Surface,
        title = {
            Text(
                text = if (peer != null) "Files on ${peer.name}" else "Remote Folders",
                fontSize = 16.sp,
                fontWeight = FontWeight.SemiBold,
                color = BridgeColors.TextPrimary,
            )
        },
        text = {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                if (peer == null) {
                    Text("Pair and select your computer first.", fontSize = 12.sp, color = BridgeColors.TextSecondary)
                } else {
                    if (errorMsg.isNotBlank()) {
                        Text(errorMsg, fontSize = 11.sp, color = BridgeColors.Danger)
                    }
                    if (statusMsg.isNotBlank()) {
                        Text(statusMsg, fontSize = 11.sp, color = BridgeColors.Success)
                    }

                    val folder = activeFolder
                    if (folder != null) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text(
                                text = folder.name + if (subPath.isNotBlank()) "/$subPath" else "",
                                fontFamily = BridgeFontMono,
                                fontSize = 11.sp,
                                color = BridgeColors.TextPrimary,
                                modifier = Modifier.weight(1f),
                            )
                            TextButton(onClick = {
                                if (subPath.isBlank()) {
                                    activeFolder = null
                                    entries = emptyList()
                                } else {
                                    val parent = subPath.split('/').dropLast(1).joinToString("/")
                                    openFolder(folder, parent)
                                }
                            }) {
                                Text("Up", fontSize = 11.sp, color = BridgeColors.TextSecondary)
                            }
                        }

                        if (entries.isEmpty()) {
                            Text(if (loading) "Loading…" else "Folder is empty.", fontSize = 12.sp, color = BridgeColors.TextSecondary)
                        } else {
                            entries.forEach { entry ->
                                Surface(
                                    color = BridgeColors.Elevated,
                                    shape = RoundedCornerShape(6.dp),
                                    border = BorderStroke(1.dp, BridgeColors.Border),
                                    modifier = Modifier.fillMaxWidth(),
                                ) {
                                    Row(
                                        modifier = Modifier.padding(10.dp),
                                        horizontalArrangement = Arrangement.SpaceBetween,
                                        verticalAlignment = Alignment.CenterVertically,
                                    ) {
                                        Row(
                                            verticalAlignment = Alignment.CenterVertically,
                                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                                            modifier = Modifier.weight(1f).padding(end = 6.dp),
                                        ) {
                                            Icon(
                                                imageVector = if (entry.isDir) Icons.Outlined.Folder else Icons.Outlined.Description,
                                                contentDescription = null,
                                                tint = BridgeColors.TextSecondary,
                                                modifier = Modifier.size(16.dp),
                                            )
                                            Column {
                                                Text(entry.name, fontSize = 12.sp, color = BridgeColors.TextPrimary, maxLines = 1)
                                                if (!entry.isDir) {
                                                    Text("${entry.sizeBytes / 1024} KB", fontSize = 10.sp, color = BridgeColors.TextSecondary)
                                                }
                                            }
                                        }
                                        if (entry.isDir) {
                                            OutlinedButton(
                                                onClick = { openFolder(folder, entry.relPath) },
                                                border = BorderStroke(1.dp, BridgeColors.Border),
                                                contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                                            ) { Text("Open", fontSize = 11.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false) }
                                        } else {
                                            Button(
                                                enabled = pullingPath.isBlank(),
                                                onClick = {
                                                    pullingPath = entry.relPath
                                                    statusMsg = ""
                                                    errorMsg = ""
                                                    scope.launch(Dispatchers.IO) {
                                                        runCatching { client.pullPeerFile(context, peer, folder.id, entry.relPath) }
                                                            .onSuccess {
                                                                withContext(Dispatchers.Main) {
                                                                    pullingPath = ""
                                                                    statusMsg = "Saved \"${entry.name}\" to Downloads/Bridge & Inbox"
                                                                    onPulled(entry.name)
                                                                }
                                                            }
                                                            .onFailure { err ->
                                                                withContext(Dispatchers.Main) {
                                                                    pullingPath = ""
                                                                    errorMsg = err.message ?: "Pull failed"
                                                                }
                                                            }
                                                    }
                                                },
                                                colors = ButtonDefaults.buttonColors(containerColor = BridgeColors.TextPrimary, contentColor = BridgeColors.Background),
                                                contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                                            ) {
                                                Text(
                                                    text = if (pullingPath == entry.relPath) "…" else "Pull",
                                                    fontSize = 11.sp,
                                                    fontWeight = FontWeight.SemiBold,
                                                    maxLines = 1,
                                                    softWrap = false,
                                                )
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    } else if (roots.isEmpty()) {
                        Text(
                            text = if (loading) "Connecting over TLS 1.3…" else "No shared folders on ${peer.name}. On your computer open Bridge → Devices → Shared Folders → Choose & Share Folder.",
                            fontSize = 12.sp,
                            color = BridgeColors.TextSecondary,
                        )
                    } else {
                        roots.forEach { r ->
                            Surface(
                                color = BridgeColors.Elevated,
                                shape = RoundedCornerShape(6.dp),
                                border = BorderStroke(1.dp, BridgeColors.Border),
                                modifier = Modifier.fillMaxWidth(),
                            ) {
                                Row(
                                    modifier = Modifier.padding(10.dp),
                                    horizontalArrangement = Arrangement.SpaceBetween,
                                    verticalAlignment = Alignment.CenterVertically,
                                ) {
                                    Text(r.name, fontSize = 13.sp, fontWeight = FontWeight.Medium, color = BridgeColors.TextPrimary)
                                    OutlinedButton(
                                        onClick = { openFolder(r, "") },
                                        border = BorderStroke(1.dp, BridgeColors.Border),
                                        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 4.dp),
                                    ) { Text("Browse", fontSize = 11.sp, color = BridgeColors.TextPrimary, maxLines = 1, softWrap = false) }
                                }
                            }
                        }
                    }
                }
            }
        },
        confirmButton = {
            TextButton(onClick = onDismiss) { Text("Close", color = BridgeColors.TextPrimary) }
        },
    )
}
