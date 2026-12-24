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
remove_temp_tree() {
  attempts=0
  while [ -e "$1" ] && [ "$attempts" -lt 10 ]; do
    attempts=$((attempts + 1))
    rm -rf "$1" 2>/dev/null || true
    [ ! -e "$1" ] && return 0
    sleep 1
  done
  [ ! -e "$1" ]
}
cleanup() {
  if [ -n "$APP_PID" ] && kill -0 "$APP_PID" 2>/dev/null; then
    kill -TERM "$APP_PID" 2>/dev/null || true
    for _ in 1 2 3; do
      kill -0 "$APP_PID" 2>/dev/null || break
      sleep 1
    done
    if kill -0 "$APP_PID" 2>/dev/null; then
      kill -KILL "$APP_PID" 2>/dev/null || true
    fi
    wait "$APP_PID" 2>/dev/null || true
  fi
  remove_temp_tree "$TMP_ROOT" || true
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
PROFILE_DIR="$TMP_ROOT/webview-profile"
mkdir -p "$PROFILE_DIR"
chmod 700 "$PROFILE_DIR"
NATIVE_PROFILE_DIR="$(native_path "$PROFILE_DIR")"
EXTERNAL_TIMEOUT="${FLANKER_WEBVIEW_SMOKE_EXTERNAL_TIMEOUT:-150}"
case "$EXTERNAL_TIMEOUT" in
  ''|*[!0-9]*)
    echo "webview smoke: external timeout must be a positive integer of seconds" >&2
    exit 2
    ;;
esac
if [ "$EXTERNAL_TIMEOUT" -le 0 ]; then
  echo "webview smoke: external timeout must be positive" >&2
  exit 2
fi

FLANKER_DATA_DIR="$NATIVE_DATA_DIR" \
FLANKER_WEBVIEW_PROFILE_DIR="$NATIVE_PROFILE_DIR" \
FLANKER_LOG_LEVEL="info" \
FLANKER_WEBVIEW_SMOKE="1" \
FLANKER_WEBVIEW_SMOKE_TIMEOUT="${FLANKER_WEBVIEW_SMOKE_TIMEOUT:-90}" \
  "$APP_BIN" &
APP_PID=$!

elapsed=0
while kill -0 "$APP_PID" 2>/dev/null; do
  if [ "$elapsed" -ge "$EXTERNAL_TIMEOUT" ]; then
    echo "webview smoke: external timeout after ${EXTERNAL_TIMEOUT}s; terminating app" >&2
    kill -TERM "$APP_PID" 2>/dev/null || true
    sleep 1
    if kill -0 "$APP_PID" 2>/dev/null; then
      kill -KILL "$APP_PID" 2>/dev/null || true
    fi
    wait "$APP_PID" 2>/dev/null || true
    APP_PID=""
    exit 1
  fi
  sleep 1
  elapsed=$((elapsed + 1))
done
if wait "$APP_PID"; then
  APP_STATUS=0
else
  APP_STATUS=$?
fi
APP_PID=""
if [ "$APP_STATUS" -ne 0 ]; then
  exit "$APP_STATUS"
fi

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

if [ ! -d "$PROFILE_DIR" ]; then
  echo "webview smoke: temporary WebView profile directory disappeared before cleanup" >&2
  exit 1
fi
if ! remove_temp_tree "$PROFILE_DIR" || ! remove_temp_tree "$DATA_DIR"; then
  echo "webview smoke: failed to clean temporary profile or data directory" >&2
  exit 1
fi
echo "webview smoke: temporary profile and data cleaned"
echo "webview smoke: ok"
