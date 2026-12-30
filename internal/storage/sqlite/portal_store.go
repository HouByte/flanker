package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/HouByte/flanker/internal/fault"
	"github.com/HouByte/flanker/internal/model"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/portal"
)

const publicationColumns = `
	id, slug, portal_name, portal_desc, prompt_text, prompt_sha256,
	knowledge_dirs_json, visibility, model_binding_id, reasoning_effort,
	quick_links_json, status, revision, created_at_ms, updated_at_ms, deleted_at_ms`

const sessionColumns = `
	s.id, s.channel, s.title, s.publication_id,
	p.slug, p.portal_name, p.portal_desc,
	s.visitor_key, s.visitor_ip, s.status, s.revision,
	s.created_at_ms, s.updated_at_ms, s.deleted_at_ms`

const portalSettingsRowID = "portal"

// PortalStore persists published Portal agents and visitor sessions.
type PortalStore struct {
	db *DB
}

// NewPortalStore creates the Portal repository over one database.
func NewPortalStore(db *DB) *PortalStore {
	return &PortalStore{db: db}
}

// ListPublications returns active publications in update order.
func (s *PortalStore) ListPublications(ctx context.Context) ([]portal.Publication, error) {
	if s == nil || s.db == nil {
		return nil, platform.NewValidation("portal_store", "unconfigured", "database is required")
	}
	items := []portal.Publication{}
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(
			ctx,
			`SELECT `+publicationColumns+`
			 FROM agent_publications
			 WHERE status = ? AND deleted_at_ms IS NULL
			 ORDER BY updated_at_ms DESC, id DESC`,
			portal.PublicationStatusPublished,
		)
		if err != nil {
			return fault.Wrap(err, "query portal publications")
		}
		defer func() {
			_ = rows.Close()
		}()
		for rows.Next() {
			item, err := scanPublication(rows)
			if err != nil {
				return fault.Wrap(err, "scan portal publication")
			}
			items = append(items, item)
		}
		if err := rows.Err(); err != nil {
			return fault.Wrap(err, "iterate portal publications")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return items, nil
}

// GetPublication returns one publication by ID.
func (s *PortalStore) GetPublication(
	ctx context.Context,
	publicationID platform.ID,
	includeDeleted bool,
) (portal.Publication, error) {
	if s == nil || s.db == nil {
		return portal.Publication{}, platform.NewValidation("portal_store", "unconfigured", "database is required")
	}
	var item portal.Publication
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		loaded, err := loadPublicationTx(ctx, tx, publicationID, includeDeleted)
		if err != nil {
			return err
		}
		item = loaded
		return nil
	})
	if err != nil {
		return portal.Publication{}, err
	}
	return item, nil
}

// GetPublicationBySlug returns one publication by its immutable public slug.
func (s *PortalStore) GetPublicationBySlug(
	ctx context.Context,
	slug string,
	includeDeleted bool,
) (portal.Publication, error) {
	if s == nil || s.db == nil {
		return portal.Publication{}, platform.NewValidation("portal_store", "unconfigured", "database is required")
	}
	var item portal.Publication
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		query := `SELECT ` + publicationColumns + ` FROM agent_publications WHERE slug = ?`
		if !includeDeleted {
			query += ` AND status = ? AND deleted_at_ms IS NULL`
		}
		args := []any{slug}
		if !includeDeleted {
			args = append(args, portal.PublicationStatusPublished)
		}
		loaded, err := scanPublication(tx.QueryRowContext(ctx, query, args...))
		if errors.Is(err, sql.ErrNoRows) {
			return platform.ErrNotFound
		}
		if err != nil {
			return fault.Wrap(err, "load portal publication by slug")
		}
		item = loaded
		return nil
	})
	if err != nil {
		return portal.Publication{}, err
	}
	return item, nil
}

// CreatePublication inserts one publication and maps slug uniqueness to a domain conflict.
func (s *PortalStore) CreatePublication(ctx context.Context, item portal.Publication) (portal.Publication, error) {
	if s == nil || s.db == nil {
		return portal.Publication{}, platform.NewValidation("portal_store", "unconfigured", "database is required")
	}
	knowledge, err := json.Marshal(item.KnowledgeDirs)
	if err != nil {
		return portal.Publication{}, platform.NewValidation("knowledge_dirs", "invalid", "knowledge directories could not be encoded")
	}
	quickLinks, err := json.Marshal(item.QuickLinks)
	if err != nil {
		return portal.Publication{}, platform.NewValidation("quick_links", "invalid", "quick links could not be encoded")
	}
	err = s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			ctx,
			`INSERT INTO agent_publications
			 (id, slug, portal_name, portal_desc, prompt_text, prompt_sha256,
			  knowledge_dirs_json, visibility, model_binding_id, reasoning_effort,
			  quick_links_json, status, revision, created_at_ms, updated_at_ms, deleted_at_ms)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			item.ID.String(),
			item.Slug,
			item.PortalName,
			item.PortalDesc,
			item.PromptText,
			item.PromptSHA256,
			string(knowledge),
			item.Visibility,
			item.ModelBindingID.String(),
			string(item.ReasoningEffort),
			string(quickLinks),
			item.Status,
			item.Revision,
			platform.UnixMillis(item.CreatedAt),
			platform.UnixMillis(item.UpdatedAt),
			pointerTimeArg(item.DeletedAt),
		)
		if err != nil {
			if isUniqueConstraint(err, "agent_publications.slug") {
				return platform.NewConflict("slug_conflict", "another publication already uses this slug")
			}
			return fault.Wrap(err, "insert portal publication")
		}
		return nil
	})
	if err != nil {
		return portal.Publication{}, err
	}
	return item, nil
}

// UpdatePublication applies one optimistic publication update.
func (s *PortalStore) UpdatePublication(
	ctx context.Context,
	expectedRevision platform.Revision,
	item portal.Publication,
) (portal.Publication, error) {
	if s == nil || s.db == nil {
		return portal.Publication{}, platform.NewValidation("portal_store", "unconfigured", "database is required")
	}
	knowledge, err := json.Marshal(item.KnowledgeDirs)
	if err != nil {
		return portal.Publication{}, platform.NewValidation("knowledge_dirs", "invalid", "knowledge directories could not be encoded")
	}
	quickLinks, err := json.Marshal(item.QuickLinks)
	if err != nil {
		return portal.Publication{}, platform.NewValidation("quick_links", "invalid", "quick links could not be encoded")
	}
	var saved portal.Publication
	err = s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		existing, err := loadPublicationAnyTx(ctx, tx, item.ID)
		if err != nil {
			return err
		}
		if existing.Revision != expectedRevision {
			return platform.NewRevisionConflict(expectedRevision, existing.Revision)
		}
		result, err := tx.ExecContext(
			ctx,
			`UPDATE agent_publications
			 SET portal_name = ?, portal_desc = ?, prompt_text = ?, prompt_sha256 = ?,
			     knowledge_dirs_json = ?, visibility = ?, model_binding_id = ?,
			     reasoning_effort = ?, quick_links_json = ?, status = ?,
			     revision = ?, updated_at_ms = ?, deleted_at_ms = ?
			 WHERE id = ? AND revision = ?`,
			item.PortalName,
			item.PortalDesc,
			item.PromptText,
			item.PromptSHA256,
			string(knowledge),
			item.Visibility,
			item.ModelBindingID.String(),
			string(item.ReasoningEffort),
			string(quickLinks),
			item.Status,
			item.Revision,
			platform.UnixMillis(item.UpdatedAt),
			pointerTimeArg(item.DeletedAt),
			item.ID.String(),
			expectedRevision,
		)
		if err != nil {
			return fault.Wrap(err, "update portal publication")
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return fault.Wrap(err, "count updated portal publications")
		}
		if affected == 0 {
			return platform.NewRevisionConflict(expectedRevision, item.Revision)
		}
		loaded, err := loadPublicationAnyTx(ctx, tx, item.ID)
		if err != nil {
			return err
		}
		saved = loaded
		return nil
	})
	if err != nil {
		return portal.Publication{}, err
	}
	return saved, nil
}

// DeletePublication soft-deletes one publication and returns its tombstone revision.
func (s *PortalStore) DeletePublication(
	ctx context.Context,
	publicationID platform.ID,
	expectedRevision platform.Revision,
	now time.Time,
) (portal.Publication, error) {
	if s == nil || s.db == nil {
		return portal.Publication{}, platform.NewValidation("portal_store", "unconfigured", "database is required")
	}
	var deleted portal.Publication
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		existing, err := loadPublicationTx(ctx, tx, publicationID, false)
		if err != nil {
			return err
		}
		if existing.Revision != expectedRevision {
			return platform.NewRevisionConflict(expectedRevision, existing.Revision)
		}
		nextRevision := existing.Revision.Next()
		result, err := tx.ExecContext(
			ctx,
			`UPDATE agent_publications
			 SET status = ?, revision = ?, updated_at_ms = ?, deleted_at_ms = ?
			 WHERE id = ? AND revision = ? AND deleted_at_ms IS NULL`,
			portal.PublicationStatusDeleted,
			nextRevision,
			platform.UnixMillis(now),
			platform.UnixMillis(now),
			publicationID.String(),
			expectedRevision,
		)
		if err != nil {
			return fault.Wrap(err, "delete portal publication")
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return fault.Wrap(err, "count deleted portal publications")
		}
		if affected == 0 {
			return platform.NewRevisionConflict(expectedRevision, nextRevision)
		}
		loaded, err := loadPublicationAnyTx(ctx, tx, publicationID)
		if err != nil {
			return err
		}
		deleted = loaded
		return nil
	})
	if err != nil {
		return portal.Publication{}, err
	}
	return deleted, nil
}

// CreateSession inserts one visitor session.
func (s *PortalStore) CreateSession(ctx context.Context, item portal.Session) (portal.Session, error) {
	if s == nil || s.db == nil {
		return portal.Session{}, platform.NewValidation("portal_store", "unconfigured", "database is required")
	}
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			ctx,
			`INSERT INTO sessions
			 (id, channel, title, publication_id, visitor_key, visitor_ip,
			  status, revision, created_at_ms, updated_at_ms, deleted_at_ms)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			item.ID.String(),
			item.Channel,
			item.Title,
			idArg(item.PublicationID),
			pointerStringArg(item.VisitorKey),
			pointerStringArg(item.VisitorIP),
			item.Status,
			item.Revision,
			platform.UnixMillis(item.CreatedAt),
			platform.UnixMillis(item.UpdatedAt),
			pointerTimeArg(item.DeletedAt),
		)
		if err != nil {
			return fault.Wrap(err, "insert portal session")
		}
		return nil
	})
	if err != nil {
		return portal.Session{}, err
	}
	return item, nil
}

// GetSession returns one portal session with its publication summary.
func (s *PortalStore) GetSession(
	ctx context.Context,
	sessionID platform.ID,
	includeDeleted bool,
) (portal.Session, error) {
	if s == nil || s.db == nil {
		return portal.Session{}, platform.NewValidation("portal_store", "unconfigured", "database is required")
	}
	var item portal.Session
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		loaded, err := loadSessionTx(ctx, tx, sessionID, includeDeleted)
		if err != nil {
			return err
		}
		item = loaded
		return nil
	})
	if err != nil {
		return portal.Session{}, err
	}
	return item, nil
}

// UpdateSessionActivity updates activity time and fills the first session title.
func (s *PortalStore) UpdateSessionActivity(
	ctx context.Context,
	sessionID platform.ID,
	title string,
	now time.Time,
) (portal.Session, error) {
	if s == nil || s.db == nil {
		return portal.Session{}, platform.NewValidation("portal_store", "unconfigured", "database is required")
	}
	var updated portal.Session
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(
			ctx,
			`UPDATE sessions
			 SET title = CASE WHEN title = '' THEN ? ELSE title END,
			     updated_at_ms = ?, revision = revision + 1
			 WHERE id = ? AND deleted_at_ms IS NULL`,
			title,
			platform.UnixMillis(now),
			sessionID.String(),
		)
		if err != nil {
			return fault.Wrap(err, "update portal session activity")
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return fault.Wrap(err, "count updated portal sessions")
		}
		if affected == 0 {
			return platform.ErrNotFound
		}
		loaded, err := loadSessionTx(ctx, tx, sessionID, false)
		if err != nil {
			return err
		}
		updated = loaded
		return nil
	})
	if err != nil {
		return portal.Session{}, err
	}
	return updated, nil
}

// ListSessionsByVisitor returns one visitor's sessions in recent order.
func (s *PortalStore) ListSessionsByVisitor(ctx context.Context, visitorKey string) ([]portal.Session, error) {
	if s == nil || s.db == nil {
		return nil, platform.NewValidation("portal_store", "unconfigured", "database is required")
	}
	items := []portal.Session{}
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(
			ctx,
			`SELECT `+sessionColumns+`
			 FROM sessions s
			 LEFT JOIN agent_publications p ON p.id = s.publication_id
			 WHERE s.channel = ? AND s.visitor_key = ? AND s.deleted_at_ms IS NULL
			 ORDER BY s.updated_at_ms DESC, s.id DESC`,
			portal.ChannelPortal,
			visitorKey,
		)
		if err != nil {
			return fault.Wrap(err, "query portal sessions by visitor")
		}
		defer func() {
			_ = rows.Close()
		}()
		for rows.Next() {
			item, err := scanSession(rows)
			if err != nil {
				return fault.Wrap(err, "scan portal session")
			}
			items = append(items, item)
		}
		if err := rows.Err(); err != nil {
			return fault.Wrap(err, "iterate portal sessions")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return items, nil
}

// ListPortalSessions returns Portal conversations in recent activity order.
func (s *PortalStore) ListPortalSessions(
	ctx context.Context,
	publicationID *platform.ID,
) ([]portal.Session, error) {
	if s == nil || s.db == nil {
		return nil, platform.NewValidation("portal_store", "unconfigured", "database is required")
	}
	items := []portal.Session{}
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		query := `SELECT ` + sessionColumns + `
			FROM sessions s
			LEFT JOIN agent_publications p ON p.id = s.publication_id
			WHERE s.channel = ? AND s.deleted_at_ms IS NULL`
		args := []any{portal.ChannelPortal}
		if publicationID != nil {
			query += ` AND s.publication_id = ?`
			args = append(args, publicationID.String())
		}
		query += ` ORDER BY s.updated_at_ms DESC, s.id DESC`
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return fault.Wrap(err, "query portal sessions")
		}
		defer func() {
			_ = rows.Close()
		}()
		for rows.Next() {
			item, err := scanSession(rows)
			if err != nil {
				return fault.Wrap(err, "scan portal session")
			}
			items = append(items, item)
		}
		if err := rows.Err(); err != nil {
			return fault.Wrap(err, "iterate portal sessions")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return items, nil
}

// GetPortalSettings returns the singleton site-level Portal configuration.
func (s *PortalStore) GetPortalSettings(ctx context.Context) (portal.PortalSettings, error) {
	if s == nil || s.db == nil {
		return portal.PortalSettings{}, platform.NewValidation("portal_store", "unconfigured", "database is required")
	}
	var item portal.PortalSettings
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		loaded, err := loadPortalSettingsTx(ctx, tx)
		if err != nil {
			return err
		}
		item = loaded
		return nil
	})
	if err != nil {
		return portal.PortalSettings{}, err
	}
	return item, nil
}

// UpdatePortalSettings changes the singleton Portal name with optimistic locking.
func (s *PortalStore) UpdatePortalSettings(
	ctx context.Context,
	expectedRevision platform.Revision,
	item portal.PortalSettings,
) (portal.PortalSettings, error) {
	if s == nil || s.db == nil {
		return portal.PortalSettings{}, platform.NewValidation("portal_store", "unconfigured", "database is required")
	}
	saved := portal.PortalSettings{}
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(
			ctx,
			`UPDATE portal_settings
			 SET portal_name = ?, revision = ?, updated_at_ms = ?
			 WHERE id = ? AND revision = ?`,
			item.PortalName,
			item.Revision,
			platform.UnixMillis(item.UpdatedAt),
			portalSettingsRowID,
			expectedRevision,
		)
		if err != nil {
			return fault.Wrap(err, "update portal settings")
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return fault.Wrap(err, "count updated portal settings")
		}
		if affected == 0 {
			current, err := loadPortalSettingsTx(ctx, tx)
			if err != nil {
				return err
			}
			return platform.NewRevisionConflict(expectedRevision, current.Revision)
		}
		saved = item
		return nil
	})
	if err != nil {
		return portal.PortalSettings{}, err
	}
	return saved, nil
}

func loadPortalSettingsTx(ctx context.Context, tx *sql.Tx) (portal.PortalSettings, error) {
	var (
		name                           string
		revision, createdAt, updatedAt int64
	)
	err := tx.QueryRowContext(
		ctx,
		`SELECT portal_name, revision, created_at_ms, updated_at_ms
		 FROM portal_settings WHERE id = ?`,
		portalSettingsRowID,
	).Scan(&name, &revision, &createdAt, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return portal.PortalSettings{}, platform.ErrNotFound
	}
	if err != nil {
		return portal.PortalSettings{}, fault.Wrap(err, "load portal settings")
	}
	return portal.PortalSettings{
		PortalName: name,
		Revision:   platform.Revision(revision),
		CreatedAt:  platform.TimeFromMillis(createdAt),
		UpdatedAt:  platform.TimeFromMillis(updatedAt),
	}, nil
}

func loadPublicationTx(
	ctx context.Context,
	tx *sql.Tx,
	publicationID platform.ID,
	includeDeleted bool,
) (portal.Publication, error) {
	query := `SELECT ` + publicationColumns + ` FROM agent_publications WHERE id = ?`
	if !includeDeleted {
		query += ` AND status = ? AND deleted_at_ms IS NULL`
	}
	args := []any{publicationID.String()}
	if !includeDeleted {
		args = append(args, portal.PublicationStatusPublished)
	}
	item, err := scanPublication(tx.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return portal.Publication{}, platform.ErrNotFound
	}
	if err != nil {
		return portal.Publication{}, fault.Wrap(err, "load portal publication")
	}
	return item, nil
}

func loadPublicationAnyTx(ctx context.Context, tx *sql.Tx, publicationID platform.ID) (portal.Publication, error) {
	item, err := scanPublication(tx.QueryRowContext(
		ctx,
		`SELECT `+publicationColumns+` FROM agent_publications WHERE id = ?`,
		publicationID.String(),
	))
	if errors.Is(err, sql.ErrNoRows) {
		return portal.Publication{}, platform.ErrNotFound
	}
	if err != nil {
		return portal.Publication{}, fault.Wrap(err, "load portal publication")
	}
	return item, nil
}

func loadSessionTx(
	ctx context.Context,
	tx *sql.Tx,
	sessionID platform.ID,
	includeDeleted bool,
) (portal.Session, error) {
	query := `SELECT ` + sessionColumns + `
		FROM sessions s
		LEFT JOIN agent_publications p ON p.id = s.publication_id
		WHERE s.id = ?`
	if !includeDeleted {
		query += ` AND s.deleted_at_ms IS NULL`
	}
	item, err := scanSession(tx.QueryRowContext(ctx, query, sessionID.String()))
	if errors.Is(err, sql.ErrNoRows) {
		return portal.Session{}, platform.ErrNotFound
	}
	if err != nil {
		return portal.Session{}, fault.Wrap(err, "load portal session")
	}
	return item, nil
}

func scanPublication(row rowScanner) (portal.Publication, error) {
	var (
		id, slug, name, desc, prompt, digest, knowledgeJSON string
		visibility, binding, effort, quickLinksJSON, status string
		revision, createdAt, updatedAt                      int64
		deletedAt                                           sql.NullInt64
	)
	if err := row.Scan(
		&id, &slug, &name, &desc, &prompt, &digest,
		&knowledgeJSON, &visibility, &binding, &effort,
		&quickLinksJSON, &status, &revision, &createdAt, &updatedAt, &deletedAt,
	); err != nil {
		return portal.Publication{}, err
	}
	publicationID, err := platform.ParseID(id)
	if err != nil {
		return portal.Publication{}, fmt.Errorf("parse portal publication ID: %w", err)
	}
	bindingID, err := platform.ParseID(binding)
	if err != nil {
		return portal.Publication{}, fmt.Errorf("parse portal model binding ID: %w", err)
	}
	var knowledgeDirs []string
	if err := json.Unmarshal([]byte(knowledgeJSON), &knowledgeDirs); err != nil {
		return portal.Publication{}, fmt.Errorf("parse portal knowledge directories: %w", err)
	}
	var quickLinks []portal.QuickLink
	if err := json.Unmarshal([]byte(quickLinksJSON), &quickLinks); err != nil {
		return portal.Publication{}, fmt.Errorf("parse portal quick links: %w", err)
	}
	item := portal.Publication{
		ID:              publicationID,
		Slug:            slug,
		PortalName:      name,
		PortalDesc:      desc,
		PromptText:      prompt,
		PromptSHA256:    digest,
		KnowledgeDirs:   knowledgeDirs,
		Visibility:      visibility,
		ModelBindingID:  bindingID,
		ReasoningEffort: model.ReasoningEffort(effort),
		QuickLinks:      quickLinks,
		Status:          status,
		Revision:        platform.Revision(revision),
		CreatedAt:       platform.TimeFromMillis(createdAt),
		UpdatedAt:       platform.TimeFromMillis(updatedAt),
	}
	if deletedAt.Valid {
		value := platform.TimeFromMillis(deletedAt.Int64)
		item.DeletedAt = &value
	}
	return item, nil
}

func scanSession(row rowScanner) (portal.Session, error) {
	var (
		id, channel, title, status     string
		publicationID, agentSlug       sql.NullString
		agentName, agentDesc           sql.NullString
		visitorKey, visitorIP          sql.NullString
		revision, createdAt, updatedAt int64
		deletedAt                      sql.NullInt64
	)
	if err := row.Scan(
		&id, &channel, &title, &publicationID,
		&agentSlug, &agentName, &agentDesc,
		&visitorKey, &visitorIP, &status, &revision,
		&createdAt, &updatedAt, &deletedAt,
	); err != nil {
		return portal.Session{}, err
	}
	sessionID, err := platform.ParseID(id)
	if err != nil {
		return portal.Session{}, fmt.Errorf("parse portal session ID: %w", err)
	}
	item := portal.Session{
		ID:               sessionID,
		Channel:          channel,
		Title:            title,
		AgentSlug:        agentSlug.String,
		AgentName:        agentName.String,
		AgentDescription: agentDesc.String,
		Status:           status,
		Revision:         platform.Revision(revision),
		CreatedAt:        platform.TimeFromMillis(createdAt),
		UpdatedAt:        platform.TimeFromMillis(updatedAt),
	}
	if publicationID.Valid {
		parsed, err := platform.ParseID(publicationID.String)
		if err != nil {
			return portal.Session{}, fmt.Errorf("parse portal session publication ID: %w", err)
		}
		item.PublicationID = &parsed
	}
	if visitorKey.Valid {
		value := visitorKey.String
		item.VisitorKey = &value
	}
	if visitorIP.Valid {
		value := visitorIP.String
		item.VisitorIP = &value
	}
	if deletedAt.Valid {
		value := platform.TimeFromMillis(deletedAt.Int64)
		item.DeletedAt = &value
	}
	return item, nil
}

func pointerStringArg(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}

func pointerTimeArg(value *time.Time) any {
	if value == nil {
		return nil
	}
	return platform.UnixMillis(*value)
}

func isUniqueConstraint(err error, target string) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "unique constraint failed") &&
		strings.Contains(strings.ToLower(err.Error()), strings.ToLower(target))
}
