#!/bin/sh
set -eu

ROOT="$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
cd "$ROOT"

VERSION="${FLANKER_VERSION:?FLANKER_VERSION is required}"
APP="build/bin/flanker.app"
ARTIFACT="dist/flanker-${VERSION}-macos-universal.dmg"
MINDCTX_VERSION="0.2.2"
MINDCTX_ARM64_SHA256="3d903f36a44be1b5e56fe0cf26e54ea5cc1294f3c83fbfb139ddbc6986146423"
MINDCTX_X64_SHA256="884064ceb2d1bee10db575b266dc80dd3f3efc0155af04c2e79d83f32de5b5b3"

download_mindctx() {
  asset="$1"
  destination="$2"
  expected="$3"
  if [ -f "$destination" ] && [ "$(shasum -a 256 "$destination" | awk '{print $1}')" = "$expected" ]; then
    return 0
  fi
  temporary="${destination}.download"
  rm -f "$temporary"
  curl -fsSL --retry 5 --retry-all-errors --retry-delay 2 --retry-max-time 120 \
    "https://github.com/HouByte/mindctx/releases/download/v${MINDCTX_VERSION}/${asset}" -o "$temporary"
  actual="$(shasum -a 256 "$temporary" | awk '{print $1}')"
  if [ "$actual" != "$expected" ]; then
    rm -f "$temporary"
    echo "mindctx checksum mismatch for ${asset}: got ${actual}, want ${expected}" >&2
    exit 1
  fi
  mv "$temporary" "$destination"
}

mkdir -p dist

go run github.com/wailsapp/wails/v2/cmd/wails@v2.17.4 build \
  -clean \
  -trimpath \
  -ldflags "-s -w -buildid= -X github.com/HouByte/flanker/internal/buildinfo.Version=${VERSION}" \
  -platform darwin/universal \
  -o flanker

if [ ! -d "$APP" ]; then
  echo "macOS app bundle was not produced: $APP" >&2
  exit 1
fi

MINDCTX_DIR="$APP/Contents/Resources/tools/mindctx"
MINDCTX_CACHE="${XDG_CACHE_HOME:-$HOME/Library/Caches}/flanker/mindctx-v${MINDCTX_VERSION}"
mkdir -p "$MINDCTX_DIR" "$MINDCTX_CACHE"
download_mindctx "mindctx-aarch64-apple-darwin" "$MINDCTX_CACHE/mindctx-aarch64-apple-darwin" "$MINDCTX_ARM64_SHA256"
download_mindctx "mindctx-x86_64-apple-darwin" "$MINDCTX_CACHE/mindctx-x86_64-apple-darwin" "$MINDCTX_X64_SHA256"
chmod 755 "$MINDCTX_CACHE/mindctx-aarch64-apple-darwin" "$MINDCTX_CACHE/mindctx-x86_64-apple-darwin"
lipo -create \
  "$MINDCTX_CACHE/mindctx-aarch64-apple-darwin" \
  "$MINDCTX_CACHE/mindctx-x86_64-apple-darwin" \
  -output "$MINDCTX_DIR/mindctx"
chmod 755 "$MINDCTX_DIR/mindctx"
printf '%s\n' "$MINDCTX_VERSION" > "$MINDCTX_DIR/VERSION"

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
