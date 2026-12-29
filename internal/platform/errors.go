package platform

import (
	"errors"
	"fmt"
)

var (
	// ErrNotFound hides whether a resource exists.
	ErrNotFound = errors.New("not found")
	// ErrConflict reports an aggregate or uniqueness conflict.
	ErrConflict = errors.New("conflict")
	// ErrValidation reports invalid caller input or domain state.
	ErrValidation = errors.New("validation failed")
	// ErrForbidden reports an actor restriction or permission failure.
	ErrForbidden = errors.New("forbidden")
	// ErrRevisionConflict reports a stale optimistic-lock revision.
	ErrRevisionConflict = errors.New("revision conflict")
	// ErrInvalidCursor reports a malformed or mismatched pagination cursor.
	ErrInvalidCursor = errors.New("invalid cursor")
	// ErrInvalidSort reports an unsupported sort expression.
	ErrInvalidSort = errors.New("invalid sort")
	// ErrInvalidTransition reports an unsupported lifecycle transition.
	ErrInvalidTransition = errors.New("invalid transition")
	// ErrDatabaseNewer reports a database migrated by a newer binary.
	ErrDatabaseNewer = errors.New("database schema is newer than binary")
	// ErrMigrationChecksum reports a changed or unexpected applied migration.
	ErrMigrationChecksum = errors.New("migration checksum mismatch")
	// ErrMigrationFailed reports an unsuccessful migration transaction.
	ErrMigrationFailed = errors.New("migration failed")
)

// ValidationError identifies a field-level validation failure.
type ValidationError struct {
	Field   string
	Code    string
	Message string
}

func (e *ValidationError) Error() string {
	if e.Field == "" {
		return e.Message
	}
	return fmt.Sprintf("%s: %s", e.Field, e.Message)
}

// Unwrap allows errors.Is(err, ErrValidation).
func (e *ValidationError) Unwrap() error {
	return ErrValidation
}

// NewValidation creates a field-level validation error.
func NewValidation(field, code, message string) error {
	return &ValidationError{Field: field, Code: code, Message: message}
}

// RateLimitError reports that a caller exceeded a temporary request budget.
type RateLimitError struct {
	RetryAfterSeconds int
	Message           string
}

func (e *RateLimitError) Error() string {
	if e == nil || e.Message == "" {
		return "rate limit exceeded"
	}
	return e.Message
}

// NewRateLimit creates a retryable rate-limit error.
func NewRateLimit(retryAfterSeconds int, message string) error {
	if retryAfterSeconds < 1 {
		retryAfterSeconds = 1
	}
	return &RateLimitError{RetryAfterSeconds: retryAfterSeconds, Message: message}
}

// ForbiddenError records a denied actor or scope restriction.
type ForbiddenError struct {
	Reason string
}

func (e *ForbiddenError) Error() string {
	if e.Reason == "" {
		return ErrForbidden.Error()
	}
	return e.Reason
}

// Unwrap allows errors.Is(err, ErrForbidden).
func (e *ForbiddenError) Unwrap() error {
	return ErrForbidden
}

// NewForbidden creates a forbidden error with a stable explanation.
func NewForbidden(reason string) error {
	return &ForbiddenError{Reason: reason}
}

// ConflictError records a generic domain conflict.
type ConflictError struct {
	Code    string
	Message string
}

func (e *ConflictError) Error() string {
	if e.Message == "" {
		return ErrConflict.Error()
	}
	return e.Message
}

// Unwrap allows errors.Is(err, ErrConflict).
func (e *ConflictError) Unwrap() error {
	return ErrConflict
}

// NewConflict creates a conflict error with a stable code.
func NewConflict(code, message string) error {
	return &ConflictError{Code: code, Message: message}
}

// RevisionConflictError exposes the expected and actual aggregate revisions.
type RevisionConflictError struct {
	Expected Revision
	Actual   Revision
}

func (e *RevisionConflictError) Error() string {
	return fmt.Sprintf("revision conflict: expected %d, actual %d", e.Expected, e.Actual)
}

// Unwrap allows errors.Is(err, ErrRevisionConflict).
func (e *RevisionConflictError) Unwrap() error {
	return ErrRevisionConflict
}

// Is also matches the generic ErrConflict sentinel.
func (e *RevisionConflictError) Is(target error) bool {
	return target == ErrRevisionConflict || target == ErrConflict
}

// NewRevisionConflict creates a typed revision conflict.
func NewRevisionConflict(expected, actual Revision) error {
	return &RevisionConflictError{Expected: expected, Actual: actual}
}

// CursorError describes why an opaque cursor was rejected.
type CursorError struct {
	Reason string
}

func (e *CursorError) Error() string {
	if e.Reason == "" {
		return ErrInvalidCursor.Error()
	}
	return e.Reason
}

// Unwrap allows errors.Is(err, ErrInvalidCursor).
func (e *CursorError) Unwrap() error {
	return ErrInvalidCursor
}

// Is also matches ErrValidation so callers can treat it as caller input.
func (e *CursorError) Is(target error) bool {
	return target == ErrInvalidCursor || target == ErrValidation
}

// NewInvalidCursor creates an invalid-cursor error.
func NewInvalidCursor(reason string) error {
	return &CursorError{Reason: reason}
}

// SortError describes an unsupported sort expression.
type SortError struct {
	Reason string
}

func (e *SortError) Error() string {
	if e.Reason == "" {
		return ErrInvalidSort.Error()
	}
	return e.Reason
}

// Unwrap allows errors.Is(err, ErrInvalidSort).
func (e *SortError) Unwrap() error {
	return ErrInvalidSort
}

// Is also matches ErrValidation.
func (e *SortError) Is(target error) bool {
	return target == ErrInvalidSort || target == ErrValidation
}

// NewInvalidSort creates an invalid-sort error.
func NewInvalidSort(reason string) error {
	return &SortError{Reason: reason}
}

// TransitionError describes a disallowed lifecycle transition.
type TransitionError struct {
	From   string
	To     string
	Reason string
}

func (e *TransitionError) Error() string {
	if e.Reason != "" {
		return e.Reason
	}
	return fmt.Sprintf("cannot transition from %s to %s", e.From, e.To)
}

// Unwrap allows errors.Is(err, ErrInvalidTransition).
func (e *TransitionError) Unwrap() error {
	return ErrInvalidTransition
}

// Is also matches ErrValidation.
func (e *TransitionError) Is(target error) bool {
	return target == ErrInvalidTransition || target == ErrValidation
}

// NewInvalidTransition creates an invalid lifecycle transition error.
func NewInvalidTransition(from, to, reason string) error {
	return &TransitionError{From: from, To: to, Reason: reason}
}

// MigrationError wraps a migration failure without discarding its cause.
type MigrationError struct {
	Version int
	Name    string
	Err     error
}

func (e *MigrationError) Error() string {
	if e.Name == "" {
		return fmt.Sprintf("migration %d: %v", e.Version, e.Err)
	}
	return fmt.Sprintf("migration %d (%s): %v", e.Version, e.Name, e.Err)
}

// Unwrap preserves the underlying error.
func (e *MigrationError) Unwrap() error {
	return e.Err
}

// Is matches ErrMigrationFailed and any matching cause.
func (e *MigrationError) Is(target error) bool {
	return target == ErrMigrationFailed
}
