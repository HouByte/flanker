// Package runtime executes agent definitions through the Eino runtime.
//
// The package owns the generic agent loop: model resolution, prompt mapping,
// the structured output contract, the capability gateway tool bridge, and the
// mapping of Eino events onto run steps.
package runtime

import (
	"context"
	"encoding/json"

	"github.com/HouByte/flanker/internal/agent"
	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/platform"
)

// Stable agent execution error codes.
const (
	// ErrorCodeModelUnconfigured marks a run without a resolvable model.
	ErrorCodeModelUnconfigured = "agent_model_unconfigured"
	// ErrorCodeModelNotVerified marks a model that never passed verification.
	ErrorCodeModelNotVerified = "agent_model_not_verified"
	// ErrorCodeModelConnectionDisabled marks a disabled model connection.
	ErrorCodeModelConnectionDisabled = "agent_model_connection_disabled"
	// ErrorCodeModelCredentialMissing marks a connection without a credential.
	ErrorCodeModelCredentialMissing = "agent_model_credential_missing"
	// ErrorCodeModelToolsUnsupported marks a model that cannot call tools.
	ErrorCodeModelToolsUnsupported = "agent_model_tools_unsupported"
	// ErrorCodeModelFailed marks a failed model call.
	ErrorCodeModelFailed = "agent_model_failed"
	// ErrorCodeOutputInvalid marks a run whose structured output never validated.
	ErrorCodeOutputInvalid = "agent_output_invalid"
	// ErrorCodeToolFailed marks a failed tool call.
	ErrorCodeToolFailed = "agent_tool_failed"
	// ErrorCodeExecutionFailed marks an unclassified execution failure.
	ErrorCodeExecutionFailed = "agent_execution_failed"
	// ErrorCodeTimeout marks an execution that exceeded the definition timeout.
	ErrorCodeTimeout = "agent_timeout"
)

// Request is one agent execution request.
type Request struct {
	Run        agent.Run
	Definition agent.Definition
	Principal  identity.Principal
	Scopes     []capability.Scope
}

// Result is the outcome of one agent execution.
type Result struct {
	Output         json.RawMessage
	Usage          agent.Usage
	Steps          []agent.Step
	ModelBindingID *platform.ID
}

// Executor executes one agent run.
type Executor interface {
	Execute(ctx context.Context, request Request) (Result, error)
}

// Error is a stable, credential-free agent execution failure.
type Error struct {
	Code    string
	Message string
	Err     error
}

// Error returns the stable message of the failure.
func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return e.Code
}

// Unwrap preserves the underlying failure.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// newError builds an agent execution failure.
func newError(code, message string, err error) *Error {
	return &Error{Code: code, Message: message, Err: err}
}
