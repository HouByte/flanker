package eventstream

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
)

type mutableClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *mutableClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *mutableClock) Advance(delta time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(delta)
}

type fakeOutboxSource struct {
	mu               sync.Mutex
	events           []outbox.Event
	published        []platform.ID
	pendingWorkspace platform.ID
	markedWorkspace  platform.ID
}

func (s *fakeOutboxSource) Pending(_ context.Context, workspaceID platform.ID, _ time.Time, _ int) ([]outbox.Event, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pendingWorkspace = workspaceID
	published := make(map[platform.ID]struct{}, len(s.published))
	for _, id := range s.published {
		published[id] = struct{}{}
	}
	result := make([]outbox.Event, 0, len(s.events))
	for _, event := range s.events {
		if event.WorkspaceID == nil || *event.WorkspaceID != workspaceID {
			continue
		}
		if _, done := published[event.ID]; !done {
			result = append(result, event)
		}
	}
	return result, nil
}

func (s *fakeOutboxSource) MarkPublished(_ context.Context, workspaceID platform.ID, ids []platform.ID, _ time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.markedWorkspace = workspaceID
	s.published = append(s.published, ids...)
	return nil
}

type fakeSink struct {
	mu      sync.Mutex
	batches []Batch
	fail    bool
}

func (s *fakeSink) Publish(_ context.Context, batches []Batch) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail {
		s.fail = false
		return errors.New("sink temporarily unavailable")
	}
	s.batches = append(s.batches, batches...)
	return nil
}

func (s *fakeSink) snapshot() []Batch {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Batch(nil), s.batches...)
}

func TestDispatcherMergesBeforePublishingAndRetriesSinkFailure(t *testing.T) {
	ids := testIDSequence(t, 8)
	workspaceID := ids[0]
	todoID := ids[1]
	base := time.Date(2026, 12, 22, 4, 0, 0, 0, time.UTC)
	clock := &mutableClock{now: base}
	firstEvent := testTodoEvent(t, ids[2], workspaceID, todoID, outbox.TopicTodoUpdated, 2, base)
	firstEvent.Sequence = 1
	secondEvent := testTodoEvent(t, ids[3], workspaceID, todoID, outbox.TopicTodoCompleted, 3, base)
	secondEvent.Sequence = 2
	source := &fakeOutboxSource{events: []outbox.Event{firstEvent, secondEvent}}
	sink := &fakeSink{}
	dispatcher, err := NewDispatcher(source, NewMerger(40*time.Millisecond), sink, DispatchConfig{WorkspaceID: workspaceID, Clock: clock})
	if err != nil {
		t.Fatalf("NewDispatcher() error = %v", err)
	}

	if err := dispatcher.DispatchOnce(context.Background()); err != nil {
		t.Fatalf("DispatchOnce(before window) error = %v", err)
	}
	if got := len(sink.snapshot()); got != 0 {
		t.Fatalf("sink received %d batches before merge window", got)
	}
	clock.Advance(39 * time.Millisecond)
	if err := dispatcher.DispatchOnce(context.Background()); err != nil {
		t.Fatalf("DispatchOnce(at 39ms) error = %v", err)
	}
	if got := len(sink.snapshot()); got != 0 {
		t.Fatalf("sink received %d batches before 40ms", got)
	}

	sink.fail = true
	clock.Advance(time.Millisecond)
	if err := dispatcher.DispatchOnce(context.Background()); err == nil {
		t.Fatal("DispatchOnce() ignored sink failure")
	}
	if len(source.published) != 0 {
		t.Fatalf("failed delivery marked events published: %v", source.published)
	}

	clock.Advance(40 * time.Millisecond)
	if err := dispatcher.DispatchOnce(context.Background()); err != nil {
		t.Fatalf("DispatchOnce(requeue) error = %v", err)
	}
	clock.Advance(40 * time.Millisecond)
	if err := dispatcher.DispatchOnce(context.Background()); err != nil {
		t.Fatalf("DispatchOnce(retry) error = %v", err)
	}
	batches := sink.snapshot()
	if len(batches) != 1 || batches[0].Revision != 3 || len(batches[0].Topics) != 2 || batches[0].Cursor == "" || len(batches[0].EventIDs) != 2 {
		t.Fatalf("published batches = %+v", batches)
	}
	if len(source.published) != 2 {
		t.Fatalf("published event IDs = %v, want 2", source.published)
	}
	if source.pendingWorkspace != workspaceID || source.markedWorkspace != workspaceID {
		t.Fatalf("dispatcher workspace calls = pending:%s marked:%s, want %s", source.pendingWorkspace, source.markedWorkspace, workspaceID)
	}
	if err := dispatcher.DispatchOnce(context.Background()); err != nil {
		t.Fatalf("DispatchOnce(after publish) error = %v", err)
	}
	if got := len(sink.snapshot()); got != 1 {
		t.Fatalf("already published events were emitted again: %d batches", got)
	}
}

func TestDispatcherRunStopsCleanlyOnContextCancellation(t *testing.T) {
	clock := &mutableClock{now: time.Date(2026, 12, 22, 5, 0, 0, 0, time.UTC)}
	dispatcher, err := NewDispatcher(&fakeOutboxSource{}, NewMerger(40*time.Millisecond), &fakeSink{}, DispatchConfig{
		WorkspaceID: platform.ID("01ARZ3NDEKTSV4RRFFQ69G5FAV"), Clock: clock, PollInterval: 5 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewDispatcher() error = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- dispatcher.Run(ctx) }()
	time.Sleep(15 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run() error = %v, want clean stop", err)
		}
	case <-time.After(time.Second):
		t.Fatal("dispatcher Run() did not stop after context cancellation")
	}
}
