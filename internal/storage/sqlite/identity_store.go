package sqlite

import (
	"context"
	"database/sql"
	"errors"

	"github.com/HouByte/flanker/internal/fault"
	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/platform"
)

const userColumns = `
	u.id, u.display_name, u.primary_email, u.email_key, u.timezone, u.locale,
	u.status, u.revision, u.created_at_ms, u.updated_at_ms, u.deleted_at_ms`

// IdentityStore implements idempotent local identity bootstrap.
type IdentityStore struct {
	db *DB
}

// NewIdentityStore creates an identity repository over db.
func NewIdentityStore(db *DB) *IdentityStore {
	return &IdentityStore{db: db}
}

// EnsureBootstrap ensures one active local User.
func (s *IdentityStore) EnsureBootstrap(ctx context.Context, req identity.BootstrapRequest) (identity.Principal, error) {
	if s == nil || s.db == nil {
		return identity.Principal{}, platform.NewValidation("identity_store", "unconfigured", "database is required")
	}
	if !req.CandidateUserID.Valid() {
		return identity.Principal{}, platform.NewValidation("bootstrap", "invalid", "bootstrap candidate user ID must be a canonical ULID")
	}
	if req.UserDisplayName == "" || req.Locale == "" || req.Now.IsZero() {
		return identity.Principal{}, platform.NewValidation("bootstrap", "required", "bootstrap values are incomplete")
	}

	var principal identity.Principal
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		user, err := findBootstrapUserTx(ctx, tx)
		if errors.Is(err, platform.ErrNotFound) {
			user, err = insertUserTx(ctx, tx, req)
		}
		if err != nil {
			return err
		}
		if user.Status != identity.UserActive {
			return platform.NewValidation("user_id", "inactive", "local user is not active")
		}
		principal = identity.Principal{
			User:  user,
			Actor: identity.Actor{Type: identity.ActorUser, ID: user.ID.String()},
		}
		return nil
	})
	if err != nil {
		return identity.Principal{}, err
	}
	return principal, nil
}

func findBootstrapUserTx(ctx context.Context, tx *sql.Tx) (identity.User, error) {
	var (
		id, displayName, primaryEmail, emailKey, timezone, locale, status sql.NullString
		revision, createdAt, updatedAt, deletedAt                         sql.NullInt64
	)
	err := tx.QueryRowContext(
		ctx,
		`SELECT `+userColumns+`
		 FROM users u
		 WHERE u.status = ? AND u.deleted_at_ms IS NULL
		 ORDER BY u.created_at_ms, u.id
		 LIMIT 1`,
		string(identity.UserActive),
	).Scan(
		&id, &displayName, &primaryEmail, &emailKey, &timezone, &locale,
		&status, &revision, &createdAt, &updatedAt, &deletedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return identity.User{}, platform.ErrNotFound
	}
	if err != nil {
		return identity.User{}, fault.Wrap(err, "find local user")
	}
	parsedID, err := parseStoredID("user", id)
	if err != nil {
		return identity.User{}, err
	}
	return identity.User{
		ID:           parsedID,
		DisplayName:  displayName.String,
		PrimaryEmail: nullableString(primaryEmail),
		EmailKey:     nullableString(emailKey),
		Timezone:     nullableString(timezone),
		Locale:       locale.String,
		Status:       identity.UserStatus(status.String),
		Revision:     platform.Revision(revision.Int64),
		CreatedAt:    platform.TimeFromMillis(createdAt.Int64),
		UpdatedAt:    platform.TimeFromMillis(updatedAt.Int64),
		DeletedAt:    nullableTime(deletedAt),
	}, nil
}

func insertUserTx(ctx context.Context, tx *sql.Tx, req identity.BootstrapRequest) (identity.User, error) {
	now := platform.NormalizeTime(req.Now)
	_, err := tx.ExecContext(
		ctx,
		`INSERT INTO users
		 (id, display_name, primary_email, email_key, timezone, locale, status, revision,
		  created_at_ms, updated_at_ms, deleted_at_ms)
		 VALUES (?, ?, NULL, NULL, NULL, ?, ?, 1, ?, ?, NULL)`,
		req.CandidateUserID.String(),
		req.UserDisplayName,
		req.Locale,
		string(identity.UserActive),
		platform.UnixMillis(now),
		platform.UnixMillis(now),
	)
	if err != nil {
		return identity.User{}, fault.Wrap(err, "create local user")
	}
	return identity.User{
		ID:          req.CandidateUserID,
		DisplayName: req.UserDisplayName,
		Locale:      req.Locale,
		Status:      identity.UserActive,
		Revision:    platform.InitialRevision,
		CreatedAt:   now,
		UpdatedAt:   now,
	}, nil
}
