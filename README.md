# Bridge — Local-First Device Connectivity

Bridge is a privacy-focused, cross-platform device connectivity application combining **LocalSend's** LAN file sharing, **KDE Connect's** persistent device pairing, and **AirDrop's** immediacy—built with TLS 1.3 + ECDSA P-256 certificate pinning, resumable SHA-256 chunked transfers, and a minimal `#090909` charcoal UI.

## Repository Structure

- [`core/`](core/) — Go core engine (ECDSA P-256 identity, TLS 1.3 + mTLS cert pinning, HKDF-SHA256 SAS pairing, mDNS discovery, SQLite persistence, resumable SHA-256 chunked transfers, opt-in clipboard security).
- [`desktop/`](desktop/) — Wails v2 cross-platform desktop app (`macOS`, `Windows`, `Linux`) with React 19, TypeScript, and Tailwind CSS.
- [`android/`](android/) — Kotlin + Jetpack Compose Android companion app (`NsdManager` discovery, `ForegroundService`, CameraX QR scanner, TLS 1.3 mTLS server/client).
- [`docs/protocol-v1.md`](docs/protocol-v1.md) — `BRIDGE/1` wire protocol, QR pairing URI, and resumable chunk bitmap specification.
- [`docs/threat-model.md`](docs/threat-model.md) — Threat model, cryptographic controls, path-traversal defense, and clipboard leakage protection.

## Verification & Building

### Core Go Tests
```bash
cd core
go test -count=1 -v ./...
```

### Desktop Builds (macOS, Windows, Linux)
```bash
cd desktop

# macOS (native Apple Silicon or Universal)
~/go/bin/wails build -clean

# Windows (can be cross-compiled directly from macOS/Linux)
~/go/bin/wails build -platform windows/amd64

# Linux (run on Linux with libgtk-3-dev & libwebkit2gtk-4.1-dev installed)
wails build -clean -tags webkit2_41 -platform linux/amd64
```

### Android APK
```bash
cd android
gradle assembleDebug --no-daemon
```
