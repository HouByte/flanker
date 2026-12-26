package einoruntime

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"github.com/HouByte/flanker/internal/model"
)

const (
	// ErrorCodeCredentialMissing identifies a connection without a usable credential.
	ErrorCodeCredentialMissing = "credential_missing"
	// ErrorCodeConnectionDisabled identifies a disabled connection.
	ErrorCodeConnectionDisabled = "connection_disabled"
	// ErrorCodeSlotUnconfigured identifies an empty slot and no assistant fallback.
	ErrorCodeSlotUnconfigured = "slot_unconfigured"
	// ErrorCodeModelNotVerified identifies a binding that has not passed verification.
	ErrorCodeModelNotVerified = "model_not_verified"
	// ErrorCodeFormatUnsupported identifies a format without a classic chat runtime adapter.
	ErrorCodeFormatUnsupported = "format_unsupported"
	// ErrorCodeResponsesUnsupported identifies the intentionally unsupported Responses format.
	ErrorCodeResponsesUnsupported = "responses_unsupported"
	// ErrorCodeAuthUnsupported identifies an auth type unsupported by the selected adapter.
	ErrorCodeAuthUnsupported = "auth_type_unsupported"
	// ErrorCodeUnauthorized identifies rejected credentials.
	ErrorCodeUnauthorized = "unauthorized"
	// ErrorCodeUnreachable identifies a network-level connection failure.
	ErrorCodeUnreachable = "unreachable"
	// ErrorCodeTimeout identifies an expired upstream request.
	ErrorCodeTimeout = "timeout"
	// ErrorCodeRateLimited identifies provider throttling or quota exhaustion.
	ErrorCodeRateLimited = "rate_limited"
	// ErrorCodeModelNotFound identifies a missing model or endpoint resource.
	ErrorCodeModelNotFound = "model_not_found"
	// ErrorCodeToolCallingUnsupported identifies a model that cannot call tools.
	ErrorCodeToolCallingUnsupported = "tool_calling_unsupported"
	// ErrorCodeUpstreamError identifies a retryable or unclassified provider failure.
	ErrorCodeUpstreamError = "upstream_error"
)

// Error is a classified model runtime failure with explicit retry semantics.
type Error struct {
	Code       string
	Message    string
	Retryable  bool
	StatusCode int
	Err        error
}

// Error returns a stable, credential-free description.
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

// Unwrap preserves the underlying provider error.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// ErrorInfo is the credential-free classification of an upstream failure.
type ErrorInfo struct {
	Code       string
	Retryable  bool
	StatusCode int
}

// ClassifyError maps provider and transport errors into stable codes.
func ClassifyError(err error) ErrorInfo {
	if err == nil {
		return ErrorInfo{}
	}
	var runtimeErr *Error
	if errors.As(err, &runtimeErr) {
		return ErrorInfo{Code: runtimeErr.Code, Retryable: runtimeErr.Retryable, StatusCode: runtimeErr.StatusCode}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return ErrorInfo{Code: ErrorCodeTimeout, Retryable: true}
	}
	if errors.Is(err, context.Canceled) {
		return ErrorInfo{Code: "canceled"}
	}
	status := httpStatus(err)
	if status > 0 {
		switch {
		case status == 401 || status == 403:
			return ErrorInfo{Code: ErrorCodeUnauthorized, StatusCode: status}
		case status == 404:
			code := ErrorCodeModelNotFound
			if !strings.Contains(strings.ToLower(err.Error()), "model") {
				code = "endpoint_not_found"
			}
			return ErrorInfo{Code: code, StatusCode: status}
		case status == 408:
			return ErrorInfo{Code: ErrorCodeTimeout, Retryable: true, StatusCode: status}
		case status == 429:
			return ErrorInfo{Code: ErrorCodeRateLimited, Retryable: true, StatusCode: status}
		case status >= 500:
			return ErrorInfo{Code: ErrorCodeUpstreamError, Retryable: true, StatusCode: status}
		default:
			code := "provider_rejected"
			lower := strings.ToLower(err.Error())
			if strings.Contains(lower, "tool") && (strings.Contains(lower, "support") || strings.Contains(lower, "unsupported") || strings.Contains(lower, "not allowed")) {
				code = ErrorCodeToolCallingUnsupported
			}
			return ErrorInfo{Code: code, StatusCode: status}
		}
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return ErrorInfo{Code: ErrorCodeUnreachable, Retryable: true}
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return ErrorInfo{Code: ErrorCodeUnreachable, Retryable: true}
	}
	lower := strings.ToLower(err.Error())
	switch {
	case strings.Contains(lower, "connection refused"),
		strings.Contains(lower, "no such host"),
		strings.Contains(lower, "dial tcp"),
		strings.Contains(lower, "connection reset"):
		return ErrorInfo{Code: ErrorCodeUnreachable, Retryable: true}
	case strings.Contains(lower, "invalid api key"),
		strings.Contains(lower, "unauthorized"),
		strings.Contains(lower, "authentication failed"):
		return ErrorInfo{Code: ErrorCodeUnauthorized}
	case strings.Contains(lower, "rate limit"),
		strings.Contains(lower, "too many requests"),
		strings.Contains(lower, "quota"):
		return ErrorInfo{Code: ErrorCodeRateLimited, Retryable: true}
	case strings.Contains(lower, "model not found"),
		strings.Contains(lower, "does not exist"):
		return ErrorInfo{Code: ErrorCodeModelNotFound}
	case strings.Contains(lower, "tool") && strings.Contains(lower, "unsupported"):
		return ErrorInfo{Code: ErrorCodeToolCallingUnsupported}
	default:
		return ErrorInfo{Code: ErrorCodeUpstreamError}
	}
}

// VerifyStatus maps an error classification to the persisted verification state.
func (i ErrorInfo) VerifyStatus() model.VerifyStatus {
	switch i.Code {
	case ErrorCodeUnauthorized, ErrorCodeCredentialMissing:
		return model.VerifyStatusUnauthorized
	case ErrorCodeUnreachable, ErrorCodeTimeout:
		return model.VerifyStatusUnreachable
	case ErrorCodeToolCallingUnsupported, ErrorCodeResponsesUnsupported, ErrorCodeAuthUnsupported:
		return model.VerifyStatusUnsupported
	default:
		return model.VerifyStatusFailed
	}
}

// ClassifiedError builds a stable runtime error from a provider failure.
func ClassifiedError(err error, message string) *Error {
	info := ClassifyError(err)
	return &Error{
		Code:       info.Code,
		Message:    message,
		Retryable:  info.Retryable,
		StatusCode: info.StatusCode,
		Err:        err,
	}
}

func runtimeError(code, message string, retryable bool) *Error {
	return &Error{Code: code, Message: message, Retryable: retryable}
}

var statusPattern = regexp.MustCompile(`(?i)(?:status(?:\s+code)?|http)\s*[:=]?\s*(\d{3})`)

func httpStatus(err error) int {
	for current := err; current != nil; current = errors.Unwrap(current) {
		if value := reflectStatus(current); value > 0 {
			return value
		}
	}
	matches := statusPattern.FindStringSubmatch(err.Error())
	if len(matches) == 2 {
		value, _ := strconv.Atoi(matches[1])
		return value
	}
	return 0
}

func reflectStatus(err error) int {
	value := reflect.ValueOf(err)
	for value.IsValid() && (value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface) {
		if value.IsNil() {
			return 0
		}
		value = value.Elem()
	}
	if !value.IsValid() || value.Kind() != reflect.Struct {
		return 0
	}
	for _, fieldName := range []string{"HTTPStatusCode", "StatusCode"} {
		field := value.FieldByName(fieldName)
		if field.IsValid() && field.CanInt() {
			status := int(field.Int())
			if status >= 100 && status <= 599 {
				return status
			}
		}
	}
	code := value.FieldByName("Code")
	if code.IsValid() && code.CanInt() {
		status := int(code.Int())
		if status >= 100 && status <= 599 {
			return status
		}
	}
	return 0
}

func unsupportedFormat(format string) error {
	code := ErrorCodeFormatUnsupported
	if format == "responses" {
		code = ErrorCodeResponsesUnsupported
	}
	return runtimeError(code, fmt.Sprintf("upstream format %s is not supported", format), false)
}
