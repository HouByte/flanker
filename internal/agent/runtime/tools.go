package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"sync/atomic"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"

	"github.com/HouByte/flanker/internal/agent"
	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/gateway"
	"github.com/HouByte/flanker/internal/identity"
)

// ToolInvoker executes one capability call with server-owned scopes.
type ToolInvoker interface {
	InvokeAuthorized(
		ctx context.Context,
		principal identity.Principal,
		scopes []capability.Scope,
		req gateway.Request,
	) gateway.Envelope
}

// ToolProvider builds the Eino tools available to one agent execution.
type ToolProvider interface {
	Tools(ctx context.Context, request Request) ([]tool.BaseTool, error)
}

// GatewayToolBridge adapts gateway capabilities into Eino tools.
//
// Tool calls run through the capability gateway with the scopes of the user
// that started the run, so an agent never gains more permission than its
// initiator.
type GatewayToolBridge struct {
	registry *capability.Registry
	invoker  ToolInvoker
	counter  atomic.Int64
}

// NewGatewayToolBridge creates a tool bridge over the capability registry.
func NewGatewayToolBridge(registry *capability.Registry, invoker ToolInvoker) *GatewayToolBridge {
	return &GatewayToolBridge{registry: registry, invoker: invoker}
}

// Tools returns the Eino tools allowed by the agent definition.
func (b *GatewayToolBridge) Tools(_ context.Context, request Request) ([]tool.BaseTool, error) {
	if b == nil || b.registry == nil || b.invoker == nil {
		return nil, nil
	}
	allowed := request.Definition.ToolAllowlist
	if len(allowed) == 0 {
		return nil, nil
	}
	tools := make([]tool.BaseTool, 0, len(allowed))
	for _, name := range allowed {
		definition, ok := b.registry.Get(name)
		if !ok {
			return nil, newError(ErrorCodeToolFailed, "agent tool is not available", fmt.Errorf("unknown tool %s", name))
		}
		contract, err := parseSchema(definition.Descriptor.InputSchema)
		if err != nil {
			return nil, newError(ErrorCodeToolFailed, "agent tool contract is invalid", err)
		}
		tools = append(tools, &capabilityTool{
			descriptor: definition.Descriptor,
			contract:   contract,
			bridge:     b,
			request:    request,
		})
	}
	return tools, nil
}

// capabilityTool exposes one capability as an Eino tool.
type capabilityTool struct {
	descriptor capability.Descriptor
	contract   *schemaNode
	bridge     *GatewayToolBridge
	request    Request
}

// Info returns the tool contract of the wrapped capability.
func (t *capabilityTool) Info(context.Context) (*schema.ToolInfo, error) {
	info := &schema.ToolInfo{
		Name: t.descriptor.Name,
		Desc: t.descriptor.Description,
	}
	if converted := t.contract.toEino(); converted != nil {
		info.ParamsOneOf = schema.NewParamsOneOfByJSONSchema(converted)
	}
	return info, nil
}

// InvokableRun calls the capability through the gateway.
func (t *capabilityTool) InvokableRun(ctx context.Context, argumentsInJSON string, _ ...tool.Option) (string, error) {
	var arguments map[string]any
	if err := json.Unmarshal([]byte(argumentsInJSON), &arguments); err != nil {
		return toolFeedback("error", "invalid_arguments", "tool arguments are not a JSON object"), nil
	}
	input, err := json.Marshal(arguments)
	if err != nil {
		return toolFeedback("error", "invalid_arguments", "tool arguments could not be encoded"), nil
	}
	toolCtx := agent.WithResourceRoots(ctx, t.request.Definition.ResourceRoots)
	toolCtx = agent.WithCurrentRunID(toolCtx, t.request.Run.ID)
	idempotencyKey := ""
	if t.descriptor.Idempotency != capability.IdempotencyNone {
		idempotencyKey = t.idempotencyKey(ctx)
	}
	envelope := t.bridge.invoker.InvokeAuthorized(toolCtx, t.request.Principal, t.request.Scopes, gateway.Request{
		RequestID:      t.request.Run.RequestID,
		Capability:     t.descriptor.Name,
		Input:          input,
		IdempotencyKey: idempotencyKey,
	})
	if envelope.Error != nil {
		return toolFeedback("error", envelope.Error.Code, envelope.Error.Message), nil
	}
	return string(envelope.Data), nil
}

func (t *capabilityTool) idempotencyKey(ctx context.Context) string {
	step := t.bridge.counter.Add(1)
	callID := compose.GetToolCallID(ctx)
	sum := sha256.Sum256([]byte(t.request.Run.ID.String() + ":" + strconv.FormatInt(step, 10) + ":" + callID))
	return "agent_" + hex.EncodeToString(sum[:])
}

func toolFeedback(status, code, message string) string {
	encoded, err := json.Marshal(map[string]any{
		"status":  status,
		"code":    code,
		"message": message,
	})
	if err != nil {
		return `{"status":"error"}`
	}
	return string(encoded)
}
