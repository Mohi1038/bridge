package bridge

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bridge-connect/bridge/core/internal/automate"
	"github.com/bridge-connect/bridge/core/internal/browse"
	"github.com/bridge-connect/bridge/core/internal/clipboard"
	"github.com/bridge-connect/bridge/core/internal/crypto"
	"github.com/bridge-connect/bridge/core/internal/discovery"
	"github.com/bridge-connect/bridge/core/internal/extapi"
	"github.com/bridge-connect/bridge/core/internal/handoff"
	"github.com/bridge-connect/bridge/core/internal/inbox"
	"github.com/bridge-connect/bridge/core/internal/intel"
	"github.com/bridge-connect/bridge/core/internal/pairing"
	"github.com/bridge-connect/bridge/core/internal/relay"
	"github.com/bridge-connect/bridge/core/internal/search"
	"github.com/bridge-connect/bridge/core/internal/server"
	"github.com/bridge-connect/bridge/core/internal/storage"
	"github.com/bridge-connect/bridge/core/internal/transfer"
	"github.com/bridge-connect/bridge/core/internal/webshare"
)

const DefaultPort = 53317

// Config configures a Bridge Engine instance.
type Config struct {
	DataDir     string
	DownloadDir string
	DeviceName  string
	OSName      string
	ListenAddr  string // e.g. ":53317" or "127.0.0.1:0" for tests
	DisableMDNS bool
	ChunkSize   int64
}

// LocalIdentityInfo exposes public identity metadata to the UI.
type LocalIdentityInfo struct {
	DeviceID         string   `json:"deviceId"`
	ShortFingerprint string   `json:"shortFingerprint"`
	PublicKeyB64     string   `json:"publicKeyB64"`
	CertSHA256       string   `json:"certSha256"`
	Name             string   `json:"name"`
	OS               string   `json:"os"`
	Port             int      `json:"port"`
	Endpoints        []string `json:"endpoints"`
}

// QRResult returns both structured QR metadata and the encoded bridge://pair URI.
type QRResult struct {
	Payload pairing.QRPayload `json:"payload"`
	URI     string            `json:"uri"`
}

// Engine is the top-level coordinator consumed by the desktop (Wails) app and tests.
type Engine struct {
	mu        sync.RWMutex
	cfg       Config
	identity  *crypto.Identity
	store     *storage.Store
	settings  storage.Settings
	pairing   *pairing.Manager
	clipboard *clipboard.Manager
	inbox     *inbox.Service
	handoff   *handoff.Service
	search    *search.Service
	automate  *automate.Service
	browse    *browse.Service
	webshare  *webshare.Service
	extapi    *extapi.Server
	relay     *relay.Client
	discovery *discovery.Service
	node      *server.Node
	listeners []func(server.Event)
	ctx       context.Context
	cancel    context.CancelFunc
}

// NewEngine initializes storage, cryptographic identity, discovery, pairing, and the TLS 1.3 node.
func NewEngine(cfg Config) (*Engine, error) {
	if cfg.DataDir == "" {
		home, _ := os.UserHomeDir()
		cfg.DataDir = filepath.Join(home, ".bridge")
	}
	if cfg.DownloadDir == "" {
		home, _ := os.UserHomeDir()
		cfg.DownloadDir = filepath.Join(home, "Downloads", "Bridge")
	}
	if cfg.DeviceName == "" {
		hn, _ := os.Hostname()
		if hn == "" {
			hn = "Bridge Device"
		}
		cfg.DeviceName = hn
	}
	if cfg.OSName == "" {
		cfg.OSName = runtime.GOOS
	}
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = fmt.Sprintf(":%d", DefaultPort)
	}
	if cfg.ChunkSize <= 0 {
		cfg.ChunkSize = transfer.DefaultChunkSize
	}

	id, err := crypto.LoadOrCreateIdentity(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	store, err := storage.Open(cfg.DataDir)
	if err != nil {
		return nil, err
	}

	defaults := storage.Settings{
		DeviceName:            cfg.DeviceName,
		DownloadDir:           cfg.DownloadDir,
		Port:                  DefaultPort,
		ConflictPolicy:        storage.ConflictRename,
		AutoAcceptTrusted:     false,
		ClipboardSync:         false, // Strictly opt-in
		QuietMode:             false,
		LaunchAtStartup:       false,
		ExcludedClipboardApps: []string{"1Password", "Bitwarden", "Keychain Access", "KeePassXC"},
	}
	settings, err := store.GetSettings(defaults)
	if err != nil {
		store.Close()
		return nil, err
	}

	e := &Engine{
		cfg:       cfg,
		identity:  id,
		store:     store,
		settings:  settings,
		pairing:   pairing.NewManager(id, store),
		clipboard: clipboard.NewManager(store),
		inbox:     inbox.NewService(store),
	}
	e.handoff = handoff.NewService(store, e.inbox)
	e.search = search.NewService(store)
	e.browse = browse.NewService(store)
	e.automate = automate.NewService(store, e.inbox, e.handoff, e.GetSettings, func(evType string, payload any) {
		e.broadcastEvent(server.Event{Type: evType, Payload: payload})
	})
	bindHost := ""
	if strings.HasPrefix(cfg.ListenAddr, "127.0.0.1:") {
		bindHost = "127.0.0.1"
	}
	e.webshare = webshare.NewService(store, e.inbox, e.GetSettings, func(evType string, payload any) {
		e.broadcastEvent(server.Event{Type: evType, Payload: payload})
	}, bindHost)

	stagingDir := filepath.Join(cfg.DataDir, "staging")
	e.node = server.NewNode(id, store, e.pairing, e.clipboard, e.inbox, e.handoff, stagingDir, cfg.OSName, e.GetSettings, e.broadcastEvent)
	e.node.SetBrowseService(e.browse)
	extSrv, err := extapi.NewServer(
		store,
		e.GetSettings,
		func(hCtx context.Context, deviceID, contentType, title, rawURL, selectedText, note string, tags []string) (storage.HandoffPackage, error) {
			return e.SendHandoff(hCtx, deviceID, contentType, title, rawURL, selectedText, note, "", tags)
		},
		func(title, body string, tags []string) (storage.InboxItem, error) {
			return e.CreateInboxNote(title, body, tags)
		},
	)
	if err != nil {
		store.Close()
		return nil, err
	}
	e.extapi = extSrv
	e.relay = relay.NewClient(id, func(peerID string) bool {
		dev, err := store.GetTrustedDevice(peerID)
		return err == nil && dev != nil && !dev.Revoked
	}, func(rawConn net.Conn) {
		e.node.AcceptRelayConn(rawConn)
	})
	e.node.SetRelayDialer(e.relay.DialPeer)
	return e, nil
}

// Start starts the TLS 1.3 HTTPS server and optional mDNS discovery service.
func (e *Engine) Start(ctx context.Context) error {
	subCtx, cancel := context.WithCancel(ctx)
	e.mu.Lock()
	e.ctx = subCtx
	e.cancel = cancel
	e.mu.Unlock()

	if _, err := e.store.RecoverInterruptedTransfers(); err != nil {
		return err
	}
	_, _ = e.inbox.PurgeExpiredTrash(inbox.DefaultTrashRetention)
	_ = e.automate.SeedDefaultTemplates()
	if hits, err := e.search.Search(storage.SearchQuery{Limit: 1}); err == nil && len(hits) == 0 {
		_ = e.search.Reindex()
	}

	if err := e.node.Start(e.cfg.ListenAddr); err != nil {
		return err
	}
	extPort := extapi.DefaultLoopbackPort
	if strings.HasSuffix(e.cfg.ListenAddr, ":0") {
		extPort = 0
	}
	if e.extapi != nil {
		_ = e.extapi.Start(extPort)
	}

	port := e.node.Port()
	e.mu.Lock()
	e.settings.Port = port
	e.mu.Unlock()

	e.discovery = discovery.NewService(e.identity, e.GetSettings().DeviceName, e.cfg.OSName, port, func(peers []discovery.DiscoveredPeer) {
		e.broadcastEvent(server.Event{Type: "discovery:updated", Payload: peers})
	})
	if !e.cfg.DisableMDNS {
		_ = e.discovery.Start(subCtx)
	}
	go e.trustedPresenceLoop(subCtx)
	curCfg := e.GetSettings()
	if curCfg.RemoteRelayEnabled && curCfg.RelayServerURL != "" {
		e.relay.Configure(subCtx, true, curCfg.RelayServerURL)
	}
	return nil
}

// Stop shuts down discovery, the TLS server, and SQLite cleanly.
func (e *Engine) Stop(ctx context.Context) error {
	e.mu.Lock()
	cancel := e.cancel
	e.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if e.discovery != nil {
		e.discovery.Stop()
	}
	if e.webshare != nil {
		e.webshare.Stop()
	}
	if e.extapi != nil {
		_ = e.extapi.Stop(ctx)
	}
	if e.relay != nil {
		e.relay.Stop()
	}
	if e.node != nil {
		_ = e.node.Stop(ctx)
	}
	if e.store != nil {
		return e.store.Close()
	}
	return nil
}

// Subscribe registers a callback for real-time engine events.
func (e *Engine) Subscribe(fn func(server.Event)) {
	e.mu.Lock()
	e.listeners = append(e.listeners, fn)
	e.mu.Unlock()
}

func (e *Engine) broadcastEvent(ev server.Event) {
	if ev.Type == "device:paired" {
		var dev storage.TrustedDevice
		ok := false
		if d, isVal := ev.Payload.(storage.TrustedDevice); isVal {
			dev = d
			ok = true
		} else if dPtr, isPtr := ev.Payload.(*storage.TrustedDevice); isPtr && dPtr != nil {
			dev = *dPtr
			ok = true
		}
		if ok {
			e.markTrustedPeerOnline(dev)
			e.mu.RLock()
			parentCtx := e.ctx
			e.mu.RUnlock()
			if parentCtx != nil {
				go e.probeTrustedPeers(parentCtx)
			}
		}
	}

	e.mu.RLock()
	ls := make([]func(server.Event), len(e.listeners))
	copy(ls, e.listeners)
	e.mu.RUnlock()
	for _, fn := range ls {
		fn(ev)
	}
	e.dispatchAutomation(ev)

	if ev.Type == "peer:presence" {
		e.broadcastEvent(server.Event{Type: "discovery:updated", Payload: e.ListDiscoveredPeers()})
	}
}

func (e *Engine) dispatchAutomation(ev server.Event) {
	if e.automate == nil {
		return
	}
	switch ev.Type {
	case "inbox:updated":
		if item, ok := ev.Payload.(storage.InboxItem); ok {
			e.automate.HandleInboxAdded(item)
		} else if itemPtr, ok := ev.Payload.(*storage.InboxItem); ok && itemPtr != nil {
			e.automate.HandleInboxAdded(*itemPtr)
		}
	case "transfer:updated":
		if trPtr, ok := ev.Payload.(*storage.TransferRecord); ok && trPtr != nil && trPtr.Status == storage.StatusCompleted {
			e.automate.HandleTransferCompleted(*trPtr)
		} else if tr, ok := ev.Payload.(storage.TransferRecord); ok && tr.Status == storage.StatusCompleted {
			e.automate.HandleTransferCompleted(tr)
		}
	case "handoff:received":
		if pkg, ok := ev.Payload.(storage.HandoffPackage); ok {
			e.automate.HandleHandoffReceived(pkg)
		}
	case "clipboard:received":
		if entry, ok := ev.Payload.(storage.ClipboardEntry); ok {
			e.automate.HandleClipboardReceived(entry)
		}
	}
}

// Addr returns the listening host:port of the node.
func (e *Engine) Addr() string {
	return e.node.Addr()
}

// Identity returns public identity and local endpoint details.
func (e *Engine) Identity() LocalIdentityInfo {
	cfg := e.GetSettings()
	port := e.node.Port()
	return LocalIdentityInfo{
		DeviceID:         e.identity.DeviceID,
		ShortFingerprint: crypto.ShortFingerprint(e.identity.DeviceID),
		PublicKeyB64:     e.identity.PublicKeyBase64(),
		CertSHA256:       e.identity.CertSHA256,
		Name:             cfg.DeviceName,
		OS:               e.cfg.OSName,
		Port:             port,
		Endpoints:        discovery.LocalEndpoints(port),
	}
}

// GetSettings returns a thread-safe copy of current settings.
func (e *Engine) GetSettings() storage.Settings {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.settings
}

// UpdateSettings persists new settings to SQLite and dynamically rebinds the listener if Port changed.
func (e *Engine) UpdateSettings(s storage.Settings) error {
	if s.DeviceName == "" {
		return errors.New("device name cannot be empty")
	}
	if s.DownloadDir == "" {
		return errors.New("download directory cannot be empty")
	}
	if s.Port < 1024 || s.Port > 65535 {
		return errors.New("port must be between 1024 and 65535")
	}

	prev := e.GetSettings()
	if s.Port != prev.Port && e.node.Port() > 0 && e.node.Port() != s.Port {
		restartCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := e.node.RestartListener(restartCtx, fmt.Sprintf(":%d", s.Port)); err != nil {
			return fmt.Errorf("rebind port %d: %w", s.Port, err)
		}
		if disc := e.getDiscovery(); disc != nil && !e.cfg.DisableMDNS {
			disc.Stop()
			e.mu.RLock()
			parentCtx := e.ctx
			e.mu.RUnlock()
			if parentCtx != nil {
				newDisc := discovery.NewService(e.identity, s.DeviceName, e.cfg.OSName, e.node.Port(), func(peers []discovery.DiscoveredPeer) {
					e.broadcastEvent(server.Event{Type: "discovery:updated", Payload: peers})
				})
				e.mu.Lock()
				e.discovery = newDisc
				e.mu.Unlock()
				_ = newDisc.Start(parentCtx)
			}
		}
	}

	if err := e.store.SaveSettings(s); err != nil {
		return err
	}
	e.mu.Lock()
	e.settings = s
	e.mu.Unlock()
	if e.discovery != nil {
		e.discovery.UpdateName(s.DeviceName)
	}
	if e.relay != nil {
		e.mu.RLock()
		parentCtx := e.ctx
		e.mu.RUnlock()
		if parentCtx == nil {
			parentCtx = context.Background()
		}
		e.relay.Configure(parentCtx, s.RemoteRelayEnabled, s.RelayServerURL)
		if s.RemoteRelayEnabled != prev.RemoteRelayEnabled {
			state := "disabled"
			if s.RemoteRelayEnabled {
				state = "enabled (" + s.RelayServerURL + ")"
			}
			_ = e.store.RecordAuditLog("relay_config_changed", "", "Remote encrypted relay "+state, "info")
		}
	}
	return nil
}

// GenerateQR builds a single-use QR pairing payload and bridge://pair URI.
func (e *Engine) GenerateQR() (QRResult, error) {
	cfg := e.GetSettings()
	eps := discovery.LocalEndpoints(e.node.Port())
	if e.node.Addr() != "" {
		if host, port, err := net.SplitHostPort(e.node.Addr()); err == nil && host == "127.0.0.1" {
			eps = []string{net.JoinHostPort("127.0.0.1", port)}
		}
	}
	p, uri, err := e.pairing.GenerateQR(cfg.DeviceName, e.cfg.OSName, eps)
	if err != nil {
		return QRResult{}, err
	}
	return QRResult{Payload: p, URI: uri}, nil
}

// PairByQR parses a scanned/pasted bridge://pair URI and establishes mutual trust.
func (e *Engine) PairByQR(ctx context.Context, rawURI string) (pairing.PairResponse, error) {
	qr, err := pairing.ParseQR(rawURI)
	if err != nil {
		return pairing.PairResponse{}, err
	}
	var lastErr error
	for _, ep := range qr.Endpoints {
		resp, err := e.node.PairWithEndpoint(ctx, ep, &qr, "")
		if err == nil {
			if resp.DeviceID != "" {
				if dev, gErr := e.store.GetTrustedDevice(resp.DeviceID); gErr == nil && dev != nil {
					e.markTrustedPeerOnline(*dev)
				}
			}
			return resp, nil
		}
		lastErr = err
	}
	return pairing.PairResponse{}, fmt.Errorf("failed to reach peer endpoints: %w", lastErr)
}

// PairManual probes a host:port and initiates SAS/PIN pairing.
func (e *Engine) PairManual(ctx context.Context, addr, pin string) (pairing.PairResponse, error) {
	resp, err := e.node.PairWithEndpoint(ctx, addr, nil, pin)
	if err == nil && resp.DeviceID != "" {
		if dev, gErr := e.store.GetTrustedDevice(resp.DeviceID); gErr == nil && dev != nil {
			e.markTrustedPeerOnline(*dev)
		}
	}
	return resp, err
}

// ConfirmPendingPairing approves an inbound SAS pairing session.
func (e *Engine) ConfirmPendingPairing(sessionID string) (storage.TrustedDevice, error) {
	dev, err := e.pairing.ConfirmSession(sessionID)
	if err == nil {
		_ = e.store.RecordAuditLog("pair_confirmed", dev.DeviceID, "Confirmed SAS pairing with "+dev.Name, "info")
		e.broadcastEvent(server.Event{Type: "device:paired", Payload: dev})
	}
	return dev, err
}

// RejectPendingPairing rejects an inbound pairing session.
func (e *Engine) RejectPendingPairing(sessionID string) {
	e.pairing.RejectSession(sessionID)
}

// ListPendingPairings returns pending SAS pairing requests.
func (e *Engine) ListPendingPairings() []pairing.PendingSession {
	return e.pairing.ListPending()
}

// ProbeEndpoint runs connection diagnostics against an IP/host:port.
func (e *Engine) ProbeEndpoint(ctx context.Context, addr string) (discovery.DiscoveredPeer, discovery.DiagnosticReport, error) {
	return e.discovery.ProbeEndpoint(ctx, addr)
}

func (e *Engine) getDiscovery() *discovery.Service {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.discovery
}

func (e *Engine) markTrustedPeerOnline(dev storage.TrustedDevice) {
	disc := e.getDiscovery()
	if disc == nil || dev.DeviceID == "" || dev.LastIP == "" || dev.Port <= 0 {
		return
	}
	disc.RecordPeerSeen(discovery.DiscoveredPeer{
		DeviceID:     dev.DeviceID,
		ShortID:      crypto.ShortFingerprint(dev.DeviceID),
		Name:         dev.Name,
		OS:           dev.OS,
		PublicKeyB64: dev.PublicKeyB64,
		CertSHA256:   dev.CertSHA256,
		Addresses:    []string{dev.LastIP},
		Port:         dev.Port,
		Source:       "trusted",
		Transport:    discovery.ClassifyTransport(dev.LastIP),
		Online:       true,
	})
}

func (e *Engine) trustedPresenceLoop(ctx context.Context) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(400 * time.Millisecond):
		e.probeTrustedPeers(ctx)
	}

	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			e.probeTrustedPeers(ctx)
		}
	}
}

func (e *Engine) probeTrustedPeers(ctx context.Context) {
	disc := e.getDiscovery()
	if disc == nil || ctx.Err() != nil {
		return
	}
	trusted, err := e.store.ListTrustedDevices(false)
	if err != nil || len(trusted) == 0 {
		return
	}
	now := time.Now().UnixMilli()
	freshOnline := make(map[string]bool)
	for _, p := range disc.ListPeers() {
		if p.Online && (now-p.LastSeenAt) < 30_000 {
			freshOnline[p.DeviceID] = true
		}
	}
	seenAddr := make(map[string]bool)
	var addrs []string
	for _, d := range trusted {
		if freshOnline[d.DeviceID] || d.LastIP == "" || d.Port <= 0 {
			continue
		}
		if disc.IsLocalEndpoint(d.LastIP, d.Port) {
			continue
		}
		addr := net.JoinHostPort(d.LastIP, strconv.Itoa(d.Port))
		if seenAddr[addr] {
			continue
		}
		seenAddr[addr] = true
		addrs = append(addrs, addr)
	}
	if len(addrs) == 0 {
		return
	}

	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for _, addr := range addrs {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(target string) {
			defer wg.Done()
			defer func() { <-sem }()
			probeCtx, cancel := context.WithTimeout(ctx, 1800*time.Millisecond)
			defer cancel()
			_, _ = disc.ProbeTrustedEndpoint(probeCtx, target)
		}(addr)
	}
	wg.Wait()
}

// SetBatteryProvider registers a callback returning host battery level (0..100) and charging state.
func (e *Engine) SetBatteryProvider(fn func() (level int, charging bool, ok bool)) {
	if e.node != nil {
		e.node.SetBatteryProvider(fn)
	}
}

// MirroredNotification is re-exported for desktop/CLI consumers.
type MirroredNotification = server.MirroredNotification

// RelayProbeResult is re-exported for desktop/CLI relay diagnostics.
type RelayProbeResult = relay.RelayProbeResult

// TestRelayServer checks reachability and TLS 1.3 passthrough mode of a Relay Server URL.
func (e *Engine) TestRelayServer(ctx context.Context, rawURL string) RelayProbeResult {
	return relay.ProbeRelay(ctx, rawURL)
}

// DefaultRelayURL returns any build-time configured default relay URL.
func DefaultRelayURL() string {
	return relay.DefaultRelayURL
}

// ListMirroredNotifications returns recent mirrored Android notifications (newest first).
func (e *Engine) ListMirroredNotifications() []MirroredNotification {
	if e.node == nil {
		return nil
	}
	return e.node.ListMirroredNotifications()
}

// DismissMirroredNotification removes a mirrored notification by ID.
func (e *Engine) DismissMirroredNotification(id string) {
	if e.node != nil {
		e.node.DismissMirroredNotification(id)
	}
}

// PingDevice sends a ring/ping alert to a paired trusted device over mTLS.
func (e *Engine) PingDevice(ctx context.Context, deviceID, reason string) error {
	peer, addr, err := e.resolveTrustedPeerAddr(deviceID)
	if err != nil {
		return err
	}
	return e.node.PingPeer(ctx, peer, addr, reason)
}

// ListDiscoveredPeers returns discovered LAN/VPN peers merged with active WebSocket peers
// and optional encrypted Relay presence.
func (e *Engine) ListDiscoveredPeers() []discovery.DiscoveredPeer {
	var base []discovery.DiscoveredPeer
	if disc := e.getDiscovery(); disc != nil {
		base = disc.ListPeers()
	}

	var trusted []storage.TrustedDevice
	trustedLoaded := false
	loadTrusted := func() []storage.TrustedDevice {
		if !trustedLoaded {
			trusted, _ = e.store.ListTrustedDevices(false)
			trustedLoaded = true
		}
		return trusted
	}

	now := time.Now().UnixMilli()
	if e.node != nil {
		wsPeers := e.node.ConnectedPeers()
		if len(wsPeers) > 0 {
			wsSet := make(map[string]bool, len(wsPeers))
			for _, id := range wsPeers {
				wsSet[id] = true
			}
			onlineIdx := make(map[string]int, len(base))
			for i, p := range base {
				onlineIdx[p.DeviceID] = i
				if wsSet[p.DeviceID] {
					base[i].Online = true
					base[i].LastSeenAt = now
					if base[i].Source == "" {
						base[i].Source = "trusted"
					}
				}
			}
			for _, d := range loadTrusted() {
				if !wsSet[d.DeviceID] {
					continue
				}
				if _, exists := onlineIdx[d.DeviceID]; exists {
					continue
				}
				var addrs []string
				if d.LastIP != "" {
					addrs = []string{d.LastIP}
				}
				base = append(base, discovery.DiscoveredPeer{
					DeviceID:     d.DeviceID,
					ShortID:      crypto.ShortFingerprint(d.DeviceID),
					Name:         d.Name,
					OS:           d.OS,
					PublicKeyB64: d.PublicKeyB64,
					CertSHA256:   d.CertSHA256,
					Addresses:    addrs,
					Port:         d.Port,
					Source:       "trusted",
					Transport:    discovery.ClassifyTransport(d.LastIP),
					Online:       true,
					LastSeenAt:   now,
				})
			}
		}
	}

	cfg := e.GetSettings()
	if !cfg.RemoteRelayEnabled || cfg.RelayServerURL == "" || e.relay == nil {
		return base
	}

	trusted = loadTrusted()
	if len(trusted) == 0 {
		return base
	}
	onlineLocal := make(map[string]bool, len(base))
	for _, p := range base {
		if p.Online {
			onlineLocal[p.DeviceID] = true
		}
	}
	var checkIDs []string
	for _, d := range trusted {
		if !onlineLocal[d.DeviceID] {
			checkIDs = append(checkIDs, d.DeviceID)
		}
	}
	if len(checkIDs) == 0 {
		return base
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	onlineRelay, err := e.relay.CheckPresence(ctx, checkIDs)
	if err != nil || len(onlineRelay) == 0 {
		return base
	}
	now = time.Now().UnixMilli()
	for _, d := range trusted {
		if onlineRelay[d.DeviceID] && !onlineLocal[d.DeviceID] {
			base = append(base, discovery.DiscoveredPeer{
				DeviceID:   d.DeviceID,
				ShortID:    crypto.ShortFingerprint(d.DeviceID),
				Name:       d.Name,
				OS:         d.OS,
				Addresses:  []string{"relay.bridge.internal"},
				Port:       443,
				Source:     "relay",
				Transport:  "relay",
				Online:     true,
				LastSeenAt: now,
			})
		}
	}
	return base
}

// GetRelayStatus returns live diagnostics for the optional Remote Encrypted Relay client.
func (e *Engine) GetRelayStatus() relay.Status {
	if e.relay == nil {
		return relay.Status{}
	}
	return e.relay.GetStatus()
}

// ListTrustedDevices returns all paired devices.
func (e *Engine) ListTrustedDevices(includeRevoked bool) ([]storage.TrustedDevice, error) {
	return e.store.ListTrustedDevices(includeRevoked)
}

// UpdateTrustedDevice updates alias, favorite, autoAccept, or allowClipboard flags.
func (e *Engine) UpdateTrustedDevice(d storage.TrustedDevice) error {
	if err := e.store.UpsertTrustedDevice(d); err != nil {
		return err
	}
	if d.LastIP == "" || d.Port <= 0 {
		if disc := e.getDiscovery(); disc != nil {
			disc.RemovePeer(d.DeviceID)
		}
	}
	return nil
}

// RevokeDevice revokes a paired device and drops active sessions.
func (e *Engine) RevokeDevice(deviceID string) error {
	e.node.InvalidatePeerClient(deviceID)
	_ = e.store.RecordAuditLog("device_revoked", deviceID, "Revoked trusted device "+deviceID[:12], "critical")
	return e.store.RevokeDevice(deviceID)
}

// DeleteDevice removes a device from SQLite.
func (e *Engine) DeleteDevice(deviceID string) error {
	e.node.InvalidatePeerClient(deviceID)
	return e.store.DeleteDevice(deviceID)
}

// SendFiles initiates a resumable chunked file/folder transfer to a trusted device.
func (e *Engine) SendFiles(ctx context.Context, deviceID string, paths []string) (*storage.TransferRecord, error) {
	peer, addr, err := e.resolveTrustedPeerAddr(deviceID)
	if err != nil {
		return nil, err
	}
	return e.node.SendFiles(ctx, peer, addr, paths, e.cfg.ChunkSize)
}

// SendText sends plain text or a URL to a trusted device.
func (e *Engine) SendText(ctx context.Context, deviceID, text string) (*storage.TransferRecord, error) {
	peer, addr, err := e.resolveTrustedPeerAddr(deviceID)
	if err != nil {
		return nil, err
	}
	return e.node.SendText(ctx, peer, addr, text)
}

// RespondIncomingTransfer accepts or rejects an incoming transfer request.
func (e *Engine) RespondIncomingTransfer(transferID string, accept bool, policy storage.ConflictPolicy) (*storage.TransferRecord, error) {
	return e.node.RespondIncomingTransfer(transferID, accept, policy)
}

// PauseTransfer pauses an active outbound transfer.
func (e *Engine) PauseTransfer(transferID string) error {
	return e.node.PauseOutboundTransfer(transferID)
}

// ResumeTransfer resumes a paused or interrupted transfer from its missing chunks.
func (e *Engine) ResumeTransfer(transferID string) error {
	return e.node.ResumeOutboundTransfer(transferID)
}

// CancelTransfer cancels an active transfer.
func (e *Engine) CancelTransfer(ctx context.Context, transferID string) error {
	return e.node.CancelOutboundTransfer(ctx, transferID)
}

// ListTransfers returns transfer history, optionally filtered by query.
func (e *Engine) ListTransfers(query string, limit int) ([]storage.TransferRecord, error) {
	return e.store.ListTransfers(query, limit)
}

// GetTransfer returns a single transfer record by ID.
func (e *Engine) GetTransfer(id string) (*storage.TransferRecord, error) {
	return e.store.GetTransfer(id)
}

// PushClipboard manually pushes text/URL to a trusted peer after sensitive-content checks.
func (e *Engine) PushClipboard(ctx context.Context, deviceID, content, sourceApp string) (storage.ClipboardEntry, error) {
	sens := clipboard.CheckSensitivity(content, sourceApp, e.GetSettings().ExcludedClipboardApps)
	if sens.Blocked {
		_ = e.store.RecordAuditLog("clipboard_blocked", deviceID, "Blocked sensitive manual clipboard push: "+sens.Reason, "warning")
		return storage.ClipboardEntry{}, fmt.Errorf("blocked by sensitive-content guard: %s", sens.Reason)
	}
	peer, addr, err := e.resolveTrustedPeerAddr(deviceID)
	if err != nil {
		return storage.ClipboardEntry{}, err
	}
	return e.node.PushClipboard(ctx, peer, addr, content)
}

// BroadcastClipboard sends local clipboard text to all online trusted peers with clipboard permission,
// respecting opt-in, pause state, loop prevention, and sensitive-content filtering.
func (e *Engine) BroadcastClipboard(ctx context.Context, content, sourceApp string) ([]storage.ClipboardEntry, string, error) {
	ok, reason := e.clipboard.ShouldBroadcastLocal(content, sourceApp, e.GetSettings())
	if !ok {
		if reason != "" && !strings.Contains(reason, "disabled") && !strings.Contains(reason, "paused") && !strings.Contains(reason, "loop") && !strings.Contains(reason, "empty") {
			_ = e.store.RecordAuditLog("clipboard_blocked", "", "Blocked auto clipboard sync: "+reason, "warning")
		}
		return nil, reason, nil
	}
	devs, err := e.store.ListTrustedDevices(false)
	if err != nil {
		return nil, "", err
	}
	var sent []storage.ClipboardEntry
	for _, d := range devs {
		if !d.AllowClipboard {
			continue
		}
		addr := e.bestAddrForDevice(d)
		if addr == "" {
			continue
		}
		entry, err := e.node.PushClipboard(ctx, d, addr, content)
		if err == nil {
			sent = append(sent, entry)
		}
	}
	return sent, "", nil
}

// BroadcastClipboardImage pushes a copied PNG/JPEG image to all eligible paired peers.
func (e *Engine) BroadcastClipboardImage(ctx context.Context, imgBytes []byte, mimeType, sourceApp string) (int, error) {
	cfg := e.GetSettings()
	if !cfg.ClipboardSync || e.IsClipboardPaused() {
		return 0, nil
	}
	if len(imgBytes) == 0 || len(imgBytes) > 8*1024*1024 {
		return 0, nil
	}
	if sourceApp != "" {
		lowerApp := strings.ToLower(sourceApp)
		for _, blocked := range cfg.ExcludedClipboardApps {
			if blocked != "" && strings.Contains(lowerApp, strings.ToLower(blocked)) {
				return 0, nil
			}
		}
	}
	devs, err := e.store.ListTrustedDevices(false)
	if err != nil {
		return 0, err
	}
	sent := 0
	fileName := fmt.Sprintf("clipboard-%d.png", time.Now().UnixMilli())
	if strings.Contains(strings.ToLower(mimeType), "jpeg") || strings.Contains(strings.ToLower(mimeType), "jpg") {
		fileName = fmt.Sprintf("clipboard-%d.jpg", time.Now().UnixMilli())
	}
	for _, d := range devs {
		if !d.AllowClipboard {
			continue
		}
		addr := e.bestAddrForDevice(d)
		if addr == "" {
			continue
		}
		if _, err := e.node.PushClipboardImage(ctx, d, addr, imgBytes, mimeType, fileName); err == nil {
			sent++
		}
	}
	return sent, nil
}

// ListAuditLogs returns recent security audit entries.
func (e *Engine) ListAuditLogs(limit int) ([]storage.AuditLogEntry, error) {
	return e.store.ListAuditLogs(limit)
}

// ListInboxItems returns filtered Bridge Inbox items.
func (e *Engine) ListInboxItems(filter storage.InboxFilter) ([]storage.InboxItem, error) {
	return e.inbox.List(filter)
}

// CreateInboxNote saves a new personal note into Bridge Inbox.
func (e *Engine) CreateInboxNote(title, body string, tags []string) (storage.InboxItem, error) {
	it, err := e.inbox.CreateNote(title, body, tags, e.identity.DeviceID, e.GetSettings().DeviceName)
	if err == nil {
		e.broadcastEvent(server.Event{Type: "inbox:updated", Payload: it})
	}
	return it, err
}

// ToggleInboxPin pins or unpins an inbox item.
func (e *Engine) ToggleInboxPin(id string, pinned bool) error {
	return e.inbox.SetPinned(id, pinned)
}

// SetInboxArchived archives or unarchives an inbox item.
func (e *Engine) SetInboxArchived(id string, archived bool) error {
	return e.inbox.SetArchived(id, archived)
}

// UpdateInboxTags replaces tags on an inbox item.
func (e *Engine) UpdateInboxTags(id string, tags []string) error {
	return e.inbox.UpdateTags(id, tags)
}

// TrashInboxItem moves an inbox item to Trash.
func (e *Engine) TrashInboxItem(id string) error {
	return e.inbox.Trash(id)
}

// RestoreInboxItem restores an item from Trash.
func (e *Engine) RestoreInboxItem(id string) error {
	return e.inbox.Restore(id)
}

// EmptyInboxTrash permanently deletes all trashed items.
func (e *Engine) EmptyInboxTrash() (int64, error) {
	return e.inbox.EmptyTrash()
}

// SendHandoff creates, validates, and delivers a structured HandoffPackage to a trusted device.
func (e *Engine) SendHandoff(ctx context.Context, deviceID, contentType, title, url, selectedText, note, fileRef string, tags []string) (storage.HandoffPackage, error) {
	peer, addr, err := e.resolveTrustedPeerAddr(deviceID)
	if err != nil {
		return storage.HandoffPackage{}, err
	}
	pkg, err := e.handoff.PrepareOutbound(e.identity.DeviceID, e.GetSettings().DeviceName, peer.DeviceID, contentType, title, url, selectedText, note, fileRef, tags)
	if err != nil {
		return storage.HandoffPackage{}, err
	}
	sent, err := e.node.SendHandoff(ctx, peer, addr, pkg)
	if err != nil {
		return storage.HandoffPackage{}, err
	}
	_ = e.store.RecordAuditLog("handoff_sent", peer.DeviceID, "Sent handoff \""+pkg.Title+"\" to "+peer.Name, "info")
	e.broadcastEvent(server.Event{Type: "handoff:updated", Payload: sent})
	return sent, nil
}

// ListHandoffs returns active/opened handoffs newest-first.
func (e *Engine) ListHandoffs(status string, limit int) ([]storage.HandoffPackage, error) {
	return e.handoff.List(status, limit)
}

// OpenHandoff marks a handoff opened after enforcing strict http/https URL validation.
func (e *Engine) OpenHandoff(id string) (*storage.HandoffPackage, error) {
	h, err := e.handoff.MarkOpened(id)
	if err == nil && h != nil {
		e.broadcastEvent(server.Event{Type: "handoff:updated", Payload: h})
	}
	return h, err
}

// DismissHandoff marks a handoff dismissed.
func (e *Engine) DismissHandoff(id string) error {
	return e.handoff.Dismiss(id)
}

// SaveHandoffToInbox promotes a HandoffPackage into Bridge Inbox.
func (e *Engine) SaveHandoffToInbox(id string) (storage.InboxItem, error) {
	it, err := e.handoff.SaveToInbox(id)
	if err == nil {
		e.broadcastEvent(server.Event{Type: "inbox:updated", Payload: it})
	}
	return it, err
}

// SearchUniversal queries the local FTS5 Universal Search index.
func (e *Engine) SearchUniversal(q storage.SearchQuery) ([]storage.SearchResult, error) {
	return e.search.Search(q)
}

// ReindexUniversalSearch rebuilds the FTS5 index across all local Bridge records.
func (e *Engine) ReindexUniversalSearch() error {
	return e.search.Reindex()
}

// AnalyzeInboxItem extracts local structured entities, tag suggestions, and summary from an Inbox item.
func (e *Engine) AnalyzeInboxItem(id string) (intel.AnalysisResult, error) {
	it, err := e.inbox.Get(id)
	if err != nil || it == nil {
		return intel.AnalysisResult{}, errors.New("inbox item not found")
	}
	return intel.AnalyzeText(it.Title, it.Body, it.Kind), nil
}

// FindRelatedInboxItems discovers locally related Inbox items sharing tags or search tokens.
func (e *Engine) FindRelatedInboxItems(id string, limit int) ([]storage.InboxItem, error) {
	if limit <= 0 {
		limit = 5
	}
	target, err := e.inbox.Get(id)
	if err != nil || target == nil {
		return nil, errors.New("inbox item not found")
	}
	all, err := e.inbox.List(storage.InboxFilter{View: "all", Limit: 120})
	if err != nil {
		return nil, err
	}
	targetTags := make(map[string]struct{}, len(target.Tags))
	for _, t := range target.Tags {
		targetTags[t] = struct{}{}
	}
	var out []storage.InboxItem
	for _, cand := range all {
		if cand.ID == target.ID {
			continue
		}
		score := 0
		for _, t := range cand.Tags {
			if _, ok := targetTags[t]; ok {
				score += 2
			}
		}
		if cand.Kind == target.Kind {
			score++
		}
		if target.SourceDeviceID != "" && cand.SourceDeviceID == target.SourceDeviceID {
			score++
		}
		if score >= 2 {
			out = append(out, cand)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

// SetClipboardPaused pauses or resumes automatic clipboard syncing.
func (e *Engine) SetClipboardPaused(paused bool) {
	e.clipboard.SetPaused(paused)
}

// IsClipboardPaused reports whether automatic clipboard sync is paused.
func (e *Engine) IsClipboardPaused() bool {
	return e.clipboard.IsPaused()
}

// ListClipboardHistory returns recent clipboard entries.
func (e *Engine) ListClipboardHistory(limit int) ([]storage.ClipboardEntry, error) {
	return e.store.ListClipboardEntries(limit)
}

// ListAutomationRules lists all saved Trigger -> Condition -> Action rules.
func (e *Engine) ListAutomationRules() ([]storage.AutomationRule, error) {
	return e.automate.ListRules()
}

// SaveAutomationRule creates or updates an automation rule after strict allowlist validation.
func (e *Engine) SaveAutomationRule(rule storage.AutomationRule) (storage.AutomationRule, error) {
	return e.automate.SaveRule(rule)
}

// ToggleAutomationRule enables or disables an automation rule.
func (e *Engine) ToggleAutomationRule(id string, enabled bool) error {
	return e.automate.ToggleRule(id, enabled)
}

// DeleteAutomationRule deletes an automation rule.
func (e *Engine) DeleteAutomationRule(id string) error {
	return e.automate.DeleteRule(id)
}

// ListAutomationRuns returns recent automation execution history.
func (e *Engine) ListAutomationRuns(limit int) ([]storage.AutomationRun, error) {
	return e.automate.ListRuns(limit)
}

// RespondAutomationRun approves or rejects a pending confirmation run.
func (e *Engine) RespondAutomationRun(runID string, approve bool) (*storage.AutomationRun, error) {
	return e.automate.RespondRun(runID, approve)
}

// CreateShareLink creates a temporary expiring LAN download link or Browser Receiver dropbox.
func (e *Engine) CreateShareLink(in webshare.CreateShareInput) (webshare.ShareLink, error) {
	return e.webshare.CreateLink(in)
}

// ListShareLinks lists all active and historical temporary LAN links.
func (e *Engine) ListShareLinks() []webshare.ShareLink {
	return e.webshare.ListLinks()
}

// RevokeShareLink revokes a temporary LAN link immediately.
func (e *Engine) RevokeShareLink(id string) error {
	return e.webshare.RevokeLink(id)
}

// AddApprovedFolder explicitly approves a local directory for read-only remote browsing by paired peers.
func (e *Engine) AddApprovedFolder(name, localPath string, allowedDevices []string) (storage.ApprovedFolder, error) {
	return e.browse.AddFolder(name, localPath, allowedDevices)
}

// ListApprovedFolders returns all locally approved shared directories.
func (e *Engine) ListApprovedFolders() ([]storage.ApprovedFolder, error) {
	return e.browse.ListLocal()
}

// RemoveApprovedFolder revokes remote browsing access to an approved directory.
func (e *Engine) RemoveApprovedFolder(id string) error {
	return e.browse.RemoveFolder(id)
}

// BrowsePeerRoots queries a paired peer over mTLS for its approved shared folder roots.
func (e *Engine) BrowsePeerRoots(ctx context.Context, deviceID string) ([]browse.RemoteFolderRoot, error) {
	peer, addr, err := e.resolveTrustedPeerAddr(deviceID)
	if err != nil {
		return nil, err
	}
	return e.node.BrowsePeerRoots(ctx, peer, addr)
}

// BrowsePeerFolder lists files and subdirectories inside an approved remote folder on a paired peer.
func (e *Engine) BrowsePeerFolder(ctx context.Context, deviceID, folderID, subPath string) (browse.RemoteFolderListing, error) {
	peer, addr, err := e.resolveTrustedPeerAddr(deviceID)
	if err != nil {
		return browse.RemoteFolderListing{}, err
	}
	return e.node.BrowsePeerFolder(ctx, peer, addr, folderID, subPath)
}

// PullPeerFile downloads a file from a paired peer's approved shared folder over mTLS and saves it locally.
func (e *Engine) PullPeerFile(ctx context.Context, deviceID, folderID, relPath string) (storage.InboxItem, error) {
	peer, addr, err := e.resolveTrustedPeerAddr(deviceID)
	if err != nil {
		return storage.InboxItem{}, err
	}
	return e.node.PullPeerFile(ctx, peer, addr, folderID, relPath)
}

// GetExtensionConfig returns the local loopback endpoint and bearer token for the browser extension.
func (e *Engine) GetExtensionConfig() extapi.Config {
	if e.extapi == nil {
		return extapi.Config{}
	}
	return e.extapi.GetConfig()
}

// RotateExtensionToken rotates the local browser extension bearer token immediately.
func (e *Engine) RotateExtensionToken() (extapi.Config, error) {
	if e.extapi == nil {
		return extapi.Config{}, errors.New("extension api not initialized")
	}
	return e.extapi.RotateToken()
}

func (e *Engine) resolveTrustedPeerAddr(deviceID string) (storage.TrustedDevice, string, error) {
	peer, err := e.store.GetTrustedDevice(deviceID)
	if err != nil {
		return storage.TrustedDevice{}, "", err
	}
	if peer == nil || peer.Revoked {
		return storage.TrustedDevice{}, "", errors.New("device is not trusted or has been revoked")
	}
	addr := e.bestAddrForDevice(*peer)
	if addr == "" {
		return storage.TrustedDevice{}, "", errors.New("no reachable address for device")
	}
	return *peer, addr, nil
}

func (e *Engine) bestAddrForDevice(d storage.TrustedDevice) string {
	if e.discovery != nil {
		for _, p := range e.discovery.ListPeers() {
			if p.DeviceID == d.DeviceID && len(p.Addresses) > 0 && p.Port > 0 {
				return net.JoinHostPort(p.Addresses[0], strconv.Itoa(p.Port))
			}
		}
	}
	if d.LastIP != "" && d.Port > 0 {
		return net.JoinHostPort(d.LastIP, strconv.Itoa(d.Port))
	}
	cfg := e.GetSettings()
	if cfg.RemoteRelayEnabled && cfg.RelayServerURL != "" {
		return "relay.bridge.internal:443"
	}
	return ""
}
