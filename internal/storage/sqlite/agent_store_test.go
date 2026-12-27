package sqlite

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/agent"
	"github.com/HouByte/flanker/internal/model"
	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/secret"
)

func newAgentRun(t *testing.T, env *testEnv, status agent.Status) (agent.Run, outbox.Event) {
	t.Helper()
	runID, err := env.ids.NewID()
	if err != nil {
		t.Fatalf("generate run ID: %v", err)
	}
	eventID, err := env.ids.NewID()
	if err != nil {
		t.Fatalf("generate event ID: %v", err)
	}
	now := env.clock.Now()
	run := agent.Run{
		ID:             runID,
		AgentKey:       "translation",
		AgentVersion:   1,
		PromptVersion:  1,
		PromptDigest:   "digest",
		InvocationKind: agent.InvocationOneShot,
		InitiatorType:  "user",
		InitiatorID:    env.principal.Actor.ID,
		Status:         status,
		Input:          json.RawMessage(`{"source_lang":"auto"}`),
		RequestID:      "req-1",
		CreatedAt:      now,
		UpdatedAt:      now,
		Revision:       platform.InitialRevision,
	}
	event, err := outbox.NewEvent(
		eventID,
		outbox.TopicAgentRunQueued,
		outbox.AggregateAgentRun,
		run.ID.String(),
		outbox.AgentRunEventPayload{
			RunID:    run.ID.String(),
			AgentKey: run.AgentKey,
			Status:   string(run.Status),
			Revision: run.Revision,
		},
		now,
	)
	if err != nil {
		t.Fatalf("build outbox event: %v", err)
	}
	return run, event
}

func TestAgentRunIsClaimedAndCompleted(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	store := NewAgentStore(env.db, env.ids)

	run, event := newAgentRun(t, env, agent.StatusQueued)
	created, err := store.CreateRun(ctx, run, event)
	if err != nil {
		t.Fatalf("CreateRun() error = %v", err)
	}
	if created.Status != agent.StatusQueued {
		t.Fatalf("status = %q, want queued", created.Status)
	}

	claimed, ok, err := store.ClaimRun(ctx, "claim-1", env.clock.Now())
	if err != nil {
		t.Fatalf("ClaimRun() error = %v", err)
	}
	if !ok {
		t.Fatal("ClaimRun() must claim the queued run")
	}
	if claimed.Status != agent.StatusRunning {
		t.Fatalf("status = %q, want running", claimed.Status)
	}
	if claimed.ClaimToken == nil || *claimed.ClaimToken != "claim-1" {
		t.Fatalf("claim token = %v, want claim-1", claimed.ClaimToken)
	}
	if claimed.Attempt != 1 {
		t.Fatalf("attempt = %d, want 1", claimed.Attempt)
	}

	_, ok, err = store.ClaimRun(ctx, "claim-2", env.clock.Now())
	if err != nil {
		t.Fatalf("ClaimRun(second) error = %v", err)
	}
	if ok {
		t.Fatal("ClaimRun() must not claim a running run twice")
	}

	_, err = store.CompleteRun(ctx, agent.CompleteRunParams{
		RunID:      run.ID,
		ClaimToken: "claim-2",
		Status:     agent.StatusSucceeded,
		Output:     json.RawMessage(`{"segments":[]}`),
		Now:        env.clock.Now(),
	})
	if err == nil {
		t.Fatal("CompleteRun() must reject a run claimed by another worker")
	}

	eventID, err := env.ids.NewID()
	if err != nil {
		t.Fatalf("generate event ID: %v", err)
	}
	successEvent, err := outbox.NewEvent(
		eventID,
		outbox.TopicAgentRunSucceeded,
		outbox.AggregateAgentRun,
		run.ID.String(),
		outbox.AgentRunEventPayload{
			RunID:    run.ID.String(),
			AgentKey: run.AgentKey,
			Status:   string(agent.StatusSucceeded),
			Revision: run.Revision,
		},
		env.clock.Now(),
	)
	if err != nil {
		t.Fatalf("build outbox event: %v", err)
	}
	completed, err := store.CompleteRun(ctx, agent.CompleteRunParams{
		RunID:      run.ID,
		ClaimToken: "claim-1",
		Status:     agent.StatusSucceeded,
		Output:     json.RawMessage(`{"segments":[]}`),
		Usage:      agent.Usage{InputTokens: 10, OutputTokens: 5, TotalTokens: 15},
		Event:      successEvent,
		Now:        env.clock.Now(),
	})
	if err != nil {
		t.Fatalf("CompleteRun() error = %v", err)
	}
	if completed.Status != agent.StatusSucceeded {
		t.Fatalf("status = %q, want succeeded", completed.Status)
	}
	if completed.EndedAt == nil {
		t.Fatal("completed run must record the end time")
	}
	if completed.Usage.TotalTokens != 15 {
		t.Fatalf("usage = %+v, want 15 total tokens", completed.Usage)
	}

	events := queryInt(t, env, `SELECT count(*) FROM outbox_events WHERE aggregate_type = 'agent_run' AND aggregate_id = ?`, run.ID.String())
	if events != 2 {
		t.Fatalf("agent run events = %d, want 2", events)
	}
}

func TestAgentRunStepsAreOrdered(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	store := NewAgentStore(env.db, env.ids)
	run, event := newAgentRun(t, env, agent.StatusQueued)
	if _, err := store.CreateRun(ctx, run, event); err != nil {
		t.Fatalf("CreateRun() error = %v", err)
	}
	for index := 1; index <= 2; index++ {
		stepID, err := env.ids.NewID()
		if err != nil {
			t.Fatalf("generate step ID: %v", err)
		}
		if _, err := store.AppendStep(ctx, agent.Step{
			ID:         stepID,
			RunID:      run.ID,
			SequenceNo: index,
			Kind:       agent.StepKindToolCall,
			Payload:    json.RawMessage(`{"content":"call"}`),
			CreatedAt:  env.clock.Now(),
		}); err != nil {
			t.Fatalf("AppendStep() error = %v", err)
		}
	}
	steps, err := store.ListSteps(ctx, run.ID)
	if err != nil {
		t.Fatalf("ListSteps() error = %v", err)
	}
	if len(steps) != 2 {
		t.Fatalf("steps = %d, want 2", len(steps))
	}
	if steps[0].SequenceNo != 1 || steps[1].SequenceNo != 2 {
		t.Fatalf("step order = %d,%d, want 1,2", steps[0].SequenceNo, steps[1].SequenceNo)
	}
}

func TestAgentRunUsageIsAggregated(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	store := NewAgentStore(env.db, env.ids)
	modelStore := NewModelStore(env.db, env.ids)
	run, event := newAgentRun(t, env, agent.StatusQueued)
	if _, err := store.CreateRun(ctx, run, event); err != nil {
		t.Fatalf("CreateRun() error = %v", err)
	}

	modelService := model.NewService(modelStore, secret.NewMemoryStore(), env.ids, env.clock)
	connection, err := modelService.CreateConnection(ctx, model.CreateConnectionInput{
		ProviderKey: "kimi",
		VariantKey:  "cn",
		APIKey:      "sk-test",
	})
	if err != nil {
		t.Fatalf("CreateConnection() error = %v", err)
	}
	bindings, err := modelService.UpdateModels(ctx, model.UpdateModelsInput{
		ConnectionID:     connection.ID,
		ExpectedRevision: connection.Revision,
		Models: []model.BindingInput{{
			RemoteModelID: "kimi-k2",
			DisplayName:   "Kimi K2",
		}},
	})
	if err != nil {
		t.Fatalf("UpdateModels() error = %v", err)
	}
	if len(bindings) != 1 {
		t.Fatalf("bindings = %d, want 1", len(bindings))
	}
	usageID, err := env.ids.NewID()
	if err != nil {
		t.Fatalf("generate usage ID: %v", err)
	}
	if _, err := modelStore.RecordUsage(ctx, model.ModelUsage{
		ID:               usageID,
		ConnectionID:     connection.ID,
		BindingID:        bindings[0].ID,
		AgentRunID:       &run.ID,
		PromptTokens:     12,
		CompletionTokens: 8,
		TotalTokens:      20,
		RecordedAt:       env.clock.Now(),
	}); err != nil {
		t.Fatalf("RecordUsage() error = %v", err)
	}

	usage, err := store.UsageForRun(ctx, run.ID)
	if err != nil {
		t.Fatalf("UsageForRun() error = %v", err)
	}
	if usage.InputTokens != 12 || usage.OutputTokens != 8 || usage.TotalTokens != 20 {
		t.Fatalf("usage = %+v, want 12/8/20", usage)
	}
}

func TestStaleRunningRunsAreFailed(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	store := NewAgentStore(env.db, env.ids)
	run, event := newAgentRun(t, env, agent.StatusQueued)
	if _, err := store.CreateRun(ctx, run, event); err != nil {
		t.Fatalf("CreateRun() error = %v", err)
	}
	claimed, ok, err := store.ClaimRun(ctx, "claim-1", env.clock.Now())
	if err != nil || !ok {
		t.Fatalf("ClaimRun() ok = %v, error = %v", ok, err)
	}
	failed, err := store.FailStaleRuns(ctx, env.clock.Now().Add(time.Minute), env.clock.Now())
	if err != nil {
		t.Fatalf("FailStaleRuns() error = %v", err)
	}
	if failed != 1 {
		t.Fatalf("failed runs = %d, want 1", failed)
	}
	stored, err := store.GetRun(ctx, claimed.ID)
	if err != nil {
		t.Fatalf("GetRun() error = %v", err)
	}
	if stored.Status != agent.StatusFailed {
		t.Fatalf("status = %q, want failed", stored.Status)
	}
	if stored.ErrorCode == nil || *stored.ErrorCode != agent.ErrorCodeInterrupted {
		t.Fatalf("error code = %v, want %s", stored.ErrorCode, agent.ErrorCodeInterrupted)
	}
}
