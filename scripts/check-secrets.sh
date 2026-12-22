#!/bin/sh
set -eu

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

fail=0

report_match() {
  printf '%s\n' "$1" >&2
  fail=1
}

# High-confidence credential formats are forbidden in every tracked file,
# including tests, fixtures, generated code, and documentation.
high_confidence='AKIA[0-9A-Z]{16}|ASIA[0-9A-Z]{16}|ghp_[A-Za-z0-9]{30,}|github_pat_[A-Za-z0-9_]{30,}|sk-(proj-)?[A-Za-z0-9_-]{30,}|xox[baprs]-[A-Za-z0-9-]{20,}|-----BEGIN [A-Z ]*PRIVATE KEY-----|Authorization:[[:space:]]*Bearer[[:space:]]+[A-Za-z0-9._~+/=-]{24,}|FLANKER_API_TOKEN=[A-Za-z0-9._~+/=-]{24,}'
if matches="$(git grep -I -nE "$high_confidence" 2>/dev/null)"; then
  report_match "high-confidence credential pattern found:"
  printf '%s\n' "$matches" >&2
fi

# Flanker-looking long tokens are only allowed in explicit test files and
# values marked as test tokens. Source, scripts, config, and docs must not
# contain a raw token literal.
if matches="$(git grep -I -nE 'flanker-[A-Za-z0-9_-]{20,}' -- ':!*_test.go' 2>/dev/null)"; then
  filtered="$(printf '%s\n' "$matches" | grep -v -- '-test-token' || true)"
  if [ -n "$filtered" ]; then
    report_match "raw Flanker token literal found outside test fixtures:"
    printf '%s\n' "$filtered" >&2
  fi
fi

secret_files="$(git ls-files | grep -E '(^|/)(\.env(\..+)?|.*\.(pem|key|p12|pfx))$' | grep -vE '(^|/)\.env\.example$' || true)"
if [ -n "$secret_files" ]; then
  report_match "secret-bearing files must not be tracked:"
  printf '%s\n' "$secret_files" >&2
fi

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
