#!/bin/sh
set -eu

ARTIFACT="${INSTALLER_ARTIFACT:?INSTALLER_ARTIFACT is required}"
: "${APPLE_ID:?APPLE_ID is required}"
: "${APPLE_PASSWORD:?APPLE_PASSWORD is required}"
: "${APPLE_TEAM_ID:?APPLE_TEAM_ID is required}"

xcrun notarytool submit "$ARTIFACT" \
  --apple-id "$APPLE_ID" \
  --password "$APPLE_PASSWORD" \
  --team-id "$APPLE_TEAM_ID" \
  --wait
xcrun stapler staple "$ARTIFACT"
xcrun stapler validate "$ARTIFACT"
