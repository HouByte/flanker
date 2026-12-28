#!/bin/sh
set -eu

ROOT="$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
cd "$ROOT"

VERSION="${FLANKER_VERSION:?FLANKER_VERSION is required}"
APP="build/bin/flanker.app"
ARTIFACT="dist/flanker-${VERSION}-macos-universal.dmg"

mkdir -p dist

go run github.com/wailsapp/wails/v2/cmd/wails@v2.17.4 build \
  -clean \
  -trimpath \
  -ldflags "-s -w -buildid= -X github.com/HouByte/flanker/internal/desktop.appVersion=${VERSION}" \
  -platform darwin/universal \
  -o flanker

if [ ! -d "$APP" ]; then
  echo "macOS app bundle was not produced: $APP" >&2
  exit 1
fi

UPDATER_DIR="$APP/Contents/Resources/updater"
mkdir -p "$UPDATER_DIR"
cp release/product.yaml "$UPDATER_DIR/product.yaml"

if [ -n "${APPLE_CERTIFICATE:-}" ] && [ -n "${APPLE_SIGNING_IDENTITY:-}" ]; then
  codesign --force --deep --options runtime --timestamp --sign "$APPLE_SIGNING_IDENTITY" "$APP"
  codesign --verify --deep --strict --verbose=2 "$APP"
else
  codesign --force --deep --sign - "$APP"
  codesign --verify --deep --strict --verbose=2 "$APP"
fi

if [ -n "${FLANKER_WORK_DIR:-}" ]; then
  SIGNING_DIR="$FLANKER_WORK_DIR/signing"
  mkdir -p "$SIGNING_DIR"
  cp "$ROOT/scripts/sign-macos-dmg.sh" "$ROOT/scripts/notarize-macos-dmg.sh" "$SIGNING_DIR/"
  chmod 700 "$SIGNING_DIR/sign-macos-dmg.sh" "$SIGNING_DIR/notarize-macos-dmg.sh"
fi

if [ -n "${FLANKER_CLEAN_BUILD:-}" ]; then
  # Drop caches no longer needed after the signed app bundle is complete.
  rm -rf "$ROOT/frontend/node_modules"
  go clean -cache 2>/dev/null || true
fi
df -h "$ROOT" | tail -1

STAGE_DIR="$(mktemp -d "${TMPDIR:-/tmp}/flanker-dmg.XXXXXX")"
cleanup() {
  rm -rf "$STAGE_DIR"
}
trap cleanup EXIT HUP INT TERM

cp -R "$APP" "$STAGE_DIR/flanker.app"
ln -s /Applications "$STAGE_DIR/Applications"

payload_kib="$(du -sk "$STAGE_DIR" | awk '{print $1}')"
payload_mib="$(( (payload_kib + 1023) / 1024 ))"
image_mib="$(( payload_mib + payload_mib / 4 + 128 ))"

rm -f "$ARTIFACT"
# hdiutil can underestimate the volume needed by -srcfolder. Give it explicit
# headroom; UDZO still compresses away the unused blocks in the final image.
hdiutil create \
  -volname "Flanker" \
  -fs HFS+ \
  -size "${image_mib}m" \
  -srcfolder "$STAGE_DIR" \
  -ov \
  -format UDZO \
  "$ARTIFACT" >/dev/null
test -s "$ARTIFACT"
