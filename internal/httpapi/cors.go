package httpapi

import (
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
)

var allowedCORSMethods = map[string]struct{}{
	http.MethodGet:    {},
	http.MethodPost:   {},
	http.MethodPatch:  {},
	http.MethodPut:    {},
	http.MethodDelete: {},
}

var allowedCORSHeaders = map[string]struct{}{
	"accept":               {},
	"content-type":         {},
	"idempotency-key":      {},
	"x-api-key":            {},
	"if-match":             {},
	"last-event-id":        {},
	"mcp-protocol-version": {},
	"mcp-session-id":       {},
	"x-request-id":         {},
}

type corsPolicy struct {
	origins map[string]struct{}
}

func newCORSPolicy(origins []string) (corsPolicy, error) {
	policy := corsPolicy{origins: make(map[string]struct{}, len(origins))}
	for _, raw := range origins {
		origin, err := canonicalOrigin(raw)
		if err != nil {
			return corsPolicy{}, err
		}
		policy.origins[origin] = struct{}{}
	}
	return policy, nil
}

func (p corsPolicy) handle(w http.ResponseWriter, r *http.Request, requestID string) bool {
	values := r.Header.Values("Origin")
	if len(values) == 0 {
		return false
	}
	origin, err := canonicalOrigin(values[0])
	if len(values) != 1 || err != nil || !p.allowed(r, origin) {
		writeProblem(w, r, requestID, problemSpec{
			status: http.StatusForbidden, code: "origin_forbidden",
			title: "Origin not allowed", detail: "request origin is not allowed by the configured CORS policy",
		})
		return true
	}

	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Add("Vary", "Origin")
	w.Header().Set("Access-Control-Expose-Headers", "ETag, Location, Mcp-Session-Id, Retry-After, X-Request-ID")

	if r.Method != http.MethodOptions {
		return false
	}
	requestedMethod := strings.ToUpper(strings.TrimSpace(r.Header.Get("Access-Control-Request-Method")))
	if requestedMethod == "" {
		return false
	}
	if _, ok := allowedCORSMethods[requestedMethod]; !ok {
		writeProblem(w, r, requestID, problemSpec{
			status: http.StatusForbidden, code: "cors_method_not_allowed",
			title: "CORS method not allowed", detail: "requested method is not allowed",
		})
		return true
	}
	requestedHeaders := splitHeaderList(r.Header.Get("Access-Control-Request-Headers"))
	for _, header := range requestedHeaders {
		if _, ok := allowedCORSHeaders[strings.ToLower(header)]; !ok {
			writeProblem(w, r, requestID, problemSpec{
				status: http.StatusForbidden, code: "cors_header_not_allowed",
				title: "CORS header not allowed", detail: "requested header is not allowed", field: "Access-Control-Request-Headers",
			})
			return true
		}
	}
	w.Header().Set("Access-Control-Allow-Methods", strings.Join(sortedKeys(allowedCORSMethods), ", "))
	w.Header().Set("Access-Control-Allow-Headers", strings.Join(sortedKeys(allowedCORSHeaders), ", "))
	w.Header().Set("Access-Control-Max-Age", "600")
	w.WriteHeader(http.StatusNoContent)
	return true
}

func (p corsPolicy) allowed(r *http.Request, origin string) bool {
	if _, ok := p.origins[origin]; ok {
		return true
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return origin == scheme+"://"+strings.ToLower(r.Host)
}

func canonicalOrigin(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.Contains(trimmed, "*") {
		return "", fmt.Errorf("invalid origin")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Opaque != "" || parsed.User != nil || parsed.Host == "" {
		return "", fmt.Errorf("invalid origin")
	}
	parsed.Scheme = strings.ToLower(parsed.Scheme)
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", fmt.Errorf("invalid origin scheme")
	}
	if parsed.Path != "" && parsed.Path != "/" {
		return "", fmt.Errorf("origin path is not allowed")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("origin query and fragment are not allowed")
	}
	return parsed.Scheme + "://" + strings.ToLower(parsed.Host), nil
}

func splitHeaderList(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		value := strings.TrimSpace(part)
		if value != "" {
			result = append(result, value)
		}
	}
	return result
}

func sortedKeys(values map[string]struct{}) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
