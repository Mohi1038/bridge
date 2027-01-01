package discovery

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bridge-connect/bridge/core/internal/crypto"
	"github.com/grandcat/zeroconf"
)

const ServiceType = "_bridge._tcp"

// DiscoveredPeer describes a Bridge instance discovered on the local network or probed manually.
type DiscoveredPeer struct {
	DeviceID     string   `json:"deviceId"`
	ShortID      string   `json:"shortId"`
	Name         string   `json:"name"`
	OS           string   `json:"os"`
	PublicKeyB64 string   `json:"publicKeyB64,omitempty"`
	CertSHA256   string   `json:"certSha256,omitempty"`
	Addresses    []string `json:"addresses"`
	Port         int      `json:"port"`
	Source       string   `json:"source"`              // "mdns" | "manual" | "trusted" | "relay"
	Transport    string   `json:"transport,omitempty"` // "lan" | "vpn" | "relay"
	Online       bool     `json:"online"`
	LastSeenAt   int64    `json:"lastSeenAt"`
	LatencyMs    int64    `json:"latencyMs,omitempty"`
	BatteryLevel *int     `json:"batteryLevel,omitempty"`
	Charging     *bool    `json:"charging,omitempty"`
}

// HealthInfo is returned by GET /v1/health on every Bridge node.
type HealthInfo struct {
	ProtocolVersion string `json:"protocolVersion"`
	DeviceID        string `json:"deviceId"`
	Name            string `json:"name"`
	OS              string `json:"os"`
	PublicKeyB64    string `json:"publicKeyB64"`
	CertSHA256      string `json:"certSha256"`
	Port            int    `json:"port"`
	BatteryLevel    *int   `json:"batteryLevel,omitempty"`
	Charging        *bool  `json:"charging,omitempty"`
}

// DiagnosticReport summarizes connectivity checks to a target endpoint.
type DiagnosticReport struct {
	Address       string `json:"address"`
	TCPReachable  bool   `json:"tcpReachable"`
	TCPLatencyMs  int64  `json:"tcpLatencyMs"`
	TLS13Verified bool   `json:"tls13Verified"`
	PeerID        string `json:"peerId,omitempty"`
	PeerName      string `json:"peerName,omitempty"`
	CertSHA256    string `json:"certSha256,omitempty"`
	Error         string `json:"error,omitempty"`
}

// Service manages mDNS advertisement, peer discovery, and manual IP probing.
type Service struct {
	mu         sync.RWMutex
	identity   *crypto.Identity
	deviceName string
	osName     string
	port       int
	peers      map[string]*DiscoveredPeer
	server     *zeroconf.Server
	cancel     context.CancelFunc
	onUpdate   func([]DiscoveredPeer)
}

// NewService creates a discovery service for the local node.
func NewService(identity *crypto.Identity, deviceName, osName string, port int, onUpdate func([]DiscoveredPeer)) *Service {
	return &Service{
		identity:   identity,
		deviceName: deviceName,
		osName:     osName,
		port:       port,
		peers:      make(map[string]*DiscoveredPeer),
		onUpdate:   onUpdate,
	}
}

// UpdateName updates the advertised device name (restart advertisement if active).
func (s *Service) UpdateName(name string) {
	s.mu.Lock()
	s.deviceName = name
	s.mu.Unlock()
}

// Start begins mDNS advertisement and continuous browsing until ctx is cancelled or Stop is called.
func (s *Service) Start(ctx context.Context) error {
	s.mu.Lock()
	if s.cancel != nil {
		s.cancel()
	}
	subCtx, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	name := s.deviceName
	osName := s.osName
	port := s.port
	s.mu.Unlock()

	txt := []string{
		"v=1",
		"id=" + s.identity.DeviceID,
		"name=" + sanitizeTXT(name),
		"os=" + osName,
		"port=" + strconv.Itoa(port),
	}

	instanceName := fmt.Sprintf("bridge-%s", s.identity.DeviceID[:12])
	srv, err := zeroconf.Register(instanceName, ServiceType, "local.", port, txt, nil)
	if err != nil {
		// Non-fatal on restricted networks; manual IP & QR remain functional.
		srv = nil
	}
	s.mu.Lock()
	s.server = srv
	s.mu.Unlock()

	go s.browseLoop(subCtx)
	return nil
}

// Stop shuts down mDNS advertisement and browsing.
func (s *Service) Stop() {
	s.mu.Lock()
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	if s.server != nil {
		s.server.Shutdown()
		s.server = nil
	}
	s.mu.Unlock()
}

// ListPeers returns a snapshot of currently known peers.
func (s *Service) ListPeers() []DiscoveredPeer {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]DiscoveredPeer, 0, len(s.peers))
	now := time.Now().UnixMilli()
	for _, p := range s.peers {
		cp := *p
		if now-cp.LastSeenAt > 90_000 {
			cp.Online = false
		}
		out = append(out, cp)
	}
	return out
}

// LocalEndpoints returns reachable local IPv4/IPv6 host:port addresses for QR generation.
func LocalEndpoints(port int) []string {
	var eps []string
	ifaces, err := net.Interfaces()
	if err != nil {
		return []string{fmt.Sprintf("127.0.0.1:%d", port)}
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok || ipNet.IP == nil {
				continue
			}
			ip4 := ipNet.IP.To4()
			if ip4 != nil {
				eps = append(eps, net.JoinHostPort(ip4.String(), strconv.Itoa(port)))
			}
		}
	}
	if len(eps) == 0 {
		if hn, err := os.Hostname(); err == nil && hn != "" {
			eps = append(eps, net.JoinHostPort(hn, strconv.Itoa(port)))
		} else {
			eps = append(eps, fmt.Sprintf("127.0.0.1:%d", port))
		}
	}
	return eps
}

// ProbeEndpoint connects directly to a host:port over TLS 1.3, fetches /v1/health,
// verifies that the peer certificate binds to the reported DeviceID, and records the peer.
func (s *Service) ProbeEndpoint(ctx context.Context, addr string) (DiscoveredPeer, DiagnosticReport, error) {
	report := DiagnosticReport{Address: addr}
	start := time.Now()
	dialer := &net.Dialer{Timeout: 4 * time.Second}
	rawConn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		report.Error = err.Error()
		return DiscoveredPeer{}, report, err
	}
	report.TCPReachable = true
	report.TCPLatencyMs = time.Since(start).Milliseconds()
	rawConn.Close()

	var observedDevID, observedCertHash, observedPubB64 string
	tlsCfg := s.identity.ClientTLSConfig("", "")
	tr := &http.Transport{
		TLSClientConfig: tlsCfg,
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{
		Timeout:   5 * time.Second,
		Transport: tr,
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+addr+"/v1/health", nil)
	if err != nil {
		report.Error = err.Error()
		return DiscoveredPeer{}, report, err
	}
	resp, err := client.Do(req)
	if err != nil {
		report.Error = err.Error()
		return DiscoveredPeer{}, report, err
	}
	defer resp.Body.Close()

	if resp.TLS != nil && len(resp.TLS.PeerCertificates) > 0 {
		observedDevID, observedCertHash, observedPubB64, err = crypto.ExtractDeviceIDFromCert(resp.TLS.PeerCertificates[0])
		if err != nil {
			report.Error = err.Error()
			return DiscoveredPeer{}, report, err
		}
		report.TLS13Verified = resp.TLS.Version == tls.VersionTLS13
	}

	var info HealthInfo
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		report.Error = err.Error()
		return DiscoveredPeer{}, report, err
	}
	if observedDevID != "" && info.DeviceID != observedDevID {
		err = fmt.Errorf("identity spoofing detected: cert=%s health=%s", observedDevID, info.DeviceID)
		report.Error = err.Error()
		return DiscoveredPeer{}, report, err
	}

	report.PeerID = info.DeviceID
	report.PeerName = info.Name
	report.CertSHA256 = observedCertHash

	host, portStr, _ := net.SplitHostPort(addr)
	portNum, _ := strconv.Atoi(portStr)
	if portNum == 0 {
		portNum = info.Port
	}

	peer := DiscoveredPeer{
		DeviceID:     info.DeviceID,
		ShortID:      crypto.ShortFingerprint(info.DeviceID),
		Name:         info.Name,
		OS:           info.OS,
		PublicKeyB64: observedPubB64,
		CertSHA256:   observedCertHash,
		Addresses:    []string{host},
		Port:         portNum,
		Source:       "manual",
		Online:       true,
		LastSeenAt:   time.Now().UnixMilli(),
		LatencyMs:    report.TCPLatencyMs,
		BatteryLevel: info.BatteryLevel,
		Charging:     info.Charging,
	}

	if peer.DeviceID != s.identity.DeviceID {
		s.removeStalePeersByAddr(host, portNum, peer.DeviceID)
		s.upsertPeer(peer)
	}
	return peer, report, nil
}

// ProbeTrustedEndpoint probes a known trusted peer endpoint directly over TLS 1.3 and records it
// with source "trusted" (preserving a fresh "mdns" source if already present).
func (s *Service) ProbeTrustedEndpoint(ctx context.Context, addr string) (DiscoveredPeer, error) {
	peer, _, err := s.ProbeEndpoint(ctx, addr)
	if err != nil {
		return DiscoveredPeer{}, err
	}
	if peer.DeviceID == "" || peer.DeviceID == s.identity.DeviceID {
		return peer, nil
	}
	now := time.Now().UnixMilli()
	s.mu.RLock()
	existing := s.peers[peer.DeviceID]
	keepMDNS := existing != nil && existing.Source == "mdns" && (now-existing.LastSeenAt) < 90_000
	s.mu.RUnlock()
	if keepMDNS {
		peer.Source = "mdns"
	} else {
		peer.Source = "trusted"
	}
	s.upsertPeer(peer)
	return peer, nil
}

// RecordPeerSeen merges an observed peer into the live discovery table, marks it online,
// and notifies listeners immediately.
func (s *Service) RecordPeerSeen(peer DiscoveredPeer) {
	if peer.DeviceID == "" || peer.DeviceID == s.identity.DeviceID {
		return
	}
	now := time.Now().UnixMilli()
	s.mu.Lock()
	if existing, ok := s.peers[peer.DeviceID]; ok {
		if peer.Name == "" {
			peer.Name = existing.Name
		}
		if peer.OS == "" {
			peer.OS = existing.OS
		}
		if peer.PublicKeyB64 == "" {
			peer.PublicKeyB64 = existing.PublicKeyB64
		}
		if peer.CertSHA256 == "" {
			peer.CertSHA256 = existing.CertSHA256
		}
		if len(peer.Addresses) == 0 {
			peer.Addresses = existing.Addresses
		}
		if peer.Port == 0 {
			peer.Port = existing.Port
		}
		if peer.LatencyMs == 0 {
			peer.LatencyMs = existing.LatencyMs
		}
		if peer.Source == "" {
			peer.Source = existing.Source
		}
		if peer.BatteryLevel == nil {
			peer.BatteryLevel = existing.BatteryLevel
		}
		if peer.Charging == nil {
			peer.Charging = existing.Charging
		}
	}
	if peer.ShortID == "" {
		peer.ShortID = crypto.ShortFingerprint(peer.DeviceID)
	}
	if peer.Transport == "" {
		if peer.Source == "relay" {
			peer.Transport = "relay"
		} else if len(peer.Addresses) > 0 {
			peer.Transport = ClassifyTransport(peer.Addresses[0])
		} else {
			peer.Transport = "lan"
		}
	}
	peer.Online = true
	peer.LastSeenAt = now
	s.peers[peer.DeviceID] = &peer
	snapshot := make([]DiscoveredPeer, 0, len(s.peers))
	for _, p := range s.peers {
		snapshot = append(snapshot, *p)
	}
	cb := s.onUpdate
	s.mu.Unlock()

	if cb != nil {
		cb(snapshot)
	}
}

// IsLocalEndpoint reports whether host:port points to this local Bridge node.
func (s *Service) IsLocalEndpoint(host string, port int) bool {
	return s.isLocalEndpoint(host, port)
}

// RemovePeer removes a peer from the discovery table and notifies listeners.
func (s *Service) RemovePeer(deviceID string) {
	s.mu.Lock()
	if _, exists := s.peers[deviceID]; !exists {
		s.mu.Unlock()
		return
	}
	delete(s.peers, deviceID)
	snapshot := make([]DiscoveredPeer, 0, len(s.peers))
	for _, p := range s.peers {
		snapshot = append(snapshot, *p)
	}
	cb := s.onUpdate
	s.mu.Unlock()

	if cb != nil {
		cb(snapshot)
	}
}

func (s *Service) browseLoop(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		resolver, err := zeroconf.NewResolver(nil)
		if err != nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
				continue
			}
		}

		entries := make(chan *zeroconf.ServiceEntry, 16)
		browseCtx, cancelBrowse := context.WithTimeout(ctx, 12*time.Second)

		go func() {
			for entry := range entries {
				s.handleEntry(ctx, entry)
			}
		}()

		_ = resolver.Browse(browseCtx, ServiceType, "local.", entries)
		<-browseCtx.Done()
		cancelBrowse()

		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}

func (s *Service) handleEntry(ctx context.Context, entry *zeroconf.ServiceEntry) {
	if entry == nil {
		return
	}
	kv := parseTXT(entry.Text)
	devID := kv["id"]
	if devID == "" || devID == s.identity.DeviceID {
		return
	}
	var addrs []string
	for _, ip := range entry.AddrIPv4 {
		addrs = append(addrs, ip.String())
	}
	if len(addrs) == 0 {
		for _, ip := range entry.AddrIPv6 {
			addrs = append(addrs, ip.String())
		}
	}
	if len(addrs) == 0 {
		return
	}

	port := entry.Port
	if p, err := strconv.Atoi(kv["port"]); err == nil && p > 0 {
		port = p
	}

	peer := DiscoveredPeer{
		DeviceID:   devID,
		ShortID:    crypto.ShortFingerprint(devID),
		Name:       kv["name"],
		OS:         kv["os"],
		Addresses:  addrs,
		Port:       port,
		Source:     "mdns",
		Online:     true,
		LastSeenAt: time.Now().UnixMilli(),
	}
	if peer.Name == "" {
		peer.Name = entry.Instance
	}

	// Probe health over TLS 1.3 to fetch verified public key and cert pin.
	addr := net.JoinHostPort(addrs[0], strconv.Itoa(port))
	if s.isLocalEndpoint(addrs[0], port) {
		return
	}
	if probed, _, err := s.ProbeEndpoint(ctx, addr); err == nil {
		probed.Source = "mdns"
		probed.Addresses = addrs
		s.removeStalePeersByAddr(addrs[0], port, probed.DeviceID)
		s.upsertPeer(probed)
		return
	}
	// If probing failed, do not resurrect a stale ghost for an address already owned by a live peer.
	if s.hasOtherPeerAtAddr(addrs[0], port, devID) {
		return
	}
	s.upsertPeer(peer)
}

func (s *Service) isLocalEndpoint(host string, port int) bool {
	if port != s.port {
		return false
	}
	for _, ep := range LocalEndpoints(s.port) {
		h, _, err := net.SplitHostPort(ep)
		if err == nil && h == host {
			return true
		}
	}
	return host == "127.0.0.1" || host == "::1"
}

func (s *Service) removeStalePeersByAddr(host string, port int, keepDeviceID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, p := range s.peers {
		if id == keepDeviceID || p.Port != port {
			continue
		}
		for _, a := range p.Addresses {
			if a == host {
				delete(s.peers, id)
				break
			}
		}
	}
}

func (s *Service) hasOtherPeerAtAddr(host string, port int, skipID string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for id, p := range s.peers {
		if id == skipID || p.Port != port {
			continue
		}
		for _, a := range p.Addresses {
			if a == host {
				return true
			}
		}
	}
	return false
}

func (s *Service) upsertPeer(peer DiscoveredPeer) {
	if peer.Transport == "" {
		if peer.Source == "relay" {
			peer.Transport = "relay"
		} else if len(peer.Addresses) > 0 {
			peer.Transport = ClassifyTransport(peer.Addresses[0])
		} else {
			peer.Transport = "lan"
		}
	}
	s.mu.Lock()
	s.peers[peer.DeviceID] = &peer
	snapshot := make([]DiscoveredPeer, 0, len(s.peers))
	for _, p := range s.peers {
		snapshot = append(snapshot, *p)
	}
	cb := s.onUpdate
	s.mu.Unlock()

	if cb != nil {
		cb(snapshot)
	}
}

func parseTXT(records []string) map[string]string {
	out := make(map[string]string, len(records))
	for _, r := range records {
		if k, v, ok := strings.Cut(r, "="); ok {
			out[k] = v
		}
	}
	return out
}

func sanitizeTXT(v string) string {
	v = strings.ReplaceAll(v, "\n", " ")
	v = strings.ReplaceAll(v, "\r", " ")
	if len(v) > 64 {
		return v[:64]
	}
	return v
}

// ClassifyTransport distinguishes Direct LAN, VPN/Tailnet (CGNAT 100.64/10 & Tailscale IPv6), and Relay paths.
func ClassifyTransport(hostOrAddr string) string {
	host := strings.TrimSpace(hostOrAddr)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if strings.Contains(host, "relay.bridge.internal") || host == "relay" {
		return "relay"
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return "lan"
	}
	if ip4 := ip.To4(); ip4 != nil {
		// RFC 6598 100.64.0.0/10 CGNAT space used by Tailscale, Headscale, Netbird.
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
			return "vpn"
		}
		if ip4.IsPrivate() || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() {
			return "lan"
		}
		return "wan"
	}
	// Tailscale ULA fd7a:115c:a1e0::/48.
	if len(ip) == net.IPv6len && ip[0] == 0xfd && ip[1] == 0x7a && ip[2] == 0x11 && ip[3] == 0x5c {
		return "vpn"
	}
	return "lan"
}
