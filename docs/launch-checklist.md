# Bridge `v0.2.2` Launch Checklist & Distribution Kit

Everything needed to cut `v0.2.2`, capture high-converting demo media, publish to package managers/directories, and launch across communities.

---

## 1. Cut & Verify the `v0.2.2` Release

1. ~~Tag and push `v0.2.2` and approve the `android-release` deployment gate.~~ **Done:** [`v0.2.2` release](https://github.com/Mohi1038/bridge/releases/tag/v0.2.2) published with all release assets, `SHA256SUMS`, and GitHub build provenance attestations.
2. ~~Verify `SHA256SUMS` and `gh attestation verify` against the downloaded release artifacts.~~ **Done** (see verification summary; `shasum -a 256 -c SHA256SUMS` + `gh attestation verify`).
3. **Install the signed minified release APK** (`Bridge-v0.2.2-android.apk`) on a physical Android phone and verify:
   - QR pairing and manual IP pairing (confirm **Trust Device** / **Confirm SAS & Trust** gate works on both ends).
   - File transfer > 4 MiB + pause/resume + SHA-256 match.
   - Document Scan + offline OCR arrives searchable in Desktop Inbox (`Cmd/Ctrl+K`).
   - Temporary LAN Web Share with PIN submits via `POST /s/<token>/auth` (no `?pin=` in URL) and rate-limits after 5 bad attempts.
   - Browser extension connects to `http://127.0.0.1:53318` and rejects non-loopback endpoints.
   - Launching Bridge on macOS with Clipboard Sync OFF does not trigger any System Events / clipboard prompt.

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

### A. Homebrew Tap (macOS) — Live
Published at `https://github.com/Mohi1038/homebrew-tap` (`Casks/bridge.rb`, pinned to `v0.2.2`):

```ruby
cask "bridge" do
  version "0.2.2"
  sha256 "915a47bbeb1166b31a4f066928026b8ccaa1d1e4b333875e86d7c0a4f3e75295"

  url "https://github.com/Mohi1038/bridge/releases/download/v#{version}/Bridge-v#{version}-macos-universal.zip"
  name "Bridge"
  desc "Local-first device layer for Mac/PC and Android with mTLS 1.3, OCR inbox, and relay"
  homepage "https://github.com/Mohi1038/bridge"

  app "Bridge.app"

  postflight_steps do
    run "/usr/bin/xattr", args: ["-dr", "com.apple.quarantine", "{{appdir}}/Bridge.app"]
  end

  zap trash: [
    "~/Library/Application Support/Bridge",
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
- **IzzyOnDroid / F-Droid:** Fastlane metadata & screenshots are ready at [`fastlane/metadata/android/en-US/`](../fastlane/metadata/android/en-US/) — submit using the template in [`docs/directory-submissions.md`](directory-submissions.md#1-izzyondroid-android). (Clearly notes `play-services-mlkit-document-scanner` dependency.)
- **Chrome Web Store (\$5 one-time fee):** Ready-to-paste listing, MV3 permission justifications, and public Privacy Policy URL are in [`docs/chrome-web-store.md`](chrome-web-store.md). Upload `Bridge-v0.2.2-browser-extension.zip`.
- **WinGet:** Ready-to-submit `1.6.0` manifests are in [`packaging/winget/`](../packaging/winget/) — follow [`docs/directory-submissions.md`](directory-submissions.md#2-winget-microsoftwinget-pkgs).
- **Homebrew Tap Future Updates:** Run [`scripts/update-homebrew-cask.sh`](../scripts/update-homebrew-cask.sh) `vX.Y.Z [--push]` after each new release tag.
- **AlternativeTo & GitHub Awesome Lists:** Copy-paste entries for AlternativeTo, `awesome-selfhosted`, and `awesome-privacy` are in [`docs/directory-submissions.md`](directory-submissions.md).
- **GitHub Repo Settings:** GitHub Discussions and discovery topics (`local-first`, `file-transfer`, `android`, `macos`, `wails`, `golang`, `mtls`, `self-hosted`, `ocr`, `privacy`, `zero-knowledge`) are enabled on `Mohi1038/bridge`.

---

## 4. Launch Post Drafts

Post in waves over 3–5 days (not all in one hour) so you can reply quickly to every comment.

### Wave 1: `r/macapps` / `r/androidapps` (Attach 20s native video directly!)
**Title:** `I built Bridge — a local-first AirDrop + Scan-to-Desktop OCR + Browser Handoff app for Mac & Android (open source, zero accounts)`

**Top comment:**
> Website & downloads: https://mohi1038.github.io/bridge/
> Repo: https://github.com/Mohi1038/bridge
>
> I use a MacBook + Android phone and wanted something beyond one-off file drops:
> - **Scan to Desktop:** scan a doc on Android with on-device offline OCR → lands as a searchable PDF in Mac Inbox (`Cmd+K` finds text inside it).
> - **Resumable 4 MiB chunked transfers** with SHA-256 verification and conflict policies.
> - **1-click Browser Handoff** (Chrome/Brave/Edge MV3 extension over loopback Bearer auth).
> - **Guest / iOS Browser Drop** via expiring PIN-protected QR links.
> - **Strict TLS 1.3 mTLS** with ECDSA P-256 SPKI pinning, clipboard OTP/secret blocking, and zero telemetry.
>
> Note: macOS/Windows builds aren't notarized yet (README explains Gatekeeper/SmartScreen + `SHA256SUMS` / `gh attestation verify`), and there's no iOS native app yet. Feedback and bug reports welcome!

### Wave 2: `r/selfhosted`
**Title:** `Bridge v0.2.2 – Local-first Mac/PC ↔ Android file & context layer with multi-arch Docker peer + self-hostable zero-knowledge TLS 1.3 relay`

**Body highlights:**
- Direct LAN first, automatic Tailscale/WireGuard VPN (`100.64.0.0/10`) detection, optional zero-knowledge TCP/TLS 1.3 passthrough relay (`-relay-server :8443`) that never terminates inner device mTLS or stores files.
- Headless peer runs as `ghcr.io/mohi1038/bridge:latest` (`linux/amd64` + `linux/arm64`).
- Opt-in read-only remote folder browsing (`/v1/browse/*`), temporary expiring QR links for non-Bridge devices, and full threat model in `docs/threat-model.md`.
- Link: https://github.com/Mohi1038/bridge

### Wave 3: Hacker News (`Show HN`)
**Title:** `Show HN: Bridge – Local-first Mac/PC to Android layer with mTLS 1.3, OCR inbox, and relay`

**First comment:**
> Bridge is a local-first Go + Wails + Kotlin/Compose personal device layer connecting macOS, Windows, Linux, and Android without accounts or telemetry.
>
> Technical highlights:
> - Mutual TLS 1.3 with ECDSA P-256 keys, `bridge://<spki-sha256>` SAN binding, SPKI pinning across leaf cert renewals, and `X25519MLKEM768` hybrid key exchange in Go 1.26.
> - `4 MiB` resumable chunked HTTP streaming with SQLite chunk bitmaps and per-chunk SHA-256.
> - Pure-Go SQLite FTS5 Universal Search (`<2ms` across 10k items) indexing Inbox, on-device OCR text layers, Handoffs, clipboard history, and transfers.
> - Opt-in zero-knowledge relay splicing opaque end-to-end mTLS byte streams (no inner TLS termination, no disk storage).
> - Automated CI: `go test -race`, `govulncheck`, Android JUnit cross-platform SAS golden vectors, SHA-pinned Actions, and GitHub build provenance attestations.
>
> Current caveats: not yet independently audited, macOS/Windows binaries aren't signed/notarized yet, and iOS uses the temporary Browser Drop page rather than a native app.
>
> Repo: https://github.com/Mohi1038/bridge
> Threat model: https://github.com/Mohi1038/bridge/blob/main/docs/threat-model.md

### Wave 4: `r/privacy` / `r/opensource` / Mastodon (`#selfhosted`, `#FOSS`)
Focus on: zero accounts, zero telemetry, published threat model, Private Vulnerability Reporting enabled, clipboard secret/OTP/password-manager blocking, offline OCR, and reproducible checksums + provenance attestations.
