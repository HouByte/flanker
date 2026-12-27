package model

import (
	"context"

	"github.com/HouByte/flanker/internal/platform"
)

type agentRunIDContextKey struct{}

// WithAgentRunID marks the context so model usage recorded during the call is
// attributed to the owning agent run.
func WithAgentRunID(ctx context.Context, runID platform.ID) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, agentRunIDContextKey{}, runID)
}

// AgentRunIDFromContext returns the agent run that owns the current call.
func AgentRunIDFromContext(ctx context.Context) (platform.ID, bool) {
	if ctx == nil {
		return "", false
	}
	runID, ok := ctx.Value(agentRunIDContextKey{}).(platform.ID)
	if !ok || !runID.Valid() {
		return "", false
	}
	return runID, true
}
