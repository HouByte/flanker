package worker_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/agent"
	"github.com/HouByte/flanker/internal/agent/runtime"
	"github.com/HouByte/flanker/internal/agent/worker"
	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/storage/sqlite"
)

type fakeExecutor struct {
	result runtime.Result
	err    error
	calls  int
}

func (e *fakeExecutor) Execute(context.Context, runtime.Request) (runtime.Result, error) {
	e.calls++
	return e.result, e.err
}

type fixedPrincipalResolver struct {
	principal identity.Principal
}

func (r fixedPrincipalResolver) Principal(
	_ context.Context,
	initiator identity.Actor,
) (identity.Principal, error) {
	if r.principal.Actor != initiator {
		return identity.Principal{}, errors.New("initiator mismatch")
	}
	return r.principal, nil
}

type fixedScopeResolver struct{}

func (fixedScopeResolver) Scopes(context.Context, identity.Principal) ([]capability.Scope, error) {
	return []capability.Scope{capability.ScopeAgentRead, capability.ScopeAgentRun}, nil
}

func newTestAgentService(t *testing.T) (*agent.Service, identity.Principal, *sqlite.DB) {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "worker.db"))
	if err != nil {
		t.Fatalf("sqlite.Open() error = %v", err)
	}
	t.Cleanup(func() {
		_ = db.Close()
	})
	if err := sqlite.Migrate(ctx, db); err != nil {
		t.Fatalf("sqlite.Migrate() error = %v", err)
	}
	ids := platform.NewULIDGenerator()
	clock := platform.SystemClock{}
	principal, err := identity.NewBootstrapper(sqlite.NewIdentityStore(db), ids, clock).Run(ctx)
	if err != nil {
		t.Fatalf("bootstrap principal: %v", err)
	}
	definition := agent.Definition{
		Key:           "demo",
		Version:       1,
		Kind:          agent.KindBuiltin,
		Description:   "demo agent",
		SystemPrompt:  "system prompt",
		OutputSchema:  json.RawMessage(`{"type":"object"}`),
		PromptDigest:  "digest",
		ModelPolicy:   agent.ModelPolicy{Slot: "quick"},
		MaxIterations: 4,
		Timeout:       time.Minute,
	}
	registry, err := agent.NewRegistry(definition)
	if err != nil {
		t.Fatalf("agent.NewRegistry() error = %v", err)
	}
	service := agent.NewService(sqlite.NewAgentStore(db, ids), registry, ids, clock)
	return service, principal, db
}

func TestWorkerExecutesQueuedRun(t *testing.T) {
	service, principal, _ := newTestAgentService(t)
	ctx := context.Background()
	run, err := service.Submit(ctx, agent.SubmitRequest{
		AgentKey:  "demo",
		Input:     json.RawMessage(`{"text":"hello"}`),
		Initiator: principal.Actor,
		RequestID: "req-1",
	})
	if err != nil {
		t.Fatalf("Submit() error = %v", err)
	}
	executor := &fakeExecutor{result: runtime.Result{
		Output: json.RawMessage(`{"value":"ok"}`),
		Steps: []agent.Step{{
			RunID:   run.ID,
			Kind:    agent.StepKindToolCall,
			Payload: json.RawMessage(`{"content":"submit"}`),
		}},
	}}
	agentWorker, err := worker.New(worker.Options{
		Agents:       service,
		Executor:     executor,
		Principal:    fixedPrincipalResolver{principal: principal},
		Scopes:       fixedScopeResolver{},
		Clock:        platform.SystemClock{},
		IDs:          platform.NewULIDGenerator(),
		PollInterval: 5 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("worker.New() error = %v", err)
	}
	workerCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- agentWorker.Run(workerCtx)
	}()

	stored := waitForStatus(t, service, run, agent.StatusSucceeded)
	if string(stored.Output) != `{"value":"ok"}` {
		t.Fatalf("output = %s, want the executor output", stored.Output)
	}
	if stored.EndedAt == nil {
		t.Fatal("completed run must record the end time")
	}
	steps, err := service.ListSteps(ctx, run.ID)
	if err != nil {
		t.Fatalf("ListSteps() error = %v", err)
	}
	if len(steps) != 1 || steps[0].SequenceNo != 1 {
		t.Fatalf("steps = %+v, want one ordered step", steps)
	}
	cancel()
	<-done
}

func TestWorkerFailsRunWithStableErrorCode(t *testing.T) {
	service, principal, _ := newTestAgentService(t)
	ctx := context.Background()
	run, err := service.Submit(ctx, agent.SubmitRequest{
		AgentKey:  "demo",
		Input:     json.RawMessage(`{"text":"hello"}`),
		Initiator: principal.Actor,
		RequestID: "req-2",
	})
	if err != nil {
		t.Fatalf("Submit() error = %v", err)
	}
	executor := &fakeExecutor{err: &runtime.Error{Code: runtime.ErrorCodeModelUnconfigured, Message: "no model"}}
	agentWorker, err := worker.New(worker.Options{
		Agents:       service,
		Executor:     executor,
		Principal:    fixedPrincipalResolver{principal: principal},
		Scopes:       fixedScopeResolver{},
		Clock:        platform.SystemClock{},
		IDs:          platform.NewULIDGenerator(),
		PollInterval: 5 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("worker.New() error = %v", err)
	}
	workerCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- agentWorker.Run(workerCtx)
	}()

	stored := waitForStatus(t, service, run, agent.StatusFailed)
	if stored.ErrorCode == nil || *stored.ErrorCode != runtime.ErrorCodeModelUnconfigured {
		t.Fatalf("error code = %v, want %s", stored.ErrorCode, runtime.ErrorCodeModelUnconfigured)
	}
	cancel()
	<-done
}

func waitForStatus(t *testing.T, service *agent.Service, run agent.Run, status agent.Status) agent.Run {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		stored, err := service.Get(context.Background(), run.ID)
		if err == nil && stored.Status == status {
			return stored
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("run %s did not reach status %s", run.ID, status)
	return agent.Run{}
}
