# Directory & Package Manager Submission Kits

Copy-paste metadata and submission checklists for listing **Bridge** (`v0.3.0`) across Android repositories, Windows package managers, software directories, and GitHub awesome lists.

---

## 1. IzzyOnDroid (Android)

Fastlane metadata is already committed at [`fastlane/metadata/android/en-US/`](../fastlane/metadata/android/en-US/):
- `title.txt` — `Bridge`
- `short_description.txt` — 80-char tagline
- `full_description.txt` — full feature + Play Services ML Kit transparency note
- `changelogs/3000.txt` — release notes for `v0.3.0` (`versionCode 3000`)
- `images/icon.png` — 512×512 app icon
- `images/phoneScreenshots/1.png`, `2.png`, `3.png` — studio screenshots

**1-click App Request issue:** [Open pre-filled IzzyOnDroid issue](https://gitlab.com/IzzyOnDroid/repo/-/issues/new?issue%5Btitle%5D=New%20App%3A%20Bridge%20%28dev.bridge.app%29&issue%5Bdescription%5D=Repo%3A%20https%3A%2F%2Fgithub.com%2FMohi1038%2Fbridge%0AReleases%3A%20https%3A%2F%2Fgithub.com%2FMohi1038%2Fbridge%2Freleases%2Ftag%2Fv0.3.0%0AFastlane%20metadata%3A%20https%3A%2F%2Fgithub.com%2FMohi1038%2Fbridge%2Ftree%2Fmain%2Ffastlane%2Fmetadata%2Fandroid%2Fen-US%0AChangelog%3A%20https%3A%2F%2Fgithub.com%2FMohi1038%2Fbridge%2Fblob%2Fmain%2Ffastlane%2Fmetadata%2Fandroid%2Fen-US%2Fchangelogs%2F3000.txt%0ALicense%3A%20MIT%0ANote%3A%20Document%20scanning%20uses%20play-services-mlkit-document-scanner%3B%20core%20mTLS%20transfer%2C%20Web%20Share%2C%20and%20relay%20work%20without%20Play%20Services.)

**Submission repo:** `https://gitlab.com/IzzyOnDroid/repo` (open a new issue using the *App Request* template).

**Template details:**
- **Package ID:** `dev.bridge.app`
- **Source URL:** `https://github.com/Mohi1038/bridge`
- **Releases / APK:** `https://github.com/Mohi1038/bridge/releases/tag/v0.3.0` (`Bridge-v0.3.0-android.apk`)
- **License:** MIT
- **Category:** Connectivity / File Transfer
- **Anti-Feature / Dependency Note:** Document scanning and offline OCR use `com.google.android.gms:play-services-mlkit-document-scanner` (Google Play Services). Core pairing, mTLS 1.3 file transfers, Web Share, and relay networking work without Play Services or accounts.

---

## 2. WinGet (`microsoft/winget-pkgs`)

Ready-to-submit `ManifestVersion: 1.6.0` manifests are committed at [`packaging/winget/`](../packaging/winget/):
- `Mohi1038.Bridge.yaml`
- `Mohi1038.Bridge.installer.yaml` (SHA-256 verified against `v0.3.0`: `1CACBE2F44EBF62C53215643B472B78964347DD4570B81AB0917E50FF3D0BAF0`)
- `Mohi1038.Bridge.locale.en-US.yaml`

**Active upstream PR:** [microsoft/winget-pkgs#522972](https://github.com/microsoft/winget-pkgs/pull/522972) (from branch `Mohi1038:bridge-0.3.0` — sign Microsoft's CLA on the PR to unblock validation).

*(For future releases, `wingetcreate update Mohi1038.Bridge --version X.Y.Z --urls https://github.com/Mohi1038/bridge/releases/download/vX.Y.Z/Bridge-vX.Y.Z-windows-amd64.exe` automates updates.)*

---

## 3. AlternativeTo

**Submit URL:** `https://alternativeto.net/manage/add/`

- **Name:** `Bridge`
- **Official Website:** `https://github.com/Mohi1038/bridge`
- **License:** Open Source (MIT)
- **Platforms:** macOS, Windows, Linux, Android, Chrome/Chromium Extension, Self-Hosted (Docker)
- **Categories:** File Sharing, Clipboard Manager, Document Scanner, LAN Messenger
- **Short Description:** Local-first Mac/PC & Android device layer with mTLS 1.3 parallel streaming transfers, notification mirroring & instant 2FA OTP auto-copy, bidirectional image clipboard & Auto-Screenshot Sync, offline OCR Inbox, PIN-protected Web Share, and a zero-knowledge self-hosted relay.
- **List as Alternative To:** *AirDrop*, *LocalSend*, *KDE Connect*, *PairDrop*, *Pushbullet*
- **Tags:** `local-first`, `open-source`, `no-registration`, `end-to-end-encrypted`, `self-hosted`, `ocr`, `clipboard-sync`
- **Media:** Upload `docs/assets/screenshot-desktop-inbox.png`, `docs/assets/screenshot-scan-transfer.png`, and `docs/assets/screenshot-webshare.png`.

---

## 4. GitHub Awesome Lists

### `awesome-selfhosted/awesome-selfhosted`
Open a PR adding an entry under **File Transfer & Synchronization** (check repo alphabetical order & `awesome-selfhosted-data` format before submitting):

```markdown
- [Bridge](https://github.com/Mohi1038/bridge) - Local-first Mac/PC and Android file transfer, notification/2FA OTP mirroring, image clipboard, offline OCR inbox, and browser handoff layer with a 1-click self-hostable zero-knowledge TLS 1.3 passthrough relay. ([Source Code](https://github.com/Mohi1038/bridge)) `MIT` `Go/Docker`
```

### `pluja/awesome-privacy` (or similar privacy directories)
```markdown
- [Bridge](https://github.com/Mohi1038/bridge) - Open-source, zero-account, zero-telemetry Mac/PC ↔ Android file transfer, notification/OTP mirroring, image clipboard, and OCR inbox using mutual TLS 1.3 with SPKI pinning, secret/OTP clipboard guards, and an optional zero-knowledge relay.
```

---

## 5. Homebrew Tap Updates (Future Releases)

After publishing a new GitHub release tag `vX.Y.Z`, update `Mohi1038/homebrew-tap` with:

```sh
./scripts/update-homebrew-cask.sh vX.Y.Z          # dry-run diff
./scripts/update-homebrew-cask.sh vX.Y.Z --push   # commit & push
```
