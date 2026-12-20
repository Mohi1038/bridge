# BRIDGE/1 Wire Protocol Specification

**Version:** `1.0`  
**Transport:** HTTPS (TLS 1.3 only) + WebSocket over mTLS on TCP port `53317` (configurable)  
**Discovery:** mDNS / DNS-SD (`_bridge._tcp.local.`) + Direct IP Fallback + QR Out-of-Band URI

---

## 1. Device Identity & TLS Binding

Every Bridge node holds a persistent keypair `(pk_id, sk_id)`:
- **All Platforms (Go Core & Android):** **ECDSA P-256** keypair (`X509` SubjectPublicKeyInfo DER).
- **Device ID:** `hex(SHA-256(pk_id))` (64-character lowercase hex).
- **Certificate Binding:** Each node presents an X.509 certificate whose Subject Public Key is `pk_id` and whose Subject Alternative Name (SAN) contains `URI:bridge://<deviceId>`.
- **Mutual Authentication (mTLS):** All transfer, status, and clipboard endpoints require a client certificate verified against the node's local `trusted_devices` store (`deviceId` SPKI pin, `revoked == 0`), seamlessly surviving routine leaf certificate renewals. `POST /v1/pair/request` also requires a valid client certificate matching the claimed identity.

---

## 2. Discovery (`_bridge._tcp.local.`)

Nodes advertise `_bridge._tcp.local.` with TXT key-value pairs:
- `v=1`
- `id=<64-char deviceId>`
- `name=<user-defined device alias>`
- `os=<darwin|android|windows|linux|ios>`
- `port=<listening TCP port>`

No sensitive keys, clipboard payloads, or file metadata are broadcast over mDNS.

---

## 3. Pairing Flows

### 3.1 Out-of-Band QR URI
```text
bridge://pair?v=1&id=<deviceId>&name=<alias>&os=<os>&pk=<base64_spki_p256>&cert=<cert_sha256>&ep=<ip1:port,ip2:port>&nonce=<128bit_hex>&exp=<unix_sec>
```
- The `nonce` is **single-use** and expires in **300 seconds**.
- The initiator connects over TLS 1.3 pinning both `deviceId` and `certSha256`, then calls `POST /v1/pair/request` with `qrToken`.

### 3.2 Manual IP + Short Authenticated String (SAS)
- When QR is unavailable, the initiator connects to `<ip>:<port>` and calls `POST /v1/pair/request`.
- Both peers independently compute:
  $$\text{SAS} = \text{uint32}(\text{HKDF-SHA256}(\text{sort}(fp_A:nonce_A,\; fp_B:nonce_B),\; \text{"bridge-v1-sas-confirmation"})) \bmod 10^6$$
- The user confirms the identical 6-digit SAS on both screens before the peer is added to `trusted_devices`.

---

## 4. Endpoints (`BRIDGE/1`)

| Method | Path | Auth | Purpose |
| :--- | :--- | :--- | :--- |
| `GET` | `/v1/health` | TLS 1.3 | Public node capability & identity metadata |
| `POST` | `/v1/pair/request` | TLS 1.3 + Rate Limit | Initiate QR, PIN, or SAS pairing |
| `POST` | `/v1/transfers/init` | mTLS Trusted | Negotiate manifest or resume existing transfer |
| `GET` | `/v1/transfers/{id}/status` | mTLS Trusted | Query committed chunk bitmaps per item |
| `PUT` | `/v1/transfers/{id}/chunks/{itemIdx}/{chunkIdx}` | mTLS Trusted | Upload chunk with `X-Chunk-SHA256` verification (`202 Accepted` if still awaiting approval) |
| `POST` | `/v1/transfers/{id}/commit` | mTLS Trusted | Verify full-file SHA-256 & promote atomically |
| `POST` | `/v1/transfers/{id}/cancel` | mTLS Trusted | Abort active transfer and purge staging files |
| `POST` | `/v1/clipboard` | mTLS Trusted + Permission | Push text/URL clipboard item |
| `POST` | `/v1/handoff` | mTLS Trusted | Send structured Handoff package (strict `http`/`https` URL allowlist) |
| `GET` | `/v1/ws` | mTLS Trusted | Live control channel |

---

## 5. Resumable Chunked Transfer State Machine

1. **Negotiate:** Sender computes SHA-256 of every file and sends `InitRequest` (`transferId = UUIDv4/v7`, `chunkSize = 4 MiB`, `items[]`).
2. **Bitmap Resume:** If `transferId` already exists on the receiver for that `peerDeviceId`, the receiver returns `missingChunks[]` from its SQLite `chunk_bitmap` instead of restarting from zero.
3. **Chunk Upload:** Each chunk is sent via `PUT` with `X-Chunk-SHA256`. Receiver verifies the digest before writing at `chunkIndex * chunkSize` in `<staging>/<transferId>/item-<i>.bridgepart` and setting the bit in SQLite.
4. **Atomic Commit:** On `POST /v1/transfers/{id}/commit`, the receiver verifies all chunks are present, computes full-file SHA-256, validates path containment, applies the conflict policy (`rename`, `skip`, `replace`, `keep_both`), and promotes the file atomically.
