# Testing Bridge

You can run the automated checks yourself; they do not require friends or external accounts. CI runs these checks on pushes and pull requests.

## Automated checks

Run each command from the repository root:

```sh
cd core && go vet ./... && go test -race -count=1 ./...
cd ../desktop && go vet ./... && go test -race -count=1 ./...
cd frontend && npm ci && npm run build
cd ../../android && gradle testDebugUnitTest assembleDebug --no-daemon
```

The Android command requires a configured Android SDK and Gradle 8.11.1. The desktop frontend build includes TypeScript type-checking.

The Android JVM unit test suite (`android/app/src/test/`) verifies cross-platform SAS derivation against Go's golden vector, ECDSA P-256 SAN certificate binding, `transferId` and relative path validation, and `bridge://pair` URI parsing. CI runs both the Android test task and debug/release APK builds.

## Solo device checks

With an Android phone and a desktop on the same trusted Wi-Fi, try the main flows in both directions:

1. Pair the phone and desktop, confirm the displayed verification code, then transfer a small file and a file larger than 4 MiB.
2. Compare the received file's SHA-256 with the original and confirm duplicate-file choices behave as expected.
3. Pause and resume a transfer; repeat while briefly disconnecting one device from Wi-Fi.
4. Send a link and text to the Inbox, then try the browser handoff and clipboard features only after explicitly enabling their permissions.
5. Create a temporary browser share, verify its PIN and expiration behavior, and test that a used download limit prevents another download.
6. Approve a read-only folder, browse it from the phone, revoke access, and confirm browsing stops.
7. Revoke a paired device and verify it can no longer connect.

Use files you own and a trusted network. Avoid using real secrets in clipboard tests or sharing public test links. Record the app version, operating system, exact steps, expected result, actual result, and sanitized logs when reporting a bug; never attach file contents, private keys, pairing QR codes, or tokens.

Passing these checks on your own devices is useful evidence, but it does not replace testing on other hardware, operating systems, and network configurations.
