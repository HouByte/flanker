package todo

import (
	"encoding/base64"
	"errors"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/platform"
)

func TestParseSort(t *testing.T) {
	valid := map[string]string{
		"":                           "updated_at_ms:desc,id:desc",
		"updated_at_ms:asc":          "updated_at_ms:asc,id:asc",
		"created_at_ms:desc,id:desc": "created_at_ms:desc,id:desc",
		"due_at_ms:asc,id:asc":       "due_at_ms:asc,id:asc",
	}
	for raw, want := range valid {
		got, err := ParseSort(raw)
		if err != nil {
			t.Fatalf("ParseSort(%q) error = %v", raw, err)
		}
		if got.String() != want {
			t.Fatalf("ParseSort(%q) = %q, want %q", raw, got.String(), want)
		}
	}

	invalid := []string{
		"title:asc",
		"updated_at_ms:sideways",
		"updated_at_ms:asc,id:desc",
		"updated_at_ms:asc,title:asc",
		"id:desc",
		"updated_at_ms",
		"updated_at_ms:asc,id:asc,extra:asc",
	}
	for _, raw := range invalid {
		if _, err := ParseSort(raw); !errors.Is(err, platform.ErrInvalidSort) || !errors.Is(err, platform.ErrValidation) {
			t.Fatalf("ParseSort(%q) error = %v, want invalid-sort validation", raw, err)
		}
	}
}

func TestNormalizeListInput(t *testing.T) {
	workspaceID, _ := testIDs(t)
	userID, _ := testIDs(t)
	atFrom := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	atTo := atFrom.Add(time.Hour)

	query, err := normalizeListInput(workspaceID, ListInput{
		Statuses:    []Status{StatusDone, StatusOpen, StatusOpen},
		Owner:       &OwnerFilter{UserID: &userID},
		SourceTypes: []SourceType{SourceMCP, SourceManual, SourceManual},
		Due:         DueFilter{AtFrom: &atFrom, AtTo: &atTo},
		TagsAll:     []string{"#Work", "work", " home "},
		Query:       "Dashboard 桌面",
		Sort:        Sort{Field: SortDueAt, Direction: SortAsc},
		Limit:       0,
	})
	if err != nil {
		t.Fatalf("normalizeListInput() error = %v", err)
	}
	if query.Limit != DefaultListLimit {
		t.Fatalf("Limit = %d, want %d", query.Limit, DefaultListLimit)
	}
	if len(query.Statuses) != 2 || query.Statuses[0] != StatusDone || query.Statuses[1] != StatusOpen {
		t.Fatalf("Statuses = %#v", query.Statuses)
	}
	if len(query.TagsAll) != 2 || query.TagsAll[0] != "home" || query.TagsAll[1] != "work" {
		t.Fatalf("TagsAll = %#v", query.TagsAll)
	}
	if len(query.SourceTypes) != 2 || query.SourceTypes[0] != SourceManual || query.SourceTypes[1] != SourceMCP {
		t.Fatalf("SourceTypes = %#v", query.SourceTypes)
	}

	invalid := []ListInput{
		{Limit: -1},
		{Limit: MaxListLimit + 1},
		{Statuses: []Status{Status("review")}},
		{Owner: &OwnerFilter{}},
		{Owner: &OwnerFilter{Unassigned: true, UserID: &userID}},
		{Due: DueFilter{DayFrom: ptrInt64(2), DayTo: ptrInt64(1)}},
		{Due: DueFilter{AtFrom: &atTo, AtTo: &atFrom}},
		{Sort: Sort{Field: SortField("title"), Direction: SortAsc}},
	}
	for _, input := range invalid {
		if _, err := normalizeListInput(workspaceID, input); err == nil || !errors.Is(err, platform.ErrValidation) {
			t.Fatalf("normalizeListInput(%+v) error = %v, want validation error", input, err)
		}
	}
}

func ptrInt64(value int64) *int64 { return &value }

func TestCursorIsBoundToFilterSortAndWorkspace(t *testing.T) {
	workspaceID, _ := testIDs(t)
	otherWorkspaceID, _ := testIDs(t)
	item := validTodo(t)
	item.UpdatedAt = time.Date(2026, 12, 22, 3, 4, 5, 678000000, time.UTC)

	query, err := normalizeListInput(workspaceID, ListInput{
		Statuses: []Status{StatusOpen},
		TagsAll:  []string{"Work"},
		Query:    "desk",
		Sort:     Sort{Field: SortUpdatedAt, Direction: SortDesc},
		Limit:    10,
	})
	if err != nil {
		t.Fatalf("normalizeListInput() error = %v", err)
	}
	cursor, err := encodeCursor(query, item)
	if err != nil {
		t.Fatalf("encodeCursor() error = %v", err)
	}
	position, err := decodeCursor(cursor, query)
	if err != nil {
		t.Fatalf("decodeCursor() error = %v", err)
	}
	if position.ID != item.ID || position.Value == nil || *position.Value != platform.UnixMillis(item.UpdatedAt) {
		t.Fatalf("position = %+v", position)
	}

	otherFilter, _ := normalizeListInput(workspaceID, ListInput{
		Statuses: []Status{StatusDoing},
		TagsAll:  []string{"Work"},
		Query:    "desk",
	})
	if _, err := decodeCursor(cursor, otherFilter); !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("mismatched filter error = %v, want invalid cursor", err)
	}
	otherSort, _ := normalizeListInput(workspaceID, ListInput{
		Statuses: []Status{StatusOpen},
		TagsAll:  []string{"Work"},
		Query:    "desk",
		Sort:     Sort{Field: SortCreatedAt, Direction: SortAsc},
	})
	if _, err := decodeCursor(cursor, otherSort); !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("mismatched sort error = %v, want invalid cursor", err)
	}
	otherWorkspace, _ := normalizeListInput(otherWorkspaceID, ListInput{
		Statuses: []Status{StatusOpen},
		TagsAll:  []string{"Work"},
		Query:    "desk",
	})
	if _, err := decodeCursor(cursor, otherWorkspace); !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("mismatched workspace error = %v, want invalid cursor", err)
	}

	decoded, _ := base64.RawURLEncoding.DecodeString(cursor)
	decoded[0] ^= 0xff
	tampered := base64.RawURLEncoding.EncodeToString(decoded)
	if _, err := decodeCursor(tampered, query); !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("tampered cursor error = %v, want invalid cursor", err)
	}
}

func TestDueSortCursorSupportsNullValue(t *testing.T) {
	workspaceID, _ := testIDs(t)
	item := validTodo(t)
	item.Due = Due{Kind: DueDate, Day: ptrInt64(20000)}

	query, err := normalizeListInput(workspaceID, ListInput{
		Sort:  Sort{Field: SortDueAt, Direction: SortAsc},
		Limit: 5,
	})
	if err != nil {
		t.Fatalf("normalizeListInput() error = %v", err)
	}
	cursor, err := encodeCursor(query, item)
	if err != nil {
		t.Fatalf("encodeCursor() error = %v", err)
	}
	position, err := decodeCursor(cursor, query)
	if err != nil {
		t.Fatalf("decodeCursor() error = %v", err)
	}
	if position.Value != nil {
		t.Fatalf("due sort cursor value = %v, want nil for date-only Todo", *position.Value)
	}
}
