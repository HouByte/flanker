package core_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/config"
	"github.com/HouByte/flanker/internal/core"
	"github.com/HouByte/flanker/internal/eventstream"
	"github.com/HouByte/flanker/internal/gateway"
	"github.com/HouByte/flanker/internal/todo"
)

type channelSink struct {
	batches chan []eventstream.Batch
}

func (s *channelSink) Publish(_ context.Context, batches []eventstream.Batch) error {
	copied := append([]eventstream.Batch(nil), batches...)
	s.batches <- copied
	return nil
}

type slowSink struct {
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (s *slowSink) Publish(_ context.Context, _ []eventstream.Batch) error {
	s.once.Do(func() { close(s.started) })
	<-s.release
	return nil
}

func coreTestConfig(t *testing.T) config.Config {
	t.Helper()
	return config.Config{DataDir: filepath.Join(t.TempDir(), "flanker-data")}
}

func invokeRaw(t *testing.T, local *core.Core, request gateway.Request) gateway.Envelope {
	t.Helper()
	encoded, err := json.Marshal(request)
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	response := local.InvokeJSON(context.Background(), encoded, request.RequestID)
	if response.Error != nil {
		t.Fatalf("invoke %s error = %+v", request.Capability, response.Error)
	}
	return response
}

func TestCoreWiresGatewayEventsRemindersAndPersistence(t *testing.T) {
	ctx := context.Background()
	cfg := coreTestConfig(t)
	options := core.Options{
		EventMergeWindow:   5 * time.Millisecond,
		OutboxPollInterval: 5 * time.Millisecond,
		ReminderInterval:   5 * time.Millisecond,
	}

	local, err := core.Open(ctx, cfg, options)
	if err != nil {
		t.Fatalf("core.Open() error = %v", err)
	}
	sink := &channelSink{batches: make(chan []eventstream.Batch, 16)}
	if err := local.Start(ctx, sink); err != nil {
		t.Fatalf("core.Start() error = %v", err)
	}

	sessionResponse := invokeRaw(t, local, gateway.Request{
		RequestID: "req_session", Capability: "session.get", Input: json.RawMessage(`{}`),
	})
	var session gateway.SessionData
	if err := json.Unmarshal(sessionResponse.Data, &session); err != nil {
		t.Fatalf("decode session: %v", err)
	}
	workspaceID := session.Workspace.ID

	remindAtMs := time.Now().Add(-time.Minute).UnixMilli()
	createdResponse := invokeRaw(t, local, gateway.Request{
		RequestID: "req_create", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoCreate,
		Input:          json.RawMessage(`{"title":"Pipeline Todo","remind_at_ms":` + formatInt(remindAtMs) + `}`),
		IdempotencyKey: "pipeline-key",
	})
	var created todo.TodoDTO
	if err := json.Unmarshal(createdResponse.Data, &created); err != nil {
		t.Fatalf("decode created Todo: %v", err)
	}

	waitForBatch(t, sink.batches, func(batch eventstream.Batch) bool {
		return batch.TodoID == created.ID && batch.Revision >= 1 && containsTopic(batch.Topics, "reminder-due") && len(batch.ReminderDue) == 1
	})

	capsResponse := invokeRaw(t, local, gateway.Request{
		RequestID: "req_caps", WorkspaceID: workspaceID, Capability: "system.capabilities",
		Input: json.RawMessage(`{}`),
	})
	var caps gateway.CapabilitiesData
	if err := json.Unmarshal(capsResponse.Data, &caps); err != nil {
		t.Fatalf("decode capabilities: %v", err)
	}
	if len(caps.Capabilities) != 28 {
		t.Fatalf("capability count = %d, want 28", len(caps.Capabilities))
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	if err := local.Shutdown(shutdownCtx); err != nil {
		cancel()
		t.Fatalf("Shutdown() error = %v", err)
	}
	cancel()
	if err := local.Start(ctx, sink); err == nil {
		t.Fatal("Start() succeeded after shutdown")
	}

	reopened, err := core.Open(ctx, cfg, options)
	if err != nil {
		t.Fatalf("core.Open() after shutdown error = %v", err)
	}
	defer func() {
		closeCtx, stop := context.WithTimeout(context.Background(), 2*time.Second)
		_ = reopened.Shutdown(closeCtx)
		stop()
	}()
	getResponse := invokeRaw(t, reopened, gateway.Request{
		RequestID: "req_persisted_get", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoGet,
		Input: json.RawMessage(`{"todo_id":"` + created.ID + `"}`),
	})
	var fetched todo.TodoDTO
	if err := json.Unmarshal(getResponse.Data, &fetched); err != nil {
		t.Fatalf("decode persisted Todo: %v", err)
	}
	if fetched.ID != created.ID || fetched.Title != "Pipeline Todo" {
		t.Fatalf("persisted Todo = %+v", fetched)
	}
}

func TestCoreStartFailureCanRetry(t *testing.T) {
	ctx := context.Background()
	local, err := core.Open(ctx, coreTestConfig(t), core.Options{
		OutboxPollInterval: time.Hour,
		ReminderInterval:   time.Hour,
	})
	if err != nil {
		t.Fatalf("core.Open() error = %v", err)
	}
	sink := &channelSink{batches: make(chan []eventstream.Batch, 4)}

	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()
	if err := local.Start(canceledCtx, sink); err == nil {
		t.Fatal("Start() with a canceled context unexpectedly succeeded")
	}
	if err := local.Start(ctx, sink); err != nil {
		t.Fatalf("Start() retry after failure error = %v", err)
	}
	shutdownCtx, stop := context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()
	if err := local.Shutdown(shutdownCtx); err != nil {
		t.Fatalf("Shutdown() error = %v", err)
	}
}

func TestCoreStartAndShutdownAreSerialized(t *testing.T) {
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		local, err := core.Open(ctx, coreTestConfig(t), core.Options{
			OutboxPollInterval: time.Millisecond,
			ReminderInterval:   time.Hour,
		})
		if err != nil {
			t.Fatalf("core.Open() iteration %d error = %v", i, err)
		}
		sink := &channelSink{batches: make(chan []eventstream.Batch, 4)}

		gate := make(chan struct{})
		startResult := make(chan error, 1)
		stopResult := make(chan error, 1)
		go func() {
			<-gate
			startResult <- local.Start(ctx, sink)
		}()
		go func() {
			<-gate
			stopResult <- local.Shutdown(context.Background())
		}()
		close(gate)

		startErr := <-startResult
		stopErr := <-stopResult
		if stopErr != nil {
			t.Fatalf("concurrent Shutdown() error = %v", stopErr)
		}
		_ = startErr
		if err := local.Shutdown(ctx); err != nil {
			t.Fatalf("repeated Shutdown() error = %v", err)
		}
		if err := local.Start(ctx, sink); err == nil {
			t.Fatal("Start() succeeded after concurrent shutdown")
		}
	}
}

func TestCoreShutdownTimeoutStillClosesDatabase(t *testing.T) {
	ctx := context.Background()
	local, err := core.Open(ctx, coreTestConfig(t), core.Options{
		EventMergeWindow:   time.Millisecond,
		OutboxPollInterval: time.Millisecond,
		ReminderInterval:   time.Hour,
	})
	if err != nil {
		t.Fatalf("core.Open() error = %v", err)
	}
	workspaceID := local.Principal().WorkspaceID().String()
	invokeRaw(t, local, gateway.Request{
		RequestID: "req_pending_before_start", WorkspaceID: workspaceID,
		Capability: todo.CapabilityTodoCreate, Input: json.RawMessage(`{"title":"Slow sink event"}`),
		IdempotencyKey: "slow-sink-key",
	})

	sink := &slowSink{started: make(chan struct{}), release: make(chan struct{})}
	if err := local.Start(ctx, sink); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	select {
	case <-sink.started:
	case <-time.After(2 * time.Second):
		t.Fatal("dispatcher did not enter blocking Publish")
	}

	shortCtx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	err = local.Shutdown(shortCtx)
	cancel()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Shutdown(timeout) error = %v, want deadline exceeded", err)
	}

	close(sink.release)
	finalCtx, cancelFinal := context.WithTimeout(context.Background(), 2*time.Second)
	err = local.Shutdown(finalCtx)
	cancelFinal()
	if err != nil {
		t.Fatalf("final Shutdown() error = %v", err)
	}

	encoded, err := json.Marshal(gateway.Request{
		RequestID: "req_after_shutdown", WorkspaceID: workspaceID,
		Capability: todo.CapabilityTodoList, Input: json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("marshal post-shutdown request: %v", err)
	}
	response := local.InvokeJSON(ctx, encoded, "req_after_shutdown")
	if response.Error == nil || response.Error.Code != gateway.CodeInternal {
		t.Fatalf("post-shutdown DB access response = %+v, want internal_error", response)
	}
}

func waitForBatch(t *testing.T, batches <-chan []eventstream.Batch, predicate func(eventstream.Batch) bool) {
	t.Helper()
	timeout := time.NewTimer(2 * time.Second)
	defer timeout.Stop()
	for {
		select {
		case group := <-batches:
			for _, batch := range group {
				if predicate(batch) {
					return
				}
			}
		case <-timeout.C:
			t.Fatal("timed out waiting for merged event batch")
		}
	}
}

func containsTopic(topics []string, target string) bool {
	for _, topic := range topics {
		if topic == target {
			return true
		}
	}
	return false
}

func formatInt(value int64) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}
