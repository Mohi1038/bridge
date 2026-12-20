# Bridge `v0.2.2` Launch Checklist & Distribution Kit

Everything needed to cut `v0.2.2`, capture high-converting demo media, publish to package managers/directories, and launch across communities.

---

## 1. Cut & Verify the `v0.2.2` Release

1. After pushing the launch-prep commit to `main` and confirming CI is green, tag and push `v0.2.2`:
   ```sh
   git tag v0.2.2
   git push origin v0.2.2
   ```
2. Open **GitHub → Actions → Build Bridge Cross-Platform (`v0.2.2`)** and approve the `android-release` environment deployment gate.
3. Once `publish-release` completes, verify assets and checksums:
   ```sh
   gh release view v0.2.2
   ```
4. **Install the signed minified release APK** (`Bridge-v0.2.2-android.apk`) on a physical Android phone and verify:
   - QR pairing and manual IP pairing (confirm **Trust Device** / **Confirm SAS & Trust** gate works on both ends).
   - File transfer > 4 MiB + pause/resume + SHA-256 match.
   - Document Scan + offline OCR arrives searchable in Desktop Inbox (`Cmd/Ctrl+K`).
   - Temporary LAN Web Share with PIN submits via `POST /s/<token>/auth` (no `?pin=` in URL) and rate-limits after 5 bad attempts.
   - Browser extension connects to `http://127.0.0.1:53318` and rejects non-loopback endpoints.
   - Launching Bridge on macOS with Clipboard Sync OFF does not trigger any System Events / clipboard prompt.

---

## 2. Demo Media Shot List (Biggest Conversion Lever)

Record these before posting to Reddit or Hacker News, save them in `docs/assets/`, and embed them near the top of `README.md`:

1. **Hero clip (`demo-scan-to-desktop.mp4` / `.gif`, ~20 seconds, split screen):**
   - Seconds 0–6: Tap **Scan Document** on Android, scan a receipt or printed page.
   - Seconds 6–10: Send to Mac — searchable PDF appears in the desktop Inbox.
   - Seconds 10–16: Press `Cmd+K` on Mac and type a word printed on the page — instant hit.
   - Seconds 16–20: Show brief tagline: *"Local-first. TLS 1.3 mTLS. Zero accounts."*
2. **3 clean screenshots (`1280×720` or `2×` Retina):**
   - `docs/assets/screenshot-desktop-inbox.png` — Desktop Obsidian UI showing Inbox + `Cmd+K` search overlay.
   - `docs/assets/screenshot-android.png` — Android companion app showing paired device + recent transfers / scan action.
   - `docs/assets/screenshot-webshare.png` — Phone browser opening a temporary PIN-protected QR share / drop page without Bridge installed.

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

  postflight do
    system_command "/usr/bin/xattr", args: ["-dr", "com.apple.quarantine", "#{appdir}/Bridge.app"]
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
- **IzzyOnDroid / F-Droid:** Submit after tagging `v0.2.2` with reproducible release APK details and `README.md` screenshots. (Note: `play-services-mlkit-document-scanner` uses Play Services, so mention that clearly for IzzyOnDroid review.)
- **Chrome Web Store (\$5 one-time fee):** Upload `Bridge-v0.2.2-browser-extension.zip` with screenshots showing 1-click Handoff.
- **WinGet:** Submit manifest pointing to `Bridge-v0.2.2-windows-amd64.exe` once signed or ready.
- **AlternativeTo:** Add Bridge as an alternative to *AirDrop*, *LocalSend*, *KDE Connect*, *PairDrop*, and *Pushbullet*.
- **GitHub Awesome Lists:** Open PRs to `awesome-selfhosted` (highlighting Docker + zero-knowledge relay) and `awesome-privacy`.
- **GitHub Repo Settings:** GitHub Discussions and discovery topics (`local-first`, `file-transfer`, `android`, `macos`, `wails`, `golang`, `mtls`, `self-hosted`, `ocr`, `privacy`, `zero-knowledge`) are enabled on `Mohi1038/bridge`.

---

## 4. Launch Post Drafts

Post in waves over 3–5 days (not all in one hour) so you can reply quickly to every comment.

### Wave 1: `r/macapps` / `r/androidapps` (Attach 20s native video directly!)
**Title:** `I built Bridge — a local-first AirDrop + Scan-to-Desktop OCR + Browser Handoff app for Mac & Android (open source, zero accounts)`

**Top comment:**
> Repo & downloads: https://github.com/Mohi1038/bridge/releases/latest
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
