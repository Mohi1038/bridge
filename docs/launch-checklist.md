# Bridge `v0.3.0` Launch Checklist & Distribution Kit

Everything needed to verify `v0.3.0`, publish to package managers/directories, and launch across communities with the full `v0.3.0` story.

---

## 1. Cut & Verify the `v0.3.0` Release

1. ~~Tag and push `v0.3.0` and approve the `android-release` deployment gate.~~ **Done:** [`v0.3.0` release](https://github.com/Mohi1038/bridge/releases/tag/v0.3.0) published with all release assets, `SHA256SUMS`, and GitHub build provenance attestations.
2. ~~Verify `SHA256SUMS` and rebuild local `/Applications/Bridge.app` on `v0.3.0`.~~ **Done.**
3. **Smoke-test the signed release APK** (`Bridge-v0.3.0-android.apk`) on a physical Android phone:
   - QR pairing and manual IP pairing (confirm one-time **Auto-Accept** setup inside pairing / SAS verification cards works cleanly).
   - 4-worker parallel streaming transfer > 4 MiB + pause/resume + commit-time SHA-256 verification.
   - Android Notification Mirroring → instant desktop 2FA/OTP auto-copy banner.
   - Bidirectional PNG/JPEG image clipboard sync + opt-in Auto-Screenshot Sync.
   - Direct Share targets in the Android Share Sheet + streaming multipart uploads on Web Share.
   - Native macOS Finder Quick Action (`Send with Bridge`) + `bridge send` / `bridge ping` CLI subcommands.
   - Document Scan + offline OCR arrives searchable in Desktop Inbox (`Cmd/Ctrl+K`).
   - Battery % telemetry + Ring/Ping device + Relay health probe diagnostics.
   - Temporary LAN Web Share with PIN submits via `POST /s/<token>/auth` and rate-limits after 5 bad attempts.
   - Browser extension connects to `http://127.0.0.1:53318` and rejects non-loopback endpoints.

---

## 2. Demo Media — Ready

Studio clean-white assets are generated and embedded in `README.md`:
- **`docs/assets/bridge-demo.mp4`** (`1920×1080` H.264 High@L4.1, `30 fps`, `1.32 MB`) — upload directly as native video on Reddit (`r/macapps`, `r/androidapps`, `r/selfhosted`), X, and YouTube Shorts.
- **`docs/assets/bridge-demo.gif`** (`1200×675`, `20 fps`, zero-grain 256-color, `2.06 MB`) — embedded hero preview in `README.md`.
- **`docs/assets/screenshot-desktop-inbox.png`** — Desktop Inbox + `⌘K` Universal Search (`1.7 ms · FTS5`).
- **`docs/assets/screenshot-scan-transfer.png`** — Mac ↔ Pixel 9 resumable chunk transfer + offline OCR scan preview.
- **`docs/assets/screenshot-webshare.png`** — Temporary PIN-protected LAN Web Share QR + guest Safari browser view.

---

## 3. Distribution Channels

### A. Homebrew Tap (macOS) — Live (`brew style` clean)
Published at `https://github.com/Mohi1038/homebrew-tap` (`Casks/bridge.rb`, pinned to `v0.3.0`):

```ruby
cask "bridge" do
  version "0.3.0"
  sha256 "07b52d96efdf6448a5be764ad27fea503879007a71f6d102d2b0be2008d088af"

  url "https://github.com/Mohi1038/bridge/releases/download/v#{version}/Bridge-v#{version}-macos-universal.zip"
  name "Bridge"
  desc "Local-first file transfer, OCR inbox, clipboard sync, and mTLS 1.3 relay"
  homepage "https://github.com/Mohi1038/bridge"

  depends_on :macos

  app "Bridge.app"

  postflight_steps do
    run "/usr/bin/xattr", args: ["-dr", "com.apple.quarantine", "{{appdir}}/Bridge.app"]
  end

  zap trash: [
    "~/.bridge",
    "~/Library/LaunchAgents/dev.bridge.app.plist",
  ]
end
```

Install command for users:
```sh
brew tap Mohi1038/tap
brew install --cask bridge
```

### B. Obtainium (Android Auto-Updates) — Ready
Importable JSON config is committed at [`docs/bridge-obtainium.json`](bridge-obtainium.json):
```json
{
  "id": "dev.bridge.app",
  "url": "https://github.com/Mohi1038/bridge",
  "author": "Mohi1038",
  "name": "Bridge",
  "preferredApkIndex": 0,
  "additionalSettings": "{\"apkFilterRegEx\":\"Bridge-v.*-android\\\\.apk$\",\"autoApkFilterByArch\":false,\"includePrereleases\":false}"
}
```

### C. Store & Directory Submissions
- **Obtainium (Android Auto-Updates — Active):** Import [`docs/bridge-obtainium.json`](bridge-obtainium.json) or paste `https://raw.githubusercontent.com/Mohi1038/bridge/main/docs/bridge-obtainium.json`. *(IzzyOnDroid is skipped: migrated to Codeberg and disallows AI-assisted code, APKs >30 MB, and Play Services ML Kit.)*
- **Chrome Web Store (\$5 one-time fee):** Ready-to-paste listing, MV3 permission justifications, and public Privacy Policy URL are in [`docs/chrome-web-store.md`](chrome-web-store.md). Upload `Bridge-v0.3.0-browser-extension.zip`.
- **WinGet:** Upstream PR open at [`microsoft/winget-pkgs#522972`](https://github.com/microsoft/winget-pkgs/pull/522972) (CLA signed; waiting on Microsoft's rate-limited validation pipeline). Manifests committed in [`packaging/winget/`](../packaging/winget/).
- **GitHub Awesome Lists:** PRs open on [`jaywcjlove/awesome-mac#7137`](https://github.com/jaywcjlove/awesome-mac/pull/7137) and [`serhii-londar/open-source-mac-os-apps#3418`](https://github.com/serhii-londar/open-source-mac-os-apps/pull/3418). See [`docs/directory-submissions.md`](directory-submissions.md) for manual human-only notes on `Lissy93/awesome-privacy` and `awesome-selfhosted` (eligible April 2027).
- **Homebrew Tap Future Updates:** Run [`scripts/update-homebrew-cask.sh`](../scripts/update-homebrew-cask.sh) `vX.Y.Z [--push]` after each new release tag.
- **AlternativeTo:** Ready-to-paste entry is in [`docs/directory-submissions.md`](directory-submissions.md).
- **GitHub Repo Settings:** GitHub Discussions and discovery topics are enabled on `Mohi1038/bridge`.

---

## 4. Launch Post Drafts (`v0.3.0`)

Post in waves over 3–5 days (not all in one hour) so you can reply quickly to every comment.

### Wave 1: `r/macapps` / `r/androidapps` (Attach `docs/assets/bridge-demo.mp4` directly!)
**Title:** `I built Bridge v0.3.0 — local-first AirDrop + instant 2FA OTP copy + image clipboard + OCR inbox for Mac & Android (open source, zero accounts)`

**Top comment:**
> Website & downloads: https://mohi1038.github.io/bridge/
> Repo: https://github.com/Mohi1038/bridge
>
> I use a MacBook + Android phone and wanted something closer to Apple Continuity without any cloud or accounts. `v0.3.0` ships:
> - **Instant 2FA/OTP auto-copy & Notification Mirroring:** Android notifications mirror over mTLS and incoming OTP codes auto-copy on your Mac.
> - **Bidirectional image clipboard + Auto-Screenshot Sync:** copy a PNG/JPEG on either device (with OTP/password-manager guards), or auto-send new screenshots.
> - **Native Right-Click Send + CLI + Direct Share:** macOS Finder Quick Action (`Send with Bridge`), Windows Explorer integration, Android Direct Share targets, and `bridge send/ping/devices/share`.
> - **4-worker streaming transfers + Scan-to-Desktop OCR:** parallel `4 MiB` chunks with SHA-256 verification and offline OCR scans indexed in SQLite FTS5 (`Cmd+K` finds text inside scans in `1.7 ms`).
> - **Guest / iOS Browser Drop** via expiring PIN-protected QR links with streaming multipart uploads.
> - **Strict TLS 1.3 mTLS** with ECDSA P-256 SPKI pinning, one-time Auto-Accept setup, Battery % / Ring Ping, and zero telemetry.
>
> Install on macOS: `brew tap Mohi1038/tap && brew install --cask bridge`
>
> Caveats: macOS/Windows binaries aren't notarized yet (README explains Gatekeeper/SmartScreen + `SHA256SUMS` / `gh attestation verify`), and there's no native iOS app yet (iPhones use the guest QR Browser Drop). Feedback and bug reports welcome!

### Wave 2: `r/selfhosted`
**Title:** `Bridge v0.3.0 – Local-first Mac/PC ↔ Android device layer with 1-click self-hosted zero-knowledge TLS 1.3 relay`

**Body highlights:**
- Direct LAN first, automatic Tailscale/WireGuard VPN (`100.64.0.0/10`) classification, and an optional zero-knowledge TCP/TLS 1.3 passthrough relay (`-relay-server :8443`) that never terminates inner device mTLS or stores files.
- **1-click cloud deploy templates** included under `deploy/relay/`: `fly.toml`, `render.yaml`, and `docker-compose.yml` + `Caddyfile`, plus built-in Relay health probe diagnostics in Desktop & Android Settings.
- Headless peer runs as `ghcr.io/mohi1038/bridge:latest` (`linux/amd64` + `linux/arm64`).
- Full `v0.3.0` additions: Android Notification Mirroring & 2FA OTP auto-copy, bidirectional image clipboard + Auto-Screenshot Sync, 4-worker parallel streaming chunks with commit-time SHA-256 verification, read-only remote folder browsing (`/v1/browse/*`), and temporary PIN-protected QR Web Share.
- Threat model: `docs/threat-model.md` · Repo: https://github.com/Mohi1038/bridge

### Wave 3: Hacker News (`Show HN`)
**Title:** `Show HN: Bridge – Local-first Mac/PC to Android layer with mTLS 1.3, OCR inbox, and relay`

**First comment:**
> Bridge (`v0.3.0`) is a local-first Go + Wails + Kotlin/Compose personal device layer connecting macOS, Windows, Linux, and Android without accounts, ads, or telemetry.
>
> Technical highlights:
> - Mutual TLS 1.3 with ECDSA P-256 keys, `bridge://<spki-sha256>` SAN binding, SPKI pinning across leaf cert renewals, and `X25519MLKEM768` hybrid key exchange in Go 1.26.
> - Zero-pre-hash streaming `4 MiB` chunked transfers with 4 concurrent upload workers, SQLite chunk bitmaps, per-chunk `X-Chunk-SHA256`, and commit-time full-file digest verification (`HTTP 422` on tamper).
> - Pure-Go SQLite FTS5 Universal Search (`1.7 ms` across 10k items) indexing Inbox, offline OCR text layers, Handoffs, clipboard history, and transfers.
> - Android Notification Mirroring + local 2FA/OTP extraction, bidirectional PNG/JPEG image clipboard (8 MiB cap, anti-loop ring buffer, secret/OTP guards), and opt-in Auto-Screenshot Sync.
> - Native OS shell integration (macOS Finder Quick Action, Windows Explorer, Android Direct Share targets), `bridge` CLI, and streaming RFC 2046 multipart Web Share uploads.
> - Opt-in zero-knowledge relay splicing opaque end-to-end mTLS byte streams (no inner TLS termination, no disk storage) with ready-to-deploy Fly.io / Render / Docker Compose + Caddy templates and in-app health probing.
> - Automated CI: `go test -race`, `govulncheck`, Android JUnit cross-platform SAS golden vectors, SHA-pinned Actions, and GitHub build provenance attestations.
>
> Current caveats: not yet independently audited, macOS/Windows binaries aren't signed/notarized yet, and iOS uses the temporary Browser Drop page rather than a native app.
>
> Repo: https://github.com/Mohi1038/bridge
> Threat model: https://github.com/Mohi1038/bridge/blob/main/docs/threat-model.md

### Wave 4: `r/privacy` / `r/opensource` / Mastodon (`#selfhosted`, `#FOSS`)
Focus on: zero accounts, zero telemetry, published threat model, Private Vulnerability Reporting enabled, clipboard secret/OTP/password-manager blocking, offline OCR, strict loopback-only browser extension, 1-click self-hosted zero-knowledge relay, and reproducible `SHA256SUMS` + GitHub provenance attestations (`gh attestation verify`).
