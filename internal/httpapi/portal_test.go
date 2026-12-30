package httpapi_test

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/agent"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/portal"
)

func TestPortalNameIsEditableAndNotBrandBound(t *testing.T) {
	h := newTestHarness(t)

	status, headers, body := h.request(http.MethodGet, "/flanker/api/v1/portal-settings", fullToken, nil, nil)
	if status != http.StatusOK || headers.Get("ETag") != `"rev-1"` {
		t.Fatalf("get portal settings status=%d headers=%v body=%s", status, headers, body)
	}
	var initial portal.PortalSettingsDTO
	decodeDataEnvelope(t, body, &initial)
	if initial.PortalName != portal.DefaultPortalName || initial.Revision != 1 {
		t.Fatalf("initial portal settings = %+v", initial)
	}

	status, headers, body = h.request(http.MethodPatch, "/flanker/api/v1/portal-settings", fullToken, map[string]string{
		"Content-Type": "application/json", "If-Match": `"rev-1"`,
	}, map[string]any{"portal_name": "  内部知识门户  "})
	if status != http.StatusOK || headers.Get("ETag") != `"rev-2"` {
		t.Fatalf("patch portal settings status=%d headers=%v body=%s", status, headers, body)
	}
	var updated portal.PortalSettingsDTO
	decodeDataEnvelope(t, body, &updated)
	if updated.PortalName != "内部知识门户" || updated.Revision != 2 {
		t.Fatalf("updated portal settings = %+v", updated)
	}

	status, _, body = h.request(http.MethodGet, "/flanker/portal/api/v1/settings", "", nil, nil)
	if status != http.StatusOK {
		t.Fatalf("public portal settings status=%d body=%s", status, body)
	}
	if strings.Contains(string(body), "revision") {
		t.Fatalf("public portal settings leaked management fields: %s", body)
	}
	var publicSettings portal.PublicPortalSettingsDTO
	decodeDataEnvelope(t, body, &publicSettings)
	if publicSettings.PortalName != "内部知识门户" {
		t.Fatalf("public portal settings = %+v", publicSettings)
	}

	status, _, body = h.request(http.MethodPatch, "/flanker/api/v1/portal-settings", fullToken, map[string]string{
		"Content-Type": "application/json", "If-Match": `"rev-1"`,
	}, map[string]any{"portal_name": "Stale"})
	if status != http.StatusPreconditionFailed || decodeProblem(t, body)["current_revision"] != float64(2) {
		t.Fatalf("stale portal settings patch status=%d body=%s", status, body)
	}

	status, _, _ = h.request(http.MethodPatch, "/flanker/api/v1/portal-settings", limitedToken, map[string]string{
		"Content-Type": "application/json", "If-Match": `"rev-2"`,
	}, map[string]any{"portal_name": "Nope"})
	if status != http.StatusForbidden {
		t.Fatalf("limited portal settings patch status=%d, want 403", status)
	}
}

func TestPortalPublicationAndVisitorFlow(t *testing.T) {
	h := newTestHarness(t)
	bindingID := newTestULID(t)

	status, headers, body := h.request(http.MethodGet, "/portal/", "", nil, nil)
	if status != http.StatusOK || !strings.HasPrefix(headers.Get("Content-Type"), "text/html") || !strings.Contains(string(body), "/portal/assets/portal.js") {
		t.Fatalf("portal index status=%d content-type=%q body=%s", status, headers.Get("Content-Type"), body)
	}
	if strings.Contains(string(body), "Flanker") {
		t.Fatalf("portal index must not expose the product brand: %s", body)
	}
	status, _, body = h.request(http.MethodGet, "/portal/assets/portal.js", "", nil, nil)
	if status != http.StatusOK || !strings.Contains(string(body), "EventSource") ||
		!strings.Contains(string(body), "/flanker/portal/api/v1/settings") ||
		!strings.Contains(string(body), "state.portalName") {
		t.Fatalf("portal script status=%d body=%s", status, body)
	}
	if strings.Contains(string(body), "Flanker 门户") || strings.Contains(string(body), `text: "Flanker"`) {
		t.Fatalf("portal script must not bind the site name to the product brand: %s", body)
	}
	for _, fragment := range []string{"onCompositionstart", "onCompositionend", "compositionEndedAt", "keyCode === 229"} {
		if !strings.Contains(string(body), fragment) {
			t.Fatalf("portal composer is missing IME guard %q", fragment)
		}
	}

	createBody := map[string]any{
		"portal_name":      "产品答疑",
		"portal_desc":      "按产品文档回答问题",
		"slug":             "qa",
		"prompt":           "回答用中文，先给结论。",
		"visibility":       "open",
		"model_binding_id": bindingID,
		"reasoning_effort": "medium",
		"knowledge_dirs":   []string{"~/work/docs"},
		"quick_links":      []map[string]any{{"name": "状态页", "url": "https://status.example.com"}},
	}

	status, _, body = h.request(http.MethodPost, "/flanker/api/v1/portal-publications", fullToken, map[string]string{
		"Content-Type": "application/json",
	}, map[string]any{
		"portal_name": "中文", "slug": "产品答疑", "prompt": "回答", "visibility": "open",
		"model_binding_id": bindingID, "reasoning_effort": "medium",
	})
	if status != http.StatusUnprocessableEntity || !strings.Contains(string(body), "路径不支持中文") {
		t.Fatalf("Chinese slug status=%d body=%s", status, body)
	}

	longPrompt := strings.Repeat("规则\n", 21) + "规则"
	status, _, body = h.request(http.MethodPost, "/flanker/api/v1/portal-publications", fullToken, map[string]string{
		"Content-Type": "application/json",
	}, map[string]any{
		"portal_name": "过长提示词", "slug": "long-prompt", "prompt": longPrompt, "visibility": "open",
		"model_binding_id": bindingID, "reasoning_effort": "medium",
	})
	if status != http.StatusUnprocessableEntity || !strings.Contains(string(body), "21 行") {
		t.Fatalf("long prompt status=%d body=%s", status, body)
	}

	status, headers, body = h.request(http.MethodPost, "/flanker/api/v1/portal-publications", fullToken, map[string]string{
		"Content-Type": "application/json",
	}, createBody)
	if status != http.StatusCreated || headers.Get("ETag") != `"rev-1"` {
		t.Fatalf("create publication status=%d headers=%v body=%s", status, headers, body)
	}
	var publication portal.PublicationDTO
	decodeDataEnvelope(t, body, &publication)
	if publication.ID == "" || publication.Slug != "qa" || publication.PromptSHA256 == "" ||
		publication.ReasoningEffort != "medium" || len(publication.QuickLinks) != 1 {
		t.Fatalf("publication = %+v", publication)
	}
	digest := sha256.Sum256([]byte(createBody["prompt"].(string)))
	if publication.PromptSHA256 != hex.EncodeToString(digest[:]) {
		t.Fatalf("prompt_sha256 = %q, want deterministic prompt digest", publication.PromptSHA256)
	}
	publicationPath := "/flanker/api/v1/portal-publications/" + publication.ID

	status, _, body = h.request(http.MethodPost, "/flanker/api/v1/portal-publications", fullToken, map[string]string{
		"Content-Type": "application/json",
	}, createBody)
	if status != http.StatusConflict {
		t.Fatalf("duplicate slug status=%d body=%s", status, body)
	}
	problem := decodeProblem(t, body)
	if problem["code"] != "conflict" || !strings.Contains(string(body), "slug_conflict") {
		t.Fatalf("duplicate slug problem = %s", body)
	}

	status, _, body = h.request(http.MethodPatch, publicationPath, fullToken, map[string]string{
		"Content-Type": "application/json", "If-Match": `"rev-1"`,
	}, map[string]any{"slug": "qa-new"})
	if status != http.StatusUnprocessableEntity || !strings.Contains(string(body), "路径创建后不可修改") {
		t.Fatalf("immutable slug status=%d body=%s", status, body)
	}
	status, headers, body = h.request(http.MethodPatch, publicationPath, fullToken, map[string]string{
		"Content-Type": "application/json", "If-Match": `"rev-1"`,
	}, map[string]any{"portal_name": "产品答疑 Pro"})
	if status != http.StatusOK || headers.Get("ETag") != `"rev-2"` {
		t.Fatalf("patch publication status=%d headers=%v body=%s", status, headers, body)
	}

	status, headers, body = h.request(http.MethodGet, publicationPath, fullToken, nil, nil)
	if status != http.StatusOK || headers.Get("ETag") != `"rev-2"` {
		t.Fatalf("get publication status=%d headers=%v body=%s", status, headers, body)
	}
	status, _, body = h.request(http.MethodGet, "/flanker/api/v1/portal-publications", fullToken, nil, nil)
	var publicationPage portal.PublicationPageDTO
	decodeDataEnvelope(t, body, &publicationPage)
	if status != http.StatusOK || len(publicationPage.Items) != 1 || publicationPage.Items[0].ID != publication.ID {
		t.Fatalf("list publications status=%d page=%+v body=%s", status, publicationPage, body)
	}
	status, _, body = h.request(http.MethodPatch, publicationPath, fullToken, map[string]string{
		"Content-Type": "application/json", "If-Match": `"rev-1"`,
	}, map[string]any{"portal_name": "Stale"})
	if status != http.StatusPreconditionFailed || decodeProblem(t, body)["current_revision"] != float64(2) {
		t.Fatalf("stale publication patch status=%d body=%s", status, body)
	}

	status, _, body = h.request(http.MethodGet, "/flanker/portal/api/v1/agents", "", nil, nil)
	if status != http.StatusOK {
		t.Fatalf("list public agents status=%d body=%s", status, body)
	}
	if strings.Contains(string(body), "prompt_sha256") || strings.Contains(string(body), "model_binding_id") || strings.Contains(string(body), "回答用中文") {
		t.Fatalf("public agent list leaked management fields: %s", body)
	}
	var publicAgents portal.PublicAgentListDTO
	decodeDataEnvelope(t, body, &publicAgents)
	if len(publicAgents.Items) != 1 || publicAgents.Items[0].Slug != "qa" || publicAgents.Items[0].Name != "产品答疑 Pro" {
		t.Fatalf("public agents = %+v", publicAgents)
	}

	status, _, body = h.request(http.MethodGet, "/portal/qa/", "", nil, nil)
	if status != http.StatusOK || !strings.Contains(string(body), `id="app"`) {
		t.Fatalf("agent page status=%d body=%s", status, body)
	}

	status, headers, body = h.request(http.MethodPost, "/flanker/portal/api/v1/agents/qa/sessions", "", nil, nil)
	if status != http.StatusCreated {
		t.Fatalf("create session status=%d body=%s", status, body)
	}
	cookie := visitorCookie(t, headers)
	if !strings.Contains(headers.Get("Set-Cookie"), "Path=/flanker/portal") ||
		!strings.Contains(headers.Get("Set-Cookie"), "HttpOnly") ||
		!strings.Contains(headers.Get("Set-Cookie"), "SameSite=Lax") {
		t.Fatalf("visitor cookie attributes = %q", headers.Get("Set-Cookie"))
	}
	var session portal.SessionDTO
	decodeDataEnvelope(t, body, &session)
	if session.ID == "" || session.AgentSlug != "qa" {
		t.Fatalf("created session = %+v", session)
	}
	cookieHeader := map[string]string{"Cookie": "flanker_visitor=" + cookie}

	status, _, body = h.request(http.MethodGet, "/flanker/portal/api/v1/sessions", "", nil, nil)
	var anonymousPage portal.SessionPageDTO
	decodeDataEnvelope(t, body, &anonymousPage)
	if status != http.StatusOK || len(anonymousPage.Items) != 0 {
		t.Fatalf("anonymous sessions status=%d page=%+v body=%s", status, anonymousPage, body)
	}
	status, _, body = h.request(http.MethodGet, "/flanker/portal/api/v1/sessions", "", cookieHeader, nil)
	var ownPage portal.SessionPageDTO
	decodeDataEnvelope(t, body, &ownPage)
	if status != http.StatusOK || len(ownPage.Items) != 1 || ownPage.Items[0].ID != session.ID {
		t.Fatalf("owned sessions status=%d page=%+v body=%s", status, ownPage, body)
	}

	status, _, body = h.request(http.MethodPost, "/flanker/portal/api/v1/sessions/"+session.ID+"/messages", "", portalJSONHeaders(cookie), map[string]any{
		"message": "分页上限是多少？",
	})
	if status != http.StatusAccepted {
		t.Fatalf("ask status=%d body=%s", status, body)
	}
	var first portal.MessageResultDTO
	decodeDataEnvelope(t, body, &first)
	if first.RunID == "" || first.Session.Title != "分页上限是多少？" || len(first.Session.Messages) != 2 {
		t.Fatalf("first message result = %+v", first)
	}
	run, err := h.core.AgentService().Get(context.Background(), platform.ID(first.RunID))
	if err != nil {
		t.Fatalf("load queued run: %v", err)
	}
	sessionPlatformID, err := platform.ParseID(session.ID)
	if err != nil {
		t.Fatalf("parse session ID: %v", err)
	}
	var runSnapshot portal.RunSnapshot
	if err := json.Unmarshal(run.Input, &runSnapshot); err != nil {
		t.Fatalf("decode portal run snapshot: %v", err)
	}
	if run.SessionID == nil || *run.SessionID != sessionPlatformID ||
		run.PromptDigest != runSnapshot.SystemPromptSHA256 ||
		runSnapshot.SystemPromptSHA256 == publication.PromptSHA256 ||
		runSnapshot.PromptTemplateVersion != 1 {
		t.Fatalf("queued run snapshot = %v/%+v", run.SessionID, runSnapshot)
	}
	terminal := waitForPortalRunTerminal(t, h, platform.ID(first.RunID))
	if terminal.ErrorCode == nil || *terminal.ErrorCode == agent.ErrorCodeUnknownAgent {
		t.Fatalf("portal run did not resolve its snapshot definition: %+v", terminal)
	}

	// Open the session stream and verify live updates after a second question.
	sseCtx, cancelSSE := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelSSE()
	req, err := http.NewRequestWithContext(sseCtx, http.MethodGet, h.server.URL+"/flanker/portal/api/v1/sessions/"+session.ID+"/events", nil)
	if err != nil {
		t.Fatalf("build SSE request: %v", err)
	}
	req.Header.Set("Cookie", "flanker_visitor="+cookie)
	req.Header.Set("Accept", "text/event-stream")
	sseResp, err := h.server.Client().Do(req)
	if err != nil {
		t.Fatalf("open SSE: %v", err)
	}
	defer sseResp.Body.Close()
	if sseResp.StatusCode != http.StatusOK || !strings.HasPrefix(sseResp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("SSE response status=%d content-type=%q", sseResp.StatusCode, sseResp.Header.Get("Content-Type"))
	}
	reader := bufio.NewReader(sseResp.Body)
	if event, data := readPortalSSEEvent(t, reader); event != "session.updated" || !strings.Contains(data, session.ID) {
		t.Fatalf("initial SSE event=%q data=%s", event, data)
	}
	status, _, body = h.request(http.MethodPost, "/flanker/portal/api/v1/sessions/"+session.ID+"/messages", "", portalJSONHeaders(cookie), map[string]any{
		"message": "那旧版本呢？",
	})
	if status != http.StatusAccepted {
		t.Fatalf("second ask status=%d body=%s", status, body)
	}
	if event, data := readPortalSSEEvent(t, reader); event != "session.updated" || !strings.Contains(data, "那旧版本呢？") {
		t.Fatalf("live SSE event=%q data=%s", event, data)
	}

	status, headers, body = h.request(http.MethodDelete, publicationPath, fullToken, map[string]string{
		"If-Match": `"rev-2"`,
	}, nil)
	if status != http.StatusNoContent || headers.Get("ETag") != `"rev-3"` {
		t.Fatalf("delete publication status=%d headers=%v body=%s", status, headers, body)
	}
	status, _, _ = h.request(http.MethodGet, "/portal/qa/", "", nil, nil)
	if status != http.StatusNotFound {
		t.Fatalf("deleted agent page status=%d, want 404", status)
	}
	status, _, body = h.request(http.MethodGet, "/flanker/portal/api/v1/sessions", "", cookieHeader, nil)
	var retained portal.SessionPageDTO
	decodeDataEnvelope(t, body, &retained)
	if status != http.StatusOK || len(retained.Items) != 1 || retained.Items[0].ID != session.ID {
		t.Fatalf("retained session after deletion status=%d page=%+v body=%s", status, retained, body)
	}
	status, _, body = h.request(http.MethodGet, "/flanker/portal/api/v1/sessions/"+session.ID, "", cookieHeader, nil)
	var history portal.SessionDetailDTO
	decodeDataEnvelope(t, body, &history)
	if status != http.StatusOK || len(history.Messages) == 0 {
		t.Fatalf("historical session replay status=%d body=%s", status, body)
	}
}

func TestPortalPublicationAllowsEmptyUserPrompt(t *testing.T) {
	h := newTestHarness(t)
	status, _, body := h.request(http.MethodPost, "/flanker/api/v1/portal-publications", fullToken, map[string]string{
		"Content-Type": "application/json",
	}, map[string]any{
		"portal_name": "默认规则", "slug": "default-rules", "visibility": "open",
		"model_binding_id": newTestULID(t), "reasoning_effort": "medium",
	})
	if status != http.StatusCreated {
		t.Fatalf("create empty-prompt publication status=%d body=%s", status, body)
	}
	var publication portal.PublicationDTO
	decodeDataEnvelope(t, body, &publication)
	emptySum := sha256.Sum256(nil)
	if publication.Prompt != "" || publication.PromptSHA256 != hex.EncodeToString(emptySum[:]) {
		t.Fatalf("empty prompt publication = %+v", publication)
	}
}

func TestPortalAdminQuestionsListAndReplay(t *testing.T) {
	h := newTestHarness(t)
	bindingID := newTestULID(t)
	status, _, body := h.request(http.MethodPost, "/flanker/api/v1/portal-publications", fullToken, map[string]string{
		"Content-Type": "application/json",
	}, map[string]any{
		"portal_name": "产品答疑", "portal_desc": "回答产品问题", "slug": "admin-qa",
		"prompt": "回答用中文", "visibility": "open", "model_binding_id": bindingID,
		"reasoning_effort": "medium",
	})
	if status != http.StatusCreated {
		t.Fatalf("create publication status=%d body=%s", status, body)
	}
	var publication portal.PublicationDTO
	decodeDataEnvelope(t, body, &publication)

	status, headers, body := h.request(http.MethodPost, "/flanker/portal/api/v1/agents/admin-qa/sessions", "", nil, nil)
	if status != http.StatusCreated {
		t.Fatalf("create session status=%d body=%s", status, body)
	}
	var session portal.SessionDTO
	decodeDataEnvelope(t, body, &session)
	cookie := visitorCookie(t, headers)

	status, _, body = h.request(http.MethodPost, "/flanker/portal/api/v1/sessions/"+session.ID+"/messages", "", portalJSONHeaders(cookie), map[string]any{
		"message": "第一个问题",
	})
	if status != http.StatusAccepted {
		t.Fatalf("first ask status=%d body=%s", status, body)
	}
	var first portal.MessageResultDTO
	decodeDataEnvelope(t, body, &first)
	waitForPortalRunTerminal(t, h, platform.ID(first.RunID))

	firstRunID := platform.ID(first.RunID)
	if _, err := h.core.AgentService().AppendStep(context.Background(), agent.Step{
		RunID: firstRunID, SequenceNo: 1, Kind: agent.StepKindToolCall,
		Payload: []byte(`{"tool_calls":[{"id":"call-1","function":{"name":"todo.create"}}]}`),
	}); err != nil {
		t.Fatalf("append tool call step: %v", err)
	}
	if _, err := h.core.AgentService().AppendStep(context.Background(), agent.Step{
		RunID: firstRunID, SequenceNo: 2, Kind: agent.StepKindToolResult,
		Payload: []byte(`{"tool_call_id":"call-1","content":"{\"status\":\"error\",\"code\":\"permission_denied\",\"message\":\"capability denied\"}"}`),
	}); err != nil {
		t.Fatalf("append tool result step: %v", err)
	}

	status, _, body = h.request(http.MethodPost, "/flanker/portal/api/v1/sessions/"+session.ID+"/messages", "", portalJSONHeaders(cookie), map[string]any{
		"message": "第二个问题",
	})
	if status != http.StatusAccepted {
		t.Fatalf("second ask status=%d body=%s", status, body)
	}
	var second portal.MessageResultDTO
	decodeDataEnvelope(t, body, &second)

	status, _, body = h.request(http.MethodGet, "/flanker/api/v1/portal-questions?publication_id="+publication.ID, fullToken, nil, nil)
	if status != http.StatusOK {
		t.Fatalf("list questions status=%d body=%s", status, body)
	}
	var page portal.QuestionPageDTO
	decodeDataEnvelope(t, body, &page)
	if len(page.Items) != 1 || page.Items[0].ID != session.ID || page.Items[0].Question != "第二个问题" ||
		page.Items[0].QuestionCount != 2 || page.Items[0].LatestRunID != second.RunID {
		t.Fatalf("question page = %+v", page)
	}
	if page.Items[0].PublicationID == nil || *page.Items[0].PublicationID != publication.ID {
		t.Fatalf("question publication = %+v", page.Items[0])
	}

	status, _, body = h.request(http.MethodGet, "/flanker/api/v1/portal-questions/"+session.ID, fullToken, nil, nil)
	if status != http.StatusOK {
		t.Fatalf("get question status=%d body=%s", status, body)
	}
	if strings.Contains(string(body), "visitor_key") || strings.Contains(string(body), "prompt_text") {
		t.Fatalf("question detail leaked internal fields: %s", body)
	}
	var detail portal.QuestionDetailDTO
	decodeDataEnvelope(t, body, &detail)
	if len(detail.Messages) != 4 || len(detail.Steps) != 2 {
		t.Fatalf("question detail = %+v", detail)
	}
	if detail.Steps[1].Label != "工具结果 · todo.create" || detail.Steps[1].ErrorCode == nil ||
		*detail.Steps[1].ErrorCode != "permission_denied" || detail.Steps[1].Content != "capability denied" {
		t.Fatalf("question replay step = %+v", detail.Steps[1])
	}

	status, _, _ = h.request(http.MethodGet, "/flanker/api/v1/portal-questions", limitedToken, nil, nil)
	if status != http.StatusForbidden {
		t.Fatalf("limited question list status=%d, want 403", status)
	}
	status, _, _ = h.request(http.MethodGet, "/flanker/api/v1/portal-questions/not-a-ulid", fullToken, nil, nil)
	if status != http.StatusBadRequest {
		t.Fatalf("invalid question ID status=%d, want 400", status)
	}
}

func TestPortalMessageRateLimitReturns429(t *testing.T) {
	h := newTestHarness(t)
	bindingID := newTestULID(t)
	status, _, body := h.request(http.MethodPost, "/flanker/api/v1/portal-publications", fullToken, map[string]string{
		"Content-Type": "application/json",
	}, map[string]any{
		"portal_name": "限流测试", "slug": "rate-limit", "prompt": "回答", "visibility": "open",
		"model_binding_id": bindingID, "reasoning_effort": "low",
	})
	if status != http.StatusCreated {
		t.Fatalf("create rate-limit publication status=%d body=%s", status, body)
	}
	status, headers, body := h.request(http.MethodPost, "/flanker/portal/api/v1/agents/rate-limit/sessions", "", nil, nil)
	if status != http.StatusCreated {
		t.Fatalf("create rate-limit session status=%d body=%s", status, body)
	}
	var session portal.SessionDTO
	decodeDataEnvelope(t, body, &session)
	cookie := visitorCookie(t, headers)
	var lastStatus int
	var lastHeaders http.Header
	var lastBody []byte
	for i := 0; i < 6; i++ {
		lastStatus, lastHeaders, lastBody = h.request(http.MethodPost, "/flanker/portal/api/v1/sessions/"+session.ID+"/messages", "", portalJSONHeaders(cookie), map[string]any{
			"message": "问题 " + string(rune('1'+i)),
		})
		if lastStatus == http.StatusAccepted {
			continue
		}
		break
	}
	if lastStatus != http.StatusTooManyRequests || lastHeaders.Get("Retry-After") == "" {
		t.Fatalf("rate limit status=%d headers=%v body=%s", lastStatus, lastHeaders, lastBody)
	}
	if code := decodeProblem(t, lastBody)["code"]; code != "rate_limited" {
		t.Fatalf("rate limit problem code = %v body=%s", code, lastBody)
	}
}

func newTestULID(t *testing.T) string {
	t.Helper()
	id, err := platform.NewULIDGenerator().NewID()
	if err != nil {
		t.Fatalf("generate ULID: %v", err)
	}
	return id.String()
}

func portalJSONHeaders(cookie string) map[string]string {
	return map[string]string{
		"Content-Type": "application/json",
		"Cookie":       "flanker_visitor=" + cookie,
	}
}

func visitorCookie(t *testing.T, headers http.Header) string {
	t.Helper()
	response := &http.Response{Header: headers}
	for _, cookie := range response.Cookies() {
		if cookie.Name == "flanker_visitor" {
			return cookie.Value
		}
	}
	t.Fatalf("Set-Cookie headers = %v, want flanker_visitor", headers.Values("Set-Cookie"))
	return ""
}

func waitForPortalRunTerminal(t *testing.T, h *testHarness, runID platform.ID) agent.Run {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		run, err := h.core.AgentService().Get(context.Background(), runID)
		if err != nil {
			t.Fatalf("get portal run: %v", err)
		}
		if run.Status.Terminal() {
			return run
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("portal run %s did not reach a terminal state", runID)
	return agent.Run{}
}

func readPortalSSEEvent(t *testing.T, reader *bufio.Reader) (string, string) {
	t.Helper()
	var eventName string
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read portal SSE: %v", err)
		}
		line = strings.TrimRight(line, "\r\n")
		switch {
		case strings.HasPrefix(line, "event: "):
			eventName = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			return eventName, strings.TrimPrefix(line, "data: ")
		}
	}
}
