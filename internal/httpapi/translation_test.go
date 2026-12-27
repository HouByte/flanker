package httpapi_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func TestCreateTranslationRunIsAcceptedAndReplayable(t *testing.T) {
	harness := newTestHarness(t)
	body := map[string]any{
		"segments":    []map[string]any{{"id": "s1", "text": "Install the driver."}},
		"source_lang": "auto",
		"target_lang": "zh-Hans",
	}
	headers := map[string]string{"Idempotency-Key": "translation-request-1", "Content-Type": "application/json; charset=utf-8"}

	status, responseHeaders, payload := harness.request(http.MethodPost, "/flanker/api/v1/translations", fullToken, headers, body)
	if status != http.StatusAccepted {
		t.Fatalf("status = %d, want 202: %s", status, payload)
	}
	location := responseHeaders.Get("Location")
	if location == "" {
		t.Fatal("response must carry the agent run location")
	}
	var run struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	decodeDataEnvelope(t, payload, &run)
	if run.ID == "" {
		t.Fatalf("response must carry the run id: %s", payload)
	}
	if location != "/flanker/api/v1/agent-runs/"+run.ID {
		t.Fatalf("location = %q, want the agent run location", location)
	}
	if run.Status != "queued" && run.Status != "running" && run.Status != "failed" {
		t.Fatalf("status = %q, want a known run status", run.Status)
	}

	replayStatus, _, replayPayload := harness.request(http.MethodPost, "/flanker/api/v1/translations", fullToken, headers, body)
	if replayStatus != http.StatusAccepted {
		t.Fatalf("replay status = %d, want 202: %s", replayStatus, replayPayload)
	}
	var replay struct {
		ID string `json:"id"`
	}
	decodeDataEnvelope(t, replayPayload, &replay)
	if replay.ID != run.ID {
		t.Fatalf("replay run id = %q, want %q", replay.ID, run.ID)
	}
}

func TestCreateTranslationRunRequiresAnIdempotencyKey(t *testing.T) {
	harness := newTestHarness(t)
	body := map[string]any{
		"segments":    []map[string]any{{"id": "s1", "text": "Install the driver."}},
		"source_lang": "auto",
		"target_lang": "zh-Hans",
	}
	status, _, payload := harness.request(
		http.MethodPost,
		"/flanker/api/v1/translations",
		fullToken,
		map[string]string{"Content-Type": "application/json; charset=utf-8"},
		body,
	)
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", status, payload)
	}
	problem := decodeProblem(t, payload)
	if problem["code"] != "idempotency_key_required" {
		t.Fatalf("problem code = %v, want idempotency_key_required", problem["code"])
	}
}

func TestCreateTranslationRunValidatesTheRequest(t *testing.T) {
	harness := newTestHarness(t)
	body := map[string]any{
		"segments":    []map[string]any{{"id": "s1", "text": "Install the driver."}},
		"source_lang": "auto",
		"target_lang": "",
	}
	headers := map[string]string{"Idempotency-Key": "translation-request-2", "Content-Type": "application/json; charset=utf-8"}
	status, _, payload := harness.request(http.MethodPost, "/flanker/api/v1/translations", fullToken, headers, body)
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422: %s", status, payload)
	}
}

func TestCreateTranslationRunRequiresTheAgentRunScope(t *testing.T) {
	harness := newTestHarness(t)
	body := map[string]any{
		"segments":    []map[string]any{{"id": "s1", "text": "Install the driver."}},
		"source_lang": "auto",
		"target_lang": "zh-Hans",
	}
	headers := map[string]string{"Idempotency-Key": "translation-request-3", "Content-Type": "application/json; charset=utf-8"}
	status, _, payload := harness.request(http.MethodPost, "/flanker/api/v1/translations", readToken, headers, body)
	if status != http.StatusForbidden {
		t.Fatalf("status = %d, want 403: %s", status, payload)
	}
}

func TestGetAgentRunReturnsTheQueuedRun(t *testing.T) {
	harness := newTestHarness(t)
	body := map[string]any{
		"segments":    []map[string]any{{"id": "s1", "text": "Install the driver."}},
		"source_lang": "auto",
		"target_lang": "zh-Hans",
	}
	headers := map[string]string{"Idempotency-Key": "translation-request-4", "Content-Type": "application/json; charset=utf-8"}
	status, _, payload := harness.request(http.MethodPost, "/flanker/api/v1/translations", fullToken, headers, body)
	if status != http.StatusAccepted {
		t.Fatalf("status = %d, want 202: %s", status, payload)
	}
	var created struct {
		ID string `json:"id"`
	}
	decodeDataEnvelope(t, payload, &created)

	status, _, payload = harness.request(http.MethodGet, "/flanker/api/v1/agent-runs/"+created.ID, fullToken, nil, nil)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", status, payload)
	}
	var run struct {
		ID       string `json:"id"`
		AgentKey string `json:"agent_key"`
		Status   string `json:"status"`
		Usage    struct {
			TotalTokens int `json:"total_tokens"`
		} `json:"usage"`
	}
	decodeDataEnvelope(t, payload, &run)
	if run.ID != created.ID {
		t.Fatalf("run id = %q, want %q", run.ID, created.ID)
	}
	if run.AgentKey != "translation" {
		t.Fatalf("agent key = %q, want translation", run.AgentKey)
	}
}

func TestGetAgentRunRequiresTheAgentReadScope(t *testing.T) {
	harness := newTestHarness(t)
	status, _, payload := harness.request(
		http.MethodGet,
		"/flanker/api/v1/agent-runs/01J0000000000000000000000A",
		limitedToken,
		nil,
		nil,
	)
	if status != http.StatusForbidden {
		t.Fatalf("status = %d, want 403: %s", status, payload)
	}
}

func TestGetAgentRunRejectsAnUnknownID(t *testing.T) {
	harness := newTestHarness(t)
	status, _, payload := harness.request(
		http.MethodGet,
		"/flanker/api/v1/agent-runs/not-an-id",
		fullToken,
		nil,
		nil,
	)
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", status, payload)
	}
}

func TestQueuedTranslationRunFailsWithoutAConfiguredModel(t *testing.T) {
	harness := newTestHarness(t)
	body := map[string]any{
		"segments":    []map[string]any{{"id": "s1", "text": "Install the driver."}},
		"source_lang": "auto",
		"target_lang": "zh-Hans",
	}
	headers := map[string]string{"Idempotency-Key": "translation-request-5", "Content-Type": "application/json; charset=utf-8"}
	status, _, payload := harness.request(http.MethodPost, "/flanker/api/v1/translations", fullToken, headers, body)
	if status != http.StatusAccepted {
		t.Fatalf("status = %d, want 202: %s", status, payload)
	}
	var created struct {
		ID string `json:"id"`
	}
	decodeDataEnvelope(t, payload, &created)

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		status, _, payload = harness.request(http.MethodGet, "/flanker/api/v1/agent-runs/"+created.ID, fullToken, nil, nil)
		if status != http.StatusOK {
			t.Fatalf("status = %d, want 200: %s", status, payload)
		}
		var run struct {
			Status    string  `json:"status"`
			ErrorCode *string `json:"error_code"`
		}
		decodeDataEnvelope(t, payload, &run)
		if run.Status == "failed" {
			if run.ErrorCode == nil || *run.ErrorCode != "agent_model_unconfigured" {
				t.Fatalf("error code = %v, want agent_model_unconfigured", run.ErrorCode)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the queued translation run did not fail without a configured model")
}

func TestTranslationRequestRejectsUnknownFields(t *testing.T) {
	harness := newTestHarness(t)
	headers := map[string]string{"Idempotency-Key": "translation-request-6", "Content-Type": "application/json; charset=utf-8"}
	status, _, payload := harness.request(
		http.MethodPost,
		"/flanker/api/v1/translations",
		fullToken,
		headers,
		map[string]any{
			"segments":    []map[string]any{{"id": "s1", "text": "Install the driver."}},
			"source_lang": "auto",
			"target_lang": "zh-Hans",
			"provider":    "kimi",
		},
	)
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", status, payload)
	}
}

func TestTranslationRunOutputIsNotAnEmptyDocument(t *testing.T) {
	harness := newTestHarness(t)
	body := map[string]any{
		"segments":    []map[string]any{{"id": "s1", "text": "Install the driver."}},
		"source_lang": "auto",
		"target_lang": "zh-Hans",
	}
	headers := map[string]string{"Idempotency-Key": "translation-request-7", "Content-Type": "application/json; charset=utf-8"}
	status, _, payload := harness.request(http.MethodPost, "/flanker/api/v1/translations", fullToken, headers, body)
	if status != http.StatusAccepted {
		t.Fatalf("status = %d, want 202: %s", status, payload)
	}
	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(payload, &envelope); err != nil {
		t.Fatalf("decode envelope: %v", err)
	}
	if len(envelope.Data) == 0 {
		t.Fatal("the run response must carry the run payload")
	}
}
