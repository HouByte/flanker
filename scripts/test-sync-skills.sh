#!/usr/bin/env bash
# Verify staged upstream skills replace whole directories without touching project skills.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
# shellcheck source=scripts/sync-skills.sh
source "$ROOT/scripts/sync-skills.sh"

TMP_ROOT="$(mktemp -d "${TMPDIR:-/tmp}/flanker-skill-sync-test.XXXXXX")"
trap 'rm -rf "$TMP_ROOT"' EXIT
CANON="$TMP_ROOT/canon"
STAGE="$TMP_ROOT/stage"

mkdir -p "$CANON/animate" "$CANON/flanker-design" "$STAGE/animate" "$STAGE/apple-design" "$STAGE/flanker-design"
printf 'stale\n' > "$CANON/animate/removed.md"
printf 'old\n' > "$CANON/animate/SKILL.md"
printf 'project\n' > "$CANON/flanker-design/SKILL.md"
printf 'fresh\n' > "$STAGE/animate/SKILL.md"
printf 'upstream\n' > "$STAGE/animate/RECIPES.md"
printf 'project override\n' > "$STAGE/flanker-design/SKILL.md"
printf 'apple\n' > "$STAGE/apple-design/SKILL.md"
printf 'license\n' > "$STAGE/LICENSE.emil"

install_stage "$STAGE"

[ ! -e "$CANON/animate/removed.md" ]
[ "$(cat "$CANON/animate/SKILL.md")" = "fresh" ]
[ "$(cat "$CANON/animate/RECIPES.md")" = "upstream" ]
[ "$(cat "$CANON/flanker-design/SKILL.md")" = "project" ]
[ "$(cat "$CANON/apple-design/SKILL.md")" = "apple" ]
[ "$(cat "$CANON/LICENSE.emil")" = "license" ]

echo "skill sync script test: ok"
