package agent

import (
	"context"
	"encoding/json"
	"time"

	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
)

// CompleteRunParams persists the terminal state of one claimed run.
type CompleteRunParams struct {
	RunID          platform.ID
	ClaimToken     string
	Status         Status
	Output         json.RawMessage
	Usage          Usage
	ModelBindingID *platform.ID
	ErrorCode      *string
	Event          outbox.Event
	Now            time.Time
}

// Repository is the persistence contract for agent runs.
type Repository interface {
	CreateRun(ctx context.Context, run Run, event outbox.Event) (Run, error)
	GetRun(ctx context.Context, runID platform.ID) (Run, error)
	ListRunsBySession(ctx context.Context, sessionID platform.ID) ([]Run, error)
	ClaimRun(ctx context.Context, claimToken string, now time.Time) (Run, bool, error)
	CompleteRun(ctx context.Context, params CompleteRunParams) (Run, error)
	AppendStep(ctx context.Context, step Step) (Step, error)
	ListSteps(ctx context.Context, runID platform.ID) ([]Step, error)
	FailStaleRuns(ctx context.Context, staleBefore time.Time, now time.Time) (int64, error)
	UsageForRun(ctx context.Context, runID platform.ID) (Usage, error)
}
