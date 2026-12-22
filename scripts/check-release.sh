#!/bin/sh
set -eu

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
./scripts/require-clean-release.sh "$ROOT"

./scripts/check-secrets.sh
make check
make race
./scripts/smoke-server.sh
make package-all
node scripts/verify-release-artifacts.mjs dist

VERSION="$(node -e 'const fs=require("fs");process.stdout.write(JSON.parse(fs.readFileSync("wails.json","utf8")).info.productVersion);')"
case "$(uname -s)" in
  Darwin)
    TARGET_ARCH="${FLANKER_TARGET_ARCH:-$(go env GOARCH)}"
    APP_BIN="$ROOT/dist/flanker-$VERSION-macos-$TARGET_ARCH/flanker.app/Contents/MacOS/flanker"
    if [ ! -x "$APP_BIN" ]; then
      echo "release check: packaged macOS binary is missing: $APP_BIN" >&2
      exit 1
    fi
    FLANKER_WEBVIEW_APP_BIN="$APP_BIN" \
    FLANKER_WEBVIEW_SMOKE_SKIP_BUILD=1 \
      ./scripts/webview-smoke.sh
    ;;
  MINGW*|MSYS*|CYGWIN*)
    TARGET_ARCH="${FLANKER_TARGET_ARCH:-amd64}"
    APP_BIN="$ROOT/dist/flanker-$VERSION-windows-$TARGET_ARCH/flanker.exe"
    if [ ! -x "$APP_BIN" ]; then
      echo "release check: packaged Windows binary is missing: $APP_BIN" >&2
      exit 1
    fi
    FLANKER_WEBVIEW_APP_BIN="$APP_BIN" \
    FLANKER_WEBVIEW_SMOKE_SKIP_BUILD=1 \
      ./scripts/webview-smoke.sh
    ;;
  *)
    echo "release check: server artifacts verified; Wails desktop packaging is only configured for macOS and Windows"
    ;;
esac

echo "release check: ok"
