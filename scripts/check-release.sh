#!/bin/sh
set -eu

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

./scripts/check-secrets.sh
make check
make race
./scripts/smoke-server.sh
make package-server

case "$(uname -s)" in
  Darwin)
    make package-macos
    FLANKER_WEBVIEW_SMOKE_SKIP_BUILD=1 ./scripts/webview-smoke.sh
    ;;
  MINGW*|MSYS*|CYGWIN*)
    make package-windows
    FLANKER_WEBVIEW_SMOKE_SKIP_BUILD=1 ./scripts/webview-smoke.sh
    ;;
  *)
    echo "release check: server artifacts verified; Wails desktop packaging is only configured for macOS and Windows"
    ;;
esac

echo "release check: ok"
