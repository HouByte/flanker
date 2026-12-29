package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
)

// Stable run error codes surfaced to clients.
const (
	// ErrorCodeInterrupted marks a run whose worker stopped before completion.
	ErrorCodeInterrupted = "agent_run_interrupted"
	// ErrorCodeUnknownAgent marks a run submitted for an unregistered agent.
	ErrorCodeUnknownAgent = "agent_unknown"
	// ErrorCodeExecutionFailed marks a run that failed for an unclassified reason.
	ErrorCodeExecutionFailed = "agent_execution_failed"
)

// SubmitRequest describes one queued agent execution.
type SubmitRequest struct {
	AgentKey       string
	Input          json.RawMessage
	ModelBindingID *platform.ID
	SessionID      *platform.ID
	PromptDigest   string
	Initiator      identity.Actor
	RequestID      string
}

// Service owns the agent run lifecycle and delegates persistence to a repository.
type Service struct {
	repo        Repository
	definitions *Registry
	ids         platform.Generator
	clock       platform.Clock
}

// NewService creates an agent service over a repository and definition registry.
func NewService(repo Repository, definitions *Registry, ids platform.Generator, clock platform.Clock) *Service {
	if ids == nil {
		ids = platform.NewULIDGenerator()
	}
	if clock == nil {
		clock = platform.SystemClock{}
	}
	return &Service{repo: repo, definitions: definitions, ids: ids, clock: clock}
}

// Definitions returns the definition registry owned by the service.
func (s *Service) Definitions() *Registry {
	if s == nil {
		return nil
	}
	return s.definitions
}

// Submit validates the request and queues one agent run.
func (s *Service) Submit(ctx context.Context, request SubmitRequest) (Run, error) {
	if s == nil || s.repo == nil {
		return Run{}, errors.New("agent service is not configured")
	}
	definition, ok := s.definitions.Get(request.AgentKey)
	if !ok {
		return Run{}, platform.NewValidation("agent_key", ErrorCodeUnknownAgent, "agent is not available")
	}
	if len(request.Input) == 0 {
		request.Input = json.RawMessage(`{}`)
	}
	if !json.Valid(request.Input) {
		return Run{}, platform.NewValidation("input", "invalid", "input must be valid JSON")
	}
	if request.SessionID != nil && !request.SessionID.Valid() {
		return Run{}, platform.NewValidation("session_id", "invalid", "session ID must be a canonical ULID")
	}
	promptDigest := definition.PromptDigest
	if value := strings.TrimSpace(request.PromptDigest); value != "" {
		promptDigest = value
	}
	runID, err := s.ids.NewID()
	if err != nil {
		return Run{}, platform.NewValidation("run_id", "unavailable", "run ID could not be generated")
	}
	eventID, err := s.ids.NewID()
	if err != nil {
		return Run{}, platform.NewValidation("event_id", "unavailable", "event ID could not be generated")
	}
	now := platform.NormalizeTime(s.clock.Now())
	run := Run{
		ID:             runID,
		AgentKey:       definition.Key,
		AgentVersion:   definition.Version,
		PromptVersion:  definition.Version,
		PromptDigest:   promptDigest,
		InvocationKind: InvocationOneShot,
		SessionID:      request.SessionID,
		InitiatorType:  string(request.Initiator.Type),
		InitiatorID:    request.Initiator.ID,
		Status:         StatusQueued,
		Input:          append(json.RawMessage(nil), request.Input...),
		ModelBindingID: request.ModelBindingID,
		RequestID:      request.RequestID,
		Attempt:        0,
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
			RunID:     run.ID.String(),
			AgentKey:  run.AgentKey,
			SessionID: optionalIDString(run.SessionID),
			Status:    string(run.Status),
			Revision:  run.Revision,
		},
		now,
	)
	if err != nil {
		return Run{}, fmt.Errorf("build agent run event: %w", err)
	}
	return s.repo.CreateRun(ctx, run, event)
}

// Get returns one run.
func (s *Service) Get(ctx context.Context, runID platform.ID) (Run, error) {
	if s == nil || s.repo == nil {
		return Run{}, errors.New("agent service is not configured")
	}
	return s.repo.GetRun(ctx, runID)
}

// ListBySession returns every run attached to one session in creation order.
func (s *Service) ListBySession(ctx context.Context, sessionID platform.ID) ([]Run, error) {
	if s == nil || s.repo == nil {
		return nil, errors.New("agent service is not configured")
	}
	if !sessionID.Valid() {
		return nil, platform.NewValidation("session_id", "invalid", "session ID must be a canonical ULID")
	}
	return s.repo.ListRunsBySession(ctx, sessionID)
}

// Claim takes the next queued run and marks it running.
func (s *Service) Claim(ctx context.Context, claimToken string) (Run, bool, error) {
	if s == nil || s.repo == nil {
		return Run{}, false, errors.New("agent service is not configured")
	}
	if strings.TrimSpace(claimToken) == "" {
		return Run{}, false, errors.New("claim token is required")
	}
	now := platform.NormalizeTime(s.clock.Now())
	return s.repo.ClaimRun(ctx, claimToken, now)
}

// Succeed persists the validated output of one claimed run.
func (s *Service) Succeed(ctx context.Context, params CompleteRunParams) (Run, error) {
	if params.Status != StatusSucceeded {
		return Run{}, errors.New("succeed requires the succeeded status")
	}
	return s.complete(ctx, params)
}

// Fail persists the error state of one claimed run.
func (s *Service) Fail(ctx context.Context, params CompleteRunParams) (Run, error) {
	if params.Status != StatusFailed {
		return Run{}, errors.New("fail requires the failed status")
	}
	if params.ErrorCode == nil || strings.TrimSpace(*params.ErrorCode) == "" {
		return Run{}, errors.New("fail requires an error code")
	}
	return s.complete(ctx, params)
}

func (s *Service) complete(ctx context.Context, params CompleteRunParams) (Run, error) {
	if s == nil || s.repo == nil {
		return Run{}, errors.New("agent service is not configured")
	}
	if !params.RunID.Valid() {
		return Run{}, platform.NewValidation("run_id", "invalid", "run ID is required")
	}
	if params.Now.IsZero() {
		params.Now = platform.NormalizeTime(s.clock.Now())
	}
	if params.Status == StatusSucceeded && len(params.Output) == 0 {
		return Run{}, errors.New("succeed requires a structured output")
	}
	return s.repo.CompleteRun(ctx, params)
}

// AppendStep records one run step.
func (s *Service) AppendStep(ctx context.Context, step Step) (Step, error) {
	if s == nil || s.repo == nil {
		return Step{}, errors.New("agent service is not configured")
	}
	if !step.RunID.Valid() {
		return Step{}, platform.NewValidation("run_id", "invalid", "run ID is required")
	}
	if step.ID == "" {
		id, err := s.ids.NewID()
		if err != nil {
			return Step{}, platform.NewValidation("step_id", "unavailable", "step ID could not be generated")
		}
		step.ID = id
	}
	if step.CreatedAt.IsZero() {
		step.CreatedAt = platform.NormalizeTime(s.clock.Now())
	}
	if len(step.Payload) == 0 {
		step.Payload = json.RawMessage(`{}`)
	}
	if !json.Valid(step.Payload) {
		return Step{}, platform.NewValidation("payload", "invalid", "step payload must be valid JSON")
	}
	return s.repo.AppendStep(ctx, step)
}

// ListSteps returns the recorded steps of one run.
func (s *Service) ListSteps(ctx context.Context, runID platform.ID) ([]Step, error) {
	if s == nil || s.repo == nil {
		return nil, errors.New("agent service is not configured")
	}
	return s.repo.ListSteps(ctx, runID)
}

// UsageForRun returns the aggregated model usage recorded for one run.
func (s *Service) UsageForRun(ctx context.Context, runID platform.ID) (Usage, error) {
	if s == nil || s.repo == nil {
		return Usage{}, errors.New("agent service is not configured")
	}
	return s.repo.UsageForRun(ctx, runID)
}

// FailStaleRuns marks runs abandoned by a crashed worker as failed.
func (s *Service) FailStaleRuns(ctx context.Context, staleBefore time.Time) (int64, error) {
	if s == nil || s.repo == nil {
		return 0, errors.New("agent service is not configured")
	}
	now := platform.NormalizeTime(s.clock.Now())
	return s.repo.FailStaleRuns(ctx, staleBefore, now)
}

func optionalIDString(id *platform.ID) string {
	if id == nil {
		return ""
	}
	return id.String()
}
