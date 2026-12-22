package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/config"
	"github.com/HouByte/flanker/internal/core"
	"github.com/HouByte/flanker/internal/gateway"
	"github.com/HouByte/flanker/internal/todo"
)

func TestCreateVerifyRestoreCommandFlow(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	coreInstance := openCore(t, dataDir)
	createTodo(t, coreInstance, "命令行备份原值")
	shutdownCore(t, coreInstance)

	backupPath := filepath.Join(t.TempDir(), "manual.flanker-backup")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"create", "--data-dir", dataDir, "--output", backupPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("create exit code = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "created "+backupPath) {
		t.Fatalf("create stdout = %s", stdout.String())
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(backupPath)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("backup permissions = %v, err=%v", info, err)
		}
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"verify", backupPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("verify exit code = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "integrity=ok") {
		t.Fatalf("verify stdout = %s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"create", "--data-dir", dataDir, "--output", backupPath}, &stdout, &stderr); code != 1 {
		t.Fatalf("duplicate create exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "already exists") {
		t.Fatalf("duplicate create stderr = %s", stderr.String())
	}

	coreInstance = openCore(t, dataDir)
	createTodo(t, coreInstance, "备份之后新增")
	shutdownCore(t, coreInstance)

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"restore", "--data-dir", dataDir, backupPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("restore exit code = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "restored "+filepath.Join(dataDir, "flanker.db")) || !strings.Contains(stdout.String(), "rollback_dir=") {
		t.Fatalf("restore stdout = %s", stdout.String())
	}
	if !strings.Contains(stderr.String(), "stop flanker and flanker-server") {
		t.Fatalf("restore offline warning = %s", stderr.String())
	}

	coreInstance = openCore(t, dataDir)
	defer shutdownCore(t, coreInstance)
	titles := listTitles(t, coreInstance)
	if len(titles) != 1 || titles[0] != "命令行备份原值" {
		t.Fatalf("restored titles = %v", titles)
	}
}

func openCore(t *testing.T, dataDir string) *core.Core {
	t.Helper()
	local, err := core.Open(context.Background(), config.Config{DataDir: dataDir}, core.Options{
		OutboxPollInterval: time.Hour,
		ReminderInterval:   time.Hour,
	})
	if err != nil {
		t.Fatalf("core.Open() error = %v", err)
	}
	return local
}

func shutdownCore(t *testing.T, local *core.Core) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := local.Shutdown(ctx); err != nil {
		t.Fatalf("core.Shutdown() error = %v", err)
	}
}

func createTodo(t *testing.T, local *core.Core, title string) todo.TodoDTO {
	t.Helper()
	input, err := json.Marshal(map[string]any{"title": title})
	if err != nil {
		t.Fatalf("marshal input: %v", err)
	}
	requestID := "req-cli-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	request, err := json.Marshal(gateway.Request{
		RequestID:      requestID,
		WorkspaceID:    local.Principal().WorkspaceID().String(),
		Capability:     todo.CapabilityTodoCreate,
		IdempotencyKey: "idem-" + requestID,
		Input:          input,
	})
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	envelope := local.InvokeJSON(context.Background(), request, requestID)
	if envelope.Error != nil {
		t.Fatalf("create Todo error = %+v", envelope.Error)
	}
	var created todo.TodoDTO
	if err := json.Unmarshal(envelope.Data, &created); err != nil {
		t.Fatalf("decode created Todo: %v", err)
	}
	return created
}

func listTitles(t *testing.T, local *core.Core) []string {
	t.Helper()
	requestID := "req-cli-list"
	request, err := json.Marshal(gateway.Request{
		RequestID:   requestID,
		WorkspaceID: local.Principal().WorkspaceID().String(),
		Capability:  todo.CapabilityTodoList,
		Input:       json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("marshal list request: %v", err)
	}
	envelope := local.InvokeJSON(context.Background(), request, requestID)
	if envelope.Error != nil {
		t.Fatalf("list Todos error = %+v", envelope.Error)
	}
	var page todo.TodoPageDTO
	if err := json.Unmarshal(envelope.Data, &page); err != nil {
		t.Fatalf("decode Todo page: %v", err)
	}
	titles := make([]string, 0, len(page.Items))
	for _, item := range page.Items {
		titles = append(titles, item.Title)
	}
	return titles
}
