package runtime

import (
	"context"

	einomodel "github.com/cloudwego/eino/components/model"

	"github.com/HouByte/flanker/internal/model"
	"github.com/HouByte/flanker/internal/model/einoruntime"
	"github.com/HouByte/flanker/internal/model/provider"
	"github.com/HouByte/flanker/internal/platform"
)

// ProviderModelResolver resolves agent models through the model provider service.
type ProviderModelResolver struct {
	service *provider.Service
}

// NewProviderModelResolver creates a resolver over the model provider service.
func NewProviderModelResolver(service *provider.Service) *ProviderModelResolver {
	return &ProviderModelResolver{service: service}
}

// ResolveSlot resolves one usage slot into a runtime target.
func (r *ProviderModelResolver) ResolveSlot(ctx context.Context, slotKey model.SlotKey) (einoruntime.Target, error) {
	if r == nil || r.service == nil {
		return einoruntime.Target{}, platform.NewValidation("model_runtime", "unconfigured", "model runtime is not configured")
	}
	return r.service.ResolveSlotTarget(ctx, slotKey)
}

// ResolveBinding resolves one model binding into a runtime target.
func (r *ProviderModelResolver) ResolveBinding(ctx context.Context, bindingID platform.ID) (einoruntime.Target, error) {
	if r == nil || r.service == nil {
		return einoruntime.Target{}, platform.NewValidation("model_runtime", "unconfigured", "model runtime is not configured")
	}
	return r.service.ResolveBindingTarget(ctx, bindingID)
}

// ChatModel returns the runtime model instance of one resolved target.
func (r *ProviderModelResolver) ChatModel(ctx context.Context, target einoruntime.Target) (einomodel.ToolCallingChatModel, error) {
	if r == nil || r.service == nil {
		return nil, platform.NewValidation("model_runtime", "unconfigured", "model runtime is not configured")
	}
	return r.service.RuntimeFactory().ChatModel(ctx, target)
}
