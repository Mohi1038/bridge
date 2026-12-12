# Document Scanning & On-Device OCR (Android)

Scan paper documents on Android and send them to a paired device as a searchable PDF.

## Flow

1. **Home → Scan Document** (a device must be paired and selected).
2. The scanner finds page edges, crops and straightens each page, and lets you
   reorder, retake, or apply filters. Up to 30 pages; gallery import is allowed.
3. Bridge saves the generated PDF to app-private cache (`cache/scans/`, last 20 kept)
   with a readable name such as `Scan 2026-12-12 16.52.01.pdf`.
4. Text is read from each page **on the phone** with the bundled ML Kit Latin model.
5. The PDF is sent through the normal chunked, resumable, SHA-256 verified transfer
   (end-to-end TLS 1.3 mTLS). The recognised text goes with it in the manifest.
6. The receiver files it in **Inbox** as a `document` tagged `scanned`, with the text
   as its body, so it can be found through **Universal Search** (`Cmd/Ctrl+K`).

## Protocol

No new endpoint. `POST /v1/transfers/init` items already have an optional
`textContent` field. For `file`/`folder` transfers it now means a *searchable text
layer* provided by the sender:

```json
{ "itemIndex": 0, "relPath": "Scan 2026-12-12 16.52.01.pdf", "sizeBytes": 48213,
  "sha256Expected": "…", "chunkSize": 4194304, "totalChunks": 1,
  "mimeType": "application/pdf", "textContent": "INVOICE #4821\nTotal due…" }
```

Older receivers keep the field but don't use it, so mixed versions still work.

## Security & privacy

| Concern | Handling |
| :--- | :--- |
| Data leaving the phone | OCR is fully offline. Pages and text only travel in your own TLS 1.3 transfer to a trusted device. |
| Scanner component | Edge detection, cropping and PDF creation run on the phone through Google Play services. Google Play may download the scanner module once. Without Play services the button explains that the scanner is unavailable. |
| Oversized / malicious text | The receiver runs `intel.SanitizeIndexText`: at most 64 KiB, invalid UTF-8 and control bytes dropped, multi-byte characters never split. |
| Execution | The text is only stored and indexed. It is never interpreted or executed. |
| Integrity | The PDF bytes are verified per chunk and as a whole file with SHA-256, the same as any other transfer. |

## Limitations

- OCR covers Latin-script languages (bundled model). Other scripts need extra ML Kit models.
- Recognition accuracy depends on lighting and print quality. The PDF is always sent,
  even when no text is found.
- Requires Google Play services for the scanning UI. OCR itself does not.
