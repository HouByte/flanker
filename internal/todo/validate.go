package todo

import (
	"encoding/json"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/platform"
)

const (
	// Calendar bounds keep persisted due and reminder values renderable by every client timezone.
	minTodoTimestampMs int64 = 0               // 1970-01-01T00:00:00Z
	maxTodoTimestampMs int64 = 253402214400000 // 9999-12-31T00:00:00Z
	minTodoDueDay      int64 = 0               // 1970-01-01
	maxTodoDueDay      int64 = 2932896         // 9999-12-31
)

// NormalizeDue validates the due shape and truncates datetime timestamps to UTC
// millisecond precision. Sub-millisecond input is normalized, not rejected.
func NormalizeDue(due Due) (Due, error) {
	if due.Kind == "" {
		due.Kind = DueNone
	}
	if !due.Kind.Valid() {
		return Due{}, platform.NewValidation("due_kind", "invalid", "due kind must be none, date, or datetime")
	}

	switch due.Kind {
	case DueNone:
		if due.Day != nil || due.At != nil {
			return Due{}, platform.NewValidation("due", "inconsistent", "undated Todos cannot include due values")
		}
	case DueDate:
		if due.Day == nil || due.At != nil {
			return Due{}, platform.NewValidation("due", "inconsistent", "date Todos require only due_day")
		}
		day := *due.Day
		if day < minTodoDueDay || day > maxTodoDueDay {
			return Due{}, platform.NewValidation("due_day", "out_of_range", "due_day must be between 1970-01-01 and 9999-12-31")
		}
		due.Day = &day
	case DueDatetime:
		if due.At == nil || due.Day != nil {
			return Due{}, platform.NewValidation("due", "inconsistent", "datetime Todos require only due_at")
		}
		at := platform.NormalizeTime(*due.At)
		if at.IsZero() {
			return Due{}, platform.NewValidation("due_at", "invalid", "due timestamp cannot be zero")
		}
		if err := validateCalendarTimestamp("due_at_ms", at.UnixMilli()); err != nil {
			return Due{}, err
		}
		due.At = &at
	}
	return due, nil
}

// ValidateTodo checks aggregate invariants before a write. Datetime due values
// are normalized by NormalizeDue, so raw sub-millisecond precision is accepted.
func ValidateTodo(t Todo) error {
	if !t.ID.Valid() {
		return platform.NewValidation("id", "invalid", "Todo ID must be a canonical ULID")
	}
	if t.OwnerUserID != nil && !t.OwnerUserID.Valid() {
		return platform.NewValidation("owner_user_id", "invalid", "owner user ID must be a canonical ULID")
	}
	if err := validateTitle(t.Title); err != nil {
		return err
	}
	if err := validateOptionalText("note", t.Note, 0); err != nil {
		return err
	}
	if err := validateOptionalText("next_action", t.NextAction, maxShortTextRunes); err != nil {
		return err
	}
	if err := validateOptionalText("acceptance_criteria", t.AcceptanceCriteria, 0); err != nil {
		return err
	}
	if err := ValidateStatus(t.Status); err != nil {
		return err
	}
	if t.StatusLabelID != nil {
		if !t.StatusLabelID.Valid() {
			return platform.NewValidation("status_label_id", "invalid", "status label ID must be a canonical ULID")
		}
		if t.StatusLabel == nil || t.StatusLabel.ID != *t.StatusLabelID {
			return platform.NewValidation("status_label_id", "invalid", "custom status label must be loaded with the Todo")
		}
	}
	if t.StatusLabel != nil {
		if err := ValidateStatusLabel(*t.StatusLabel); err != nil {
			return err
		}
		if t.StatusLabelID == nil || *t.StatusLabelID != t.StatusLabel.ID {
			return platform.NewValidation("status_label_id", "invalid", "custom status label ID does not match the loaded label")
		}
		if t.StatusLabel.Bucket != t.Status {
			return platform.NewValidation("status_label_id", "bucket_mismatch", "status label bucket must match Todo status")
		}
	}
	if err := validateOptionalText("status_reason", t.StatusReason, maxShortTextRunes); err != nil {
		return err
	}
	if t.Priority != nil && !t.Priority.Valid() {
		return platform.NewValidation("priority", "invalid", "priority must be P0, P1, P2, or P3")
	}
	if t.Due.Kind == "" {
		return platform.NewValidation("due_kind", "required", "due_kind must be explicitly set")
	}
	if _, err := NormalizeDue(t.Due); err != nil {
		return err
	}
	if t.RemindAt != nil {
		if t.RemindAt.IsZero() {
			return platform.NewValidation("remind_at_ms", "invalid", "reminder timestamp cannot be zero")
		}
		if !isMillisecond(*t.RemindAt) {
			return platform.NewValidation("remind_at_ms", "precision", "reminder timestamp must use millisecond precision")
		}
		if err := validateCalendarTimestamp("remind_at_ms", t.RemindAt.UnixMilli()); err != nil {
			return err
		}
	}
	if !t.Source.Type.Valid() {
		return platform.NewValidation("source_type", "invalid", "source type is not supported")
	}
	if err := validateOptionalText("source_id", t.Source.ID, maxSourceIDRunes); err != nil {
		return err
	}
	if err := t.CreatedBy.Validate(); err != nil {
		return err
	}
	if !t.Revision.Valid() {
		return platform.NewValidation("revision", "invalid", "revision must be at least 1")
	}
	if t.CreatedAt.IsZero() || t.UpdatedAt.IsZero() {
		return platform.NewValidation("timestamps", "required", "created and updated timestamps are required")
	}
	if !isMillisecond(t.CreatedAt) || !isMillisecond(t.UpdatedAt) {
		return platform.NewValidation("timestamps", "precision", "timestamps must use millisecond precision")
	}
	if t.UpdatedAt.Before(t.CreatedAt) {
		return platform.NewValidation("updated_at_ms", "invalid", "updated timestamp cannot precede created timestamp")
	}
	if t.ClosedAt != nil {
		if t.ClosedAt.IsZero() {
			return platform.NewValidation("closed_at_ms", "invalid", "closed timestamp cannot be zero")
		}
		if !isMillisecond(*t.ClosedAt) {
			return platform.NewValidation("closed_at_ms", "precision", "closed timestamp must use millisecond precision")
		}
		if t.ClosedAt.Before(t.CreatedAt) {
			return platform.NewValidation("closed_at_ms", "invalid", "closed timestamp cannot precede created timestamp")
		}
		if t.ClosedAt.After(t.UpdatedAt) {
			return platform.NewValidation("closed_at_ms", "invalid", "closed timestamp cannot follow updated timestamp")
		}
	}
	if t.DeletedAt != nil {
		if t.DeletedAt.IsZero() {
			return platform.NewValidation("deleted_at_ms", "invalid", "deleted timestamp cannot be zero")
		}
		if !isMillisecond(*t.DeletedAt) {
			return platform.NewValidation("deleted_at_ms", "precision", "deleted timestamp must use millisecond precision")
		}
		if t.DeletedAt.Before(t.CreatedAt) {
			return platform.NewValidation("deleted_at_ms", "invalid", "deleted timestamp cannot precede created timestamp")
		}
	}
	if t.Status.IsClosed() && t.ClosedAt == nil {
		return platform.NewValidation("closed_at_ms", "required", "closed Todos require closed_at_ms")
	}
	if !t.Status.IsClosed() && t.ClosedAt != nil {
		return platform.NewValidation("closed_at_ms", "unexpected", "open Todos cannot include closed_at_ms")
	}
	for _, tag := range t.Tags {
		if !tag.ID.Valid() {
			return platform.NewValidation("tags", "invalid", "tag ID must be a canonical ULID")
		}
	}
	return nil
}

// ValidateStatus checks that status is in the first-release set.
func ValidateStatus(status Status) error {
	if !status.Valid() {
		return platform.NewValidation("status", "invalid", "status must be open, doing, waiting, blocked, done, or canceled")
	}
	return nil
}

// ValidateActivity checks an append-only activity before persistence.
func ValidateActivity(a Activity) error {
	if !a.ID.Valid() {
		return platform.NewValidation("activity_id", "invalid", "activity ID must be a canonical ULID")
	}
	if !a.TodoID.Valid() {
		return platform.NewValidation("activity", "invalid", "activity Todo ID must be a canonical ULID")
	}
	if a.Kind == "" {
		return platform.NewValidation("kind", "required", "activity kind is required")
	}
	if err := a.Actor.Validate(); err != nil {
		return err
	}
	if a.Body != nil {
		if err := validateMultilineText("body", *a.Body); err != nil {
			return err
		}
	}
	if len(a.Data) > 0 && !json.Valid(a.Data) {
		return platform.NewValidation("data", "invalid_json", "activity data must be valid JSON")
	}
	if a.CreatedAt.IsZero() || !isMillisecond(a.CreatedAt) {
		return platform.NewValidation("created_at_ms", "invalid", "activity timestamp must be millisecond-precise")
	}
	return nil
}

func validateTitle(title string) error {
	if !utf8.ValidString(title) || strings.ContainsRune(title, 0) {
		return platform.NewValidation("title", "invalid_text", "title must be valid UTF-8 without NUL")
	}
	trimmed := strings.TrimSpace(title)
	if trimmed == "" {
		return platform.NewValidation("title", "required", "title is required")
	}
	if trimmed != title {
		return platform.NewValidation("title", "not_normalized", "title must be trimmed")
	}
	if containsControlCharacter(title) {
		return platform.NewValidation("title", "invalid_text", "title must not contain control characters")
	}
	if utf8.RuneCountInString(title) > maxTitleRunes {
		return platform.NewValidation("title", "too_long", "title must be at most 255 characters")
	}
	return nil
}

func normalizeTitle(title string) (string, error) {
	if !utf8.ValidString(title) || strings.ContainsRune(title, 0) {
		return "", platform.NewValidation("title", "invalid_text", "title must be valid UTF-8 without NUL")
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return "", platform.NewValidation("title", "required", "title is required")
	}
	if containsControlCharacter(title) {
		return "", platform.NewValidation("title", "invalid_text", "title must not contain control characters")
	}
	if utf8.RuneCountInString(title) > maxTitleRunes {
		return "", platform.NewValidation("title", "too_long", "title must be at most 255 characters")
	}
	return title, nil
}

func validateOptionalText(field string, value *string, maxRunes int) error {
	if value == nil {
		return nil
	}
	if err := validateMultilineText(field, *value); err != nil {
		return err
	}
	if maxRunes > 0 && utf8.RuneCountInString(*value) > maxRunes {
		return platform.NewValidation(field, "too_long", field+" is too long")
	}
	return nil
}

func normalizeOptionalText(field string, value *string, maxRunes int) (*string, error) {
	if value == nil {
		return nil, nil
	}
	normalized := normalizeLineBreaks(*value)
	if err := validateOptionalText(field, &normalized, maxRunes); err != nil {
		return nil, err
	}
	return &normalized, nil
}

func validateMultilineText(field, value string) error {
	if !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
		return platform.NewValidation(field, "invalid_text", field+" must be valid UTF-8 without NUL")
	}
	if strings.ContainsFunc(value, func(r rune) bool {
		return unicode.IsControl(r) && r != '\n' && r != '\t'
	}) {
		return platform.NewValidation(field, "invalid_text", field+" must not contain control characters")
	}
	return nil
}

func normalizeLineBreaks(value string) string {
	value = strings.ReplaceAll(value, "\r\n", "\n")
	return strings.ReplaceAll(value, "\r", "\n")
}

func validateCalendarTimestamp(field string, timestampMs int64) error {
	if timestampMs < minTodoTimestampMs || timestampMs > maxTodoTimestampMs {
		return platform.NewValidation(field, "out_of_range", field+" must be between 1970-01-01 and 9999-12-31 UTC")
	}
	return nil
}

func containsControlCharacter(value string) bool {
	return strings.ContainsFunc(value, unicode.IsControl)
}

func normalizeSource(source Source) (Source, error) {
	if source.Type == "" {
		source.Type = SourceManual
	}
	if !source.Type.Valid() {
		return Source{}, platform.NewValidation("source_type", "invalid", "source type is not supported")
	}
	if source.ID == nil {
		return source, nil
	}
	id := strings.TrimSpace(*source.ID)
	if id == "" {
		return Source{}, platform.NewValidation("source_id", "required", "source ID cannot be blank")
	}
	if !utf8.ValidString(id) || strings.ContainsRune(id, 0) {
		return Source{}, platform.NewValidation("source_id", "invalid_text", "source ID must be valid UTF-8 without NUL")
	}
	if utf8.RuneCountInString(id) > maxSourceIDRunes {
		return Source{}, platform.NewValidation("source_id", "too_long", "source ID must be at most 128 characters")
	}
	return Source{Type: source.Type, ID: &id}, nil
}

func normalizeOwner(owner *platform.ID) (*platform.ID, error) {
	if owner == nil {
		return nil, nil
	}
	parsed, err := platform.ParseID(string(*owner))
	if err != nil {
		return nil, platform.NewValidation("owner_user_id", "invalid", "owner user ID must be a canonical ULID")
	}
	return &parsed, nil
}

func normalizeRemindAt(value *time.Time) (*time.Time, error) {
	if value == nil {
		return nil, nil
	}
	if value.IsZero() {
		return nil, platform.NewValidation("remind_at_ms", "invalid", "reminder timestamp cannot be zero")
	}
	normalized := platform.NormalizeTime(*value)
	if err := validateCalendarTimestamp("remind_at_ms", normalized.UnixMilli()); err != nil {
		return nil, err
	}
	return &normalized, nil
}

func includeActor(actor identity.Actor) bool {
	return actor.Type != identity.ActorAgent && actor.Type != identity.ActorRoutine
}

func canManageLifecycle(actor identity.Actor) bool {
	return actor.Type == identity.ActorUser || actor.Type == identity.ActorSystem || actor.Type == identity.ActorMCPClient
}

func canDeleteTodo(actor identity.Actor) bool {
	return actor.Type == identity.ActorUser || actor.Type == identity.ActorSystem
}

func canManageTags(actor identity.Actor) bool {
	return actor.Type == identity.ActorUser || actor.Type == identity.ActorSystem || actor.Type == identity.ActorMCPClient
}

func isMillisecond(t time.Time) bool {
	return t.Nanosecond()%int(time.Millisecond) == 0
}
