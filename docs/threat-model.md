# Bridge Threat Model & Security Controls

**Scope:** Local-area network (LAN / Wi-Fi / Hotspot) peer-to-peer connectivity between macOS, Windows, Linux, and Android devices.

---

## 1. Threat Assumptions

Bridge assumes:
- The local Wi-Fi/LAN is **untrusted** (rogue peers, ARP/mDNS spoofing, passive sniffing, captive portals, or MITM proxies may exist).
- Senders—even once paired—must not be able to write outside the user's configured download directory or exhaust unbounded memory/disk without user consent.
- Clipboard content often contains high-value credentials (OTPs, API tokens, private keys, password-manager entries) that must never be silently leaked.

---

## 2. Attack Surface & Mitigations

| Threat | Mitigation Implemented in Bridge |
| :--- | :--- |
| **Passive Eavesdropping on LAN** | TLS 1.3 enforced (`MinVersion: tls.VersionTLS13`) with `X25519MLKEM768` / `X25519` forward-secret key exchange and AEAD ciphers. |
| **Active MITM / mDNS Spoofing** | Every device certificate embeds `URI:bridge://<SHA256(Ed25519PubKey)>` signed by the Ed25519 key. Peer certificates are pinned by SHA-256 (`certSha256`) and verified via out-of-band QR or 6-digit HKDF-SHA256 SAS confirmation. |
| **QR Token Replay** | Single-use 128-bit `nonce` with 5-minute TTL; deleted atomically upon first consumption (`pairing.Manager.HandleIncomingRequest`). |
| **Pairing Brute Force / Flood** | Per-source-IP sliding window rate limiter (`maxPairingAttempts = 8 / 60s`), constant-time PIN comparison (`crypto/subtle`). |
| **Stolen / Lost Device** | Instant one-click revocation (`RevokeDevice`) sets `revoked = 1` in SQLite, drops active WebSocket/HTTP client pools, and rejects all subsequent mTLS requests (`403 Forbidden`). |
| **Path Traversal (`../`, Symlinks, Reserved Names)** | `transfer.SanitizeRelativePath` blocks `..`, leading `/`, Windows drive letters, null bytes, control chars, and `CON/PRN/NUL/COM*/LPT*`; `ResolveSafeDestination` resolves canonical paths via `EvalSymlinks` and forbids escaping `DownloadDir`. |
| **Corrupted / Tampered Transfers** | Per-chunk `X-Chunk-SHA256` verification before disk write + full-file streaming SHA-256 check before atomic promotion out of staging. |
| **Unsolicited File Drops** | Transfers from peers without explicit `autoAccept` enter `pending_approval` and chunk uploads return `202 Accepted` without writing staging bytes until accepted by the user. |
| **Clipboard Credential Leakage** | Clipboard sync is strictly opt-in (`clipboardSync: false` default) + per-device permission (`allowClipboard`). Desktop (`darwin`/`windows`/`linux`) and Android clipboard monitors apply anti-loop hashing (`IsRecentRemote`) and block API keys (`sk-`, `ghp_`, `AKIA`, `AIza`, `xox*`), JWTs, PEM private keys, OTP codes, Luhn-valid card numbers, and excluded password managers (1Password, Bitwarden, Keychain Access, KeePassXC). |
| **Security Observability** | Security-sensitive actions (pairing confirmations/rejections, device revocations, blocked clipboard pushes, accepted/rejected transfers) are recorded locally in SQLite `audit_logs`. |
| **Scheme Injection via Handoff / Inbox Links** | `handoff.ValidateHTTPURL` (and Android `isSafeHttpUrl` + UI link guards) enforce a strict `http`/`https` scheme allowlist with non-empty host on both `/v1/handoff` ingestion and open actions, blocking `javascript:`, `file://`, `data:`, and `vbscript:`. |
| **Automation Arbitrary Execution / Infinite Loops** | `automate.Service` forbids shell/command execution via a strict action allowlist (`add_tag`, `pin_inbox`, `move_to_subfolder`, `save_to_inbox`, `open_url`), confines subfolder moves inside `DownloadDir` via `ResolveSafeDestination`, deduplicates `(ruleId, targetId)` keys against loops, and supports `requireConfirm` approval gates. |
| **Compromised / Untrusted Remote Relay Server** | Remote Relay is strictly opt-in (`remoteRelayEnabled: false` default). Control/tunnel requests require ECDSA P-256 signatures with nonce + ±5 min replay protection, target devices ignore untrusted callers locally, and the relay splices opaque end-to-end **mTLS 1.3** ciphertext streams without ever terminating inner device TLS or storing files. |
| **Memory / Payload DoS** | Bounded JSON request reader (`2 MiB`), bounded header size (`64 KiB`), bounded chunk upload (`<= item.ChunkSize`), and max manifest item count (`50,000`). |
