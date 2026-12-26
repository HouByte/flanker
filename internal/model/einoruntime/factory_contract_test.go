package einoruntime_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	einomodel "github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"github.com/HouByte/flanker/internal/model"
	"github.com/HouByte/flanker/internal/model/catalog"
	. "github.com/HouByte/flanker/internal/model/einoruntime"
	"github.com/HouByte/flanker/internal/model/provider"
	"github.com/HouByte/flanker/internal/platform"
)

var (
	testWorkspace  = platform.ID("01J0000000000000000000000A")
	testConnection = platform.ID("01J0000000000000000000000B")
	testBinding    = platform.ID("01J0000000000000000000000C")
)

func TestFactoryAndVerifierAcrossNativeFormats(t *testing.T) {
	formats := []struct {
		name       string
		format     string
		authType   model.AuthType
		baseSuffix string
	}{
		{name: "chat", format: catalog.FormatChat, authType: model.AuthTypeBearer, baseSuffix: "/v1"},
		{name: "anthropic", format: catalog.FormatAnthropic, authType: model.AuthTypeXAPIKey, baseSuffix: "/v1"},
		{name: "gemini", format: catalog.FormatGemini, authType: model.AuthTypeAPIKey, baseSuffix: "/v1beta"},
		{name: "ollama", format: catalog.FormatOllama, authType: model.AuthTypeNone, baseSuffix: ""},
	}
	for _, test := range formats {
		t.Run(test.name, func(t *testing.T) {
			server := newContractServer(t)
			defer server.Close()
			target := Target{
				WorkspaceID:        testWorkspace,
				BindingID:          testBinding,
				ConnectionID:       testConnection,
				ProviderKey:        "custom",
				Format:             test.format,
				BaseURL:            server.URL + test.baseSuffix,
				Model:              "test-model",
				Credential:         "test-key",
				AuthType:           test.authType,
				BindingRevision:    1,
				ConnectionRevision: 1,
			}
			if test.authType == model.AuthTypeNone {
				target.Credential = ""
			}
			factory := NewFactory(nil)
			chatModel, err := factory.ChatModel(context.Background(), target)
			if err != nil {
				t.Fatalf("ChatModel() error = %v", err)
			}
			response, err := chatModel.Generate(context.Background(), []*schema.Message{schema.UserMessage("hello")}, einomodel.WithMaxTokens(16))
			if err != nil {
				t.Fatalf("Generate() error = %v", err)
			}
			if response.Content != "OK" {
				t.Fatalf("Generate().Content = %q, want OK", response.Content)
			}
			stream, err := chatModel.Stream(context.Background(), []*schema.Message{schema.UserMessage("hello")}, einomodel.WithMaxTokens(16))
			if err != nil {
				t.Fatalf("Stream() error = %v", err)
			}
			var builder strings.Builder
			for {
				chunk, recvErr := stream.Recv()
				if recvErr == io.EOF {
					break
				}
				if recvErr != nil {
					stream.Close()
					t.Fatalf("Stream.Recv() error = %v", recvErr)
				}
				builder.WriteString(chunk.Content)
			}
			stream.Close()
			if builder.String() != "OK" {
				t.Fatalf("stream content = %q, want OK", builder.String())
			}
			verification, err := provider.NewEinoVerifier(factory).Verify(context.Background(), target)
			if err != nil {
				t.Fatalf("Verify() error = %v", err)
			}
			if verification.Status != model.VerifyStatusVerified || !verification.SupportsStream || !verification.SupportsTools {
				code := ""
				if verification.ErrorCode != nil {
					code = *verification.ErrorCode
				}
				t.Fatalf("verification status=%s code=%s checks=%+v, want verified stream and tools", verification.Status, code, verification.Checks)
			}
			if len(verification.Checks) != 3 {
				t.Fatalf("verification checks = %+v, want three stages", verification.Checks)
			}
		})
	}
}

func TestFactoryWithToolsIsConcurrencySafe(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		names := extractToolNames(body)
		writeJSON(writer, map[string]any{
			"id":      "chatcmpl-test",
			"object":  "chat.completion",
			"created": 0,
			"model":   "test-model",
			"choices": []map[string]any{{
				"index": 0,
				"message": map[string]any{
					"role":    "assistant",
					"content": strings.Join(names, ","),
				},
				"finish_reason": "stop",
			}},
		})
	}))
	defer server.Close()

	factory := NewFactory(nil)
	base, err := factory.ChatModel(context.Background(), Target{
		WorkspaceID:        testWorkspace,
		BindingID:          testBinding,
		ConnectionID:       testConnection,
		ProviderKey:        "custom",
		Format:             catalog.FormatChat,
		BaseURL:            server.URL + "/v1",
		Model:              "test-model",
		Credential:         "test-key",
		AuthType:           model.AuthTypeBearer,
		BindingRevision:    1,
		ConnectionRevision: 1,
	})
	if err != nil {
		t.Fatalf("ChatModel() error = %v", err)
	}
	alpha, err := base.WithTools([]*schema.ToolInfo{{Name: "alpha"}})
	if err != nil {
		t.Fatalf("WithTools(alpha) error = %v", err)
	}
	beta, err := base.WithTools([]*schema.ToolInfo{{Name: "beta"}})
	if err != nil {
		t.Fatalf("WithTools(beta) error = %v", err)
	}

	var wg sync.WaitGroup
	errors := make(chan error, 32)
	for index := 0; index < 16; index++ {
		for _, item := range []struct {
			model einomodel.ToolCallingChatModel
			want  string
		}{{alpha, "alpha"}, {beta, "beta"}} {
			wg.Add(1)
			go func(item struct {
				model einomodel.ToolCallingChatModel
				want  string
			}) {
				defer wg.Done()
				response, callErr := item.model.Generate(context.Background(), []*schema.Message{schema.UserMessage("hello")})
				if callErr != nil {
					errors <- callErr
					return
				}
				if response.Content != item.want {
					errors <- fmt.Errorf("tool list leaked: got %q, want %q", response.Content, item.want)
				}
			}(item)
		}
	}
	wg.Wait()
	close(errors)
	for err := range errors {
		t.Fatal(err)
	}
}

func TestFactoryClassifiesHTTPFailures(t *testing.T) {
	tests := []struct {
		status int
		code   string
	}{
		{status: 401, code: ErrorCodeUnauthorized},
		{status: 404, code: ErrorCodeModelNotFound},
		{status: 429, code: ErrorCodeRateLimited},
		{status: 503, code: ErrorCodeUpstreamError},
	}
	for _, test := range tests {
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			writer.WriteHeader(test.status)
			message := "provider failure"
			if test.status == http.StatusNotFound {
				message = "model not found"
			}
			writeJSON(writer, map[string]any{"error": map[string]any{"message": message}})
		}))
		factory := NewFactory(nil)
		chatModel, err := factory.ChatModel(context.Background(), Target{
			WorkspaceID:        testWorkspace,
			BindingID:          testBinding,
			ConnectionID:       testConnection,
			ProviderKey:        "custom",
			Format:             catalog.FormatChat,
			BaseURL:            server.URL + "/v1",
			Model:              "test-model",
			Credential:         "test-key",
			AuthType:           model.AuthTypeBearer,
			BindingRevision:    1,
			ConnectionRevision: 1,
		})
		if err != nil {
			server.Close()
			t.Fatalf("ChatModel() error = %v", err)
		}
		_, err = chatModel.Generate(context.Background(), []*schema.Message{schema.UserMessage("hello")})
		server.Close()
		if err == nil {
			t.Fatalf("status %d: Generate() error = nil", test.status)
		}
		if info := ClassifyError(err); info.Code != test.code {
			t.Fatalf("status %d: ClassifyError() = %+v, want %s (%v)", test.status, info, test.code, err)
		}
	}
}

func newContractServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var payload map[string]any
		if request.Body != nil {
			_ = json.NewDecoder(request.Body).Decode(&payload)
		}
		hasTools := len(extractToolNamesFromMap(payload)) > 0
		switch {
		case strings.HasSuffix(request.URL.Path, "/chat/completions"):
			if stream, _ := payload["stream"].(bool); stream {
				writer.Header().Set("Content-Type", "text/event-stream")
				_, _ = fmt.Fprint(writer, "data: {\"id\":\"chatcmpl-test\",\"object\":\"chat.completion.chunk\",\"created\":0,\"model\":\"test-model\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"OK\"},\"finish_reason\":null}]}\n\n")
				_, _ = fmt.Fprint(writer, "data: {\"id\":\"chatcmpl-test\",\"object\":\"chat.completion.chunk\",\"created\":0,\"model\":\"test-model\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":2,\"total_tokens\":5}}\n\n")
				_, _ = fmt.Fprint(writer, "data: [DONE]\n\n")
				return
			}
			if hasTools {
				writeJSON(writer, map[string]any{
					"id": "chatcmpl-test", "object": "chat.completion", "created": 0, "model": "test-model",
					"choices": []map[string]any{{
						"index": 0,
						"message": map[string]any{
							"role": "assistant", "content": nil,
							"tool_calls": []map[string]any{{
								"id": "call_1", "type": "function",
								"function": map[string]any{"name": "readiness_probe", "arguments": `{"value":"ok"}`},
							}},
						},
						"finish_reason": "tool_calls",
					}},
					"usage": map[string]any{"prompt_tokens": 3, "completion_tokens": 2, "total_tokens": 5},
				})
				return
			}
			writeJSON(writer, map[string]any{
				"id": "chatcmpl-test", "object": "chat.completion", "created": 0, "model": "test-model",
				"choices": []map[string]any{{
					"index":         0,
					"message":       map[string]any{"role": "assistant", "content": "OK"},
					"finish_reason": "stop",
				}},
				"usage": map[string]any{"prompt_tokens": 3, "completion_tokens": 2, "total_tokens": 5},
			})
		case strings.HasSuffix(request.URL.Path, "/v1/messages"):
			writer.Header().Set("request-id", "req_test")
			if stream, _ := payload["stream"].(bool); stream {
				writer.Header().Set("Content-Type", "text/event-stream")
				_, _ = fmt.Fprint(writer, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_test\",\"type\":\"message\",\"role\":\"assistant\",\"model\":\"test-model\",\"content\":[],\"stop_reason\":null,\"stop_sequence\":null,\"usage\":{\"input_tokens\":3,\"output_tokens\":0}}}\n\n")
				_, _ = fmt.Fprint(writer, "event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n")
				_, _ = fmt.Fprint(writer, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"OK\"}}\n\n")
				_, _ = fmt.Fprint(writer, "event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n")
				_, _ = fmt.Fprint(writer, "event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\",\"stop_sequence\":null},\"usage\":{\"output_tokens\":2}}\n\n")
				_, _ = fmt.Fprint(writer, "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
				return
			}
			if hasTools {
				writeJSON(writer, map[string]any{
					"id": "msg_test", "type": "message", "role": "assistant", "model": "test-model",
					"content":     []map[string]any{{"type": "tool_use", "id": "toolu_1", "name": "readiness_probe", "input": map[string]any{"value": "ok"}}},
					"stop_reason": "tool_use", "stop_sequence": nil,
					"usage": map[string]any{"input_tokens": 3, "output_tokens": 2},
				})
				return
			}
			writeJSON(writer, map[string]any{
				"id": "msg_test", "type": "message", "role": "assistant", "model": "test-model",
				"content":     []map[string]any{{"type": "text", "text": "OK"}},
				"stop_reason": "end_turn", "stop_sequence": nil,
				"usage": map[string]any{"input_tokens": 3, "output_tokens": 2},
			})
		case strings.Contains(request.URL.Path, ":streamGenerateContent"):
			writer.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(writer, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"OK\"}]},\"finishReason\":\"STOP\"}],\"usageMetadata\":{\"promptTokenCount\":3,\"candidatesTokenCount\":2,\"totalTokenCount\":5}}\n\n")
		case strings.Contains(request.URL.Path, ":generateContent"):
			if hasTools {
				writeJSON(writer, map[string]any{
					"candidates": []map[string]any{{
						"content": map[string]any{
							"role":  "model",
							"parts": []map[string]any{{"functionCall": map[string]any{"name": "readiness_probe", "args": map[string]any{"value": "ok"}}}},
						},
						"finishReason": "STOP",
					}},
					"usageMetadata": map[string]any{"promptTokenCount": 3, "candidatesTokenCount": 2, "totalTokenCount": 5},
				})
				return
			}
			writeJSON(writer, map[string]any{
				"candidates": []map[string]any{{
					"content":      map[string]any{"role": "model", "parts": []map[string]any{{"text": "OK"}}},
					"finishReason": "STOP",
				}},
				"usageMetadata": map[string]any{"promptTokenCount": 3, "candidatesTokenCount": 2, "totalTokenCount": 5},
			})
		case request.URL.Path == "/api/chat":
			if stream, _ := payload["stream"].(bool); stream {
				writer.Header().Set("Content-Type", "application/x-ndjson")
				_, _ = fmt.Fprintln(writer, `{"model":"test-model","created_at":"2025-01-01T00:00:00Z","message":{"role":"assistant","content":"OK"},"done":false}`)
				_, _ = fmt.Fprintln(writer, `{"model":"test-model","created_at":"2025-01-01T00:00:00Z","message":{"role":"assistant","content":""},"done":true,"done_reason":"stop","prompt_eval_count":3,"eval_count":2}`)
				return
			}
			if hasTools {
				writeJSON(writer, map[string]any{
					"model": "test-model", "created_at": "2025-01-01T00:00:00Z",
					"message": map[string]any{
						"role": "assistant", "content": "",
						"tool_calls": []map[string]any{{
							"function": map[string]any{"name": "readiness_probe", "arguments": map[string]any{"value": "ok"}},
						}},
					},
					"done": true, "done_reason": "stop", "prompt_eval_count": 3, "eval_count": 2,
				})
				return
			}
			writeJSON(writer, map[string]any{
				"model": "test-model", "created_at": "2025-01-01T00:00:00Z",
				"message": map[string]any{"role": "assistant", "content": "OK"},
				"done":    true, "done_reason": "stop", "prompt_eval_count": 3, "eval_count": 2,
			})
		default:
			http.NotFound(writer, request)
		}
	}))
}

func writeJSON(writer http.ResponseWriter, payload any) {
	writer.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(writer).Encode(payload)
}

func extractToolNames(body []byte) []string {
	var payload map[string]any
	_ = json.Unmarshal(body, &payload)
	return extractToolNamesFromMap(payload)
}

func extractToolNamesFromMap(payload map[string]any) []string {
	raw, _ := payload["tools"].([]any)
	names := make([]string, 0, len(raw))
	for _, item := range raw {
		object, _ := item.(map[string]any)
		if function, _ := object["function"].(map[string]any); function != nil {
			if name, _ := function["name"].(string); name != "" {
				names = append(names, name)
				continue
			}
		}
		if declarations, _ := object["functionDeclarations"].([]any); declarations != nil {
			for _, declaration := range declarations {
				entry, _ := declaration.(map[string]any)
				if name, _ := entry["name"].(string); name != "" {
					names = append(names, name)
				}
			}
			continue
		}
		if name, _ := object["name"].(string); name != "" {
			names = append(names, name)
		}
	}
	return names
}

func TestFactoryTimeoutClassification(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		time.Sleep(50 * time.Millisecond)
		writeJSON(writer, map[string]any{})
	}))
	defer server.Close()
	factory := NewFactory(nil)
	chatModel, err := factory.ChatModel(context.Background(), Target{
		WorkspaceID:        testWorkspace,
		BindingID:          testBinding,
		ConnectionID:       testConnection,
		ProviderKey:        "custom",
		Format:             catalog.FormatChat,
		BaseURL:            server.URL + "/v1",
		Model:              "test-model",
		Credential:         "test-key",
		AuthType:           model.AuthTypeBearer,
		BindingRevision:    1,
		ConnectionRevision: 1,
	})
	if err != nil {
		t.Fatalf("ChatModel() error = %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	_, err = chatModel.Generate(ctx, []*schema.Message{schema.UserMessage("hello")})
	if err == nil {
		t.Fatal("Generate() error = nil, want timeout")
	}
	if info := ClassifyError(err); info.Code != ErrorCodeTimeout || !info.Retryable {
		t.Fatalf("ClassifyError() = %+v, want retryable timeout", info)
	}
}

type capturedUsage struct {
	mu     sync.Mutex
	usages []model.ModelUsage
}

func (r *capturedUsage) RecordUsage(_ context.Context, usage model.ModelUsage) (model.ModelUsage, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.usages = append(r.usages, usage)
	return usage, nil
}

func TestFactoryRecordsUsageAndCachesByRevision(t *testing.T) {
	server := newContractServer(t)
	defer server.Close()
	recorder := &capturedUsage{}
	factory := NewFactory(recorder)
	target := Target{
		WorkspaceID:        testWorkspace,
		BindingID:          testBinding,
		ConnectionID:       testConnection,
		ProviderKey:        "custom",
		Format:             catalog.FormatChat,
		BaseURL:            server.URL + "/v1",
		Model:              "test-model",
		Credential:         "test-key",
		AuthType:           model.AuthTypeBearer,
		BindingRevision:    1,
		ConnectionRevision: 1,
	}
	first, err := factory.ChatModel(context.Background(), target)
	if err != nil {
		t.Fatalf("ChatModel(first) error = %v", err)
	}
	second, err := factory.ChatModel(context.Background(), target)
	if err != nil {
		t.Fatalf("ChatModel(second) error = %v", err)
	}
	if first != second {
		t.Fatal("same binding revision must reuse the cached model instance")
	}
	if _, err := first.Generate(context.Background(), []*schema.Message{schema.UserMessage("hello")}); err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	recorder.mu.Lock()
	usages := append([]model.ModelUsage(nil), recorder.usages...)
	recorder.mu.Unlock()
	if len(usages) != 1 {
		t.Fatalf("recorded usages = %d, want 1", len(usages))
	}
	if usages[0].PromptTokens != 3 || usages[0].CompletionTokens != 2 || usages[0].TotalTokens != 5 {
		t.Fatalf("usage = %+v, want 3/2/5 tokens", usages[0])
	}
	target.BindingRevision = 2
	third, err := factory.ChatModel(context.Background(), target)
	if err != nil {
		t.Fatalf("ChatModel(new revision) error = %v", err)
	}
	if first == third {
		t.Fatal("binding revision change must invalidate the cached model instance")
	}
}
