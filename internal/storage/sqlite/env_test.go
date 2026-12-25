package sqlite

import (
	"context"
	"crypto/rand"
	"database/sql"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/reminder"
	"github.com/HouByte/flanker/internal/todo"
)

type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func newTestClock() *testClock {
	return &testClock{now: time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)}
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) Set(value time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = value.UTC()
}

func (c *testClock) Advance(delta time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(delta)
}

type testEnv struct {
	t                  *testing.T
	path               string
	db                 *DB
	clock              *testClock
	ids                platform.Generator
	bootstrapper       *identity.Bootstrapper
	identity           *IdentityStore
	todos              *TodoStore
	tags               *TagStore
	outbox             *OutboxStore
	reminders          *ReminderStore
	todoService        *todo.Service
	tagService         *todo.TagService
	statusLabelService *todo.StatusLabelService
	scanner            *reminder.Scanner
	principal          identity.Principal
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	return openTestEnv(t, filepath.Join(t.TempDir(), "flanker-test.db"))
}

func openTestEnv(t *testing.T, path string) *testEnv {
	t.Helper()
	db, err := Open(context.Background(), path)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	if err := Migrate(context.Background(), db); err != nil {
		_ = db.Close()
		t.Fatalf("Migrate() error = %v", err)
	}

	clock := newTestClock()
	ids := platform.NewULIDGeneratorWith(clock.Now, rand.Reader)
	env := &testEnv{
		t:            t,
		path:         path,
		db:           db,
		clock:        clock,
		ids:          ids,
		identity:     NewIdentityStore(db),
		todos:        NewTodoStore(db, ids),
		tags:         NewTagStore(db),
		outbox:       NewOutboxStore(db),
		reminders:    NewReminderStore(db, ids),
		bootstrapper: identity.NewBootstrapper(NewIdentityStore(db), ids, clock),
	}
	env.todoService = todo.NewService(env.todos, ids, clock)
	env.tagService = todo.NewTagService(env.tags, ids, clock)
	env.statusLabelService = todo.NewStatusLabelService(env.todos, ids, clock)
	env.scanner = reminder.NewScanner(env.reminders, clock, 100)

	principal, err := env.bootstrapper.Run(context.Background())
	if err != nil {
		_ = db.Close()
		t.Fatalf("bootstrap Run() error = %v", err)
	}
	env.principal = principal
	t.Cleanup(func() {
		_ = env.db.Close()
	})
	return env
}

func (e *testEnv) reopen() *testEnv {
	e.t.Helper()
	if err := e.db.Close(); err != nil {
		e.t.Fatalf("close DB before reopen: %v", err)
	}
	return openTestEnv(e.t, e.path)
}

func (e *testEnv) newOtherPrincipal(slug string) identity.Principal {
	e.t.Helper()
	workspaceID := e.mustID()
	userID := e.mustID()
	now := platform.NormalizeTime(e.clock.Now())
	nowMs := platform.UnixMillis(now)

	err := e.db.WriteTx(context.Background(), func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(
			context.Background(),
			`INSERT INTO workspaces
			 (id, name, slug, status, default_timezone, settings, revision, created_at_ms, updated_at_ms)
			 VALUES (?, ?, ?, ?, ?, NULL, 1, ?, ?)`,
			workspaceID.String(), "Workspace "+slug, slug, "active", "UTC", nowMs, nowMs,
		); err != nil {
			return err
		}
		if _, err := tx.ExecContext(
			context.Background(),
			`INSERT INTO users
			 (id, display_name, primary_email, email_key, timezone, locale, status, revision,
			  created_at_ms, updated_at_ms, deleted_at_ms)
			 VALUES (?, ?, NULL, NULL, NULL, ?, ?, 1, ?, ?, NULL)`,
			userID.String(), "User "+slug, "zh-CN", "active", nowMs, nowMs,
		); err != nil {
			return err
		}
		_, err := tx.ExecContext(
			context.Background(),
			`INSERT INTO workspace_members
			 (workspace_id, user_id, role, status, joined_at_ms, updated_at_ms)
			 VALUES (?, ?, ?, ?, ?, ?)`,
			workspaceID.String(), userID.String(), "owner", "active", nowMs, nowMs,
		)
		return err
	})
	if err != nil {
		e.t.Fatalf("insert second workspace: %v", err)
	}

	return identity.Principal{
		Workspace: identity.Workspace{
			ID:              workspaceID,
			Name:            "Workspace " + slug,
			Slug:            slug,
			Status:          identity.WorkspaceActive,
			DefaultTimezone: "UTC",
			Revision:        platform.InitialRevision,
			CreatedAt:       now,
			UpdatedAt:       now,
		},
		User: identity.User{
			ID:          userID,
			DisplayName: "User " + slug,
			Locale:      "zh-CN",
			Status:      identity.UserActive,
			Revision:    platform.InitialRevision,
			CreatedAt:   now,
			UpdatedAt:   now,
		},
		Membership: identity.WorkspaceMember{
			WorkspaceID: workspaceID,
			UserID:      userID,
			Role:        identity.RoleOwner,
			Status:      identity.MemberActive,
			JoinedAt:    now,
			UpdatedAt:   now,
		},
		Actor: identity.Actor{Type: identity.ActorUser, ID: userID.String()},
	}
}

func (e *testEnv) mustID() platform.ID {
	e.t.Helper()
	id, err := e.ids.NewID()
	if err != nil {
		e.t.Fatalf("generate ID: %v", err)
	}
	return id
}

func (e *testEnv) events(workspaceID platform.ID, topic string) []outbox.Event {
	e.t.Helper()
	events, err := e.outbox.List(context.Background(), workspaceID, topic)
	if err != nil {
		e.t.Fatalf("list outbox events: %v", err)
	}
	return events
}

func (e *testEnv) activities(todoID platform.ID) []todo.Activity {
	e.t.Helper()
	rows, err := e.db.Reader().QueryContext(
		context.Background(),
		`SELECT id, workspace_id, todo_id, kind, actor_type, actor_id, body, data, created_at_ms
		 FROM todo_activities WHERE todo_id = ? ORDER BY created_at_ms, id`,
		todoID.String(),
	)
	if err != nil {
		e.t.Fatalf("query activities: %v", err)
	}
	defer rows.Close()
	activities := []todo.Activity{}
	for rows.Next() {
		activity, err := scanActivity(rows)
		if err != nil {
			e.t.Fatalf("scan activity: %v", err)
		}
		activities = append(activities, activity)
	}
	if err := rows.Err(); err != nil {
		e.t.Fatalf("iterate activities: %v", err)
	}
	return activities
}

func (e *testEnv) tagsByKey() map[string]todo.Tag {
	e.t.Helper()
	tags, err := e.tagService.List(context.Background(), e.principal)
	if err != nil {
		e.t.Fatalf("list tags: %v", err)
	}
	result := make(map[string]todo.Tag, len(tags))
	for _, tag := range tags {
		result[tag.NormalizedKey] = tag
	}
	return result
}

func (e *testEnv) page(input todo.ListInput) todo.Page {
	e.t.Helper()
	page, err := e.todoService.List(context.Background(), e.principal, input)
	if err != nil {
		e.t.Fatalf("list Todos: %v", err)
	}
	return page
}

func (e *testEnv) titlesForQuery(query string) []string {
	e.t.Helper()
	page := e.page(todo.ListInput{Query: query, Limit: todo.MaxListLimit})
	titles := make([]string, 0, len(page.Items))
	for _, item := range page.Items {
		titles = append(titles, item.Title)
	}
	return titles
}

func titleSet(items []todo.Todo) map[string]bool {
	result := make(map[string]bool, len(items))
	for _, item := range items {
		result[item.Title] = true
	}
	return result
}
