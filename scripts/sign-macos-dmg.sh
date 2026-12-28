#!/bin/sh
set -eu

ARTIFACT="${FLANKER_ARTIFACT:?FLANKER_ARTIFACT is required}"
IDENTITY="${APPLE_SIGNING_IDENTITY:?APPLE_SIGNING_IDENTITY is required}"

codesign --force --timestamp --sign "$IDENTITY" "$ARTIFACT"
codesign --verify --verbose=2 "$ARTIFACT"
