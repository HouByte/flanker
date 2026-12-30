package portal

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/HouByte/flanker/internal/agent"
	agentprompt "github.com/HouByte/flanker/internal/agent/prompt"
	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/platform"
)

// Service owns publication lifecycle, visitor sessions, and portal run submission.
type Service struct {
	repo    Repository
	agents  *agent.Service
	prompts *agentprompt.Registry
	limiter *RateLimiter
	ids     platform.Generator
	clock   platform.Clock
}

// NewService creates the portal domain service.
func NewService(
	repo Repository,
	agents *agent.Service,
	limiter *RateLimiter,
	ids platform.Generator,
	clock platform.Clock,
	prompts *agentprompt.Registry,
) *Service {
	if ids == nil {
		ids = platform.NewULIDGenerator()
	}
	if clock == nil {
		clock = platform.SystemClock{}
	}
	if limiter == nil {
		limiter = NewRateLimiter(clock)
	}
	return &Service{repo: repo, agents: agents, prompts: prompts, limiter: limiter, ids: ids, clock: clock}
}

// CreatePublicationInput creates one published portal agent.
type CreatePublicationInput struct {
	PortalName      string
	PortalDesc      string
	Slug            string
	Prompt          string
	Visibility      string
	ModelBindingID  string
	ReasoningEffort string
	KnowledgeDirs   []string
	QuickLinks      []QuickLink
}

// UpdatePublicationInput applies a partial publication update.
type UpdatePublicationInput struct {
	PublicationID    platform.ID
	ExpectedRevision platform.Revision
	PortalName       *string
	PortalDesc       *string
	Slug             *string
	Prompt           *string
	Visibility       *string
	ModelBindingID   *string
	ReasoningEffort  *string
	KnowledgeDirs    *[]string
	QuickLinks       *[]QuickLink
}

// ListPublicationsInput selects a management or public publication page.
type ListPublicationsInput struct {
	PublicOnly  bool
	LocalAccess bool
	Limit       int
	Cursor      string
}

// CreateSessionInput creates one visitor session for a published agent.
type CreateSessionInput struct {
	Slug        string
	VisitorKey  string
	VisitorIP   string
	LocalAccess bool
}

// ListSessionsInput selects one visitor's session page.
type ListSessionsInput struct {
	VisitorKey string
	Limit      int
	Cursor     string
}

// UpdatePortalSettingsInput changes the singleton site-level Portal configuration.
type UpdatePortalSettingsInput struct {
	PortalName       string
	ExpectedRevision platform.Revision
}

// ListQuestionsInput selects management Portal conversations.
type ListQuestionsInput struct {
	PublicationID string
	Limit         int
	Cursor        string
}

// SubmitMessageInput queues one visitor question as an agent run.
type SubmitMessageInput struct {
	SessionID  platform.ID
	VisitorKey string
	Message    string
	RequestID  string
}

// PublicationPage is a cursor-paginated publication result.
type PublicationPage struct {
	Items      []Publication
	NextCursor string
	HasMore    bool
}

// SessionPage is a cursor-paginated session result.
type SessionPage struct {
	Items      []Session
	NextCursor string
	HasMore    bool
}

// CreatePublication validates and stores one publication.
func (s *Service) CreatePublication(ctx context.Context, input CreatePublicationInput) (Publication, error) {
	if s == nil || s.repo == nil || s.ids == nil {
		return Publication{}, platform.NewValidation("portal", "unconfigured", "portal service is not configured")
	}
	publication, err := s.preparePublication(input)
	if err != nil {
		return Publication{}, err
	}
	id, err := s.ids.NewID()
	if err != nil {
		return Publication{}, platform.NewValidation("publication_id", "unavailable", "publication ID could not be generated")
	}
	now := platform.NormalizeTime(s.clock.Now())
	publication.ID = id
	publication.Status = PublicationStatusPublished
	publication.Revision = platform.InitialRevision
	publication.CreatedAt = now
	publication.UpdatedAt = now
	return s.repo.CreatePublication(ctx, publication)
}

func (s *Service) preparePublication(input CreatePublicationInput) (Publication, error) {
	if err := ValidateSlug(input.Slug); err != nil {
		return Publication{}, err
	}
	name, err := NormalizePublicationName(input.PortalName)
	if err != nil {
		return Publication{}, err
	}
	desc, err := NormalizePublicationDescription(input.PortalDesc)
	if err != nil {
		return Publication{}, err
	}
	prompt, digest, err := NormalizePrompt(input.Prompt)
	if err != nil {
		return Publication{}, err
	}
	if strings.ContainsRune(prompt, 0) {
		return Publication{}, platform.NewValidation("prompt", "invalid", "规则提示词不能包含 NUL 字符")
	}
	visibility, err := ValidateVisibility(input.Visibility)
	if err != nil {
		return Publication{}, err
	}
	bindingID, err := platform.ParseID(input.ModelBindingID)
	if err != nil {
		return Publication{}, platform.NewValidation("model_binding_id", "invalid", "model_binding_id must be a canonical ULID")
	}
	effort, err := ValidateReasoningEffort(input.ReasoningEffort)
	if err != nil {
		return Publication{}, err
	}
	knowledgeDirs, err := NormalizeKnowledgeDirs(input.KnowledgeDirs)
	if err != nil {
		return Publication{}, err
	}
	quickLinks, err := NormalizeQuickLinks(input.QuickLinks)
	if err != nil {
		return Publication{}, err
	}
	return Publication{
		Slug:            input.Slug,
		PortalName:      name,
		PortalDesc:      desc,
		PromptText:      prompt,
		PromptSHA256:    digest,
		KnowledgeDirs:   knowledgeDirs,
		Visibility:      visibility,
		ModelBindingID:  bindingID,
		ReasoningEffort: effort,
		QuickLinks:      quickLinks,
	}, nil
}

// ListPublications returns active publications in update order.
func (s *Service) ListPublications(ctx context.Context, input ListPublicationsInput) (PublicationPage, error) {
	if s == nil || s.repo == nil {
		return PublicationPage{}, platform.NewValidation("portal", "unconfigured", "portal service is not configured")
	}
	limit, err := normalizeLimit(input.Limit)
	if err != nil {
		return PublicationPage{}, err
	}
	var cursor *publicationCursor
	if strings.TrimSpace(input.Cursor) != "" {
		decoded, err := decodePublicationCursor(input.Cursor)
		if err != nil {
			return PublicationPage{}, err
		}
		cursor = &decoded
	}
	items, err := s.repo.ListPublications(ctx)
	if err != nil {
		return PublicationPage{}, err
	}
	filtered := make([]Publication, 0, len(items))
	for _, item := range items {
		if input.PublicOnly && item.Visibility == VisibilityLocal && !input.LocalAccess {
			continue
		}
		if cursor != nil && !publicationAfterCursor(item, *cursor) {
			continue
		}
		filtered = append(filtered, item)
	}
	page := PublicationPage{Items: filtered}
	if len(filtered) > limit {
		page.Items = filtered[:limit]
		page.HasMore = true
		next, err := encodePublicationCursor(page.Items[len(page.Items)-1])
		if err != nil {
			return PublicationPage{}, fmt.Errorf("encode publication cursor: %w", err)
		}
		page.NextCursor = next
	}
	return page, nil
}

func publicationAfterCursor(item Publication, cursor publicationCursor) bool {
	updated := platform.UnixMillis(item.UpdatedAt)
	if updated != cursor.UpdatedAtMs {
		return updated < cursor.UpdatedAtMs
	}
	return item.ID.String() < cursor.ID
}

// GetPublication returns one active publication by ID.
func (s *Service) GetPublication(ctx context.Context, publicationID platform.ID) (Publication, error) {
	if s == nil || s.repo == nil {
		return Publication{}, platform.NewValidation("portal", "unconfigured", "portal service is not configured")
	}
	if !publicationID.Valid() {
		return Publication{}, platform.NewValidation("publication_id", "invalid", "publication ID must be a canonical ULID")
	}
	return s.repo.GetPublication(ctx, publicationID, false)
}

// GetPublicPublication returns one visitor-visible publication by slug.
func (s *Service) GetPublicPublication(ctx context.Context, slug string, localAccess bool) (Publication, error) {
	if err := ValidateSlug(slug); err != nil {
		return Publication{}, platform.ErrNotFound
	}
	publication, err := s.repo.GetPublicationBySlug(ctx, slug, false)
	if err != nil {
		return Publication{}, err
	}
	if publication.Visibility == VisibilityLocal && !localAccess {
		return Publication{}, platform.ErrNotFound
	}
	return publication, nil
}

// UpdatePublication applies partial changes while enforcing immutability and revisions.
func (s *Service) UpdatePublication(ctx context.Context, input UpdatePublicationInput) (Publication, error) {
	if s == nil || s.repo == nil {
		return Publication{}, platform.NewValidation("portal", "unconfigured", "portal service is not configured")
	}
	if !input.PublicationID.Valid() {
		return Publication{}, platform.NewValidation("publication_id", "invalid", "publication ID must be a canonical ULID")
	}
	if !input.ExpectedRevision.Valid() {
		return Publication{}, platform.NewValidation("expected_revision", "invalid", "expected revision must be at least 1")
	}
	existing, err := s.repo.GetPublication(ctx, input.PublicationID, false)
	if err != nil {
		return Publication{}, err
	}
	if input.Slug != nil {
		if err := ValidateSlug(*input.Slug); err != nil {
			return Publication{}, err
		}
		if *input.Slug != existing.Slug {
			return Publication{}, platform.NewValidation("slug", "immutable", "路径创建后不可修改")
		}
	}
	if input.PortalName != nil {
		value, err := NormalizePublicationName(*input.PortalName)
		if err != nil {
			return Publication{}, err
		}
		existing.PortalName = value
	}
	if input.PortalDesc != nil {
		value, err := NormalizePublicationDescription(*input.PortalDesc)
		if err != nil {
			return Publication{}, err
		}
		existing.PortalDesc = value
	}
	if input.Prompt != nil {
		value, digest, err := NormalizePrompt(*input.Prompt)
		if err != nil {
			return Publication{}, err
		}
		if strings.ContainsRune(value, 0) {
			return Publication{}, platform.NewValidation("prompt", "invalid", "规则提示词不能包含 NUL 字符")
		}
		existing.PromptText = value
		existing.PromptSHA256 = digest
	}
	if input.Visibility != nil {
		value, err := ValidateVisibility(*input.Visibility)
		if err != nil {
			return Publication{}, err
		}
		existing.Visibility = value
	}
	if input.ModelBindingID != nil {
		value, err := platform.ParseID(*input.ModelBindingID)
		if err != nil {
			return Publication{}, platform.NewValidation("model_binding_id", "invalid", "model_binding_id must be a canonical ULID")
		}
		existing.ModelBindingID = value
	}
	if input.ReasoningEffort != nil {
		value, err := ValidateReasoningEffort(*input.ReasoningEffort)
		if err != nil {
			return Publication{}, err
		}
		existing.ReasoningEffort = value
	}
	if input.KnowledgeDirs != nil {
		value, err := NormalizeKnowledgeDirs(*input.KnowledgeDirs)
		if err != nil {
			return Publication{}, err
		}
		existing.KnowledgeDirs = value
	}
	if input.QuickLinks != nil {
		value, err := NormalizeQuickLinks(*input.QuickLinks)
		if err != nil {
			return Publication{}, err
		}
		existing.QuickLinks = value
	}
	existing.Revision = existing.Revision.Next()
	existing.UpdatedAt = platform.NormalizeTime(s.clock.Now())
	return s.repo.UpdatePublication(ctx, input.ExpectedRevision, existing)
}

// DeletePublication soft-deletes one publication and increments its revision.
func (s *Service) DeletePublication(
	ctx context.Context,
	publicationID platform.ID,
	expectedRevision platform.Revision,
) (Publication, error) {
	if s == nil || s.repo == nil {
		return Publication{}, platform.NewValidation("portal", "unconfigured", "portal service is not configured")
	}
	if !publicationID.Valid() {
		return Publication{}, platform.NewValidation("publication_id", "invalid", "publication ID must be a canonical ULID")
	}
	if !expectedRevision.Valid() {
		return Publication{}, platform.NewValidation("expected_revision", "invalid", "expected revision must be at least 1")
	}
	return s.repo.DeletePublication(ctx, publicationID, expectedRevision, platform.NormalizeTime(s.clock.Now()))
}

// GetPortalSettings returns the singleton site-level Portal configuration.
func (s *Service) GetPortalSettings(ctx context.Context) (PortalSettings, error) {
	if s == nil || s.repo == nil {
		return PortalSettings{}, platform.NewValidation("portal", "unconfigured", "portal service is not configured")
	}
	return s.repo.GetPortalSettings(ctx)
}

// UpdatePortalSettings changes the Portal display name with optimistic locking.
func (s *Service) UpdatePortalSettings(
	ctx context.Context,
	input UpdatePortalSettingsInput,
) (PortalSettings, error) {
	if s == nil || s.repo == nil {
		return PortalSettings{}, platform.NewValidation("portal", "unconfigured", "portal service is not configured")
	}
	if !input.ExpectedRevision.Valid() {
		return PortalSettings{}, platform.NewValidation("expected_revision", "invalid", "expected revision must be at least 1")
	}
	name, err := NormalizePublicationName(input.PortalName)
	if err != nil {
		return PortalSettings{}, err
	}
	existing, err := s.repo.GetPortalSettings(ctx)
	if err != nil {
		return PortalSettings{}, err
	}
	if existing.Revision != input.ExpectedRevision {
		return PortalSettings{}, platform.NewRevisionConflict(input.ExpectedRevision, existing.Revision)
	}
	existing.PortalName = name
	existing.Revision = existing.Revision.Next()
	existing.UpdatedAt = platform.NormalizeTime(s.clock.Now())
	return s.repo.UpdatePortalSettings(ctx, input.ExpectedRevision, existing)
}

// CreateSession creates one anonymous visitor session for a public publication.
func (s *Service) CreateSession(ctx context.Context, input CreateSessionInput) (Session, error) {
	if s == nil || s.repo == nil || s.ids == nil {
		return Session{}, platform.NewValidation("portal", "unconfigured", "portal service is not configured")
	}
	if err := validateVisitorKey(input.VisitorKey); err != nil {
		return Session{}, err
	}
	publication, err := s.GetPublicPublication(ctx, input.Slug, input.LocalAccess)
	if err != nil {
		return Session{}, err
	}
	id, err := s.ids.NewID()
	if err != nil {
		return Session{}, platform.NewValidation("session_id", "unavailable", "session ID could not be generated")
	}
	now := platform.NormalizeTime(s.clock.Now())
	visitorKey := input.VisitorKey
	visitorIP := strings.TrimSpace(input.VisitorIP)
	if visitorIP == "" {
		visitorIP = "unknown"
	}
	publicationID := publication.ID
	return s.repo.CreateSession(ctx, Session{
		ID:               id,
		Channel:          ChannelPortal,
		Title:            "",
		PublicationID:    &publicationID,
		AgentSlug:        publication.Slug,
		AgentName:        publication.PortalName,
		AgentDescription: publication.PortalDesc,
		VisitorKey:       &visitorKey,
		VisitorIP:        &visitorIP,
		Status:           SessionStatusActive,
		Revision:         platform.InitialRevision,
		CreatedAt:        now,
		UpdatedAt:        now,
	})
}

// ListSessions returns one visitor's recent portal sessions.
func (s *Service) ListSessions(ctx context.Context, input ListSessionsInput) (SessionPage, error) {
	if s == nil || s.repo == nil {
		return SessionPage{}, platform.NewValidation("portal", "unconfigured", "portal service is not configured")
	}
	if err := validateVisitorKey(input.VisitorKey); err != nil {
		return SessionPage{}, err
	}
	limit, err := normalizeLimit(input.Limit)
	if err != nil {
		return SessionPage{}, err
	}
	var cursor *sessionCursor
	if strings.TrimSpace(input.Cursor) != "" {
		decoded, err := decodeSessionCursor(input.Cursor, input.VisitorKey)
		if err != nil {
			return SessionPage{}, err
		}
		cursor = &decoded
	}
	items, err := s.repo.ListSessionsByVisitor(ctx, input.VisitorKey)
	if err != nil {
		return SessionPage{}, err
	}
	filtered := make([]Session, 0, len(items))
	for _, item := range items {
		if cursor != nil && !sessionAfterCursor(item, *cursor) {
			continue
		}
		filtered = append(filtered, item)
	}
	page := SessionPage{Items: filtered}
	if len(filtered) > limit {
		page.Items = filtered[:limit]
		page.HasMore = true
		next, err := encodeSessionCursor(page.Items[len(page.Items)-1], input.VisitorKey)
		if err != nil {
			return SessionPage{}, fmt.Errorf("encode session cursor: %w", err)
		}
		page.NextCursor = next
	}
	return page, nil
}

func sessionAfterCursor(item Session, cursor sessionCursor) bool {
	updated := platform.UnixMillis(item.UpdatedAt)
	if updated != cursor.UpdatedAtMs {
		return updated < cursor.UpdatedAtMs
	}
	return item.ID.String() < cursor.ID
}

// GetSession returns one visitor-owned session and its messages.
func (s *Service) GetSession(ctx context.Context, sessionID platform.ID, visitorKey string) (SessionDetailDTO, error) {
	if s == nil || s.repo == nil || s.agents == nil {
		return SessionDetailDTO{}, platform.NewValidation("portal", "unconfigured", "portal service is not configured")
	}
	session, err := s.ownedSession(ctx, sessionID, visitorKey)
	if err != nil {
		return SessionDetailDTO{}, err
	}
	runs, err := s.agents.ListBySession(ctx, session.ID)
	if err != nil {
		return SessionDetailDTO{}, err
	}
	return sessionDetailFromRuns(session, runs), nil
}

// ListQuestions returns management summaries of Portal conversations.
func (s *Service) ListQuestions(ctx context.Context, input ListQuestionsInput) (QuestionPageDTO, error) {
	if s == nil || s.repo == nil || s.agents == nil {
		return QuestionPageDTO{}, platform.NewValidation("portal", "unconfigured", "portal service is not configured")
	}
	limit, err := normalizeLimit(input.Limit)
	if err != nil {
		return QuestionPageDTO{}, err
	}
	publicationID, err := parseOptionalPublicationID(input.PublicationID)
	if err != nil {
		return QuestionPageDTO{}, err
	}
	filterKey := ""
	if publicationID != nil {
		filterKey = publicationID.String()
	}
	var cursor *questionCursor
	if strings.TrimSpace(input.Cursor) != "" {
		decoded, err := decodeQuestionCursor(input.Cursor, filterKey)
		if err != nil {
			return QuestionPageDTO{}, err
		}
		cursor = &decoded
	}
	sessions, err := s.repo.ListPortalSessions(ctx, publicationID)
	if err != nil {
		return QuestionPageDTO{}, err
	}
	items := make([]QuestionSummaryDTO, 0, limit)
	var lastIncluded Session
	hasMore := false
	for _, session := range sessions {
		if cursor != nil && !questionAfterCursor(session, *cursor) {
			continue
		}
		runs, err := s.agents.ListBySession(ctx, session.ID)
		if err != nil {
			return QuestionPageDTO{}, err
		}
		if len(runs) == 0 {
			continue
		}
		if len(items) == limit {
			hasMore = true
			break
		}
		items = append(items, questionSummaryFromRuns(session, runs))
		lastIncluded = session
	}
	var next *string
	if hasMore {
		encoded, err := encodeQuestionCursor(lastIncluded, filterKey)
		if err != nil {
			return QuestionPageDTO{}, fmt.Errorf("encode question cursor: %w", err)
		}
		next = &encoded
	}
	return QuestionPageDTO{Items: items, NextCursor: next, HasMore: hasMore}, nil
}

// GetQuestion returns one Portal conversation with its messages and run steps.
func (s *Service) GetQuestion(ctx context.Context, sessionID platform.ID) (QuestionDetailDTO, error) {
	if s == nil || s.repo == nil || s.agents == nil {
		return QuestionDetailDTO{}, platform.NewValidation("portal", "unconfigured", "portal service is not configured")
	}
	if !sessionID.Valid() {
		return QuestionDetailDTO{}, platform.NewValidation("question_id", "invalid", "question ID must be a canonical ULID")
	}
	session, err := s.repo.GetSession(ctx, sessionID, false)
	if err != nil {
		return QuestionDetailDTO{}, err
	}
	if session.Channel != ChannelPortal {
		return QuestionDetailDTO{}, platform.ErrNotFound
	}
	runs, err := s.agents.ListBySession(ctx, session.ID)
	if err != nil {
		return QuestionDetailDTO{}, err
	}
	if len(runs) == 0 {
		return QuestionDetailDTO{}, platform.ErrNotFound
	}
	steps, err := s.questionSteps(ctx, runs)
	if err != nil {
		return QuestionDetailDTO{}, err
	}
	return QuestionDetailDTO{
		QuestionSummaryDTO: questionSummaryFromRuns(session, runs),
		Messages:           sessionDetailFromRuns(session, runs).Messages,
		Steps:              steps,
	}, nil
}

func (s *Service) questionSteps(ctx context.Context, runs []agent.Run) ([]QuestionStepDTO, error) {
	result := make([]QuestionStepDTO, 0)
	for _, run := range runs {
		steps, err := s.agents.ListSteps(ctx, run.ID)
		if err != nil {
			return nil, err
		}
		toolNames := make(map[string]string)
		for _, step := range steps {
			result = append(result, summarizeQuestionStep(step, toolNames))
		}
	}
	return result, nil
}

func questionSummaryFromRuns(session Session, runs []agent.Run) QuestionSummaryDTO {
	latest := runs[len(runs)-1]
	question := strings.TrimSpace(runMessage(latest.Input))
	if question == "" {
		question = session.Title
	}
	var publicationID *string
	if session.PublicationID != nil {
		value := session.PublicationID.String()
		publicationID = &value
	}
	var visitorIP *string
	if session.VisitorIP != nil {
		value := *session.VisitorIP
		visitorIP = &value
	}
	return QuestionSummaryDTO{
		ID:            session.ID.String(),
		PublicationID: publicationID,
		AgentSlug:     session.AgentSlug,
		AgentName:     session.AgentName,
		VisitorIP:     visitorIP,
		Question:      question,
		LatestRunID:   latest.ID.String(),
		Status:        string(latest.Status),
		QuestionCount: len(runs),
		AskedAtMs:     platform.UnixMillis(latest.CreatedAt),
		CreatedAtMs:   platform.UnixMillis(session.CreatedAt),
		UpdatedAtMs:   platform.UnixMillis(session.UpdatedAt),
	}
}

func questionAfterCursor(item Session, cursor questionCursor) bool {
	updated := platform.UnixMillis(item.UpdatedAt)
	if updated != cursor.UpdatedAtMs {
		return updated < cursor.UpdatedAtMs
	}
	return item.ID.String() < cursor.ID
}

func parseOptionalPublicationID(raw string) (*platform.ID, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return nil, nil
	}
	parsed, err := platform.ParseID(value)
	if err != nil {
		return nil, platform.NewValidation("publication_id", "invalid", "publication_id must be a canonical ULID")
	}
	return &parsed, nil
}

func summarizeQuestionStep(step agent.Step, toolNames map[string]string) QuestionStepDTO {
	dto := QuestionStepDTO{
		RunID:       step.RunID.String(),
		SequenceNo:  step.SequenceNo,
		Kind:        string(step.Kind),
		Label:       string(step.Kind),
		CreatedAtMs: platform.UnixMillis(step.CreatedAt),
	}
	switch step.Kind {
	case agent.StepKindToolCall:
		var payload struct {
			ToolCalls []struct {
				ID       string `json:"id"`
				Function struct {
					Name string `json:"name"`
				} `json:"function"`
			} `json:"tool_calls"`
		}
		if json.Unmarshal(step.Payload, &payload) == nil {
			names := make([]string, 0, len(payload.ToolCalls))
			for _, call := range payload.ToolCalls {
				if call.ID != "" && call.Function.Name != "" {
					toolNames[call.ID] = call.Function.Name
				}
				if call.Function.Name != "" {
					names = append(names, call.Function.Name)
				}
			}
			dto.Label = "工具调用"
			dto.Content = strings.Join(names, "、")
		}
	case agent.StepKindToolResult:
		var payload struct {
			ToolCallID string `json:"tool_call_id"`
			Content    string `json:"content"`
		}
		if json.Unmarshal(step.Payload, &payload) == nil {
			toolName := toolNames[payload.ToolCallID]
			dto.Label = "工具结果"
			if toolName != "" {
				dto.Label += " · " + toolName
			}
			var feedback struct {
				Status  string `json:"status"`
				Code    string `json:"code"`
				Message string `json:"message"`
			}
			if json.Unmarshal([]byte(payload.Content), &feedback) == nil && feedback.Status == "error" {
				if feedback.Code != "" {
					code := feedback.Code
					dto.ErrorCode = &code
				}
				dto.Content = truncateQuestionText(feedback.Message, 1200)
			} else if toolName != "submit_result" {
				dto.Content = truncateQuestionText(payload.Content, 1200)
			}
		}
	case agent.StepKindMessage:
		var payload struct {
			Content string `json:"content"`
		}
		if json.Unmarshal(step.Payload, &payload) == nil {
			dto.Label = "助手消息"
			dto.Content = truncateQuestionText(payload.Content, 1200)
		}
	}
	return dto
}

func truncateQuestionText(raw string, limit int) string {
	value := strings.TrimSpace(raw)
	if limit <= 0 {
		return ""
	}
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit-1]) + "…"
}

func (s *Service) ownedSession(ctx context.Context, sessionID platform.ID, visitorKey string) (Session, error) {
	if !sessionID.Valid() {
		return Session{}, platform.NewValidation("session_id", "invalid", "session ID must be a canonical ULID")
	}
	if err := validateVisitorKey(visitorKey); err != nil {
		return Session{}, platform.ErrNotFound
	}
	session, err := s.repo.GetSession(ctx, sessionID, false)
	if err != nil {
		return Session{}, err
	}
	if session.Channel != ChannelPortal || session.VisitorKey == nil || *session.VisitorKey != visitorKey {
		return Session{}, platform.ErrNotFound
	}
	return session, nil
}

// SubmitMessage queues one question as a portal agent run.
func (s *Service) SubmitMessage(
	ctx context.Context,
	principal identity.Principal,
	input SubmitMessageInput,
) (MessageResultDTO, error) {
	if s == nil || s.repo == nil || s.agents == nil || s.prompts == nil || s.limiter == nil {
		return MessageResultDTO{}, platform.NewValidation("portal", "unconfigured", "portal service is not configured")
	}
	message, err := ValidateMessage(input.Message)
	if err != nil {
		return MessageResultDTO{}, err
	}
	session, err := s.ownedSession(ctx, input.SessionID, input.VisitorKey)
	if err != nil {
		return MessageResultDTO{}, err
	}
	if session.PublicationID == nil {
		return MessageResultDTO{}, platform.ErrNotFound
	}
	publication, err := s.repo.GetPublication(ctx, *session.PublicationID, false)
	if err != nil {
		return MessageResultDTO{}, err
	}
	runs, err := s.agents.ListBySession(ctx, session.ID)
	if err != nil {
		return MessageResultDTO{}, err
	}
	if err := s.limiter.Allow(input.VisitorKey); err != nil {
		return MessageResultDTO{}, err
	}
	bundle, ok := s.prompts.ActiveBundle(RuntimeAgentKey)
	if !ok {
		return MessageResultDTO{}, fmt.Errorf("portal prompt bundle is unavailable")
	}
	now := s.clock.Now()
	systemPrompt, systemDigest, err := composePortalSystemPrompt(bundle.SystemPrompt, portalPromptInput{
		PortalName:        publication.PortalName,
		PortalDescription: publication.PortalDesc,
		UserPrompt:        publication.PromptText,
		HasProjectDir:     len(publication.KnowledgeDirs) > 0,
		Now:               now.Local(),
	})
	if err != nil {
		return MessageResultDTO{}, fmt.Errorf("compose portal system prompt: %w", err)
	}
	snapshot, err := encodeRunSnapshot(RunSnapshot{
		Message:               message,
		History:               historyFromRuns(runs),
		UserPrompt:            publication.PromptText,
		UserPromptSHA256:      publication.PromptSHA256,
		SystemPrompt:          systemPrompt,
		SystemPromptSHA256:    systemDigest,
		PromptTemplateVersion: bundle.Version,
		ReasoningEffort:       string(publication.ReasoningEffort),
		KnowledgeDirs:         append([]string(nil), publication.KnowledgeDirs...),
	})
	if err != nil {
		return MessageResultDTO{}, fmt.Errorf("encode portal run snapshot: %w", err)
	}
	modelBindingID := publication.ModelBindingID
	sessionID := session.ID
	run, err := s.agents.Submit(ctx, agent.SubmitRequest{
		AgentKey:       RuntimeAgentKey,
		Input:          snapshot,
		ModelBindingID: &modelBindingID,
		SessionID:      &sessionID,
		PromptDigest:   systemDigest,
		Initiator:      principal.Actor,
		RequestID:      input.RequestID,
	})
	if err != nil {
		return MessageResultDTO{}, err
	}
	updated, err := s.repo.UpdateSessionActivity(
		ctx,
		session.ID,
		titleFromMessage(message),
		platform.NormalizeTime(now),
	)
	if err != nil {
		return MessageResultDTO{}, err
	}
	runs = append(runs, run)
	return MessageResultDTO{
		RunID:   run.ID.String(),
		Session: sessionDetailFromRuns(updated, runs),
	}, nil
}

// ResolveDefinition rebuilds a portal run definition for the worker.
func (s *Service) Resolve(_ context.Context, run agent.Run) (agent.Definition, error) {
	if run.AgentKey != RuntimeAgentKey {
		return agent.Definition{}, platform.ErrNotFound
	}
	if s == nil || s.prompts == nil {
		return agent.Definition{}, platform.NewValidation("portal", "unconfigured", "portal service is not configured")
	}
	bundle, ok := s.prompts.Bundle(RuntimeAgentKey, run.AgentVersion)
	if !ok {
		return agent.Definition{}, fmt.Errorf("portal prompt bundle %d is unavailable", run.AgentVersion)
	}
	return DefinitionForRun(run, bundle)
}

func sessionDetailFromRuns(session Session, runs []agent.Run) SessionDetailDTO {
	messages := make([]PortalMessageDTO, 0, len(runs)*2)
	for _, run := range runs {
		message := runMessage(run.Input)
		messages = append(messages, PortalMessageDTO{
			ID:          run.ID.String() + ":user",
			RunID:       run.ID.String(),
			Role:        "user",
			Content:     message,
			Status:      "sent",
			CreatedAtMs: platform.UnixMillis(run.CreatedAt),
			UpdatedAtMs: platform.UnixMillis(run.CreatedAt),
		})
		content := ""
		if run.Status == agent.StatusSucceeded {
			content = answerFromOutput(run.Output)
		}
		messages = append(messages, PortalMessageDTO{
			ID:          run.ID.String() + ":assistant",
			RunID:       run.ID.String(),
			Role:        "assistant",
			Content:     content,
			Status:      string(run.Status),
			ErrorCode:   run.ErrorCode,
			CreatedAtMs: platform.UnixMillis(run.CreatedAt),
			UpdatedAtMs: platform.UnixMillis(run.UpdatedAt),
		})
	}
	return SessionDetailDTO{SessionDTO: ToSessionDTO(session), Messages: messages}
}

func runMessage(raw json.RawMessage) string {
	var snapshot struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &snapshot) != nil {
		return ""
	}
	return snapshot.Message
}

func historyFromRuns(runs []agent.Run) []HistoryMessage {
	history := make([]HistoryMessage, 0, len(runs)*2)
	for _, run := range runs {
		message := runMessage(run.Input)
		if message != "" {
			history = append(history, HistoryMessage{Role: agent.RoleUser, Content: message})
		}
		if run.Status == agent.StatusSucceeded {
			if answer := answerFromOutput(run.Output); answer != "" {
				history = append(history, HistoryMessage{Role: agent.RoleAssistant, Content: answer})
			}
		}
	}
	return history
}

func normalizeLimit(limit int) (int, error) {
	if limit == 0 {
		return DefaultListLimit, nil
	}
	if limit < 1 || limit > MaxListLimit {
		return 0, platform.NewValidation("limit", "out_of_range", "limit must be between 1 and 200")
	}
	return limit, nil
}

func validateVisitorKey(visitorKey string) error {
	if len(visitorKey) != 64 {
		return platform.NewValidation("visitor_key", "invalid", "visitor key is invalid")
	}
	for _, r := range visitorKey {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return platform.NewValidation("visitor_key", "invalid", "visitor key is invalid")
		}
	}
	return nil
}
