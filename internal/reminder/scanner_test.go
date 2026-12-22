package reminder

import (
	"context"
	"testing"
	"time"
)

type fakeRepo struct {
	batches   [][]Occurrence
	seenLimit int
	rebuilds  int
}

func (f *fakeRepo) Rebuild(context.Context, time.Time) (RebuildResult, error) {
	f.rebuilds++
	return RebuildResult{Pending: 2, Canceled: 1}, nil
}

func (f *fakeRepo) ScanDue(_ context.Context, _ time.Time, limit int) ([]Occurrence, error) {
	f.seenLimit = limit
	if len(f.batches) == 0 {
		return nil, nil
	}
	batch := f.batches[0]
	f.batches = f.batches[1:]
	return batch, nil
}

type fixedClock struct{ now time.Time }

func (c fixedClock) Now() time.Time { return c.now }

func TestScannerDrainsDueBatches(t *testing.T) {
	repo := &fakeRepo{batches: [][]Occurrence{
		make([]Occurrence, 2),
		make([]Occurrence, 1),
	}}
	scanner := NewScanner(repo, fixedClock{now: time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)}, 2)

	got, err := scanner.ScanDue(context.Background())
	if err != nil {
		t.Fatalf("ScanDue() error = %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("ScanDue() returned %d occurrences, want 3", len(got))
	}
	if repo.seenLimit != 2 {
		t.Fatalf("repository limit = %d, want 2", repo.seenLimit)
	}
}

func TestScannerRebuildAndDefaults(t *testing.T) {
	repo := &fakeRepo{}
	scanner := NewScanner(repo, nil, 0)
	if scanner.batchSize != 100 {
		t.Fatalf("default batch size = %d, want 100", scanner.batchSize)
	}
	result, err := scanner.Rebuild(context.Background())
	if err != nil {
		t.Fatalf("Rebuild() error = %v", err)
	}
	if result.Pending != 2 || result.Canceled != 1 {
		t.Fatalf("Rebuild() result = %+v", result)
	}
	if _, err := NewScanner(nil, fixedClock{now: time.Now()}, 10).ScanDue(context.Background()); err == nil {
		t.Fatal("ScanDue() accepted nil repository")
	}
}
