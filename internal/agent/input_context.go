package agent

import (
	"context"
	"encoding/json"
)

// runInputContextKey marks the stored input of the running agent.
type runInputContextKey struct{}

// WithRunInput marks the context with the stored input of the running agent.
// Output validators read it to check domain invariants against the request.
func WithRunInput(ctx context.Context, input json.RawMessage) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, runInputContextKey{}, input)
}

// RunInputFromContext returns the stored input of the running agent.
func RunInputFromContext(ctx context.Context) (json.RawMessage, bool) {
	if ctx == nil {
		return nil, false
	}
	input, ok := ctx.Value(runInputContextKey{}).(json.RawMessage)
	if !ok || len(input) == 0 {
		return nil, false
	}
	return input, true
}
