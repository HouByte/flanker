#!/bin/sh
set -eu

ROOT="$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
cd "$ROOT"

VERSION="${INSTALLER_VERSION:?INSTALLER_VERSION is required}"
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
./scripts/build-updater-helper.sh darwin universal "$UPDATER_DIR/installer"
cp release/product.yaml "$UPDATER_DIR/product.yaml"

if [ -n "${APPLE_CERTIFICATE:-}" ] && [ -n "${APPLE_SIGNING_IDENTITY:-}" ]; then
  codesign --force --deep --options runtime --timestamp --sign "$APPLE_SIGNING_IDENTITY" "$APP"
  codesign --verify --deep --strict --verbose=2 "$APP"
else
  codesign --force --deep --sign - "$APP"
  codesign --verify --deep --strict --verbose=2 "$APP"
fi

if [ -n "${INSTALLER_WORK_DIR:-}" ]; then
  SIGNING_DIR="$INSTALLER_WORK_DIR/signing"
  mkdir -p "$SIGNING_DIR"
  cp "$ROOT/scripts/sign-macos-dmg.sh" "$ROOT/scripts/notarize-macos-dmg.sh" "$SIGNING_DIR/"
  chmod 700 "$SIGNING_DIR/sign-macos-dmg.sh" "$SIGNING_DIR/notarize-macos-dmg.sh"
fi

STAGE_DIR="$(mktemp -d "${TMPDIR:-/tmp}/flanker-dmg.XXXXXX")"
cleanup() {
  rm -rf "$STAGE_DIR"
}
trap cleanup EXIT HUP INT TERM

cp -R "$APP" "$STAGE_DIR/flanker.app"
ln -s /Applications "$STAGE_DIR/Applications"
rm -f "$ARTIFACT"
hdiutil create -volname "Flanker" -srcfolder "$STAGE_DIR" -ov -format UDZO "$ARTIFACT" >/dev/null
test -s "$ARTIFACT"
