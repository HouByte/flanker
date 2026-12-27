package identity

import (
	"context"
	"strings"
	"time"

	"github.com/HouByte/flanker/internal/fault"
	"github.com/HouByte/flanker/internal/platform"
)

const (
	// DefaultLocalUserDisplayName is the local user's initial display name.
	DefaultLocalUserDisplayName = "Local User"
	// DefaultLocalUserLocale is the local user's initial UI locale.
	DefaultLocalUserLocale = "zh-CN"
)

// BootstrapRequest carries candidate IDs and initial values for startup bootstrap.
type BootstrapRequest struct {
	CandidateUserID platform.ID
	UserDisplayName string
	Locale          string
	Now             time.Time
}

// BootstrapRepository persists the idempotent local bootstrap state.
type BootstrapRepository interface {
	EnsureBootstrap(ctx context.Context, req BootstrapRequest) (Principal, error)
}

// Bootstrapper creates or loads the local owner principal.
type Bootstrapper struct {
	repo  BootstrapRepository
	ids   platform.Generator
	clock platform.Clock
}

// NewBootstrapper creates a bootstrap service.
func NewBootstrapper(repo BootstrapRepository, ids platform.Generator, clock platform.Clock) *Bootstrapper {
	if clock == nil {
		clock = platform.SystemClock{}
	}
	return &Bootstrapper{repo: repo, ids: ids, clock: clock}
}

// Run idempotently ensures the local user and owner role.
func (b *Bootstrapper) Run(ctx context.Context) (Principal, error) {
	if b == nil || b.repo == nil || b.ids == nil {
		return Principal{}, fault.Wrap(platform.NewValidation("bootstrap", "unconfigured", "bootstrapper dependencies are required"), "bootstrap")
	}

	userID, err := b.ids.NewID()
	if err != nil {
		return Principal{}, fault.Wrap(err, "generate bootstrap user ID")
	}

	req := BootstrapRequest{
		CandidateUserID: userID,
		UserDisplayName: DefaultLocalUserDisplayName,
		Locale:          DefaultLocalUserLocale,
		Now:             platform.NormalizeTime(b.clock.Now()),
	}
	if err := validateBootstrapRequest(req); err != nil {
		return Principal{}, err
	}

	principal, err := b.repo.EnsureBootstrap(ctx, req)
	if err != nil {
		return Principal{}, err
	}
	if err := principal.Validate(); err != nil {
		return Principal{}, fault.Wrap(err, "validate bootstrap principal")
	}
	return principal, nil
}

func validateBootstrapRequest(req BootstrapRequest) error {
	if !req.CandidateUserID.Valid() {
		return platform.NewValidation("user_id", "invalid", "candidate user ID must be a canonical ULID")
	}
	if strings.TrimSpace(req.UserDisplayName) == "" {
		return platform.NewValidation("display_name", "required", "user display name is required")
	}
	if strings.TrimSpace(req.Locale) == "" {
		return platform.NewValidation("locale", "required", "user locale is required")
	}
	if req.Now.IsZero() {
		return platform.NewValidation("now", "required", "bootstrap time is required")
	}
	return nil
}
