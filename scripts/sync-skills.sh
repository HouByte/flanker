#!/usr/bin/env bash
# Maintain one canonical skill directory and two agent-facing symlinks.
#   ./scripts/sync-skills.sh          validate/repair symlinks only
#   ./scripts/sync-skills.sh --fetch  fetch whitelisted upstream skills, then validate links
#   ./scripts/sync-skills.sh --list   list installed skills
#
# Canonical content lives in .skills/. The agent directories are symlinks:
#   .claude/skills -> ../.skills
#   .agents/skills -> ../.skills
# Project-owned skills in PROJECT_SKILLS are never fetched or overwritten.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

UPSTREAM_EMIL="https://github.com/emilkowalski/skills"
UPSTREAM_PONY="https://github.com/DietrichGebert/ponytail"
UPSTREAM_CTX7="https://github.com/upstash/context7"
CANON=".skills"

# Project-owned skills are protected from upstream replacement.
PROJECT_SKILLS=("flanker-design")
# Keep only the design-language and motion skills that complement the project skill.
EMIL_SKILLS=("apple-design" "animate" "review-animations")
# Keep the two review checklists.
PONY_SKILLS=("ponytail-review" "ponytail-audit")
# Keep both the zero-config CLI lookup and the MCP lookup path.
CTX7_SKILLS=("find-docs" "context7-mcp")

is_project_skill() {
  local candidate="$1" project
  for project in "${PROJECT_SKILLS[@]}"; do
    if [ "$candidate" = "$project" ]; then return 0; fi
  done
  return 1
}

sha_of() {
  local repo="$1" branch="${2:-main}" out=""
  local i
  for i in 1 2 3; do
    out="$(git ls-remote "$repo" "$branch" 2>/dev/null | cut -f1 | head -1 || true)"
    if [ -n "$out" ]; then break; fi
    sleep 1
  done
  printf '%s\n' "$out"
}

fetch_tarball() {
  local repo="$1" dest="$2" branch="${3:-main}" tgz
  tgz="$(mktemp "${TMPDIR:-/tmp}/flanker-skills.XXXXXX")"
  if ! curl -fsSL --max-time 90 --retry 5 --retry-all-errors --retry-delay 2 \
       "$repo/archive/refs/heads/$branch.tar.gz" -o "$tgz"; then
    rm -f "$tgz"
    return 1
  fi
  mkdir -p "$dest"
  if ! tar -xzf "$tgz" -C "$dest" --strip-components=1; then
    rm -f "$tgz"
    return 1
  fi
  rm -f "$tgz"
}

fetch_emil() {
  local stage="$1" raw="$2" k
  echo "Fetching $UPSTREAM_EMIL (${#EMIL_SKILLS[@]} skills)" >&2
  fetch_tarball "$UPSTREAM_EMIL" "$raw" main || return 1
  mkdir -p "$stage"
  for k in "${EMIL_SKILLS[@]}"; do
    if is_project_skill "$k"; then echo "Protected project skill: $k" >&2; continue; fi
    if [ -d "$raw/skills/$k" ]; then
      mkdir -p "$stage/$k"
      cp -R "$raw/skills/$k/." "$stage/$k/"
    else
      echo "Upstream is missing skill: $k" >&2
    fi
  done
  if [ -f "$raw/LICENSE" ]; then cp "$raw/LICENSE" "$stage/LICENSE.emil"; fi
}

fetch_pony() {
  local stage="$1" raw="$2" k
  echo "Fetching $UPSTREAM_PONY (${#PONY_SKILLS[@]} skills)" >&2
  fetch_tarball "$UPSTREAM_PONY" "$raw" main || return 1
  mkdir -p "$stage"
  for k in "${PONY_SKILLS[@]}"; do
    if is_project_skill "$k"; then echo "Protected project skill: $k" >&2; continue; fi
    if [ -f "$raw/skills/$k/SKILL.md" ]; then
      mkdir -p "$stage/$k"
      cp "$raw/skills/$k/SKILL.md" "$stage/$k/SKILL.md"
    else
      echo "Upstream is missing skill: $k" >&2
    fi
  done
  if [ -f "$raw/LICENSE" ]; then cp "$raw/LICENSE" "$stage/LICENSE.ponytail"; fi
}

fetch_ctx7() {
  local stage="$1" raw="$2" k
  echo "Fetching $UPSTREAM_CTX7 (${#CTX7_SKILLS[@]} skills)" >&2
  fetch_tarball "$UPSTREAM_CTX7" "$raw" master || return 1
  mkdir -p "$stage"
  for k in "${CTX7_SKILLS[@]}"; do
    if is_project_skill "$k"; then echo "Protected project skill: $k" >&2; continue; fi
    if [ -d "$raw/skills/$k" ]; then
      mkdir -p "$stage/$k"
      cp -R "$raw/skills/$k/." "$stage/$k/"
    else
      echo "Upstream is missing skill: $k" >&2
    fi
  done
  if [ -f "$raw/LICENSE" ]; then cp "$raw/LICENSE" "$stage/LICENSE.context7"; fi
}

install_stage() {
  local stage="$1" entry name
  [ -d "$stage" ] || return 0
  for entry in "$stage"/*; do
    [ -e "$entry" ] || [ -L "$entry" ] || continue
    name="$(basename "$entry")"
    if [ -d "$entry" ] && [ ! -L "$entry" ]; then
      if is_project_skill "$name"; then
        echo "Protected project skill: $name" >&2
        continue
      fi
      rm -rf -- "$CANON/$name"
      cp -R -- "$entry" "$CANON/$name"
    else
      cp -R -- "$entry" "$CANON/$name"
    fi
  done
}

fetch_all() {
  local tmp_root stage
  mkdir -p "$CANON"
  tmp_root="$(mktemp -d "${TMPDIR:-/tmp}/flanker-skills.XXXXXX")"
  trap 'rm -rf "$tmp_root"' EXIT

  if stage="$tmp_root/emil" && fetch_emil "$stage" "$tmp_root/emil.raw"; then
    install_stage "$stage"
  else
    echo "Skipping EMIL update; keeping current files" >&2
  fi

  if stage="$tmp_root/pony" && fetch_pony "$stage" "$tmp_root/pony.raw"; then
    install_stage "$stage"
  else
    echo "Skipping ponytail update; keeping current files" >&2
  fi

  if stage="$tmp_root/ctx7" && fetch_ctx7 "$stage" "$tmp_root/ctx7.raw"; then
    install_stage "$stage"
  else
    echo "Skipping Context7 update; keeping current files" >&2
  fi

  # Remove only directories outside the current whitelist. Project skills stay protected.
  local -a all_known=("${PROJECT_SKILLS[@]}" "${EMIL_SKILLS[@]}" "${PONY_SKILLS[@]}" "${CTX7_SKILLS[@]}")
  local entry name keep known
  for entry in "$CANON"/*/; do
    [ -d "$entry" ] || continue
    name="$(basename "$entry")"
    if is_project_skill "$name"; then continue; fi
    keep=0
    for known in "${all_known[@]}"; do
      [ "$name" = "$known" ] && { keep=1; break; }
    done
    if [ "$keep" = "0" ]; then rm -rf "$entry"; fi
  done

  local sha_emil sha_pony sha_ctx7
  sha_emil="$(sha_of "$UPSTREAM_EMIL")"
  sha_pony="$(sha_of "$UPSTREAM_PONY")"
  sha_ctx7="$(sha_of "$UPSTREAM_CTX7" master)"
  if [ -n "$sha_emil" ]; then printf '%s\n' "$sha_emil" > "$CANON/.upstream-commit"; fi
  if [ -n "$sha_pony" ]; then printf '%s\n' "$sha_pony" > "$CANON/.upstream-commit-ponytail"; fi
  if [ -n "$sha_ctx7" ]; then printf '%s\n' "$sha_ctx7" > "$CANON/.upstream-commit-context7"; fi
  echo "Upstream commits: emil=$(cat "$CANON/.upstream-commit" 2>/dev/null || echo unknown) ponytail=$(cat "$CANON/.upstream-commit-ponytail" 2>/dev/null || echo unknown) context7=$(cat "$CANON/.upstream-commit-context7" 2>/dev/null || echo unknown)"
}

ensure_link() {
  local link="$1" want="$2" parent
  parent="$(dirname "$link")"
  mkdir -p "$parent"
  if [ -L "$link" ]; then
    if [ "$(readlink "$link")" = "$want" ]; then
      echo "OK $link -> $want"
      return 0
    fi
    ln -sfn "$want" "$link"
    echo "REPAIRED $link -> $want"
    return 0
  fi
  if [ -e "$link" ]; then
    echo "ERROR $link exists but is not a symlink; refusing to replace it" >&2
    return 1
  fi
  ln -s "$want" "$link"
  echo "CREATED $link -> $want"
}

sync() {
  ensure_link ".claude/skills" "../$CANON"
  ensure_link ".agents/skills" "../$CANON"
}

list_skills() {
  find "$CANON" -mindepth 1 -maxdepth 1 -type d -print | sed 's#^.*/##' | sort
}

main() {
  case "${1:-}" in
    --fetch) fetch_all; sync ;;
    --list)  list_skills ;;
    -h|--help)
      sed -n '1,9p' "$0"
      ;;
    "")
      sync
      ;;
    *)
      echo "Unknown option: $1" >&2
      echo "Usage: $0 [--fetch|--list|--help]" >&2
      exit 2
      ;;
  esac
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
  main "$@"
fi
