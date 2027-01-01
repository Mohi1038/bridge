# Directory & Package Manager Submission Kits

Copy-paste metadata and submission checklists for listing **Bridge** (`v0.3.0`) across Android auto-updaters, Windows/macOS package managers, software directories, and GitHub awesome lists.

---

## 1. Obtainium (Android Auto-Updates) — Active

Bridge publishes signed release APKs directly on GitHub Releases (`Bridge-v*-android.apk`) with zero extra restrictions. Users can track updates automatically with [Obtainium](https://github.com/ImranR98/Obtainium):

- **Importable JSON file:** [`docs/bridge-obtainium.json`](bridge-obtainium.json)
- **Raw 1-click import URL:** `https://raw.githubusercontent.com/Mohi1038/bridge/main/docs/bridge-obtainium.json`
- **Source URL:** `https://github.com/Mohi1038/bridge`
- **Latest APK:** [`Bridge-v0.3.0-android.apk`](https://github.com/Mohi1038/bridge/releases/tag/v0.3.0) (`versionCode 3000`)

> **Why not IzzyOnDroid?** IzzyOnDroid migrated off GitLab to Codeberg (`codeberg.org/IzzyOnDroid/repodata`). Its App Inclusion Policy explicitly rejects apps whose code was written in part with generative AI, enforces a 30 MB rule-of-thumb single-APK limit (`Bridge-v0.3.0-android.apk` is ~32 MB), and discourages `play-services-mlkit-document-scanner` / `mlkit:text-recognition`. Obtainium (and Google Play Store when ready) are the right Android channels for Bridge.

---

## 2. WinGet (`microsoft/winget-pkgs`)

Ready-to-submit `ManifestVersion: 1.28.0` manifests are committed at [`packaging/winget/`](../packaging/winget/):
- `Mohi1038.Bridge.yaml`
- `Mohi1038.Bridge.installer.yaml` (SHA-256 verified against `v0.3.0`: `1CACBE2F44EBF62C53215643B472B78964347DD4570B81AB0917E50FF3D0BAF0`)
- `Mohi1038.Bridge.locale.en-US.yaml`

**Active upstream PR:** [microsoft/winget-pkgs#522972](https://github.com/microsoft/winget-pkgs/pull/522972) (CLA signed; waiting for Microsoft's `GitHubRateLimited` validation pipeline to finish).

*(For future releases, `wingetcreate update Mohi1038.Bridge --version X.Y.Z --urls https://github.com/Mohi1038/bridge/releases/download/vX.Y.Z/Bridge-vX.Y.Z-windows-amd64.exe` automates updates.)*

---

## 3. AlternativeTo

**Submit URL:** `https://alternativeto.net/manage/add/`

- **Name:** `Bridge`
- **Official Website:** `https://mohi1038.github.io/bridge/`
- **Source Code:** `https://github.com/Mohi1038/bridge`
- **License:** Open Source (MIT)
- **Platforms:** macOS, Windows, Linux, Android, Chrome/Chromium Extension, Self-Hosted (Docker)
- **Categories:** File Sharing, Clipboard Manager, Document Scanner, LAN Messenger
- **Short Description:** Local-first Mac/PC & Android device layer with mTLS 1.3 parallel streaming transfers, notification mirroring & instant 2FA OTP auto-copy, bidirectional image clipboard & Auto-Screenshot Sync, offline OCR Inbox, PIN-protected Web Share, and a zero-knowledge self-hosted relay.
- **List as Alternative To:** *AirDrop*, *LocalSend*, *KDE Connect*, *PairDrop*, *Pushbullet*
- **Tags:** `local-first`, `open-source`, `no-registration`, `end-to-end-encrypted`, `self-hosted`, `ocr`, `clipboard-sync`
- **Media:** Upload `docs/assets/screenshot-desktop-inbox.png`, `docs/assets/screenshot-scan-transfer.png`, and `docs/assets/screenshot-webshare.png`.

---

## 4. GitHub Awesome Lists

### Submitted PRs
- **`jaywcjlove/awesome-mac`:** [PR #7137](https://github.com/jaywcjlove/awesome-mac/pull/7137) — added alphabetically under **File Sharing** across `README.md`, `README-zh.md`, `README-ja.md`, and `README-ko.md`.
- **`serhii-londar/open-source-mac-os-apps`:** [PR #3418](https://github.com/serhii-londar/open-source-mac-os-apps/pull/3418) — added alphabetically to `applications.json` under `sharing-files` and `utilities`.

### Human-Only Submissions (Manual Only)
Both repositories below explicitly prohibit AI-submitted PRs, so open them yourself when ready:

- **`Lissy93/awesome-privacy`:** Edit `awesome-privacy.yml` manually following [`.github/CONTRIBUTING.md`](https://github.com/Lissy93/awesome-privacy/blob/main/.github/CONTRIBUTING.md) (write the description and PR body yourself).
- **`awesome-selfhosted/awesome-selfhosted-data`:** Requires the first release to be **more than 4 months old** (Bridge becomes eligible in **April 2027**) and requires a human-authored `software/bridge.yml` + PR per [`CONTRIBUTING.md`](https://github.com/awesome-selfhosted/awesome-selfhosted-data/blob/master/CONTRIBUTING.md).

---

## 5. Homebrew Tap Updates (Future Releases)

After publishing a new GitHub release tag `vX.Y.Z`, update `Mohi1038/homebrew-tap` with:

```sh
./scripts/update-homebrew-cask.sh vX.Y.Z          # dry-run diff
./scripts/update-homebrew-cask.sh vX.Y.Z --push   # commit & push
```
