package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/HouByte/flanker/internal/gateway"
	"github.com/HouByte/flanker/internal/platform"
)

const problemMediaType = "application/problem+json"

type problem struct {
	Type            string               `json:"type"`
	Title           string               `json:"title"`
	Status          int                  `json:"status"`
	Detail          string               `json:"detail,omitempty"`
	Instance        string               `json:"instance"`
	Code            string               `json:"code"`
	RequestID       string               `json:"request_id"`
	CurrentRevision *platform.Revision   `json:"current_revision,omitempty"`
	Errors          []gateway.FieldError `json:"errors,omitempty"`
}

type problemSpec struct {
	status          int
	code            string
	title           string
	detail          string
	field           string
	fieldCode       string
	currentRevision *platform.Revision
	errors          []gateway.FieldError
}

func writeProblem(w http.ResponseWriter, r *http.Request, requestID string, spec problemSpec) {
	if spec.status == 0 {
		spec.status = http.StatusInternalServerError
	}
	if spec.code == "" {
		spec.code = "internal_error"
	}
	if spec.title == "" {
		spec.title = http.StatusText(spec.status)
	}
	if spec.status == http.StatusInternalServerError && spec.detail == "" {
		spec.detail = "an internal error occurred"
	}
	var fieldErrors []gateway.FieldError
	if len(spec.errors) > 0 {
		fieldErrors = append([]gateway.FieldError(nil), spec.errors...)
	} else if spec.field != "" {
		code := spec.fieldCode
		if code == "" {
			code = spec.code
		}
		fieldErrors = []gateway.FieldError{{Field: spec.field, Code: code, Message: spec.detail}}
	}
	body := problem{
		Type:            "https://flanker.local/problems/" + strings.ReplaceAll(spec.code, "_", "-"),
		Title:           spec.title,
		Status:          spec.status,
		Detail:          spec.detail,
		Instance:        r.URL.Path,
		Code:            spec.code,
		RequestID:       requestID,
		CurrentRevision: spec.currentRevision,
		Errors:          fieldErrors,
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		encoded = []byte(`{"type":"https://flanker.local/problems/internal-error","title":"Internal Server Error","status":500,"instance":"/","code":"internal_error","request_id":"","detail":"an internal error occurred"}`)
	}
	w.Header().Set("Content-Type", problemMediaType)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(spec.status)
	_, _ = w.Write(encoded)
}

func writeGatewayProblem(w http.ResponseWriter, r *http.Request, requestID string, apiErr *gateway.Error) {
	if apiErr == nil {
		apiErr = &gateway.Error{Code: gateway.CodeInternal, Message: "an internal error occurred", Retryable: true}
	}
	status, title, detail := gatewayErrorStatus(apiErr)
	if apiErr.RetryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(apiErr.RetryAfter))
	}
	spec := problemSpec{
		status:          status,
		code:            apiErr.Code,
		title:           title,
		detail:          detail,
		field:           apiErr.Field,
		currentRevision: apiErr.CurrentRevision,
		errors:          apiErr.Errors,
	}
	if spec.code == "" {
		spec.code = gateway.CodeInternal
	}
	writeProblem(w, r, requestID, spec)
}

func gatewayErrorStatus(apiErr *gateway.Error) (int, string, string) {
	if apiErr == nil {
		return http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError), "an internal error occurred"
	}
	detail := strings.TrimSpace(apiErr.Message)
	switch apiErr.Code {
	case gateway.CodeUnauthenticated:
		return http.StatusUnauthorized, "Authentication required", "a valid X-API-Key header is required"
	case gateway.CodePermissionDenied:
		return http.StatusForbidden, "Permission denied", "the token lacks the required scope"
	case gateway.CodeActorNotAllowed:
		return http.StatusForbidden, "Actor not allowed", "the authenticated actor cannot perform this operation"
	case gateway.CodeApprovalRequired:
		return http.StatusForbidden, "Approval required", "this operation requires an approval workflow"
	case gateway.CodeNotFound:
		return http.StatusNotFound, "Resource not found", "resource was not found"
	case gateway.CodeRevisionConflict:
		return http.StatusPreconditionFailed, "Revision conflict", "resource was changed by another operation"
	case gateway.CodeIdempotencyConflict:
		return http.StatusConflict, "Idempotency conflict", "idempotency key was used for a different request"
	case gateway.CodeConflict:
		return http.StatusConflict, "Conflict", detail
	case gateway.CodeRateLimited:
		return http.StatusTooManyRequests, "Too many requests", detail
	case gateway.CodeInvalidCursor:
		return http.StatusBadRequest, "Invalid cursor", detail
	case gateway.CodeInvalidSort:
		return http.StatusBadRequest, "Invalid sort", detail
	case gateway.CodeInvalidTransition:
		return http.StatusUnprocessableEntity, "Invalid transition", detail
	case gateway.CodeValidationFailed:
		return http.StatusUnprocessableEntity, "Validation failed", detail
	case gateway.CodeIdempotencyKeyRequired:
		return http.StatusBadRequest, "Idempotency key required", "Idempotency-Key is required for this request"
	case gateway.CodeInvalidIdempotencyKey:
		return http.StatusBadRequest, "Invalid idempotency key", "Idempotency-Key is invalid"
	case gateway.CodeInvalidRequest, gateway.CodeCapabilityNotFound:
		return http.StatusBadRequest, "Invalid request", "request envelope is invalid"
	case gateway.CodeCancelled:
		return http.StatusRequestTimeout, "Request cancelled", "request was cancelled"
	case gateway.CodeTimeout:
		return http.StatusGatewayTimeout, "Request timeout", "request timed out"
	default:
		return http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError), "an internal error occurred"
	}
}
