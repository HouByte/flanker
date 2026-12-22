package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/todo"
)

func TestTodoQueryFiltersAndTagCombinations(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	owner := env.principal.User.ID
	base := env.clock.Now()
	day1 := int64(20000)
	day2 := int64(20002)
	dueEarly := base.Add(24 * time.Hour)
	dueLate := base.Add(48 * time.Hour)
	externalSource := "external-1"
	fileSource := "file-1"

	create := func(input todo.CreateInput) todo.Todo {
		t.Helper()
		env.clock.Advance(time.Second)
		item, err := env.todoService.Create(ctx, env.principal, input)
		if err != nil {
			t.Fatalf("Create(%q) error = %v", input.Title, err)
		}
		return item
	}
	t1 := create(todo.CreateInput{Title: "Alpha", Status: todo.StatusOpen, OwnerUserID: &owner, Source: todo.Source{Type: todo.SourceManual}, Due: todo.Due{Kind: todo.DueDate, Day: &day1}, TagNames: []string{"A", "B"}})
	t2 := create(todo.CreateInput{Title: "Beta", Status: todo.StatusDoing, Source: todo.Source{Type: todo.SourceMCP, ID: &externalSource}, Due: todo.Due{Kind: todo.DueDatetime, At: &dueEarly}, TagNames: []string{"A"}})
	t3 := create(todo.CreateInput{Title: "Gamma", Status: todo.StatusWaiting, OwnerUserID: &owner, Source: todo.Source{Type: todo.SourceImport, ID: &fileSource}, TagNames: []string{"B"}})
	t4 := create(todo.CreateInput{Title: "Delta", Status: todo.StatusBlocked, Source: todo.Source{Type: todo.SourceManual}, Due: todo.Due{Kind: todo.DueDate, Day: &day2}, TagNames: []string{"C"}})
	t5 := create(todo.CreateInput{Title: "Epsilon", Status: todo.StatusOpen, OwnerUserID: &owner, Source: todo.Source{Type: todo.SourceMCP, ID: &externalSource}, Due: todo.Due{Kind: todo.DueDatetime, At: &dueLate}})

	assertTitles(t, env.page(todo.ListInput{Statuses: []todo.Status{todo.StatusOpen, todo.StatusDoing}, Limit: 50}), "Alpha", "Beta", "Epsilon")
	assertTitles(t, env.page(todo.ListInput{Owner: &todo.OwnerFilter{UserID: &owner}, Limit: 50}), "Alpha", "Gamma", "Epsilon")
	assertTitles(t, env.page(todo.ListInput{Owner: &todo.OwnerFilter{Unassigned: true}, Limit: 50}), "Beta", "Delta")
	assertTitles(t, env.page(todo.ListInput{SourceTypes: []todo.SourceType{todo.SourceMCP}, Limit: 50}), "Beta", "Epsilon")
	assertTitles(t, env.page(todo.ListInput{SourceID: &externalSource, Limit: 50}), "Beta", "Epsilon")
	assertTitles(t, env.page(todo.ListInput{SourceTypes: []todo.SourceType{todo.SourceManual}, SourceID: &externalSource, Limit: 50}))

	dateKind := todo.DueDate
	datetimeKind := todo.DueDatetime
	noneKind := todo.DueNone
	assertTitles(t, env.page(todo.ListInput{Due: todo.DueFilter{Kind: &dateKind}, Limit: 50}), "Alpha", "Delta")
	assertTitles(t, env.page(todo.ListInput{Due: todo.DueFilter{Kind: &datetimeKind}, Limit: 50}), "Beta", "Epsilon")
	assertTitles(t, env.page(todo.ListInput{Due: todo.DueFilter{Kind: &noneKind}, Limit: 50}), "Gamma")
	dayFrom := int64(20001)
	assertTitles(t, env.page(todo.ListInput{Due: todo.DueFilter{DayFrom: &dayFrom, DayTo: &day2}, Limit: 50}), "Delta")
	atFrom := base.Add(12 * time.Hour)
	atTo := base.Add(36 * time.Hour)
	assertTitles(t, env.page(todo.ListInput{Due: todo.DueFilter{AtFrom: &atFrom, AtTo: &atTo}, Limit: 50}), "Beta")

	assertTitles(t, env.page(todo.ListInput{TagsAll: []string{"A", "B"}, Limit: 50}), "Alpha")
	assertTitles(t, env.page(todo.ListInput{TagsAny: []string{"B", "C"}, Limit: 50}), "Alpha", "Gamma", "Delta")
	assertTitles(t, env.page(todo.ListInput{TagsNone: []string{"A"}, Limit: 50}), "Gamma", "Delta", "Epsilon")
	assertTitles(t, env.page(todo.ListInput{TagsAll: []string{"#a"}, TagsNone: []string{"c"}, Limit: 50}), "Alpha", "Beta")
	assertTitles(t, env.page(todo.ListInput{TagsAll: []string{"A", "B"}, TagsAny: []string{"B", "C"}, TagsNone: []string{"C"}, Limit: 50}), "Alpha")
	assertTitles(t, env.page(todo.ListInput{Statuses: []todo.Status{todo.StatusOpen}, Owner: &todo.OwnerFilter{UserID: &owner}, TagsNone: []string{"C"}, Limit: 50}), "Alpha", "Epsilon")

	all := env.page(todo.ListInput{Limit: 50})
	if len(all.Items) != 5 {
		t.Fatalf("default list returned %d items, want 5", len(all.Items))
	}
	byTitle := make(map[string]todo.Todo)
	for _, item := range all.Items {
		byTitle[item.Title] = item
	}
	if byTitle[t1.Title].ID != t1.ID || byTitle[t2.Title].ID != t2.ID || byTitle[t3.Title].ID != t3.ID || byTitle[t4.Title].ID != t4.ID || byTitle[t5.Title].ID != t5.ID {
		t.Fatalf("list returned unexpected IDs: %+v", all.Items)
	}

	other := env.newOtherPrincipal("query-other")
	otherPage, err := env.todoService.List(ctx, other, todo.ListInput{TagsAny: []string{"A", "B"}, Limit: 50})
	if err != nil {
		t.Fatalf("other workspace List() error = %v", err)
	}
	if len(otherPage.Items) != 0 {
		t.Fatalf("other workspace leaked Todos: %+v", otherPage.Items)
	}
}

func TestPaginationStabilityAndCursorBinding(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	for i := 1; i <= 7; i++ {
		title := "Item " + string(rune('0'+i))
		if _, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{Title: title}); err != nil {
			t.Fatalf("Create(%s) error = %v", title, err)
		}
	}
	all := env.page(todo.ListInput{Limit: 50})
	if len(all.Items) != 7 {
		t.Fatalf("full list count = %d, want 7", len(all.Items))
	}
	for i := 0; i < len(all.Items)-1; i++ {
		if all.Items[i].ID <= all.Items[i+1].ID {
			t.Fatalf("default sort is not deterministic desc id order: %s then %s", all.Items[i].ID, all.Items[i+1].ID)
		}
	}

	var collected []todo.Todo
	cursor := ""
	pages := 0
	for {
		page := env.page(todo.ListInput{Limit: 3, Cursor: cursor})
		pages++
		collected = append(collected, page.Items...)
		if !page.HasMore {
			if page.NextCursor != "" {
				t.Fatalf("final page NextCursor = %q, want empty", page.NextCursor)
			}
			break
		}
		if page.NextCursor == "" {
			t.Fatal("non-final page has empty NextCursor")
		}
		cursor = page.NextCursor
	}
	if pages != 3 || len(collected) != 7 {
		t.Fatalf("pagination pages=%d items=%d, want 3/7", pages, len(collected))
	}
	for i := range all.Items {
		if collected[i].ID != all.Items[i].ID {
			t.Fatalf("page item %d = %s, want %s", i, collected[i].ID, all.Items[i].ID)
		}
	}

	first := env.page(todo.ListInput{Statuses: []todo.Status{todo.StatusOpen}, Limit: 2})
	if !first.HasMore || first.NextCursor == "" {
		t.Fatalf("first filtered page = %+v, want more", first)
	}
	if _, err := env.todoService.List(ctx, env.principal, todo.ListInput{Statuses: []todo.Status{todo.StatusDone}, Limit: 2, Cursor: first.NextCursor}); !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("cursor with changed filter error = %v, want ErrInvalidCursor", err)
	}
	if _, err := env.todoService.List(ctx, env.principal, todo.ListInput{Statuses: []todo.Status{todo.StatusOpen}, Sort: todo.Sort{Field: todo.SortCreatedAt, Direction: todo.SortAsc}, Limit: 2, Cursor: first.NextCursor}); !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("cursor with changed sort error = %v, want ErrInvalidCursor", err)
	}
	if _, err := env.todoService.List(ctx, env.principal, todo.ListInput{Statuses: []todo.Status{todo.StatusOpen}, Limit: 2, Cursor: "not-a-cursor"}); !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("tampered cursor error = %v, want ErrInvalidCursor", err)
	}

	if _, err := env.todoService.List(ctx, env.principal, todo.ListInput{Sort: todo.Sort{Field: todo.SortField("title"), Direction: todo.SortAsc}}); !errors.Is(err, platform.ErrInvalidSort) {
		t.Fatalf("unknown sort error = %v, want ErrInvalidSort", err)
	}
	if _, err := env.todoService.List(ctx, env.principal, todo.ListInput{Limit: todo.MaxListLimit + 1}); !errors.Is(err, platform.ErrValidation) {
		t.Fatalf("large limit error = %v, want validation error", err)
	}
}

func TestDueSortNullsLastAndCursor(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	base := env.clock.Now()
	early := base.Add(5 * time.Hour)
	late := base.Add(10 * time.Hour)
	dateDay := int64(20000)

	create := func(input todo.CreateInput) todo.Todo {
		t.Helper()
		env.clock.Advance(time.Second)
		item, err := env.todoService.Create(ctx, env.principal, input)
		if err != nil {
			t.Fatalf("Create(%q) error = %v", input.Title, err)
		}
		return item
	}
	lateTodo := create(todo.CreateInput{Title: "Late", Due: todo.Due{Kind: todo.DueDatetime, At: &late}})
	noneTodo := create(todo.CreateInput{Title: "None"})
	earlyTodo := create(todo.CreateInput{Title: "Early", Due: todo.Due{Kind: todo.DueDatetime, At: &early}})
	dateTodo := create(todo.CreateInput{Title: "Date", Due: todo.Due{Kind: todo.DueDate, Day: &dateDay}})

	asc := todo.Sort{Field: todo.SortDueAt, Direction: todo.SortAsc}
	var got []string
	cursor := ""
	for {
		page := env.page(todo.ListInput{Sort: asc, Limit: 2, Cursor: cursor})
		for _, item := range page.Items {
			got = append(got, item.Title)
		}
		if !page.HasMore {
			break
		}
		cursor = page.NextCursor
	}
	if len(got) != 4 || got[0] != earlyTodo.Title || got[1] != lateTodo.Title || got[2] != noneTodo.Title || got[3] != dateTodo.Title {
		t.Fatalf("due asc order = %#v", got)
	}

	desc := todo.Sort{Field: todo.SortDueAt, Direction: todo.SortDesc}
	got = got[:0]
	cursor = ""
	for {
		page := env.page(todo.ListInput{Sort: desc, Limit: 2, Cursor: cursor})
		for _, item := range page.Items {
			got = append(got, item.Title)
		}
		if !page.HasMore {
			break
		}
		cursor = page.NextCursor
	}
	if len(got) != 4 || got[0] != lateTodo.Title || got[1] != earlyTodo.Title || got[2] != dateTodo.Title || got[3] != noneTodo.Title {
		t.Fatalf("due desc order = %#v", got)
	}
}

func TestFTSSubstringSearchUpdateDeleteAndRebuild(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	englishNote := "Release planning notes"
	englishNext := "Ship desktop app"
	englishAcceptance := "Must support offline mode"
	zhNote := "这是一个中文备注"
	zhNext := "整理发布清单"
	zhAcceptance := "支持离线使用"

	english, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{
		Title:              "Build Dashboard",
		Note:               &englishNote,
		NextAction:         &englishNext,
		AcceptanceCriteria: &englishAcceptance,
		TagNames:           []string{"Frontend"},
	})
	if err != nil {
		t.Fatalf("Create(english) error = %v", err)
	}
	chinese, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{
		Title:              "桌面管理任务",
		Note:               &zhNote,
		NextAction:         &zhNext,
		AcceptanceCriteria: &zhAcceptance,
		TagNames:           []string{"工作项目"},
	})
	if err != nil {
		t.Fatalf("Create(chinese) error = %v", err)
	}
	if _, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{
		Title:    "Café Project",
		TagNames: []string{"Über"},
	}); err != nil {
		t.Fatalf("Create(cafe) error = %v", err)
	}

	assertTitles(t, env.page(todo.ListInput{Query: "board"}), "Build Dashboard")
	assertTitles(t, env.page(todo.ListInput{Query: "plan"}), "Build Dashboard")
	assertTitles(t, env.page(todo.ListInput{Query: "desk"}), "Build Dashboard")
	assertTitles(t, env.page(todo.ListInput{Query: "offline"}), "Build Dashboard")
	assertTitles(t, env.page(todo.ListInput{Query: "front"}), "Build Dashboard")
	assertTitles(t, env.page(todo.ListInput{Query: "dashboard offline"}), "Build Dashboard")
	assertTitles(t, env.page(todo.ListInput{Query: "dashboard missing"}))

	assertTitles(t, env.page(todo.ListInput{Query: "任务"}), "桌面管理任务")
	assertTitles(t, env.page(todo.ListInput{Query: "管理任务"}), "桌面管理任务")
	assertTitles(t, env.page(todo.ListInput{Query: "中文"}), "桌面管理任务")
	assertTitles(t, env.page(todo.ListInput{Query: "离线"}), "桌面管理任务")
	assertTitles(t, env.page(todo.ListInput{Query: "发布"}), "桌面管理任务")
	assertTitles(t, env.page(todo.ListInput{Query: "工作"}), "桌面管理任务")
	assertTitles(t, env.page(todo.ListInput{Query: "DASHBOARD"}), "Build Dashboard")
	assertTitles(t, env.page(todo.ListInput{Query: "Über"}), "Café Project")
	assertTitles(t, env.page(todo.ListInput{Query: "ÜBER"}), "Café Project")

	env.clock.Advance(5 * time.Second)
	backend, err := env.tagService.Ensure(ctx, env.principal, []string{"Backend"})
	if err != nil || len(backend) != 1 {
		t.Fatalf("Ensure(Backend) = %+v, err = %v", backend, err)
	}
	if _, err := env.todoService.Update(ctx, env.principal, english.ID, 1, todo.UpdateInput{
		Title: todo.Some("Platform Guide"),
		Note:  todo.Some(stringPtr("Release checklist")),
		Tags:  todo.Some([]platform.ID{backend[0].ID}),
	}); err != nil {
		t.Fatalf("Update(english) error = %v", err)
	}
	assertTitles(t, env.page(todo.ListInput{Query: "dashboard"}))
	assertTitles(t, env.page(todo.ListInput{Query: "planning"}))
	assertTitles(t, env.page(todo.ListInput{Query: "frontend"}))
	assertTitles(t, env.page(todo.ListInput{Query: "platform"}), "Platform Guide")
	assertTitles(t, env.page(todo.ListInput{Query: "checklist"}), "Platform Guide")
	assertTitles(t, env.page(todo.ListInput{Query: "backend"}), "Platform Guide")

	if err := env.todoService.Delete(ctx, env.principal, chinese.ID, 1); err != nil {
		t.Fatalf("Delete(chinese) error = %v", err)
	}
	assertTitles(t, env.page(todo.ListInput{Query: "任务"}))
	assertTitles(t, env.page(todo.ListInput{Query: "工作"}))

	if err := env.db.WriteTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM todo_fts`)
		return err
	}); err != nil {
		t.Fatalf("clear FTS: %v", err)
	}
	assertTitles(t, env.page(todo.ListInput{Query: "platform"}))
	if err := env.todoService.RebuildSearch(ctx, env.principal); err != nil {
		t.Fatalf("RebuildSearch() error = %v", err)
	}
	assertTitles(t, env.page(todo.ListInput{Query: "platform"}), "Platform Guide")
	assertTitles(t, env.page(todo.ListInput{Query: "checklist"}), "Platform Guide")
	assertTitles(t, env.page(todo.ListInput{Query: "backend"}), "Platform Guide")
	assertTitles(t, env.page(todo.ListInput{Query: "任务"}))

	if err := env.db.WriteTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM todo_fts`)
		return err
	}); err != nil {
		t.Fatalf("clear FTS for full rebuild: %v", err)
	}
	if err := env.todos.RebuildSearch(ctx, nil); err != nil {
		t.Fatalf("full RebuildSearch() error = %v", err)
	}
	assertTitles(t, env.page(todo.ListInput{Query: "platform"}), "Platform Guide")
	assertTitles(t, env.page(todo.ListInput{Query: "über"}), "Café Project")
}

func TestSearchSpecialCharactersAreLiteral(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	title := `C++ "Release" 100%`
	if _, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{Title: title}); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	assertTitles(t, env.page(todo.ListInput{Query: "C++"}), title)
	assertTitles(t, env.page(todo.ListInput{Query: "100%"}), title)
	assertTitles(t, env.page(todo.ListInput{Query: "0%"}), title)
	assertTitles(t, env.page(todo.ListInput{Query: `"release"`}), title)
	assertTitles(t, env.page(todo.ListInput{Query: "release"}), title)
	assertTitles(t, env.page(todo.ListInput{Query: "missing"}))
}

func assertTitles(t *testing.T, page todo.Page, want ...string) {
	t.Helper()
	got := titleSet(page.Items)
	if len(got) != len(want) {
		t.Fatalf("titles = %v, want %v", got, want)
	}
	for _, title := range want {
		if !got[title] {
			t.Fatalf("titles = %v, missing %q", got, title)
		}
	}
}

func TestTodoListLoadsTagsInSameReadSnapshot(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	created, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{
		Title:    "Snapshot list target",
		TagNames: []string{"Before"},
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	before := env.tagsByKey()["before"]
	after, err := env.tagService.Ensure(ctx, env.principal, []string{"After"})
	if err != nil || len(after) != 1 {
		t.Fatalf("Ensure(After) = %+v, err = %v", after, err)
	}

	listReady := make(chan struct{})
	writerDone := make(chan struct{})
	type listOutcome struct {
		page todo.Page
		err  error
	}
	outcomeCh := make(chan listOutcome, 1)
	env.todos.beforeAttachTags = func() {
		close(listReady)
		<-writerDone
	}
	defer func() { env.todos.beforeAttachTags = nil }()

	go func() {
		page, err := env.todoService.List(ctx, env.principal, todo.ListInput{Limit: 10})
		outcomeCh <- listOutcome{page: page, err: err}
	}()

	select {
	case <-listReady:
	case outcome := <-outcomeCh:
		t.Fatalf("List returned before reaching tags snapshot: page=%+v err=%v", outcome.page, outcome.err)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for List snapshot")
	}

	_, writeErr := env.todoService.Update(ctx, env.principal, created.ID, 1, todo.UpdateInput{
		Title: todo.Some("Snapshot list updated"),
		Tags:  todo.Some([]platform.ID{after[0].ID}),
	})
	close(writerDone)
	outcome := <-outcomeCh
	if writeErr != nil {
		t.Fatalf("concurrent Update() error = %v", writeErr)
	}
	if outcome.err != nil {
		t.Fatalf("List() error = %v", outcome.err)
	}
	if len(outcome.page.Items) != 1 {
		t.Fatalf("List() items = %+v, want 1", outcome.page.Items)
	}
	listed := outcome.page.Items[0]
	if listed.Title != "Snapshot list target" || len(listed.Tags) != 1 || listed.Tags[0].ID != before.ID {
		t.Fatalf("List() mixed primary row and tags across writer: %+v", listed)
	}

	current, err := env.todoService.Get(ctx, env.principal, created.ID)
	if err != nil {
		t.Fatalf("Get() after list snapshot error = %v", err)
	}
	if current.Title != "Snapshot list updated" || len(current.Tags) != 1 || current.Tags[0].ID != after[0].ID {
		t.Fatalf("normal Get() after list snapshot = %+v", current)
	}
}
