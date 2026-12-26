//go:build !windows && !darwin

package desktop

import (
	"log/slog"
)

func newDesktopTray(_ *App, _ string, _ *slog.Logger) desktopTray {
	return nil
}
