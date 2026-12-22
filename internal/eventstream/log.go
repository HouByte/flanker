package eventstream

import (
	"context"

	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
)

// EventLog reads durable workspace outbox events by committed row sequence.
type EventLog interface {
	LatestSequence(ctx context.Context, workspaceID platform.ID) (int64, error)
	SequenceExists(ctx context.Context, workspaceID platform.ID, sequence int64) (bool, error)
	ListEventsAfter(ctx context.Context, workspaceID platform.ID, afterSequence int64, limit int) ([]outbox.Event, error)
}

// DiscardSink accepts outbox batches without forwarding them to a transport.
type DiscardSink struct{}

// Publish ignores the batch after checking context cancellation.
func (DiscardSink) Publish(ctx context.Context, _ []Batch) error {
	return ctx.Err()
}
