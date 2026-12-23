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

const maxAPIKeyLength = 512

// ErrUnauthenticated hides whether an API key is missing, malformed, or unknown.
var ErrUnauthenticated = errors.New("unauthenticated")

// Grant is the server-owned authorization bound to an authenticated API key.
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

type keyRecord struct {
	hash  [sha256.Size]byte
	grant Grant
}

// Store resolves API keys from in-memory hashed records.
type Store struct {
	mu      sync.RWMutex
	records []keyRecord
}

// NewStore creates an empty API key store.
func NewStore() *Store {
	return &Store{}
}

// AddKey hashes an API key and binds it to grant. Raw keys are never retained.
func (s *Store) AddKey(key string, grant Grant) error {
	if s == nil {
		return errors.New("auth store is nil")
	}
	if !validAPIKey(key) {
		return errors.New("API key must be 1-512 printable ASCII characters without whitespace")
	}
	grant = grant.Clone()
	if err := grant.Validate(); err != nil {
		return err
	}
	sum := sha256.Sum256([]byte(key))

	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.records {
		if subtle.ConstantTimeCompare(s.records[i].hash[:], sum[:]) == 1 {
			if s.records[i].grant.Fingerprint() != grant.Fingerprint() {
				return errors.New("API key is already bound to a different grant")
			}
			s.records[i].grant = grant
			return nil
		}
	}
	s.records = append(s.records, keyRecord{hash: sum, grant: grant})
	return nil
}

// ReplaceKey atomically swaps one API key while preserving its grant.
func (s *Store) ReplaceKey(oldKey, newKey string) error {
	if s == nil || !validAPIKey(oldKey) || !validAPIKey(newKey) {
		return ErrUnauthenticated
	}
	oldSum := sha256.Sum256([]byte(oldKey))
	newSum := sha256.Sum256([]byte(newKey))
	s.mu.Lock()
	defer s.mu.Unlock()
	matched := -1
	for i := range s.records {
		if subtle.ConstantTimeCompare(s.records[i].hash[:], newSum[:]) == 1 {
			return errors.New("API key is already registered")
		}
		if subtle.ConstantTimeCompare(s.records[i].hash[:], oldSum[:]) == 1 {
			matched = i
		}
	}
	if matched < 0 {
		return ErrUnauthenticated
	}
	s.records[matched].hash = newSum
	return nil
}

// ResolveAPIKey resolves one strict X-API-Key header value.
func (s *Store) ResolveAPIKey(values []string) (Grant, error) {
	key, ok := ParseAPIKeyHeader(values)
	if !ok {
		return Grant{}, ErrUnauthenticated
	}
	return s.ResolveKey(key)
}

// ResolveKey resolves a raw API key without retaining it.
func (s *Store) ResolveKey(key string) (Grant, error) {
	if s == nil || !validAPIKey(key) {
		return Grant{}, ErrUnauthenticated
	}
	sum := sha256.Sum256([]byte(key))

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

// ParseAPIKeyHeader parses exactly one raw X-API-Key header value.
func ParseAPIKeyHeader(values []string) (string, bool) {
	if len(values) != 1 {
		return "", false
	}
	key := values[0]
	if !validAPIKey(key) {
		return "", false
	}
	return key, true
}

func validAPIKey(key string) bool {
	if key == "" || len(key) > maxAPIKeyLength {
		return false
	}
	for _, r := range key {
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
