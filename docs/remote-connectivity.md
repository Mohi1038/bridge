# Bridge Remote Connectivity & Zero-Knowledge Relay Guide

Bridge is **local-first by design**: direct LAN and VPN/Tailnet connections require zero accounts, zero servers, and zero internet access. When you need to reach your home Mac/PC from your phone on cellular data or guest Wi-Fi, Bridge supports **two complementary remote paths**.

---

## 1. Path Priority Order

1. **Direct LAN (`Transport: LAN`):** Discovered via mDNS (`_bridge._tcp.local.`) or cached RFC 1918 LAN IP (`192.168.x.x`, `10.x.x.x`, `172.16-31.x.x`). Zero external traffic.
2. **VPN / Tailnet (`Transport: VPN`):** Bridge automatically detects RFC 6598 CGNAT (`100.64.0.0/10`) and Tailscale IPv6 (`fd7a:115c:a1e0::/48`) endpoints. If both devices run Tailscale, WireGuard, or Headscale, pair once over the VPN IP and Bridge connects directly peer-to-peer with zero relay servers.
3. **Optional Zero-Knowledge Relay (`Transport: Encrypted Relay`):** Strictly opt-in (`RemoteRelayEnabled: false` by default). Used automatically as a fallback only when direct TCP to the peer fails (`2.2s` connect timeout) or no LAN/VPN IP is reachable.

---

## 2. Zero-Knowledge Security Model (End-to-End TLS 1.3 Passthrough)

Unlike cloud-bucket file-sharing tools, the Bridge Relay Server **never decrypts traffic and never stores files on disk**:

1. **Cryptographic Device Auth (No Accounts):** Peers authenticate control and tunnel requests using ECDSA P-256 signatures (`bridge-relay-v1|<action>|<deviceId>|<targetId>|<timestamp>|<nonce>`) verified directly against `SHA-256(PublicKeyDER) == deviceId` with a ±5 minute replay window and nonce cache.
2. **Trusted-Only Acceptance:** When the Relay signals an incoming tunnel request (`{"type":"incoming","fromDeviceId":"..."}`), the target device checks its local `trusted_devices` SQLite store (`!revoked`) before opening `/v1/relay/accept`. Untrusted devices are ignored without waking the TLS server.
3. **Opaque TLS 1.3 Byte-Stream Splice:** Once upgraded (`HTTP/1.1 101 Switching Protocols`), the Relay splices raw TCP bytes (`io.Copy`) between Initiator and Target. Both devices perform their standard **mutual TLS 1.3 handshake** (`URI:bridge://<deviceId>` + SPKI `deviceId` pinning across leaf certificate renewals) *inside* the tunnel.
4. **Full Protocol Parity:** Chunked streaming, `/status` bitmap resume, SHA-256 integrity checks, `/v1/handoff`, and `/v1/clipboard` work identically over the relay tunnel over a persistent HTTP/1.1 keep-alive TLS 1.3 session.

---

## 3. Self-Hosting & Operational Cost Profile

The standalone relay daemon ships inside the standard `bridge` CLI binary (`core/cmd/bridge`):

```bash
# Run behind Caddy / Nginx TLS termination:
./bridge -relay-server 127.0.0.1:8443

# Or run directly with TLS certificates:
./bridge -relay-server :8443 -relay-tls-cert /etc/letsencrypt/live/example/fullchain.pem -relay-tls-key /etc/letsencrypt/live/example/privkey.pem
```

### Infrastructure & Resource Costs
- **Compute & Memory:** Stateless in-memory splice (`io.Copy` with 32 KiB kernel buffers, zero disk storage, zero database). A single **1 vCPU / 512 MB RAM** VPS (\$3.50–\$5/month on Hetzner, Fly.io, DigitalOcean, or Oracle Free Tier) easily handles hundreds of idle control connections and 200+ Mbps of concurrent TLS passthrough streams.
- **Bandwidth:** Every 1 GB transferred via Relay consumes **1 GB ingress + 1 GB egress** on the VPS (whereas LAN and VPN transfers consume **0 bytes** of VPS bandwidth). Because Bridge always attempts direct LAN/VPN first (`2.2s` dial timeout), co-located devices automatically bypass the relay and incur zero relay bandwidth.

---

## 4. 60-Second Cloud Deploy Templates

Ready-to-use deployment templates live in [`deploy/relay/`](../deploy/relay/):

- **Fly.io (256 MB shared CPU, auto-HTTPS, scale-to-zero):**
  ```bash
  fly deploy --config deploy/relay/fly.toml
  ```
- **Render Blueprint (free web service):**
  Point Render Blueprints at [`deploy/relay/render.yaml`](../deploy/relay/render.yaml).
- **Docker Compose + Caddy (automatic Let's Encrypt HTTPS + HTTP/1.1 `101` upgrade passthrough):**
  ```bash
  RELAY_DOMAIN=relay.yourdomain.com docker compose -f deploy/relay/docker-compose.yml up -d
  ```

After deploying, open **Settings → Remote Relay** on Desktop or Android, paste `https://relay.yourdomain.com`, and click **Test Relay** to verify live latency and `zero-knowledge-tls13-passthrough` mode.
