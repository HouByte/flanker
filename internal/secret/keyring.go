package secret

import (
	"context"
	"errors"
	"strings"

	"github.com/HouByte/flanker/internal/platform"
	"github.com/zalando/go-keyring"
)

const defaultKeyringService = "Flanker"

type keyringBackend interface {
	Set(service, user, password string) error
	Get(service, user string) (string, error)
	Delete(service, user string) error
}

type osKeyringBackend struct{}

func (osKeyringBackend) Set(service, user, password string) error {
	return keyring.Set(service, user, password)
}

func (osKeyringBackend) Get(service, user string) (string, error) {
	return keyring.Get(service, user)
}

func (osKeyringBackend) Delete(service, user string) error {
	return keyring.Delete(service, user)
}

// KeyringStore stores credential values in the operating system keyring.
type KeyringStore struct {
	service string
	backend keyringBackend
}

// NewKeyringStore returns a system-keyring credential store.
func NewKeyringStore() *KeyringStore {
	return &KeyringStore{service: defaultKeyringService, backend: osKeyringBackend{}}
}

func newKeyringStore(service string, backend keyringBackend) *KeyringStore {
	if strings.TrimSpace(service) == "" {
		service = defaultKeyringService
	}
	return &KeyringStore{service: service, backend: backend}
}

// Put stores a credential in the operating system keyring.
func (s *KeyringStore) Put(ctx context.Context, workspaceID platform.ID, value string) (string, error) {
	if s == nil || s.backend == nil {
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
	if err := s.backend.Set(s.service, ref, value); err != nil {
		return "", platform.NewValidation(
			"credential",
			"unavailable",
			"system keyring is unavailable; unlock it or use session-only credentials",
		)
	}
	return ref, nil
}

// Get returns the credential associated with ref.
func (s *KeyringStore) Get(ctx context.Context, ref string) (string, error) {
	if s == nil || s.backend == nil {
		return "", errors.New("secret store is nil")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	value, err := s.backend.Get(s.service, ref)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", platform.ErrNotFound
	}
	if err != nil {
		return "", platform.NewValidation(
			"credential",
			"unavailable",
			"system keyring is unavailable; unlock it or enter the API key again",
		)
	}
	return value, nil
}

// Delete removes one stored credential.
func (s *KeyringStore) Delete(ctx context.Context, ref string) error {
	if s == nil || s.backend == nil {
		return errors.New("secret store is nil")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	err := s.backend.Delete(s.service, ref)
	if err == nil || errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return platform.NewValidation("credential", "unavailable", "system keyring is unavailable")
}

// Has reports whether one reference is still stored.
func (s *KeyringStore) Has(ctx context.Context, ref string) (bool, error) {
	_, err := s.Get(ctx, ref)
	if errors.Is(err, platform.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}
