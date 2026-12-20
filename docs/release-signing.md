# Release Signing

## Android

The `v0.2.0` APK was signed with a CI-generated debug key. It is suitable only as an early sideload build; Android will not allow an in-place update from that APK to one signed with a production key. Back up any Bridge data you need and uninstall the debug-signed build before installing a future production-signed release.

Create one persistent upload keystore locally and keep a secure, backed-up copy outside the repository. Never commit it, put it in an issue, or paste its passwords into chat. Losing the key prevents future APKs from upgrading installs signed by it.

For example, `keytool` can create the keystore interactively:

```sh
keytool -genkeypair -v \
  -keystore bridge-release.jks \
  -alias bridge \
  -keyalg RSA \
  -keysize 2048 \
  -validity 10000
```

Convert the keystore to a single-line Base64 value. On macOS:

```sh
base64 < bridge-release.jks | tr -d '\n'
```

The repository's `android-release` environment is configured to allow only `v*` tags and require maintainer approval before deployment. The maintainer is the configured reviewer, and self-approval is allowed. Protect `main` with your chosen review and status-check rules, and keep release-tag creation limited to trusted maintainers.

Add these environment secrets to `android-release` (not repository-level secrets):

| Secret | Value |
| :--- | :--- |
| `BRIDGE_ANDROID_KEYSTORE_BASE64` | Single-line Base64 encoding of the keystore |
| `BRIDGE_ANDROID_STORE_PASSWORD` | Keystore password |
| `BRIDGE_ANDROID_KEY_ALIAS` | Alias used when creating the key |
| `BRIDGE_ANDROID_KEY_PASSWORD` | Key password |

Tagged `v*` releases fail instead of publishing an Android APK if these secrets are absent. Non-tag CI builds continue to produce debug APKs for development. The workflow decodes the keystore only into the runner's temporary directory.

For tagged CI builds, the APK version name comes from the tag (for example, `v0.2.1` becomes `0.2.1`) and its version code is derived deterministically from semver (`major * 100000 + minor * 1000 + patch * 10`, e.g., `0.2.1` → `2010`), keeping it reproducible and strictly above earlier releases. Local builds default to version `0.2.1` / code `2010`. Release builds apply explicit R8/ProGuard keep rules from `android/app/proguard-rules.pro`.

Before signing, CI also verifies that the tagged commit is present in `main` history. This check is defense in depth; it does not replace required environment reviewers or branch protection.

## Desktop platforms

macOS notarization and Windows code signing are not configured. They require developer/distribution credentials and platform-specific secrets; until configured, users may see operating-system warnings when opening downloaded builds.
