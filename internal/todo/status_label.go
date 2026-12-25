package todo

import (
	"context"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/HouByte/flanker/internal/fault"
	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

const maxStatusLabelRunes = 60

// NormalizeStatusLabelName applies the same Unicode and whitespace rules as tags.
func NormalizeStatusLabelName(raw string) (string, string, error) {
	if !utf8.ValidString(raw) || strings.ContainsRune(raw, 0) {
		return "", "", platform.NewValidation("name", "invalid_text", "status label name must be valid UTF-8 without NUL")
	}
	name := strings.Join(strings.Fields(norm.NFKC.String(raw)), " ")
	if name == "" {
		return "", "", platform.NewValidation("name", "required", "status label name is required")
	}
	if utf8.RuneCountInString(name) > maxStatusLabelRunes {
		return "", "", platform.NewValidation("name", "too_long", "status label name must be at most 60 characters")
	}
	return name, cases.Fold().String(name), nil
}

// ValidateStatusLabel checks one custom status label before persistence.
func ValidateStatusLabel(label StatusLabel) error {
	if !label.ID.Valid() || !label.WorkspaceID.Valid() {
		return platform.NewValidation("status_label", "invalid", "status label and workspace IDs must be canonical ULIDs")
	}
	if _, _, err := NormalizeStatusLabelName(label.Name); err != nil {
		return err
	}
	if !label.Bucket.Valid() {
		return platform.NewValidation("bucket", "invalid", "status label bucket must be open, doing, waiting, blocked, done, or canceled")
	}
	if !label.Revision.Valid() {
		return platform.NewValidation("revision", "invalid", "status label revision must be at least 1")
	}
	if label.CreatedAt.IsZero() || label.UpdatedAt.IsZero() {
		return platform.NewValidation("timestamps", "required", "status label timestamps are required")
	}
	return nil
}

// StatusLabelService applies custom Todo status label use cases.
type StatusLabelService struct {
	repo  StatusLabelRepository
	ids   platform.Generator
	clock platform.Clock
}

// NewStatusLabelService creates a custom status label service.
func NewStatusLabelService(repo StatusLabelRepository, ids platform.Generator, clock platform.Clock) *StatusLabelService {
	if clock == nil {
		clock = platform.SystemClock{}
	}
	return &StatusLabelService{repo: repo, ids: ids, clock: clock}
}

// List returns active custom status labels in deterministic bucket order.
func (s *StatusLabelService) List(ctx context.Context, principal identity.Principal) ([]StatusLabel, error) {
	if err := validatePrincipal(principal); err != nil {
		return nil, err
	}
	items, err := s.repo.ListStatusLabels(ctx, principal.WorkspaceID())
	if err != nil {
		return nil, err
	}
	active := make([]StatusLabel, 0, len(items))
	for _, item := range items {
		if item.ArchivedAt == nil {
			active = append(active, item)
		}
	}
	sort.Slice(active, func(i, j int) bool {
		left, right := statusBucketOrder(active[i].Bucket), statusBucketOrder(active[j].Bucket)
		if left != right {
			return left < right
		}
		if active[i].CreatedAt.Equal(active[j].CreatedAt) {
			return active[i].ID < active[j].ID
		}
		return active[i].CreatedAt.Before(active[j].CreatedAt)
	})
	return active, nil
}

// Get returns one custom status label, including archived records for validation.
func (s *StatusLabelService) Get(ctx context.Context, principal identity.Principal, statusLabelID platform.ID) (StatusLabel, error) {
	if err := validatePrincipal(principal); err != nil {
		return StatusLabel{}, err
	}
	id, err := canonicalID("status_label_id", statusLabelID)
	if err != nil {
		return StatusLabel{}, err
	}
	return s.repo.GetStatusLabel(ctx, principal.WorkspaceID(), id)
}

// Create adds a custom status label bound to one lifecycle bucket.
func (s *StatusLabelService) Create(ctx context.Context, principal identity.Principal, name string, bucket Status) (StatusLabel, error) {
	if err := validatePrincipal(principal); err != nil {
		return StatusLabel{}, err
	}
	if err := validateCustomStatusBucket(bucket); err != nil {
		return StatusLabel{}, err
	}
	normalizedName, key, err := NormalizeStatusLabelName(name)
	if err != nil {
		return StatusLabel{}, err
	}
	if err := s.ensureUniqueName(ctx, principal.WorkspaceID(), normalizedName, key, ""); err != nil {
		return StatusLabel{}, err
	}
	now := platform.NormalizeTime(s.clock.Now())
	id, err := s.newID("status label ID")
	if err != nil {
		return StatusLabel{}, err
	}
	eventID, err := s.newID("status label creation event ID")
	if err != nil {
		return StatusLabel{}, err
	}
	label := StatusLabel{
		ID:            id,
		WorkspaceID:   principal.WorkspaceID(),
		Name:          normalizedName,
		NormalizedKey: key,
		Bucket:        bucket,
		Revision:      platform.InitialRevision,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	event, err := s.statusLabelEvent(eventID, outbox.TopicTodoStatusLabelCreated, label, principal, now)
	if err != nil {
		return StatusLabel{}, err
	}
	return s.repo.CreateStatusLabel(ctx, CreateStatusLabelParams{StatusLabel: label, Event: event})
}

// Rename changes only the display name of a custom status label.
func (s *StatusLabelService) Rename(ctx context.Context, principal identity.Principal, statusLabelID platform.ID, expected platform.Revision, name string) (StatusLabel, error) {
	if err := validatePrincipal(principal); err != nil {
		return StatusLabel{}, err
	}
	id, err := canonicalID("status_label_id", statusLabelID)
	if err != nil {
		return StatusLabel{}, err
	}
	if !expected.Valid() {
		return StatusLabel{}, platform.NewValidation("expected_revision", "invalid", "expected revision must be at least 1")
	}
	normalizedName, key, err := NormalizeStatusLabelName(name)
	if err != nil {
		return StatusLabel{}, err
	}
	if err := s.ensureUniqueName(ctx, principal.WorkspaceID(), normalizedName, key, id); err != nil {
		return StatusLabel{}, err
	}
	existing, err := s.repo.GetStatusLabel(ctx, principal.WorkspaceID(), id)
	if err != nil {
		return StatusLabel{}, err
	}
	if existing.Revision != expected {
		return StatusLabel{}, platform.NewRevisionConflict(expected, existing.Revision)
	}
	if existing.ArchivedAt != nil {
		return StatusLabel{}, platform.NewValidation("status_label_id", "archived", "archived status labels cannot be renamed")
	}
	if existing.Name == normalizedName && existing.NormalizedKey == key {
		return existing, nil
	}
	now := platform.NormalizeTime(s.clock.Now())
	existing.Name = normalizedName
	existing.NormalizedKey = key
	existing.Revision = existing.Revision.Next()
	existing.UpdatedAt = now
	eventID, err := s.newID("status label rename event ID")
	if err != nil {
		return StatusLabel{}, err
	}
	event, err := s.statusLabelEvent(eventID, outbox.TopicTodoStatusLabelRenamed, existing, principal, now)
	if err != nil {
		return StatusLabel{}, err
	}
	return s.repo.RenameStatusLabel(ctx, RenameStatusLabelParams{
		WorkspaceID:      principal.WorkspaceID(),
		StatusLabelID:    id,
		ExpectedRevision: expected,
		Name:             normalizedName,
		NormalizedKey:    key,
		Now:              now,
		Event:            event,
	})
}

// Archive tombstones an unused custom status label.
func (s *StatusLabelService) Archive(ctx context.Context, principal identity.Principal, statusLabelID platform.ID, expected platform.Revision) error {
	if err := validatePrincipal(principal); err != nil {
		return err
	}
	id, err := canonicalID("status_label_id", statusLabelID)
	if err != nil {
		return err
	}
	if !expected.Valid() {
		return platform.NewValidation("expected_revision", "invalid", "expected revision must be at least 1")
	}
	existing, err := s.repo.GetStatusLabel(ctx, principal.WorkspaceID(), id)
	if err != nil {
		return err
	}
	if existing.Revision != expected {
		return platform.NewRevisionConflict(expected, existing.Revision)
	}
	if existing.ArchivedAt != nil {
		return nil
	}
	now := platform.NormalizeTime(s.clock.Now())
	eventID, err := s.newID("status label archive event ID")
	if err != nil {
		return err
	}
	event, err := s.statusLabelEvent(eventID, outbox.TopicTodoStatusLabelArchived, existing, principal, now)
	if err != nil {
		return err
	}
	return s.repo.ArchiveStatusLabel(ctx, ArchiveStatusLabelParams{
		WorkspaceID:      principal.WorkspaceID(),
		StatusLabelID:    id,
		ExpectedRevision: expected,
		Now:              now,
		Event:            event,
	})
}

func (s *StatusLabelService) ensureUniqueName(ctx context.Context, workspaceID platform.ID, name, key string, exceptID platform.ID) error {
	items, err := s.repo.ListStatusLabels(ctx, workspaceID)
	if err != nil {
		return err
	}
	for _, item := range items {
		if item.ID != exceptID && item.NormalizedKey == key {
			return platform.NewConflict("status_label_conflict", "another custom status label already uses that name")
		}
	}
	for _, bucket := range []Status{StatusOpen, StatusDoing, StatusWaiting, StatusBlocked, Status("review"), StatusDone, StatusCanceled} {
		defaultName := DefaultStatusLabel(bucket)
		_, defaultKey, err := NormalizeStatusLabelName(defaultName)
		if err == nil && defaultKey == key {
			return platform.NewConflict("status_label_conflict", "status label name conflicts with a built-in status")
		}
	}
	return nil
}

func (s *StatusLabelService) statusLabelEvent(id platform.ID, topic string, label StatusLabel, principal identity.Principal, now time.Time) (outbox.Event, error) {
	workspaceID := label.WorkspaceID
	return outbox.NewEvent(
		id,
		&workspaceID,
		topic,
		"todo_status",
		label.ID.String(),
		outbox.StatusLabelEventPayload{
			WorkspaceID:   workspaceID.String(),
			StatusLabelID: label.ID.String(),
			Name:          label.Name,
			NormalizedKey: label.NormalizedKey,
			Bucket:        string(label.Bucket),
			ActorType:     string(principal.Actor.Type),
			ActorID:       principal.Actor.ID,
		},
		now,
	)
}

func (s *StatusLabelService) newID(label string) (platform.ID, error) {
	id, err := s.ids.NewID()
	if err != nil {
		return "", fault.Wrap(err, "generate "+label)
	}
	if !id.Valid() {
		return "", platform.NewValidation("id", "invalid", label+" must be a canonical ULID")
	}
	return id, nil
}

func validateCustomStatusBucket(bucket Status) error {
	if bucket == Status("review") {
		return platform.NewValidation("bucket", "reserved", "review is reserved for the Agent workflow")
	}
	if !bucket.Valid() {
		return platform.NewValidation("bucket", "invalid", "bucket must be open, doing, waiting, blocked, done, or canceled")
	}
	return nil
}

func statusBucketOrder(bucket Status) int {
	switch bucket {
	case StatusOpen:
		return 1
	case StatusDoing:
		return 2
	case StatusWaiting:
		return 3
	case StatusBlocked:
		return 4
	case Status("review"):
		return 5
	case StatusDone:
		return 6
	case StatusCanceled:
		return 7
	default:
		return 99
	}
}
