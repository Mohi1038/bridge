# Changelog

All notable changes to Bridge are documented in this file.
Format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and releases adhere to [Semantic Versioning](https://semver.org/).

## [0.3.0] - 2026-12-31

### Added
- **Design system & theming:** Bundled Inter and JetBrains Mono fonts with System / Dark / Light theme support across Desktop, Android, and the Browser Extension.
- **Android Notification Mirroring & Desktop 2FA/OTP Auto-Copy:** Opt-in `NotificationListenerService` with an OTP extractor (cue validation + false-positive filtering), mTLS `POST /v1/notifications`, echo-loop-safe clipboard auto-copy (runs even in Quiet Mode), live Desktop 2FA banner, and Home notifications card.
- **Image Clipboard & Auto-Screenshot Sync:** Bidirectional PNG/JPEG clipboard sync (8 MiB raw cap, magic-byte validation, MRC-safe macOS `NSPasteboard` helper, Android `ClipData.newUri`) plus opt-in Auto-Screenshot Sync on Desktop and Android.
- **Companion micro-features:** Live battery percentage and charging status in `/v1/health`, authenticated `POST /v1/ping` ("Ping / Ring Device"), rich dynamic macOS menu bar with **`BridgeTrayDropView` file-drop target**, and expanded Windows/Linux tray menu actions.
- **Native OS shell integration & CLI:** One-click installable Right-Click **Send with Bridge** (macOS Finder Quick Action, Windows HKCU Explorer menu, Linux desktop entry), `--send` cold-start/single-instance handling, and `bridge send`, `bridge ping`, `bridge devices`, and `bridge share` CLI subcommands.
- **Android Direct Share & WebShare file uploads:** Dynamic `ShortcutManagerCompat` share targets for top paired peers and streaming RFC 2046 multipart file uploads straight into `Downloads/Bridge` and Inbox from any browser (including Safari on iOS).
- **Desktop UX & diagnostics:** Native `<dialog>` `⌘K` Command Palette with `>` Quick Actions, visual toasts, full-window drag-drop overlay, paste-to-send confirmation strip, 3-step onboarding card, one-click device connection diagnostics, stale duplicate cleanup, and one-time **Auto-Accept** setup inside pairing and incoming transfer dialogs.
- **Zero-knowledge Relay tooling:** Injectable `DefaultRelayURL`, **Test Relay** health probe UI (`zero-knowledge-tls13-passthrough` + latency) on Desktop and Android, and 60-second deploy templates in `deploy/relay/` (`fly.toml`, `render.yaml`, `docker-compose.yml`, `Caddyfile`).

### Performance
- **Zero-delay streaming transfers:** Replaced blocking pre-hashes with fast metadata scans (`ScanLocalPathsFast` / `queryFileSize`), added 4-worker parallel chunk uploads overlapping whole-file SHA-256 computation, and enforced commit-time digest validation (`HTTP 422` on conflict/tamper).
- **Faster multi-arch Docker CI:** Switched Docker builder stage to native `--platform=$BUILDPLATFORM` cross-compilation with Buildx caching and Go cache dependency paths.

### Fixed
- Desktop Inbox sidebar unread badge now tracks seen timestamps in `localStorage` and clears immediately when opening Inbox.
- Android Inbox cards now show image thumbnails/file-type badges and one-tap **Share**; unified all Android dialogs onto `BridgeModalDialog`; added direct TLS-verified `/v1/health` presence fallback for paired peers.
- Modernized temporary Web Share browser pages (Go & Android) with adaptive dark/light studio theme and interactive drag-and-drop uploads.
- Fixed macOS Finder Quick Action visibility (`presentationMode = 15`, icon/background metadata), running-app `--send` handoff, and Wails second-instance `data.Args` parsing.
- Updated `Mohi1038/homebrew-tap` Cask `zap` path to `~/.bridge`.

## [0.2.3] - 2026-12-21

### Fixed
- **Android pairing:** Captured the verified peer TLS identity directly during the OkHttp `X509TrustManager` handshake instead of reading `resp.handshake?.peerCertificates` lazily, fixing real-device QR and manual IP pairing failures against desktop nodes.
- **macOS & Go Core presence:** Added direct TLS-verified trusted-peer presence probing (`trustedPresenceLoop`), immediate presence updates upon pairing and active mTLS WebSocket connections, `RemovePeer` fallback when direct endpoints are cleared (preserving roaming relay failover), and macOS Local Network privacy keys (`NSLocalNetworkUsageDescription`, `NSBonjourServices`).
- **macOS file & folder pickers:** Replaced Wails's sheet-attached `NSOpenPanel` call with a native standalone `[NSOpenPanel runModal]` helper (`dialog_darwin.m`), fixing invisible stuck sheets under macOS Full Screen and hidden-inset titlebar windows.
- **Android Inbox & Settings UI:** Added inline `Open` and `Copy` actions directly on Inbox cards (matching Transfers), fixed Inbox detail view so OCR text and saved file paths both display, and redesigned Settings as a spacious full-width dialog with grouped cards, equal-width segmented tabs, and overlap-free toggle rows with subtitles.

### Changed
- Upgraded Android toolchain to AGP `9.1.1`, Gradle `9.3.1`, built-in Kotlin `2.2.10`, and `compileSdk = 37`, keeping `minSdk = 29` and `targetSdk = 35`.
- Updated Go Core, Wails `v2.17.3`, Vite `8.4.4`, TypeScript, Docker base images, and Node-24-native SHA-pinned GitHub Actions.

## [0.2.2] - 2026-12-21

### Security
- Validated `transferId` (`[A-Za-z0-9_-]{8,64}`) before staging path joins and cleanup on both Go Core and Android.
- Blocked `/v1/transfers/{id}/commit` unless a transfer is `in_progress` (preventing `text`/`url` approval bypass), while keeping `/commit` idempotent for already-`completed` auto-accepted text/URL transfers.
- Required a valid TLS 1.3 client certificate matching `deviceId`, `publicKeyB64`, and `certSha256` on `POST /v1/pair/request` across Go Core and Android, and verified the responder TLS certificate on pairing initiation.
- Gated unpinned manual IP pairing on explicit 6-digit HKDF-SHA256 SAS confirmation on both Desktop (`PairingDialog`) and Android (`PairDeviceModal`) before persisting trust.
- Enabled `tls.X25519MLKEM768` post-quantum hybrid key exchange ahead of `X25519` and `P-256` in Go Core TLS 1.3 configs.
- Confined `automate` `move_to_subfolder` source files strictly inside `DownloadDir` (regular non-symlink files only).
- Validated peer-provided `HandoffPackage.FileRef` as safe relative paths on ingestion, confined desktop `OpenHandoff` reveals inside `DownloadDir`, blocked UNC/network paths in `OpenTransferLocation`, and confined Android `FileOpener` `file://`/absolute paths to app-owned storage.
- Enforced strict loopback-only endpoint validation (`http://127.0.0.1(:port)`) in the Manifest V3 browser extension before saving config or sending the Bearer token.
- Brought Android `WebShareServer` to Go security parity: `POST /s/<token>/auth` with HMAC-SHA256 `HttpOnly; SameSite=Strict` cookies, per-IP PIN rate limiting (`5/min`), CSP / `X-Frame-Options` / `Referrer-Policy` headers, and synchronized `usedCount` enforcement in `POST /s/<token>/note`.
- Enabled outer TLS hostname verification (`HTTPS` endpoint identification) in Android `RelayTunnelManager`, added per-IP auth rate limiting and capacity caps to the Go Relay Server, and enforced TLS 1.3 on standalone `-relay-server`.
- Added a BouncyCastle raw ASN.1 SAN extension fallback in Android `BridgeIdentity.extractPeerIdentity` so 64-character `bridge://<deviceId>` URIs parse reliably on stricter JDKs (such as Temurin `17.0.21+`).
- Enabled GitHub Private Vulnerability Reporting and updated `SECURITY.md`, `docs/threat-model.md`, `docs/protocol-v1.md`, and `docs/remote-connectivity.md` to match ECDSA P-256 and SPKI pinning.

### Performance & Reliability
- Added SQLite migration `v7` (`universal_fts_map`) replacing unindexed FTS5 `doc_id` scans with `O(1)` rowid deletes, cutting 10,000-item FTS5 indexing from ~22s to ~2.3s (`~1.8ms` query latency).
- Replaced Windows `powershell.exe` clipboard polling with native Win32 `user32.dll` / `kernel32.dll` APIs using `GetClipboardSequenceNumber` fast-path caching.
- Deferred macOS clipboard reads until `ClipboardSync` is actually enabled (avoiding unexpected startup permission prompts) and XML-escaped the executable path in the LaunchAgent plist.
- Added nil-engine guards across all Wails-bound methods in `desktop/app.go`, bounded thread pools and chunk semaphore limits on Android servers, and stale link/attempt pruning in Go `webshare`.
- Updated macOS `CFBundleIdentifier` to `dev.bridge.desktop` and removed placeholder local email metadata.

### Quality, Packaging & CI
- Added root MIT `LICENSE`, GitHub feature-request & security issue-chooser templates, Dependabot config, and `docs/launch-checklist.md`.
- Added Android JVM JUnit unit tests (`ProtocolAndCryptoTest`) sharing Go's cross-platform SAS golden vector (`775238`).
- Added explicit R8/ProGuard keep rules (`android/app/proguard-rules.pro`) and deterministic semver-based Android `versionCode` (`0.2.2` → `2020`).
- Pinned all GitHub Actions to full 40-character commit SHAs, added `go vet`, `-race`, `govulncheck`, and browser-extension manifest/syntax checks to CI, and enabled multi-arch (`linux/amd64`, `linux/arm64`) Docker builds with tag-gated `:latest` publishing.

## [0.2.1] - 2026-12-12

### Added & Changed
- Production-signed Android APK release pipeline with `android-release` environment protection.
- Persisted Android X.509 certificate and enforced SPKI key pinning across leaf certificate renewals.
- Published `SHA256SUMS` and GitHub build provenance attestations for release artifacts.

## [0.2.0] - 2026-12-12

### Added
- Bridge Inbox with tags, pinning, archiving, trash recovery, and Android Share Sheet capture.
- Android Scan-to-Desktop document scanner with on-device offline OCR indexing.
- Structured Context Handoff (`/v1/handoff`) and Manifest V3 Browser Extension.
- Temporary LAN Web Share & Browser Drop with expiring QR links, PIN protection, and download limits.
- Opt-in read-only Approved Remote Folders (`/v1/browse/*`).
- Universal SQLite FTS5 Search (`Cmd/Ctrl+K`), local entity intelligence, and Bridge Automate rules.
- Optional self-hostable zero-knowledge TLS 1.3 passthrough Relay (`-relay-server`).
