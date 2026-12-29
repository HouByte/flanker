package runtime_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/cloudwego/eino/components/tool"

	"github.com/HouByte/flanker/internal/agent"
	"github.com/HouByte/flanker/internal/agent/runtime"
	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/gateway"
	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/platform"
)

type recordingInvoker struct {
	calls  []gateway.Request
	scopes [][]capability.Scope
	ctxs   []context.Context
	result gateway.Envelope
}

func (i *recordingInvoker) InvokeAuthorized(
	ctx context.Context,
	_ identity.Principal,
	scopes []capability.Scope,
	req gateway.Request,
) gateway.Envelope {
	i.calls = append(i.calls, req)
	i.scopes = append(i.scopes, append([]capability.Scope(nil), scopes...))
	i.ctxs = append(i.ctxs, ctx)
	if i.result.Error != nil {
		return i.result
	}
	return gateway.Envelope{RequestID: req.RequestID, Data: i.result.Data}
}

func TestGatewayToolBridgePassesResourceRootsAndRunID(t *testing.T) {
	registry, err := capability.NewRegistry(capability.Definition{
		Descriptor: capability.Descriptor{
			Name:          "demo.explore",
			Title:         "Explore",
			Description:   "Explore attached files.",
			InputSchema:   capability.ObjectSchema(map[string]any{}),
			OutputSchema:  capability.ObjectSchema(map[string]any{}),
			RequiredScope: capability.ScopeAgentRead,
			Idempotency:   capability.IdempotencyNone,
			EmittedEvents: []string{},
		},
		Handler: func(context.Context, capability.Call) (any, error) {
			return map[string]any{}, nil
		},
	})
	if err != nil {
		t.Fatalf("capability.NewRegistry() error = %v", err)
	}
	invoker := &recordingInvoker{result: gateway.Envelope{Data: json.RawMessage(`{}`)}}
	bridge := runtime.NewGatewayToolBridge(registry, invoker)
	run := testRun()
	parentBindingID := platform.ID("01J0000000000000000000000C")
	invokeCtx := agent.WithCurrentModelBindingID(context.Background(), parentBindingID)
	tools, err := bridge.Tools(context.Background(), runtime.Request{
		Run:        run,
		Definition: agent.Definition{Key: "demo", ToolAllowlist: []string{"demo.explore"}, ResourceRoots: []string{"/projects/flanker"}},
	})
	if err != nil || len(tools) != 1 {
		t.Fatalf("Tools() = %d, %v", len(tools), err)
	}
	if _, err := tools[0].(tool.InvokableTool).InvokableRun(invokeCtx, `{}`); err != nil {
		t.Fatalf("InvokableRun() error = %v", err)
	}
	if invoker.calls[0].IdempotencyKey != "" {
		t.Fatalf("read-only tool idempotency key = %q, want empty", invoker.calls[0].IdempotencyKey)
	}
	if len(invoker.ctxs) != 1 {
		t.Fatalf("recorded contexts = %d, want 1", len(invoker.ctxs))
	}
	roots, ok := agent.ResourceRootsFromContext(invoker.ctxs[0])
	if !ok || !slices.Equal(roots, []string{"/projects/flanker"}) {
		t.Fatalf("resource roots = %v, %v", roots, ok)
	}
	runID, ok := agent.CurrentRunIDFromContext(invoker.ctxs[0])
	if !ok || runID != run.ID {
		t.Fatalf("current run ID = %q, %v, want %q", runID, ok, run.ID)
	}
	modelBindingID, ok := agent.CurrentModelBindingIDFromContext(invoker.ctxs[0])
	if !ok || modelBindingID != parentBindingID {
		t.Fatalf("model binding ID = %q, %v, want %q", modelBindingID, ok, parentBindingID)
	}
}

func TestGatewayToolBridgeCallsCapabilitiesWithInitiatorScopes(t *testing.T) {
	registry, err := capability.NewRegistry(capability.Definition{
		Descriptor: capability.Descriptor{
			Name:        "demo.echo",
			Title:       "Echo",
			Description: "Echo the received value.",
			InputSchema: capability.ObjectSchema(map[string]any{
				"value": capability.StringSchema(),
			}, "value"),
			OutputSchema:  capability.ObjectSchema(map[string]any{"value": capability.StringSchema()}, "value"),
			RequiredScope: capability.ScopeAgentRead,
			Idempotency:   capability.IdempotencyOptional,
			EmittedEvents: []string{},
			Mutating:      true,
		},
		Handler: func(context.Context, capability.Call) (any, error) {
			return map[string]any{"value": "ok"}, nil
		},
	})
	if err != nil {
		t.Fatalf("capability.NewRegistry() error = %v", err)
	}
	invoker := &recordingInvoker{result: gateway.Envelope{Data: json.RawMessage(`{"value":"ok"}`)}}
	bridge := runtime.NewGatewayToolBridge(registry, invoker)

	tools, err := bridge.Tools(context.Background(), runtime.Request{
		Run: testRun(),
		Definition: agent.Definition{
			Key:           "demo",
			ToolAllowlist: []string{"demo.echo"},
		},
		Principal: identity.Principal{Actor: identity.Actor{Type: identity.ActorUser, ID: "user-1"}},
		Scopes:    []capability.Scope{capability.ScopeAgentRead},
	})
	if err != nil {
		t.Fatalf("Tools() error = %v", err)
	}
	if len(tools) != 1 {
		t.Fatalf("tools = %d, want 1", len(tools))
	}
	info, err := tools[0].Info(context.Background())
	if err != nil {
		t.Fatalf("Info() error = %v", err)
	}
	if info.Name != "demo.echo" {
		t.Fatalf("tool name = %q, want demo.echo", info.Name)
	}
	if info.ParamsOneOf == nil {
		t.Fatal("tool must describe its parameters")
	}

	invokable, ok := tools[0].(tool.InvokableTool)
	if !ok {
		t.Fatal("the bridged tool must be invokable")
	}
	result, err := invokable.InvokableRun(context.Background(), `{"value":"hello"}`)
	if err != nil {
		t.Fatalf("InvokableRun() error = %v", err)
	}
	if result != `{"value":"ok"}` {
		t.Fatalf("tool result = %s, want the capability payload", result)
	}
	if len(invoker.calls) != 1 {
		t.Fatalf("gateway calls = %d, want 1", len(invoker.calls))
	}
	call := invoker.calls[0]
	if call.Capability != "demo.echo" {
		t.Fatalf("capability = %q, want demo.echo", call.Capability)
	}
	if string(call.Input) != `{"value":"hello"}` {
		t.Fatalf("input = %s, want the tool arguments", call.Input)
	}
	if call.IdempotencyKey == "" {
		t.Fatal("tool calls must carry a derived idempotency key")
	}
	if len(invoker.scopes) != 1 || len(invoker.scopes[0]) != 1 || invoker.scopes[0][0] != capability.ScopeAgentRead {
		t.Fatalf("scopes = %v, want the initiator scopes", invoker.scopes)
	}
}

func TestGatewayToolBridgeReportsCapabilityErrors(t *testing.T) {
	registry, err := capability.NewRegistry(capability.Definition{
		Descriptor: capability.Descriptor{
			Name:          "demo.echo",
			Title:         "Echo",
			Description:   "Echo the received value.",
			InputSchema:   capability.ObjectSchema(map[string]any{"value": capability.StringSchema()}, "value"),
			OutputSchema:  capability.ObjectSchema(map[string]any{"value": capability.StringSchema()}, "value"),
			RequiredScope: capability.ScopeAgentRead,
			Idempotency:   capability.IdempotencyNone,
			EmittedEvents: []string{},
		},
		Handler: func(context.Context, capability.Call) (any, error) {
			return nil, nil
		},
	})
	if err != nil {
		t.Fatalf("capability.NewRegistry() error = %v", err)
	}
	invoker := &recordingInvoker{result: gateway.Envelope{
		Error: &gateway.Error{Code: gateway.CodePermissionDenied, Message: "denied"},
	}}
	bridge := runtime.NewGatewayToolBridge(registry, invoker)
	tools, err := bridge.Tools(context.Background(), runtime.Request{
		Run:        testRun(),
		Definition: agent.Definition{Key: "demo", ToolAllowlist: []string{"demo.echo"}},
	})
	if err != nil {
		t.Fatalf("Tools() error = %v", err)
	}
	invokable, ok := tools[0].(tool.InvokableTool)
	if !ok {
		t.Fatal("the bridged tool must be invokable")
	}
	result, err := invokable.InvokableRun(context.Background(), `{"value":"hello"}`)
	if err != nil {
		t.Fatalf("InvokableRun() error = %v", err)
	}
	var feedback struct {
		Status string `json:"status"`
		Code   string `json:"code"`
	}
	if err := json.Unmarshal([]byte(result), &feedback); err != nil {
		t.Fatalf("decode tool feedback: %v", err)
	}
	if feedback.Status != "error" || feedback.Code != gateway.CodePermissionDenied {
		t.Fatalf("feedback = %+v, want the gateway error code", feedback)
	}
}

func TestGatewayToolBridgeRejectsUnknownTools(t *testing.T) {
	registry, err := capability.NewRegistry()
	if err != nil {
		t.Fatalf("capability.NewRegistry() error = %v", err)
	}
	bridge := runtime.NewGatewayToolBridge(registry, &recordingInvoker{})
	if _, err := bridge.Tools(context.Background(), runtime.Request{
		Run:        testRun(),
		Definition: agent.Definition{Key: "demo", ToolAllowlist: []string{"demo.missing"}},
	}); err == nil {
		t.Fatal("Tools() must reject an unknown tool")
	}
}
