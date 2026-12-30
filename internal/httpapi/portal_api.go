package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/gateway"
	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/portal"
)

const (
	portalAPIPrefix         = "/flanker/portal/api/v1"
	portalVisitorCookie     = "flanker_visitor"
	portalVisitorCookiePath = "/flanker/portal"
	portalVisitorMaxAge     = 365 * 24 * 60 * 60
)

type portalPathKind uint8

const (
	portalPathAgents portalPathKind = iota + 1
	portalPathSettings
	portalPathAgent
	portalPathAgentSessions
	portalPathSessions
	portalPathSession
	portalPathSessionMessages
	portalPathSessionEvents
)

type portalPath struct {
	kind    portalPathKind
	slug    string
	session string
}

type portalVisitor struct {
	id          string
	key         string
	ip          string
	localAccess bool
}

func parsePortalAPIPath(path string) (portalPath, bool) {
	if !strings.HasPrefix(path, portalAPIPrefix+"/") {
		return portalPath{}, false
	}
	rest := strings.TrimPrefix(path, portalAPIPrefix+"/")
	parts := strings.Split(rest, "/")
	for _, part := range parts {
		if part == "" {
			return portalPath{}, false
		}
	}
	switch {
	case len(parts) == 1 && parts[0] == "agents":
		return portalPath{kind: portalPathAgents}, true
	case len(parts) == 1 && parts[0] == "settings":
		return portalPath{kind: portalPathSettings}, true
	case len(parts) == 1 && parts[0] == "sessions":
		return portalPath{kind: portalPathSessions}, true
	case len(parts) == 2 && parts[0] == "agents":
		return portalPath{kind: portalPathAgent, slug: parts[1]}, true
	case len(parts) == 2 && parts[0] == "sessions":
		return portalPath{kind: portalPathSession, session: parts[1]}, true
	case len(parts) == 3 && parts[0] == "agents" && parts[2] == "sessions":
		return portalPath{kind: portalPathAgentSessions, slug: parts[1]}, true
	case len(parts) == 3 && parts[0] == "sessions" && parts[2] == "messages":
		return portalPath{kind: portalPathSessionMessages, session: parts[1]}, true
	case len(parts) == 3 && parts[0] == "sessions" && parts[2] == "events":
		return portalPath{kind: portalPathSessionEvents, session: parts[1]}, true
	default:
		return portalPath{}, false
	}
}

func allowedPortalMethods(kind portalPathKind) []string {
	switch kind {
	case portalPathAgents, portalPathSettings, portalPathAgent, portalPathSessions, portalPathSession, portalPathSessionEvents:
		return []string{http.MethodGet}
	case portalPathAgentSessions, portalPathSessionMessages:
		return []string{http.MethodPost}
	default:
		return nil
	}
}

func (s *Server) servePortalAPI(w http.ResponseWriter, r *http.Request, requestID string) bool {
	if r.URL.Path != portalAPIPrefix && !strings.HasPrefix(r.URL.Path, portalAPIPrefix+"/") {
		return false
	}
	path, ok := parsePortalAPIPath(r.URL.Path)
	if !ok {
		writeProblem(w, r, requestID, problemSpec{
			status: http.StatusNotFound, code: gateway.CodeNotFound,
			title: "Not found", detail: "resource was not found",
		})
		return true
	}
	methods := allowedPortalMethods(path.kind)
	if !containsString(methods, r.Method) {
		w.Header().Set("Allow", strings.Join(methods, ", "))
		writeProblem(w, r, requestID, problemSpec{
			status: http.StatusMethodNotAllowed, code: "method_not_allowed",
			title: "Method not allowed", detail: "method is not allowed for this resource",
		})
		return true
	}
	if !s.portalReady() {
		writeProblem(w, r, requestID, problemSpec{
			status: http.StatusServiceUnavailable, code: "portal_unavailable",
			title: "Portal unavailable", detail: "the portal transport is not configured",
		})
		return true
	}

	route := routeContext{requestID: requestID, req: r, resp: w}
	switch path.kind {
	case portalPathAgents:
		s.handlePortalAgents(route)
	case portalPathSettings:
		s.handlePortalSettings(route)
	case portalPathAgent:
		s.handlePortalAgent(route, path.slug)
	case portalPathAgentSessions:
		s.handlePortalAgentSessionCreate(route, path.slug)
	case portalPathSessions:
		s.handlePortalSessions(route)
	case portalPathSession:
		s.handlePortalSession(route, path.session)
	case portalPathSessionMessages:
		s.handlePortalSessionMessageCreate(route, path.session)
	case portalPathSessionEvents:
		s.handlePortalSessionEvents(route, path.session)
	}
	return true
}

func (s *Server) portalReady() bool {
	return s != nil && s.portalPrincipal.User.ID.Valid() && len(s.portalVisitorSecret) == 32
}

func (s *Server) invokePortal(
	ctx context.Context,
	requestID string,
	scope capability.Scope,
	capabilityName string,
	input json.RawMessage,
	idempotencyKey string,
) gateway.Envelope {
	if !s.portalReady() {
		return gateway.Envelope{
			RequestID: requestID,
			Error: &gateway.Error{
				Code:    "portal_unavailable",
				Message: "the portal transport is not configured",
			},
		}
	}
	if len(strings.TrimSpace(string(input))) == 0 {
		input = json.RawMessage(`{}`)
	}
	return s.invoker.InvokeAuthorized(ctx, s.portalPrincipal, []capability.Scope{scope}, gateway.Request{
		RequestID:      requestID,
		Capability:     capabilityName,
		Input:          input,
		IdempotencyKey: idempotencyKey,
	})
}

func (s *Server) handlePortalSettings(route routeContext) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	response := s.invokePortal(route.req.Context(), route.requestID, capability.ScopePortalRead,
		portal.CapabilitySettingsGet, mapInput(nil), "")
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	var settings portal.PortalSettingsDTO
	if err := json.Unmarshal(response.Data, &settings); err != nil {
		s.writeInternal(route)
		return
	}
	writeJSON(route.resp, http.StatusOK, route.requestID, portal.PublicPortalSettingsDTO{
		PortalName: settings.PortalName,
	})
}

func (s *Server) handlePortalAgents(route routeContext) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	agents, err := s.listPublicAgents(route)
	if err != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, err)
		return
	}
	writeJSON(route.resp, http.StatusOK, route.requestID, portal.PublicAgentListDTO{Items: agents})
}

func (s *Server) listPublicAgents(route routeContext) ([]portal.PublicAgentDTO, *gateway.Error) {
	agents := []portal.PublicAgentDTO{}
	cursor := ""
	for {
		input := map[string]any{
			"public_only":  true,
			"local_access": portalLocalAccess(route.req),
			"limit":        portal.MaxListLimit,
		}
		if cursor != "" {
			input["cursor"] = cursor
		}
		response := s.invokePortal(route.req.Context(), route.requestID, capability.ScopePortalRead,
			portal.CapabilityPublicationList, mapInput(input), "")
		if response.Error != nil {
			return nil, response.Error
		}
		var page portal.PublicationPageDTO
		if err := json.Unmarshal(response.Data, &page); err != nil {
			return nil, &gateway.Error{Code: gateway.CodeInternal, Message: "an internal error occurred"}
		}
		for _, item := range page.Items {
			agents = append(agents, portal.PublicAgentDTO{
				Slug:        item.Slug,
				Name:        item.PortalName,
				Description: item.PortalDesc,
				QuickLinks:  append([]portal.QuickLink(nil), item.QuickLinks...),
			})
		}
		if !page.HasMore || page.NextCursor == nil || *page.NextCursor == "" {
			return agents, nil
		}
		cursor = *page.NextCursor
	}
}

func (s *Server) handlePortalAgent(route routeContext, slug string) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	if portal.ValidateSlug(slug) != nil {
		writePortalAPINotFound(route)
		return
	}
	response := s.invokePortal(route.req.Context(), route.requestID, capability.ScopePortalRead,
		portal.CapabilityPublicationGet, mapInput(map[string]any{
			"slug":         slug,
			"public_only":  true,
			"local_access": portalLocalAccess(route.req),
		}), "")
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	var publication portal.PublicationDTO
	if err := json.Unmarshal(response.Data, &publication); err != nil {
		s.writeInternal(route)
		return
	}
	writeJSON(route.resp, http.StatusOK, route.requestID, portal.PublicAgentDTO{
		Slug:        publication.Slug,
		Name:        publication.PortalName,
		Description: publication.PortalDesc,
		QuickLinks:  append([]portal.QuickLink(nil), publication.QuickLinks...),
	})
}

func (s *Server) handlePortalAgentSessionCreate(route routeContext, slug string) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	if _, err := readJSONObject(route.resp, route.req, s.maxBodyBytes, true, emptyFields); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	if portal.ValidateSlug(slug) != nil {
		writePortalAPINotFound(route)
		return
	}
	idem, err := idempotencyKey(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	visitor, err := s.portalVisitorForCreate(route.req)
	if err != nil {
		s.writeInternal(route)
		return
	}
	response := s.invokePortal(route.req.Context(), route.requestID, capability.ScopePortalWrite,
		portal.CapabilitySessionCreate, mapInput(map[string]any{
			"slug":         slug,
			"visitor_key":  visitor.key,
			"visitor_ip":   visitor.ip,
			"local_access": visitor.localAccess,
		}), idem)
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	id, ok := responseID(response.Data)
	if !ok {
		s.writeInternal(route)
		return
	}
	writePortalVisitorCookie(route.resp, route.req, visitor.id)
	route.resp.Header().Set("Location", portalAPIPrefix+"/sessions/"+id)
	writeJSON(route.resp, http.StatusCreated, route.requestID, response.Data)
}

func (s *Server) handlePortalSessions(route routeContext) {
	query, err := parseQuery(route.req, map[string]queryRule{
		"limit":  {kind: queryInteger, bounded: true, min: 1, max: portal.MaxListLimit},
		"cursor": {kind: queryString},
	})
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	visitor, ok := s.existingPortalVisitor(route.req)
	if !ok {
		writeJSON(route.resp, http.StatusOK, route.requestID, portal.SessionPageDTO{
			Items: []portal.SessionDTO{}, NextCursor: nil, HasMore: false,
		})
		return
	}
	input := map[string]any{"visitor_key": visitor.key}
	if value, exists := query["limit"]; exists {
		input["limit"] = value
	}
	if value, exists := query["cursor"]; exists {
		input["cursor"] = value
	}
	response := s.invokePortal(route.req.Context(), route.requestID, capability.ScopePortalRead,
		portal.CapabilitySessionList, mapInput(input), "")
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	writeJSON(route.resp, http.StatusOK, route.requestID, response.Data)
}

func (s *Server) handlePortalSession(route routeContext, sessionRaw string) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	visitor, ok := s.existingPortalVisitor(route.req)
	if !ok {
		writePortalAPINotFound(route)
		return
	}
	sessionID, err := platform.ParseID(sessionRaw)
	if err != nil {
		writePortalAPIInvalidSession(route)
		return
	}
	response := s.invokePortal(route.req.Context(), route.requestID, capability.ScopePortalRead,
		portal.CapabilitySessionGet, mapInput(map[string]any{
			"session_id":  sessionID.String(),
			"visitor_key": visitor.key,
		}), "")
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	writeJSON(route.resp, http.StatusOK, route.requestID, response.Data)
}

func (s *Server) handlePortalSessionMessageCreate(route routeContext, sessionRaw string) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	visitor, ok := s.existingPortalVisitor(route.req)
	if !ok {
		writePortalAPINotFound(route)
		return
	}
	sessionID, err := platform.ParseID(sessionRaw)
	if err != nil {
		writePortalAPIInvalidSession(route)
		return
	}
	body, err := readJSONObject(route.resp, route.req, s.maxBodyBytes, false, fieldSet("message"))
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	idem, err := idempotencyKey(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	input, err := marshalCapabilityInput(body, map[string]any{
		"session_id":  sessionID.String(),
		"visitor_key": visitor.key,
	})
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	response := s.invokePortal(route.req.Context(), route.requestID, capability.ScopePortalWrite,
		portal.CapabilityMessageCreate, input, idem)
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	writeJSON(route.resp, http.StatusAccepted, route.requestID, response.Data)
}

func (s *Server) handlePortalSessionEvents(route routeContext, sessionRaw string) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	if !acceptsEventStream(route.req) {
		writeProblem(route.resp, route.req, route.requestID, problemSpec{
			status: http.StatusNotAcceptable, code: "not_acceptable",
			title: "Not acceptable", detail: "Accept must allow text/event-stream",
		})
		return
	}
	visitor, ok := s.existingPortalVisitor(route.req)
	if !ok {
		writePortalAPINotFound(route)
		return
	}
	sessionID, err := platform.ParseID(sessionRaw)
	if err != nil {
		writePortalAPIInvalidSession(route)
		return
	}
	if s.events == nil {
		s.writeInternal(route)
		return
	}
	cursor, err := s.events.LatestSequence(route.req.Context())
	if err != nil {
		s.writeInternal(route)
		return
	}
	input := mapInput(map[string]any{
		"session_id":  sessionID.String(),
		"visitor_key": visitor.key,
	})
	initial := s.invokePortal(route.req.Context(), route.requestID, capability.ScopePortalRead,
		portal.CapabilitySessionGet, input, "")
	if initial.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, initial.Error)
		return
	}
	flusher, ok := route.resp.(http.Flusher)
	if !ok {
		s.writeInternal(route)
		return
	}
	route.resp.Header().Set("Content-Type", "text/event-stream")
	route.resp.Header().Set("Cache-Control", "no-cache, no-transform")
	route.resp.Header().Set("X-Accel-Buffering", "no")
	route.resp.Header().Set("X-Content-Type-Options", "nosniff")
	route.resp.WriteHeader(http.StatusOK)
	if _, err := route.resp.Write([]byte(": connected\n\n")); err != nil {
		return
	}
	if err := writePortalSSE(route.resp, "session.updated", initial.Data); err != nil {
		return
	}
	flusher.Flush()

	ctx := route.req.Context()
	pollTimer := time.NewTimer(s.ssePoll)
	defer pollTimer.Stop()
	keepAliveTimer := time.NewTimer(s.sseKeepAlive)
	defer keepAliveTimer.Stop()

	for {
		events, err := s.events.ListEventsAfter(ctx, cursor, defaultSSEBatchSize)
		if err != nil {
			return
		}
		if len(events) > 0 {
			for _, event := range events {
				cursor = event.Sequence
				if event.AggregateType != outbox.AggregateAgentRun || portalEventSessionID(event) != sessionID.String() {
					continue
				}
				updated := s.invokePortal(ctx, route.requestID, capability.ScopePortalRead,
					portal.CapabilitySessionGet, input, "")
				if updated.Error != nil {
					return
				}
				if err := writePortalSSE(route.resp, "session.updated", updated.Data); err != nil {
					return
				}
			}
			flusher.Flush()
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-pollTimer.C:
			pollTimer.Reset(s.ssePoll)
		case <-keepAliveTimer.C:
			if _, err := route.resp.Write([]byte(": keepalive\n\n")); err != nil {
				return
			}
			flusher.Flush()
			keepAliveTimer.Reset(s.sseKeepAlive)
		}
	}
}

func portalEventSessionID(event outbox.Event) string {
	var payload struct {
		SessionID string `json:"session_id"`
	}
	if json.Unmarshal(event.Payload, &payload) != nil {
		return ""
	}
	return payload.SessionID
}

func writePortalSSE(w http.ResponseWriter, eventName string, data json.RawMessage) error {
	if !json.Valid(data) {
		return fmt.Errorf("portal SSE data is not valid JSON")
	}
	if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", eventName, compactJSON(data)); err != nil {
		return err
	}
	return nil
}

func compactJSON(data json.RawMessage) string {
	var buffer bytes.Buffer
	if err := json.Compact(&buffer, data); err != nil {
		return string(data)
	}
	return buffer.String()
}

func (s *Server) portalVisitorForCreate(r *http.Request) (portalVisitor, error) {
	if visitor, ok := s.existingPortalVisitor(r); ok {
		return visitor, nil
	}
	visitorID, err := portal.NewVisitorID()
	if err != nil {
		return portalVisitor{}, err
	}
	return s.buildPortalVisitor(r, visitorID), nil
}

func (s *Server) existingPortalVisitor(r *http.Request) (portalVisitor, bool) {
	if !s.portalReady() {
		return portalVisitor{}, false
	}
	cookie, err := r.Cookie(portalVisitorCookie)
	if err != nil || !portal.ValidateVisitorID(cookie.Value) {
		return portalVisitor{}, false
	}
	return s.buildPortalVisitor(r, cookie.Value), true
}

func (s *Server) buildPortalVisitor(r *http.Request, visitorID string) portalVisitor {
	ip := portal.ClientIP(r.RemoteAddr)
	visitorIP := ip
	if visitorIP == "" {
		visitorIP = "unknown"
	}
	return portalVisitor{
		id:          visitorID,
		key:         portal.DeriveVisitorKey(s.portalVisitorSecret, visitorID, visitorIP, r.UserAgent()),
		ip:          visitorIP,
		localAccess: portal.IsLoopback(ip),
	}
}

func writePortalVisitorCookie(w http.ResponseWriter, r *http.Request, visitorID string) {
	http.SetCookie(w, &http.Cookie{
		Name:     portalVisitorCookie,
		Value:    visitorID,
		Path:     portalVisitorCookiePath,
		MaxAge:   portalVisitorMaxAge,
		HttpOnly: true,
		Secure:   r.TLS != nil,
		SameSite: http.SameSiteLaxMode,
	})
}

func portalLocalAccess(r *http.Request) bool {
	return portal.IsLoopback(portal.ClientIP(r.RemoteAddr))
}

func writePortalAPINotFound(route routeContext) {
	writeProblem(route.resp, route.req, route.requestID, problemSpec{
		status: http.StatusNotFound, code: gateway.CodeNotFound,
		title: "Not found", detail: "resource was not found",
	})
}

func writePortalAPIInvalidSession(route routeContext) {
	writeProblem(route.resp, route.req, route.requestID, problemSpec{
		status: http.StatusBadRequest, code: gateway.CodeInvalidRequest,
		title: "Invalid request", detail: "session_id must be a canonical ULID",
		field: "session_id", fieldCode: "invalid_id",
	})
}

func mapInput(values map[string]any) json.RawMessage {
	encoded, err := json.Marshal(values)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return encoded
}
