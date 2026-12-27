#!/bin/sh
set -eu

ROOT="$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
cd "$ROOT"

INSTALLER_PACKAGE="github.com/HouByte/installer/cmd/installer@v0.0.7"
INSTALLER_MODULE="github.com/HouByte/installer"
INSTALLER_VERSION="v0.0.7"

if [ "$#" -ne 3 ]; then
  echo "usage: scripts/build-updater-helper.sh <goos> <goarch|universal> <output>" >&2
  exit 2
fi

target_os="$1"
target_arch="$2"
output="$3"
WORK="$(mktemp -d "${TMPDIR:-/tmp}/flanker-updater-helper.XXXXXX")"
cleanup() {
  chmod -R u+w "$WORK" 2>/dev/null || true
  rm -rf "$WORK"
}
trap cleanup EXIT HUP INT TERM

build_one() {
  goos="$1"
  goarch="$2"
  destination="$3"
  gopath="$WORK/gopath-${goos}-${goarch}"
  mkdir -p "$gopath"
  GOPATH="$gopath" CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" \
    go install "$INSTALLER_PACKAGE"
  candidate="$gopath/bin/installer"
  cross_candidate="$gopath/bin/${goos}_${goarch}/installer"
  if [ "$goos" = "windows" ]; then
    candidate="$candidate.exe"
    cross_candidate="$cross_candidate.exe"
  fi
  if [ ! -s "$candidate" ] && [ -s "$cross_candidate" ]; then
    candidate="$cross_candidate"
  fi
  if [ ! -s "$candidate" ]; then
    echo "installer helper was not produced for ${goos}/${goarch}" >&2
    exit 1
  fi
  go version -m "$candidate" | awk -v module="$INSTALLER_MODULE" -v version="$INSTALLER_VERSION" -v package="${INSTALLER_MODULE}/cmd/installer" '
    $1 == "path" && $2 == package { path = 1 }
    $1 == "mod" && $2 == module && $3 == version { exact = 1 }
    END { exit !(path && exact) }
  '
  cp "$candidate" "$destination"
  chmod 700 "$destination"
}

mkdir -p "$(dirname -- "$output")"
if [ "$target_os" = "darwin" ] && [ "$target_arch" = "universal" ]; then
  command -v lipo >/dev/null 2>&1 || {
    echo "lipo is required for a universal macOS updater helper" >&2
    exit 1
  }
  arm64="$WORK/installer-arm64"
  amd64="$WORK/installer-amd64"
  build_one darwin arm64 "$arm64"
  build_one darwin amd64 "$amd64"
  lipo -create -output "$output" "$arm64" "$amd64"
  chmod 700 "$output"
else
  if [ "$target_arch" = "universal" ]; then
    echo "universal is only supported for darwin" >&2
    exit 2
  fi
  build_one "$target_os" "$target_arch" "$output"
fi
