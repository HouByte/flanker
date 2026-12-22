package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/HouByte/flanker/internal/gateway"
	"github.com/HouByte/flanker/internal/storage/sqlite"
	"github.com/HouByte/flanker/internal/todo"
)

type raceOutcome struct {
	surface string
	ok      bool
	code    string
	err     error
}

func TestConcurrentCompleteAndUpdateHaveOneWinnerAcrossRESTMCPAndWails(t *testing.T) {
	h := newTestHarness(t)
	workspaceID := h.workspaceID.String()
	base := "/flanker/api/v1/workspaces/" + workspaceID
	session, _ := h.connectMCP(fullToken, "", nil)

	created := invokeCore[todo.TodoDTO](t, h, gateway.Request{
		RequestID: "req-race-todo-create", WorkspaceID: workspaceID,
		Capability: todo.CapabilityTodoCreate, IdempotencyKey: "race-todo-create",
		Input: json.RawMessage(`{"title":"并发竞争 Todo"}`),
	})
	if created.Revision != 1 {
		t.Fatalf("created revision = %d, want 1", created.Revision)
	}

	const operations = 12
	start := make(chan struct{})
	results := make(chan raceOutcome, operations)
	var wg sync.WaitGroup
	for index := 0; index < operations; index++ {
		index := index
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			switch index % 3 {
			case 0:
				bodyValue := map[string]any{"title": fmt.Sprintf("REST concurrent %d", index)}
				if index%6 == 0 {
					bodyValue = map[string]any{"status": "done"}
				}
				status, body, err := raceHTTP(h.server.URL+base+"/todos/"+created.ID, http.MethodPatch, fullToken, map[string]string{
					"Content-Type": "application/json",
					"If-Match":     `"rev-1"`,
				}, bodyValue)
				outcome := raceOutcome{surface: "rest", err: err}
				if err == nil {
					switch status {
					case http.StatusOK:
						outcome.ok = true
					case http.StatusPreconditionFailed:
						outcome.code = problemCode(t, body)
					default:
						outcome.code = fmt.Sprintf("http_%d", status)
					}
				}
				results <- outcome
			case 1:
				toolName := "todo_update"
				args := map[string]any{
					"workspace_id": workspaceID, "todo_id": created.ID, "expected_revision": 1,
					"title": fmt.Sprintf("MCP concurrent %d", index),
				}
				if index%6 == 1 {
					toolName = "todo_complete"
					args = map[string]any{
						"workspace_id": workspaceID, "todo_id": created.ID, "expected_revision": 1,
					}
				}
				ok, code, callErr := raceMCPTool(session, toolName, args)
				results <- raceOutcome{surface: "mcp", ok: ok, code: code, err: callErr}
			default:
				requestID := fmt.Sprintf("req-race-todo-core-%d", index)
				capabilityName := todo.CapabilityTodoUpdate
				input := map[string]any{
					"todo_id":           created.ID,
					"expected_revision": 1,
					"title":             fmt.Sprintf("Wails concurrent %d", index),
				}
				if index%6 == 2 {
					capabilityName = todo.CapabilityTodoComplete
					input = map[string]any{"todo_id": created.ID, "expected_revision": 1}
				}
				encodedInput, _ := json.Marshal(input)
				envelope := h.core.InvokeJSON(context.Background(), mustRawJSON(t, gateway.Request{
					RequestID:   requestID,
					WorkspaceID: workspaceID,
					Capability:  capabilityName,
					Input:       encodedInput,
				}), requestID)
				outcome := raceOutcome{surface: "wails"}
				if envelope.Error == nil {
					outcome.ok = true
				} else {
					outcome.code = envelope.Error.Code
				}
				results <- outcome
			}
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	winners := 0
	conflicts := 0
	for outcome := range results {
		if outcome.err != nil {
			t.Fatalf("%s race operation error = %v", outcome.surface, outcome.err)
		}
		if outcome.ok {
			winners++
			continue
		}
		if outcome.code != gateway.CodeRevisionConflict {
			t.Fatalf("%s race operation code = %q, want revision_conflict", outcome.surface, outcome.code)
		}
		conflicts++
	}
	if winners != 1 || conflicts != operations-1 {
		t.Fatalf("race winners=%d conflicts=%d, want 1 and %d", winners, conflicts, operations-1)
	}

	finalTodo := invokeCore[todo.TodoDTO](t, h, gateway.Request{
		RequestID: "req-race-todo-final-read", WorkspaceID: workspaceID,
		Capability: todo.CapabilityTodoGet, Input: json.RawMessage(`{"todo_id":"` + created.ID + `"}`),
	})
	if finalTodo.Revision != 2 {
		t.Fatalf("final revision = %d, want 2", finalTodo.Revision)
	}
	activities := invokeCore[todo.TodoActivityListDTO](t, h, gateway.Request{
		RequestID: "req-race-todo-activities", WorkspaceID: workspaceID,
		Capability: todo.CapabilityTodoListActivities,
		Input:      json.RawMessage(`{"todo_id":"` + created.ID + `","limit":200}`),
	})
	if len(activities.Items) != 2 {
		t.Fatalf("activity count = %d, want 2", len(activities.Items))
	}

	db, err := sqlite.Open(context.Background(), h.dbPath)
	if err != nil {
		t.Fatalf("open database for race assertions: %v", err)
	}
	defer db.Close()
	assertCount(t, db, `SELECT count(*) FROM capability_audit_logs WHERE target_id = ? AND capability IN ('todo.update', 'todo.complete')`, operations, created.ID)
	assertCount(t, db, `SELECT count(*) FROM outbox_events WHERE workspace_id = ? AND aggregate_id = ?`, 2, workspaceID, created.ID)
	assertContiguousOutboxSequences(t, db, workspaceID)
}

func TestConcurrentTagReplacementAndMergeKeepOneWinnerAndEveryEvent(t *testing.T) {
	h := newTestHarness(t)
	workspaceID := h.workspaceID.String()
	base := "/flanker/api/v1/workspaces/" + workspaceID

	alpha := invokeCore[todo.TagDTO](t, h, gateway.Request{
		RequestID: "req-race-tag-alpha", WorkspaceID: workspaceID,
		Capability: todo.CapabilityTodoCreateTag, Input: json.RawMessage(`{"name":"alpha"}`),
	})
	beta := invokeCore[todo.TagDTO](t, h, gateway.Request{
		RequestID: "req-race-tag-beta", WorkspaceID: workspaceID,
		Capability: todo.CapabilityTodoCreateTag, Input: json.RawMessage(`{"name":"beta"}`),
	})
	gamma := invokeCore[todo.TagDTO](t, h, gateway.Request{
		RequestID: "req-race-tag-gamma", WorkspaceID: workspaceID,
		Capability: todo.CapabilityTodoCreateTag, Input: json.RawMessage(`{"name":"gamma"}`),
	})
	delta := invokeCore[todo.TagDTO](t, h, gateway.Request{
		RequestID: "req-race-tag-delta", WorkspaceID: workspaceID,
		Capability: todo.CapabilityTodoCreateTag, Input: json.RawMessage(`{"name":"delta"}`),
	})
	epsilon := invokeCore[todo.TagDTO](t, h, gateway.Request{
		RequestID: "req-race-tag-epsilon", WorkspaceID: workspaceID,
		Capability: todo.CapabilityTodoCreateTag, Input: json.RawMessage(`{"name":"epsilon"}`),
	})
	for _, tag := range []todo.TagDTO{alpha, beta, gamma, delta, epsilon} {
		if tag.ID == "" || tag.Revision != 1 {
			t.Fatalf("tag fixture invalid: %+v", tag)
		}
	}

	firstTodo := invokeCore[todo.TodoDTO](t, h, gateway.Request{
		RequestID: "req-race-tag-todo", WorkspaceID: workspaceID,
		Capability: todo.CapabilityTodoCreate, IdempotencyKey: "race-tag-todo",
		Input: json.RawMessage(`{"title":"并发替换标签","tag_names":["alpha","beta"]}`),
	})
	secondTodo := invokeCore[todo.TodoDTO](t, h, gateway.Request{
		RequestID: "req-race-tag-second-todo", WorkspaceID: workspaceID,
		Capability: todo.CapabilityTodoCreate, IdempotencyKey: "race-tag-second-todo",
		Input: json.RawMessage(`{"title":"并发合并标签","tag_names":["delta","epsilon"]}`),
	})

	const replaceOperations = 4
	const mergeOperations = 2
	start := make(chan struct{})
	results := make(chan raceOutcome, replaceOperations+mergeOperations)
	var wg sync.WaitGroup
	for index := 0; index < replaceOperations; index++ {
		index := index
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			candidate := gamma.ID
			if index%2 == 1 {
				candidate = alpha.ID
			}
			if index%3 == 0 {
				status, body, err := raceHTTP(h.server.URL+base+"/todos/"+firstTodo.ID+"/tags", http.MethodPut, fullToken, map[string]string{
					"Content-Type":    "application/json",
					"If-Match":        `"rev-1"`,
					"Idempotency-Key": fmt.Sprintf("race-replace-rest-%d", index),
				}, map[string]any{"tag_ids": []string{candidate}})
				outcome := raceOutcome{surface: "rest_replace", err: err}
				if err == nil {
					switch status {
					case http.StatusOK:
						outcome.ok = true
					case http.StatusPreconditionFailed:
						outcome.code = problemCode(t, body)
					default:
						outcome.code = fmt.Sprintf("http_%d", status)
					}
				}
				results <- outcome
				return
			}
			requestID := fmt.Sprintf("req-race-replace-core-%d", index)
			input, _ := json.Marshal(map[string]any{
				"todo_id":           firstTodo.ID,
				"expected_revision": 1,
				"tag_ids":           []string{candidate},
			})
			envelope := h.core.InvokeJSON(context.Background(), mustRawJSON(t, gateway.Request{
				RequestID: requestID, WorkspaceID: workspaceID,
				Capability: todo.CapabilityTodoReplaceTags, Input: input,
			}), requestID)
			outcome := raceOutcome{surface: "wails_replace"}
			if envelope.Error == nil {
				outcome.ok = true
			} else {
				outcome.code = envelope.Error.Code
			}
			results <- outcome
		}()
	}
	for index := 0; index < mergeOperations; index++ {
		index := index
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			revisions := map[string]int64{epsilon.ID: int64(epsilon.Revision)}
			if index == 0 {
				status, body, err := raceHTTP(h.server.URL+base+"/tag-merges", http.MethodPost, fullToken, map[string]string{
					"Content-Type":    "application/json",
					"Idempotency-Key": "race-merge-rest",
				}, map[string]any{
					"source_ids":       []string{epsilon.ID},
					"source_revisions": revisions,
					"target_id":        delta.ID,
					"target_revision":  int64(delta.Revision),
				})
				outcome := raceOutcome{surface: "rest_merge", err: err}
				if err == nil {
					switch status {
					case http.StatusOK:
						outcome.ok = true
					case http.StatusPreconditionFailed:
						outcome.code = problemCode(t, body)
					default:
						outcome.code = fmt.Sprintf("http_%d", status)
					}
				}
				results <- outcome
				return
			}
			requestID := "req-race-merge-core"
			input, _ := json.Marshal(map[string]any{
				"source_ids":       []string{epsilon.ID},
				"source_revisions": revisions,
				"target_id":        delta.ID,
				"target_revision":  int64(delta.Revision),
			})
			envelope := h.core.InvokeJSON(context.Background(), mustRawJSON(t, gateway.Request{
				RequestID: requestID, WorkspaceID: workspaceID,
				Capability: todo.CapabilityTodoMergeTags, Input: input,
			}), requestID)
			outcome := raceOutcome{surface: "wails_merge"}
			if envelope.Error == nil {
				outcome.ok = true
			} else {
				outcome.code = envelope.Error.Code
			}
			results <- outcome
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	replaceWinners := 0
	replaceConflicts := 0
	mergeWinners := 0
	mergeConflicts := 0
	for outcome := range results {
		if outcome.err != nil {
			t.Fatalf("%s race operation error = %v", outcome.surface, outcome.err)
		}
		switch outcome.surface {
		case "rest_replace", "wails_replace":
			if outcome.ok {
				replaceWinners++
			} else if outcome.code == gateway.CodeRevisionConflict {
				replaceConflicts++
			} else {
				t.Fatalf("%s result code = %q", outcome.surface, outcome.code)
			}
		case "rest_merge", "wails_merge":
			if outcome.ok {
				mergeWinners++
			} else if outcome.code == gateway.CodeRevisionConflict {
				mergeConflicts++
			} else {
				t.Fatalf("%s result code = %q", outcome.surface, outcome.code)
			}
		}
	}
	if replaceWinners != 1 || replaceConflicts != replaceOperations-1 {
		t.Fatalf("replace race winners=%d conflicts=%d", replaceWinners, replaceConflicts)
	}
	if mergeWinners != 1 || mergeConflicts != mergeOperations-1 {
		t.Fatalf("merge race winners=%d conflicts=%d", mergeWinners, mergeConflicts)
	}

	firstDetail := invokeCore[todo.TodoDetailDTO](t, h, gateway.Request{
		RequestID: "req-race-replace-detail", WorkspaceID: workspaceID,
		Capability: todo.CapabilityTodoGet, Input: json.RawMessage(`{"todo_id":"` + firstTodo.ID + `","include_links":true}`),
	})
	if firstDetail.Revision != 2 || len(firstDetail.Tags) != 1 {
		t.Fatalf("first Todo after replacement = %+v", firstDetail)
	}
	if firstDetail.Tags[0].ID != alpha.ID && firstDetail.Tags[0].ID != gamma.ID {
		t.Fatalf("first Todo tag = %+v, want alpha or gamma", firstDetail.Tags[0])
	}
	firstActivities := invokeCore[todo.TodoActivityListDTO](t, h, gateway.Request{
		RequestID: "req-race-replace-activities", WorkspaceID: workspaceID,
		Capability: todo.CapabilityTodoListActivities,
		Input:      json.RawMessage(`{"todo_id":"` + firstTodo.ID + `","limit":200}`),
	})
	if len(firstActivities.Items) != 2 {
		t.Fatalf("first Todo activity count = %d, want 2", len(firstActivities.Items))
	}

	secondDetail := invokeCore[todo.TodoDetailDTO](t, h, gateway.Request{
		RequestID: "req-race-merge-detail", WorkspaceID: workspaceID,
		Capability: todo.CapabilityTodoGet, Input: json.RawMessage(`{"todo_id":"` + secondTodo.ID + `"}`),
	})
	if len(secondDetail.Tags) != 1 || secondDetail.Tags[0].ID != delta.ID || secondDetail.Tags[0].Revision != delta.Revision.Next() {
		t.Fatalf("second Todo tags after merge = %+v, want only target delta at next revision", secondDetail.Tags)
	}
	if secondDetail.Revision != secondTodo.Revision {
		t.Fatalf("tag merge unexpectedly changed Todo revision: got %d, want %d", secondDetail.Revision, secondTodo.Revision)
	}

	db, err := sqlite.Open(context.Background(), h.dbPath)
	if err != nil {
		t.Fatalf("open database for tag race assertions: %v", err)
	}
	defer db.Close()
	assertCount(t, db, `SELECT count(*) FROM capability_audit_logs WHERE capability = 'todo.replace_tags'`, replaceOperations)
	assertCount(t, db, `SELECT count(*) FROM capability_audit_logs WHERE capability = 'todo.merge_tags'`, mergeOperations)
	assertCount(t, db, `SELECT count(*) FROM outbox_events WHERE workspace_id = ? AND aggregate_id = ? AND topic = 'todo.tags-replaced'`, 1, workspaceID, firstTodo.ID)
	assertCount(t, db, `SELECT count(*) FROM outbox_events WHERE workspace_id = ? AND topic = 'tag.merged'`, 1, workspaceID)
	assertContiguousOutboxSequences(t, db, workspaceID)
}

func raceHTTP(url, method, token string, headers map[string]string, body any) (int, []byte, error) {
	encoded, err := json.Marshal(body)
	if err != nil {
		return 0, nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(encoded))
	if err != nil {
		return 0, nil, err
	}
	request.Header.Set("Authorization", "Bearer "+token)
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(response.Body)
	if err != nil {
		return response.StatusCode, nil, err
	}
	return response.StatusCode, responseBody, nil
}

func raceMCPTool(session *mcp.ClientSession, name string, arguments map[string]any) (bool, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: arguments})
	if err != nil {
		return false, "", err
	}
	if len(result.Content) == 0 {
		return false, "", fmt.Errorf("tool %s returned no content", name)
	}
	text, ok := result.Content[0].(*mcp.TextContent)
	if !ok {
		return false, "", fmt.Errorf("tool %s returned %T", name, result.Content[0])
	}
	if !result.IsError {
		return true, "", nil
	}
	var payload struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal([]byte(text.Text), &payload); err != nil {
		return false, "", err
	}
	return false, payload.Code, nil
}

func problemCode(t *testing.T, body []byte) string {
	t.Helper()
	var payload struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("decode problem %s: %v", body, err)
	}
	return payload.Code
}

func mustRawJSON(t *testing.T, value any) json.RawMessage {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal JSON: %v", err)
	}
	return encoded
}

func assertCount(t *testing.T, db *sqlite.DB, query string, want int, args ...any) {
	t.Helper()
	var got int
	if err := db.Reader().QueryRowContext(context.Background(), query, args...).Scan(&got); err != nil {
		t.Fatalf("query count %q: %v", query, err)
	}
	if got != want {
		t.Fatalf("count %q = %d, want %d", query, got, want)
	}
}

func assertContiguousOutboxSequences(t *testing.T, db *sqlite.DB, workspaceID string) {
	t.Helper()
	rows, err := db.Reader().QueryContext(
		context.Background(),
		`SELECT sequence FROM outbox_events WHERE workspace_id = ? ORDER BY sequence`,
		workspaceID,
	)
	if err != nil {
		t.Fatalf("query outbox sequences: %v", err)
	}
	defer rows.Close()
	expected := int64(1)
	for rows.Next() {
		var sequence int64
		if err := rows.Scan(&sequence); err != nil {
			t.Fatalf("scan outbox sequence: %v", err)
		}
		if sequence != expected {
			t.Fatalf("outbox sequence = %d, want %d", sequence, expected)
		}
		expected++
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate outbox sequences: %v", err)
	}
	if expected == 1 {
		t.Fatal("expected at least one outbox event")
	}
}
