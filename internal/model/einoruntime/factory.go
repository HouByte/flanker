package einoruntime

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/cloudwego/eino-ext/components/model/ark"
	"github.com/cloudwego/eino-ext/components/model/claude"
	"github.com/cloudwego/eino-ext/components/model/deepseek"
	"github.com/cloudwego/eino-ext/components/model/gemini"
	"github.com/cloudwego/eino-ext/components/model/ollama"
	"github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino-ext/components/model/openrouter"
	"github.com/cloudwego/eino-ext/components/model/qwen"
	einomodel "github.com/cloudwego/eino/components/model"
	"google.golang.org/genai"

	"github.com/HouByte/flanker/internal/model"
	"github.com/HouByte/flanker/internal/model/catalog"
	"github.com/HouByte/flanker/internal/platform"
)

const defaultHTTPTimeout = 90 * time.Second

type cachedModel struct {
	key   string
	model einomodel.ToolCallingChatModel
}

// Factory builds and caches Eino ToolCallingChatModel instances by binding revision.
type Factory struct {
	mu       sync.Mutex
	cache    map[platform.ID]cachedModel
	recorder UsageRecorder
}

// NewFactory returns a runtime model factory with optional usage recording.
func NewFactory(recorder UsageRecorder) *Factory {
	return &Factory{cache: map[platform.ID]cachedModel{}, recorder: recorder}
}

// ChatModel returns one cached ToolCallingChatModel for a resolved target.
func (f *Factory) ChatModel(ctx context.Context, target Target) (einomodel.ToolCallingChatModel, error) {
	if f == nil {
		return nil, runtimeError("model_runtime_unconfigured", "model runtime factory is required", false)
	}
	format := target.Format
	if !model.RuntimeFormatSupported(format) {
		if format == catalog.FormatResponses {
			return nil, unsupportedFormat(format)
		}
		return nil, runtimeError(ErrorCodeFormatUnsupported, fmt.Sprintf("upstream format %s is not supported", format), false)
	}
	authType, err := model.ResolveAuthType(target.AuthType, format)
	if err != nil {
		return nil, err
	}
	if err := validateAuth(format, authType); err != nil {
		return nil, err
	}
	if authType != model.AuthTypeNone && strings.TrimSpace(target.Credential) == "" {
		return nil, runtimeError(ErrorCodeCredentialMissing, "credential is missing", false)
	}
	baseURL, err := model.NormalizeBaseURL(target.ProviderKey, format, target.BaseURL)
	if err != nil {
		return nil, err
	}
	target.BaseURL = baseURL
	target.AuthType = authType

	cacheKey := fmt.Sprintf("%s:%d:%d:%s:%s:%s:%s",
		target.BindingID,
		target.BindingRevision,
		target.ConnectionRevision,
		target.Format,
		target.BaseURL,
		target.Model,
		target.AuthType,
	)

	f.mu.Lock()
	defer f.mu.Unlock()
	if entry, ok := f.cache[target.BindingID]; ok && entry.key == cacheKey {
		return entry.model, nil
	}
	built, err := f.build(ctx, target)
	if err != nil {
		return nil, err
	}
	modelWithUsage := newRecordingModel(built, f.recorder, target.WorkspaceID, target.ConnectionID, target.BindingID)
	f.cache[target.BindingID] = cachedModel{key: cacheKey, model: modelWithUsage}
	return modelWithUsage, nil
}

// Invalidate removes one binding from the runtime cache.
func (f *Factory) Invalidate(bindingID platform.ID) {
	if f == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.cache, bindingID)
}

func (f *Factory) build(ctx context.Context, target Target) (einomodel.ToolCallingChatModel, error) {
	httpClient := newHTTPClient(target.ExtraHeaders)
	switch target.Format {
	case catalog.FormatChat:
		return buildChatModel(ctx, target, httpClient)
	case catalog.FormatAnthropic:
		return buildAnthropicModel(ctx, target, httpClient)
	case catalog.FormatGemini:
		return buildGeminiModel(ctx, target, httpClient)
	case catalog.FormatOllama:
		return buildOllamaModel(ctx, target, httpClient)
	default:
		return nil, unsupportedFormat(target.Format)
	}
}

func buildChatModel(ctx context.Context, target Target, httpClient *http.Client) (einomodel.ToolCallingChatModel, error) {
	apiKey := credentialForBearer(target)
	if dedicatedSupported(target.ProviderKey) {
		return buildDedicatedChatModel(ctx, target, apiKey, httpClient)
	}
	return openai.NewChatModel(ctx, &openai.ChatModelConfig{
		APIKey:     apiKey,
		BaseURL:    target.BaseURL,
		Model:      target.Model,
		HTTPClient: httpClient,
	})
}

func dedicatedSupported(providerKey string) bool {
	switch strings.ToLower(providerKey) {
	case "deepseek", "qwen", "openrouter", "volcengine":
		return true
	default:
		return false
	}
}

func buildDedicatedChatModel(ctx context.Context, target Target, apiKey string, httpClient *http.Client) (einomodel.ToolCallingChatModel, error) {
	switch strings.ToLower(target.ProviderKey) {
	case "deepseek":
		return deepseek.NewChatModel(ctx, &deepseek.ChatModelConfig{
			APIKey:     apiKey,
			BaseURL:    target.BaseURL,
			Model:      target.Model,
			MaxTokens:  2048,
			HTTPClient: httpClient,
		})
	case "qwen":
		return qwen.NewChatModel(ctx, &qwen.ChatModelConfig{
			APIKey:     apiKey,
			BaseURL:    target.BaseURL,
			Model:      target.Model,
			HTTPClient: httpClient,
		})
	case "openrouter":
		return openrouter.NewChatModel(ctx, &openrouter.Config{
			APIKey:     apiKey,
			BaseURL:    target.BaseURL,
			Model:      target.Model,
			HTTPClient: httpClient,
		})
	case "volcengine":
		retries := 0
		return ark.NewChatModel(ctx, &ark.ChatModelConfig{
			APIKey:     apiKey,
			BaseURL:    target.BaseURL,
			Model:      target.Model,
			HTTPClient: httpClient,
			RetryTimes: &retries,
		})
	default:
		return openai.NewChatModel(ctx, &openai.ChatModelConfig{
			APIKey:     apiKey,
			BaseURL:    target.BaseURL,
			Model:      target.Model,
			HTTPClient: httpClient,
		})
	}
}

func buildAnthropicModel(ctx context.Context, target Target, httpClient *http.Client) (einomodel.ToolCallingChatModel, error) {
	baseURL := target.BaseURL
	config := &claude.Config{
		BaseURL:    &baseURL,
		Model:      target.Model,
		MaxTokens:  1024,
		HTTPClient: httpClient,
	}
	switch target.AuthType {
	case model.AuthTypeXAPIKey:
		config.APIKey = target.Credential
	case model.AuthTypeBearer:
		config.AuthToken = target.Credential
	}
	return claude.NewChatModel(ctx, config)
}

func buildGeminiModel(ctx context.Context, target Target, httpClient *http.Client) (einomodel.ToolCallingChatModel, error) {
	apiKey := ""
	if target.AuthType == model.AuthTypeAPIKey {
		apiKey = target.Credential
	}
	client, err := genai.NewClient(ctx, &genai.ClientConfig{
		APIKey:     apiKey,
		Backend:    genai.BackendGeminiAPI,
		HTTPClient: httpClient,
		HTTPOptions: genai.HTTPOptions{
			BaseURL: strings.TrimRight(target.BaseURL, "/") + "/",
		},
	})
	if err != nil {
		return nil, err
	}
	return gemini.NewChatModel(ctx, &gemini.Config{
		Client: client,
		Model:  target.Model,
	})
}

func buildOllamaModel(_ context.Context, target Target, httpClient *http.Client) (einomodel.ToolCallingChatModel, error) {
	return ollama.NewChatModel(context.Background(), &ollama.ChatModelConfig{
		BaseURL:    target.BaseURL,
		Model:      target.Model,
		HTTPClient: httpClient,
	})
}

func validateAuth(format string, auth model.AuthType) error {
	switch format {
	case catalog.FormatChat:
		if auth == model.AuthTypeBearer || auth == model.AuthTypeNone {
			return nil
		}
	case catalog.FormatAnthropic:
		if auth == model.AuthTypeXAPIKey || auth == model.AuthTypeBearer || auth == model.AuthTypeNone {
			return nil
		}
	case catalog.FormatGemini:
		if auth == model.AuthTypeAPIKey || auth == model.AuthTypeNone {
			return nil
		}
	case catalog.FormatOllama:
		if auth == model.AuthTypeNone {
			return nil
		}
	}
	return runtimeError(ErrorCodeAuthUnsupported, fmt.Sprintf("auth type %s is not supported for %s", auth, format), false)
}

func credentialForBearer(target Target) string {
	if target.AuthType == model.AuthTypeBearer {
		return target.Credential
	}
	return ""
}

type headerRoundTripper struct {
	base    http.RoundTripper
	headers map[string]string
}

func (t *headerRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())
	for name, value := range t.headers {
		clone.Header.Set(name, value)
	}
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(clone)
}

func newHTTPClient(headers map[string]string) *http.Client {
	transport := http.DefaultTransport
	if len(headers) > 0 {
		transport = &headerRoundTripper{base: http.DefaultTransport, headers: cloneHeaders(headers)}
	}
	return &http.Client{Timeout: defaultHTTPTimeout, Transport: transport}
}
