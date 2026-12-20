# Chrome Web Store Submission Kit & Privacy Policy

Ready-to-paste copy, permission justifications, and privacy disclosures for publishing `Bridge-v0.2.2-browser-extension.zip` (Manifest V3) to the Chrome Web Store.

---

## 1. Store Listing Copy

- **Title:** `Bridge — One-Click Device Handoff`
- **Package File:** `Bridge-v0.2.2-browser-extension.zip` (from [v0.2.2 release](https://github.com/Mohi1038/bridge/releases/tag/v0.2.2))
- **Category:** Productivity
- **Language:** English
- **Homepage URL:** `https://github.com/Mohi1038/bridge`
- **Support URL:** `https://github.com/Mohi1038/bridge/issues`
- **Privacy Policy URL:** `https://github.com/Mohi1038/bridge/blob/main/docs/chrome-web-store.md#privacy-policy`

**Summary (≤132 chars):**
> Send open browser tabs, highlighted excerpts, and links straight to your paired phone or local Bridge Inbox.

**Detailed Description:**
> Bridge — One-Click Device Handoff connects your Chromium browser (Chrome, Brave, Edge, Arc, Vivaldi) to the local Bridge desktop app running on `127.0.0.1` so you can move tabs, links, and highlighted text between your computer and paired Android phone with one click.
>
> Key highlights:
> - One-click handoff of the active tab URL or title to your paired phone or local Bridge Inbox.
> - Right-click context menu to send links or highlighted text excerpts directly to Bridge.
> - Strict loopback-only networking: the extension only communicates with `http://127.0.0.1` (your local Bridge desktop app) using your local Bearer token. Non-loopback endpoints are rejected.
> - No accounts, no cloud servers, no analytics, and no tracking.
>
> Requires the open-source Bridge desktop app (macOS, Windows, or Linux):
> https://github.com/Mohi1038/bridge/releases/latest

**Single Purpose Description:**
> Send open browser tabs, links, and user-selected text excerpts from the browser to the user's local Bridge desktop application on `127.0.0.1` for handoff to their paired devices.

**Suggested Screenshots:**
- `docs/assets/screenshot-desktop-inbox.png` (1440×900 — resize/crop to 1280×800 for Web Store upload if prompted)
- `docs/assets/screenshot-scan-transfer.png`
- A quick screenshot of the extension popup connected to `http://127.0.0.1:53318`

---

## 2. Permission Justifications (Manifest V3)

Matches [`browser-extension/manifest.json`](../browser-extension/manifest.json):

| Permission | Justification |
|---|---|
| `tabs` | Reads the active tab's URL and title when the user clicks the extension icon or triggers a handoff so the tab can be sent to their local Bridge app. |
| `activeTab` | Grants temporary access to the currently active tab on explicit user action for one-click tab handoff. |
| `scripting` | Reads user-selected text excerpts on the active page when triggered via the toolbar action or context menu. |
| `storage` | Persists the user's local Bridge loopback URL (port), Bearer auth token, and preferred target device locally in Chrome extension storage. |
| `contextMenus` | Adds "Send link / selection via Bridge" entries to the right-click menu. |
| `alarms` | Schedules lightweight background checks against the local Bridge loopback endpoint to keep connection status and handoff state fresh. |
| `notifications` | Displays confirmation or error notifications when a tab, link, or excerpt is sent to Bridge. |
| Host: `http://127.0.0.1/*` | Strictly loopback-only communication with the user's local Bridge desktop daemon. Both `popup/popup.js` and `service-worker.js` reject non-loopback URLs. |

---

## 3. Data Usage & Security Declarations

- **Remote Code:** `No` — all JavaScript is bundled in the extension package; no remote scripts, `eval`, or external CDNs are loaded.
- **Data Collection:** `None` — no browsing history, personal info, authentication data, cookies, or telemetry are collected by the developer or transmitted to any remote server.
- **Third-Party Sharing:** `No` — data leaves the browser only to the user's own local Bridge process at `http://127.0.0.1`, which handles device-to-device mTLS 1.3 delivery under the user's control.

---

## Privacy Policy

*Effective date: December 2026*

**Bridge — One-Click Device Handoff** is an open-source browser extension published under the MIT License (`https://github.com/Mohi1038/bridge`).

1. **No remote data collection:** The extension does not collect, store on external servers, sell, or share any personal information, browsing history, analytics, crash reports, or telemetry with the developer or any third party.
2. **Local-only communication:** All network requests made by the extension are strictly restricted to the local loopback interface (`http://127.0.0.1/*`) to communicate with the Bridge desktop application running on the user's own computer.
3. **Local configuration storage:** Settings configured by the user (local loopback port/URL, local Bearer token, and target device preference) are stored locally in the browser using `chrome.storage` and are never synced to third-party servers by the extension.
4. **User-initiated handoffs:** Tab URLs, titles, links, and selected text are read only when the user explicitly clicks the extension icon or uses a Bridge context menu action.
5. **Contact:** For privacy questions or security reports, open an issue or use GitHub Private Vulnerability Reporting at `https://github.com/Mohi1038/bridge/security`.
