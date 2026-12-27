package core_test

import (
	"context"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/core"
	"github.com/HouByte/flanker/internal/eventstream"
	"github.com/HouByte/flanker/internal/gateway"
	"github.com/HouByte/flanker/internal/secret"
)

// liveModelEnv holds the API key of the live provider check. The key is never
// written to the repository and the check is skipped when it is absent.
const liveModelEnv = "FLANKER_LIVE_MINIMAX_API_KEY"

type liveRunDTO struct {
	ID        string          `json:"id"`
	Status    string          `json:"status"`
	Output    json.RawMessage `json:"output"`
	ErrorCode *string         `json:"error_code"`
	Usage     struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
		TotalTokens  int `json:"total_tokens"`
	} `json:"usage"`
}

type liveTranslationOutput struct {
	SourceLang string `json:"source_lang"`
	TargetLang string `json:"target_lang"`
	Segments   []struct {
		ID             string `json:"id"`
		SourceText     string `json:"source_text"`
		TranslatedText string `json:"translated_text"`
	} `json:"segments"`
}

func TestLiveTranslationRunWithMiniMax(t *testing.T) {
	apiKey := strings.TrimSpace(os.Getenv(liveModelEnv))
	if apiKey == "" {
		t.Skipf("%s is not set", liveModelEnv)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	local, err := core.Open(ctx, coreTestConfig(t), core.Options{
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
	connection := liveInvoke(t, local, gateway.Request{
		RequestID: "live-connection", Capability: "model.connection.create",
		Input: json.RawMessage(`{"provider_key":"minimax","variant_key":"cn","api_key":"` + apiKey + `"}`),
	})
	var connectionDTO struct {
		ID       string `json:"id"`
		Revision int64  `json:"revision"`
	}
	decodeLive(t, connection, &connectionDTO)

	models := liveInvoke(t, local, gateway.Request{
		RequestID: "live-models", Capability: "model.connection.update_models",
		Input: json.RawMessage(`{"connection_id":"` + connectionDTO.ID + `","expected_revision":` +
			strconv.FormatInt(connectionDTO.Revision, 10) + `,"models":[{"remote_model_id":"MiniMax-M3","display_name":"MiniMax M3"}]}`),
	})
	var bindingPage struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	decodeLive(t, models, &bindingPage)
	if len(bindingPage.Items) != 1 {
		t.Fatalf("bindings = %d, want 1", len(bindingPage.Items))
	}
	bindingID := bindingPage.Items[0].ID

	verified := liveInvoke(t, local, gateway.Request{
		RequestID: "live-verify", Capability: "model.binding.verify",
		Input: json.RawMessage(`{"connection_id":"` + connectionDTO.ID + `","model_binding_id":"` + bindingID + `"}`),
	})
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
	decodeLive(t, verified, &verification)
	if verification.Run.Status != "verified" || verification.Binding.VerifyStatus != "verified" {
		t.Fatalf("verification status = %q/%q (error %v), want verified", verification.Run.Status, verification.Binding.VerifyStatus, verification.Run.ErrorCode)
	}
	if verification.Binding.SupportsTools == nil || !*verification.Binding.SupportsTools {
		t.Fatal("the live model must report tool calling support")
	}

	liveInvoke(t, local, gateway.Request{
		RequestID: "live-slot", Capability: "model.slot.set",
		Input: json.RawMessage(`{"slot_key":"quick","model_binding_id":"` + bindingID + `"}`),
	})

	cases := []struct {
		name     string
		input    string
		segments int
	}{
		{
			name:     "sentence",
			input:    `{"segments":[{"id":"s1","text":"Install the driver."}],"source_lang":"auto","target_lang":"zh-Hans"}`,
			segments: 1,
		},
		{
			name:     "word outside the lexicon",
			input:    `{"segments":[{"id":"s1","text":"quixotic"}],"source_lang":"en","target_lang":"zh-Hans"}`,
			segments: 1,
		},
		{
			name:     "multiple segments with a glossary",
			input:    `{"segments":[{"id":"s1","text":"Install the driver."},{"id":"s2","text":"Restart the service."}],"source_lang":"en","target_lang":"zh-Hans","domain":"computing","glossary":[{"source":"driver","target":"驱动装置"}]}`,
			segments: 2,
		},
	}
	for index, testCase := range cases {
		queued := liveInvoke(t, local, gateway.Request{
			RequestID: "live-translate", Capability: "translation.translate",
			IdempotencyKey: "live-translation-" + strconv.Itoa(index),
			Input:          json.RawMessage(testCase.input),
		})
		var run liveRunDTO
		decodeLive(t, queued, &run)
		if run.ID == "" {
			t.Fatal("the translation request must create a run")
		}
		stored := waitForLiveRun(t, local, run.ID)
		if stored.Usage.TotalTokens <= 0 {
			t.Fatalf("run usage = %+v, want the model tokens attributed to the run", stored.Usage)
		}
		var output liveTranslationOutput
		if err := json.Unmarshal(stored.Output, &output); err != nil {
			t.Fatalf("decode run output %s: %v", stored.Output, err)
		}
		if len(output.Segments) != testCase.segments {
			t.Fatalf("translated segments = %d, want %d", len(output.Segments), testCase.segments)
		}
		for _, segment := range output.Segments {
			if segment.TranslatedText == "" {
				t.Fatalf("segment %s has an empty translation", segment.ID)
			}
			t.Logf("%s: %q -> %q", testCase.name, segment.SourceText, segment.TranslatedText)
		}
	}
}

func waitForLiveRun(t *testing.T, local *core.Core, runID string) liveRunDTO {
	t.Helper()
	deadline := time.Now().Add(120 * time.Second)
	for time.Now().Before(deadline) {
		current := liveInvoke(t, local, gateway.Request{
			RequestID: "live-run", Capability: "agent.run.get",
			Input: json.RawMessage(`{"run_id":"` + runID + `"}`),
		})
		var stored liveRunDTO
		decodeLive(t, current, &stored)
		switch stored.Status {
		case "succeeded":
			return stored
		case "failed":
			t.Fatalf("the live translation run failed: %v", stored.ErrorCode)
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatal("the live translation run did not finish in time")
	return liveRunDTO{}
}

func liveInvoke(t *testing.T, local *core.Core, request gateway.Request) json.RawMessage {
	t.Helper()
	encoded, err := json.Marshal(request)
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	response := local.InvokeJSON(context.Background(), encoded, request.RequestID)
	if response.Error != nil {
		t.Fatalf("invoke %s error = %+v", request.Capability, response.Error)
	}
	return response.Data
}

func decodeLive(t *testing.T, data json.RawMessage, dst any) {
	t.Helper()
	if err := json.Unmarshal(data, dst); err != nil {
		t.Fatalf("decode %s: %v", data, err)
	}
}
