package reminder

import (
	"context"
	"time"

	"github.com/HouByte/flanker/internal/platform"
)

// Status is the lifecycle state of a derived reminder occurrence.
type Status string

const (
	// StatusPending means the occurrence is waiting for its remind time.
	StatusPending Status = "pending"
	// StatusFired means the occurrence emitted exactly one reminder-due event.
	StatusFired Status = "fired"
	// StatusCanceled means the occurrence no longer matches its Todo.
	StatusCanceled Status = "canceled"
)

// Occurrence is one derived reminder occurrence for a Todo remind_at_ms.
type Occurrence struct {
	ID            platform.ID
	WorkspaceID   platform.ID
	TodoID        platform.ID
	RemindAt      time.Time
	Status        Status
	FiredAt       *time.Time
	OutboxEventID *platform.ID
}

// RebuildResult reports how many derived reminder rows were pending or canceled.
type RebuildResult struct {
	Pending  int
	Canceled int
}

// Repository persists the derived reminder projection and emits due events.
type Repository interface {
	Rebuild(ctx context.Context, now time.Time) (RebuildResult, error)
	ScanDue(ctx context.Context, now time.Time, limit int) ([]Occurrence, error)
}

// Scanner coordinates rebuilds and due-reminder scans.
type Scanner struct {
	repo      Repository
	clock     platform.Clock
	batchSize int
}

// NewScanner creates a reminder scanner. A non-positive batch size uses 100.
func NewScanner(repo Repository, clock platform.Clock, batchSize int) *Scanner {
	if clock == nil {
		clock = platform.SystemClock{}
	}
	if batchSize <= 0 {
		batchSize = 100
	}
	return &Scanner{repo: repo, clock: clock, batchSize: batchSize}
}

// Rebuild reconciles pending reminders with authoritative Todos while preserving fired history.
func (s *Scanner) Rebuild(ctx context.Context) (RebuildResult, error) {
	if s == nil || s.repo == nil {
		return RebuildResult{}, platform.NewValidation("scanner", "unconfigured", "reminder repository is required")
	}
	return s.repo.Rebuild(ctx, platform.NormalizeTime(s.clock.Now()))
}

// ScanDue fires every due pending occurrence once and drains due batches.
func (s *Scanner) ScanDue(ctx context.Context) ([]Occurrence, error) {
	if s == nil || s.repo == nil {
		return nil, platform.NewValidation("scanner", "unconfigured", "reminder repository is required")
	}
	now := platform.NormalizeTime(s.clock.Now())
	all := make([]Occurrence, 0)
	for {
		batch, err := s.repo.ScanDue(ctx, now, s.batchSize)
		if err != nil {
			return nil, err
		}
		if len(batch) == 0 {
			break
		}
		all = append(all, batch...)
		if len(batch) < s.batchSize {
			break
		}
	}
	return all, nil
}
