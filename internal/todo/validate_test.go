package todo

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/platform"
)

func testID(t *testing.T) platform.ID {
	t.Helper()
	id, err := platform.NewULIDGenerator().NewID()
	if err != nil {
		t.Fatalf("generate ID: %v", err)
	}
	return id
}

func validTodo(t *testing.T) Todo {
	t.Helper()
	todoID := testID(t)
	now := time.Date(2026, 12, 22, 1, 2, 3, 456000000, time.UTC)
	return Todo{
		ID:        todoID,
		Title:     "Ship M1 core",
		Status:    StatusOpen,
		Due:       Due{Kind: DueNone},
		Source:    Source{Type: SourceManual},
		CreatedBy: identity.Actor{Type: identity.ActorUser, ID: "user-1"},
		Revision:  platform.InitialRevision,
		CreatedAt: now,
		UpdatedAt: now,
		Tags:      []Tag{},
	}
}

func TestValidateTodo(t *testing.T) {
	item := validTodo(t)
	if err := ValidateTodo(item); err != nil {
		t.Fatalf("ValidateTodo() error = %v", err)
	}

	dateDay := int64(20000)
	dateAt := time.Date(2026, 12, 23, 1, 2, 3, 456000000, time.UTC)
	item.Due = Due{Kind: DueDate, Day: &dateDay}
	if err := ValidateTodo(item); err != nil {
		t.Fatalf("ValidateTodo() date error = %v", err)
	}
	item.Due = Due{Kind: DueDatetime, At: &dateAt}
	if err := ValidateTodo(item); err != nil {
		t.Fatalf("ValidateTodo() datetime error = %v", err)
	}
}

func TestValidateTodoRejectsInvalidState(t *testing.T) {
	dueDay := int64(1)
	dueAt := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	closedAt := time.Date(2026, 12, 22, 2, 0, 0, 0, time.UTC)

	tests := []struct {
		name   string
		mutate func(*Todo)
	}{
		{name: "empty title", mutate: func(v *Todo) { v.Title = "  " }},
		{name: "untrimmed title", mutate: func(v *Todo) { v.Title = " ship " }},
		{name: "long title", mutate: func(v *Todo) { v.Title = strings.Repeat("x", 256) }},
		{name: "future status review", mutate: func(v *Todo) { v.Status = Status("review") }},
		{name: "unknown status", mutate: func(v *Todo) { v.Status = Status("archived") }},
		{name: "invalid priority", mutate: func(v *Todo) { p := Priority("P9"); v.Priority = &p }},
		{name: "missing due kind", mutate: func(v *Todo) { v.Due = Due{} }},
		{name: "none due with day", mutate: func(v *Todo) { v.Due = Due{Kind: DueNone, Day: &dueDay} }},
		{name: "date due with at", mutate: func(v *Todo) { v.Due = Due{Kind: DueDate, Day: &dueDay, At: &dueAt} }},
		{name: "datetime due with day", mutate: func(v *Todo) { v.Due = Due{Kind: DueDatetime, Day: &dueDay, At: &dueAt} }},
		{name: "invalid source", mutate: func(v *Todo) { v.Source.Type = SourceType("webhook") }},
		{name: "empty actor", mutate: func(v *Todo) { v.CreatedBy.ID = "" }},
		{name: "invalid revision", mutate: func(v *Todo) { v.Revision = 0 }},
		{name: "submillisecond time", mutate: func(v *Todo) { v.CreatedAt = v.CreatedAt.Add(time.Nanosecond) }},
		{name: "done without closed", mutate: func(v *Todo) { v.Status = StatusDone }},
		{name: "open with closed", mutate: func(v *Todo) { v.ClosedAt = &closedAt }},
		{name: "long next action", mutate: func(v *Todo) { v.NextAction = ptr(strings.Repeat("x", 501)) }},
		{name: "title with newline", mutate: func(v *Todo) { v.Title = "line one\nline two" }},
		{name: "title with control character", mutate: func(v *Todo) { v.Title = "bell\x07" }},
		{name: "note with control character", mutate: func(v *Todo) { v.Note = ptr("note\x07") }},
		{name: "negative due day", mutate: func(v *Todo) { day := int64(-1); v.Due = Due{Kind: DueDate, Day: &day} }},
		{name: "due day beyond calendar", mutate: func(v *Todo) { day := maxTodoDueDay + 1; v.Due = Due{Kind: DueDate, Day: &day} }},
		{name: "negative due timestamp", mutate: func(v *Todo) { at := time.UnixMilli(-1).UTC(); v.Due = Due{Kind: DueDatetime, At: &at} }},
		{name: "due timestamp beyond calendar", mutate: func(v *Todo) {
			at := time.UnixMilli(maxTodoTimestampMs + 1).UTC()
			v.Due = Due{Kind: DueDatetime, At: &at}
		}},
		{name: "reminder beyond calendar", mutate: func(v *Todo) { at := time.UnixMilli(maxTodoTimestampMs + 1).UTC(); v.RemindAt = &at }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			item := validTodo(t)
			tt.mutate(&item)
			if err := ValidateTodo(item); err == nil || !errors.Is(err, platform.ErrValidation) {
				t.Fatalf("ValidateTodo() error = %v, want validation error", err)
			}
		})
	}
}

func TestValidateTodoTimeBounds(t *testing.T) {
	newItem := func() Todo {
		item := validTodo(t)
		item.CreatedAt = time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
		item.UpdatedAt = item.CreatedAt.Add(time.Hour)
		return item
	}

	tests := []struct {
		name    string
		mutate  func(*Todo)
		wantErr bool
	}{
		{
			name: "zero closed timestamp",
			mutate: func(v *Todo) {
				v.Status = StatusDone
				zero := time.Time{}
				v.ClosedAt = &zero
			},
			wantErr: true,
		},
		{
			name: "closed before created",
			mutate: func(v *Todo) {
				v.Status = StatusDone
				value := v.CreatedAt.Add(-time.Millisecond)
				v.ClosedAt = &value
			},
			wantErr: true,
		},
		{
			name: "closed after updated",
			mutate: func(v *Todo) {
				v.Status = StatusDone
				value := v.UpdatedAt.Add(time.Millisecond)
				v.ClosedAt = &value
			},
			wantErr: true,
		},
		{
			name: "zero deleted timestamp",
			mutate: func(v *Todo) {
				zero := time.Time{}
				v.DeletedAt = &zero
			},
			wantErr: true,
		},
		{
			name: "deleted before created",
			mutate: func(v *Todo) {
				value := v.CreatedAt.Add(-time.Millisecond)
				v.DeletedAt = &value
			},
			wantErr: true,
		},
		{
			name: "valid closed timestamp",
			mutate: func(v *Todo) {
				v.Status = StatusDone
				value := v.CreatedAt.Add(30 * time.Minute)
				v.ClosedAt = &value
			},
		},
		{
			name: "valid deleted timestamp",
			mutate: func(v *Todo) {
				value := v.CreatedAt.Add(30 * time.Minute)
				v.DeletedAt = &value
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			item := newItem()
			tt.mutate(&item)
			err := ValidateTodo(item)
			if tt.wantErr {
				if err == nil || !errors.Is(err, platform.ErrValidation) {
					t.Fatalf("ValidateTodo() error = %v, want validation error", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("ValidateTodo() error = %v", err)
			}
		})
	}
}

func TestValidateTodoAllowsNormalizedDuePrecision(t *testing.T) {
	item := validTodo(t)
	at := time.Date(2026, 12, 23, 1, 2, 3, 123456789, time.UTC)
	item.Due = Due{Kind: DueDatetime, At: &at}

	if err := ValidateTodo(item); err != nil {
		t.Fatalf("ValidateTodo() error = %v, want valid timestamp accepted before normalization", err)
	}
	normalized, err := NormalizeDue(item.Due)
	if err != nil {
		t.Fatalf("NormalizeDue() error = %v", err)
	}
	if normalized.At == nil || !isMillisecond(*normalized.At) {
		t.Fatalf("NormalizeDue() = %+v, want millisecond-precision due timestamp", normalized)
	}
}

func ptr(value string) *string { return &value }

func TestNormalizeDueNative(t *testing.T) {
	at := time.Date(2026, 12, 22, 0, 0, 0, 123456789, time.FixedZone("CST", 8*3600))
	due, err := NormalizeDue(Due{Kind: DueDatetime, At: &at})
	if err != nil {
		t.Fatalf("NormalizeDue() error = %v", err)
	}
	if due.At == nil || due.At.Nanosecond()%int(time.Millisecond) != 0 {
		t.Fatalf("normalized due = %+v", due)
	}

	if _, err := NormalizeDue(Due{Kind: DueDate}); !errors.Is(err, platform.ErrValidation) {
		t.Fatalf("NormalizeDue() error = %v, want validation error", err)
	}
}

func TestValidateTodoAcceptsCalendarBounds(t *testing.T) {
	item := validTodo(t)
	maxDay := maxTodoDueDay
	item.Due = Due{Kind: DueDate, Day: &maxDay}
	if err := ValidateTodo(item); err != nil {
		t.Fatalf("ValidateTodo() max due day error = %v", err)
	}

	maxAt := time.UnixMilli(maxTodoTimestampMs).UTC()
	item.Due = Due{Kind: DueDatetime, At: &maxAt}
	if err := ValidateTodo(item); err != nil {
		t.Fatalf("ValidateTodo() max due timestamp error = %v", err)
	}

	item.RemindAt = &maxAt
	if err := ValidateTodo(item); err != nil {
		t.Fatalf("ValidateTodo() max reminder error = %v", err)
	}
}

func TestNormalizeOptionalTextNormalizesLineBreaks(t *testing.T) {
	value := "first\r\nsecond\rthird"
	normalized, err := normalizeOptionalText("note", &value, 0)
	if err != nil {
		t.Fatalf("normalizeOptionalText() error = %v", err)
	}
	if normalized == nil || *normalized != "first\nsecond\nthird" {
		t.Fatalf("normalizeOptionalText() = %v, want normalized line breaks", normalized)
	}
}
