# Bridge Browser Extension (Manifest V3)

One-click browser tab, selection, and link **Handoff** to your paired phone/computer or local **Bridge Inbox** for Chrome, Brave, and Microsoft Edge.

## Setup (30 seconds)

1. Open **Bridge** on your computer and go to **Settings** (bottom-left gear icon).
2. Under **Browser Extension Loopback (`http://127.0.0.1:53318`)**, click **Copy Token**.
3. In Chrome / Brave / Edge, navigate to `chrome://extensions` and turn on **Developer mode**.
4. Click **Load unpacked** and select this [`browser-extension/`](./) folder.
5. Click the **Bridge** toolbar icon. On first use, paste your 64-character token and click **Connect Local Bridge**. Subsequent clicks send the active page and highlighted text directly to the saved device; right-click menus can send a page, selection, or link.

To change the default destination or token later, open the extension's **Details → Extension options** page.

## Security Model

- Talks **exclusively** to `http://127.0.0.1:53318` on the local machine—no cloud servers or external domains.
- Protected by a per-installation 256-bit Bearer token (`ConstantTimeCompare`) and strict `Origin` filtering (`chrome-extension://`, `moz-extension://`, `safari-web-extension://` only) so websites can never invoke the local API.
- Token can be rotated at any time from **Bridge → Settings → Rotate**.
