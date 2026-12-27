package core_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"context"

	"github.com/HouByte/flanker/internal/config"
	"github.com/HouByte/flanker/internal/core"
	"github.com/HouByte/flanker/internal/eventstream"
	"github.com/HouByte/flanker/internal/secret"
)

// stubChatServer implements the subset of the OpenAI-compatible Chat
// Completions API the model runtime and verification path rely on.
func stubChatServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			writeStubJSON(w, map[string]any{
				"object": "list",
				"data":   []map[string]any{{"id": "stub-translate", "object": "model", "owned_by": "stub"}},
			})
			return
		}
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		var request struct {
			Model    string `json:"model"`
			Stream   bool   `json:"stream"`
			Messages []struct {
				Role    string `json:"role"`
				Content any    `json:"content"`
			} `json:"messages"`
			Tools []struct {
				Function struct {
					Name string `json:"name"`
				} `json:"function"`
			} `json:"tools"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		toolNames := make(map[string]bool, len(request.Tools))
		for _, tool := range request.Tools {
			toolNames[tool.Function.Name] = true
		}

		var toolName string
		var toolArguments string
		switch {
		case toolNames["submit_result"]:
			toolName = "submit_result"
			toolArguments = stubTranslationResult(t, request.Messages)
		case toolNames["readiness_probe"]:
			toolName = "readiness_probe"
			toolArguments = `{"value":"ok"}`
		}

		if request.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			chunk := map[string]any{
				"id": "chatcmpl-stub", "object": "chat.completion.chunk", "created": 1, "model": request.Model,
				"choices": []map[string]any{{"index": 0, "delta": map[string]any{"role": "assistant", "content": "OK"}, "finish_reason": nil}},
			}
			encoded, _ := json.Marshal(chunk)
			_, _ = fmt.Fprintf(w, "data: %s\n\n", encoded)
			done := map[string]any{
				"id": "chatcmpl-stub", "object": "chat.completion.chunk", "created": 1, "model": request.Model,
				"choices": []map[string]any{{"index": 0, "delta": map[string]any{}, "finish_reason": "stop"}},
			}
			encoded, _ = json.Marshal(done)
			_, _ = fmt.Fprintf(w, "data: %s\n\n", encoded)
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
			return
		}

		message := map[string]any{"role": "assistant", "content": "OK"}
		finishReason := "stop"
		if toolName != "" {
			message = map[string]any{
				"role": "assistant",
				"tool_calls": []map[string]any{{
					"id":       "call_stub_1",
					"type":     "function",
					"function": map[string]any{"name": toolName, "arguments": toolArguments},
				}},
			}
			finishReason = "tool_calls"
		}
		writeStubJSON(w, map[string]any{
			"id": "chatcmpl-stub", "object": "chat.completion", "created": 1, "model": request.Model,
			"choices": []map[string]any{{"index": 0, "message": message, "finish_reason": finishReason}},
			"usage":   map[string]any{"prompt_tokens": 12, "completion_tokens": 6, "total_tokens": 18},
		})
	}))
	t.Cleanup(server.Close)
	return server
}

func writeStubJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

func stubTranslationResult(t *testing.T, messages []struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}) string {
	t.Helper()
	var payload struct {
		SourceLang string `json:"source_lang"`
		TargetLang string `json:"target_lang"`
		Segments   []struct {
			ID   string `json:"id"`
			Text string `json:"text"`
		} `json:"segments"`
	}
	for index := len(messages) - 1; index >= 0; index-- {
		if messages[index].Role != "user" {
			continue
		}
		content, _ := messages[index].Content.(string)
		if err := json.Unmarshal([]byte(content), &payload); err == nil && len(payload.Segments) > 0 {
			break
		}
	}
	if len(payload.Segments) == 0 {
		t.Errorf("stub received no translatable segments")
	}
	result := map[string]any{
		"source_lang": payload.SourceLang,
		"target_lang": payload.TargetLang,
		"segments":    make([]map[string]any, 0, len(payload.Segments)),
	}
	segments := result["segments"].([]map[string]any)
	for _, segment := range payload.Segments {
		segments = append(segments, map[string]any{
			"id":              segment.ID,
			"source_text":     segment.Text,
			"translated_text": "译文：" + segment.Text,
		})
	}
	result["segments"] = segments
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("encode stub translation: %v", err)
	}
	return string(encoded)
}

func TestTranslationPipelineRunsThroughTheAgentRuntime(t *testing.T) {
	ctx := context.Background()
	server := stubChatServer(t)
	local, err := core.Open(ctx, config.Config{DataDir: filepath.Join(t.TempDir(), "data")}, core.Options{
		Secrets:            secret.NewMemoryStore(),
		EventMergeWindow:   5 * time.Millisecond,
		OutboxPollInterval: 5 * time.Millisecond,
		ReminderInterval:   time.Hour,
	})
	if err != nil {
		t.Fatalf("core.Open(): %v", err)
	}
	defer func() {
		shutdownCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if err := local.Shutdown(shutdownCtx); err != nil {
			t.Errorf("core.Shutdown(): %v", err)
		}
	}()
	if err := local.Start(ctx, eventstream.DiscardSink{}); err != nil {
		t.Fatalf("core.Start(): %v", err)
	}

	connection := pipelineInvoke(t, local, "model.connection.create", `{"provider_key":"custom","variant_key":"custom","name":"本机验证","endpoint_url":"`+server.URL+`/v1","auth_type":"none"}`)
	var connectionDTO struct {
		ID       string `json:"id"`
		Revision int64  `json:"revision"`
	}
	pipelineDecode(t, connection, &connectionDTO)

	models := pipelineInvoke(t, local, "model.connection.update_models", fmt.Sprintf(
		`{"connection_id":"%s","expected_revision":%d,"models":[{"remote_model_id":"stub-translate","display_name":"Stub Translate"}]}`,
		connectionDTO.ID, connectionDTO.Revision))
	var bindingPage struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	pipelineDecode(t, models, &bindingPage)
	if len(bindingPage.Items) != 1 {
		t.Fatalf("bindings = %d, want 1", len(bindingPage.Items))
	}
	bindingID := bindingPage.Items[0].ID

	verified := pipelineInvoke(t, local, "model.binding.verify", fmt.Sprintf(
		`{"connection_id":"%s","model_binding_id":"%s"}`, connectionDTO.ID, bindingID))
	var verification struct {
		Binding struct {
			VerifyStatus  string `json:"verify_status"`
			SupportsTools *bool  `json:"supports_tools"`
		} `json:"binding"`
		Run struct {
			Status    string  `json:"status"`
			ErrorCode *string `json:"error_code"`
		} `json:"run"`
	}
	pipelineDecode(t, verified, &verification)
	if verification.Run.Status != "verified" || verification.Binding.VerifyStatus != "verified" {
		t.Fatalf("verification = %+v, want verified", verification)
	}
	if verification.Binding.SupportsTools == nil || !*verification.Binding.SupportsTools {
		t.Fatal("verified binding must report tool calling support")
	}

	pipelineInvoke(t, local, "model.slot.set", fmt.Sprintf(`{"slot_key":"translation","model_binding_id":"%s"}`, bindingID))

	queued := pipelineInvoke(t, local, "translation.translate",
		`{"segments":[{"id":"s1","text":"Install the driver."},{"id":"s2","text":"Restart the service."}],"source_lang":"en","target_lang":"zh-Hans"}`)
	var queuedRun struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	pipelineDecode(t, queued, &queuedRun)
	if queuedRun.ID == "" {
		t.Fatal("translation.translate must return a run id")
	}

	var finished struct {
		Status         string  `json:"status"`
		ErrorCode      *string `json:"error_code"`
		ModelBindingID *string `json:"model_binding_id"`
		Usage          struct {
			TotalTokens int `json:"total_tokens"`
		} `json:"usage"`
		Output struct {
			SourceLang string `json:"source_lang"`
			TargetLang string `json:"target_lang"`
			Segments   []struct {
				ID             string `json:"id"`
				SourceText     string `json:"source_text"`
				TranslatedText string `json:"translated_text"`
			} `json:"segments"`
		} `json:"output"`
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		current := pipelineInvoke(t, local, "agent.run.get", fmt.Sprintf(`{"run_id":"%s"}`, queuedRun.ID))
		pipelineDecode(t, current, &finished)
		if finished.Status == "succeeded" || finished.Status == "failed" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if finished.Status != "succeeded" {
		t.Fatalf("run status = %q, error = %v", finished.Status, finished.ErrorCode)
	}
	if len(finished.Output.Segments) != 2 {
		t.Fatalf("segments = %d, want 2", len(finished.Output.Segments))
	}
	if finished.Output.Segments[0].TranslatedText != "译文：Install the driver." {
		t.Fatalf("translated text = %q", finished.Output.Segments[0].TranslatedText)
	}
	if finished.Output.Segments[1].ID != "s2" || finished.Output.TargetLang != "zh-Hans" {
		t.Fatalf("unexpected output = %+v", finished.Output)
	}
	if finished.Usage.TotalTokens <= 0 {
		t.Fatalf("run usage = %+v, want attributed model tokens", finished.Usage)
	}
	if finished.ModelBindingID == nil || *finished.ModelBindingID != bindingID {
		t.Fatalf("model binding = %v, want %s", finished.ModelBindingID, bindingID)
	}
}

func pipelineInvoke(t *testing.T, local *core.Core, capabilityName, input string) json.RawMessage {
	t.Helper()
	request := map[string]any{
		"request_id": "pipeline-" + strings.ReplaceAll(capabilityName, ".", "-"),
		"capability": capabilityName,
		"input":      json.RawMessage(input),
	}
	if capabilityName == "translation.translate" {
		request["idempotency_key"] = "pipeline-" + t.Name()
	}
	encoded, err := json.Marshal(request)
	if err != nil {
		t.Fatalf("marshal %s: %v", capabilityName, err)
	}
	response := local.InvokeJSON(context.Background(), encoded, "pipeline")
	if response.Error != nil {
		t.Fatalf("%s error = %+v", capabilityName, response.Error)
	}
	return response.Data
}

func pipelineDecode(t *testing.T, data json.RawMessage, dst any) {
	t.Helper()
	if err := json.Unmarshal(data, dst); err != nil {
		t.Fatalf("decode %s: %v", data, err)
	}
}
