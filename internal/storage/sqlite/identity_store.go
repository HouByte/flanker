package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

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

// EnsureBootstrap ensures the default active Workspace, local User, and Owner membership.
func (s *IdentityStore) EnsureBootstrap(ctx context.Context, req identity.BootstrapRequest) (identity.Principal, error) {
	if s == nil || s.db == nil {
		return identity.Principal{}, platform.NewValidation("identity_store", "unconfigured", "database is required")
	}
	if !req.CandidateWorkspaceID.Valid() || !req.CandidateUserID.Valid() {
		return identity.Principal{}, platform.NewValidation("bootstrap", "invalid", "bootstrap candidate IDs must be canonical ULIDs")
	}
	if strings.TrimSpace(req.WorkspaceName) == "" || strings.TrimSpace(req.WorkspaceSlug) == "" ||
		strings.TrimSpace(req.DefaultTimezone) == "" || strings.TrimSpace(req.UserDisplayName) == "" ||
		strings.TrimSpace(req.Locale) == "" || req.Now.IsZero() {
		return identity.Principal{}, platform.NewValidation("bootstrap", "required", "bootstrap values are incomplete")
	}

	var principal identity.Principal
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		workspace, err := findWorkspaceBySlugTx(ctx, tx, req.WorkspaceSlug)
		if errors.Is(err, platform.ErrNotFound) {
			workspace, err = insertWorkspaceTx(ctx, tx, req)
		}
		if err != nil {
			return err
		}
		workspace, err = migrateLegacyDefaultWorkspaceTx(ctx, tx, workspace, req)
		if err != nil {
			return err
		}
		if workspace.Status != identity.WorkspaceActive {
			return platform.NewValidation("workspace_id", "inactive", "default workspace is not active")
		}

		owner, found, err := findActiveOwnerTx(ctx, tx, workspace.ID)
		if err != nil {
			return err
		}
		if found {
			principal = identity.Principal{
				Workspace:  workspace,
				User:       owner.user,
				Membership: owner.member,
				Actor:      identity.Actor{Type: identity.ActorUser, ID: owner.user.ID.String()},
			}
			return nil
		}

		user, err := findBootstrapUserTx(ctx, tx, workspace.ID)
		if errors.Is(err, platform.ErrNotFound) {
			user, err = insertUserTx(ctx, tx, req)
		}
		if err != nil {
			return err
		}

		member, err := ensureOwnerMembershipTx(ctx, tx, workspace.ID, user.ID, req.Now)
		if err != nil {
			return err
		}
		principal = identity.Principal{
			Workspace:  workspace,
			User:       user,
			Membership: member,
			Actor:      identity.Actor{Type: identity.ActorUser, ID: user.ID.String()},
		}
		return nil
	})
	if err != nil {
		return identity.Principal{}, err
	}
	return principal, nil
}

func migrateLegacyDefaultWorkspaceTx(
	ctx context.Context,
	tx *sql.Tx,
	workspace identity.Workspace,
	req identity.BootstrapRequest,
) (identity.Workspace, error) {
	if workspace.Slug != identity.DefaultWorkspaceSlug || workspace.Name != "FLANKER" ||
		req.WorkspaceName != identity.DefaultWorkspaceName {
		return workspace, nil
	}
	nextRevision := workspace.Revision.Next()
	updatedAt := platform.NormalizeTime(req.Now)
	if _, err := tx.ExecContext(
		ctx,
		`UPDATE workspaces
		 SET name = ?, revision = ?, updated_at_ms = ?
		 WHERE id = ? AND revision = ?`,
		req.WorkspaceName,
		int64(nextRevision),
		platform.UnixMillis(updatedAt),
		workspace.ID.String(),
		int64(workspace.Revision),
	); err != nil {
		return identity.Workspace{}, fault.Wrap(err, "migrate legacy default workspace name")
	}
	workspace.Name = req.WorkspaceName
	workspace.Revision = nextRevision
	workspace.UpdatedAt = updatedAt
	return workspace, nil
}

type ownerRecord struct {
	user   identity.User
	member identity.WorkspaceMember
}

func findWorkspaceBySlugTx(ctx context.Context, tx *sql.Tx, slug string) (identity.Workspace, error) {
	var (
		id, name, storedSlug, status, timezone, settings sql.NullString
		revision, createdAt, updatedAt                   sql.NullInt64
	)
	err := tx.QueryRowContext(
		ctx,
		`SELECT id, name, slug, status, default_timezone, settings, revision, created_at_ms, updated_at_ms
		 FROM workspaces WHERE slug = ?`,
		slug,
	).Scan(&id, &name, &storedSlug, &status, &timezone, &settings, &revision, &createdAt, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return identity.Workspace{}, platform.ErrNotFound
	}
	if err != nil {
		return identity.Workspace{}, fault.Wrap(err, "find default workspace")
	}
	parsedID, err := parseStoredID("workspace", id)
	if err != nil {
		return identity.Workspace{}, err
	}
	workspace := identity.Workspace{
		ID:              parsedID,
		Name:            name.String,
		Slug:            storedSlug.String,
		Status:          identity.WorkspaceStatus(status.String),
		DefaultTimezone: timezone.String,
		Revision:        platform.Revision(revision.Int64),
		CreatedAt:       platform.TimeFromMillis(createdAt.Int64),
		UpdatedAt:       platform.TimeFromMillis(updatedAt.Int64),
	}
	if settings.Valid {
		workspace.Settings = json.RawMessage(settings.String)
	}
	return workspace, nil
}

func insertWorkspaceTx(ctx context.Context, tx *sql.Tx, req identity.BootstrapRequest) (identity.Workspace, error) {
	now := platform.NormalizeTime(req.Now)
	_, err := tx.ExecContext(
		ctx,
		`INSERT INTO workspaces
		 (id, name, slug, status, default_timezone, settings, revision, created_at_ms, updated_at_ms)
		 VALUES (?, ?, ?, ?, ?, NULL, 1, ?, ?)`,
		req.CandidateWorkspaceID.String(),
		req.WorkspaceName,
		req.WorkspaceSlug,
		string(identity.WorkspaceActive),
		req.DefaultTimezone,
		platform.UnixMillis(now),
		platform.UnixMillis(now),
	)
	if err != nil {
		return identity.Workspace{}, fault.Wrap(err, "create default workspace")
	}
	return identity.Workspace{
		ID:              req.CandidateWorkspaceID,
		Name:            req.WorkspaceName,
		Slug:            req.WorkspaceSlug,
		Status:          identity.WorkspaceActive,
		DefaultTimezone: req.DefaultTimezone,
		Revision:        platform.InitialRevision,
		CreatedAt:       now,
		UpdatedAt:       now,
	}, nil
}

func findActiveOwnerTx(ctx context.Context, tx *sql.Tx, workspaceID platform.ID) (ownerRecord, bool, error) {
	var (
		userID, displayName, primaryEmail, emailKey, timezone, locale, userStatus sql.NullString
		revision, createdAt, updatedAt, deletedAt                                 sql.NullInt64
		role, memberStatus                                                        sql.NullString
		joinedAt, memberUpdatedAt                                                 sql.NullInt64
	)
	err := tx.QueryRowContext(
		ctx,
		`SELECT `+userColumns+`, wm.role, wm.status, wm.joined_at_ms, wm.updated_at_ms
		 FROM workspace_members wm
		 JOIN users u ON u.id = wm.user_id
		 WHERE wm.workspace_id = ? AND wm.role = ? AND wm.status = ?
		   AND u.status = ? AND u.deleted_at_ms IS NULL
		 ORDER BY wm.joined_at_ms, u.id
		 LIMIT 1`,
		workspaceID.String(),
		string(identity.RoleOwner),
		string(identity.MemberActive),
		string(identity.UserActive),
	).Scan(
		&userID, &displayName, &primaryEmail, &emailKey, &timezone, &locale,
		&userStatus, &revision, &createdAt, &updatedAt, &deletedAt,
		&role, &memberStatus, &joinedAt, &memberUpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return ownerRecord{}, false, nil
	}
	if err != nil {
		return ownerRecord{}, false, fault.Wrap(err, "find active workspace owner")
	}
	parsedUserID, err := parseStoredID("user", userID)
	if err != nil {
		return ownerRecord{}, false, err
	}
	user := identity.User{
		ID:           parsedUserID,
		DisplayName:  displayName.String,
		PrimaryEmail: nullableString(primaryEmail),
		EmailKey:     nullableString(emailKey),
		Timezone:     nullableString(timezone),
		Locale:       locale.String,
		Status:       identity.UserStatus(userStatus.String),
		Revision:     platform.Revision(revision.Int64),
		CreatedAt:    platform.TimeFromMillis(createdAt.Int64),
		UpdatedAt:    platform.TimeFromMillis(updatedAt.Int64),
		DeletedAt:    nullableTime(deletedAt),
	}
	member := identity.WorkspaceMember{
		WorkspaceID: workspaceID,
		UserID:      parsedUserID,
		Role:        identity.Role(role.String),
		Status:      identity.MemberStatus(memberStatus.String),
		JoinedAt:    platform.TimeFromMillis(joinedAt.Int64),
		UpdatedAt:   platform.TimeFromMillis(memberUpdatedAt.Int64),
	}
	return ownerRecord{user: user, member: member}, true, nil
}

func findBootstrapUserTx(ctx context.Context, tx *sql.Tx, workspaceID platform.ID) (identity.User, error) {
	var (
		id, displayName, primaryEmail, emailKey, timezone, locale, status sql.NullString
		revision, createdAt, updatedAt, deletedAt                         sql.NullInt64
	)
	err := tx.QueryRowContext(
		ctx,
		`SELECT `+userColumns+`
		 FROM workspace_members wm
		 JOIN users u ON u.id = wm.user_id
		 WHERE wm.workspace_id = ? AND wm.status = ?
		   AND u.status = ? AND u.deleted_at_ms IS NULL
		 ORDER BY (u.primary_email IS NOT NULL), u.created_at_ms, u.id
		 LIMIT 1`,
		workspaceID.String(),
		string(identity.MemberActive),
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

func ensureOwnerMembershipTx(ctx context.Context, tx *sql.Tx, workspaceID, userID platform.ID, now time.Time) (identity.WorkspaceMember, error) {
	now = platform.NormalizeTime(now)
	var role, status sql.NullString
	var joinedAt, updatedAt sql.NullInt64
	err := tx.QueryRowContext(
		ctx,
		`SELECT role, status, joined_at_ms, updated_at_ms
		 FROM workspace_members WHERE workspace_id = ? AND user_id = ?`,
		workspaceID.String(),
		userID.String(),
	).Scan(&role, &status, &joinedAt, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		_, err = tx.ExecContext(
			ctx,
			`INSERT INTO workspace_members
			 (workspace_id, user_id, role, status, joined_at_ms, updated_at_ms)
			 VALUES (?, ?, ?, ?, ?, ?)`,
			workspaceID.String(),
			userID.String(),
			string(identity.RoleOwner),
			string(identity.MemberActive),
			platform.UnixMillis(now),
			platform.UnixMillis(now),
		)
		if err != nil {
			return identity.WorkspaceMember{}, fault.Wrap(err, "create owner membership")
		}
		return identity.WorkspaceMember{
			WorkspaceID: workspaceID,
			UserID:      userID,
			Role:        identity.RoleOwner,
			Status:      identity.MemberActive,
			JoinedAt:    now,
			UpdatedAt:   now,
		}, nil
	}
	if err != nil {
		return identity.WorkspaceMember{}, fault.Wrap(err, "find owner membership")
	}

	member := identity.WorkspaceMember{
		WorkspaceID: workspaceID,
		UserID:      userID,
		Role:        identity.Role(role.String),
		Status:      identity.MemberStatus(status.String),
		JoinedAt:    platform.TimeFromMillis(joinedAt.Int64),
		UpdatedAt:   platform.TimeFromMillis(updatedAt.Int64),
	}
	if member.Role != identity.RoleOwner || member.Status != identity.MemberActive {
		if _, err := tx.ExecContext(
			ctx,
			`UPDATE workspace_members
			 SET role = ?, status = ?, updated_at_ms = ?
			 WHERE workspace_id = ? AND user_id = ?`,
			string(identity.RoleOwner),
			string(identity.MemberActive),
			platform.UnixMillis(now),
			workspaceID.String(),
			userID.String(),
		); err != nil {
			return identity.WorkspaceMember{}, fault.Wrap(err, "upgrade membership to owner")
		}
		member.Role = identity.RoleOwner
		member.Status = identity.MemberActive
		member.UpdatedAt = now
	}
	return member, nil
}
