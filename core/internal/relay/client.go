package relay

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bridge-connect/bridge/core/internal/crypto"
)

// DefaultRelayURL can be injected at build time via -ldflags
// "-X github.com/bridge-connect/bridge/core/internal/relay.DefaultRelayURL=https://...".
var DefaultRelayURL = ""

// RelayProbeResult reports reachability and mode validation for a zero-knowledge relay URL.
type RelayProbeResult struct {
	URL           string `json:"url"`
	Reachable     bool   `json:"reachable"`
	LatencyMs     int64  `json:"latencyMs"`
	Mode          string `json:"mode,omitempty"`
	OnlineDevices int    `json:"onlineDevices,omitempty"`
	Error         string `json:"error,omitempty"`
}

// ProbeRelay checks GET <base>/v1/relay/health and validates zero-knowledge TLS passthrough mode.
func ProbeRelay(ctx context.Context, rawURL string) RelayProbeResult {
	base := normalizeRelayBaseURL(rawURL)
	res := RelayProbeResult{URL: base}
	if base == "" {
		res.Error = "Enter a valid relay URL (e.g. https://relay.example.com)."
		return res
	}
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		res.Error = "Relay URL must start with https:// or http://."
		return res
	}
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, base+"/v1/relay/health", nil)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	start := time.Now()
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	defer resp.Body.Close()
	res.LatencyMs = time.Since(start).Milliseconds()
	if resp.StatusCode >= 300 {
		res.Error = fmt.Sprintf("HTTP %d from /v1/relay/health", resp.StatusCode)
		return res
	}
	var payload struct {
		Status        string `json:"status"`
		Mode          string `json:"mode"`
		OnlineDevices int    `json:"onlineDevices"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8192)).Decode(&payload); err != nil {
		res.Error = "Invalid JSON response from relay health endpoint"
		return res
	}
	res.Mode = payload.Mode
	res.OnlineDevices = payload.OnlineDevices
	if payload.Status != "ok" || payload.Mode != "zero-knowledge-tls13-passthrough" {
		res.Error = fmt.Sprintf("Unexpected relay response (status=%q mode=%q)", payload.Status, payload.Mode)
		return res
	}
	res.Reachable = true
	return res
}

// Status describes the live connectivity state of the optional Remote Relay client.
type Status struct {
	Enabled     bool   `json:"enabled"`
	RelayURL    string `json:"relayUrl"`
	Connected   bool   `json:"connected"`
	LastError   string `json:"lastError,omitempty"`
	ConnectedAt int64  `json:"connectedAt,omitempty"`
}

// Client maintains an opt-in outbound control channel to a Relay Server and dials/accepts
// end-to-end mTLS 1.3 passthrough streams for trusted peers.
type Client struct {
	mu            sync.RWMutex
	identity      *crypto.Identity
	isTrustedPeer func(deviceID string) bool
	onAcceptConn  func(rawConn net.Conn)

	enabled     bool
	relayURL    string
	connected   bool
	lastErr     string
	connectedAt int64

	loopCancel context.CancelFunc
	activeConn net.Conn
}

// NewClient constructs an opt-in Relay Client (disabled until Configure(true, url) is called).
func NewClient(
	id *crypto.Identity,
	isTrustedPeer func(deviceID string) bool,
	onAcceptConn func(rawConn net.Conn),
) *Client {
	return &Client{
		identity:      id,
		isTrustedPeer: isTrustedPeer,
		onAcceptConn:  onAcceptConn,
	}
}

// Configure updates opt-in state and Relay URL, starting or stopping the background listener cleanly.
func (c *Client) Configure(parentCtx context.Context, enabled bool, rawURL string) {
	cleanURL := normalizeRelayBaseURL(rawURL)

	c.mu.Lock()
	same := c.enabled == enabled && c.relayURL == cleanURL
	if same && (!enabled || c.loopCancel != nil) {
		c.mu.Unlock()
		return
	}
	if c.loopCancel != nil {
		c.loopCancel()
		c.loopCancel = nil
	}
	if c.activeConn != nil {
		_ = c.activeConn.Close()
		c.activeConn = nil
	}
	c.enabled = enabled
	c.relayURL = cleanURL
	c.connected = false
	c.lastErr = ""
	c.connectedAt = 0

	if !enabled || cleanURL == "" {
		c.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(parentCtx)
	c.loopCancel = cancel
	c.mu.Unlock()

	go c.listenLoop(ctx, cleanURL)
}

// Stop terminates any active relay control connection.
func (c *Client) Stop() {
	c.Configure(context.Background(), false, "")
}

// GetStatus returns the live Relay status for UI diagnostics.
func (c *Client) GetStatus() Status {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return Status{
		Enabled:     c.enabled,
		RelayURL:    c.relayURL,
		Connected:   c.connected,
		LastError:   c.lastErr,
		ConnectedAt: c.connectedAt,
	}
}

// CheckPresence queries the Relay Server for online presence of specific trusted device IDs.
func (c *Client) CheckPresence(ctx context.Context, deviceIDs []string) (map[string]bool, error) {
	c.mu.RLock()
	enabled := c.enabled
	baseURL := c.relayURL
	c.mu.RUnlock()
	if !enabled || baseURL == "" || len(deviceIDs) == 0 {
		return nil, nil
	}

	u := baseURL + "/v1/relay/presence?ids=" + url.QueryEscape(strings.Join(deviceIDs, ","))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	if err := signRequest(req, c.identity, "presence", ""); err != nil {
		return nil, err
	}
	hc := &http.Client{Timeout: 5 * time.Second}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return nil, fmt.Errorf("relay presence (%d): %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	var parsed struct {
		Online map[string]bool `json:"online"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, err
	}
	return parsed.Online, nil
}

// DialPeer opens a raw upgraded byte stream to targetDeviceID through the configured Relay Server.
// Callers MUST wrap the returned net.Conn in end-to-end TLS 1.3 mTLS (done automatically by http.Transport).
func (c *Client) DialPeer(ctx context.Context, targetDeviceID string) (net.Conn, error) {
	c.mu.RLock()
	enabled := c.enabled
	baseURL := c.relayURL
	c.mu.RUnlock()
	if !enabled || baseURL == "" {
		return nil, errors.New("remote relay is disabled")
	}
	path := "/v1/relay/connect?target=" + url.QueryEscape(targetDeviceID)
	return dialAndUpgrade(ctx, baseURL, path, "bridge-relay-stream/1", c.identity, "connect", targetDeviceID)
}

func (c *Client) listenLoop(ctx context.Context, baseURL string) {
	backoff := 500 * time.Millisecond
	for {
		if ctx.Err() != nil {
			return
		}
		err := c.runSingleControlSession(ctx, baseURL)
		if ctx.Err() != nil {
			return
		}
		c.mu.Lock()
		c.connected = false
		if err != nil {
			c.lastErr = err.Error()
		}
		c.mu.Unlock()

		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
			if backoff < 10*time.Second {
				backoff *= 2
			}
		}
	}
}

func (c *Client) runSingleControlSession(ctx context.Context, baseURL string) error {
	dialCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	conn, err := dialAndUpgrade(dialCtx, baseURL, "/v1/relay/listen", "bridge-relay-control/1", c.identity, "listen", "")
	cancel()
	if err != nil {
		return err
	}

	c.mu.Lock()
	c.activeConn = conn
	c.connected = true
	c.lastErr = ""
	c.connectedAt = time.Now().UnixMilli()
	c.mu.Unlock()

	defer func() {
		_ = conn.Close()
		c.mu.Lock()
		if c.activeConn == conn {
			c.activeConn = nil
		}
		c.connected = false
		c.mu.Unlock()
	}()

	scanner := bufio.NewScanner(conn)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var frame controlFrame
		if err := json.Unmarshal(line, &frame); err != nil {
			continue
		}
		if frame.Type == "incoming" && frame.SessionID != "" && frame.FromDeviceID != "" {
			if c.isTrustedPeer != nil && !c.isTrustedPeer(frame.FromDeviceID) {
				continue
			}
			go c.acceptTunnel(ctx, baseURL, frame.SessionID)
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return io.EOF
}

func (c *Client) acceptTunnel(parentCtx context.Context, baseURL, sessionID string) {
	ctx, cancel := context.WithTimeout(parentCtx, 8*time.Second)
	defer cancel()
	path := "/v1/relay/accept?session=" + url.QueryEscape(sessionID)
	streamConn, err := dialAndUpgrade(ctx, baseURL, path, "bridge-relay-stream/1", c.identity, "accept", sessionID)
	if err != nil {
		return
	}
	if c.onAcceptConn != nil {
		c.onAcceptConn(streamConn)
	} else {
		_ = streamConn.Close()
	}
}

func dialAndUpgrade(
	ctx context.Context,
	baseURL, requestPath, proto string,
	id *crypto.Identity,
	action, targetID string,
) (net.Conn, error) {
	u, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("invalid relay URL: %w", err)
	}
	host := u.Host
	useTLS := u.Scheme == "https" || u.Scheme == "wss"
	if !strings.Contains(host, ":") {
		if useTLS {
			host += ":443"
		} else {
			host += ":80"
		}
	}

	var dialer net.Dialer
	rawConn, err := dialer.DialContext(ctx, "tcp", host)
	if err != nil {
		return nil, err
	}
	conn := rawConn
	if useTLS {
		serverName, _, _ := net.SplitHostPort(host)
		tlsConn := tls.Client(rawConn, &tls.Config{
			MinVersion: tls.VersionTLS13,
			ServerName: serverName,
		})
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			_ = rawConn.Close()
			return nil, err
		}
		conn = tlsConn
	}

	req, err := http.NewRequest(http.MethodGet, baseURL+requestPath, nil)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	req.Host = u.Host
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", proto)
	if err := signRequest(req, id, action, targetID); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := req.Write(conn); err != nil {
		_ = conn.Close()
		return nil, err
	}

	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, req)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		resp.Body.Close()
		_ = conn.Close()
		return nil, fmt.Errorf("relay upgrade rejected (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return wrapClientBufferedConn(conn, br), nil
}

func wrapClientBufferedConn(conn net.Conn, br *bufio.Reader) net.Conn {
	if br != nil && br.Buffered() > 0 {
		rem := make([]byte, br.Buffered())
		n, _ := io.ReadFull(br, rem)
		return &bufferedConn{
			Conn: conn,
			r:    io.MultiReader(bytes.NewReader(rem[:n]), conn),
		}
	}
	return conn
}

func signRequest(req *http.Request, id *crypto.Identity, action, targetID string) error {
	nonce, err := crypto.RandomNonceHex(16)
	if err != nil {
		return err
	}
	tsStr := strconv.FormatInt(time.Now().UnixMilli(), 10)
	msg := CanonicalAuthMessage(action, id.DeviceID, targetID, tsStr, nonce)
	sig := id.Sign([]byte(msg))

	req.Header.Set("X-Bridge-Action", action)
	req.Header.Set("X-Bridge-Device-ID", id.DeviceID)
	req.Header.Set("X-Bridge-Target-ID", targetID)
	req.Header.Set("X-Bridge-PubKey", id.PublicKeyBase64())
	req.Header.Set("X-Bridge-Timestamp", tsStr)
	req.Header.Set("X-Bridge-Nonce", nonce)
	req.Header.Set("X-Bridge-Signature", base64.StdEncoding.EncodeToString(sig))
	return nil
}

func normalizeRelayBaseURL(raw string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(trimmed, "ws://") {
		trimmed = "http://" + strings.TrimPrefix(trimmed, "ws://")
	} else if strings.HasPrefix(trimmed, "wss://") {
		trimmed = "https://" + strings.TrimPrefix(trimmed, "wss://")
	} else if !strings.HasPrefix(trimmed, "http://") && !strings.HasPrefix(trimmed, "https://") {
		trimmed = "https://" + trimmed
	}
	return trimmed
}
