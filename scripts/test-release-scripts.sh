#!/bin/sh
set -eu

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
TMP_ROOT="$(mktemp -d "${TMPDIR:-/tmp}/flanker-release-script-test.XXXXXX")"
trap 'rm -rf "$TMP_ROOT"' EXIT INT TERM

init_repo() {
  repo="$1"
  mkdir -p "$repo"
  git -C "$repo" init -q
  git -C "$repo" config user.email "release-test@example.invalid"
  git -C "$repo" config user.name "Release Test"
}

# Clean-worktree guard accepts committed state and rejects untracked or modified files.
CLEAN_REPO="$TMP_ROOT/clean-repo"
init_repo "$CLEAN_REPO"
printf 'clean\n' > "$CLEAN_REPO/tracked.txt"
git -C "$CLEAN_REPO" add tracked.txt
git -C "$CLEAN_REPO" commit -q -m "initial"
"$ROOT/scripts/require-clean-release.sh" "$CLEAN_REPO"

printf 'untracked\n' > "$CLEAN_REPO/untracked.txt"
if "$ROOT/scripts/require-clean-release.sh" "$CLEAN_REPO" > "$TMP_ROOT/clean.out" 2>&1; then
  echo "clean guard accepted an untracked file" >&2
  exit 1
fi
grep -Fq "clean git worktree" "$TMP_ROOT/clean.out"
rm "$CLEAN_REPO/untracked.txt"

printf 'modified\n' >> "$CLEAN_REPO/tracked.txt"
if "$ROOT/scripts/require-clean-release.sh" "$CLEAN_REPO" > "$TMP_ROOT/clean.out" 2>&1; then
  echo "clean guard accepted a modified tracked file" >&2
  exit 1
fi
git -C "$CLEAN_REPO" checkout -- tracked.txt

# Release packaging must invoke the clean-worktree guard before any build work.
PACKAGE_REPO="$TMP_ROOT/package-repo"
init_repo "$PACKAGE_REPO"
mkdir -p "$PACKAGE_REPO/scripts"
cp "$ROOT/scripts/package-release.sh" "$ROOT/scripts/require-clean-release.sh" "$PACKAGE_REPO/scripts/"
chmod +x "$PACKAGE_REPO/scripts/package-release.sh" "$PACKAGE_REPO/scripts/require-clean-release.sh"
printf 'clean
' > "$PACKAGE_REPO/tracked.txt"
git -C "$PACKAGE_REPO" add .
git -C "$PACKAGE_REPO" commit -q -m "initial"
printf 'dirty
' > "$PACKAGE_REPO/untracked-source.txt"
if "$PACKAGE_REPO/scripts/package-release.sh" server > "$TMP_ROOT/package.out" 2>&1; then
  echo "package-release.sh accepted a dirty worktree" >&2
  exit 1
fi
grep -Fq "clean git worktree" "$TMP_ROOT/package.out"

CHECK_REPO="$TMP_ROOT/check-repo"
init_repo "$CHECK_REPO"
mkdir -p "$CHECK_REPO/scripts"
cp "$ROOT/scripts/check-release.sh" "$ROOT/scripts/require-clean-release.sh" "$CHECK_REPO/scripts/"
chmod +x "$CHECK_REPO/scripts/check-release.sh" "$CHECK_REPO/scripts/require-clean-release.sh"
printf 'clean\n' > "$CHECK_REPO/tracked.txt"
git -C "$CHECK_REPO" add .
git -C "$CHECK_REPO" commit -q -m "initial"
printf 'dirty\n' > "$CHECK_REPO/untracked-source.txt"
if "$CHECK_REPO/scripts/check-release.sh" > "$TMP_ROOT/check.out" 2>&1; then
  echo "check-release.sh accepted a dirty worktree" >&2
  exit 1
fi
grep -Fq "clean git worktree" "$TMP_ROOT/check.out"

# Secret scan covers untracked files, excludes drafts, and fails closed on grep errors.
SECRET_REPO="$TMP_ROOT/secret-repo"
init_repo "$SECRET_REPO"
mkdir -p "$SECRET_REPO/scripts" "$SECRET_REPO/docs/drafts"
cp "$ROOT/scripts/check-secrets.sh" "$SECRET_REPO/scripts/check-secrets.sh"
chmod +x "$SECRET_REPO/scripts/check-secrets.sh"
printf 'docs/drafts/\n' > "$SECRET_REPO/.gitignore"
printf 'safe\n' > "$SECRET_REPO/source.txt"
git -C "$SECRET_REPO" add .gitignore source.txt scripts/check-secrets.sh
git -C "$SECRET_REPO" commit -q -m "initial"
"$SECRET_REPO/scripts/check-secrets.sh" > "$TMP_ROOT/secret.out" 2>&1

filler="$(printf 'a%.0s' 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20 21 22 23 24 25 26 27 28 29 30 31 32)"
printf 'Authorization: Bearer %s\n' "$filler" > "$SECRET_REPO/server.stdout"
if "$SECRET_REPO/scripts/check-secrets.sh" > "$TMP_ROOT/secret.out" 2>&1; then
  echo "secret scan missed an untracked server.stdout token" >&2
  exit 1
fi
grep -Fq "server.stdout" "$TMP_ROOT/secret.out"
rm "$SECRET_REPO/server.stdout"

suffix="$(printf 'x%.0s' 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20 21 22 23 24)"
printf 'flanker-%s\n' "$suffix" > "$SECRET_REPO/generated.txt"
if "$SECRET_REPO/scripts/check-secrets.sh" > "$TMP_ROOT/secret.out" 2>&1; then
  echo "secret scan missed an untracked raw Flanker token" >&2
  exit 1
fi
grep -Fq "generated.txt" "$TMP_ROOT/secret.out"
rm "$SECRET_REPO/generated.txt"

printf 'Authorization: Bearer %s\n' "$filler" > "$SECRET_REPO/docs/drafts/leak.md"
"$SECRET_REPO/scripts/check-secrets.sh" > "$TMP_ROOT/secret.out" 2>&1
rm "$SECRET_REPO/docs/drafts/leak.md"

cat > "$TMP_ROOT/failing-grep" <<'SCRIPT'
#!/bin/sh
echo "synthetic grep failure" >&2
exit 2
SCRIPT
chmod +x "$TMP_ROOT/failing-grep"
if FLANKER_GREP_BIN="$TMP_ROOT/failing-grep" \
  "$SECRET_REPO/scripts/check-secrets.sh" > "$TMP_ROOT/secret.out" 2>&1; then
  echo "secret scan did not fail closed when grep exited 2" >&2
  exit 1
fi
grep -Fq "failed closed" "$TMP_ROOT/secret.out"

echo "release script tests: ok"
