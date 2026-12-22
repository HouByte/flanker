package todo

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/HouByte/flanker/internal/platform"
)

const (
	// DefaultListLimit is used when a list request does not set a limit.
	DefaultListLimit = 50
	// MaxListLimit is the largest page size accepted by the Todo query layer.
	MaxListLimit = 200
)

// OwnerFilter selects Todos owned by a user or unassigned Todos.
type OwnerFilter struct {
	UserID     *platform.ID
	Unassigned bool
}

// DueFilter constrains due fields without conflating epoch days and instants.
type DueFilter struct {
	Kind    *DueKind
	DayFrom *int64
	DayTo   *int64
	AtFrom  *time.Time
	AtTo    *time.Time
}

// SortField is a whitelisted Todo list sort column.
type SortField string

const (
	// SortUpdatedAt sorts by the latest write time.
	SortUpdatedAt SortField = "updated_at_ms"
	// SortCreatedAt sorts by creation time.
	SortCreatedAt SortField = "created_at_ms"
	// SortDueAt sorts by timestamped due time with nulls last.
	SortDueAt SortField = "due_at_ms"
)

// SortDirection is an ascending or descending sort direction.
type SortDirection string

const (
	// SortAsc orders from smallest to largest.
	SortAsc SortDirection = "asc"
	// SortDesc orders from largest to smallest.
	SortDesc SortDirection = "desc"
)

// Sort is a deterministic primary sort plus the id tie-breaker.
type Sort struct {
	Field     SortField
	Direction SortDirection
}

// DefaultSort returns the deterministic default list order.
func DefaultSort() Sort {
	return Sort{Field: SortUpdatedAt, Direction: SortDesc}
}

// ParseSort parses an API-style sort expression such as updated_at_ms:desc,id:desc.
func ParseSort(raw string) (Sort, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return DefaultSort(), nil
	}

	parts := strings.Split(raw, ",")
	if len(parts) < 1 || len(parts) > 2 {
		return Sort{}, platform.NewInvalidSort("sort must contain a primary field and optional id tie-breaker")
	}

	field, direction, err := parseSortPart(parts[0])
	if err != nil {
		return Sort{}, err
	}
	if field == "id" {
		return Sort{}, platform.NewInvalidSort("id cannot be the primary sort field")
	}
	sortSpec := Sort{Field: SortField(field), Direction: SortDirection(direction)}
	if err := sortSpec.Validate(); err != nil {
		return Sort{}, err
	}

	if len(parts) == 2 {
		secondField, secondDirection, err := parseSortPart(parts[1])
		if err != nil {
			return Sort{}, err
		}
		if secondField != "id" || secondDirection != direction {
			return Sort{}, platform.NewInvalidSort("secondary sort must match id:<primary-direction>")
		}
	}
	return sortSpec, nil
}

func parseSortPart(part string) (string, string, error) {
	pair := strings.Split(part, ":")
	if len(pair) != 2 || strings.TrimSpace(pair[0]) == "" || strings.TrimSpace(pair[1]) == "" {
		return "", "", platform.NewInvalidSort("sort item must use field:direction")
	}
	return strings.TrimSpace(pair[0]), strings.ToLower(strings.TrimSpace(pair[1])), nil
}

// String returns the canonical API-style sort expression with its id tie-breaker.
func (s Sort) String() string {
	if s.Field == "" && s.Direction == "" {
		s = DefaultSort()
	}
	return string(s.Field) + ":" + string(s.Direction) + ",id:" + string(s.Direction)
}

// Validate checks the sort whitelist and direction.
func (s Sort) Validate() error {
	switch s.Field {
	case SortUpdatedAt, SortCreatedAt, SortDueAt:
	default:
		return platform.NewInvalidSort("sort field must be updated_at_ms, created_at_ms, or due_at_ms")
	}
	if s.Direction != SortAsc && s.Direction != SortDesc {
		return platform.NewInvalidSort("sort direction must be asc or desc")
	}
	return nil
}

func normalizeSort(s Sort) (Sort, error) {
	if s.Field == "" && s.Direction == "" {
		return DefaultSort(), nil
	}
	if err := s.Validate(); err != nil {
		return Sort{}, err
	}
	return s, nil
}

// ListInput is a caller-supplied Todo query.
type ListInput struct {
	Statuses    []Status
	Owner       *OwnerFilter
	SourceTypes []SourceType
	SourceID    *string
	Due         DueFilter
	TagsAll     []string
	TagsAny     []string
	TagsNone    []string
	Query       string
	Sort        Sort
	Limit       int
	Cursor      string
}

// CursorPosition is the decoded keyset position bound to a filter and sort.
type CursorPosition struct {
	Value *int64
	ID    platform.ID
}

// ListQuery is a validated workspace-scoped query for the persistence layer.
type ListQuery struct {
	WorkspaceID platform.ID
	Statuses    []Status
	Owner       *OwnerFilter
	SourceTypes []SourceType
	SourceID    *string
	Due         DueFilter
	TagsAll     []string
	TagsAny     []string
	TagsNone    []string
	SearchTerms []string
	Sort        Sort
	Limit       int
	Cursor      *CursorPosition
}

// ListResult is the storage result before the service creates the next cursor.
type ListResult struct {
	Items   []Todo
	HasMore bool
}

// Page is a cursor-paginated Todo list.
type Page struct {
	Items      []Todo
	NextCursor string
	HasMore    bool
}

type cursorEnvelope struct {
	Version     int    `json:"v"`
	Fingerprint string `json:"f"`
	Sort        string `json:"s"`
	Value       *int64 `json:"value"`
	ID          string `json:"id"`
}

type canonicalFilter struct {
	WorkspaceID     string   `json:"workspace_id"`
	Statuses        []string `json:"statuses,omitempty"`
	HasOwner        bool     `json:"has_owner,omitempty"`
	OwnerUnassigned bool     `json:"owner_unassigned,omitempty"`
	OwnerUserID     string   `json:"owner_user_id,omitempty"`
	SourceTypes     []string `json:"source_types,omitempty"`
	SourceID        string   `json:"source_id,omitempty"`
	SourceIDSet     bool     `json:"source_id_set,omitempty"`
	DueKind         string   `json:"due_kind,omitempty"`
	DueDayFrom      *int64   `json:"due_day_from,omitempty"`
	DueDayTo        *int64   `json:"due_day_to,omitempty"`
	DueAtFrom       *int64   `json:"due_at_from,omitempty"`
	DueAtTo         *int64   `json:"due_at_to,omitempty"`
	TagsAll         []string `json:"tags_all,omitempty"`
	TagsAny         []string `json:"tags_any,omitempty"`
	TagsNone        []string `json:"tags_none,omitempty"`
	SearchTerms     []string `json:"search_terms,omitempty"`
	Sort            string   `json:"sort"`
}

func normalizeListInput(workspaceID platform.ID, input ListInput) (ListQuery, error) {
	query := ListQuery{WorkspaceID: workspaceID}

	for _, status := range input.Statuses {
		if err := ValidateStatus(status); err != nil {
			return ListQuery{}, err
		}
		query.Statuses = append(query.Statuses, status)
	}
	query.Statuses = dedupeStatuses(query.Statuses)

	if input.Owner != nil {
		if input.Owner.Unassigned && input.Owner.UserID != nil {
			return ListQuery{}, platform.NewValidation("owner", "invalid", "owner filter cannot be both assigned and unassigned")
		}
		if !input.Owner.Unassigned && input.Owner.UserID == nil {
			return ListQuery{}, platform.NewValidation("owner", "invalid", "owner filter requires a user ID or unassigned=true")
		}
		owner := &OwnerFilter{Unassigned: input.Owner.Unassigned}
		if input.Owner.UserID != nil {
			id, err := platform.ParseID(string(*input.Owner.UserID))
			if err != nil {
				return ListQuery{}, platform.NewValidation("owner_user_id", "invalid", "owner user ID must be a canonical ULID")
			}
			owner.UserID = &id
		}
		query.Owner = owner
	}

	for _, sourceType := range input.SourceTypes {
		if !sourceType.Valid() {
			return ListQuery{}, platform.NewValidation("source_type", "invalid", "source type is not supported")
		}
		query.SourceTypes = append(query.SourceTypes, sourceType)
	}
	query.SourceTypes = dedupeSourceTypes(query.SourceTypes)

	if input.SourceID != nil {
		sourceID := strings.TrimSpace(*input.SourceID)
		if sourceID == "" {
			return ListQuery{}, platform.NewValidation("source_id", "required", "source ID cannot be blank")
		}
		if err := validateOptionalText("source_id", &sourceID, maxSourceIDRunes); err != nil {
			return ListQuery{}, err
		}
		query.SourceID = &sourceID
	}

	if input.Due.Kind != nil {
		kind := *input.Due.Kind
		if !kind.Valid() {
			return ListQuery{}, platform.NewValidation("due_kind", "invalid", "due kind must be none, date, or datetime")
		}
		query.Due.Kind = &kind
	}
	if input.Due.DayFrom != nil {
		value := *input.Due.DayFrom
		query.Due.DayFrom = &value
	}
	if input.Due.DayTo != nil {
		value := *input.Due.DayTo
		query.Due.DayTo = &value
	}
	if query.Due.DayFrom != nil && query.Due.DayTo != nil && *query.Due.DayFrom > *query.Due.DayTo {
		return ListQuery{}, platform.NewValidation("due_day", "invalid_range", "due day range start must not exceed end")
	}
	if input.Due.AtFrom != nil {
		if input.Due.AtFrom.IsZero() {
			return ListQuery{}, platform.NewValidation("due_at_ms", "invalid", "due range start cannot be zero")
		}
		value := platform.NormalizeTime(*input.Due.AtFrom)
		query.Due.AtFrom = &value
	}
	if input.Due.AtTo != nil {
		if input.Due.AtTo.IsZero() {
			return ListQuery{}, platform.NewValidation("due_at_ms", "invalid", "due range end cannot be zero")
		}
		value := platform.NormalizeTime(*input.Due.AtTo)
		query.Due.AtTo = &value
	}
	if query.Due.AtFrom != nil && query.Due.AtTo != nil && query.Due.AtFrom.After(*query.Due.AtTo) {
		return ListQuery{}, platform.NewValidation("due_at_ms", "invalid_range", "due time range start must not exceed end")
	}

	var err error
	if query.TagsAll, err = normalizeTagFilter(input.TagsAll); err != nil {
		return ListQuery{}, err
	}
	if query.TagsAny, err = normalizeTagFilter(input.TagsAny); err != nil {
		return ListQuery{}, err
	}
	if query.TagsNone, err = normalizeTagFilter(input.TagsNone); err != nil {
		return ListQuery{}, err
	}

	if query.SearchTerms, err = NormalizeSearchTerms(input.Query); err != nil {
		return ListQuery{}, err
	}

	if query.Sort, err = normalizeSort(input.Sort); err != nil {
		return ListQuery{}, err
	}

	query.Limit = input.Limit
	if query.Limit == 0 {
		query.Limit = DefaultListLimit
	}
	if query.Limit < 0 || query.Limit > MaxListLimit {
		return ListQuery{}, platform.NewValidation("limit", "out_of_range", "limit must be between 1 and 200")
	}
	return query, nil
}

func normalizeTagFilter(names []string) ([]string, error) {
	if len(names) == 0 {
		return nil, nil
	}
	keys := make([]string, 0, len(names))
	seen := make(map[string]struct{}, len(names))
	for _, raw := range names {
		key, err := NormalizeTagKey(raw)
		if err != nil {
			return nil, err
		}
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys, nil
}

func dedupeStatuses(values []Status) []Status {
	if len(values) == 0 {
		return nil
	}
	seen := make(map[Status]struct{}, len(values))
	out := make([]Status, 0, len(values))
	for _, value := range values {
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func dedupeSourceTypes(values []SourceType) []SourceType {
	if len(values) == 0 {
		return nil
	}
	seen := make(map[SourceType]struct{}, len(values))
	out := make([]SourceType, 0, len(values))
	for _, value := range values {
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func listFingerprint(query ListQuery) string {
	canonical := canonicalFilter{
		WorkspaceID: query.WorkspaceID.String(),
		Sort:        query.Sort.String(),
	}
	for _, status := range query.Statuses {
		canonical.Statuses = append(canonical.Statuses, string(status))
	}
	if query.Owner != nil {
		canonical.HasOwner = true
		canonical.OwnerUnassigned = query.Owner.Unassigned
		if query.Owner.UserID != nil {
			canonical.OwnerUserID = query.Owner.UserID.String()
		}
	}
	for _, sourceType := range query.SourceTypes {
		canonical.SourceTypes = append(canonical.SourceTypes, string(sourceType))
	}
	if query.SourceID != nil {
		canonical.SourceIDSet = true
		canonical.SourceID = *query.SourceID
	}
	if query.Due.Kind != nil {
		canonical.DueKind = string(*query.Due.Kind)
	}
	if query.Due.DayFrom != nil {
		value := *query.Due.DayFrom
		canonical.DueDayFrom = &value
	}
	if query.Due.DayTo != nil {
		value := *query.Due.DayTo
		canonical.DueDayTo = &value
	}
	if query.Due.AtFrom != nil {
		value := platform.UnixMillis(*query.Due.AtFrom)
		canonical.DueAtFrom = &value
	}
	if query.Due.AtTo != nil {
		value := platform.UnixMillis(*query.Due.AtTo)
		canonical.DueAtTo = &value
	}
	canonical.TagsAll = append([]string(nil), query.TagsAll...)
	canonical.TagsAny = append([]string(nil), query.TagsAny...)
	canonical.TagsNone = append([]string(nil), query.TagsNone...)
	canonical.SearchTerms = append([]string(nil), query.SearchTerms...)

	encoded, err := json.Marshal(canonical)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

func cursorValueForSort(t Todo, sortSpec Sort) *int64 {
	switch sortSpec.Field {
	case SortUpdatedAt:
		value := platform.UnixMillis(t.UpdatedAt)
		return &value
	case SortCreatedAt:
		value := platform.UnixMillis(t.CreatedAt)
		return &value
	case SortDueAt:
		if t.Due.Kind == DueDatetime && t.Due.At != nil {
			value := platform.UnixMillis(*t.Due.At)
			return &value
		}
		return nil
	default:
		return nil
	}
}

func encodeCursor(query ListQuery, last Todo) (string, error) {
	value := cursorValueForSort(last, query.Sort)
	if query.Sort.Field != SortDueAt && value == nil {
		return "", platform.NewInvalidCursor("cursor lacks a value for the active sort")
	}
	envelope := cursorEnvelope{
		Version:     1,
		Fingerprint: listFingerprint(query),
		Sort:        query.Sort.String(),
		Value:       value,
		ID:          last.ID.String(),
	}
	encoded, err := json.Marshal(envelope)
	if err != nil {
		return "", platform.NewInvalidCursor("encode cursor")
	}
	return base64.RawURLEncoding.EncodeToString(encoded), nil
}

func decodeCursor(raw string, query ListQuery) (*CursorPosition, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil, platform.NewInvalidCursor("cursor is not valid base64url")
	}

	var envelope cursorEnvelope
	decoder := json.NewDecoder(bytes.NewReader(decoded))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&envelope); err != nil {
		return nil, platform.NewInvalidCursor("cursor payload is invalid")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, platform.NewInvalidCursor("cursor payload has trailing data")
	}
	if envelope.Version != 1 {
		return nil, platform.NewInvalidCursor("cursor version is not supported")
	}
	if envelope.Fingerprint == "" || envelope.Fingerprint != listFingerprint(query) {
		return nil, platform.NewInvalidCursor("cursor does not match the current filter")
	}
	if envelope.Sort != query.Sort.String() {
		return nil, platform.NewInvalidCursor("cursor does not match the current sort")
	}
	if query.Sort.Field != SortDueAt && envelope.Value == nil {
		return nil, platform.NewInvalidCursor("cursor is missing the primary sort value")
	}
	id, err := platform.ParseID(envelope.ID)
	if err != nil {
		return nil, platform.NewInvalidCursor("cursor Todo ID is invalid")
	}
	return &CursorPosition{Value: envelope.Value, ID: id}, nil
}
