package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/platform"
)

// DefaultIdempotencyRetention is the minimum lifetime of a stored idempotency result.
const DefaultIdempotencyRetention = 24 * time.Hour

const (
	maxOpaqueTokenLength = 128
	auditWriteTimeout    = 2 * time.Second
)

// Options configures gateway behavior and dependencies.
type Options struct {
	Clock                platform.Clock
	IDs                  platform.Generator
	Scopes               ScopeResolver
	Events               UIEventStore
	Logger               *slog.Logger
	IdempotencyRetention time.Duration
}

// Gateway enforces identity, workspace, Scope, actor, idempotency, transaction, and audit rules.
type Gateway struct {
	store     Store
	registry  *capability.Registry
	scopes    ScopeResolver
	ids       platform.Generator
	clock     platform.Clock
	logger    *slog.Logger
	retention time.Duration
}

// New validates dependencies, installs built-in session capabilities, and returns a gateway.
func New(definitions []capability.Definition, store Store, options Options) (*Gateway, error) {
	if store == nil {
		return nil, errors.New("gateway store is required")
	}
	if options.Clock == nil {
		options.Clock = platform.SystemClock{}
	}
	if options.IDs == nil {
		options.IDs = platform.NewULIDGenerator()
	}
	if options.Scopes == nil {
		options.Scopes = StaticScopeResolver{}
	}
	if options.Logger == nil {
		options.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if options.IdempotencyRetention <= 0 {
		options.IdempotencyRetention = DefaultIdempotencyRetention
	}

	var registry *capability.Registry
	all := make([]capability.Definition, 0, len(definitions)+4)
	all = append(all, builtinDefinitions(func() []capability.Descriptor {
		return registry.Descriptors()
	}, options.Events, options.Clock)...)
	all = append(all, definitions...)
	registry, err := capability.NewRegistry(all...)
	if err != nil {
		return nil, err
	}

	return &Gateway{
		store:     store,
		registry:  registry,
		scopes:    options.Scopes,
		ids:       options.IDs,
		clock:     options.Clock,
		logger:    options.Logger,
		retention: options.IdempotencyRetention,
	}, nil
}

// Registry returns the immutable capability registry owned by the gateway.
func (g *Gateway) Registry() *capability.Registry {
	if g == nil {
		return nil
	}
	return g.registry
}

// InvokeJSON strictly decodes one JSON invocation envelope and executes it.
func (g *Gateway) InvokeJSON(ctx context.Context, principal identity.Principal, raw []byte, fallbackRequestID string) Envelope {
	start := time.Now()
	fallback := g.requestIDOrGenerate(fallbackRequestID)

	var hint struct {
		RequestID   string `json:"request_id"`
		WorkspaceID string `json:"workspace_id"`
		Capability  string `json:"capability"`
	}
	_ = json.Unmarshal(raw, &hint)
	requestID := fallback
	if validOpaqueToken(hint.RequestID) {
		requestID = hint.RequestID
	}
	req := Request{
		RequestID:   requestID,
		WorkspaceID: hint.WorkspaceID,
		Capability:  hint.Capability,
		Input:       json.RawMessage(`{}`),
	}
	if err := decodeRequestJSON(raw, &req); err != nil {
		apiErr := newError(CodeInvalidRequest, "request envelope is invalid")
		return g.rejectInvalidRequest(ctx, principal, req, requestID, start, apiErr)
	}
	if req.RequestID == "" {
		req.RequestID = fallback
	}
	if !validOpaqueToken(req.RequestID) {
		invalidID := req.RequestID
		req.RequestID = fallback
		apiErr := &Error{Code: CodeInvalidRequest, Message: "request_id is invalid", Field: "request_id"}
		_ = invalidID
		return g.rejectInvalidRequest(ctx, principal, req, req.RequestID, start, apiErr)
	}
	if len(bytes.TrimSpace(req.Input)) == 0 {
		req.Input = json.RawMessage(`{}`)
	}
	return g.invoke(ctx, principal, nil, false, req, start)
}

// Invoke executes an already-decoded request. It still validates every request field.
func (g *Gateway) Invoke(ctx context.Context, principal identity.Principal, req Request) Envelope {
	start := time.Now()
	fallback := g.requestIDOrGenerate("")
	if req.RequestID == "" {
		req.RequestID = fallback
	}
	if !validOpaqueToken(req.RequestID) {
		req.RequestID = fallback
		return g.rejectInvalidRequest(ctx, principal, req, req.RequestID, start,
			&Error{Code: CodeInvalidRequest, Message: "request_id is invalid", Field: "request_id"})
	}
	if len(bytes.TrimSpace(req.Input)) == 0 {
		req.Input = json.RawMessage(`{}`)
	}
	if !json.Valid(req.Input) {
		return g.rejectInvalidRequest(ctx, principal, req, req.RequestID, start,
			&Error{Code: CodeInvalidRequest, Message: "input must be valid JSON", Field: "input"})
	}
	return g.invoke(ctx, principal, nil, false, req, start)
}

// InvokeAuthorized executes a request with server-owned scopes supplied by an authenticated transport.
func (g *Gateway) InvokeAuthorized(
	ctx context.Context,
	principal identity.Principal,
	scopes []capability.Scope,
	req Request,
) Envelope {
	start := time.Now()
	fallback := g.requestIDOrGenerate("")
	if req.RequestID == "" {
		req.RequestID = fallback
	}
	if !validOpaqueToken(req.RequestID) {
		req.RequestID = fallback
		return g.rejectInvalidRequest(ctx, principal, req, req.RequestID, start,
			&Error{Code: CodeInvalidRequest, Message: "request_id is invalid", Field: "request_id"})
	}
	if len(bytes.TrimSpace(req.Input)) == 0 {
		req.Input = json.RawMessage(`{}`)
	}
	if !json.Valid(req.Input) {
		return g.rejectInvalidRequest(ctx, principal, req, req.RequestID, start,
			&Error{Code: CodeInvalidRequest, Message: "input must be valid JSON", Field: "input"})
	}
	return g.invoke(ctx, principal, scopes, true, req, start)
}

func (g *Gateway) invoke(
	ctx context.Context,
	principal identity.Principal,
	suppliedScopes []capability.Scope,
	scopesSupplied bool,
	req Request,
	start time.Time,
) Envelope {
	if err := principal.Validate(); err != nil {
		return g.reject(ctx, principal, req, req.RequestID, start, OutcomeDenied,
			newError(CodeUnauthenticated, "principal is not active"))
	}
	workspaceID := principal.WorkspaceID()
	var scopes []capability.Scope
	if scopesSupplied {
		scopes = normalizeScopes(suppliedScopes)
	} else {
		var err error
		scopes, err = g.resolveScopes(ctx, principal)
		if err != nil {
			apiErr := mapError(err)
			if apiErr.Code == CodeValidationFailed {
				apiErr = newError(CodeUnauthenticated, "principal is not active")
			}
			if apiErr.Code == CodeInternal {
				g.logInternal(req.Capability, req.RequestID, err)
			}
			return g.reject(ctx, principal, req, req.RequestID, start, outcomeForError(apiErr), apiErr)
		}
	}

	if req.WorkspaceID != "" && req.WorkspaceID != workspaceID.String() {
		return g.reject(ctx, principal, req, req.RequestID, start, OutcomeDenied,
			newError(CodeWorkspaceNotFound, "workspace was not found"))
	}
	if strings.TrimSpace(req.Capability) == "" || len(req.Capability) > maxOpaqueTokenLength {
		return g.reject(ctx, principal, req, req.RequestID, start, OutcomeFailed,
			&Error{Code: CodeInvalidRequest, Message: "capability is required", Field: "capability"})
	}

	definition, found := g.registry.Get(req.Capability)
	if !found {
		return g.reject(ctx, principal, req, req.RequestID, start, OutcomeDenied,
			newError(CodeCapabilityNotFound, "capability is not available"))
	}
	descriptor := definition.Descriptor

	if descriptor.WorkspaceScoped && req.WorkspaceID == "" {
		return g.reject(ctx, principal, req, req.RequestID, start, OutcomeFailed,
			&Error{Code: CodeInvalidRequest, Message: "workspace_id is required", Field: "workspace_id"})
	}
	if descriptor.RequiredScope != "" && !hasScope(scopes, descriptor.RequiredScope) {
		return g.reject(ctx, principal, req, req.RequestID, start, OutcomeDenied,
			newError(CodePermissionDenied, "the principal lacks the required workspace scope"))
	}
	if !descriptor.AllowsActor(principal.Actor.Type) {
		return g.reject(ctx, principal, req, req.RequestID, start, OutcomeDenied,
			newError(CodeActorNotAllowed, "this actor type cannot invoke the capability"))
	}
	if descriptor.ApprovalRequired {
		return g.reject(ctx, principal, req, req.RequestID, start, OutcomeDenied,
			newError(CodeApprovalRequired, "capability invocation requires approval"))
	}
	if req.IdempotencyKey != "" && !validOpaqueToken(req.IdempotencyKey) {
		return g.reject(ctx, principal, req, req.RequestID, start, OutcomeFailed,
			&Error{Code: CodeInvalidIdempotencyKey, Message: "idempotency_key is invalid", Field: "idempotency_key"})
	}
	switch descriptor.Idempotency {
	case capability.IdempotencyNone:
		if req.IdempotencyKey != "" {
			return g.reject(ctx, principal, req, req.RequestID, start, OutcomeFailed,
				&Error{Code: CodeInvalidRequest, Message: "idempotency_key is not supported for this capability", Field: "idempotency_key"})
		}
	case capability.IdempotencyRequired:
		if req.IdempotencyKey == "" {
			return g.reject(ctx, principal, req, req.RequestID, start, OutcomeFailed,
				&Error{Code: CodeIdempotencyKeyRequired, Message: "idempotency_key is required", Field: "idempotency_key"})
		}
	}

	targetType, targetID := targetFromInput(req.Capability, descriptor.TargetType, req.Input)
	entry, ok := g.newAuditEntry(principal, req, targetType, targetID, start)
	if !ok {
		g.logger.Error("generate audit record ID failed", "request_id", req.RequestID, "capability", req.Capability)
	}
	call := capability.Call{
		RequestID: req.RequestID,
		Principal: principal,
		Scopes:    scopes,
		Input:     append(json.RawMessage(nil), req.Input...),
	}

	if descriptor.Mutating {
		return g.invokeMutation(ctx, principal, req, definition, call, entry, targetType, targetID, start)
	}
	return g.invokeRead(ctx, req, definition, call, entry, targetType, targetID, start)
}

func (g *Gateway) invokeRead(
	ctx context.Context,
	req Request,
	definition capability.Definition,
	call capability.Call,
	entry AuditEntry,
	targetType, targetID string,
	start time.Time,
) Envelope {
	output, err := definition.Handler(ctx, call)
	if err != nil {
		apiErr := mapError(err)
		if apiErr.Code == CodeInternal {
			g.logInternal(req.Capability, req.RequestID, err)
		}
		g.recordAuditFailure(ctx, entry, apiErr)
		return failureEnvelope(req.RequestID, apiErr)
	}
	data, err := json.Marshal(output)
	if err != nil {
		apiErr := newError(CodeInternal, "an internal error occurred")
		g.logInternal(req.Capability, req.RequestID, err)
		g.recordAuditFailure(ctx, entry, apiErr)
		return failureEnvelope(req.RequestID, apiErr)
	}
	if targetID == "" {
		targetID = targetFromOutput(targetType, data)
		entry.TargetID = targetID
	}
	entry.Outcome = OutcomeAllowed
	entry.ErrorCode = ""
	entry.DurationMS = elapsedMillis(start)
	entry.CreatedAt = platform.NormalizeTime(g.clock.Now())
	if entry.ID.Valid() {
		if err := g.store.RecordAudit(ctx, entry); err != nil {
			apiErr := newError(CodeInternal, "an internal error occurred")
			g.logInternal(req.Capability, req.RequestID, err)
			return failureEnvelope(req.RequestID, apiErr)
		}
	}
	return successEnvelope(req.RequestID, data)
}

func (g *Gateway) invokeMutation(
	ctx context.Context,
	principal identity.Principal,
	req Request,
	definition capability.Definition,
	call capability.Call,
	entry AuditEntry,
	targetType, targetID string,
	start time.Time,
) Envelope {
	key := req.IdempotencyKey
	var recordKey IdempotencyKey
	var requestDigest string
	if key != "" {
		recordKey = IdempotencyKey{
			WorkspaceID:   principal.WorkspaceID(),
			PrincipalHash: principalHash(principal.Actor),
			Capability:    req.Capability,
			KeyHash:       idempotencyKeyHash(key),
		}
		requestDigest = requestHash(req.Capability, principal.WorkspaceID(), call.Input)
	}

	var resultData json.RawMessage
	err := g.store.WithinTx(ctx, func(txCtx context.Context) error {
		now := platform.NormalizeTime(g.clock.Now())
		nowMs := platform.UnixMillis(now)
		if _, err := g.store.DeleteExpiredIdempotency(txCtx, now); err != nil {
			return err
		}

		if key != "" {
			record, found, err := g.store.FindIdempotency(txCtx, recordKey)
			if err != nil {
				return err
			}
			if found {
				if record.ExpiresAtMs > nowMs {
					if record.RequestHash != requestDigest {
						return newError(CodeIdempotencyConflict, "idempotency_key was already used for a different request")
					}
					if len(record.ResultJSON) == 0 || !json.Valid(record.ResultJSON) {
						return errors.New("stored idempotency result is invalid")
					}
					resultData = append(json.RawMessage(nil), record.ResultJSON...)
					if entry.TargetID == "" {
						entry.TargetID = targetFromOutput(entry.TargetType, record.ResultJSON)
					}
					entry.Outcome = OutcomeAllowed
					entry.ErrorCode = ""
					entry.Replayed = true
					entry.DurationMS = elapsedMillis(start)
					entry.CreatedAt = now
					return g.store.RecordAudit(txCtx, entry)
				}
				if err := g.store.DeleteIdempotency(txCtx, recordKey); err != nil {
					return err
				}
			}
		}

		output, err := definition.Handler(txCtx, call)
		if err != nil {
			return err
		}
		data, err := json.Marshal(output)
		if err != nil {
			return fmt.Errorf("encode capability response: %w", err)
		}
		if targetID == "" {
			targetID = targetFromOutput(targetType, data)
			entry.TargetID = targetID
		}
		if key != "" {
			record := IdempotencyRecord{
				IdempotencyKey: recordKey,
				RequestHash:    requestDigest,
				ResultJSON:     append(json.RawMessage(nil), data...),
				CreatedAtMs:    nowMs,
				UpdatedAtMs:    nowMs,
				ExpiresAtMs:    platform.UnixMillis(now.Add(g.retention)),
			}
			if err := g.store.SaveIdempotency(txCtx, record); err != nil {
				return err
			}
		}
		resultData = append(json.RawMessage(nil), data...)
		entry.Outcome = OutcomeAllowed
		entry.ErrorCode = ""
		entry.Replayed = false
		entry.DurationMS = elapsedMillis(start)
		entry.CreatedAt = now
		return g.store.RecordAudit(txCtx, entry)
	})
	if err != nil {
		apiErr := mapError(err)
		if apiErr.Code == CodeInternal {
			g.logInternal(req.Capability, req.RequestID, err)
		}
		entry.DurationMS = elapsedMillis(start)
		g.recordAuditFailure(ctx, entry, apiErr)
		return failureEnvelope(req.RequestID, apiErr)
	}
	return successEnvelope(req.RequestID, resultData)
}

func (g *Gateway) resolveScopes(ctx context.Context, principal identity.Principal) ([]capability.Scope, error) {
	resolved, err := g.scopes.Scopes(ctx, principal)
	if err != nil {
		return nil, err
	}
	return normalizeScopes(resolved), nil
}

func normalizeScopes(resolved []capability.Scope) []capability.Scope {
	seen := make(map[capability.Scope]struct{}, len(resolved))
	effective := make([]capability.Scope, 0, len(resolved))
	for _, scope := range resolved {
		if !scope.Valid() {
			continue
		}
		if _, exists := seen[scope]; exists {
			continue
		}
		seen[scope] = struct{}{}
		effective = append(effective, scope)
	}
	return effective
}

func (g *Gateway) rejectInvalidRequest(ctx context.Context, principal identity.Principal, req Request, requestID string, start time.Time, apiErr *Error) Envelope {
	return g.reject(ctx, principal, req, requestID, start, OutcomeFailed, apiErr)
}

func (g *Gateway) reject(
	ctx context.Context,
	principal identity.Principal,
	req Request,
	requestID string,
	start time.Time,
	outcome Outcome,
	apiErr *Error,
) Envelope {
	descriptorTarget := ""
	targetType, targetID := targetFromInput(req.Capability, descriptorTarget, req.Input)
	entry, ok := g.newAuditEntry(principal, req, targetType, targetID, start)
	if !ok {
		g.logger.Error("generate audit record ID failed", "request_id", requestID, "capability", req.Capability)
	}
	entry.Outcome = outcome
	entry.ErrorCode = apiErr.Code
	entry.CreatedAt = platform.NormalizeTime(g.clock.Now())
	if entry.ID.Valid() {
		auditCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), auditWriteTimeout)
		defer cancel()
		if err := g.store.RecordAudit(auditCtx, entry); err != nil {
			g.logger.Error("persist denied audit record failed", "request_id", requestID, "capability", req.Capability)
		}
	}
	return failureEnvelope(requestID, apiErr)
}

func (g *Gateway) recordAuditFailure(ctx context.Context, entry AuditEntry, apiErr *Error) {
	if !entry.ID.Valid() {
		return
	}
	entry.Outcome = outcomeForError(apiErr)
	entry.ErrorCode = apiErr.Code
	entry.Replayed = false
	entry.CreatedAt = platform.NormalizeTime(g.clock.Now())
	auditCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), auditWriteTimeout)
	defer cancel()
	if err := g.store.RecordAudit(auditCtx, entry); err != nil {
		g.logger.Error("persist failed audit record failed", "request_id", entry.RequestID, "capability", entry.Capability)
	}
}

func (g *Gateway) newAuditEntry(principal identity.Principal, req Request, targetType, targetID string, start time.Time) (AuditEntry, bool) {
	id, err := g.ids.NewID()
	if err != nil {
		return AuditEntry{}, false
	}
	var workspaceID *platform.ID
	if principal.Workspace.ID.Valid() {
		value := principal.Workspace.ID
		workspaceID = &value
	}
	duration := time.Since(start).Milliseconds()
	if duration < 0 {
		duration = 0
	}
	return AuditEntry{
		ID:          id,
		WorkspaceID: workspaceID,
		RequestID:   req.RequestID,
		Capability:  req.Capability,
		TargetType:  targetType,
		TargetID:    targetID,
		ActorType:   string(principal.Actor.Type),
		ActorID:     principal.Actor.ID,
		Outcome:     OutcomeFailed,
		DurationMS:  duration,
		CreatedAt:   platform.NormalizeTime(g.clock.Now()),
	}, true
}

func (g *Gateway) requestIDOrGenerate(candidate string) string {
	if validOpaqueToken(candidate) {
		return candidate
	}
	id, err := g.ids.NewID()
	if err == nil {
		return "req_" + id.String()
	}
	return fmt.Sprintf("req_%d", time.Now().UTC().UnixNano())
}

func (g *Gateway) logInternal(capabilityName, requestID string, err error) {
	g.logger.Error("capability execution failed", "request_id", requestID, "capability", capabilityName, "error", err)
}

func hasScope(scopes []capability.Scope, target capability.Scope) bool {
	for _, scope := range scopes {
		if scope == target {
			return true
		}
	}
	return false
}

func elapsedMillis(start time.Time) int64 {
	if start.IsZero() {
		return 0
	}
	duration := time.Since(start).Milliseconds()
	if duration < 0 {
		return 0
	}
	return duration
}

func outcomeForError(apiErr *Error) Outcome {
	if apiErr == nil {
		return OutcomeFailed
	}
	switch apiErr.Code {
	case CodeUnauthenticated, CodePermissionDenied, CodeWorkspaceNotFound, CodeCapabilityNotFound, CodeActorNotAllowed, CodeApprovalRequired:
		return OutcomeDenied
	default:
		return OutcomeFailed
	}
}

func targetFromInput(capabilityName, defaultType string, input json.RawMessage) (string, string) {
	targetType := defaultType
	if targetType == "" {
		if dot := strings.IndexByte(capabilityName, '.'); dot > 0 {
			targetType = capabilityName[:dot]
		}
	}
	var fields map[string]json.RawMessage
	if len(bytes.TrimSpace(input)) == 0 || json.Unmarshal(input, &fields) != nil {
		return targetType, ""
	}
	for _, candidate := range []struct {
		field string
		kind  string
	}{
		{field: "todo_id", kind: "todo"},
		{field: "tag_id", kind: "tag"},
		{field: "target_tag_id", kind: "tag"},
		{field: "consumer_id", kind: "ui_event_consumer"},
		{field: "id", kind: targetType},
	} {
		raw, ok := fields[candidate.field]
		if !ok {
			continue
		}
		var value string
		if json.Unmarshal(raw, &value) == nil && validOpaqueToken(value) {
			return candidate.kind, value
		}
	}
	return targetType, ""
}

func targetFromOutput(defaultType string, output json.RawMessage) string {
	var fields map[string]json.RawMessage
	if json.Unmarshal(output, &fields) != nil {
		return ""
	}
	var value string
	if raw, ok := fields["id"]; ok && json.Unmarshal(raw, &value) == nil {
		return value
	}
	for _, field := range []string{"todo", "target"} {
		raw, ok := fields[field]
		if !ok {
			continue
		}
		var nested struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(raw, &nested) == nil {
			return nested.ID
		}
	}
	return ""
}

func decodeRequestJSON(raw []byte, req *Request) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		return errors.New("request envelope is empty")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(req); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return errors.New("request envelope has trailing data")
	}
	return nil
}

func validOpaqueToken(value string) bool {
	if len(value) == 0 || len(value) > maxOpaqueTokenLength {
		return false
	}
	for i := 0; i < len(value); i++ {
		if value[i] < 0x21 || value[i] > 0x7e {
			return false
		}
	}
	return true
}
