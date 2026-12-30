package portal

import (
	"context"
	"encoding/json"

	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
)

// Portal capability names.
const (
	CapabilityPublicationList   = "portal.publication.list"
	CapabilityPublicationGet    = "portal.publication.get"
	CapabilityPublicationCreate = "portal.publication.create"
	CapabilityPublicationPatch  = "portal.publication.patch"
	CapabilityPublicationDelete = "portal.publication.delete"
	CapabilitySessionCreate     = "portal.session.create"
	CapabilitySessionList       = "portal.session.list"
	CapabilitySessionGet        = "portal.session.get"
	CapabilityMessageCreate     = "portal.message.create"
	CapabilityQuestionList      = "portal.question.list"
	CapabilityQuestionGet       = "portal.question.get"
	CapabilitySettingsGet       = "portal.settings.get"
	CapabilitySettingsPatch     = "portal.settings.patch"
)

var portalActors = []identity.ActorType{identity.ActorUser, identity.ActorSystem}

// CapabilityDefinitions returns the Portal capability contracts and handlers.
func CapabilityDefinitions(service *Service) []capability.Definition {
	publicationSchema := publicationOutputSchema()
	publicationPageSchema := capability.ObjectSchema(map[string]any{
		"items":       capability.ArraySchema(publicationSchema),
		"next_cursor": capability.NullableStringSchema(),
		"has_more":    capability.BooleanSchema(),
	}, "items", "next_cursor", "has_more")
	sessionSchema := sessionOutputSchema(false)
	sessionPageSchema := capability.ObjectSchema(map[string]any{
		"items":       capability.ArraySchema(sessionSchema),
		"next_cursor": capability.NullableStringSchema(),
		"has_more":    capability.BooleanSchema(),
	}, "items", "next_cursor", "has_more")
	sessionDetailSchema := sessionOutputSchema(true)
	messageSchema := capability.ObjectSchema(map[string]any{
		"id":            capability.StringSchema(),
		"run_id":        capability.StringSchema(),
		"role":          capability.StringSchema(),
		"content":       capability.StringSchema(),
		"status":        capability.StringSchema(),
		"error_code":    capability.NullableStringSchema(),
		"created_at_ms": capability.IntegerSchema(),
		"updated_at_ms": capability.IntegerSchema(),
	}, "id", "run_id", "role", "content", "status", "error_code", "created_at_ms", "updated_at_ms")
	stepSchema := capability.ObjectSchema(map[string]any{
		"run_id":        capability.StringSchema(),
		"sequence_no":   capability.IntegerSchema(),
		"kind":          capability.StringSchema(),
		"label":         capability.StringSchema(),
		"content":       capability.StringSchema(),
		"error_code":    capability.NullableStringSchema(),
		"created_at_ms": capability.IntegerSchema(),
	}, "run_id", "sequence_no", "kind", "label", "content", "error_code", "created_at_ms")
	questionFields := map[string]any{
		"id":             capability.StringSchema(),
		"publication_id": capability.NullableStringSchema(),
		"agent_slug":     capability.StringSchema(),
		"agent_name":     capability.StringSchema(),
		"visitor_ip":     capability.NullableStringSchema(),
		"question":       capability.StringSchema(),
		"latest_run_id":  capability.StringSchema(),
		"status":         capability.StringSchema(),
		"question_count": capability.IntegerSchema(),
		"asked_at_ms":    capability.IntegerSchema(),
		"created_at_ms":  capability.IntegerSchema(),
		"updated_at_ms":  capability.IntegerSchema(),
	}
	questionRequired := []string{
		"id", "publication_id", "agent_slug", "agent_name", "visitor_ip",
		"question", "latest_run_id", "status", "question_count",
		"asked_at_ms", "created_at_ms", "updated_at_ms",
	}
	questionSummarySchema := capability.ObjectSchema(questionFields, questionRequired...)
	questionPageSchema := capability.ObjectSchema(map[string]any{
		"items":       capability.ArraySchema(questionSummarySchema),
		"next_cursor": capability.NullableStringSchema(),
		"has_more":    capability.BooleanSchema(),
	}, "items", "next_cursor", "has_more")
	questionDetailFields := make(map[string]any, len(questionFields)+2)
	for key, value := range questionFields {
		questionDetailFields[key] = value
	}
	questionDetailFields["messages"] = capability.ArraySchema(messageSchema)
	questionDetailFields["steps"] = capability.ArraySchema(stepSchema)
	questionDetailSchema := capability.ObjectSchema(
		questionDetailFields,
		append(append([]string(nil), questionRequired...), "messages", "steps")...,
	)
	settingsSchema := capability.ObjectSchema(map[string]any{
		"portal_name":   capability.StringSchema(),
		"revision":      capability.IntegerSchema(),
		"created_at_ms": capability.IntegerSchema(),
		"updated_at_ms": capability.IntegerSchema(),
	}, "portal_name", "revision", "created_at_ms", "updated_at_ms")
	quickLinkSchema := capability.ObjectSchema(map[string]any{
		"name": capability.StringSchema(),
		"url":  capability.StringSchema(),
	}, "name", "url")

	publicationCreateSchema := capability.ObjectSchema(map[string]any{
		"portal_name":      capability.StringSchema(),
		"portal_desc":      capability.StringSchema(),
		"slug":             capability.StringSchema(),
		"prompt":           capability.StringSchema(),
		"visibility":       capability.EnumSchema(VisibilityOpen, VisibilityLocal),
		"model_binding_id": capability.StringSchema(),
		"reasoning_effort": capability.EnumSchema("low", "medium", "high"),
		"knowledge_dirs":   capability.ArraySchema(capability.StringSchema()),
		"quick_links":      capability.ArraySchema(quickLinkSchema),
	}, "portal_name", "slug", "visibility", "model_binding_id", "reasoning_effort")
	publicationPatchSchema := capability.ObjectSchema(map[string]any{
		"publication_id":    capability.StringSchema(),
		"expected_revision": capability.IntegerSchema(),
		"portal_name":       capability.StringSchema(),
		"portal_desc":       capability.StringSchema(),
		"slug":              capability.StringSchema(),
		"prompt":            capability.StringSchema(),
		"visibility":        capability.EnumSchema(VisibilityOpen, VisibilityLocal),
		"model_binding_id":  capability.StringSchema(),
		"reasoning_effort":  capability.EnumSchema("low", "medium", "high"),
		"knowledge_dirs":    capability.ArraySchema(capability.StringSchema()),
		"quick_links":       capability.ArraySchema(quickLinkSchema),
	}, "publication_id", "expected_revision")
	deleteSchema := capability.ObjectSchema(map[string]any{
		"id":       capability.StringSchema(),
		"deleted":  capability.BooleanSchema(),
		"revision": capability.IntegerSchema(),
	}, "id", "deleted", "revision")

	return []capability.Definition{
		{
			Descriptor: capability.Descriptor{
				Name:        CapabilityPublicationList,
				Title:       "List portal publications",
				Description: "List active Portal publications or the visitor-visible agent directory.",
				InputSchema: capability.ObjectSchema(map[string]any{
					"public_only":  capability.BooleanSchema(),
					"local_access": capability.BooleanSchema(),
					"limit":        capability.IntegerSchema(),
					"cursor":       capability.StringSchema(),
				}),
				OutputSchema:  publicationPageSchema,
				RequiredScope: capability.ScopePortalRead,
				Idempotency:   capability.IdempotencyNone,
				EmittedEvents: []string{},
				TargetType:    "portal_publication",
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input struct {
					PublicOnly  bool   `json:"public_only"`
					LocalAccess bool   `json:"local_access"`
					Limit       int    `json:"limit"`
					Cursor      string `json:"cursor"`
				}
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				page, err := service.ListPublications(ctx, ListPublicationsInput{
					PublicOnly:  input.PublicOnly,
					LocalAccess: input.LocalAccess,
					Limit:       input.Limit,
					Cursor:      input.Cursor,
				})
				if err != nil {
					return nil, err
				}
				items := make([]PublicationDTO, 0, len(page.Items))
				for _, item := range page.Items {
					items = append(items, ToPublicationDTO(item))
				}
				var next *string
				if page.NextCursor != "" {
					value := page.NextCursor
					next = &value
				}
				return PublicationPageDTO{Items: items, NextCursor: next, HasMore: page.HasMore}, nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name:        CapabilityPublicationGet,
				Title:       "Read portal publication",
				Description: "Read one Portal publication by ID or public slug.",
				InputSchema: capability.ObjectSchema(map[string]any{
					"publication_id": capability.StringSchema(),
					"slug":           capability.StringSchema(),
					"public_only":    capability.BooleanSchema(),
					"local_access":   capability.BooleanSchema(),
				}),
				OutputSchema:  publicationSchema,
				RequiredScope: capability.ScopePortalRead,
				Idempotency:   capability.IdempotencyNone,
				EmittedEvents: []string{},
				TargetType:    "portal_publication",
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input struct {
					PublicationID string `json:"publication_id"`
					Slug          string `json:"slug"`
					PublicOnly    bool   `json:"public_only"`
					LocalAccess   bool   `json:"local_access"`
				}
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				if input.PublicOnly {
					item, err := service.GetPublicPublication(ctx, input.Slug, input.LocalAccess)
					if err != nil {
						return nil, err
					}
					return ToPublicationDTO(item), nil
				}
				id, err := platform.ParseID(input.PublicationID)
				if err != nil {
					return nil, platform.NewValidation("publication_id", "invalid", "publication_id must be a canonical ULID")
				}
				item, err := service.GetPublication(ctx, id)
				if err != nil {
					return nil, err
				}
				return ToPublicationDTO(item), nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name:          CapabilityPublicationCreate,
				Title:         "Create portal publication",
				Description:   "Publish a Portal agent with a bounded rule prompt and selected model.",
				InputSchema:   publicationCreateSchema,
				OutputSchema:  publicationSchema,
				RequiredScope: capability.ScopePortalWrite,
				Idempotency:   capability.IdempotencyOptional,
				EmittedEvents: []string{},
				TargetType:    "portal_publication",
				Mutating:      true,
				AllowedActors: portalActors,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input struct {
					PortalName      string      `json:"portal_name"`
					PortalDesc      string      `json:"portal_desc"`
					Slug            string      `json:"slug"`
					Prompt          string      `json:"prompt"`
					Visibility      string      `json:"visibility"`
					ModelBindingID  string      `json:"model_binding_id"`
					ReasoningEffort string      `json:"reasoning_effort"`
					KnowledgeDirs   []string    `json:"knowledge_dirs"`
					QuickLinks      []QuickLink `json:"quick_links"`
				}
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				item, err := service.CreatePublication(ctx, CreatePublicationInput{
					PortalName:      input.PortalName,
					PortalDesc:      input.PortalDesc,
					Slug:            input.Slug,
					Prompt:          input.Prompt,
					Visibility:      input.Visibility,
					ModelBindingID:  input.ModelBindingID,
					ReasoningEffort: input.ReasoningEffort,
					KnowledgeDirs:   input.KnowledgeDirs,
					QuickLinks:      input.QuickLinks,
				})
				if err != nil {
					return nil, err
				}
				return ToPublicationDTO(item), nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name:          CapabilityPublicationPatch,
				Title:         "Update portal publication",
				Description:   "Edit a Portal publication with optimistic revision locking and immutable slug.",
				InputSchema:   publicationPatchSchema,
				OutputSchema:  publicationSchema,
				RequiredScope: capability.ScopePortalWrite,
				Idempotency:   capability.IdempotencyOptional,
				EmittedEvents: []string{},
				TargetType:    "portal_publication",
				Mutating:      true,
				AllowedActors: portalActors,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input struct {
					PublicationID    string                                `json:"publication_id"`
					ExpectedRevision platform.Revision                     `json:"expected_revision"`
					PortalName       capability.OptionalField[string]      `json:"portal_name"`
					PortalDesc       capability.OptionalField[string]      `json:"portal_desc"`
					Slug             capability.OptionalField[string]      `json:"slug"`
					Prompt           capability.OptionalField[string]      `json:"prompt"`
					Visibility       capability.OptionalField[string]      `json:"visibility"`
					ModelBindingID   capability.OptionalField[string]      `json:"model_binding_id"`
					ReasoningEffort  capability.OptionalField[string]      `json:"reasoning_effort"`
					KnowledgeDirs    capability.OptionalField[[]string]    `json:"knowledge_dirs"`
					QuickLinks       capability.OptionalField[[]QuickLink] `json:"quick_links"`
				}
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				id, err := platform.ParseID(input.PublicationID)
				if err != nil {
					return nil, platform.NewValidation("publication_id", "invalid", "publication_id must be a canonical ULID")
				}
				portalName, err := optionalString(input.PortalName, "portal_name")
				if err != nil {
					return nil, err
				}
				portalDesc, err := optionalString(input.PortalDesc, "portal_desc")
				if err != nil {
					return nil, err
				}
				slug, err := optionalString(input.Slug, "slug")
				if err != nil {
					return nil, err
				}
				prompt, err := optionalString(input.Prompt, "prompt")
				if err != nil {
					return nil, err
				}
				visibility, err := optionalString(input.Visibility, "visibility")
				if err != nil {
					return nil, err
				}
				binding, err := optionalString(input.ModelBindingID, "model_binding_id")
				if err != nil {
					return nil, err
				}
				effort, err := optionalString(input.ReasoningEffort, "reasoning_effort")
				if err != nil {
					return nil, err
				}
				var knowledgeDirs *[]string
				if input.KnowledgeDirs.Set {
					if input.KnowledgeDirs.IsNull {
						return nil, platform.NewValidation("knowledge_dirs", "invalid", "knowledge_dirs cannot be null")
					}
					value := append([]string(nil), input.KnowledgeDirs.Value...)
					knowledgeDirs = &value
				}
				var quickLinks *[]QuickLink
				if input.QuickLinks.Set {
					if input.QuickLinks.IsNull {
						return nil, platform.NewValidation("quick_links", "invalid", "quick_links cannot be null")
					}
					value := append([]QuickLink(nil), input.QuickLinks.Value...)
					quickLinks = &value
				}
				item, err := service.UpdatePublication(ctx, UpdatePublicationInput{
					PublicationID:    id,
					ExpectedRevision: input.ExpectedRevision,
					PortalName:       portalName,
					PortalDesc:       portalDesc,
					Slug:             slug,
					Prompt:           prompt,
					Visibility:       visibility,
					ModelBindingID:   binding,
					ReasoningEffort:  effort,
					KnowledgeDirs:    knowledgeDirs,
					QuickLinks:       quickLinks,
				})
				if err != nil {
					return nil, err
				}
				return ToPublicationDTO(item), nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name:        CapabilityPublicationDelete,
				Title:       "Delete portal publication",
				Description: "Soft-delete a Portal publication so its public path is no longer reachable.",
				InputSchema: capability.ObjectSchema(map[string]any{
					"publication_id":    capability.StringSchema(),
					"expected_revision": capability.IntegerSchema(),
				}, "publication_id", "expected_revision"),
				OutputSchema:  deleteSchema,
				RequiredScope: capability.ScopePortalWrite,
				Idempotency:   capability.IdempotencyOptional,
				EmittedEvents: []string{},
				TargetType:    "portal_publication",
				Mutating:      true,
				AllowedActors: portalActors,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input struct {
					PublicationID    string            `json:"publication_id"`
					ExpectedRevision platform.Revision `json:"expected_revision"`
				}
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				id, err := platform.ParseID(input.PublicationID)
				if err != nil {
					return nil, platform.NewValidation("publication_id", "invalid", "publication_id must be a canonical ULID")
				}
				item, err := service.DeletePublication(ctx, id, input.ExpectedRevision)
				if err != nil {
					return nil, err
				}
				return DeletePublicationDTO{ID: item.ID.String(), Deleted: true, Revision: item.Revision}, nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name:        CapabilitySessionCreate,
				Title:       "Create portal session",
				Description: "Create one anonymous visitor session for a published Portal agent.",
				InputSchema: capability.ObjectSchema(map[string]any{
					"slug":         capability.StringSchema(),
					"visitor_key":  capability.StringSchema(),
					"visitor_ip":   capability.StringSchema(),
					"local_access": capability.BooleanSchema(),
				}, "slug", "visitor_key"),
				OutputSchema:  sessionSchema,
				RequiredScope: capability.ScopePortalWrite,
				Idempotency:   capability.IdempotencyOptional,
				EmittedEvents: []string{},
				TargetType:    "portal_session",
				Mutating:      true,
				AllowedActors: portalActors,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input struct {
					Slug        string `json:"slug"`
					VisitorKey  string `json:"visitor_key"`
					VisitorIP   string `json:"visitor_ip"`
					LocalAccess bool   `json:"local_access"`
				}
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				item, err := service.CreateSession(ctx, CreateSessionInput{
					Slug:        input.Slug,
					VisitorKey:  input.VisitorKey,
					VisitorIP:   input.VisitorIP,
					LocalAccess: input.LocalAccess,
				})
				if err != nil {
					return nil, err
				}
				return ToSessionDTO(item), nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name:        CapabilitySessionList,
				Title:       "List my portal sessions",
				Description: "List sessions owned by one anonymous visitor key.",
				InputSchema: capability.ObjectSchema(map[string]any{
					"visitor_key": capability.StringSchema(),
					"limit":       capability.IntegerSchema(),
					"cursor":      capability.StringSchema(),
				}, "visitor_key"),
				OutputSchema:  sessionPageSchema,
				RequiredScope: capability.ScopePortalRead,
				Idempotency:   capability.IdempotencyNone,
				EmittedEvents: []string{},
				TargetType:    "portal_session",
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input struct {
					VisitorKey string `json:"visitor_key"`
					Limit      int    `json:"limit"`
					Cursor     string `json:"cursor"`
				}
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				page, err := service.ListSessions(ctx, ListSessionsInput{
					VisitorKey: input.VisitorKey,
					Limit:      input.Limit,
					Cursor:     input.Cursor,
				})
				if err != nil {
					return nil, err
				}
				items := make([]SessionDTO, 0, len(page.Items))
				for _, item := range page.Items {
					items = append(items, ToSessionDTO(item))
				}
				var next *string
				if page.NextCursor != "" {
					value := page.NextCursor
					next = &value
				}
				return SessionPageDTO{Items: items, NextCursor: next, HasMore: page.HasMore}, nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name:        CapabilitySessionGet,
				Title:       "Read portal session",
				Description: "Read one visitor-owned session with its ordered messages and run states.",
				InputSchema: capability.ObjectSchema(map[string]any{
					"session_id":  capability.StringSchema(),
					"visitor_key": capability.StringSchema(),
				}, "session_id", "visitor_key"),
				OutputSchema:  sessionDetailSchema,
				RequiredScope: capability.ScopePortalRead,
				Idempotency:   capability.IdempotencyNone,
				EmittedEvents: []string{},
				TargetType:    "portal_session",
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input struct {
					SessionID  string `json:"session_id"`
					VisitorKey string `json:"visitor_key"`
				}
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				sessionID, err := platform.ParseID(input.SessionID)
				if err != nil {
					return nil, platform.NewValidation("session_id", "invalid", "session_id must be a canonical ULID")
				}
				return service.GetSession(ctx, sessionID, input.VisitorKey)
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name:        CapabilityMessageCreate,
				Title:       "Ask a portal agent",
				Description: "Queue one visitor question as a portal agent run.",
				InputSchema: capability.ObjectSchema(map[string]any{
					"session_id":  capability.StringSchema(),
					"visitor_key": capability.StringSchema(),
					"message":     capability.StringSchema(),
				}, "session_id", "visitor_key", "message"),
				OutputSchema: capability.ObjectSchema(map[string]any{
					"run_id":  capability.StringSchema(),
					"session": sessionDetailSchema,
				}, "run_id", "session"),
				RequiredScope: capability.ScopePortalWrite,
				Idempotency:   capability.IdempotencyOptional,
				EmittedEvents: []string{
					outbox.TopicAgentRunQueued,
					outbox.TopicAgentRunSucceeded,
					outbox.TopicAgentRunFailed,
				},
				TargetType:    "portal_session",
				Mutating:      true,
				AllowedActors: portalActors,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input struct {
					SessionID  string `json:"session_id"`
					VisitorKey string `json:"visitor_key"`
					Message    string `json:"message"`
				}
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				sessionID, err := platform.ParseID(input.SessionID)
				if err != nil {
					return nil, platform.NewValidation("session_id", "invalid", "session_id must be a canonical ULID")
				}
				return service.SubmitMessage(ctx, call.Principal, SubmitMessageInput{
					SessionID:  sessionID,
					VisitorKey: input.VisitorKey,
					Message:    input.Message,
					RequestID:  call.RequestID,
				})
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name:        CapabilityQuestionList,
				Title:       "List Portal questions",
				Description: "List external Portal conversations with their latest question and run state.",
				InputSchema: capability.ObjectSchema(map[string]any{
					"publication_id": capability.StringSchema(),
					"limit":          capability.IntegerSchema(),
					"cursor":         capability.StringSchema(),
				}),
				OutputSchema:  questionPageSchema,
				RequiredScope: capability.ScopePortalRead,
				Idempotency:   capability.IdempotencyNone,
				EmittedEvents: []string{},
				TargetType:    "portal_question",
				AllowedActors: []identity.ActorType{identity.ActorUser},
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input struct {
					PublicationID string `json:"publication_id"`
					Limit         int    `json:"limit"`
					Cursor        string `json:"cursor"`
				}
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				return service.ListQuestions(ctx, ListQuestionsInput{
					PublicationID: input.PublicationID,
					Limit:         input.Limit,
					Cursor:        input.Cursor,
				})
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name:        CapabilityQuestionGet,
				Title:       "Read Portal question",
				Description: "Read one external Portal conversation, including messages and recorded run steps.",
				InputSchema: capability.ObjectSchema(map[string]any{
					"question_id": capability.StringSchema(),
				}, "question_id"),
				OutputSchema:  questionDetailSchema,
				RequiredScope: capability.ScopePortalRead,
				Idempotency:   capability.IdempotencyNone,
				EmittedEvents: []string{},
				TargetType:    "portal_question",
				AllowedActors: []identity.ActorType{identity.ActorUser},
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input struct {
					QuestionID string `json:"question_id"`
				}
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				questionID, err := platform.ParseID(input.QuestionID)
				if err != nil {
					return nil, platform.NewValidation("question_id", "invalid", "question_id must be a canonical ULID")
				}
				return service.GetQuestion(ctx, questionID)
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name:          CapabilitySettingsGet,
				Title:         "Read Portal settings",
				Description:   "Return the singleton site-level Portal name and revision.",
				InputSchema:   capability.ObjectSchema(map[string]any{}),
				OutputSchema:  settingsSchema,
				RequiredScope: capability.ScopePortalRead,
				Idempotency:   capability.IdempotencyNone,
				EmittedEvents: []string{},
				TargetType:    "portal_settings",
				AllowedActors: []identity.ActorType{identity.ActorUser},
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				item, err := service.GetPortalSettings(ctx)
				if err != nil {
					return nil, err
				}
				return ToPortalSettingsDTO(item), nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name:        CapabilitySettingsPatch,
				Title:       "Update Portal settings",
				Description: "Change the site-level Portal display name with optimistic revision locking.",
				InputSchema: capability.ObjectSchema(map[string]any{
					"portal_name":       capability.StringSchema(),
					"expected_revision": capability.IntegerSchema(),
				}, "portal_name", "expected_revision"),
				OutputSchema:  settingsSchema,
				RequiredScope: capability.ScopePortalWrite,
				Idempotency:   capability.IdempotencyOptional,
				EmittedEvents: []string{},
				TargetType:    "portal_settings",
				Mutating:      true,
				AllowedActors: []identity.ActorType{identity.ActorUser},
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input struct {
					PortalName       string            `json:"portal_name"`
					ExpectedRevision platform.Revision `json:"expected_revision"`
				}
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				item, err := service.UpdatePortalSettings(ctx, UpdatePortalSettingsInput{
					PortalName:       input.PortalName,
					ExpectedRevision: input.ExpectedRevision,
				})
				if err != nil {
					return nil, err
				}
				return ToPortalSettingsDTO(item), nil
			},
		},
	}
}

func optionalString(field capability.OptionalField[string], name string) (*string, error) {
	if !field.Set {
		return nil, nil
	}
	if field.IsNull {
		return nil, platform.NewValidation(name, "invalid", name+" cannot be null")
	}
	value := field.Value
	return &value, nil
}

func publicationOutputSchema() json.RawMessage {
	quickLinkSchema := capability.ObjectSchema(map[string]any{
		"name": capability.StringSchema(),
		"url":  capability.StringSchema(),
	}, "name", "url")
	return capability.ObjectSchema(map[string]any{
		"id":               capability.StringSchema(),
		"slug":             capability.StringSchema(),
		"portal_name":      capability.StringSchema(),
		"portal_desc":      capability.StringSchema(),
		"prompt":           capability.StringSchema(),
		"prompt_sha256":    capability.StringSchema(),
		"knowledge_dirs":   capability.ArraySchema(capability.StringSchema()),
		"visibility":       capability.StringSchema(),
		"model_binding_id": capability.StringSchema(),
		"reasoning_effort": capability.StringSchema(),
		"quick_links":      capability.ArraySchema(quickLinkSchema),
		"status":           capability.StringSchema(),
		"revision":         capability.IntegerSchema(),
		"created_at_ms":    capability.IntegerSchema(),
		"updated_at_ms":    capability.IntegerSchema(),
	}, "id", "slug", "portal_name", "portal_desc", "prompt", "prompt_sha256",
		"knowledge_dirs", "visibility", "model_binding_id", "reasoning_effort",
		"quick_links", "status", "revision", "created_at_ms", "updated_at_ms")
}

func sessionOutputSchema(includeMessages bool) json.RawMessage {
	properties := map[string]any{
		"id":            capability.StringSchema(),
		"agent_slug":    capability.StringSchema(),
		"agent_name":    capability.StringSchema(),
		"title":         capability.StringSchema(),
		"status":        capability.StringSchema(),
		"revision":      capability.IntegerSchema(),
		"created_at_ms": capability.IntegerSchema(),
		"updated_at_ms": capability.IntegerSchema(),
	}
	required := []string{"id", "agent_slug", "agent_name", "title", "status", "revision", "created_at_ms", "updated_at_ms"}
	if includeMessages {
		messageSchema := capability.ObjectSchema(map[string]any{
			"id":            capability.StringSchema(),
			"run_id":        capability.StringSchema(),
			"role":          capability.StringSchema(),
			"content":       capability.StringSchema(),
			"status":        capability.StringSchema(),
			"error_code":    capability.NullableStringSchema(),
			"created_at_ms": capability.IntegerSchema(),
			"updated_at_ms": capability.IntegerSchema(),
		}, "id", "run_id", "role", "content", "status", "error_code", "created_at_ms", "updated_at_ms")
		properties["messages"] = capability.ArraySchema(messageSchema)
		required = append(required, "messages")
	}
	return capability.ObjectSchema(properties, required...)
}
