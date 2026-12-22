package webui

import "embed"

// Assets contains the production frontend bundle used by the desktop shell.
//
//go:embed all:dist
var Assets embed.FS
