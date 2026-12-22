package releasecheck

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/auth"
	"github.com/HouByte/flanker/internal/backup"
	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/config"
	"github.com/HouByte/flanker/internal/core"
	"github.com/HouByte/flanker/internal/eventstream"
	"github.com/HouByte/flanker/internal/httpapi"
	"github.com/HouByte/flanker/internal/logging"
)

func TestReleaseSecretsNeverReachLogsErrorsResponsesBackupsOrGeneratedDocs(t *testing.T) {
	const (
		rawToken   = "flanker-release-secret-7f8e9d6c5b4a3210"
		idemSecret = "idempotency-secret-0123456789abcdef"
		badToken   = "flanker-invalid-secret-abcdef0123456789"
	)
	ctx := context.Background()
	dataDir := filepath.Join(t.TempDir(), "data")
	var logBuffer bytes.Buffer
	logger := logging.New(&logBuffer, slog.LevelDebug)
	local, err := core.Open(ctx, config.Config{DataDir: dataDir}, core.Options{
		Logger:             logger,
		OutboxPollInterval: time.Hour,
		ReminderInterval:   time.Hour,
	})
	if err != nil {
		t.Fatalf("core.Open() error = %v", err)
	}

	store := auth.NewStore()
	if err := store.AddToken(rawToken, auth.Grant{Principal: local.Principal(), Scopes: capability.AllScopes()}); err != nil {
		_ = local.Shutdown(ctx)
		t.Fatalf("AddToken() error = %v", err)
	}
	api, err := httpapi.New(httpapi.Options{
		Invoker: local, Auth: store, EventLog: local.EventLog(), Logger: logger,
	})
	if err != nil {
		_ = local.Shutdown(ctx)
		t.Fatalf("httpapi.New() error = %v", err)
	}
	server := httptest.NewServer(api)
	if err := local.Start(ctx, eventstream.DiscardSink{}); err != nil {
		server.Close()
		_ = local.Shutdown(ctx)
		t.Fatalf("core.Start() error = %v", err)
	}

	var responseBodies []string
	request := func(method, path, token, idempotencyKey, body string) (int, http.Header, []byte) {
		t.Helper()
		httpRequest, reqErr := http.NewRequestWithContext(ctx, method, server.URL+path, strings.NewReader(body))
		if reqErr != nil {
			t.Fatalf("new request: %v", reqErr)
		}
		if token != "" {
			httpRequest.Header.Set("Authorization", "Bearer "+token)
		}
		if idempotencyKey != "" {
			httpRequest.Header.Set("Idempotency-Key", idempotencyKey)
		}
		if body != "" {
			httpRequest.Header.Set("Content-Type", "application/json")
		}
		response, doErr := server.Client().Do(httpRequest)
		if doErr != nil {
			t.Fatalf("%s %s: %v", method, path, doErr)
		}
		defer response.Body.Close()
		responseBody, readErr := io.ReadAll(response.Body)
		if readErr != nil {
			t.Fatalf("read response: %v", readErr)
		}
		responseBodies = append(responseBodies, string(responseBody))
		return response.StatusCode, response.Header.Clone(), responseBody
	}

	status, _, sessionBody := request(http.MethodGet, "/flanker/api/v1/session", rawToken, "", "")
	if status != http.StatusOK {
		t.Fatalf("session status = %d, body = %s", status, sessionBody)
	}
	var sessionEnvelope struct {
		Data struct {
			Workspace struct {
				ID string `json:"id"`
			} `json:"workspace"`
		} `json:"data"`
	}
	if err := json.Unmarshal(sessionBody, &sessionEnvelope); err != nil {
		t.Fatalf("decode session: %v", err)
	}
	workspaceID := sessionEnvelope.Data.Workspace.ID
	createBody := `{"title":"secret scan Todo"}`
	status, _, createdBody := request(
		http.MethodPost,
		"/flanker/api/v1/workspaces/"+workspaceID+"/todos",
		rawToken,
		idemSecret,
		createBody,
	)
	if status != http.StatusCreated {
		t.Fatalf("create status = %d, body = %s", status, createdBody)
	}

	status, _, deniedBody := request(http.MethodGet, "/flanker/api/v1/session", badToken, "", "")
	if status != http.StatusUnauthorized || strings.Contains(string(deniedBody), rawToken) || strings.Contains(string(deniedBody), badToken) {
		t.Fatalf("unauthorized response status=%d body=%s", status, deniedBody)
	}
	status, _, malformedBody := request(
		http.MethodPost,
		"/flanker/api/v1/workspaces/"+workspaceID+"/todos",
		rawToken,
		"malformed-request-key",
		`{"title":`,
	)
	if status != http.StatusBadRequest || strings.Contains(string(malformedBody), rawToken) {
		t.Fatalf("malformed response status=%d body=%s", status, malformedBody)
	}
	status, _, missingBody := request(http.MethodGet, "/flanker/api/v1/workspaces/"+workspaceID+"/todos/not-a-ulid", rawToken, "", "")
	if status != http.StatusNotFound && status != http.StatusBadRequest {
		t.Fatalf("invalid ID status = %d, body = %s", status, missingBody)
	}

	server.Close()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	if err := local.Shutdown(shutdownCtx); err != nil {
		cancel()
		t.Fatalf("core.Shutdown() error = %v", err)
	}
	cancel()

	dbPath := filepath.Join(dataDir, "flanker.db")
	backupPath := filepath.Join(t.TempDir(), "release-scan.flanker-backup")
	if _, err := backup.Create(ctx, dbPath, backupPath, backup.CreateOptions{}); err != nil {
		t.Fatalf("backup.Create() error = %v", err)
	}
	backupBytes, err := os.ReadFile(backupPath)
	if err != nil {
		t.Fatalf("read backup: %v", err)
	}

	var corpus bytes.Buffer
	corpus.WriteString(logBuffer.String())
	corpus.WriteString("\n-- responses --\n")
	for _, responseBody := range responseBodies {
		corpus.WriteString(responseBody)
		corpus.WriteByte('\n')
	}
	corpus.WriteString("\n-- backup --\n")
	corpus.Write(backupBytes)
	corpus.WriteString("\n-- auth debug --\n")
	corpus.WriteString(fmt.Sprintf("%#v", store))

	for _, secret := range []string{rawToken, idemSecret, badToken} {
		if bytes.Contains(corpus.Bytes(), []byte(secret)) {
			t.Fatalf("sensitive test value leaked into logs, errors, responses, auth state, or backup")
		}
	}

	root := repositoryRoot(t)
	documents := []string{
		"api/openapi/flanker.yaml",
		"frontend/src/generated/flanker.d.ts",
		"frontend/src/generated/client.ts",
		"frontend/wailsjs/go/desktop/App.js",
		"frontend/wailsjs/go/desktop/App.d.ts",
		"frontend/wailsjs/go/models.ts",
		"wails.json",
		"Makefile",
	}
	markdown, err := filepath.Glob(filepath.Join(root, "docs", "*.md"))
	if err != nil {
		t.Fatalf("list docs: %v", err)
	}
	for _, path := range markdown {
		relative, relErr := filepath.Rel(root, path)
		if relErr != nil {
			t.Fatalf("relative docs path: %v", relErr)
		}
		documents = append(documents, relative)
	}
	for _, relative := range documents {
		content, readErr := os.ReadFile(filepath.Join(root, relative))
		if readErr != nil {
			t.Fatalf("read generated/config document %s: %v", relative, readErr)
		}
		for _, secret := range []string{rawToken, idemSecret} {
			if bytes.Contains(content, []byte(secret)) {
				t.Fatalf("sensitive test value leaked into %s", relative)
			}
		}
	}

	if runtime.GOOS != "windows" {
		assertMode(t, dataDir, 0o700)
		assertMode(t, dbPath, 0o600)
		assertMode(t, backupPath, 0o600)
	}
}

func repositoryRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

func assertMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	if info.Mode().Perm() != want {
		t.Fatalf("%s mode = %o, want %o", path, info.Mode().Perm(), want)
	}
}
