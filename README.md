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
    <img src="https://img.shields.io/badge/Platforms-macOS%20%C2%B7%20Windows%20%C2%B7%20Linux%20%C2%B7%20Android-F5F5F5?style=flat-square&labelColor=151515" alt="Platforms" />
  </p>
</div>

---

**Bridge** is a local-first, privacy-focused cross-platform device connectivity application combining LocalSend-style LAN file sharing, KDE Connect-style persistent pairing, and AirDrop-level immediacy—without accounts, ads, telemetry, or cloud relays.

## Downloads

Prebuilt binaries are published on the [**Releases**](https://github.com/Mohi1038/bridge/releases/latest) page:

| Platform | Artifact | Notes |
| :--- | :--- | :--- |
| **macOS** (Apple Silicon) | `Bridge-v0.1.0-macos-arm64.zip` | Native Wails + Go app bundle |
| **Windows** (x64) | `Bridge-v0.1.0-windows-amd64.exe` | Native WebView2 executable |
| **Android** (API 29+) | `Bridge-v0.1.0-android.apk` | Jetpack Compose + Foreground Service |
| **Linux** (x64) | Built via CI / from source | GTK3 + WebKit2GTK (`webkit2_41`) |
| **Headless / Docker** | `ghcr.io/mohi1038/bridge:latest` | Published to GitHub Packages |

---

## Key Capabilities

| Area | What Bridge Delivers |
| :--- | :--- |
| **Resumable Transfers** | `4 MiB` chunked HTTP streaming with SQLite chunk bitmaps, per-chunk `X-Chunk-SHA256`, full-file SHA-256 verification, and exponential-backoff retries. |
| **Conflict Resolution** | Explicit duplicate handling (`Rename`, `Skip`, `Replace`, `Keep Both` with identical-SHA256 deduplication) plus atomic `.bridgepart` staging. |
| **Zero-Trust LAN Security** | Strict **TLS 1.3** mutual authentication (**mTLS**), **ECDSA P-256** device identities bound to `bridge://<deviceId>` SAN URIs, single-use QR pairing URIs, and **HKDF-SHA256** 6-digit SAS verification. |
| **Discovery & Fallbacks** | `_bridge._tcp.local.` mDNS/DNS-SD discovery paired with manual IP probing, live TCP/TLS 1.3 diagnostics, and QR URI endpoints. |
| **Opt-In Clipboard Sync** | Explicit per-device permission, pause switch, 16-hash anti-loop ring buffer, and automatic blocking of OTPs, API tokens, JWTs, PEM keys, and password managers. |
| **Background Reliability** | Android `ForegroundService` (`WakeLock` + `WifiLock`) and `MediaStore` saving to `Downloads/Bridge/`; desktop background hide-on-close lifecycle. |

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

    Engine <-- "mDNS (_bridge._tcp.local.)" --> Service
    Engine <-- "TLS 1.3 mTLS · Chunked HTTPS + WebSocket" --> Service
```

### Repository Layout

- [`core/`](core/) — Pure Go engine (`crypto`, `storage`, `discovery`, `pairing`, `transfer`, `clipboard`, `server`, `pkg/bridge`, and headless `cmd/bridge`).
- [`desktop/`](desktop/) — Cross-platform Wails v2 application (`macOS`, `Windows`, `Linux`) with React 19, TypeScript, and Tailwind CSS.
- [`android/`](android/) — Kotlin + Jetpack Compose Android companion app with embedded TLS 1.3 receiver, `NsdManager`, and CameraX QR scanner.
- [`docs/protocol-v1.md`](docs/protocol-v1.md) — `BRIDGE/1` wire protocol, QR payload, and chunk bitmap specification.
- [`docs/threat-model.md`](docs/threat-model.md) — Threat model, cryptographic design, path-traversal containment, and clipboard protections.

---

## Headless Node (GitHub Package)

Run a headless Bridge receiver/peer on Linux, a NAS, or a home server via the published GitHub Container Registry package:

```bash
docker run -d --name bridge-node \
  --network host \
  -v bridge_data:/data \
  -v ~/Downloads/Bridge:/downloads \
  ghcr.io/mohi1038/bridge:latest --auto-accept
```

---

## Building from Source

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
