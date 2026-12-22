#!/bin/sh
set -eu

ROOT="${1:-$(cd "$(dirname "$0")/.." && pwd)}"
cd "$ROOT"

status="$(git status --porcelain --untracked-files=all)"
if [ -n "$status" ]; then
  echo "release operations require a clean git worktree (tracked, untracked, and unignored files must be committed or removed)" >&2
  printf '%s\n' "$status" >&2
  exit 1
fi
