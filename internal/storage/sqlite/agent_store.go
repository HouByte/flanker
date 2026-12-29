package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/HouByte/flanker/internal/agent"
	"github.com/HouByte/flanker/internal/fault"
	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
)

const agentRunColumns = `
	a.id, a.agent_key, a.agent_version, a.prompt_version, a.prompt_digest,
	a.invocation_kind, a.session_id, a.initiator_type, a.initiator_id, a.status,
	a.input_json, a.output_json, a.usage_json, a.model_binding_id, a.error_code,
	a.request_id, a.claim_token, a.attempt, a.created_at_ms, a.started_at_ms,
	a.ended_at_ms, a.updated_at_ms, a.revision`

// AgentStore persists agent runs and their steps.
type AgentStore struct {
	db  *DB
	ids platform.Generator
}

// NewAgentStore creates the agent repository over one database.
func NewAgentStore(db *DB, ids platform.Generator) *AgentStore {
	if ids == nil {
		ids = platform.NewULIDGenerator()
	}
	return &AgentStore{db: db, ids: ids}
}

// CreateRun persists one queued run and its lifecycle event.
func (s *AgentStore) CreateRun(ctx context.Context, run agent.Run, event outbox.Event) (agent.Run, error) {
	if s == nil || s.db == nil {
		return agent.Run{}, platform.NewValidation("agent_store", "unconfigured", "database is required")
	}
	if !run.ID.Valid() {
		return agent.Run{}, platform.NewValidation("agent_run", "invalid", "run ID is required")
	}
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO agent_runs
			 (id, agent_key, agent_version, prompt_version, prompt_digest,
			  invocation_kind, session_id, initiator_type, initiator_id, status,
			  input_json, output_json, usage_json, model_binding_id, error_code,
			  request_id, claim_token, attempt, created_at_ms, started_at_ms,
			  ended_at_ms, updated_at_ms, revision)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, NULL, ?, NULL, ?, NULL, 0, ?, NULL, NULL, ?, ?)`,
			run.ID.String(),
			run.AgentKey,
			run.AgentVersion,
			run.PromptVersion,
			run.PromptDigest,
			string(run.InvocationKind),
			idArg(run.SessionID),
			run.InitiatorType,
			run.InitiatorID,
			string(run.Status),
			string(run.Input),
			idArg(run.ModelBindingID),
			run.RequestID,
			platform.UnixMillis(run.CreatedAt),
			platform.UnixMillis(run.UpdatedAt),
			run.Revision,
		); err != nil {
			return fault.Wrap(err, "insert agent run")
		}
		if _, err := insertOutboxTx(ctx, tx, event); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return agent.Run{}, err
	}
	return s.GetRun(ctx, run.ID)
}

// GetRun returns one run.
func (s *AgentStore) GetRun(ctx context.Context, runID platform.ID) (agent.Run, error) {
	if s == nil || s.db == nil {
		return agent.Run{}, platform.NewValidation("agent_store", "unconfigured", "database is required")
	}
	var run agent.Run
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		row := tx.QueryRowContext(
			ctx,
			`SELECT `+agentRunColumns+` FROM agent_runs a WHERE a.id = ?`,
			runID.String(),
		)
		parsed, err := scanAgentRun(row)
		if err != nil {
			return err
		}
		run = parsed
		return nil
	})
	if err != nil {
		return agent.Run{}, wrapNotFound(err, "agent run")
	}
	return run, nil
}

// ListRunsBySession returns every run linked to one session in creation order.
func (s *AgentStore) ListRunsBySession(ctx context.Context, sessionID platform.ID) ([]agent.Run, error) {
	if s == nil || s.db == nil {
		return nil, platform.NewValidation("agent_store", "unconfigured", "database is required")
	}
	if !sessionID.Valid() {
		return nil, platform.NewValidation("session_id", "invalid", "session ID must be a canonical ULID")
	}
	runs := []agent.Run{}
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(
			ctx,
			`SELECT `+agentRunColumns+`
			 FROM agent_runs a
			 WHERE a.session_id = ?
			 ORDER BY a.created_at_ms ASC, a.id ASC`,
			sessionID.String(),
		)
		if err != nil {
			return fault.Wrap(err, "query agent runs by session")
		}
		defer func() {
			_ = rows.Close()
		}()
		for rows.Next() {
			run, err := scanAgentRun(rows)
			if err != nil {
				return fault.Wrap(err, "scan agent run by session")
			}
			runs = append(runs, run)
		}
		if err := rows.Err(); err != nil {
			return fault.Wrap(err, "iterate agent runs by session")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return runs, nil
}

// ClaimRun takes the oldest queued run and marks it running.
func (s *AgentStore) ClaimRun(ctx context.Context, claimToken string, now time.Time) (agent.Run, bool, error) {
	if s == nil || s.db == nil {
		return agent.Run{}, false, platform.NewValidation("agent_store", "unconfigured", "database is required")
	}
	var claimedID string
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		var id string
		err := tx.QueryRowContext(
			ctx,
			`SELECT id FROM agent_runs
			 WHERE status = ?
			 ORDER BY created_at_ms ASC, id ASC
			 LIMIT 1`,
			string(agent.StatusQueued),
		).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fault.Wrap(err, "select queued agent run")
		}
		result, err := tx.ExecContext(
			ctx,
			`UPDATE agent_runs
			 SET status = ?, claim_token = ?, started_at_ms = ?, updated_at_ms = ?,
			     attempt = attempt + 1, revision = revision + 1
			 WHERE id = ? AND status = ?`,
			string(agent.StatusRunning),
			claimToken,
			platform.UnixMillis(now),
			platform.UnixMillis(now),
			id,
			string(agent.StatusQueued),
		)
		if err != nil {
			return fault.Wrap(err, "claim agent run")
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return fault.Wrap(err, "count claimed agent runs")
		}
		if affected == 0 {
			return nil
		}
		claimedID = id
		return nil
	})
	if err != nil {
		return agent.Run{}, false, err
	}
	if claimedID == "" {
		return agent.Run{}, false, nil
	}
	runID, err := platform.ParseID(claimedID)
	if err != nil {
		return agent.Run{}, false, fault.Wrap(err, "parse claimed agent run ID")
	}
	run, err := s.GetRun(ctx, runID)
	if err != nil {
		return agent.Run{}, false, err
	}
	return run, true, nil
}

// CompleteRun persists the terminal state of one claimed run and its event.
func (s *AgentStore) CompleteRun(ctx context.Context, params agent.CompleteRunParams) (agent.Run, error) {
	if s == nil || s.db == nil {
		return agent.Run{}, platform.NewValidation("agent_store", "unconfigured", "database is required")
	}
	if !params.RunID.Valid() {
		return agent.Run{}, platform.NewValidation("agent_run", "invalid", "run ID is required")
	}
	if !params.Status.Valid() || !params.Status.Terminal() {
		return agent.Run{}, platform.NewValidation("status", "invalid", "run status must be terminal")
	}
	usage, err := json.Marshal(params.Usage)
	if err != nil {
		return agent.Run{}, fault.Wrap(err, "encode agent run usage")
	}
	var output any
	if len(params.Output) > 0 {
		output = string(params.Output)
	}
	var binding any
	if params.ModelBindingID != nil {
		binding = params.ModelBindingID.String()
	}
	var errorCode any
	if params.ErrorCode != nil {
		errorCode = *params.ErrorCode
	}
	err = s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(
			ctx,
			`UPDATE agent_runs
			 SET status = ?, output_json = ?, usage_json = ?, model_binding_id = ?, error_code = ?,
			     ended_at_ms = ?, updated_at_ms = ?, revision = revision + 1
			 WHERE id = ? AND status = ? AND claim_token = ?`,
			string(params.Status),
			output,
			string(usage),
			binding,
			errorCode,
			platform.UnixMillis(params.Now),
			platform.UnixMillis(params.Now),
			params.RunID.String(),
			string(agent.StatusRunning),
			params.ClaimToken,
		)
		if err != nil {
			return fault.Wrap(err, "complete agent run")
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return fault.Wrap(err, "count completed agent runs")
		}
		if affected == 0 {
			return platform.NewConflict("agent_run", "agent run is not claimed by this worker")
		}
		if _, err := insertOutboxTx(ctx, tx, params.Event); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return agent.Run{}, err
	}
	return s.GetRun(ctx, params.RunID)
}

// AppendStep records one run step.
func (s *AgentStore) AppendStep(ctx context.Context, step agent.Step) (agent.Step, error) {
	if s == nil || s.db == nil {
		return agent.Step{}, platform.NewValidation("agent_store", "unconfigured", "database is required")
	}
	if !step.ID.Valid() || !step.RunID.Valid() {
		return agent.Step{}, platform.NewValidation("agent_run_step", "invalid", "step and run IDs are required")
	}
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO agent_run_steps
			 (id, run_id, sequence_no, kind, payload_json, created_at_ms)
			 VALUES (?, ?, ?, ?, ?, ?)`,
			step.ID.String(),
			step.RunID.String(),
			step.SequenceNo,
			string(step.Kind),
			string(step.Payload),
			platform.UnixMillis(step.CreatedAt),
		); err != nil {
			return fault.Wrap(err, "insert agent run step")
		}
		return nil
	})
	if err != nil {
		return agent.Step{}, err
	}
	return step, nil
}

// ListSteps returns the recorded steps of one run in sequence order.
func (s *AgentStore) ListSteps(ctx context.Context, runID platform.ID) ([]agent.Step, error) {
	if s == nil || s.db == nil {
		return nil, platform.NewValidation("agent_store", "unconfigured", "database is required")
	}
	var steps []agent.Step
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(
			ctx,
			`SELECT id, run_id, sequence_no, kind, payload_json, created_at_ms
			 FROM agent_run_steps
			 WHERE run_id = ?
			 ORDER BY sequence_no ASC`,
			runID.String(),
		)
		if err != nil {
			return fault.Wrap(err, "query agent run steps")
		}
		defer func() {
			_ = rows.Close()
		}()
		steps = make([]agent.Step, 0, 8)
		for rows.Next() {
			var (
				id, run       string
				kind, payload string
				sequenceNo    int
				createdAt     int64
			)
			if err := rows.Scan(&id, &run, &sequenceNo, &kind, &payload, &createdAt); err != nil {
				return fault.Wrap(err, "scan agent run step")
			}
			stepID, err := platform.ParseID(id)
			if err != nil {
				return fault.Wrap(err, "parse agent run step ID")
			}
			steps = append(steps, agent.Step{
				ID:         stepID,
				RunID:      runID,
				SequenceNo: sequenceNo,
				Kind:       agent.StepKind(kind),
				Payload:    json.RawMessage(payload),
				CreatedAt:  platform.TimeFromMillis(createdAt),
			})
		}
		if err := rows.Err(); err != nil {
			return fault.Wrap(err, "iterate agent run steps")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return steps, nil
}

// FailStaleRuns marks runs abandoned by a crashed worker as failed.
func (s *AgentStore) FailStaleRuns(ctx context.Context, staleBefore, now time.Time) (int64, error) {
	if s == nil || s.db == nil {
		return 0, platform.NewValidation("agent_store", "unconfigured", "database is required")
	}
	var affected int64
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(
			ctx,
			`UPDATE agent_runs
			 SET status = ?, error_code = ?, ended_at_ms = ?, updated_at_ms = ?, revision = revision + 1
			 WHERE status = ? AND COALESCE(started_at_ms, created_at_ms) < ?`,
			string(agent.StatusFailed),
			agent.ErrorCodeInterrupted,
			platform.UnixMillis(now),
			platform.UnixMillis(now),
			string(agent.StatusRunning),
			platform.UnixMillis(staleBefore),
		)
		if err != nil {
			return fault.Wrap(err, "fail stale agent runs")
		}
		affected, err = result.RowsAffected()
		if err != nil {
			return fault.Wrap(err, "count failed stale agent runs")
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return affected, nil
}

// UsageForRun returns the aggregated model usage recorded for one run.
func (s *AgentStore) UsageForRun(ctx context.Context, runID platform.ID) (agent.Usage, error) {
	if s == nil || s.db == nil {
		return agent.Usage{}, platform.NewValidation("agent_store", "unconfigured", "database is required")
	}
	var promptTokens, completionTokens, totalTokens int64
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(
			ctx,
			`SELECT COALESCE(SUM(prompt_tokens), 0), COALESCE(SUM(completion_tokens), 0), COALESCE(SUM(total_tokens), 0)
			 FROM model_usage_records
			 WHERE agent_run_id = ?`,
			runID.String(),
		).Scan(&promptTokens, &completionTokens, &totalTokens)
	})
	if err != nil {
		return agent.Usage{}, fault.Wrap(err, "sum agent run model usage")
	}
	return agent.Usage{
		InputTokens:  int(promptTokens),
		OutputTokens: int(completionTokens),
		TotalTokens:  int(totalTokens),
	}, nil
}

func scanAgentRun(row rowScanner) (agent.Run, error) {
	var (
		id, agentKey, promptDigest, invocationKind       string
		initiatorType, initiatorID, status, inputJSON    string
		requestID                                        string
		agentVersion, promptVersion, attempt             int
		createdAt, updatedAt, revision                   int64
		sessionID, outputJSON, usageJSON, modelBindingID sql.NullString
		errorCode, claimToken                            sql.NullString
		startedAt, endedAt                               sql.NullInt64
	)
	if err := row.Scan(
		&id, &agentKey, &agentVersion, &promptVersion, &promptDigest,
		&invocationKind, &sessionID, &initiatorType, &initiatorID, &status,
		&inputJSON, &outputJSON, &usageJSON, &modelBindingID, &errorCode,
		&requestID, &claimToken, &attempt, &createdAt, &startedAt,
		&endedAt, &updatedAt, &revision,
	); err != nil {
		return agent.Run{}, err
	}
	runID, err := platform.ParseID(id)
	if err != nil {
		return agent.Run{}, fmt.Errorf("parse agent run ID: %w", err)
	}
	run := agent.Run{
		ID:             runID,
		AgentKey:       agentKey,
		AgentVersion:   agentVersion,
		PromptVersion:  promptVersion,
		PromptDigest:   promptDigest,
		InvocationKind: agent.InvocationKind(invocationKind),
		InitiatorType:  initiatorType,
		InitiatorID:    initiatorID,
		Status:         agent.Status(status),
		Input:          json.RawMessage(inputJSON),
		RequestID:      requestID,
		Attempt:        attempt,
		CreatedAt:      platform.TimeFromMillis(createdAt),
		UpdatedAt:      platform.TimeFromMillis(updatedAt),
		Revision:       platform.Revision(revision),
	}
	if sessionID.Valid {
		parsed, err := platform.ParseID(sessionID.String)
		if err != nil {
			return agent.Run{}, fmt.Errorf("parse agent run session ID: %w", err)
		}
		run.SessionID = &parsed
	}
	if outputJSON.Valid && outputJSON.String != "" {
		run.Output = json.RawMessage(outputJSON.String)
	}
	if usageJSON.Valid && usageJSON.String != "" {
		var usage agent.Usage
		if err := json.Unmarshal([]byte(usageJSON.String), &usage); err != nil {
			return agent.Run{}, fmt.Errorf("parse agent run usage: %w", err)
		}
		run.Usage = usage
	}
	if modelBindingID.Valid && modelBindingID.String != "" {
		parsed, err := platform.ParseID(modelBindingID.String)
		if err != nil {
			return agent.Run{}, fmt.Errorf("parse agent run model binding ID: %w", err)
		}
		run.ModelBindingID = &parsed
	}
	if errorCode.Valid && errorCode.String != "" {
		value := errorCode.String
		run.ErrorCode = &value
	}
	if claimToken.Valid && claimToken.String != "" {
		value := claimToken.String
		run.ClaimToken = &value
	}
	if startedAt.Valid {
		value := platform.TimeFromMillis(startedAt.Int64)
		run.StartedAt = &value
	}
	if endedAt.Valid {
		value := platform.TimeFromMillis(endedAt.Int64)
		run.EndedAt = &value
	}
	return run, nil
}
