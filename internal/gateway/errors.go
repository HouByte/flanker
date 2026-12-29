package gateway

import (
	"context"
	"errors"
	"fmt"

	"github.com/HouByte/flanker/internal/platform"
)

const (
	// CodeInvalidRequest identifies malformed envelopes or unsupported protocol fields.
	CodeInvalidRequest = "invalid_request"
	// CodeUnauthenticated identifies a missing or inactive principal.
	CodeUnauthenticated = "unauthenticated"
	// CodePermissionDenied identifies a missing Scope or denied capability.
	CodePermissionDenied = "permission_denied"
	// CodeCapabilityNotFound identifies an unknown capability name.
	CodeCapabilityNotFound = "capability_not_found"
	// CodeActorNotAllowed identifies a caller type forbidden for a capability.
	CodeActorNotAllowed = "actor_not_allowed"
	// CodeApprovalRequired identifies a capability awaiting an explicit approval workflow.
	CodeApprovalRequired = "approval_required"
	// CodeIdempotencyKeyRequired identifies a required idempotency key that was omitted.
	CodeIdempotencyKeyRequired = "idempotency_key_required"
	// CodeInvalidIdempotencyKey identifies a malformed idempotency key.
	CodeInvalidIdempotencyKey = "invalid_idempotency_key"
	// CodeIdempotencyConflict identifies key reuse with a different request.
	CodeIdempotencyConflict = "idempotency_conflict"
	// CodeValidationFailed identifies invalid capability input or domain state.
	CodeValidationFailed = "validation_failed"
	// CodeNotFound identifies a missing target without leaking existence.
	CodeNotFound = "not_found"
	// CodeRevisionConflict identifies a stale expected revision.
	CodeRevisionConflict = "revision_conflict"
	// CodeConflict identifies a domain uniqueness or aggregate conflict.
	CodeConflict = "conflict"
	// CodeInvalidTransition identifies a disallowed Todo lifecycle transition.
	CodeInvalidTransition = "invalid_transition"
	// CodeInvalidCursor identifies a malformed or mismatched list cursor.
	CodeInvalidCursor = "invalid_cursor"
	// CodeInvalidSort identifies an unsupported list sort.
	CodeInvalidSort = "invalid_sort"
	// CodeCancelled identifies a request cancelled by its caller or host.
	CodeCancelled = "cancelled"
	// CodeTimeout identifies a request whose context expired.
	CodeTimeout = "timeout"
	// CodeRateLimited identifies a caller that exceeded a temporary request budget.
	CodeRateLimited = "rate_limited"
	// CodeInternal identifies an internal failure without exposing implementation details.
	CodeInternal = "internal_error"
)

func newError(code, message string) *Error {
	return &Error{Code: code, Message: message}
}

func mapError(err error) *Error {
	if err == nil {
		return nil
	}
	var gatewayErr *Error
	if errors.As(err, &gatewayErr) {
		return gatewayErr
	}

	var rateLimitErr *platform.RateLimitError
	if errors.As(err, &rateLimitErr) {
		return &Error{
			Code:       CodeRateLimited,
			Message:    rateLimitErr.Error(),
			Retryable:  true,
			RetryAfter: rateLimitErr.RetryAfterSeconds,
		}
	}

	var validationErr *platform.ValidationError
	if errors.As(err, &validationErr) {
		code := validationErr.Code
		if code == "" {
			code = "invalid"
		}
		return &Error{
			Code:    CodeValidationFailed,
			Message: validationErr.Message,
			Field:   validationErr.Field,
			Errors: []FieldError{{
				Field:   validationErr.Field,
				Code:    code,
				Message: validationErr.Message,
			}},
		}
	}

	var revisionErr *platform.RevisionConflictError
	if errors.As(err, &revisionErr) {
		current := revisionErr.Actual
		return &Error{
			Code:            CodeRevisionConflict,
			Message:         "Todo was changed by another operation",
			CurrentRevision: &current,
			Errors: []FieldError{{
				Field:   "expected_revision",
				Code:    "stale_revision",
				Message: fmt.Sprintf("current revision is %d", revisionErr.Actual),
			}},
		}
	}

	var transitionErr *platform.TransitionError
	if errors.As(err, &transitionErr) {
		message := transitionErr.Reason
		if message == "" {
			message = "Todo lifecycle transition is not allowed"
		}
		return &Error{Code: CodeInvalidTransition, Message: message}
	}

	var conflictErr *platform.ConflictError
	if errors.As(err, &conflictErr) {
		message := conflictErr.Message
		if message == "" {
			message = "operation conflicts with existing state"
		}
		return &Error{
			Code:    CodeConflict,
			Message: message,
			Errors: []FieldError{{
				Field:   "request",
				Code:    conflictErr.Code,
				Message: message,
			}},
		}
	}

	switch {
	case errors.Is(err, platform.ErrNotFound):
		return &Error{Code: CodeNotFound, Message: "resource was not found"}
	case errors.Is(err, platform.ErrForbidden):
		return &Error{Code: CodePermissionDenied, Message: "operation is not permitted"}
	case errors.Is(err, platform.ErrInvalidCursor):
		return &Error{Code: CodeInvalidCursor, Message: "pagination cursor is invalid"}
	case errors.Is(err, platform.ErrInvalidSort):
		return &Error{Code: CodeInvalidSort, Message: "sort expression is not supported"}
	case errors.Is(err, platform.ErrInvalidTransition):
		return &Error{Code: CodeInvalidTransition, Message: "Todo lifecycle transition is not allowed"}
	case errors.Is(err, platform.ErrValidation):
		return &Error{Code: CodeValidationFailed, Message: "request validation failed"}
	case errors.Is(err, context.Canceled):
		return &Error{Code: CodeCancelled, Message: "request was cancelled"}
	case errors.Is(err, context.DeadlineExceeded):
		return &Error{Code: CodeTimeout, Message: "request timed out", Retryable: true}
	default:
		return &Error{Code: CodeInternal, Message: "an internal error occurred", Retryable: true}
	}
}
