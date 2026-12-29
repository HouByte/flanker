package sqlite

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/agent"
	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/portal"
)

func newPortalTestServices(env *testEnv) (*portal.Service, *agent.Service) {
	registry, err := agent.NewRegistry(portal.RuntimeDefinition())
	if err != nil {
		env.t.Fatalf("create portal agent registry: %v", err)
	}
	agents := agent.NewService(NewAgentStore(env.db, env.ids), registry, env.ids, env.clock)
	service := portal.NewService(NewPortalStore(env.db), agents, portal.NewRateLimiter(env.clock), env.ids, env.clock)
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
	if run.SessionID == nil || *run.SessionID != session.ID || run.PromptDigest != publication.PromptSHA256 {
		t.Fatalf("run session/digest = %v/%q", run.SessionID, run.PromptDigest)
	}
	definition, err := service.Resolve(ctx, run)
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if !strings.Contains(definition.SystemPrompt, "回答用中文，先给结论。") ||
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
