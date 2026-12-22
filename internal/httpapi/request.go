package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/HouByte/flanker/internal/gateway"
	"github.com/HouByte/flanker/internal/platform"
)

type requestError struct {
	spec problemSpec
}

func (e *requestError) Error() string {
	if e == nil {
		return ""
	}
	return e.spec.code
}

func requestProblem(status int, code, title, detail, field, fieldCode string) *requestError {
	return &requestError{spec: problemSpec{
		status: status, code: code, title: title, detail: detail, field: field, fieldCode: fieldCode,
	}}
}

func writeRequestError(w http.ResponseWriter, r *http.Request, requestID string, err error) {
	var reqErr *requestError
	if errors.As(err, &reqErr) {
		writeProblem(w, r, requestID, reqErr.spec)
		return
	}
	writeProblem(w, r, requestID, problemSpec{
		status: http.StatusInternalServerError, code: gateway.CodeInternal,
		title: http.StatusText(http.StatusInternalServerError), detail: "an internal error occurred",
	})
}

func readJSONObject(
	w http.ResponseWriter,
	r *http.Request,
	maxBytes int64,
	allowEmpty bool,
	allowed map[string]struct{},
) (map[string]json.RawMessage, error) {
	if r.Body == nil {
		if allowEmpty {
			return map[string]json.RawMessage{}, nil
		}
		return nil, requestProblem(http.StatusBadRequest, gateway.CodeInvalidRequest, "Invalid JSON body", "request body is required", "body", "required")
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBytes))
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return nil, requestProblem(http.StatusRequestEntityTooLarge, "request_too_large", "Request body too large", "request body exceeds the configured limit", "body", "too_large")
		}
		return nil, requestProblem(http.StatusBadRequest, gateway.CodeInvalidRequest, "Invalid request body", "request body could not be read", "body", "invalid_json")
	}
	if len(bytes.TrimSpace(body)) == 0 {
		if allowEmpty {
			return map[string]json.RawMessage{}, nil
		}
		return nil, requestProblem(http.StatusBadRequest, gateway.CodeInvalidRequest, "Invalid JSON body", "request body must be a JSON object", "body", "invalid_json")
	}
	if err := requireJSONContentType(r); err != nil {
		return nil, err
	}

	decoder := json.NewDecoder(bytes.NewReader(body))
	var object map[string]json.RawMessage
	if err := decoder.Decode(&object); err != nil || object == nil {
		return nil, requestProblem(http.StatusBadRequest, gateway.CodeInvalidRequest, "Invalid JSON body", "request body must contain one JSON object", "body", "invalid_json")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, requestProblem(http.StatusBadRequest, gateway.CodeInvalidRequest, "Invalid JSON body", "request body must contain exactly one JSON object", "body", "invalid_json")
	}
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if _, ok := allowed[key]; !ok {
			return nil, requestProblem(http.StatusBadRequest, gateway.CodeInvalidRequest, "Unknown request field", fmt.Sprintf("unknown field %q", key), key, "unknown_field")
		}
	}
	return object, nil
}

func requireJSONContentType(r *http.Request) error {
	values := r.Header.Values("Content-Type")
	if len(values) != 1 {
		return requestProblem(http.StatusUnsupportedMediaType, "unsupported_media_type", "Unsupported media type", "Content-Type must be application/json; charset=utf-8", "Content-Type", "unsupported_media_type")
	}
	mediaType, params, err := mime.ParseMediaType(values[0])
	if err != nil || !strings.EqualFold(mediaType, "application/json") {
		return requestProblem(http.StatusUnsupportedMediaType, "unsupported_media_type", "Unsupported media type", "Content-Type must be application/json; charset=utf-8", "Content-Type", "unsupported_media_type")
	}
	for key, value := range params {
		if !strings.EqualFold(key, "charset") || !strings.EqualFold(value, "utf-8") {
			return requestProblem(http.StatusUnsupportedMediaType, "unsupported_media_type", "Unsupported media type", "Content-Type parameters other than charset=utf-8 are not supported", "Content-Type", "unsupported_media_type")
		}
	}
	return nil
}

type queryKind uint8

const (
	queryString queryKind = iota
	queryInteger
	queryBoolean
)

type queryRule struct {
	kind     queryKind
	repeated bool
}

func parseQuery(r *http.Request, rules map[string]queryRule) (map[string]any, error) {
	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, requestProblem(http.StatusBadRequest, "invalid_query", "Invalid query string", "query string is not valid", "query", "malformed")
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result := make(map[string]any, len(keys))
	for _, key := range keys {
		rule, ok := rules[key]
		if !ok {
			return nil, requestProblem(http.StatusBadRequest, "invalid_query", "Unknown query parameter", fmt.Sprintf("unknown query parameter %q", key), key, "unknown_parameter")
		}
		rawValues := values[key]
		if !rule.repeated && len(rawValues) > 1 {
			return nil, requestProblem(http.StatusBadRequest, "invalid_query", "Repeated query parameter", fmt.Sprintf("query parameter %q must not be repeated", key), key, "repeated_parameter")
		}
		if rule.repeated {
			result[key] = append([]string(nil), rawValues...)
			continue
		}
		raw := ""
		if len(rawValues) > 0 {
			raw = rawValues[len(rawValues)-1]
		}
		switch rule.kind {
		case queryString:
			result[key] = raw
		case queryBoolean:
			switch raw {
			case "true":
				result[key] = true
			case "false":
				result[key] = false
			default:
				return nil, requestProblem(http.StatusBadRequest, "invalid_query", "Invalid query parameter", fmt.Sprintf("query parameter %q must be true or false", key), key, "invalid_boolean")
			}
		case queryInteger:
			parsed, err := strconv.ParseInt(raw, 10, 64)
			if err != nil {
				return nil, requestProblem(http.StatusBadRequest, "invalid_query", "Invalid query parameter", fmt.Sprintf("query parameter %q must be an integer", key), key, "invalid_integer")
			}
			result[key] = parsed
		default:
			return nil, requestProblem(http.StatusInternalServerError, gateway.CodeInternal, "Internal Server Error", "an internal error occurred", "", "")
		}
	}
	return result, nil
}

func marshalCapabilityInput(body map[string]json.RawMessage, extras map[string]any) (json.RawMessage, error) {
	merged := make(map[string]any, len(body)+len(extras))
	for key, raw := range body {
		merged[key] = append(json.RawMessage(nil), raw...)
	}
	for key, value := range extras {
		merged[key] = value
	}
	encoded, err := json.Marshal(merged)
	if err != nil {
		return nil, requestProblem(http.StatusBadRequest, gateway.CodeInvalidRequest, "Invalid request body", "request body could not be encoded", "body", "invalid_json")
	}
	return encoded, nil
}

func parseIfMatch(r *http.Request) (platform.Revision, error) {
	values := r.Header.Values("If-Match")
	if len(values) == 0 || strings.TrimSpace(values[0]) == "" {
		return 0, requestProblem(http.StatusPreconditionRequired, "precondition_required", "Precondition required", "If-Match is required for this operation", "If-Match", "precondition_required")
	}
	if len(values) != 1 {
		return 0, requestProblem(http.StatusBadRequest, "invalid_precondition", "Invalid precondition", "If-Match must contain one strong revision ETag", "If-Match", "invalid_precondition")
	}
	raw := strings.TrimSpace(values[0])
	if raw == "*" || strings.HasPrefix(raw, "W/") || strings.Contains(raw, ",") || len(raw) < len(`"rev-1"`) || raw[0] != '"' || raw[len(raw)-1] != '"' {
		return 0, requestProblem(http.StatusBadRequest, "invalid_precondition", "Invalid precondition", "If-Match must contain one strong revision ETag", "If-Match", "invalid_precondition")
	}
	inner := raw[1 : len(raw)-1]
	if !strings.HasPrefix(inner, "rev-") {
		return 0, requestProblem(http.StatusBadRequest, "invalid_precondition", "Invalid precondition", "If-Match must contain one strong revision ETag", "If-Match", "invalid_precondition")
	}
	parsed, err := strconv.ParseInt(strings.TrimPrefix(inner, "rev-"), 10, 64)
	revision := platform.Revision(parsed)
	if err != nil || !revision.Valid() {
		return 0, requestProblem(http.StatusBadRequest, "invalid_precondition", "Invalid precondition", "If-Match must contain one strong revision ETag", "If-Match", "invalid_precondition")
	}
	return revision, nil
}

func idempotencyKey(r *http.Request) (string, error) {
	values := r.Header.Values("Idempotency-Key")
	if len(values) == 0 {
		return "", nil
	}
	if len(values) != 1 || values[0] == "" {
		return "", requestProblem(http.StatusBadRequest, gateway.CodeInvalidIdempotencyKey, "Invalid idempotency key", "Idempotency-Key must contain one opaque value", "Idempotency-Key", "invalid_idempotency_key")
	}
	return values[0], nil
}

func etagForRevision(revision platform.Revision) string {
	return fmt.Sprintf(`"rev-%d"`, revision)
}

func responseRevision(data json.RawMessage) (platform.Revision, bool) {
	var payload struct {
		Revision platform.Revision `json:"revision"`
	}
	if err := json.Unmarshal(data, &payload); err != nil || !payload.Revision.Valid() {
		return 0, false
	}
	return payload.Revision, true
}

func responseID(data json.RawMessage) (string, bool) {
	var payload struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(data, &payload); err != nil || payload.ID == "" {
		return "", false
	}
	return payload.ID, true
}
