package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"

	sdkauth "github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/HouByte/flanker/internal/auth"
	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/eventstream"
	"github.com/HouByte/flanker/internal/gateway"
	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/platform"
)

const (
	defaultPollInterval = 75 * time.Millisecond
	defaultNotifyBatch  = 200
	grantExtraKey       = "flanker_grant"
)

// DescriptorSource exposes immutable capability metadata for MCP discovery.
type DescriptorSource interface {
	Descriptors() []capability.Descriptor
}

// CapabilityInvoker is the server-side gateway entry point used by MCP handlers.
type CapabilityInvoker interface {
	InvokeAuthorized(
		ctx context.Context,
		principal identity.Principal,
		scopes []capability.Scope,
		req gateway.Request,
	) gateway.Envelope
}

// Options configures the Streamable HTTP MCP server.
type Options struct {
	Invoker      CapabilityInvoker
	Auth         *auth.Store
	EventLog     eventstream.EventLog
	Descriptors  DescriptorSource
	Clock        platform.Clock
	IDs          platform.Generator
	Logger       *slog.Logger
	PollInterval time.Duration
}

type boundServer struct {
	workspaceID platform.ID
	server      *mcp.Server
}

// Server owns MCP sessions, tools, resources, and outbox-driven resource notifications.
type Server struct {
	invoker      CapabilityInvoker
	auth         *auth.Store
	events       eventstream.EventLog
	clock        platform.Clock
	ids          platform.Generator
	logger       *slog.Logger
	pollInterval time.Duration
	tools        []toolSpec
	handler      http.Handler

	mu      sync.Mutex
	servers map[string]*boundServer
	cursors map[platform.ID]int64
}

// New validates dependencies and creates the MCP HTTP handler.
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
	if options.Descriptors == nil {
		return nil, errors.New("capability descriptors are required")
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
	if options.PollInterval <= 0 {
		options.PollInterval = defaultPollInterval
	}
	tools, err := buildToolSpecs(options.Descriptors.Descriptors())
	if err != nil {
		return nil, err
	}
	server := &Server{
		invoker:      options.Invoker,
		auth:         options.Auth,
		events:       options.EventLog,
		clock:        options.Clock,
		ids:          options.IDs,
		logger:       options.Logger,
		pollInterval: options.PollInterval,
		tools:        tools,
		servers:      make(map[string]*boundServer),
		cursors:      make(map[platform.ID]int64),
	}
	streamable := mcp.NewStreamableHTTPHandler(server.getServer, &mcp.StreamableHTTPOptions{
		Logger:                     options.Logger,
		MaxRequestBodyBytes:        1 << 20,
		SessionTimeout:             30 * time.Minute,
		StreamKeepAlive:            10 * time.Second,
		DisableLocalhostProtection: false,
	})
	server.handler = server.protect(streamable)
	return server, nil
}

// Handler returns the authenticated Streamable HTTP MCP handler.
func (s *Server) Handler() http.Handler {
	if s == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "mcp server is unavailable", http.StatusServiceUnavailable)
		})
	}
	return s.handler
}

func (s *Server) protect(next http.Handler) http.Handler {
	bridge := sdkauth.RequireBearerToken(func(_ context.Context, key string, _ *http.Request) (*sdkauth.TokenInfo, error) {
		grant, err := s.auth.ResolveKey(key)
		if err != nil {
			return nil, sdkauth.ErrInvalidToken
		}
		return &sdkauth.TokenInfo{
			UserID: grant.Fingerprint(),
			Scopes: grant.ScopeStrings(),
			Extra:  map[string]any{grantExtraKey: grant},
		}, nil
	}, &sdkauth.RequireBearerTokenOptions{AllowMissingExpiration: true})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		info := sdkauth.TokenInfoFromContext(r.Context())
		if info == nil {
			http.Error(w, "unauthenticated", http.StatusUnauthorized)
			return
		}
		grant, ok := info.Extra[grantExtraKey].(auth.Grant)
		if !ok {
			http.Error(w, "unauthenticated", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r.WithContext(auth.WithGrant(r.Context(), grant)))
	}))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key, ok := auth.ParseAPIKeyHeader(r.Header.Values("X-API-Key"))
		if !ok {
			http.Error(w, "invalid API key", http.StatusUnauthorized)
			return
		}
		if _, err := s.auth.ResolveKey(key); err != nil {
			http.Error(w, "invalid API key", http.StatusUnauthorized)
			return
		}
		// The SDK's bearer middleware owns session-hijack context. Feed it a
		// synthetic internal header only; clients authenticate exclusively with
		// X-API-Key and any client-supplied Authorization header is discarded.
		internal := r.Clone(r.Context())
		internal.Header = r.Header.Clone()
		internal.Header.Del("Authorization")
		internal.Header.Set("Authorization", "Bearer "+key)
		bridge.ServeHTTP(w, internal)
	})
}

func (s *Server) getServer(req *http.Request) *mcp.Server {
	grant, ok := auth.GrantFromContext(req.Context())
	if !ok {
		return nil
	}
	key := grant.Fingerprint()
	s.mu.Lock()
	if existing, found := s.servers[key]; found {
		s.mu.Unlock()
		return existing.server
	}
	s.mu.Unlock()

	workspaceID := grant.Principal.WorkspaceID()
	latest, latestErr := s.events.LatestSequence(req.Context(), workspaceID)
	if latestErr != nil && s.logger != nil {
		s.logger.Error("load MCP initial event cursor failed", "workspace_id", workspaceID.String(), "error", latestErr)
	}
	bound := s.newBoundServer(grant)

	s.mu.Lock()
	if existing, found := s.servers[key]; found {
		s.mu.Unlock()
		return existing.server
	}
	s.servers[key] = bound
	if latestErr == nil {
		if _, initialized := s.cursors[workspaceID]; !initialized {
			s.cursors[workspaceID] = latest
		}
	}
	s.mu.Unlock()
	return bound.server
}

func (s *Server) newBoundServer(grant auth.Grant) *boundServer {
	server := mcp.NewServer(&mcp.Implementation{
		Name: "flanker", Version: "0.1.0",
	}, &mcp.ServerOptions{
		Instructions: "FLANKER Todo tools and resources. The authenticated access key selects the Workspace; do not pass workspace_id. Mutations require expected_revision and honor capability idempotency rules.",
		Logger:       s.logger,
		Capabilities: &mcp.ServerCapabilities{
			Tools:     &mcp.ToolCapabilities{},
			Resources: &mcp.ResourceCapabilities{Subscribe: true},
		},
		SubscribeHandler: func(_ context.Context, req *mcp.SubscribeRequest) error {
			if req == nil || req.Params == nil {
				return errors.New("resource URI is required")
			}
			return s.validateSubscriptionURI(grant, req.Params.URI)
		},
		UnsubscribeHandler: func(_ context.Context, req *mcp.UnsubscribeRequest) error {
			if req == nil || req.Params == nil {
				return errors.New("resource URI is required")
			}
			return s.validateSubscriptionURI(grant, req.Params.URI)
		},
	})
	for _, spec := range s.tools {
		spec := spec
		server.AddTool(spec.tool(), func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return s.handleToolCall(ctx, grant, spec, req)
		})
	}
	server.AddResourceTemplate(&mcp.ResourceTemplate{
		Name:        "workspace_todos",
		Title:       "Workspace Todos",
		Description: "Cursor-paginated Todo collection for one workspace.",
		URITemplate: collectionURITemplate,
		MIMEType:    "application/json",
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return s.readResource(ctx, grant, req)
	})
	server.AddResourceTemplate(&mcp.ResourceTemplate{
		Name:        "todo",
		Title:       "Todo",
		Description: "One Todo with tags and links.",
		URITemplate: itemURITemplate,
		MIMEType:    "application/json",
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return s.readResource(ctx, grant, req)
	})
	return &boundServer{workspaceID: grant.Principal.WorkspaceID(), server: server}
}

func (s *Server) invoke(
	ctx context.Context,
	grant auth.Grant,
	capabilityName string,
	workspaceID string,
	input []byte,
	idempotencyKey string,
) gateway.Envelope {
	requestID := s.nextRequestID()
	encoded := append([]byte(nil), input...)
	if len(encoded) == 0 {
		encoded = []byte(`{}`)
	}
	return s.invoker.InvokeAuthorized(ctx, mcpPrincipal(grant), grant.Scopes, gateway.Request{
		RequestID:      requestID,
		WorkspaceID:    workspaceID,
		Capability:     capabilityName,
		Input:          encoded,
		IdempotencyKey: idempotencyKey,
	})
}

func mcpPrincipal(grant auth.Grant) identity.Principal {
	principal := grant.Principal
	principal.Actor = identity.Actor{Type: identity.ActorMCPClient, ID: mcpClientID(grant)}
	return principal
}

func mcpClientID(grant auth.Grant) string {
	return grant.Fingerprint()
}

func (s *Server) nextRequestID() string {
	if id, err := s.ids.NewID(); err == nil {
		return "req_" + id.String()
	}
	return fmt.Sprintf("req_%d", time.Now().UTC().UnixNano())
}
