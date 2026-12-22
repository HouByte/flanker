package logging

import (
	"io"
	"log/slog"
)

// New creates a JSON structured logger for the Flanker process.
func New(w io.Writer, level slog.Level) *slog.Logger {
	handler := slog.NewJSONHandler(w, &slog.HandlerOptions{Level: level})
	return slog.New(handler).With("service", "flanker")
}
