#!/bin/sh
set -eu
LC_ALL=C
TZ=UTC
export LC_ALL TZ

native_path() {
  if command -v cygpath >/dev/null 2>&1; then
    cygpath -w "$1"
  else
    printf '%s\n' "$1"
  fi
}

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

# Local packaging uses the released identity by default. Set FLANKER_EDITION=beta
# to build a separate test edition that keeps its own name, bundle identifier
# and data directory, so it never collides with the installed application.
EDITION="${FLANKER_EDITION:-release}"
APP_DISPLAY_NAME="Flanker"
APP_BUNDLE_ID="io.github.houbyte.flanker"
APP_BUNDLE_NAME="flanker"
APP_EXE_NAME="flanker"
APP_LDFLAGS=""
case "$EDITION" in
release)
	;;
beta)
	APP_DISPLAY_NAME="Flanker(Beta)"
	APP_BUNDLE_ID="io.github.houbyte.flanker.beta"
	APP_BUNDLE_NAME="Flanker(Beta)"
	APP_EXE_NAME="Flanker(Beta)"
	APP_LDFLAGS="-X github.com/HouByte/flanker/internal/desktop.appEdition=beta"
	;;
*)
	echo "unsupported edition: $EDITION" >&2
	exit 2
	;;
esac
./scripts/require-clean-release.sh "$ROOT"

TARGET="${1:-}"
if [ -z "$TARGET" ]; then
  echo "usage: scripts/package-release.sh <server|macos|windows|all>" >&2
  exit 2
fi

VERSION="$(node -e 'const fs=require("fs");process.stdout.write(JSON.parse(fs.readFileSync("wails.json","utf8")).info.productVersion);')"
VERSION_LDFLAG="-X github.com/HouByte/flanker/internal/buildinfo.Version=$VERSION"
COMMIT="$(git rev-parse --short=12 HEAD 2>/dev/null || printf 'unknown')"
COMMIT_FULL="$(git rev-parse HEAD 2>/dev/null || printf 'unknown')"
COMMIT_DATE="$(git show -s --format=%cI HEAD 2>/dev/null || printf 'unknown')"
GO_VERSION="$(go version | awk '{print $3}')"
NODE_VERSION="$(node --version)"
DIST="$ROOT/dist"

clear_dist() {
  if [ -d "$DIST" ]; then
    rm -rf "$DIST"
  fi
}

prepare_wails() {
  if command -v wails >/dev/null 2>&1; then
    return 0
  fi
  GOPATH_BIN="$(go env GOPATH)/bin"
  if [ -x "$GOPATH_BIN/wails" ]; then
    PATH="$GOPATH_BIN:$PATH"
    export PATH
    return 0
  fi
  echo "wails CLI is required; install with: go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.4" >&2
  return 1
}

sha256_of() {
  node - "$(native_path "$1")" <<'NODE'
const crypto = require("crypto");
const fs = require("fs");
const hash = crypto.createHash("sha256");
hash.update(fs.readFileSync(process.argv[2]));
process.stdout.write(hash.digest("hex"));
NODE
}

write_metadata() {
  metadata_dir="$1"
  component="$2"
  target_os="$3"
  target_arch="$4"
  artifact_name="$5"
  artifact_path="$6"
  archive_name="${7:-}"
  archive_path="${8:-}"
  artifact_sha="$(sha256_of "$artifact_path")"
  archive_sha=""
  if [ -n "$archive_path" ]; then
    archive_sha="$(sha256_of "$archive_path")"
  fi
  node - "$(native_path "$metadata_dir")" "$component" "$target_os" "$target_arch" \
    "$artifact_name" "$artifact_sha" "$archive_name" "$archive_sha" \
    "$VERSION" "$COMMIT" "$COMMIT_FULL" "$COMMIT_DATE" "$GO_VERSION" "$NODE_VERSION" <<'NODE'
const fs = require("fs");
const path = require("path");
const [
  dir, component, os, arch, artifactName, artifactSha,
  archiveName, archiveSha, version, commit, commitFull, commitDate,
  goVersion, nodeVersion,
] = process.argv.slice(2);
const metadata = {
  version,
  component,
  os,
  arch,
  artifact: artifactName,
  artifact_sha256: artifactSha,
  commit,
  commit_full: commitFull,
  commit_date: commitDate,
  go_version: goVersion,
  node_version: nodeVersion,
};
if (archiveName) {
  metadata.archive = archiveName;
  metadata.archive_sha256 = archiveSha;
}
fs.writeFileSync(path.join(dir, "RELEASE.json"), JSON.stringify(metadata, null, 2) + "\n", { mode: 0o600 });
const sums = [`${artifactSha}  ${artifactName}`];
if (archiveName) {
  sums.push(`${archiveSha}  ${archiveName}`);
}
fs.writeFileSync(path.join(dir, "SHA256SUMS"), sums.join("\n") + "\n", { mode: 0o600 });
NODE
}

package_server() {
  server_root="$DIST/flanker-server-$VERSION"
  if [ -d "$server_root" ]; then
    rm -rf "$server_root"
  fi
  mkdir -p "$server_root"
  chmod 700 "$server_root"

  targets="${FLANKER_SERVER_TARGETS:-darwin/arm64 darwin/amd64 windows/amd64 linux/amd64}"
  for target in $targets; do
    target_os="${target%/*}"
    target_arch="${target#*/}"
    dir_name="$target_os-$target_arch"
    target_dir="$server_root/$dir_name"
    mkdir -p "$target_dir"
    chmod 700 "$target_dir"
    output="$target_dir/flanker-server"
    if [ "$target_os" = "windows" ]; then
      output="$output.exe"
    fi
    echo "building standalone server $target"
    CGO_ENABLED=0 GOOS="$target_os" GOARCH="$target_arch" \
      go build -trimpath -buildvcs=true -ldflags "-s -w -buildid= $VERSION_LDFLAG" -o "$(native_path "$output")" ./cmd/flanker-server
    if [ ! -s "$output" ]; then
      echo "standalone server artifact is missing or empty: $output" >&2
      exit 1
    fi
    if [ "$target_os" = "linux" ]; then
      updater_dir="$target_dir/resources/updater"
      mkdir -p "$updater_dir"
      cp release/product.yaml "$updater_dir/product.yaml"
    fi
    if ! go version -m "$(native_path "$output")" | grep -q 'path[[:space:]]*github.com/HouByte/flanker/cmd/flanker-server'; then
      echo "standalone server artifact is missing expected module metadata: $output" >&2
      exit 1
    fi
    if [ "$target_os" != "windows" ]; then
      chmod 755 "$output"
    fi
    write_metadata "$target_dir" "flanker-server" "$target_os" "$target_arch" "$(basename "$output")" "$output"
  done

  host_os="$(go env GOOS)"
  host_arch="$(go env GOARCH)"
  host_bin="$server_root/$host_os-$host_arch/flanker-server"
  if [ "$host_os" = "windows" ]; then
    host_bin="$host_bin.exe"
  fi
  if [ -x "$host_bin" ]; then
    ./scripts/smoke-server.sh "$host_bin"
  else
    echo "standalone server host artifact not built ($host_os/$host_arch); skipped host smoke" >&2
  fi
  echo "packaged standalone server: $server_root"
}

package_macos() {
  if [ "$(uname -s)" != "Darwin" ]; then
    echo "macOS Wails packages must be built on macOS; use the macOS CI desktop job" >&2
    exit 1
  fi
  prepare_wails
  target_arch="${FLANKER_TARGET_ARCH:-$(go env GOARCH)}"
  platform="darwin/$target_arch"
  echo "building Wails macOS app ($platform)"
  wails build -clean -trimpath -ldflags "-s -w -buildid= $VERSION_LDFLAG $APP_LDFLAGS" -platform "$platform" -o flanker
  app_bundle="$ROOT/build/bin/flanker.app"
  binary="$app_bundle/Contents/MacOS/flanker"
  if [ ! -x "$binary" ]; then
    echo "macOS app binary is missing: $binary" >&2
    exit 1
  fi
  if [ "$EDITION" = "beta" ]; then
    test_bundle="$ROOT/build/bin/$APP_BUNDLE_NAME.app"
    rm -rf "$test_bundle"
    mv "$app_bundle" "$test_bundle"
    app_bundle="$test_bundle"
    if command -v plutil >/dev/null 2>&1; then
      plutil -replace CFBundleName -string "$APP_DISPLAY_NAME" "$app_bundle/Contents/Info.plist"
      plutil -replace CFBundleDisplayName -string "$APP_DISPLAY_NAME" "$app_bundle/Contents/Info.plist"
      plutil -replace CFBundleIdentifier -string "$APP_BUNDLE_ID" "$app_bundle/Contents/Info.plist"
    fi
  fi
  updater_dir="$app_bundle/Contents/Resources/updater"
  mkdir -p "$updater_dir"
  cp release/product.yaml "$updater_dir/product.yaml"
  if command -v codesign >/dev/null 2>&1; then
    codesign --force --deep --sign - "$app_bundle"
    codesign --verify --deep --strict "$app_bundle"
  fi
  if command -v plutil >/dev/null 2>&1; then
    plutil -lint "$app_bundle/Contents/Info.plist" >/dev/null
  fi
  git diff --exit-code -- frontend/wailsjs

  target_dir="$DIST/flanker-$VERSION-macos-$target_arch"
  if [ -d "$target_dir" ]; then
    rm -rf "$target_dir"
  fi
  mkdir -p "$target_dir"
  chmod 700 "$target_dir"
  cp -R "$app_bundle" "$target_dir/$APP_BUNDLE_NAME.app"
  binary="$target_dir/$APP_BUNDLE_NAME.app/Contents/MacOS/flanker"
  archive="$DIST/flanker-$VERSION-macos-$target_arch.zip"
  archive_name=""
  archive_path=""
  if command -v ditto >/dev/null 2>&1; then
    if [ -f "$archive" ]; then
      rm -f "$archive"
    fi
    ditto -c -k --sequesterRsrc --keepParent "$target_dir/$APP_BUNDLE_NAME.app" "$archive"
    archive_name="$(basename "$archive")"
    archive_path="$archive"
    cp "$archive" "$target_dir/$archive_name"
    chmod 600 "$target_dir/$archive_name"
  fi
  write_metadata "$target_dir" "flanker-desktop" "macos" "$target_arch" "$APP_BUNDLE_NAME.app/Contents/MacOS/flanker" "$binary" "$archive_name" "$archive_path"
  echo "packaged macOS desktop app: $target_dir"
}

package_windows() {
  host_uname="$(uname -s 2>/dev/null || printf unknown)"
  case "$host_uname" in
    MINGW*|MSYS*|CYGWIN*)
      ;;
    *)
      if [ "${FLANKER_WAILS_CROSS:-0}" != "1" ]; then
        echo "Windows Wails packages must be built on Windows; the native Windows CI desktop job builds this artifact" >&2
        exit 1
      fi
      ;;
  esac
  prepare_wails
  target_arch="${FLANKER_TARGET_ARCH:-amd64}"
  platform="windows/$target_arch"
  echo "building Wails Windows app ($platform)"
  wails build -clean -trimpath -ldflags "-s -w -buildid= $VERSION_LDFLAG $APP_LDFLAGS" -platform "$platform" -webview2 embed -o flanker.exe
  source_exe=""
  for candidate in "$ROOT/build/bin/flanker.exe" "$ROOT/build/bin/flanker-$target_arch.exe" "$ROOT/build/bin/flanker-windows-$target_arch.exe"; do
    if [ -s "$candidate" ]; then
      source_exe="$candidate"
      break
    fi
  done
  if [ -z "$source_exe" ]; then
    source_exe="$(find "$ROOT/build/bin" -maxdepth 1 -type f -name '*.exe' | head -1 || true)"
  fi
  if [ -z "$source_exe" ] || [ ! -s "$source_exe" ]; then
    echo "Windows app executable was not produced under build/bin" >&2
    exit 1
  fi
  git diff --exit-code -- frontend/wailsjs

  target_dir="$DIST/flanker-$VERSION-windows-$target_arch"
  if [ -d "$target_dir" ]; then
    rm -rf "$target_dir"
  fi
  mkdir -p "$target_dir"
  chmod 700 "$target_dir"
  cp "$source_exe" "$target_dir/$APP_EXE_NAME.exe"
  updater_dir="$target_dir/resources/updater"
  mkdir -p "$updater_dir"
  cp release/product.yaml "$updater_dir/product.yaml"
  write_metadata "$target_dir" "flanker-desktop" "windows" "$target_arch" "$APP_EXE_NAME.exe" "$target_dir/$APP_EXE_NAME.exe"
  echo "packaged Windows desktop app: $target_dir"
}

case "$TARGET" in
  server)
    clear_dist
    package_server
    ;;
  macos)
    if [ "$(uname -s)" != "Darwin" ]; then
      echo "macOS Wails packages must be built on macOS; use the macOS CI desktop job" >&2
      exit 1
    fi
    clear_dist
    package_macos
    ;;
  windows)
    case "$(uname -s)" in
      MINGW*|MSYS*|CYGWIN*) ;;
      *)
        if [ "${FLANKER_WAILS_CROSS:-0}" != "1" ]; then
          echo "Windows Wails packages must be built on Windows; the native Windows CI desktop job builds this artifact" >&2
          exit 1
        fi
        ;;
    esac
    clear_dist
    package_windows
    ;;
  all)
    clear_dist
    package_server
    case "$(uname -s)" in
      Darwin)
        package_macos
        ;;
      MINGW*|MSYS*|CYGWIN*)
        package_windows
        ;;
      *)
        echo "server packages built; desktop release packaging is only configured for macOS and Windows"
        ;;
    esac
    ;;
  *)
    echo "unsupported package target: $TARGET" >&2
    exit 2
    ;;
esac

node scripts/verify-release-artifacts.mjs --write dist
