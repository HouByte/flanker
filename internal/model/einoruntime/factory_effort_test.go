package einoruntime_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/cloudwego/eino/schema"

	"github.com/HouByte/flanker/internal/model"
	"github.com/HouByte/flanker/internal/model/catalog"
	. "github.com/HouByte/flanker/internal/model/einoruntime"
	"github.com/HouByte/flanker/internal/platform"
)

func TestFactoryPropagatesReasoningEffortToChatCompletions(t *testing.T) {
	var captured map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&captured); err != nil {
			t.Errorf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "chatcmpl-effort", "object": "chat.completion", "created": 0, "model": "test-model",
			"choices": []map[string]any{{
				"index":         0,
				"message":       map[string]any{"role": "assistant", "content": "OK"},
				"finish_reason": "stop",
			}},
		})
	}))
	defer server.Close()

	factory := NewFactory(nil)
	chatModel, err := factory.ChatModel(context.Background(), Target{
		BindingID:          platform.ID("01J0000000000000000000000D"),
		ConnectionID:       platform.ID("01J0000000000000000000000E"),
		ProviderKey:        "custom",
		Format:             catalog.FormatChat,
		BaseURL:            server.URL,
		Model:              "test-model",
		Credential:         "test-key",
		AuthType:           model.AuthTypeBearer,
		BindingRevision:    1,
		ConnectionRevision: 1,
		SupportsTools:      true,
		ReasoningEffort:    model.ReasoningEffortHigh,
	})
	if err != nil {
		t.Fatalf("ChatModel() error = %v", err)
	}
	if _, err := chatModel.Generate(context.Background(), []*schema.Message{schema.UserMessage("hello")}); err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if got := captured["reasoning_effort"]; got != "high" {
		t.Fatalf("reasoning_effort = %#v, want high", got)
	}
}
