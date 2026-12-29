package agent

import (
	"context"

	"github.com/HouByte/flanker/internal/platform"
)

type resourceRootsContextKey struct{}
type currentRunIDContextKey struct{}
type currentModelBindingContextKey struct{}

// WithResourceRoots marks the context with the project roots available to a
// running agent. Tool capabilities read the roots from this server-owned
// context rather than accepting them from model arguments.
func WithResourceRoots(ctx context.Context, roots []string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, resourceRootsContextKey{}, append([]string(nil), roots...))
}

// ResourceRootsFromContext returns the project roots attached to the current
// agent execution.
func ResourceRootsFromContext(ctx context.Context) ([]string, bool) {
	if ctx == nil {
		return nil, false
	}
	roots, ok := ctx.Value(resourceRootsContextKey{}).([]string)
	if !ok || len(roots) == 0 {
		return nil, false
	}
	return append([]string(nil), roots...), true
}

// WithCurrentRunID marks the context with the agent run that invoked a tool.
// Sub-runs use this ID so their model usage is attributed to the parent run.
func WithCurrentRunID(ctx context.Context, runID platform.ID) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, currentRunIDContextKey{}, runID)
}

// CurrentRunIDFromContext returns the parent agent run that invoked the
// current tool.
func CurrentRunIDFromContext(ctx context.Context) (platform.ID, bool) {
	if ctx == nil {
		return "", false
	}
	runID, ok := ctx.Value(currentRunIDContextKey{}).(platform.ID)
	if !ok || !runID.Valid() {
		return "", false
	}
	return runID, true
}

// WithCurrentModelBindingID marks the context with the model binding executing
// the current agent run.
func WithCurrentModelBindingID(ctx context.Context, bindingID platform.ID) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, currentModelBindingContextKey{}, bindingID)
}

// CurrentModelBindingIDFromContext returns the model binding executing the
// current agent run.
func CurrentModelBindingIDFromContext(ctx context.Context) (platform.ID, bool) {
	if ctx == nil {
		return "", false
	}
	bindingID, ok := ctx.Value(currentModelBindingContextKey{}).(platform.ID)
	if !ok || !bindingID.Valid() {
		return "", false
	}
	return bindingID, true
}
