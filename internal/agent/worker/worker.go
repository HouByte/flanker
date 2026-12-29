// Package worker executes queued agent runs outside the request transaction.
//
// The worker claims one queued run with a conditional update, executes it
// through the agent runtime, and writes the result back. Model calls never run
// inside the capability gateway transaction, and a crashed worker never
// replays a model call: abandoned runs are marked failed instead.
package worker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/HouByte/flanker/internal/agent"
	"github.com/HouByte/flanker/internal/agent/runtime"
	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
)

const (
	// DefaultPollInterval is the default queue scan cadence.
	DefaultPollInterval = 200 * time.Millisecond
	// DefaultStaleAfter is the age after which an abandoned run is failed.
	DefaultStaleAfter = 30 * time.Minute
	// ErrorCodeInitiatorUnavailable marks a run whose initiator cannot be resolved.
	ErrorCodeInitiatorUnavailable = "agent_initiator_unavailable"
)

// PrincipalResolver returns the principal that started a run.
type PrincipalResolver interface {
	Principal(ctx context.Context, initiator identity.Actor) (identity.Principal, error)
}

// ScopeResolver returns the current scopes of a principal.
type ScopeResolver interface {
	Scopes(ctx context.Context, principal identity.Principal) ([]capability.Scope, error)
}

// DefinitionResolver resolves the executable definition for a persisted run.
type DefinitionResolver interface {
	Resolve(ctx context.Context, run agent.Run) (agent.Definition, error)
}

// Options configures the agent worker.
type Options struct {
	Agents       *agent.Service
	Executor     runtime.Executor
	Definitions  DefinitionResolver
	Principal    PrincipalResolver
	Scopes       ScopeResolver
	Clock        platform.Clock
	IDs          platform.Generator
	Logger       *slog.Logger
	PollInterval time.Duration
	StaleAfter   time.Duration
	StartupStale bool
}

// Worker executes queued agent runs.
type Worker struct {
	agents       *agent.Service
	executor     runtime.Executor
	definitions  DefinitionResolver
	principal    PrincipalResolver
	scopes       ScopeResolver
	clock        platform.Clock
	ids          platform.Generator
	logger       *slog.Logger
	pollInterval time.Duration
	staleAfter   time.Duration
}

// New creates an agent worker.
func New(options Options) (*Worker, error) {
	if options.Agents == nil {
		return nil, errors.New("agent service is required")
	}
	if options.Executor == nil {
		return nil, errors.New("agent executor is required")
	}
	if options.Clock == nil {
		options.Clock = platform.SystemClock{}
	}
	if options.IDs == nil {
		options.IDs = platform.NewULIDGenerator()
	}
	if options.Logger == nil {
		options.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if options.PollInterval <= 0 {
		options.PollInterval = DefaultPollInterval
	}
	if options.StaleAfter <= 0 {
		options.StaleAfter = DefaultStaleAfter
	}
	return &Worker{
		agents:       options.Agents,
		executor:     options.Executor,
		definitions:  options.Definitions,
		principal:    options.Principal,
		scopes:       options.Scopes,
		clock:        options.Clock,
		ids:          options.IDs,
		logger:       options.Logger,
		pollInterval: options.PollInterval,
		staleAfter:   options.StaleAfter,
	}, nil
}

// Run scans the queue until the context is canceled.
func (w *Worker) Run(ctx context.Context) error {
	if w == nil {
		return errors.New("worker is nil")
	}
	if failed, err := w.FailAbandonedRuns(ctx); err != nil {
		w.logger.Error("abandoned agent runs were not marked failed", "error", err)
	} else if failed > 0 {
		w.logger.Warn("abandoned agent runs were marked failed", "count", failed)
	}
	ticker := time.NewTicker(w.pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
		for {
			processed, err := w.processOne(ctx)
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				w.logger.Error("agent run failed", "error", err)
				break
			}
			if !processed {
				break
			}
		}
	}
}

// FailAbandonedRuns marks runs left behind by a crashed worker as failed.
func (w *Worker) FailAbandonedRuns(ctx context.Context) (int64, error) {
	if w == nil || w.agents == nil {
		return 0, errors.New("worker is not configured")
	}
	staleBefore := platform.NormalizeTime(w.clock.Now()).Add(-w.staleAfter)
	return w.agents.FailStaleRuns(ctx, staleBefore)
}

func (w *Worker) processOne(ctx context.Context) (bool, error) {
	claimToken, err := w.ids.NewID()
	if err != nil {
		return false, fmt.Errorf("generate agent claim token: %w", err)
	}
	run, claimed, err := w.agents.Claim(ctx, claimToken.String())
	if err != nil {
		return false, fmt.Errorf("claim agent run: %w", err)
	}
	if !claimed {
		return false, nil
	}

	definition, err := w.resolveDefinition(ctx, run)
	if err != nil {
		code := agent.ErrorCodeExecutionFailed
		if errors.Is(err, platform.ErrNotFound) {
			code = agent.ErrorCodeUnknownAgent
		}
		w.logger.Error("agent definition could not be resolved", "run_id", run.ID.String(), "error", err)
		return true, w.failRun(ctx, run, claimToken.String(), code)
	}
	principal, err := w.resolvePrincipal(ctx, run)
	if err != nil {
		return true, w.failRun(ctx, run, claimToken.String(), ErrorCodeInitiatorUnavailable)
	}
	scopes, err := w.resolveScopes(ctx, principal)
	if err != nil {
		return true, w.failRun(ctx, run, claimToken.String(), ErrorCodeInitiatorUnavailable)
	}

	result, err := w.executor.Execute(ctx, runtime.Request{
		Run:        run,
		Definition: definition,
		Principal:  principal,
		Scopes:     scopes,
	})
	if err != nil {
		code, _ := classify(err)
		w.logger.Error("agent execution failed", "run_id", run.ID.String(), "code", code, "error", err)
		return true, w.failRun(ctx, run, claimToken.String(), code)
	}

	if err := w.appendSteps(ctx, run, result.Steps); err != nil {
		w.logger.Error("agent run steps were not stored", "run_id", run.ID.String(), "error", err)
	}
	usage, err := w.agents.UsageForRun(ctx, run.ID)
	if err != nil {
		w.logger.Error("agent run usage was not resolved", "run_id", run.ID.String(), "error", err)
		usage = result.Usage
	}
	event, err := w.runEvent(run, agent.StatusSucceeded, nil, usage)
	if err != nil {
		return true, err
	}
	if _, err := w.agents.Succeed(ctx, agent.CompleteRunParams{
		RunID:          run.ID,
		ClaimToken:     claimToken.String(),
		Status:         agent.StatusSucceeded,
		Output:         result.Output,
		Usage:          usage,
		ModelBindingID: result.ModelBindingID,
		Event:          event,
		Now:            platform.NormalizeTime(w.clock.Now()),
	}); err != nil {
		return true, fmt.Errorf("complete agent run: %w", err)
	}
	return true, nil
}

func (w *Worker) failRun(ctx context.Context, run agent.Run, claimToken, code string) error {
	event, err := w.runEvent(run, agent.StatusFailed, &code, agent.Usage{})
	if err != nil {
		return err
	}
	if _, err := w.agents.Fail(ctx, agent.CompleteRunParams{
		RunID:      run.ID,
		ClaimToken: claimToken,
		Status:     agent.StatusFailed,
		ErrorCode:  &code,
		Event:      event,
		Now:        platform.NormalizeTime(w.clock.Now()),
	}); err != nil {
		return fmt.Errorf("fail agent run: %w", err)
	}
	return nil
}

func (w *Worker) runEvent(run agent.Run, status agent.Status, errorCode *string, usage agent.Usage) (outbox.Event, error) {
	eventID, err := w.ids.NewID()
	if err != nil {
		return outbox.Event{}, fmt.Errorf("generate agent run event ID: %w", err)
	}
	payload := outbox.AgentRunEventPayload{
		RunID:     run.ID.String(),
		AgentKey:  run.AgentKey,
		SessionID: optionalIDString(run.SessionID),
		Status:    string(status),
		ErrorCode: errorCode,
		Revision:  run.Revision,
	}
	if usage.TotalTokens > 0 || usage.InputTokens > 0 || usage.OutputTokens > 0 {
		payload.Usage = &outbox.AgentRunUsage{
			InputTokens:  usage.InputTokens,
			OutputTokens: usage.OutputTokens,
			TotalTokens:  usage.TotalTokens,
		}
	}
	event, err := outbox.NewEvent(
		eventID,
		topicFor(status),
		outbox.AggregateAgentRun,
		run.ID.String(),
		payload,
		platform.NormalizeTime(w.clock.Now()),
	)
	if err != nil {
		return outbox.Event{}, fmt.Errorf("build agent run event: %w", err)
	}
	return event, nil
}

func (w *Worker) appendSteps(ctx context.Context, run agent.Run, steps []agent.Step) error {
	for index, step := range steps {
		step.SequenceNo = index + 1
		if _, err := w.agents.AppendStep(ctx, step); err != nil {
			return err
		}
	}
	return nil
}

func (w *Worker) resolvePrincipal(ctx context.Context, run agent.Run) (identity.Principal, error) {
	if w.principal == nil {
		return identity.Principal{}, errors.New("principal resolver is not configured")
	}
	return w.principal.Principal(ctx, identity.Actor{
		Type: identity.ActorType(run.InitiatorType),
		ID:   run.InitiatorID,
	})
}

func (w *Worker) resolveScopes(ctx context.Context, principal identity.Principal) ([]capability.Scope, error) {
	if w.scopes == nil {
		return nil, errors.New("scope resolver is not configured")
	}
	return w.scopes.Scopes(ctx, principal)
}

func (w *Worker) resolveDefinition(ctx context.Context, run agent.Run) (agent.Definition, error) {
	if w.definitions != nil {
		definition, err := w.definitions.Resolve(ctx, run)
		if err == nil {
			return definition, nil
		}
		if !errors.Is(err, platform.ErrNotFound) {
			return agent.Definition{}, err
		}
	}
	if registry := w.agents.Definitions(); registry != nil {
		if definition, ok := registry.Get(run.AgentKey); ok {
			return definition, nil
		}
	}
	return agent.Definition{}, platform.ErrNotFound
}

func optionalIDString(id *platform.ID) string {
	if id == nil {
		return ""
	}
	return id.String()
}

func topicFor(status agent.Status) string {
	if status == agent.StatusSucceeded {
		return outbox.TopicAgentRunSucceeded
	}
	return outbox.TopicAgentRunFailed
}

func classify(err error) (string, string) {
	var executionErr *runtime.Error
	if errors.As(err, &executionErr) {
		return executionErr.Code, executionErr.Message
	}
	return agent.ErrorCodeExecutionFailed, "agent execution failed"
}
