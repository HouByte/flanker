package reminder

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"time"

	"github.com/HouByte/flanker/internal/platform"
)

// DefaultSchedulerInterval is the reminder scan cadence used by desktop startup.
const DefaultSchedulerInterval = time.Second

// Notifier requests an immediate outbox dispatch after reminder occurrences fire.
type Notifier interface {
	Notify()
}

// Scheduler rebuilds reminder projections and scans due occurrences on an interval.
type Scheduler struct {
	scanner  *Scanner
	notifier Notifier
	interval time.Duration
	logger   *slog.Logger
}

// NewScheduler creates a reminder scheduler with a safe default interval.
func NewScheduler(scanner *Scanner, notifier Notifier, interval time.Duration, logger *slog.Logger) *Scheduler {
	if interval <= 0 {
		interval = DefaultSchedulerInterval
	}
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Scheduler{scanner: scanner, notifier: notifier, interval: interval, logger: logger}
}

// Startup rebuilds pending reminders and runs an immediate due scan.
func (s *Scheduler) Startup(ctx context.Context) error {
	if s == nil || s.scanner == nil {
		return platform.NewValidation("scheduler", "unconfigured", "reminder scanner is required")
	}
	rebuilt, err := s.scanner.Rebuild(ctx)
	if err != nil {
		return err
	}
	s.logger.Debug("reminder projection rebuilt", "pending", rebuilt.Pending, "canceled", rebuilt.Canceled)
	return s.scan(ctx)
}

// Loop scans due reminders until ctx is cancelled.
func (s *Scheduler) Loop(ctx context.Context) error {
	if s == nil || s.scanner == nil {
		return platform.NewValidation("scheduler", "unconfigured", "reminder scanner is required")
	}
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if err := s.scan(ctx); err != nil {
				if errors.Is(err, context.Canceled) || ctx.Err() != nil {
					return nil
				}
				s.logger.Error("reminder scan failed", "error", err)
			}
		}
	}
}

// Run performs startup reconciliation and then scans on the configured interval.
func (s *Scheduler) Run(ctx context.Context) error {
	if err := s.Startup(ctx); err != nil {
		return err
	}
	return s.Loop(ctx)
}

func (s *Scheduler) scan(ctx context.Context) error {
	fired, err := s.scanner.ScanDue(ctx)
	if err != nil {
		if errors.Is(err, context.Canceled) || ctx.Err() != nil {
			return nil
		}
		return err
	}
	if len(fired) > 0 {
		s.logger.Debug("reminder occurrences fired", "count", len(fired))
		if s.notifier != nil {
			s.notifier.Notify()
		}
	}
	return nil
}
