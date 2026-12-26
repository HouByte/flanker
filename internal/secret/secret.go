// Package secret keeps credentials outside the relational database.
//
// The database only stores an opaque reference returned by Store. The bundled
// keyring implementation asks the operating system to protect the value and
// fails explicitly when no keyring is available instead of writing plaintext.
package secret

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"sync"

	"github.com/HouByte/flanker/internal/platform"
)

// Store persists credentials and returns opaque references for them.
type Store interface {
	Put(ctx context.Context, workspaceID platform.ID, value string) (string, error)
	Get(ctx context.Context, ref string) (string, error)
	Delete(ctx context.Context, ref string) error
	Has(ctx context.Context, ref string) (bool, error)
}

// MemoryStore keeps credentials in process memory only.
type MemoryStore struct {
	mu    sync.Mutex
	items map[string]string
}

// NewMemoryStore returns an empty in-memory credential store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{items: make(map[string]string)}
}

// Put stores a credential and returns its opaque reference.
func (s *MemoryStore) Put(ctx context.Context, workspaceID platform.ID, value string) (string, error) {
	if s == nil {
		return "", errors.New("secret store is nil")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !workspaceID.Valid() {
		return "", platform.NewValidation("workspace_id", "invalid", "workspace ID must be a canonical ULID")
	}
	if strings.TrimSpace(value) == "" {
		return "", platform.NewValidation("credential", "required", "credential value is required")
	}
	ref, err := newReference(workspaceID)
	if err != nil {
		return "", err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.items == nil {
		s.items = make(map[string]string)
	}
	s.items[ref] = value
	return ref, nil
}

// Get returns the credential associated with ref.
func (s *MemoryStore) Get(ctx context.Context, ref string) (string, error) {
	if s == nil {
		return "", errors.New("secret store is nil")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	value, ok := s.items[ref]
	if !ok {
		return "", platform.ErrNotFound
	}
	return value, nil
}

// Delete removes one stored credential.
func (s *MemoryStore) Delete(ctx context.Context, ref string) error {
	if s == nil {
		return errors.New("secret store is nil")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.items, ref)
	return nil
}

// Has reports whether one reference is still stored.
func (s *MemoryStore) Has(ctx context.Context, ref string) (bool, error) {
	_, err := s.Get(ctx, ref)
	if errors.Is(err, platform.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

func newReference(workspaceID platform.ID) (string, error) {
	buffer := make([]byte, 16)
	if _, err := rand.Read(buffer); err != nil {
		return "", platform.NewValidation("credential", "unavailable", "credential reference could not be generated")
	}
	return "secret:" + workspaceID.String() + ":" + hex.EncodeToString(buffer), nil
}
