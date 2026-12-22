package eventstream

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"time"

	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
)

const (
	// DefaultPollInterval is the fallback outbox polling cadence.
	DefaultPollInterval = 100 * time.Millisecond
	// DefaultDispatchBatchSize is the number of pending events read per poll.
	DefaultDispatchBatchSize = 100
)

// OutboxSource provides pending events and marks delivered batches published.
type OutboxSource interface {
	Pending(ctx context.Context, workspaceID platform.ID, now time.Time, limit int) ([]outbox.Event, error)
	MarkPublished(ctx context.Context, workspaceID platform.ID, eventIDs []platform.ID, now time.Time) error
}

// Sink receives compact merged batches for transport to a client.
type Sink interface {
	Publish(ctx context.Context, batches []Batch) error
}

// DispatchConfig configures outbox polling.
type DispatchConfig struct {
	WorkspaceID  platform.ID
	PollInterval time.Duration
	BatchSize    int
	Clock        platform.Clock
	Logger       *slog.Logger
}

// Dispatcher polls the outbox, feeds the merger, and publishes compact batches.
type Dispatcher struct {
	source       OutboxSource
	merger       *Merger
	sink         Sink
	workspaceID  platform.ID
	pollInterval time.Duration
	batchSize    int
	clock        platform.Clock
	logger       *slog.Logger
	notify       chan struct{}
}

// NewDispatcher creates a dispatcher with safe defaults.
func NewDispatcher(source OutboxSource, merger *Merger, sink Sink, config DispatchConfig) (*Dispatcher, error) {
	if source == nil || merger == nil || sink == nil {
		return nil, errors.New("outbox source, merger, and sink are required")
	}
	if !config.WorkspaceID.Valid() {
		return nil, errors.New("dispatcher workspace ID is required")
	}
	if config.PollInterval <= 0 {
		config.PollInterval = DefaultPollInterval
	}
	if config.BatchSize <= 0 {
		config.BatchSize = DefaultDispatchBatchSize
	}
	if config.Clock == nil {
		config.Clock = platform.SystemClock{}
	}
	if config.Logger == nil {
		config.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Dispatcher{
		source:       source,
		merger:       merger,
		sink:         sink,
		workspaceID:  config.WorkspaceID,
		pollInterval: config.PollInterval,
		batchSize:    config.BatchSize,
		clock:        config.Clock,
		logger:       config.Logger,
		notify:       make(chan struct{}, 1),
	}, nil
}

// Notify requests an immediate outbox poll without blocking the caller.
func (d *Dispatcher) Notify() {
	if d == nil {
		return
	}
	select {
	case d.notify <- struct{}{}:
	default:
	}
}

// Run polls the outbox and publishes merged batches until ctx is cancelled.
func (d *Dispatcher) Run(ctx context.Context) error {
	ticker := time.NewTicker(d.pollInterval)
	defer ticker.Stop()

	for {
		if err := d.DispatchOnce(ctx); err != nil {
			if ctx.Err() != nil || errors.Is(err, context.Canceled) {
				return nil
			}
			d.logger.Error("dispatch outbox events failed", "error", err)
		}

		wait := d.pollInterval
		if deadline, ok := d.merger.NextDeadline(); ok {
			remaining := deadline.Sub(d.clock.Now())
			if remaining < 0 {
				remaining = 0
			}
			if remaining < wait {
				wait = remaining
			}
		}
		if wait <= 0 {
			wait = time.Millisecond
		}

		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			return nil
		case <-ticker.C:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		case <-d.notify:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		case <-timer.C:
		}
	}
}

// DispatchOnce reads pending events, flushes ready batches, publishes them, and marks them delivered.
func (d *Dispatcher) DispatchOnce(ctx context.Context) error {
	now := d.clock.Now()
	events, err := d.source.Pending(ctx, d.workspaceID, now, d.batchSize)
	if err != nil {
		return err
	}
	for _, event := range events {
		if event.WorkspaceID == nil || *event.WorkspaceID != d.workspaceID {
			continue
		}
		if d.merger.Has(event.ID) {
			continue
		}
		if err := d.merger.Add(event, now); err != nil {
			return err
		}
	}
	batches := d.merger.Flush(d.clock.Now(), false)
	if len(batches) == 0 {
		return nil
	}
	if err := d.sink.Publish(ctx, batches); err != nil {
		return err
	}
	eventIDs := make([]platform.ID, 0)
	for _, batch := range batches {
		eventIDs = append(eventIDs, batch.EventIDs...)
	}
	return d.source.MarkPublished(ctx, d.workspaceID, eventIDs, d.clock.Now())
}
