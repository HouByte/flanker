package todo

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
)

const (
	maxLinkTokenRunes = 32
	maxTargetIDRunes  = 128
	maxURLTargetRunes = 2048
	maxLabelRunes     = 255
	linkTargetTypeURL = "url"
)

// Link is a generic reference attached to a Todo without owning the target domain.
type Link struct {
	ID             platform.ID
	WorkspaceID    platform.ID
	TodoID         platform.ID
	Relation       string
	TargetType     string
	TargetID       string
	TargetRevision *platform.Revision
	LabelSnapshot  *string
	CreatedBy      identity.Actor
	CreatedAt      time.Time
}

// AddLinkInput describes a generic Todo link to create.
type AddLinkInput struct {
	Relation       string
	TargetType     string
	TargetID       string
	TargetRevision *platform.Revision
	LabelSnapshot  *string
}

// AddLinkParams atomically persists a link, its Todo revision, activity, and outbox event.
type AddLinkParams struct {
	WorkspaceID      platform.ID
	TodoID           platform.ID
	ExpectedRevision platform.Revision
	Todo             Todo
	Link             Link
	Activity         Activity
	Event            outbox.Event
	Now              time.Time
}

// RemoveLinkParams atomically removes a link with its Todo revision, activity, and outbox event.
type RemoveLinkParams struct {
	WorkspaceID      platform.ID
	TodoID           platform.ID
	LinkID           platform.ID
	ExpectedRevision platform.Revision
	Todo             Todo
	Activity         Activity
	Event            outbox.Event
	Now              time.Time
}

// LinkRepository is the persistence contract for generic Todo links.
type LinkRepository interface {
	GetTodoWithLinks(ctx context.Context, workspaceID, todoID platform.ID) (Todo, []Link, error)
	ListLinks(ctx context.Context, workspaceID, todoID platform.ID) ([]Link, error)
	AddLink(ctx context.Context, params AddLinkParams) (Todo, Link, error)
	RemoveLink(ctx context.Context, params RemoveLinkParams) (Todo, error)
}

// ValidateLink checks the generic link invariants before persistence.
func ValidateLink(link Link) error {
	if !link.ID.Valid() {
		return platform.NewValidation("link_id", "invalid", "link ID must be a canonical ULID")
	}
	if !link.WorkspaceID.Valid() || !link.TodoID.Valid() {
		return platform.NewValidation("link", "invalid", "link workspace and Todo IDs must be canonical ULIDs")
	}
	if _, err := normalizeLinkToken("relation", link.Relation); err != nil {
		return err
	}
	targetType, err := normalizeLinkToken("target_type", link.TargetType)
	if err != nil {
		return err
	}
	if _, err := normalizeLinkTarget(targetType, link.TargetID); err != nil {
		return err
	}
	if link.TargetRevision != nil && !link.TargetRevision.Valid() {
		return platform.NewValidation("target_revision", "invalid", "target revision must be at least 1")
	}
	if _, err := normalizeLabelSnapshot(link.LabelSnapshot); err != nil {
		return err
	}
	if err := link.CreatedBy.Validate(); err != nil {
		return err
	}
	if link.CreatedAt.IsZero() || !isMillisecond(link.CreatedAt) {
		return platform.NewValidation("created_at_ms", "invalid", "link created time must use millisecond precision")
	}
	return nil
}

func normalizeAddLinkInput(input AddLinkInput) (AddLinkInput, error) {
	relation, err := normalizeLinkToken("relation", input.Relation)
	if err != nil {
		return AddLinkInput{}, err
	}
	targetType, err := normalizeLinkToken("target_type", input.TargetType)
	if err != nil {
		return AddLinkInput{}, err
	}
	targetID, err := normalizeLinkTarget(targetType, input.TargetID)
	if err != nil {
		return AddLinkInput{}, err
	}
	label, err := normalizeLabelSnapshot(input.LabelSnapshot)
	if err != nil {
		return AddLinkInput{}, err
	}
	if input.TargetRevision != nil && !input.TargetRevision.Valid() {
		return AddLinkInput{}, platform.NewValidation("target_revision", "invalid", "target revision must be at least 1")
	}
	return AddLinkInput{
		Relation:       relation,
		TargetType:     targetType,
		TargetID:       targetID,
		TargetRevision: cloneRevision(input.TargetRevision),
		LabelSnapshot:  label,
	}, nil
}

func normalizeLinkToken(field, raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", platform.NewValidation(field, "required", field+" is required")
	}
	if !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
		return "", platform.NewValidation(field, "invalid_text", field+" must be valid UTF-8 without NUL")
	}
	if utf8.RuneCountInString(value) > maxLinkTokenRunes {
		return "", platform.NewValidation(field, "too_long", field+" is too long")
	}
	for i, r := range value {
		if r >= 'A' && r <= 'Z' {
			r += 'a' - 'A'
		}
		valid := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.'
		if !valid || (i == 0 && !(r >= 'a' && r <= 'z')) {
			return "", platform.NewValidation(field, "invalid", field+" must start with a letter and use lowercase letters, digits, _, -, or .")
		}
	}
	return strings.ToLower(value), nil
}

func normalizeLinkTarget(targetType, raw string) (string, error) {
	if targetType == linkTargetTypeURL {
		return normalizeWebsiteURL(raw)
	}
	return normalizeTargetID(raw)
}

func normalizeWebsiteURL(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", platform.NewValidation("target_id", "required", "website URL is required")
	}
	if !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
		return "", platform.NewValidation("target_id", "invalid_text", "website URL must be valid UTF-8 without NUL")
	}
	if utf8.RuneCountInString(value) > maxURLTargetRunes {
		return "", platform.NewValidation("target_id", "too_long", "website URL is too long")
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" || parsed.User != nil {
		return "", platform.NewValidation("target_id", "invalid_url", "website URL must be a valid http or https URL")
	}
	parsed.Scheme = strings.ToLower(parsed.Scheme)
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", platform.NewValidation("target_id", "invalid_url", "website URL must use http or https")
	}
	return parsed.String(), nil
}

func normalizeTargetID(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", platform.NewValidation("target_id", "required", "target ID is required")
	}
	if !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
		return "", platform.NewValidation("target_id", "invalid_text", "target ID must be valid UTF-8 without NUL")
	}
	if utf8.RuneCountInString(value) > maxTargetIDRunes {
		return "", platform.NewValidation("target_id", "too_long", "target ID is too long")
	}
	return value, nil
}

func normalizeLabelSnapshot(label *string) (*string, error) {
	if label == nil {
		return nil, nil
	}
	value := strings.TrimSpace(*label)
	if value == "" {
		return nil, nil
	}
	if !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
		return nil, platform.NewValidation("label_snapshot", "invalid_text", "label snapshot must be valid UTF-8 without NUL")
	}
	if utf8.RuneCountInString(value) > maxLabelRunes {
		return nil, platform.NewValidation("label_snapshot", "too_long", "label snapshot is too long")
	}
	return &value, nil
}

func cloneRevision(value *platform.Revision) *platform.Revision {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func linkActivityData(link Link) json.RawMessage {
	encoded, _ := json.Marshal(map[string]any{
		"link_id":     link.ID.String(),
		"relation":    link.Relation,
		"target_type": link.TargetType,
		"target_id":   link.TargetID,
	})
	return encoded
}

func linkRemovalActivityData(linkID platform.ID) json.RawMessage {
	encoded, _ := json.Marshal(map[string]any{"link_id": linkID.String(), "removed": true})
	return encoded
}
