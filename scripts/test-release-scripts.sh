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
printf 'X-API-Key: %s\n' "$filler" > "$SECRET_REPO/server.stdout"
if "$SECRET_REPO/scripts/check-secrets.sh" > "$TMP_ROOT/secret.out" 2>&1; then
  echo "secret scan missed an untracked server.stdout API key" >&2
  exit 1
fi
grep -Fq "server.stdout" "$TMP_ROOT/secret.out"
rm "$SECRET_REPO/server.stdout"

suffix="$(printf 'x%.0s' 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20 21 22 23 24)"
printf 'flanker-%s\n' "$suffix" > "$SECRET_REPO/generated.txt"
if "$SECRET_REPO/scripts/check-secrets.sh" > "$TMP_ROOT/secret.out" 2>&1; then
  echo "secret scan missed an untracked raw Flanker API key" >&2
  exit 1
fi
grep -Fq "generated.txt" "$TMP_ROOT/secret.out"
rm "$SECRET_REPO/generated.txt"

printf 'X-API-Key: %s\n' "$filler" > "$SECRET_REPO/docs/drafts/leak.md"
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

# macOS DMG packaging must give hdiutil an explicitly sized compressed image.
DMG_REPO="$TMP_ROOT/dmg-repo"
DMG_BIN="$TMP_ROOT/dmg-bin"
DMG_CACHE="$TMP_ROOT/dmg-cache"
MINDCTX_CACHE="$DMG_CACHE/flanker/mindctx-v0.2.2"
mkdir -p "$DMG_REPO/scripts" "$DMG_REPO/release" "$DMG_BIN" "$MINDCTX_CACHE"
cp "$ROOT/scripts/package-macos-dmg.sh" "$DMG_REPO/scripts/package-macos-dmg.sh"
chmod +x "$DMG_REPO/scripts/package-macos-dmg.sh"
printf 'product: {}\n' > "$DMG_REPO/release/product.yaml"
printf 'arm64' > "$MINDCTX_CACHE/mindctx-aarch64-apple-darwin"
printf 'x86_64' > "$MINDCTX_CACHE/mindctx-x86_64-apple-darwin"

cat > "$DMG_BIN/go" <<'SCRIPT'
#!/bin/sh
mkdir -p build/bin/flanker.app
printf 'app' > build/bin/flanker.app/flanker
SCRIPT
cat > "$DMG_BIN/codesign" <<'SCRIPT'
#!/bin/sh
exit 0
SCRIPT
cat > "$DMG_BIN/hdiutil" <<'SCRIPT'
#!/bin/sh
printf '%s\n' "$@" > "$HIDIUTIL_ARGS"
out=""
for arg in "$@"; do out="$arg"; done
printf 'dmg' > "$out"
SCRIPT
cat > "$DMG_BIN/lipo" <<'SCRIPT'
#!/bin/sh
out=""
previous=""
for arg in "$@"; do
  if [ "$previous" = "-output" ]; then out="$arg"; fi
  previous="$arg"
done
printf 'universal' > "$out"
SCRIPT
cat > "$DMG_BIN/shasum" <<'SCRIPT'
#!/bin/sh
file=""
for arg in "$@"; do file="$arg"; done
case "$file" in
  *mindctx-aarch64-apple-darwin*)
    hash="3d903f36a44be1b5e56fe0cf26e54ea5cc1294f3c83fbfb139ddbc6986146423"
    ;;
  *mindctx-x86_64-apple-darwin*)
    hash="884064ceb2d1bee10db575b266dc80dd3f3efc0155af04c2e79d83f32de5b5b3"
    ;;
  *)
    echo "unexpected shasum input: $file" >&2
    exit 1
    ;;
esac
printf '%s  %s\n' "$hash" "$file"
SCRIPT
chmod +x "$DMG_BIN/go" "$DMG_BIN/codesign" "$DMG_BIN/hdiutil" "$DMG_BIN/lipo" "$DMG_BIN/shasum"

PATH="$DMG_BIN:$PATH" \
  XDG_CACHE_HOME="$DMG_CACHE" \
  HIDIUTIL_ARGS="$TMP_ROOT/hdiutil.args" \
  FLANKER_VERSION=1.2.3 \
  APPLE_CERTIFICATE= \
  APPLE_SIGNING_IDENTITY= \
  FLANKER_CLEAN_BUILD= \
  "$DMG_REPO/scripts/package-macos-dmg.sh"

grep -Fxq -e "-size" "$TMP_ROOT/hdiutil.args"
grep -Fxq -e "UDZO" "$TMP_ROOT/hdiutil.args"
grep -Fxq -e "HFS+" "$TMP_ROOT/hdiutil.args"
size="$(awk 'found { print; exit } $0 == "-size" { found = 1 }' "$TMP_ROOT/hdiutil.args")"
case "$size" in
  *m) ;;
  *)
    echo "hdiutil did not receive an explicit image size" >&2
    exit 1
    ;;
esac
size_mib="${size%m}"
case "$size_mib" in
  ''|*[!0-9]*)
    echo "hdiutil image size is not an integer MiB value: $size" >&2
    exit 1
    ;;
esac
if [ "$size_mib" -lt 128 ]; then
  echo "hdiutil image size lacks headroom: $size" >&2
  exit 1
fi

# Windows MSI relaunch must not block the installer or run during uninstall.
WXS="$ROOT/build/windows/flanker.wxs"
grep -Fq 'FileKey="FlankerExe"' "$WXS"
grep -Fq 'Return="asyncNoWait"' "$WXS"
grep -Fq 'After="InstallFinalize">NOT REMOVE</Custom>' "$WXS"

echo "release script tests: ok"
