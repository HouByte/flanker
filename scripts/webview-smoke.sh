#!/bin/sh
set -eu
umask 077

native_path() {
  if command -v cygpath >/dev/null 2>&1; then
    cygpath -w "$1"
  else
    printf '%s\n' "$1"
  fi
}

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

TMP_ROOT="$(mktemp -d "${TMPDIR:-/tmp}/flanker-webview-smoke.XXXXXX")"
chmod 700 "$TMP_ROOT"
APP_PID=""
cleanup() {
  if [ -n "$APP_PID" ] && kill -0 "$APP_PID" 2>/dev/null; then
    kill -TERM "$APP_PID" 2>/dev/null || true
    wait "$APP_PID" 2>/dev/null || true
  fi
  rm -rf "$TMP_ROOT"
}
trap cleanup EXIT INT TERM

echo "webview smoke host: $(uname -srm)"
if [ "${FLANKER_WEBVIEW_SMOKE_SKIP_BUILD:-0}" != "1" ]; then
  GOPATH_BIN="$(go env GOPATH)/bin"
  PATH="$GOPATH_BIN:$PATH"
  export PATH
  if ! command -v wails >/dev/null 2>&1; then
    echo "webview smoke: wails CLI is required" >&2
    exit 1
  fi
  wails build -clean -trimpath -ldflags "-s -w -buildid="
fi

if [ -n "${FLANKER_WEBVIEW_APP_BIN:-}" ]; then
  APP_BIN="$FLANKER_WEBVIEW_APP_BIN"
else
  case "$(uname -s)" in
    Darwin)
      APP_BIN="$ROOT/build/bin/flanker.app/Contents/MacOS/flanker"
      ;;
    MINGW*|MSYS*|CYGWIN*)
      APP_BIN="$ROOT/build/bin/flanker.exe"
      if [ ! -x "$APP_BIN" ]; then
        APP_BIN="$(find "$ROOT/build/bin" -maxdepth 1 -type f -name '*.exe' | head -1 || true)"
      fi
      ;;
    *)
      echo "webview smoke: the Wails WebView harness supports macOS WKWebView and Windows WebView2" >&2
      exit 2
      ;;
  esac
fi

if [ -z "${APP_BIN:-}" ] || [ ! -x "$APP_BIN" ]; then
  echo "webview smoke: built desktop binary was not found" >&2
  exit 1
fi

DATA_DIR="$TMP_ROOT/data"
NATIVE_DATA_DIR="$(native_path "$DATA_DIR")"
FLANKER_DATA_DIR="$NATIVE_DATA_DIR" \
FLANKER_LOG_LEVEL="info" \
FLANKER_WEBVIEW_SMOKE="1" \
FLANKER_WEBVIEW_SMOKE_TIMEOUT="${FLANKER_WEBVIEW_SMOKE_TIMEOUT:-90}" \
  "$APP_BIN" &
APP_PID=$!
wait "$APP_PID"
APP_PID=""

if [ ! -s "$DATA_DIR/flanker.db" ]; then
  echo "webview smoke: temporary database was not created" >&2
  exit 1
fi
case "$(uname -s)" in
  MINGW*|MSYS*|CYGWIN*)
    ;;
  *)
    node -e '
      const fs=require("fs");
      for (const [label,path,mode] of [["data dir",process.argv[1],0o700],["database",process.argv[2],0o600]]) {
        const actual=fs.statSync(path).mode & 0o777;
        if (actual !== mode) { console.error(`${label} mode ${actual.toString(8)} != ${mode.toString(8)}`); process.exit(1); }
      }
    ' "$NATIVE_DATA_DIR" "$(native_path "$DATA_DIR/flanker.db")"
    ;;
esac
echo "webview smoke: ok"
