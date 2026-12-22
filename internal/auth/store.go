package auth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"sort"
	"strings"
	"sync"
	"unicode"

	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/platform"
)

const maxTokenLength = 512

// ErrUnauthenticated hides whether a bearer token is missing, malformed, or unknown.
var ErrUnauthenticated = errors.New("unauthenticated")

// Grant is the server-owned authorization bound to an authenticated bearer token.
type Grant struct {
	Principal identity.Principal
	Scopes    []capability.Scope
}

// Validate checks principal, workspace, and scope invariants.
func (g Grant) Validate() error {
	if err := g.Principal.Validate(); err != nil {
		return err
	}
	for _, scope := range g.Scopes {
		if !scope.Valid() {
			return errors.New("grant contains an unsupported scope")
		}
	}
	return nil
}

// Clone returns an independent copy of the grant.
func (g Grant) Clone() Grant {
	return Grant{
		Principal: g.Principal,
		Scopes:    append([]capability.Scope(nil), g.Scopes...),
	}
}

// HasScope reports whether the grant contains scope.
func (g Grant) HasScope(scope capability.Scope) bool {
	for _, candidate := range g.Scopes {
		if candidate == scope {
			return true
		}
	}
	return false
}

// ScopeStrings returns the grant's scopes as stable strings.
func (g Grant) ScopeStrings() []string {
	result := make([]string, 0, len(g.Scopes))
	for _, scope := range g.Scopes {
		result = append(result, string(scope))
	}
	return result
}

// Fingerprint returns a stable non-secret identifier for the grant.
func (g Grant) Fingerprint() string {
	var builder strings.Builder
	builder.WriteString(g.Principal.WorkspaceID().String())
	builder.WriteByte('|')
	builder.WriteString(g.Principal.User.ID.String())
	builder.WriteByte('|')
	builder.WriteString(string(g.Principal.Actor.Type))
	builder.WriteByte('|')
	builder.WriteString(g.Principal.Actor.ID)
	scopes := g.ScopeStrings()
	sort.Strings(scopes)
	for _, scope := range scopes {
		builder.WriteByte('|')
		builder.WriteString(scope)
	}
	sum := sha256.Sum256([]byte(builder.String()))
	return hex.EncodeToString(sum[:])
}

type tokenRecord struct {
	hash  [sha256.Size]byte
	grant Grant
}

// Store resolves bearer tokens from in-memory hashed records.
type Store struct {
	mu      sync.RWMutex
	records []tokenRecord
}

// NewStore creates an empty token store.
func NewStore() *Store {
	return &Store{}
}

// AddToken hashes token and binds it to grant. Raw tokens are never retained.
func (s *Store) AddToken(token string, grant Grant) error {
	if s == nil {
		return errors.New("auth store is nil")
	}
	if !validToken(token) {
		return errors.New("token must be 1-512 printable ASCII characters without whitespace")
	}
	grant = grant.Clone()
	if err := grant.Validate(); err != nil {
		return err
	}
	sum := sha256.Sum256([]byte(token))

	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.records {
		if subtle.ConstantTimeCompare(s.records[i].hash[:], sum[:]) == 1 {
			if s.records[i].grant.Fingerprint() != grant.Fingerprint() {
				return errors.New("token is already bound to a different grant")
			}
			s.records[i].grant = grant
			return nil
		}
	}
	s.records = append(s.records, tokenRecord{hash: sum, grant: grant})
	return nil
}

// ResolveAuthorization resolves one strict Authorization header value.
func (s *Store) ResolveAuthorization(values []string) (Grant, error) {
	token, ok := ParseAuthorizationHeader(values)
	if !ok {
		return Grant{}, ErrUnauthenticated
	}
	return s.ResolveToken(token)
}

// ResolveToken resolves a raw bearer token without retaining it.
func (s *Store) ResolveToken(token string) (Grant, error) {
	if s == nil || !validToken(token) {
		return Grant{}, ErrUnauthenticated
	}
	sum := sha256.Sum256([]byte(token))

	s.mu.RLock()
	defer s.mu.RUnlock()
	matched := -1
	for i := range s.records {
		if subtle.ConstantTimeCompare(s.records[i].hash[:], sum[:]) == 1 {
			matched = i
		}
	}
	if matched < 0 {
		return Grant{}, ErrUnauthenticated
	}
	return s.records[matched].grant.Clone(), nil
}

// Grants returns copies of every active grant.
func (s *Store) Grants() []Grant {
	if s == nil {
		return []Grant{}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	grants := make([]Grant, 0, len(s.records))
	for _, record := range s.records {
		grants = append(grants, record.grant.Clone())
	}
	return grants
}

// ParseAuthorizationHeader parses exactly one strict "Bearer <token>" header.
func ParseAuthorizationHeader(values []string) (string, bool) {
	if len(values) != 1 {
		return "", false
	}
	raw := values[0]
	const prefix = "bearer "
	if len(raw) <= len(prefix) || !strings.EqualFold(raw[:len(prefix)], prefix) {
		return "", false
	}
	token := raw[len(prefix):]
	if !validToken(token) {
		return "", false
	}
	return token, true
}

func validToken(token string) bool {
	if token == "" || len(token) > maxTokenLength {
		return false
	}
	for _, r := range token {
		if r > unicode.MaxASCII || unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// NormalizeScopes validates, deduplicates, and orders scopes.
func NormalizeScopes(scopes []capability.Scope) ([]capability.Scope, error) {
	seen := make(map[capability.Scope]struct{}, len(scopes))
	for _, scope := range scopes {
		if !scope.Valid() {
			return nil, errors.New("unsupported workspace scope")
		}
		seen[scope] = struct{}{}
	}
	ordered := make([]capability.Scope, 0, len(seen))
	for _, scope := range capability.AllScopes() {
		if _, ok := seen[scope]; ok {
			ordered = append(ordered, scope)
		}
	}
	return ordered, nil
}

// ParseScopes parses comma- or whitespace-separated scope names.
func ParseScopes(raw string) ([]capability.Scope, error) {
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || unicode.IsSpace(r)
	})
	scopes := make([]capability.Scope, 0, len(fields))
	for _, field := range fields {
		scope := capability.Scope(field)
		if !scope.Valid() {
			return nil, errors.New("unsupported workspace scope")
		}
		scopes = append(scopes, scope)
	}
	return NormalizeScopes(scopes)
}

type grantContextKey struct{}

// WithGrant attaches a server-resolved grant to ctx.
func WithGrant(ctx context.Context, grant Grant) context.Context {
	return context.WithValue(ctx, grantContextKey{}, grant.Clone())
}

// GrantFromContext returns the server-resolved grant attached to ctx.
func GrantFromContext(ctx context.Context) (Grant, bool) {
	if ctx == nil {
		return Grant{}, false
	}
	grant, ok := ctx.Value(grantContextKey{}).(Grant)
	if !ok {
		return Grant{}, false
	}
	return grant.Clone(), true
}

// WorkspaceMatches reports whether the grant is bound to workspaceID.
func (g Grant) WorkspaceMatches(workspaceID platform.ID) bool {
	return workspaceID.Valid() && g.Principal.WorkspaceID() == workspaceID
}
