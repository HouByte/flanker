package explore

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/HouByte/flanker/internal/agent"
	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/platform"
)

func TestExploreCapabilityRegistersAndRequiresResourceRoots(t *testing.T) {
	executor := &fakeExecutor{output: json.RawMessage(`{"report":"router.go:1"}`)}
	runner := newTestRunner(t, executor, nil)
	definitions := CapabilityDefinitions(runner)
	if len(definitions) != 1 {
		t.Fatalf("capability definitions = %d, want 1", len(definitions))
	}
	definition := definitions[0]
	if definition.Descriptor.Name != CapabilityExplore ||
		definition.Descriptor.RequiredScope != capability.ScopeAgentRun ||
		definition.Descriptor.Mutating {
		t.Fatalf("explore descriptor = %+v", definition.Descriptor)
	}
	if _, err := capability.NewRegistry(definitions...); err != nil {
		t.Fatalf("capability.NewRegistry() error = %v", err)
	}
	call := capability.Call{Input: json.RawMessage(`{"question":"where is the router","breadth":"quick"}`)}
	if _, err := definition.Handler(context.Background(), call); err == nil {
		t.Fatal("handler must reject an invocation without attached resource roots")
	}

	parentRunID := platform.ID("01ARZ3NDEKTSV4RRFFQ69G5FAV")
	parentModelBindingID := platform.ID("01J0000000000000000000000C")
	ctx := agent.WithResourceRoots(context.Background(), []string{"/projects/flanker"})
	ctx = agent.WithCurrentRunID(ctx, parentRunID)
	ctx = agent.WithCurrentModelBindingID(ctx, parentModelBindingID)
	value, err := definition.Handler(ctx, call)
	if err != nil {
		t.Fatalf("handler error = %v", err)
	}
	result, ok := value.(Result)
	if !ok || result.Report != "router.go:1" {
		t.Fatalf("handler result = %#v, want report", value)
	}
	if executor.request.Run.ID != parentRunID {
		t.Fatalf("synthetic run ID = %q, want parent %q", executor.request.Run.ID, parentRunID)
	}
	if len(executor.request.Definition.ResourceRoots) != 1 || executor.request.Definition.ResourceRoots[0] != "/projects/flanker" {
		t.Fatalf("resource roots = %v", executor.request.Definition.ResourceRoots)
	}
	modelPolicy := executor.request.Definition.ModelPolicy
	if modelPolicy.BindingID == nil || *modelPolicy.BindingID != parentModelBindingID || modelPolicy.Slot != "" {
		t.Fatalf("model policy = %+v, want parent binding", modelPolicy)
	}
}
