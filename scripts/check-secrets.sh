#!/bin/sh
set -eu

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

TMP_DIR="$(mktemp -d "${TMPDIR:-/tmp}/flanker-secret-scan.XXXXXX")"
trap 'rm -rf "$TMP_DIR"' EXIT INT TERM
FILES="$TMP_DIR/files"
MATCHES="$TMP_DIR/matches"
GREP_ERROR="$TMP_DIR/grep.err"
GREP_BIN="${FLANKER_GREP_BIN:-grep}"

git -c core.quotepath=false ls-files --cached --others --exclude-standard > "$FILES"
fail=0

report_match() {
  printf '%s\n' "$1" >&2
  fail=1
}

scan_pattern() {
  pattern="$1"
  label="$2"
  skip_tests="${3:-0}"
  allow_test_token="${4:-0}"
  : > "$MATCHES"
  found=0
  while IFS= read -r file; do
    [ -n "$file" ] || continue
    [ -f "$file" ] || continue
    if [ "$skip_tests" = "1" ]; then
      case "$file" in
        *_test.go) continue ;;
      esac
    fi
    set +e
    output="$("$GREP_BIN" -I -nE -- "$pattern" "$file" 2>"$GREP_ERROR")"
    rc=$?
    set -e
    case "$rc" in
      0)
        while IFS= read -r line; do
          if [ "$allow_test_token" = "1" ]; then
            case "$line" in
              *-test-token) continue ;;
            esac
          fi
          printf '%s:%s\n' "$file" "$line" >> "$MATCHES"
          found=1
        done <<EOF
$output
EOF
        ;;
      1)
        ;;
      *)
        echo "secret scan: $label grep failed closed for $file (exit $rc)" >&2
        cat "$GREP_ERROR" >&2
        return 2
        ;;
    esac
  done < "$FILES"
  if [ "$found" -eq 1 ]; then
    report_match "$label pattern found:"
    cat "$MATCHES" >&2
    return 0
  fi
  return 1
}

high_confidence='AKIA[0-9A-Z]{16}|ASIA[0-9A-Z]{16}|ghp_[A-Za-z0-9]{30,}|github_pat_[A-Za-z0-9_]{30,}|sk-(proj-)?[A-Za-z0-9_-]{30,}|xox[baprs]-[A-Za-z0-9-]{20,}|-----BEGIN [A-Z ]*PRIVATE KEY-----|Authorization:[[:space:]]*Bearer[[:space:]]+[A-Za-z0-9._~+/=-]{24,}|X-API-Key:[[:space:]]*[A-Za-z0-9._~+/=-]{24,}|FLANKER_API_KEY=[A-Za-z0-9._~+/=-]{24,}'
if scan_pattern "$high_confidence" "high-confidence credential" 0 0; then
  :
else
  rc=$?
  if [ "$rc" -ne 1 ]; then
    exit "$rc"
  fi
fi

key_pattern='flanker-[A-Za-z0-9_-]{20,}'
if scan_pattern "$key_pattern" "raw Flanker API key outside test fixtures" 1 1; then
  :
else
  rc=$?
  if [ "$rc" -ne 1 ]; then
    exit "$rc"
  fi
fi

while IFS= read -r file; do
  [ -n "$file" ] || continue
  base="$(basename "$file")"
  case "$base" in
    .env|.env.*|*.pem|*.key|*.p12|*.pfx)
      if [ "$file" != ".env.example" ]; then
        report_match "secret-bearing file must not be part of the release tree: $file"
      fi
      ;;
  esac
done < "$FILES"

tracked_drafts="$(git ls-files docs/drafts || true)"
if [ -n "$tracked_drafts" ]; then
  report_match "docs/drafts must remain local and untracked:"
  printf '%s\n' "$tracked_drafts" >&2
fi
if ! git check-ignore -q docs/drafts/development-plan.md; then
  report_match "docs/drafts is no longer ignored by Git"
fi

if [ "$fail" -ne 0 ]; then
  exit 1
fi
printf 'secret scan: ok\n'
