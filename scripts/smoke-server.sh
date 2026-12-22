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

TMP_ROOT="$(mktemp -d "${TMPDIR:-/tmp}/flanker-server-smoke.XXXXXX")"
chmod 700 "$TMP_ROOT"
SERVER_PID=""
cleanup() {
  if [ -n "$SERVER_PID" ] && kill -0 "$SERVER_PID" 2>/dev/null; then
    kill -TERM "$SERVER_PID" 2>/dev/null || true
    wait "$SERVER_PID" 2>/dev/null || true
  fi
  rm -rf "$TMP_ROOT"
}
trap cleanup EXIT INT TERM

SERVER_BIN="${1:-}"
BACKUP_BIN="${2:-}"
if [ -z "$SERVER_BIN" ]; then
  SERVER_BIN="$TMP_ROOT/flanker-server"
  go build -trimpath -o "$(native_path "$SERVER_BIN")" ./cmd/flanker-server
fi
if [ -z "$BACKUP_BIN" ]; then
  BACKUP_BIN="$TMP_ROOT/flanker-backup"
  go build -trimpath -o "$(native_path "$BACKUP_BIN")" ./cmd/flanker-backup
fi

if [ ! -x "$SERVER_BIN" ]; then
  echo "server smoke: server binary is not executable: $SERVER_BIN" >&2
  exit 1
fi
if [ ! -x "$BACKUP_BIN" ]; then
  echo "server smoke: backup binary is not executable: $BACKUP_BIN" >&2
  exit 1
fi

TOKEN="flanker-smoke-$(node -e 'process.stdout.write(require("crypto").randomBytes(24).toString("hex"))')"
IDEM="idem-smoke-$(node -e 'process.stdout.write(require("crypto").randomBytes(24).toString("hex"))')"
PORT="$(node -e 'const net=require("net");const s=net.createServer();s.listen(0,"127.0.0.1",()=>{process.stdout.write(String(s.address().port));s.close();});')"
DATA_DIR="$TMP_ROOT/data"
NATIVE_DATA_DIR="$(native_path "$DATA_DIR")"
BASE_URL="http://127.0.0.1:$PORT/flanker/api/v1"

FLANKER_DATA_DIR="$NATIVE_DATA_DIR" \
FLANKER_SERVER_ADDR="127.0.0.1:$PORT" \
FLANKER_API_TOKEN="$TOKEN" \
FLANKER_LOG_LEVEL="debug" \
  "$SERVER_BIN" >"$TMP_ROOT/server.stdout" 2>"$TMP_ROOT/server.log" &
SERVER_PID=$!

ready=0
attempt=0
while [ "$attempt" -lt 100 ]; do
  if curl -fsS --max-time 1 -H "Authorization: Bearer $TOKEN" "$BASE_URL/session" >"$TMP_ROOT/session.json" 2>/dev/null; then
    ready=1
    break
  fi
  if ! kill -0 "$SERVER_PID" 2>/dev/null; then
    break
  fi
  attempt=$((attempt + 1))
  sleep 0.1
done
if [ "$ready" -ne 1 ]; then
  echo "server smoke: standalone server did not become ready" >&2
  cat "$TMP_ROOT/server.log" >&2 || true
  exit 1
fi

status="$(curl -sS -o "$TMP_ROOT/create.json" -w '%{http_code}' \
  -X POST "$BASE_URL/workspaces/01ARZ3NDEKTSV4RRFFQ69G5FAV/todos" \
  -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" -H "Idempotency-Key: $IDEM" \
  --data-binary '{"title":"release smoke"}' || true)"
# The placeholder workspace path must be rejected without echoing the token.
if [ "$status" != "404" ]; then
  echo "server smoke: invalid workspace request returned $status, want 404" >&2
  exit 1
fi

SESSION_WORKSPACE="$(node -e 'const fs=require("fs");const value=JSON.parse(fs.readFileSync(process.argv[1],"utf8"));process.stdout.write(value.data.workspace.id);' "$(native_path "$TMP_ROOT/session.json")")"
status="$(curl -sS -o "$TMP_ROOT/create.json" -w '%{http_code}' \
  -X POST "$BASE_URL/workspaces/$SESSION_WORKSPACE/todos" \
  -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" -H "Idempotency-Key: $IDEM" \
  --data-binary '{"title":"release smoke"}')"
if [ "$status" != "201" ]; then
  echo "server smoke: create Todo returned $status, want 201" >&2
  exit 1
fi

status="$(curl -sS -o "$TMP_ROOT/unauthorized.json" -w '%{http_code}' "$BASE_URL/session")"
if [ "$status" != "401" ]; then
  echo "server smoke: unauthenticated request returned $status, want 401" >&2
  exit 1
fi

status="$(curl -sS -o "$TMP_ROOT/malformed.json" -w '%{http_code}' \
  -X POST "$BASE_URL/workspaces/$SESSION_WORKSPACE/todos" \
  -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" -H "Idempotency-Key: malformed-smoke-key" \
  --data-binary '{"title":')"
if [ "$status" != "400" ] && [ "$status" != "422" ]; then
  echo "server smoke: malformed request returned $status" >&2
  exit 1
fi

kill -TERM "$SERVER_PID" 2>/dev/null || true
wait "$SERVER_PID" 2>/dev/null || true
SERVER_PID=""

if ! grep -Fq "standalone server listening" "$TMP_ROOT/server.log"; then
  echo "server smoke: expected structured server log was missing" >&2
  cat "$TMP_ROOT/server.log" >&2
  exit 1
fi

BACKUP_FILE="$TMP_ROOT/release.flanker-backup"
NATIVE_BACKUP_FILE="$(native_path "$BACKUP_FILE")"
"$BACKUP_BIN" create --data-dir "$NATIVE_DATA_DIR" --output "$NATIVE_BACKUP_FILE" >"$TMP_ROOT/backup-create.out" 2>"$TMP_ROOT/backup-create.err"
"$BACKUP_BIN" verify "$NATIVE_BACKUP_FILE" >"$TMP_ROOT/backup-verify.out" 2>"$TMP_ROOT/backup-verify.err"
"$BACKUP_BIN" restore --data-dir "$NATIVE_DATA_DIR" "$NATIVE_BACKUP_FILE" >"$TMP_ROOT/backup-restore.out" 2>"$TMP_ROOT/backup-restore.err"
if ! grep -Fq "integrity=ok" "$TMP_ROOT/backup-restore.out" || ! grep -Fq "restored " "$TMP_ROOT/backup-restore.out"; then
  echo "server smoke: backup restore did not report a verified restored database" >&2
  cat "$TMP_ROOT/backup-restore.out" >&2
  cat "$TMP_ROOT/backup-restore.err" >&2
  exit 1
fi
"$BACKUP_BIN" verify "$NATIVE_BACKUP_FILE" >"$TMP_ROOT/backup-reverify.out" 2>"$TMP_ROOT/backup-reverify.err"
echo "backup CLI smoke: ok"

case "$(uname -s)" in
  MINGW*|MSYS*|CYGWIN*)
    ;;
  *)
    node -e '
      const fs=require("fs");
      const checks=[["data dir",process.argv[1],0o700],["database",process.argv[2],0o600],["backup",process.argv[3],0o600]];
      for (const [label,path,mode] of checks) {
        const actual=fs.statSync(path).mode & 0o777;
        if (actual !== mode) { console.error(`${label} mode ${actual.toString(8)} != ${mode.toString(8)}`); process.exit(1); }
      }
    ' "$NATIVE_DATA_DIR" "$(native_path "$DATA_DIR/flanker.db")" "$NATIVE_BACKUP_FILE"
    ;;
esac

find "$TMP_ROOT" -type f -print | while IFS= read -r file; do
  for secret in "$TOKEN" "$IDEM"; do
    if grep -aFq "$secret" "$file"; then
      echo "server smoke: raw token or idempotency key leaked into $file" >&2
      exit 1
    else
      rc=$?
      if [ "$rc" -ne 1 ]; then
        echo "server smoke: secret scan failed closed for $file (grep exit $rc)" >&2
        exit 1
      fi
    fi
  done
done

echo "server smoke: ok"
