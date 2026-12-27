// Package agent owns the generic Agent domain: executable definitions, runs,
// run steps, and the state machine shared by every built-in and future
// user-defined agent.
//
// The package never imports Eino or a model provider. Model execution lives in
// the runtime subpackage and is reached through the Executor interface.
package agent

import (
	"encoding/json"
	"time"

	"github.com/HouByte/flanker/internal/platform"
)

// Status is the lifecycle state of one agent run.
type Status string

const (
	// StatusQueued means the run is persisted and waiting for a worker.
	StatusQueued Status = "queued"
	// StatusRunning means a worker claimed the run and is executing it.
	StatusRunning Status = "running"
	// StatusSucceeded means the run produced a validated structured output.
	StatusSucceeded Status = "succeeded"
	// StatusFailed means the run stopped with a stable error code.
	StatusFailed Status = "failed"
	// StatusCanceled means the run was canceled before execution finished.
	StatusCanceled Status = "canceled"
)

// Valid reports whether s is a known run status.
func (s Status) Valid() bool {
	switch s {
	case StatusQueued, StatusRunning, StatusSucceeded, StatusFailed, StatusCanceled:
		return true
	default:
		return false
	}
}

// Terminal reports whether the status is a final state.
func (s Status) Terminal() bool {
	return s == StatusSucceeded || s == StatusFailed || s == StatusCanceled
}

// CanTransition reports whether a run may move from one status to another.
func CanTransition(from, to Status) bool {
	switch from {
	case StatusQueued:
		return to == StatusRunning || to == StatusCanceled
	case StatusRunning:
		return to == StatusSucceeded || to == StatusFailed
	default:
		return false
	}
}

// InvocationKind describes how a run was requested.
type InvocationKind string

const (
	// InvocationOneShot is a single execution without a conversation session.
	InvocationOneShot InvocationKind = "one_shot"
)

// Valid reports whether k is a known invocation kind.
func (k InvocationKind) Valid() bool {
	return k == InvocationOneShot
}

// Usage is the aggregated token usage of one agent run.
type Usage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
	TotalTokens  int `json:"total_tokens"`
}

// Add accumulates another usage observation.
func (u Usage) Add(other Usage) Usage {
	return Usage{
		InputTokens:  u.InputTokens + other.InputTokens,
		OutputTokens: u.OutputTokens + other.OutputTokens,
		TotalTokens:  u.TotalTokens + other.TotalTokens,
	}
}

// Run is the persisted fact of one agent execution.
type Run struct {
	ID             platform.ID
	AgentKey       string
	AgentVersion   int
	PromptVersion  int
	PromptDigest   string
	InvocationKind InvocationKind
	SessionID      *platform.ID
	InitiatorType  string
	InitiatorID    string
	Status         Status
	Input          json.RawMessage
	Output         json.RawMessage
	Usage          Usage
	ModelBindingID *platform.ID
	ErrorCode      *string
	RequestID      string
	ClaimToken     *string
	Attempt        int
	CreatedAt      time.Time
	StartedAt      *time.Time
	EndedAt        *time.Time
	UpdatedAt      time.Time
	Revision       platform.Revision
}

// StepKind classifies one recorded run step.
type StepKind string

const (
	// StepKindModelCall records one model interaction.
	StepKindModelCall StepKind = "model_call"
	// StepKindToolCall records one tool invocation.
	StepKindToolCall StepKind = "tool_call"
	// StepKindToolResult records the result of one tool invocation.
	StepKindToolResult StepKind = "tool_result"
	// StepKindMessage records a user visible message.
	StepKindMessage StepKind = "message"
)

// Step is one persisted entry of the run timeline.
type Step struct {
	ID         platform.ID
	RunID      platform.ID
	SequenceNo int
	Kind       StepKind
	Payload    json.RawMessage
	CreatedAt  time.Time
}
