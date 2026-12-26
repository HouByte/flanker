#!/bin/sh
set -eu

ARTIFACT="${INSTALLER_ARTIFACT:?INSTALLER_ARTIFACT is required}"
IDENTITY="${APPLE_SIGNING_IDENTITY:?APPLE_SIGNING_IDENTITY is required}"

codesign --force --timestamp --sign "$IDENTITY" "$ARTIFACT"
codesign --verify --verbose=2 "$ARTIFACT"
