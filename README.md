<div align="center">
  <img src="docs/assets/bridge-logo.svg" alt="Bridge Logo" width="88" height="88" />
  <h1>bridge</h1>
  <p><strong>Everything, connected.</strong><br/>Send files. Share text. Connect your devices. Privately.</p>

  <p>
    <a href="https://github.com/Mohi1038/bridge/releases/latest">
      <img src="https://img.shields.io/github/v/release/Mohi1038/bridge?style=flat-square&color=2E9E6B&labelColor=151515" alt="Latest Release" />
    </a>
    <a href="https://github.com/Mohi1038/bridge/actions/workflows/build.yml">
      <img src="https://img.shields.io/github/actions/workflow/status/Mohi1038/bridge/build.yml?style=flat-square&label=build&labelColor=151515" alt="Build Status" />
    </a>
    <img src="https://img.shields.io/badge/TLS-1.3%20mTLS%20%C2%B7%20P--256-2E9E6B?style=flat-square&labelColor=151515" alt="TLS 1.3 mTLS" />
    <img src="https://img.shields.io/badge/License-MIT-2E9E6B?style=flat-square&labelColor=151515" alt="MIT License" />
    <img src="https://img.shields.io/badge/Platforms-macOS%20%C2%B7%20Windows%20%C2%B7%20Linux%20%C2%B7%20Android-F5F5F5?style=flat-square&labelColor=151515" alt="Platforms" />
  </p>
</div>

---

**Bridge** is a local-first, privacy-focused cross-platform personal device operating layer combining resilient file sharing, a unified cross-device **Inbox**, structured **Context Handoff**, instant **Universal Search**, **Trigger → Condition → Action Automation**, and an **opt-in zero-knowledge TLS 1.3 relay**—without mandatory accounts, ads, or telemetry.

## Downloads

The `v0.2.1` release publishes these assets to the [**Releases**](https://github.com/Mohi1038/bridge/releases/latest) page:

| Platform | Artifact | Notes |
| :--- | :--- | :--- |
| **macOS** (Universal) | `Bridge-v0.2.1-macos-universal.zip` | Native Wails + Go app bundle |
| **Windows** (x64) | `Bridge-v0.2.1-windows-amd64.exe` | Native WebView2 executable |
| **Android** (API 29+) | `Bridge-v0.2.1-android.apk` | Production-signed; v0.2.0 users must uninstall and reinstall |
| **Browser Extension** (MV3) | `Bridge-v0.2.1-browser-extension.zip` | Chrome / Brave / Edge 1-click Handoff |
| **Linux** (x64) | `Bridge-v0.2.1-linux-amd64.tar.gz` | Wails GUI + GTK3 |
| **Headless / Docker** | `ghcr.io/mohi1038/bridge:latest` | Published to GitHub Packages |

The v0.2.1 release is configured to include a `SHA256SUMS` file and GitHub build provenance. If you download all release assets and `SHA256SUMS` into one directory, verify them with `sha256sum -c SHA256SUMS` (macOS: `shasum -a 256 -c SHA256SUMS`). Verify an individual asset's provenance with `gh attestation verify <asset> --repo Mohi1038/bridge`.

The Android `v0.2.0` APK uses a debug signing key and is not upgrade-compatible with the production signing key used from v0.2.1 onward. Back up app data, uninstall v0.2.0, and then install the signed v0.2.1 APK. See [Android release signing](docs/release-signing.md).

---

## Key Capabilities

| Area | What Bridge Delivers |
| :--- | :--- |
| **Bridge Inbox** | Unified cross-device timeline for files, links, notes, code snippets, and Android Share Sheet captures (`ACTION_SEND` / `ACTION_SEND_MULTIPLE`) with tags, pinning, archiving, and trash recovery. |
| **Scan to Desktop** | Android document scanner (edge detection, perspective correction, multi-page PDF) with **on-device OCR**, so scans arrive on your computer as searchable `scanned` Inbox documents. See [`docs/document-scanning.md`](docs/document-scanning.md). |
| **Context Handoff & Browser Extension** | Structured `/v1/handoff` packages carrying URLs or files, page titles, selected excerpts, notes, and tags—plus a **Manifest V3 Browser Extension** ([`browser-extension/`](browser-extension/)) for 1-click tab/selection handoff. |
| **Temporary LAN Share & Browser Drop** | On-demand expiring QR links (optional PIN + burn-after-use limit) so iPhones, iPads, or guest laptops **without Bridge** can download shared files or drop files/notes straight into your Inbox. |
| **Approved Remote Folders** | Opt-in, read-only, symlink-safe folder sharing (`/v1/browse/*` over TLS 1.3 mTLS) so you can browse approved folders on your Mac from your phone and pull files on demand. |
| **Universal Search & Intelligence** | Instant local **SQLite FTS5** search (`Cmd/Ctrl+K`, `< 10ms` across 10,000 items) across Inbox, Handoffs, Clipboard, Transfers, and Devices, plus local entity recognition and plain-text/Markdown/JSON/CSV/code indexing. |
| **Bridge Automate** | Safe, loop-guarded **Trigger → Condition → Action** rules (`transfer_completed`, `inbox_item_received`, `handoff_received`, `device_online`) with built-in templates and execution logs. |
| **Resumable Transfers** | `4 MiB` chunked HTTP streaming with SQLite chunk bitmaps, per-chunk `X-Chunk-SHA256`, full-file SHA-256 verification, folder preservation, pause/resume/cancel, and exponential-backoff retries. |
| **Conflict Resolution** | Explicit duplicate handling (`Rename`, `Skip`, `Replace`, `Keep Both` with identical-SHA256 deduplication) plus atomic `.bridgepart` staging. |
| **Zero-Trust mTLS Security** | Strict **TLS 1.3** mutual authentication (**mTLS**), **ECDSA P-256** device identities bound to `bridge://<deviceId>` SAN URIs, single-use QR pairing URIs, **HKDF-SHA256** 6-digit SAS verification, and security audit logs. |
| **Opt-In Clipboard Sync** | Automatic OS clipboard watcher (`pbpaste` / PowerShell / `wl-paste` / `xclip`) + Android sync with per-device permission, pause switch, 16-hash anti-loop ring buffer, and sensitive secret/OTP blocking. |
| **Cross-Network & Zero-Knowledge Relay** | Direct LAN first, automatic Tailscale/WireGuard VPN (`100.64.0.0/10`) classification, and an optional self-hostable **zero-knowledge TCP/TLS 1.3 passthrough relay** (`-relay-server`) where peers terminate end-to-end mTLS directly with each other. |

---

## Architecture

```mermaid
flowchart LR
    subgraph Desktop ["Desktop (Wails + Go + React/TS)"]
        UI["Obsidian UI (#090909)"] --> Engine["Go Core Engine"]
        Engine --> SQLite["SQLite (WAL + Chunk Bitmaps)"]
    end

    subgraph Mobile ["Android (Kotlin + Jetpack Compose)"]
        Compose["Compose UI + CameraX QR"] --> Service["ForegroundService + TLS 1.3 Server"]
        Service --> Media["MediaStore Downloads/Bridge"]
    end

    Engine <-- "mDNS (_bridge._tcp.local.) / VPN" --> Service
    Engine <-- "TLS 1.3 mTLS · Transfers · Inbox · Handoff" --> Service
    Engine -. "Opt-In Zero-Knowledge Passthrough" .-> Relay["Self-Hosted Relay (-relay-server)"]
    Relay -. "End-to-End TLS 1.3 mTLS" .-> Service
```

### Repository Layout

- [`core/`](core/) — Pure Go engine (`crypto`, `storage`, `discovery`, `pairing`, `transfer`, `clipboard`, `inbox`, `handoff`, `intel`, `search`, `automate`, `relay`, `server`, `pkg/bridge`, and CLI/daemon `cmd/bridge`).
- [`desktop/`](desktop/) — Cross-platform Wails v2 application (`macOS`, `Windows`, `Linux`) with React 19, TypeScript, and Tailwind CSS, native notifications, and menu-bar/system-tray controls.
- [`android/`](android/) — Kotlin + Jetpack Compose Android companion app with embedded TLS 1.3 receiver, Share Sheet capture, Document Scanner + OCR, Quick Settings Tile, resumable chunk tracking, `RelayTunnelManager`, `NsdManager`, and CameraX QR scanner.
- [`browser-extension/`](browser-extension/) — Chrome / Brave / Edge Manifest V3 extension talking exclusively to `127.0.0.1:53318` via a 256-bit local Bearer token.
- [`docs/protocol-v1.md`](docs/protocol-v1.md) — `BRIDGE/1` wire protocol, QR payload, and chunk bitmap specification.
- [`docs/remote-connectivity.md`](docs/remote-connectivity.md) — Direct LAN, VPN/Tailnet, and Zero-Knowledge TLS 1.3 Relay architecture, self-hosting guide, and operational cost profile.
- [`docs/threat-model.md`](docs/threat-model.md) — Threat model, cryptographic design, zero-knowledge relay guarantees, path-traversal containment, and clipboard protections.
- [`SECURITY.md`](SECURITY.md) — Supported versions and private vulnerability reporting guidance.

---

## Headless Node & Self-Hosted Relay

Run a headless Bridge receiver/peer on Linux, a NAS, or a home server via the published GitHub Container Registry package:

```bash
docker run -d --name bridge-node \
  --network host \
  -v bridge_data:/data \
  -v ~/Downloads/Bridge:/downloads \
  ghcr.io/mohi1038/bridge:latest --auto-accept
```

Or run the standalone **zero-knowledge encrypted relay** on any VPS for cross-network transfers when devices are off the same LAN (the relay splices raw TCP streams and never terminates inner device mTLS 1.3):

```bash
./bridge -relay-server :8443 \
  -relay-tls-cert /etc/letsencrypt/live/relay.example.com/fullchain.pem \
  -relay-tls-key  /etc/letsencrypt/live/relay.example.com/privkey.pem
```

---

## Building from Source

See [Testing Bridge](docs/testing.md) for automated checks and a solo real-device test checklist. No external testers are required to run those checks, although independent device and network testing is still valuable.

### 1. Run Core Go Tests
```bash
cd core
go test -count=1 -v ./...
```

### 2. Build Desktop App (macOS, Windows, Linux)
```bash
cd desktop

# macOS
wails build -clean

# Windows (x64, also cross-compiles from macOS/Linux)
wails build -clean -platform windows/amd64

# Linux (requires libgtk-3-dev and libwebkit2gtk-4.1-dev)
wails build -clean -tags webkit2_41 -platform linux/amd64
```

### 3. Build Android APK
```bash
cd android
gradle assembleDebug --no-daemon
```

---

## License

Released under the [MIT License](LICENSE).
