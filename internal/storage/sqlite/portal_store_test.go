package sqlite

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/agent"
	agentprompt "github.com/HouByte/flanker/internal/agent/prompt"
	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/portal"
	promptassets "github.com/HouByte/flanker/prompts"
)

func newPortalTestServices(env *testEnv) (*portal.Service, *agent.Service) {
	promptRegistry, err := agentprompt.Load(promptassets.FS(), "agents")
	if err != nil {
		env.t.Fatalf("load prompt registry: %v", err)
	}
	portalBundle, ok := promptRegistry.ActiveBundle(portal.RuntimeAgentKey)
	if !ok {
		env.t.Fatal("portal prompt bundle is missing")
	}
	portalDefinition, err := portal.RuntimeDefinition(portalBundle)
	if err != nil {
		env.t.Fatalf("build portal agent definition: %v", err)
	}
	registry, err := agent.NewRegistry(portalDefinition)
	if err != nil {
		env.t.Fatalf("create portal agent registry: %v", err)
	}
	agents := agent.NewService(NewAgentStore(env.db, env.ids), registry, env.ids, env.clock)
	service := portal.NewService(
		NewPortalStore(env.db),
		agents,
		portal.NewRateLimiter(env.clock),
		env.ids,
		env.clock,
		promptRegistry,
	)
	return service, agents
}

func TestPortalPublicationSessionAndHistory(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	service, agents := newPortalTestServices(env)
	bindingID := env.mustID()

	publication, err := service.CreatePublication(ctx, portal.CreatePublicationInput{
		PortalName:      "产品答疑",
		PortalDesc:      "回答产品与接口问题",
		Slug:            "qa",
		Prompt:          "回答用中文，先给结论。",
		Visibility:      portal.VisibilityOpen,
		ModelBindingID:  bindingID.String(),
		ReasoningEffort: "high",
		KnowledgeDirs:   []string{"~/work/docs"},
		QuickLinks:      []portal.QuickLink{{Name: "状态页", URL: "https://status.example.com"}},
	})
	if err != nil {
		t.Fatalf("CreatePublication() error = %v", err)
	}
	if publication.PromptSHA256 == "" || publication.Revision != 1 || publication.Status != portal.PublicationStatusPublished {
		t.Fatalf("publication = %+v", publication)
	}
	if _, err := service.CreatePublication(ctx, portal.CreatePublicationInput{
		PortalName: "重复", Slug: "qa", Prompt: "回答", Visibility: portal.VisibilityOpen,
		ModelBindingID: bindingID.String(), ReasoningEffort: "medium",
	}); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("duplicate slug error = %v, want conflict", err)
	}

	sameSlug := "qa"
	if _, err := service.UpdatePublication(ctx, portal.UpdatePublicationInput{
		PublicationID: publication.ID, ExpectedRevision: 1, Slug: &sameSlug,
	}); err != nil {
		t.Fatalf("same slug update rejected: %v", err)
	}
	changedSlug := "qa-2"
	current, err := service.GetPublication(ctx, publication.ID)
	if err != nil {
		t.Fatalf("GetPublication() error = %v", err)
	}
	if _, err := service.UpdatePublication(ctx, portal.UpdatePublicationInput{
		PublicationID: publication.ID, ExpectedRevision: current.Revision, Slug: &changedSlug,
	}); err == nil || !strings.Contains(err.Error(), "路径创建后不可修改") {
		t.Fatalf("immutable slug update error = %v", err)
	}

	secret := []byte("0123456789abcdef0123456789abcdef")
	visitorID, _ := portal.NewVisitorID()
	keyOne := portal.DeriveVisitorKey(secret, visitorID, "127.0.0.1", "Chrome/131")
	keyTwo := portal.DeriveVisitorKey(secret, visitorID, "192.168.1.4", "Firefox/131")
	session, err := service.CreateSession(ctx, portal.CreateSessionInput{
		Slug: "qa", VisitorKey: keyOne, VisitorIP: "127.0.0.1", LocalAccess: true,
	})
	if err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}
	if _, err := service.GetSession(ctx, session.ID, keyTwo); !errors.Is(err, platform.ErrNotFound) {
		t.Fatalf("foreign session read error = %v, want not found", err)
	}

	first, err := service.SubmitMessage(ctx, env.principal, portal.SubmitMessageInput{
		SessionID: session.ID, VisitorKey: keyOne, Message: "  分页上限是多少？  ", RequestID: "req-portal-1",
	})
	if err != nil {
		t.Fatalf("SubmitMessage(first) error = %v", err)
	}
	if first.Session.Title != "分页上限是多少？" || len(first.Session.Messages) != 2 {
		t.Fatalf("first message result = %+v", first)
	}
	run, err := agents.Get(ctx, platform.ID(first.RunID))
	if err != nil {
		t.Fatalf("Get(first run) error = %v", err)
	}
	var runSnapshot portal.RunSnapshot
	if err := json.Unmarshal(run.Input, &runSnapshot); err != nil {
		t.Fatalf("decode run snapshot: %v", err)
	}
	if run.SessionID == nil || *run.SessionID != session.ID ||
		run.PromptDigest != runSnapshot.SystemPromptSHA256 ||
		runSnapshot.SystemPromptSHA256 == publication.PromptSHA256 ||
		runSnapshot.PromptTemplateVersion != 1 {
		t.Fatalf("run session/prompt snapshot = %v/%+v", run.SessionID, runSnapshot)
	}
	definition, err := service.Resolve(ctx, run)
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if !strings.Contains(definition.SystemPrompt, "回答用中文，先给结论。") ||
		!strings.Contains(definition.SystemPrompt, "User rules (higher priority)") ||
		!strings.Contains(definition.SystemPrompt, "Default behavior") ||
		definition.ModelPolicy.ReasoningEffort != "high" ||
		!strings.Contains(definition.SystemPrompt, "explore") ||
		len(definition.ToolAllowlist) != 1 || definition.ToolAllowlist[0] != "explore" ||
		len(definition.ResourceRoots) != 1 || definition.ResourceRoots[0] != "~/work/docs" {
		t.Fatalf("resolved definition = %+v", definition)
	}

	claimToken := "claim-portal-1"
	claimed, ok, err := agents.Claim(ctx, claimToken)
	if err != nil || !ok || claimed.ID != run.ID {
		t.Fatalf("Claim() = %+v, %v, %v", claimed, ok, err)
	}
	answer := json.RawMessage(`{"answer":"上限是 100 条。"}`)
	event, err := outbox.NewEvent(
		env.mustID(), outbox.TopicAgentRunSucceeded, outbox.AggregateAgentRun, run.ID.String(),
		outbox.AgentRunEventPayload{RunID: run.ID.String(), AgentKey: run.AgentKey, SessionID: session.ID.String(), Status: string(agent.StatusSucceeded), Revision: run.Revision.Next()},
		env.clock.Now(),
	)
	if err != nil {
		t.Fatalf("build completion event: %v", err)
	}
	if _, err := agents.Succeed(ctx, agent.CompleteRunParams{
		RunID: run.ID, ClaimToken: claimToken, Status: agent.StatusSucceeded,
		Output: answer, ModelBindingID: run.ModelBindingID, Event: event, Now: env.clock.Now(),
	}); err != nil {
		t.Fatalf("Succeed() error = %v", err)
	}

	second, err := service.SubmitMessage(ctx, env.principal, portal.SubmitMessageInput{
		SessionID: session.ID, VisitorKey: keyOne, Message: "那旧版呢？", RequestID: "req-portal-2",
	})
	if err != nil {
		t.Fatalf("SubmitMessage(second) error = %v", err)
	}
	secondRun, err := agents.Get(ctx, platform.ID(second.RunID))
	if err != nil {
		t.Fatalf("Get(second run) error = %v", err)
	}
	var snapshot portal.RunSnapshot
	if err := json.Unmarshal(secondRun.Input, &snapshot); err != nil {
		t.Fatalf("decode second snapshot: %v", err)
	}
	if len(snapshot.History) != 2 || snapshot.History[0].Content != "分页上限是多少？" || snapshot.History[1].Content != "上限是 100 条。" {
		t.Fatalf("second run history = %+v", snapshot.History)
	}

	current, _ = service.GetPublication(ctx, publication.ID)
	if _, err := service.DeletePublication(ctx, publication.ID, current.Revision); err != nil {
		t.Fatalf("DeletePublication() error = %v", err)
	}
	if _, err := service.GetPublicPublication(ctx, "qa", true); !errors.Is(err, platform.ErrNotFound) {
		t.Fatalf("deleted publication lookup error = %v, want not found", err)
	}
	history, err := service.GetSession(ctx, session.ID, keyOne)
	if err != nil || len(history.Messages) != 4 {
		t.Fatalf("historical session after deletion = %+v, %v", history, err)
	}

	local, err := service.CreatePublication(ctx, portal.CreatePublicationInput{
		PortalName: "仅本机", Slug: "local-only", Prompt: "回答", Visibility: portal.VisibilityLocal,
		ModelBindingID: bindingID.String(), ReasoningEffort: "low",
	})
	if err != nil {
		t.Fatalf("create local publication: %v", err)
	}
	page, err := service.ListPublications(ctx, portal.ListPublicationsInput{PublicOnly: true, LocalAccess: false})
	if err != nil {
		t.Fatalf("ListPublications(public external) error = %v", err)
	}
	for _, item := range page.Items {
		if item.ID == local.ID {
			t.Fatal("local-only publication leaked to an external visitor")
		}
	}
	if _, err := service.GetPublicPublication(ctx, "local-only", false); !errors.Is(err, platform.ErrNotFound) {
		t.Fatalf("external local publication lookup error = %v, want not found", err)
	}
}

func TestPortalSessionPaginationCursor(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	service, _ := newPortalTestServices(env)
	bindingID := env.mustID()
	if _, err := service.CreatePublication(ctx, portal.CreatePublicationInput{
		PortalName: "问答", Slug: "qa", Prompt: "回答", Visibility: portal.VisibilityOpen,
		ModelBindingID: bindingID.String(), ReasoningEffort: "medium",
	}); err != nil {
		t.Fatalf("CreatePublication() error = %v", err)
	}
	secret := []byte("0123456789abcdef0123456789abcdef")
	visitorID, _ := portal.NewVisitorID()
	key := portal.DeriveVisitorKey(secret, visitorID, "127.0.0.1", "Chrome/131")
	for i := 0; i < 3; i++ {
		env.clock.Advance(time.Second)
		if _, err := service.CreateSession(ctx, portal.CreateSessionInput{Slug: "qa", VisitorKey: key, VisitorIP: "127.0.0.1", LocalAccess: true}); err != nil {
			t.Fatalf("CreateSession(%d) error = %v", i, err)
		}
	}
	page, err := service.ListSessions(ctx, portal.ListSessionsInput{VisitorKey: key, Limit: 2})
	if err != nil {
		t.Fatalf("ListSessions(first) error = %v", err)
	}
	if len(page.Items) != 2 || !page.HasMore || page.NextCursor == "" {
		t.Fatalf("first session page = %+v", page)
	}
	next, err := service.ListSessions(ctx, portal.ListSessionsInput{VisitorKey: key, Limit: 2, Cursor: page.NextCursor})
	if err != nil {
		t.Fatalf("ListSessions(next) error = %v", err)
	}
	if len(next.Items) != 1 || next.HasMore || next.Items[0].ID == page.Items[0].ID || next.Items[0].ID == page.Items[1].ID {
		t.Fatalf("next session page = %+v", next)
	}
}

func TestPortalQuestionManagementReadModel(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	service, agents := newPortalTestServices(env)
	bindingID := env.mustID()
	for _, item := range []struct {
		slug string
		name string
	}{
		{slug: "qa", name: "产品答疑"},
		{slug: "docs", name: "资料助手"},
	} {
		if _, err := service.CreatePublication(ctx, portal.CreatePublicationInput{
			PortalName: item.name, Slug: item.slug, Prompt: "回答", Visibility: portal.VisibilityOpen,
			ModelBindingID: bindingID.String(), ReasoningEffort: "medium",
		}); err != nil {
			t.Fatalf("CreatePublication(%s) error = %v", item.slug, err)
		}
	}
	secret := []byte("0123456789abcdef0123456789abcdef")
	visitorID, _ := portal.NewVisitorID()
	key := portal.DeriveVisitorKey(secret, visitorID, "127.0.0.1", "Chrome/131")
	sessionA, err := service.CreateSession(ctx, portal.CreateSessionInput{
		Slug: "qa", VisitorKey: key, VisitorIP: "127.0.0.1", LocalAccess: true,
	})
	if err != nil {
		t.Fatalf("CreateSession(a) error = %v", err)
	}
	first, err := service.SubmitMessage(ctx, env.principal, portal.SubmitMessageInput{
		SessionID: sessionA.ID, VisitorKey: key, Message: "第一个问题", RequestID: "req-admin-1",
	})
	if err != nil {
		t.Fatalf("SubmitMessage(first) error = %v", err)
	}
	firstRunID := platform.ID(first.RunID)
	if _, err := agents.AppendStep(ctx, agent.Step{
		RunID: firstRunID, SequenceNo: 1, Kind: agent.StepKindToolCall,
		Payload: json.RawMessage(`{"tool_calls":[{"id":"call-1","function":{"name":"todo.create"}}]}`),
	}); err != nil {
		t.Fatalf("AppendStep(tool call) error = %v", err)
	}
	if _, err := agents.AppendStep(ctx, agent.Step{
		RunID: firstRunID, SequenceNo: 2, Kind: agent.StepKindToolResult,
		Payload: json.RawMessage(`{"tool_call_id":"call-1","content":"{\"status\":\"error\",\"code\":\"permission_denied\",\"message\":\"not allowed\"}"}`),
	}); err != nil {
		t.Fatalf("AppendStep(tool result) error = %v", err)
	}
	env.clock.Advance(time.Second)
	second, err := service.SubmitMessage(ctx, env.principal, portal.SubmitMessageInput{
		SessionID: sessionA.ID, VisitorKey: key, Message: "第二个问题", RequestID: "req-admin-2",
	})
	if err != nil {
		t.Fatalf("SubmitMessage(second) error = %v", err)
	}
	env.clock.Advance(time.Second)
	sessionB, err := service.CreateSession(ctx, portal.CreateSessionInput{
		Slug: "docs", VisitorKey: key, VisitorIP: "192.168.1.9", LocalAccess: true,
	})
	if err != nil {
		t.Fatalf("CreateSession(b) error = %v", err)
	}
	if _, err := service.SubmitMessage(ctx, env.principal, portal.SubmitMessageInput{
		SessionID: sessionB.ID, VisitorKey: key, Message: "资料问题", RequestID: "req-admin-3",
	}); err != nil {
		t.Fatalf("SubmitMessage(b) error = %v", err)
	}

	page, err := service.ListQuestions(ctx, portal.ListQuestionsInput{Limit: 1})
	if err != nil {
		t.Fatalf("ListQuestions(first) error = %v", err)
	}
	if len(page.Items) != 1 || !page.HasMore || page.NextCursor == nil {
		t.Fatalf("first question page = %+v", page)
	}
	if page.Items[0].ID != sessionB.ID.String() || page.Items[0].Question != "资料问题" || page.Items[0].QuestionCount != 1 {
		t.Fatalf("first question item = %+v", page.Items[0])
	}
	next, err := service.ListQuestions(ctx, portal.ListQuestionsInput{Limit: 1, Cursor: *page.NextCursor})
	if err != nil {
		t.Fatalf("ListQuestions(next) error = %v", err)
	}
	if len(next.Items) != 1 || next.HasMore || next.Items[0].ID != sessionA.ID.String() {
		t.Fatalf("next question page = %+v", next)
	}
	if next.Items[0].Question != "第二个问题" || next.Items[0].LatestRunID != second.RunID ||
		next.Items[0].QuestionCount != 2 || next.Items[0].Status != string(agent.StatusQueued) {
		t.Fatalf("session A summary = %+v", next.Items[0])
	}

	publication, err := service.GetPublication(ctx, *sessionA.PublicationID)
	if err != nil {
		t.Fatalf("GetPublication(a) error = %v", err)
	}
	filtered, err := service.ListQuestions(ctx, portal.ListQuestionsInput{PublicationID: publication.ID.String()})
	if err != nil {
		t.Fatalf("ListQuestions(filtered) error = %v", err)
	}
	if len(filtered.Items) != 1 || filtered.Items[0].ID != sessionA.ID.String() {
		t.Fatalf("filtered questions = %+v", filtered)
	}

	detail, err := service.GetQuestion(ctx, sessionA.ID)
	if err != nil {
		t.Fatalf("GetQuestion() error = %v", err)
	}
	if detail.ID != sessionA.ID.String() || detail.Question != "第二个问题" || len(detail.Messages) != 4 {
		t.Fatalf("question detail = %+v", detail)
	}
	if len(detail.Steps) != 2 || detail.Steps[0].Label != "工具调用" || detail.Steps[0].Content != "todo.create" {
		t.Fatalf("question steps = %+v", detail.Steps)
	}
	if detail.Steps[1].Label != "工具结果 · todo.create" || detail.Steps[1].ErrorCode == nil ||
		*detail.Steps[1].ErrorCode != "permission_denied" || detail.Steps[1].Content != "not allowed" {
		t.Fatalf("tool result step = %+v", detail.Steps[1])
	}
}

func TestPortalEmptyAndDuplicatePromptsUseBuiltInSystemPrompt(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	service, agents := newPortalTestServices(env)
	bindingID := env.mustID()
	emptyPublication, err := service.CreatePublication(ctx, portal.CreatePublicationInput{
		PortalName: "默认规则", PortalDesc: "不填写用户提示词", Slug: "empty-prompt",
		Prompt: "", Visibility: portal.VisibilityOpen, ModelBindingID: bindingID.String(), ReasoningEffort: "medium",
	})
	if err != nil {
		t.Fatalf("CreatePublication(empty prompt) error = %v", err)
	}
	emptySum := sha256.Sum256(nil)
	if emptyPublication.PromptText != "" || emptyPublication.PromptSHA256 != hex.EncodeToString(emptySum[:]) {
		t.Fatalf("stored empty prompt = %+v", emptyPublication)
	}
	secret := []byte("0123456789abcdef0123456789abcdef")
	visitorID, _ := portal.NewVisitorID()
	key := portal.DeriveVisitorKey(secret, visitorID, "127.0.0.1", "Chrome/131")
	emptySession, err := service.CreateSession(ctx, portal.CreateSessionInput{
		Slug: "empty-prompt", VisitorKey: key, VisitorIP: "127.0.0.1", LocalAccess: true,
	})
	if err != nil {
		t.Fatalf("CreateSession(empty prompt) error = %v", err)
	}
	emptyMessage, err := service.SubmitMessage(ctx, env.principal, portal.SubmitMessageInput{
		SessionID: emptySession.ID, VisitorKey: key, Message: "默认规则是什么？", RequestID: "req-empty-prompt",
	})
	if err != nil {
		t.Fatalf("SubmitMessage(empty prompt) error = %v", err)
	}
	emptyRun, err := agents.Get(ctx, platform.ID(emptyMessage.RunID))
	if err != nil {
		t.Fatalf("Get(empty run) error = %v", err)
	}
	var emptySnapshot portal.RunSnapshot
	if err := json.Unmarshal(emptyRun.Input, &emptySnapshot); err != nil {
		t.Fatalf("decode empty snapshot: %v", err)
	}
	if emptySnapshot.UserPrompt != "" || len(emptySnapshot.SystemPrompt) < 200 ||
		emptyRun.PromptDigest != emptySnapshot.SystemPromptSHA256 ||
		emptySnapshot.PromptTemplateVersion != 1 {
		t.Fatalf("empty prompt snapshot = %+v / digest=%q", emptySnapshot, emptyRun.PromptDigest)
	}

	duplicatePrompt := "- 请用中文回答。\n- 请用中文回答。"
	duplicatePublication, err := service.CreatePublication(ctx, portal.CreatePublicationInput{
		PortalName: "去重测试", Slug: "duplicate-prompt", Prompt: duplicatePrompt,
		Visibility: portal.VisibilityOpen, ModelBindingID: bindingID.String(), ReasoningEffort: "low",
	})
	if err != nil {
		t.Fatalf("CreatePublication(duplicate prompt) error = %v", err)
	}
	if duplicatePublication.PromptText != duplicatePrompt {
		t.Fatalf("stored user prompt was modified: %q", duplicatePublication.PromptText)
	}
	duplicateSession, err := service.CreateSession(ctx, portal.CreateSessionInput{
		Slug: "duplicate-prompt", VisitorKey: key, VisitorIP: "127.0.0.1", LocalAccess: true,
	})
	if err != nil {
		t.Fatalf("CreateSession(duplicate prompt) error = %v", err)
	}
	duplicateMessage, err := service.SubmitMessage(ctx, env.principal, portal.SubmitMessageInput{
		SessionID: duplicateSession.ID, VisitorKey: key, Message: "测试去重", RequestID: "req-duplicate-prompt",
	})
	if err != nil {
		t.Fatalf("SubmitMessage(duplicate prompt) error = %v", err)
	}
	duplicateRun, err := agents.Get(ctx, platform.ID(duplicateMessage.RunID))
	if err != nil {
		t.Fatalf("Get(duplicate run) error = %v", err)
	}
	var duplicateSnapshot portal.RunSnapshot
	if err := json.Unmarshal(duplicateRun.Input, &duplicateSnapshot); err != nil {
		t.Fatalf("decode duplicate snapshot: %v", err)
	}
	if duplicateSnapshot.UserPrompt != duplicatePrompt ||
		strings.Count(duplicateSnapshot.UserPrompt, "请用中文回答。") != 2 ||
		strings.Count(duplicateSnapshot.SystemPrompt, "请用中文回答。") != 1 {
		t.Fatalf("duplicate prompt snapshot = %+v", duplicateSnapshot)
	}
}

func TestPortalSettingsAreEditableWithRevisionLocking(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	service, _ := newPortalTestServices(env)

	initial, err := service.GetPortalSettings(ctx)
	if err != nil {
		t.Fatalf("GetPortalSettings() error = %v", err)
	}
	if initial.PortalName != portal.DefaultPortalName || initial.Revision != 1 {
		t.Fatalf("initial portal settings = %+v", initial)
	}
	env.clock.Advance(time.Second)
	updated, err := service.UpdatePortalSettings(ctx, portal.UpdatePortalSettingsInput{
		PortalName: "  内部知识门户  ", ExpectedRevision: initial.Revision,
	})
	if err != nil {
		t.Fatalf("UpdatePortalSettings() error = %v", err)
	}
	if updated.PortalName != "内部知识门户" || updated.Revision != 2 ||
		updated.CreatedAt != initial.CreatedAt || updated.UpdatedAt.Equal(initial.UpdatedAt) {
		t.Fatalf("updated portal settings = %+v", updated)
	}
	if _, err := service.UpdatePortalSettings(ctx, portal.UpdatePortalSettingsInput{
		PortalName: "过期的修改", ExpectedRevision: initial.Revision,
	}); !errors.Is(err, platform.ErrRevisionConflict) {
		t.Fatalf("stale UpdatePortalSettings() error = %v, want revision conflict", err)
	}
	if _, err := service.UpdatePortalSettings(ctx, portal.UpdatePortalSettingsInput{
		PortalName: "   ", ExpectedRevision: updated.Revision,
	}); err == nil {
		t.Fatal("empty Portal name unexpectedly passed validation")
	}
}
