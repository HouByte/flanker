package provider

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"

	einomodel "github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"github.com/HouByte/flanker/internal/model"
	"github.com/HouByte/flanker/internal/model/einoruntime"
)

const (
	verificationStageTimeout = 20 * time.Second
	verificationMaxChunks    = 64
)

// Verifier runs the three-stage runtime compatibility checks.
type Verifier interface {
	Verify(ctx context.Context, target einoruntime.Target) (model.VerificationResult, error)
}

// EinoVerifier validates targets through the same Eino adapter used at runtime.
type EinoVerifier struct {
	factory *einoruntime.Factory
}

// NewEinoVerifier returns a verifier backed by the runtime model factory.
func NewEinoVerifier(factory *einoruntime.Factory) *EinoVerifier {
	return &EinoVerifier{factory: factory}
}

// Verify checks connectivity, streaming, and forced tool calling independently.
func (v *EinoVerifier) Verify(ctx context.Context, target einoruntime.Target) (model.VerificationResult, error) {
	started := time.Now()
	result := model.VerificationResult{Checks: []model.VerificationCheck{}}
	if v == nil || v.factory == nil {
		return result, errors.New("provider verifier factory is required")
	}
	chatModel, err := v.factory.ChatModel(ctx, target)
	if err != nil {
		check := failureCheck("connectivity", err, 0)
		result.Checks = append(result.Checks, check, dependencyCheck("stream", check), dependencyCheck("tool_call", check))
		applySummary(&result, started)
		return result, nil
	}

	connectivity := checkConnectivity(ctx, chatModel)
	result.Checks = append(result.Checks, connectivity)

	streamCheck := checkStream(ctx, chatModel)
	result.Checks = append(result.Checks, streamCheck)

	toolCheck := checkToolCalling(ctx, chatModel)
	result.Checks = append(result.Checks, toolCheck)

	result.SupportsStream = streamCheck.Status == model.VerifyStatusVerified
	result.SupportsTools = toolCheck.Status == model.VerifyStatusVerified
	result.ResolvedBaseURL = target.BaseURL
	applySummary(&result, started)
	return result, nil
}

func checkConnectivity(ctx context.Context, chatModel einomodel.ToolCallingChatModel) model.VerificationCheck {
	stageCtx, cancel := context.WithTimeout(ctx, verificationStageTimeout)
	defer cancel()
	started := time.Now()
	_, err := chatModel.Generate(
		stageCtx,
		[]*schema.Message{schema.UserMessage("Reply with the single word OK.")},
		einomodel.WithMaxTokens(16),
		einomodel.WithTemperature(0),
	)
	if err != nil {
		return failureCheck("connectivity", err, time.Since(started))
	}
	return model.VerificationCheck{
		Stage:     "connectivity",
		Status:    model.VerifyStatusVerified,
		LatencyMs: elapsedMillis(started),
	}
}

func checkStream(ctx context.Context, chatModel einomodel.ToolCallingChatModel) model.VerificationCheck {
	stageCtx, cancel := context.WithTimeout(ctx, verificationStageTimeout)
	defer cancel()
	started := time.Now()
	stream, err := chatModel.Stream(
		stageCtx,
		[]*schema.Message{schema.UserMessage("Reply with the single word OK.")},
		einomodel.WithMaxTokens(16),
		einomodel.WithTemperature(0),
	)
	if err != nil {
		return failureCheck("stream", err, time.Since(started))
	}
	defer stream.Close()
	sawChunk := false
	for index := 0; index < verificationMaxChunks; index++ {
		_, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return failureCheck("stream", err, time.Since(started))
		}
		sawChunk = true
	}
	if !sawChunk {
		code := einoruntime.ErrorCodeUpstreamError
		return model.VerificationCheck{
			Stage:     "stream",
			Status:    model.VerifyStatusFailed,
			ErrorCode: &code,
			LatencyMs: elapsedMillis(started),
		}
	}
	return model.VerificationCheck{
		Stage:     "stream",
		Status:    model.VerifyStatusVerified,
		LatencyMs: elapsedMillis(started),
	}
}

func checkToolCalling(ctx context.Context, chatModel einomodel.ToolCallingChatModel) model.VerificationCheck {
	stageCtx, cancel := context.WithTimeout(ctx, verificationStageTimeout)
	defer cancel()
	started := time.Now()
	tool := &schema.ToolInfo{
		Name: "readiness_probe",
		Desc: "Records a readiness probe value and returns it unchanged.",
		ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
			"value": {
				Type:     schema.String,
				Desc:     "The literal value ok.",
				Required: true,
			},
		}),
	}
	withTools, err := chatModel.WithTools([]*schema.ToolInfo{tool})
	if err != nil {
		return unsupportedToolCheck(err, time.Since(started))
	}
	response, err := withTools.Generate(
		stageCtx,
		[]*schema.Message{schema.UserMessage("Call readiness_probe with value set to ok. Do not answer with text.")},
		einomodel.WithMaxTokens(128),
		einomodel.WithTemperature(0),
		einomodel.WithToolChoice(schema.ToolChoiceForced),
	)
	if err != nil {
		info := einoruntime.ClassifyError(err)
		if info.StatusCode == 400 || strings.Contains(strings.ToLower(err.Error()), "tool choice") {
			if strings.Contains(strings.ToLower(err.Error()), "tool") {
				return unsupportedToolCheck(err, time.Since(started))
			}
		}
		return failureCheck("tool_call", err, time.Since(started))
	}
	if response == nil || len(response.ToolCalls) == 0 {
		code := einoruntime.ErrorCodeToolCallingUnsupported
		return model.VerificationCheck{
			Stage:     "tool_call",
			Status:    model.VerifyStatusUnsupported,
			ErrorCode: &code,
			LatencyMs: elapsedMillis(started),
		}
	}
	return model.VerificationCheck{
		Stage:     "tool_call",
		Status:    model.VerifyStatusVerified,
		LatencyMs: elapsedMillis(started),
	}
}

func failureCheck(stage string, err error, elapsed time.Duration) model.VerificationCheck {
	info := einoruntime.ClassifyError(err)
	code := info.Code
	if code == "" {
		code = einoruntime.ErrorCodeUpstreamError
	}
	return model.VerificationCheck{
		Stage:     stage,
		Status:    info.VerifyStatus(),
		ErrorCode: &code,
		LatencyMs: elapsedMillisFromDuration(elapsed),
	}
}

func unsupportedToolCheck(err error, elapsed time.Duration) model.VerificationCheck {
	code := einoruntime.ErrorCodeToolCallingUnsupported
	if err != nil {
		info := einoruntime.ClassifyError(err)
		if info.Code == einoruntime.ErrorCodeUnreachable || info.Code == einoruntime.ErrorCodeUnauthorized || info.Code == einoruntime.ErrorCodeRateLimited {
			code = info.Code
			return model.VerificationCheck{
				Stage:     "tool_call",
				Status:    info.VerifyStatus(),
				ErrorCode: &code,
				LatencyMs: elapsedMillisFromDuration(elapsed),
			}
		}
	}
	return model.VerificationCheck{
		Stage:     "tool_call",
		Status:    model.VerifyStatusUnsupported,
		ErrorCode: &code,
		LatencyMs: elapsedMillisFromDuration(elapsed),
	}
}

func dependencyCheck(stage string, failed model.VerificationCheck) model.VerificationCheck {
	code := einoruntime.ErrorCodeUpstreamError
	if failed.ErrorCode != nil {
		code = *failed.ErrorCode
	}
	return model.VerificationCheck{
		Stage:     stage,
		Status:    failed.Status,
		ErrorCode: &code,
	}
}

func applySummary(result *model.VerificationResult, started time.Time) {
	result.LatencyMs = elapsedMillis(started)
	for index := range result.Checks {
		check := result.Checks[index]
		if check.Status == model.VerifyStatusVerified {
			continue
		}
		result.Status = check.Status
		result.ErrorCode = check.ErrorCode
		return
	}
	result.Status = model.VerifyStatusVerified
	result.ErrorCode = nil
}

func elapsedMillis(started time.Time) int64 {
	return elapsedMillisFromDuration(time.Since(started))
}

func elapsedMillisFromDuration(duration time.Duration) int64 {
	if duration <= 0 {
		return 0
	}
	value := duration.Milliseconds()
	if value == 0 {
		return 1
	}
	return value
}
