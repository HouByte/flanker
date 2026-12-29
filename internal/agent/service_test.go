package agent_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/agent"
	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
)

type fakeRepository struct {
	runs  map[string]agent.Run
	steps []agent.Step
	usage agent.Usage
}

func newFakeRepository() *fakeRepository {
	return &fakeRepository{runs: map[string]agent.Run{}}
}

func (r *fakeRepository) CreateRun(_ context.Context, run agent.Run, _ outbox.Event) (agent.Run, error) {
	r.runs[run.ID.String()] = run
	return run, nil
}

func (r *fakeRepository) GetRun(_ context.Context, runID platform.ID) (agent.Run, error) {
	run, ok := r.runs[runID.String()]
	if !ok {
		return agent.Run{}, platform.ErrNotFound
	}
	return run, nil
}

func (r *fakeRepository) ListRunsBySession(_ context.Context, sessionID platform.ID) ([]agent.Run, error) {
	runs := make([]agent.Run, 0)
	for _, run := range r.runs {
		if run.SessionID != nil && *run.SessionID == sessionID {
			runs = append(runs, run)
		}
	}
	return runs, nil
}

func (r *fakeRepository) ClaimRun(context.Context, string, time.Time) (agent.Run, bool, error) {
	return agent.Run{}, false, nil
}

func (r *fakeRepository) CompleteRun(context.Context, agent.CompleteRunParams) (agent.Run, error) {
	return agent.Run{}, nil
}

func (r *fakeRepository) AppendStep(_ context.Context, step agent.Step) (agent.Step, error) {
	r.steps = append(r.steps, step)
	return step, nil
}

func (r *fakeRepository) ListSteps(context.Context, platform.ID) ([]agent.Step, error) {
	return r.steps, nil
}

func (r *fakeRepository) FailStaleRuns(context.Context, time.Time, time.Time) (int64, error) {
	return 0, nil
}

func (r *fakeRepository) UsageForRun(context.Context, platform.ID) (agent.Usage, error) {
	return r.usage, nil
}

func testDefinition(t *testing.T) agent.Definition {
	t.Helper()
	definition := agent.Definition{
		Key:          "demo",
		Version:      1,
		Kind:         agent.KindBuiltin,
		Description:  "demo agent",
		SystemPrompt: "system prompt",
		OutputSchema: json.RawMessage(`{"type":"object"}`),
		PromptDigest: "digest",
		ModelPolicy:  agent.ModelPolicy{Slot: "quick"},
	}
	if err := definition.Validate(); err != nil {
		t.Fatalf("definition.Validate() error = %v", err)
	}
	return definition
}

func TestSubmitQueuesRunWithPromptVersion(t *testing.T) {
	registry, err := agent.NewRegistry(testDefinition(t))
	if err != nil {
		t.Fatalf("NewRegistry() error = %v", err)
	}
	repo := newFakeRepository()
	service := agent.NewService(repo, registry, platform.NewULIDGenerator(), platform.SystemClock{})

	run, err := service.Submit(context.Background(), agent.SubmitRequest{
		AgentKey:  "demo",
		Input:     json.RawMessage(`{"text":"hello"}`),
		Initiator: identity.Actor{Type: identity.ActorUser, ID: "user-1"},
		RequestID: "req-1",
	})
	if err != nil {
		t.Fatalf("Submit() error = %v", err)
	}
	if run.Status != agent.StatusQueued {
		t.Fatalf("status = %q, want queued", run.Status)
	}
	if run.PromptVersion != 1 || run.PromptDigest != "digest" {
		t.Fatalf("prompt reference = %d/%q, want 1/digest", run.PromptVersion, run.PromptDigest)
	}
	if run.InvocationKind != agent.InvocationOneShot {
		t.Fatalf("invocation kind = %q, want one_shot", run.InvocationKind)
	}
	if run.InitiatorID != "user-1" {
		t.Fatalf("initiator = %q, want user-1", run.InitiatorID)
	}
}

func TestSubmitRejectsUnknownAgent(t *testing.T) {
	registry, err := agent.NewRegistry(testDefinition(t))
	if err != nil {
		t.Fatalf("NewRegistry() error = %v", err)
	}
	service := agent.NewService(newFakeRepository(), registry, platform.NewULIDGenerator(), platform.SystemClock{})
	_, err = service.Submit(context.Background(), agent.SubmitRequest{
		AgentKey: "missing",
	})
	if err == nil {
		t.Fatal("Submit() must reject an unknown agent key")
	}
	var validationErr *platform.ValidationError
	if !errors.As(err, &validationErr) || validationErr.Code != agent.ErrorCodeUnknownAgent {
		t.Fatalf("error = %v, want the unknown agent validation code", err)
	}
}

func TestRunStatusTransitions(t *testing.T) {
	allowed := map[agent.Status][]agent.Status{
		agent.StatusQueued:    {agent.StatusRunning, agent.StatusCanceled},
		agent.StatusRunning:   {agent.StatusSucceeded, agent.StatusFailed},
		agent.StatusSucceeded: nil,
		agent.StatusFailed:    nil,
		agent.StatusCanceled:  nil,
	}
	for from, targets := range allowed {
		for _, to := range []agent.Status{
			agent.StatusQueued, agent.StatusRunning, agent.StatusSucceeded, agent.StatusFailed, agent.StatusCanceled,
		} {
			want := false
			for _, target := range targets {
				if target == to {
					want = true
				}
			}
			if got := agent.CanTransition(from, to); got != want {
				t.Fatalf("CanTransition(%q, %q) = %v, want %v", from, to, got, want)
			}
		}
	}
}

func TestSubmitCarriesPortalSessionAndPromptDigest(t *testing.T) {
	registry, err := agent.NewRegistry(testDefinition(t))
	if err != nil {
		t.Fatalf("NewRegistry() error = %v", err)
	}
	service := agent.NewService(newFakeRepository(), registry, platform.NewULIDGenerator(), platform.SystemClock{})
	sessionID, err := platform.ParseID("01J00000000000000000000001")
	if err != nil {
		t.Fatalf("parse session ID: %v", err)
	}
	digest := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	run, err := service.Submit(context.Background(), agent.SubmitRequest{
		AgentKey:     "demo",
		Input:        json.RawMessage(`{"message":"hello"}`),
		SessionID:    &sessionID,
		PromptDigest: digest,
		Initiator:    identity.Actor{Type: identity.ActorUser, ID: "user-1"},
		RequestID:    "req-portal",
	})
	if err != nil {
		t.Fatalf("Submit() error = %v", err)
	}
	if run.SessionID == nil || *run.SessionID != sessionID || run.PromptDigest != digest {
		t.Fatalf("run session/digest = %v/%q", run.SessionID, run.PromptDigest)
	}
	runs, err := service.ListBySession(context.Background(), sessionID)
	if err != nil || len(runs) != 1 || runs[0].ID != run.ID {
		t.Fatalf("ListBySession() = %+v, %v", runs, err)
	}
}
