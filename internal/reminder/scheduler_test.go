package reminder

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/platform"
)

type fakeReminderRepository struct {
	mu          sync.Mutex
	rebuilds    int
	scans       int
	occurrences []Occurrence
	emitted     bool
	failScan    error
}

func (r *fakeReminderRepository) Rebuild(context.Context, time.Time) (RebuildResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rebuilds++
	return RebuildResult{Pending: len(r.occurrences)}, nil
}

func (r *fakeReminderRepository) ScanDue(context.Context, time.Time, int) ([]Occurrence, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.scans++
	if r.failScan != nil {
		return nil, r.failScan
	}
	if r.emitted {
		return nil, nil
	}
	r.emitted = true
	return append([]Occurrence(nil), r.occurrences...), nil
}

func (r *fakeReminderRepository) counts() (int, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.rebuilds, r.scans
}

type countingNotifier struct {
	mu    sync.Mutex
	count int
	ch    chan struct{}
}

func (n *countingNotifier) Notify() {
	n.mu.Lock()
	n.count++
	n.mu.Unlock()
	select {
	case n.ch <- struct{}{}:
	default:
	}
}

func (n *countingNotifier) value() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.count
}

func TestSchedulerRebuildsNotifiesAndStopsCleanly(t *testing.T) {
	fixed := time.Date(2026, 12, 22, 6, 0, 0, 0, time.UTC)
	repo := &fakeReminderRepository{occurrences: []Occurrence{{
		ID: "01ARZ3NDEKTSV4RRFFQ69G5FAV", TodoID: "01ARZ3NDEKTSV4RRFFQ69G5FAW",
		RemindAt: fixed, Status: StatusPending,
	}}}
	notifier := &countingNotifier{ch: make(chan struct{}, 1)}
	scheduler := NewScheduler(NewScanner(repo, fixedClock{now: fixed}, 10), notifier, 5*time.Millisecond, nil)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- scheduler.Run(ctx) }()

	select {
	case <-notifier.ch:
	case <-time.After(time.Second):
		cancel()
		t.Fatal("scheduler did not notify the dispatcher")
	}
	rebuilds, scans := repo.counts()
	if rebuilds != 1 || scans < 1 {
		t.Fatalf("repository calls = rebuilds:%d scans:%d", rebuilds, scans)
	}
	if notifier.value() != 1 {
		t.Fatalf("notify count = %d, want 1", notifier.value())
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run() error = %v, want clean stop", err)
		}
	case <-time.After(time.Second):
		t.Fatal("scheduler did not stop after context cancellation")
	}
}

func TestSchedulerStartupPropagatesScanFailure(t *testing.T) {
	repo := &fakeReminderRepository{failScan: errors.New("scan failed")}
	scheduler := NewScheduler(NewScanner(repo, platform.SystemClock{}, 10), nil, time.Hour, nil)
	if err := scheduler.Startup(context.Background()); err == nil {
		t.Fatal("Startup() accepted a failed due scan")
	}
}
