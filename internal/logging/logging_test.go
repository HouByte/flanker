package logging

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"testing"
)

func TestNewWritesStructuredJSON(t *testing.T) {
	var output bytes.Buffer
	logger := New(&output, slog.LevelInfo)

	logger.Debug("hidden")
	logger.Info("ready", "version", "0.1.0")

	var record map[string]any
	if err := json.Unmarshal(output.Bytes(), &record); err != nil {
		t.Fatalf("decode log output: %v; output = %q", err, output.String())
	}
	if record["msg"] != "ready" {
		t.Fatalf("msg = %v, want ready", record["msg"])
	}
	if record["service"] != "flanker" {
		t.Fatalf("service = %v, want flanker", record["service"])
	}
	if record["version"] != "0.1.0" {
		t.Fatalf("version = %v, want 0.1.0", record["version"])
	}
}
