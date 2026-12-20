#!/usr/bin/env bash
set -euo pipefail

if [[ $# -lt 1 || $# -gt 2 ]]; then
  echo "Usage: $0 <vX.Y.Z> [--push]" >&2
  exit 1
fi

TAG="$1"
PUSH="${2:-}"

if [[ ! "$TAG" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "Error: tag must match vX.Y.Z (got: $TAG)" >&2
  exit 1
fi

if [[ -n "$PUSH" && "$PUSH" != "--push" ]]; then
  echo "Error: unknown option '$PUSH' (expected --push)" >&2
  exit 1
fi

VERSION="${TAG#v}"
ASSET="Bridge-${TAG}-macos-universal.zip"
BASE_URL="https://github.com/Mohi1038/bridge/releases/download/${TAG}"
TAP_REPO="https://github.com/Mohi1038/homebrew-tap.git"

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

echo "Fetching SHA256SUMS for ${TAG}..."
curl -fsSL "${BASE_URL}/SHA256SUMS" -o "${TMP_DIR}/SHA256SUMS"

SHA256="$(awk -v asset="$ASSET" '$2 == asset { print $1 }' "${TMP_DIR}/SHA256SUMS")"
if [[ ! "$SHA256" =~ ^[0-9a-f]{64}$ ]]; then
  echo "Error: could not find valid SHA-256 for ${ASSET} in SHA256SUMS" >&2
  cat "${TMP_DIR}/SHA256SUMS" >&2
  exit 1
fi

echo "Found ${ASSET}: ${SHA256}"
echo "Cloning ${TAP_REPO}..."
git clone --depth 1 "$TAP_REPO" "${TMP_DIR}/homebrew-tap"

CASK_FILE="${TMP_DIR}/homebrew-tap/Casks/bridge.rb"
if [[ ! -f "$CASK_FILE" ]]; then
  echo "Error: ${CASK_FILE} not found in homebrew-tap" >&2
  exit 1
fi

perl -0pi -e "s/(version\s+\")[^\"]+(\")/\${1}${VERSION}\${2}/; s/(sha256\s+\")[^\"]+(\")/\${1}${SHA256}\${2}/" "$CASK_FILE"

cd "${TMP_DIR}/homebrew-tap"
echo "=== Diff ==="
git diff

if git diff --quiet; then
  echo "Casks/bridge.rb is already up to date at ${VERSION}."
  exit 0
fi

if [[ "$PUSH" == "--push" ]]; then
  git add Casks/bridge.rb
  git commit -m "chore(cask): update bridge to ${TAG}"
  git push origin main
  echo "Pushed ${TAG} update to Mohi1038/homebrew-tap."
else
  echo "Dry run complete. Re-run with --push to commit and push to Mohi1038/homebrew-tap."
fi
