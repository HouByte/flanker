package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/HouByte/flanker/internal/auth"
	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/eventstream"
	"github.com/HouByte/flanker/internal/gateway"
	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/platform"
)

const (
	defaultMaxBodyBytes = 1 << 20
	defaultSSEPoll      = 100 * time.Millisecond
	defaultSSEKeepAlive = 15 * time.Second
	defaultSSEBatchSize = 100
	apiPrefix           = "/flanker/api/v1"
	mcpPath             = "/flanker/mcp"
)

// CapabilityInvoker is the server-side gateway entry point used by transports.
type CapabilityInvoker interface {
	InvokeAuthorized(
		ctx context.Context,
		principal identity.Principal,
		scopes []capability.Scope,
		req gateway.Request,
	) gateway.Envelope
}

// Options configures the REST, SSE, CORS, and MCP route dispatcher.
type Options struct {
	Invoker             CapabilityInvoker
	Auth                *auth.Store
	EventLog            eventstream.EventLog
	MCPHandler          http.Handler
	AllowedOrigins      []string
	Clock               platform.Clock
	IDs                 platform.Generator
	Logger              *slog.Logger
	MaxBodyBytes        int64
	SSEPoll             time.Duration
	SSEKeepAlive        time.Duration
	PortalPrincipal     identity.Principal
	PortalVisitorSecret []byte
}

// Server dispatches the product HTTP namespace, authenticated REST/SSE routes, and MCP.
type Server struct {
	invoker             CapabilityInvoker
	auth                *auth.Store
	events              eventstream.EventLog
	mcp                 http.Handler
	cors                corsPolicy
	clock               platform.Clock
	ids                 platform.Generator
	logger              *slog.Logger
	maxBodyBytes        int64
	ssePoll             time.Duration
	sseKeepAlive        time.Duration
	portalPrincipal     identity.Principal
	portalVisitorSecret []byte
}

// New validates options and creates the HTTP transport server.
func New(options Options) (*Server, error) {
	if options.Invoker == nil {
		return nil, errors.New("capability invoker is required")
	}
	if options.Auth == nil {
		return nil, errors.New("auth store is required")
	}
	if options.EventLog == nil {
		return nil, errors.New("event log is required")
	}
	if options.Clock == nil {
		options.Clock = platform.SystemClock{}
	}
	if options.IDs == nil {
		options.IDs = platform.NewULIDGenerator()
	}
	if options.Logger == nil {
		options.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if options.MaxBodyBytes <= 0 {
		options.MaxBodyBytes = defaultMaxBodyBytes
	}
	if options.SSEPoll <= 0 {
		options.SSEPoll = defaultSSEPoll
	}
	if options.SSEKeepAlive <= 0 {
		options.SSEKeepAlive = defaultSSEKeepAlive
	}
	cors, err := newCORSPolicy(options.AllowedOrigins)
	if err != nil {
		return nil, fmt.Errorf("configure CORS origins: %w", err)
	}
	return &Server{
		invoker:             options.Invoker,
		auth:                options.Auth,
		events:              options.EventLog,
		mcp:                 options.MCPHandler,
		cors:                cors,
		clock:               options.Clock,
		ids:                 options.IDs,
		logger:              options.Logger,
		maxBodyBytes:        options.MaxBodyBytes,
		ssePoll:             options.SSEPoll,
		sseKeepAlive:        options.SSEKeepAlive,
		portalPrincipal:     options.PortalPrincipal,
		portalVisitorSecret: append([]byte(nil), options.PortalVisitorSecret...),
	}, nil
}

// ServeHTTP routes only product namespace paths and rejects root or unknown paths.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	requestID := s.nextRequestID()
	if s.cors.handle(w, r, requestID) {
		return
	}
	if s.servePortalStatic(w, r, requestID) {
		return
	}
	if s.servePortalAPI(w, r, requestID) {
		return
	}
	if r.URL.Path == mcpPath {
		if s.mcp == nil {
			writeProblem(w, r, requestID, problemSpec{status: http.StatusNotFound, code: "not_found", title: "Not found", detail: "resource was not found"})
			return
		}
		s.mcp.ServeHTTP(w, r)
		return
	}
	if r.URL.Path == apiPrefix || strings.HasPrefix(r.URL.Path, apiPrefix+"/") {
		s.serveAPI(w, r, requestID)
		return
	}
	writeProblem(w, r, requestID, problemSpec{status: http.StatusNotFound, code: "not_found", title: "Not found", detail: "resource was not found"})
}

func (s *Server) authenticate(w http.ResponseWriter, r *http.Request, requestID string) (auth.Grant, bool) {
	grant, err := s.auth.ResolveAPIKey(r.Header.Values("X-API-Key"))
	if err != nil {
		writeProblem(w, r, requestID, problemSpec{
			status: http.StatusUnauthorized, code: gateway.CodeUnauthenticated,
			title: "Authentication required", detail: "a valid X-API-Key header is required",
		})
		return auth.Grant{}, false
	}
	return grant, true
}

func (s *Server) nextRequestID() string {
	if s != nil && s.ids != nil {
		if id, err := s.ids.NewID(); err == nil {
			return "req_" + id.String()
		}
	}
	return fmt.Sprintf("req_%d", time.Now().UTC().UnixNano())
}

type responseEnvelope struct {
	RequestID string `json:"request_id"`
	Data      any    `json:"data"`
}

func writeJSON(w http.ResponseWriter, status int, requestID string, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = writeEncodedJSON(w, responseEnvelope{RequestID: requestID, Data: data})
}

func writeEncodedJSON(w io.Writer, value any) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = w.Write(append(encoded, '\n'))
	return err
}
