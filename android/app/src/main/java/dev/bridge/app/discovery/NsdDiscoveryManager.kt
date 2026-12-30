package dev.bridge.app.discovery

import android.content.Context
import android.net.nsd.NsdManager
import android.net.nsd.NsdServiceInfo
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import java.net.Inet4Address
import java.net.NetworkInterface

data class DiscoveredDevice(
    val deviceId: String,
    val name: String,
    val os: String,
    val host: String,
    val port: Int,
    val online: Boolean = true,
    val batteryLevel: Int? = null,
    val charging: Boolean? = null,
)

/**
 * Registers `_bridge._tcp.` via Android NsdManager and discovers Bridge desktop/mobile peers on the LAN,
 * filtering out self-advertisements and stale mDNS ghosts on the same host:port.
 */
class NsdDiscoveryManager(
    context: Context,
    private val localDeviceId: String,
    private val localName: String,
    private val listenPort: Int,
) {
    companion object {
        const val SERVICE_TYPE = "_bridge._tcp."
    }

    private val nsd = context.getSystemService(Context.NSD_SERVICE) as NsdManager
    private val _peers = MutableStateFlow<List<DiscoveredDevice>>(emptyList())
    val peers: StateFlow<List<DiscoveredDevice>> = _peers.asStateFlow()
    private val peerLock = Any()

    fun recordProbedPeer(device: DiscoveredDevice) {
        synchronized(peerLock) {
            _peers.value = _peers.value.filterNot {
                it.deviceId == device.deviceId || (it.host == device.host && it.port == device.port)
            } + device.copy(online = true)
        }
    }

    fun markProbedPeerOffline(deviceId: String) {
        synchronized(peerLock) {
            _peers.value = _peers.value.map {
                if (it.deviceId == deviceId) it.copy(online = false) else it
            }
        }
    }

    private var regListener: NsdManager.RegistrationListener? = null
    private var discListener: NsdManager.DiscoveryListener? = null

    fun start() {
        registerService()
        startDiscovery()
    }

    fun stop() {
        regListener?.let { runCatching { nsd.unregisterService(it) } }
        discListener?.let { runCatching { nsd.stopServiceDiscovery(it) } }
        regListener = null
        discListener = null
    }

    private fun isLocalAddress(host: String, port: Int): Boolean {
        if (port != listenPort) return false
        if (host == "127.0.0.1" || host == "::1") return true
        return runCatching {
            val ifaces = NetworkInterface.getNetworkInterfaces()
            while (ifaces.hasMoreElements()) {
                val iface = ifaces.nextElement()
                val addrs = iface.inetAddresses
                while (addrs.hasMoreElements()) {
                    val addr = addrs.nextElement()
                    if (addr is Inet4Address && addr.hostAddress == host) {
                        return@runCatching true
                    }
                }
            }
            false
        }.getOrDefault(false)
    }

    private fun registerService() {
        val info = NsdServiceInfo().apply {
            serviceName = "bridge-${localDeviceId.take(12)}"
            serviceType = SERVICE_TYPE
            port = listenPort
            setAttribute("v", "1")
            setAttribute("id", localDeviceId)
            setAttribute("name", localName.take(64))
            setAttribute("os", "android")
            setAttribute("port", listenPort.toString())
        }
        val listener = object : NsdManager.RegistrationListener {
            override fun onServiceRegistered(serviceInfo: NsdServiceInfo) {}
            override fun onRegistrationFailed(serviceInfo: NsdServiceInfo, errorCode: Int) {}
            override fun onServiceUnregistered(serviceInfo: NsdServiceInfo) {}
            override fun onUnregistrationFailed(serviceInfo: NsdServiceInfo, errorCode: Int) {}
        }
        regListener = listener
        runCatching { nsd.registerService(info, NsdManager.PROTOCOL_DNS_SD, listener) }
    }

    private fun startDiscovery() {
        val listener = object : NsdManager.DiscoveryListener {
            override fun onDiscoveryStarted(regType: String) {}
            override fun onDiscoveryStopped(serviceType: String) {}
            override fun onStartDiscoveryFailed(serviceType: String, errorCode: Int) {}
            override fun onStopDiscoveryFailed(serviceType: String, errorCode: Int) {}

            override fun onServiceFound(serviceInfo: NsdServiceInfo) {
                if (serviceInfo.serviceType != SERVICE_TYPE) return
                // Skip our own NSD instance name before even resolving.
                if (serviceInfo.serviceName == "bridge-${localDeviceId.take(12)}") return

                @Suppress("DEPRECATION")
                nsd.resolveService(serviceInfo, object : NsdManager.ResolveListener {
                    override fun onResolveFailed(si: NsdServiceInfo, errorCode: Int) {}
                    override fun onServiceResolved(resolved: NsdServiceInfo) {
                        val attrs = resolved.attributes
                        val devId = attrs["id"]?.toString(Charsets.UTF_8) ?: return
                        if (devId == localDeviceId) return
                        @Suppress("DEPRECATION")
                        val host = resolved.host?.hostAddress ?: return
                        val port = resolved.port
                        if (isLocalAddress(host, port)) return

                        val name = attrs["name"]?.toString(Charsets.UTF_8) ?: resolved.serviceName
                        val os = attrs["os"]?.toString(Charsets.UTF_8) ?: "unknown"

                        // Deduplicate both by deviceId and host:port so stale mDNS ghosts never double-appear.
                        synchronized(peerLock) {
                            val updated = _peers.value.filterNot {
                                it.deviceId == devId || (it.host == host && it.port == port)
                            } + DiscoveredDevice(
                                deviceId = devId,
                                name = name,
                                os = os,
                                host = host,
                                port = port,
                                online = true,
                            )
                            _peers.value = updated
                        }
                    }
                })
            }

            override fun onServiceLost(serviceInfo: NsdServiceInfo) {
                val idPrefix = serviceInfo.serviceName.removePrefix("bridge-")
                synchronized(peerLock) {
                    _peers.value = _peers.value.map {
                        if (it.deviceId.startsWith(idPrefix)) it.copy(online = false) else it
                    }
                }
            }
        }
        discListener = listener
        runCatching { nsd.discoverServices(SERVICE_TYPE, NsdManager.PROTOCOL_DNS_SD, listener) }
    }
}
