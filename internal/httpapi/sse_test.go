package httpapi_test

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/todo"
)

type sseFrame struct {
	ID    string
	Event string
	Data  ssePayload
}

type ssePayload struct {
	ID            string          `json:"id"`
	WorkspaceID   string          `json:"workspace_id"`
	Sequence      int64           `json:"sequence"`
	Topic         string          `json:"topic"`
	AggregateType string          `json:"aggregate_type"`
	AggregateID   string          `json:"aggregate_id"`
	Payload       json.RawMessage `json:"payload"`
	OccurredAtMs  int64           `json:"occurred_at_ms"`
}

type sseTestClient struct {
	resp     *http.Response
	cancel   context.CancelFunc
	frames   chan sseFrame
	comments chan string
	done     chan struct{}
}

func openSSE(t *testing.T, h *testHarness, path, token string, headers map[string]string) *sseTestClient {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.server.URL+path, nil)
	if err != nil {
		cancel()
		t.Fatalf("new SSE request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := h.server.Client().Do(req)
	if err != nil {
		cancel()
		t.Fatalf("open SSE: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		body := make([]byte, 4096)
		n, _ := resp.Body.Read(body)
		resp.Body.Close()
		cancel()
		t.Fatalf("SSE status = %d, body = %s", resp.StatusCode, body[:n])
	}
	if resp.Header.Get("Content-Type") != "text/event-stream" {
		resp.Body.Close()
		cancel()
		t.Fatalf("SSE Content-Type = %q", resp.Header.Get("Content-Type"))
	}
	client := &sseTestClient{
		resp: resp, cancel: cancel,
		frames: make(chan sseFrame, 32), comments: make(chan string, 32), done: make(chan struct{}),
	}
	go func() {
		defer close(client.done)
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 64*1024), 1024*1024)
		var (
			id, event string
			dataLines []string
		)
		for scanner.Scan() {
			line := scanner.Text()
			switch {
			case line == "":
				if len(dataLines) > 0 {
					var payload ssePayload
					if err := json.Unmarshal([]byte(strings.Join(dataLines, "\n")), &payload); err != nil {
						continue
					}
					select {
					case client.frames <- sseFrame{ID: id, Event: event, Data: payload}:
					default:
					}
				}
				id, event, dataLines = "", "", nil
			case strings.HasPrefix(line, ":"):
				comment := strings.TrimSpace(strings.TrimPrefix(line, ":"))
				select {
				case client.comments <- comment:
				default:
				}
			case strings.HasPrefix(line, "id:"):
				id = strings.TrimSpace(strings.TrimPrefix(line, "id:"))
			case strings.HasPrefix(line, "event:"):
				event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			case strings.HasPrefix(line, "data:"):
				value := strings.TrimPrefix(line, "data:")
				if strings.HasPrefix(value, " ") {
					value = value[1:]
				}
				dataLines = append(dataLines, value)
			}
		}
	}()
	t.Cleanup(client.close)
	return client
}

func (c *sseTestClient) close() {
	if c == nil {
		return
	}
	c.cancel()
	_ = c.resp.Body.Close()
	select {
	case <-c.done:
	case <-time.After(time.Second):
	}
}

func (c *sseTestClient) waitComment(t *testing.T, expected string, timeout time.Duration) {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case comment := <-c.comments:
			if comment == expected {
				return
			}
		case <-c.done:
			t.Fatalf("SSE stream ended before comment %q", expected)
		case <-deadline:
			t.Fatalf("timed out waiting for SSE comment %q", expected)
		}
	}
}

func (c *sseTestClient) waitFrame(t *testing.T, timeout time.Duration) sseFrame {
	t.Helper()
	select {
	case frame := <-c.frames:
		return frame
	case <-c.done:
		t.Fatal("SSE stream ended before an event frame")
	case <-time.After(timeout):
		t.Fatal("timed out waiting for an SSE event frame")
	}
	return sseFrame{}
}

func (h *testHarness) createTodoREST(title, key string) todo.TodoDTO {
	h.t.Helper()
	path := "/flanker/api/v1/workspaces/" + h.workspaceID.String() + "/todos"
	status, _, body := h.request(http.MethodPost, path, fullToken, map[string]string{
		"Content-Type": "application/json", "Idempotency-Key": key,
	}, map[string]any{"title": title})
	if status != http.StatusCreated {
		h.t.Fatalf("create Todo %q status = %d, body = %s", title, status, body)
	}
	var item todo.TodoDTO
	decodeDataEnvelope(h.t, body, &item)
	return item
}

func TestSSEBaselineResumeKeepAliveAndAuthorization(t *testing.T) {
	h := newTestHarness(t)
	eventsPath := "/flanker/api/v1/workspaces/" + h.workspaceID.String() + "/todos/events"

	historical := h.createTodoREST("Before stream", "sse-historical")
	client := openSSE(t, h, eventsPath, fullToken, map[string]string{"Origin": "https://portal.example.test"})
	if client.resp.Header.Get("Access-Control-Allow-Origin") != "https://portal.example.test" {
		t.Fatalf("SSE CORS header = %q", client.resp.Header.Get("Access-Control-Allow-Origin"))
	}
	client.waitComment(t, "connected", time.Second)
	client.waitComment(t, "keepalive", time.Second)
	select {
	case frame := <-client.frames:
		t.Fatalf("new SSE connection replayed historical event %+v for %s", frame.Data, historical.ID)
	case <-time.After(40 * time.Millisecond):
	}

	live := h.createTodoREST("After stream", "sse-live")
	frame := client.waitFrame(t, 2*time.Second)
	if frame.Event != outbox.TopicTodoCreated || frame.Data.Topic != outbox.TopicTodoCreated {
		t.Fatalf("live SSE frame = %+v", frame)
	}
	if frame.Data.AggregateID != live.ID || frame.Data.WorkspaceID != h.workspaceID.String() {
		t.Fatalf("live SSE payload = %+v, live Todo = %s", frame.Data, live.ID)
	}
	if frame.ID != strconv.FormatInt(frame.Data.Sequence, 10) {
		t.Fatalf("SSE id = %q, sequence = %d", frame.ID, frame.Data.Sequence)
	}
	client.close()

	missed := h.createTodoREST("While disconnected", "sse-missed")
	reconnected := openSSE(t, h, eventsPath, fullToken, map[string]string{"Last-Event-ID": frame.ID})
	resumed := reconnected.waitFrame(t, 2*time.Second)
	if resumed.Data.AggregateID != missed.ID || resumed.Data.Sequence <= frame.Data.Sequence {
		t.Fatalf("resumed SSE frame = %+v, missed Todo = %s", resumed.Data, missed.ID)
	}
	reconnected.close()

	status, _, body := h.request(http.MethodGet, eventsPath, "", nil, nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("SSE without auth status = %d, body = %s", status, body)
	}
	status, _, body = h.request(http.MethodGet, eventsPath, workspaceToken, nil, nil)
	if status != http.StatusForbidden || decodeProblem(t, body)["code"] != "permission_denied" {
		t.Fatalf("SSE without Todo scope status = %d, body = %s", status, body)
	}
	status, _, body = h.request(http.MethodGet, eventsPath, fullToken, map[string]string{"Accept": "application/json"}, nil)
	if status != http.StatusNotAcceptable {
		t.Fatalf("SSE invalid Accept status = %d, body = %s", status, body)
	}
	status, _, body = h.request(http.MethodGet, eventsPath, fullToken, map[string]string{"Last-Event-ID": "999999999"}, nil)
	if status != http.StatusBadRequest || decodeProblem(t, body)["code"] != "invalid_cursor" {
		t.Fatalf("SSE invalid Last-Event-ID status = %d, body = %s", status, body)
	}
	otherWorkspace, err := platform.NewULIDGenerator().NewID()
	if err != nil {
		t.Fatalf("generate workspace ID: %v", err)
	}
	status, _, body = h.request(http.MethodGet, "/flanker/api/v1/workspaces/"+otherWorkspace.String()+"/todos/events", fullToken, nil, nil)
	if status != http.StatusNotFound || decodeProblem(t, body)["code"] != "workspace_not_found" {
		t.Fatalf("cross-workspace SSE status = %d, body = %s", status, body)
	}
}
