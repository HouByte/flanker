package einoruntime

import (
	"context"
	"sync/atomic"
	"time"

	einomodel "github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"github.com/HouByte/flanker/internal/model"
	"github.com/HouByte/flanker/internal/platform"
)

// UsageRecorder persists token usage observed in Eino ResponseMeta.
type UsageRecorder interface {
	RecordUsage(ctx context.Context, usage model.ModelUsage) (model.ModelUsage, error)
}

// recordingModel captures Eino ResponseMeta directly instead of replacing the
// caller's callback context. Standalone InitCallbacks would clobber runtime
// callbacks installed by a parent Eino graph.
type recordingModel struct {
	next       einomodel.ToolCallingChatModel
	recorder   UsageRecorder
	connection platform.ID
	binding    platform.ID
}

func newRecordingModel(
	next einomodel.ToolCallingChatModel,
	recorder UsageRecorder,
	connectionID, bindingID platform.ID,
) einomodel.ToolCallingChatModel {
	if recorder == nil {
		return next
	}
	return &recordingModel{
		next:       next,
		recorder:   recorder,
		connection: connectionID,
		binding:    bindingID,
	}
}

func (m *recordingModel) Generate(ctx context.Context, input []*schema.Message, opts ...einomodel.Option) (*schema.Message, error) {
	message, err := m.next.Generate(ctx, input, opts...)
	if err == nil {
		m.record(ctx, message)
	}
	return message, err
}

func (m *recordingModel) Stream(ctx context.Context, input []*schema.Message, opts ...einomodel.Option) (*schema.StreamReader[*schema.Message], error) {
	stream, err := m.next.Stream(ctx, input, opts...)
	if err != nil {
		return nil, err
	}
	var recorded atomic.Bool
	return schema.StreamReaderWithConvert(stream, func(message *schema.Message) (*schema.Message, error) {
		if !recorded.Load() && m.record(ctx, message) {
			recorded.Store(true)
		}
		return message, nil
	}), nil
}

func (m *recordingModel) WithTools(tools []*schema.ToolInfo) (einomodel.ToolCallingChatModel, error) {
	next, err := m.next.WithTools(tools)
	if err != nil {
		return nil, err
	}
	clone := *m
	clone.next = next
	return &clone, nil
}

func (m *recordingModel) record(ctx context.Context, message *schema.Message) bool {
	if message == nil || message.ResponseMeta == nil || message.ResponseMeta.Usage == nil {
		return false
	}
	usage := message.ResponseMeta.Usage
	total := usage.TotalTokens
	if total == 0 {
		total = usage.PromptTokens + usage.CompletionTokens
	}
	if total == 0 && usage.PromptTokens == 0 && usage.CompletionTokens == 0 {
		return false
	}
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	record := model.ModelUsage{
		ConnectionID:     m.connection,
		BindingID:        m.binding,
		PromptTokens:     usage.PromptTokens,
		CompletionTokens: usage.CompletionTokens,
		TotalTokens:      total,
		RecordedAt:       time.Now(),
	}
	if runID, ok := model.AgentRunIDFromContext(ctx); ok {
		record.AgentRunID = &runID
	}
	_, _ = m.recorder.RecordUsage(recordCtx, record)
	return true
}
