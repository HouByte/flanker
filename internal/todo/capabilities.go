package todo

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
)

// Stable Todo and tag capability names.
const (
	CapabilityTodoList               = "todo.list"
	CapabilityTodoGet                = "todo.get"
	CapabilityTodoCreate             = "todo.create"
	CapabilityTodoUpdate             = "todo.update"
	CapabilityTodoComplete           = "todo.complete"
	CapabilityTodoReopen             = "todo.reopen"
	CapabilityTodoDelete             = "todo.delete"
	CapabilityTodoLink               = "todo.link"
	CapabilityTodoUnlink             = "todo.unlink"
	CapabilityTodoListLinks          = "todo.list_links"
	CapabilityTodoListActivities     = "todo.list_activities"
	CapabilityTodoAddActivity        = "todo.add_activity"
	CapabilityTodoSearchTags         = "todo.search_tags"
	CapabilityTodoReorderTags        = "todo.reorder_tags"
	CapabilityTodoReplaceTags        = "todo.replace_tags"
	CapabilityTodoCreateTag          = "todo.create_tag"
	CapabilityTodoRenameTag          = "todo.rename_tag"
	CapabilityTodoMergeTags          = "todo.merge_tags"
	CapabilityTodoDeleteTag          = "todo.delete_tag"
	CapabilityTodoSetTagColor        = "todo.set_tag_color"
	CapabilityTodoListStatusLabels   = "todo.list_status_labels"
	CapabilityTodoCreateStatusLabel  = "todo.create_status_label"
	CapabilityTodoRenameStatusLabel  = "todo.rename_status_label"
	CapabilityTodoArchiveStatusLabel = "todo.archive_status_label"
)

// TagDTO is the stable transport model for a workspace tag.
type TagDTO struct {
	ID            string            `json:"id"`
	WorkspaceID   string            `json:"workspace_id"`
	Name          string            `json:"name"`
	NormalizedKey string            `json:"normalized_key"`
	Category      *string           `json:"category"`
	Value         string            `json:"value"`
	Color         string            `json:"color"`
	Revision      platform.Revision `json:"revision"`
	CreatedAtMs   int64             `json:"created_at_ms"`
	UpdatedAtMs   int64             `json:"updated_at_ms"`
}

// StatusLabelDTO is the stable transport model for a custom Todo status label.
type StatusLabelDTO struct {
	ID            string            `json:"id"`
	WorkspaceID   string            `json:"workspace_id"`
	Name          string            `json:"name"`
	NormalizedKey string            `json:"normalized_key"`
	Bucket        string            `json:"bucket"`
	Revision      platform.Revision `json:"revision"`
	CreatedAtMs   int64             `json:"created_at_ms"`
	UpdatedAtMs   int64             `json:"updated_at_ms"`
	ArchivedAtMs  *int64            `json:"archived_at_ms"`
}

// TodoLinkDTO is the stable transport model for a generic Todo link.
type TodoLinkDTO struct {
	ID             string       `json:"id"`
	WorkspaceID    string       `json:"workspace_id"`
	TodoID         string       `json:"todo_id"`
	Relation       string       `json:"relation"`
	TargetType     string       `json:"target_type"`
	TargetID       string       `json:"target_id"`
	TargetRevision *RevisionDTO `json:"target_revision"`
	LabelSnapshot  *string      `json:"label_snapshot"`
	CreatedByType  string       `json:"created_by_type"`
	CreatedByID    string       `json:"created_by_id"`
	CreatedAtMs    int64        `json:"created_at_ms"`
}

// TodoActivityDTO is the stable transport model for one Todo activity.
type TodoActivityDTO struct {
	ID          string          `json:"id"`
	WorkspaceID string          `json:"workspace_id"`
	TodoID      string          `json:"todo_id"`
	Kind        string          `json:"kind"`
	ActorType   string          `json:"actor_type"`
	ActorID     string          `json:"actor_id"`
	Body        *string         `json:"body"`
	Data        json.RawMessage `json:"data"`
	CreatedAtMs int64           `json:"created_at_ms"`
}

// TodoActivityListDTO is the bounded activity list for one Todo.
type TodoActivityListDTO struct {
	Items []TodoActivityDTO `json:"items"`
}

// RevisionDTO aliases the numeric revision type for transport models.
type RevisionDTO = platform.Revision

// TodoDTO is the stable transport model for one Todo.
type TodoDTO struct {
	ID                 string            `json:"id"`
	WorkspaceID        string            `json:"workspace_id"`
	OwnerUserID        *string           `json:"owner_user_id"`
	Title              string            `json:"title"`
	Note               *string           `json:"note"`
	NextAction         *string           `json:"next_action"`
	AcceptanceCriteria *string           `json:"acceptance_criteria"`
	Status             string            `json:"status"`
	StatusLabelID      *string           `json:"status_label_id"`
	StatusLabel        string            `json:"status_label"`
	StatusReason       *string           `json:"status_reason"`
	Priority           *string           `json:"priority"`
	DueKind            string            `json:"due_kind"`
	DueDay             *int64            `json:"due_day"`
	DueAtMs            *int64            `json:"due_at_ms"`
	RemindAtMs         *int64            `json:"remind_at_ms"`
	SourceType         string            `json:"source_type"`
	SourceID           *string           `json:"source_id"`
	CreatedByType      string            `json:"created_by_type"`
	CreatedByID        string            `json:"created_by_id"`
	Revision           platform.Revision `json:"revision"`
	CreatedAtMs        int64             `json:"created_at_ms"`
	UpdatedAtMs        int64             `json:"updated_at_ms"`
	ClosedAtMs         *int64            `json:"closed_at_ms"`
	DeletedAtMs        *int64            `json:"deleted_at_ms"`
	Tags               []TagDTO          `json:"tags"`
	Links              *[]TodoLinkDTO    `json:"links,omitempty"`
}

// TodoDetailDTO is the transport model for a single Todo read.
type TodoDetailDTO struct {
	TodoDTO
}

// TodoPageDTO is a cursor-paginated Todo page.
type TodoPageDTO struct {
	Items      []TodoDTO `json:"items"`
	NextCursor *string   `json:"next_cursor"`
	HasMore    bool      `json:"has_more"`
}

// LinkListDTO is a non-paginated list of Todo links.
type LinkListDTO struct {
	Items []TodoLinkDTO `json:"items"`
}

// TagListDTO is a non-paginated list of tags and its collection order revision.
type TagListDTO struct {
	Items    []TagDTO          `json:"items"`
	Revision platform.Revision `json:"revision,omitempty"`
}

// StatusLabelListDTO is a non-paginated list of custom status labels.
type StatusLabelListDTO struct {
	Items []StatusLabelDTO `json:"items"`
}

// ArchiveStatusLabelDTO reports an archived custom status label.
type ArchiveStatusLabelDTO struct {
	StatusLabelID string `json:"status_label_id"`
	Archived      bool   `json:"archived"`
}

// LinkResultDTO returns the link and the Todo revision produced by it.
type LinkResultDTO struct {
	Todo TodoDTO     `json:"todo"`
	Link TodoLinkDTO `json:"link"`
}

// UnlinkResultDTO returns the updated Todo and removed link ID.
type UnlinkResultDTO struct {
	Todo          TodoDTO `json:"todo"`
	RemovedLinkID string  `json:"removed_link_id"`
}

// DeleteTodoDTO reports the soft-deleted Todo and resulting revision.
type DeleteTodoDTO struct {
	ID       string            `json:"id"`
	Deleted  bool              `json:"deleted"`
	Revision platform.Revision `json:"revision"`
}

// DeleteTagDTO reports a removed tag.
type DeleteTagDTO struct {
	TagID   string `json:"tag_id"`
	Deleted bool   `json:"deleted"`
}

// MergeTagsDTO reports the merge target and affected Todos.
type MergeTagsDTO struct {
	Target          TagDTO   `json:"target"`
	MergedSourceIDs []string `json:"merged_source_ids"`
	AffectedTodoIDs []string `json:"affected_todo_ids"`
}

type createTodoInput struct {
	Title              capability.OptionalField[string]   `json:"title"`
	Note               capability.OptionalField[string]   `json:"note"`
	NextAction         capability.OptionalField[string]   `json:"next_action"`
	AcceptanceCriteria capability.OptionalField[string]   `json:"acceptance_criteria"`
	Status             capability.OptionalField[string]   `json:"status"`
	StatusLabelID      capability.OptionalField[string]   `json:"status_label_id"`
	StatusReason       capability.OptionalField[string]   `json:"status_reason"`
	Priority           capability.OptionalField[string]   `json:"priority"`
	DueKind            capability.OptionalField[string]   `json:"due_kind"`
	DueDay             capability.OptionalField[int64]    `json:"due_day"`
	DueAtMs            capability.OptionalField[int64]    `json:"due_at_ms"`
	RemindAtMs         capability.OptionalField[int64]    `json:"remind_at_ms"`
	OwnerUserID        capability.OptionalField[string]   `json:"owner_user_id"`
	TagNames           capability.OptionalField[[]string] `json:"tag_names"`
	SourceType         capability.OptionalField[string]   `json:"source_type"`
	SourceID           capability.OptionalField[string]   `json:"source_id"`
}

type updateTodoInput struct {
	TodoID             string                           `json:"todo_id"`
	ExpectedRevision   platform.Revision                `json:"expected_revision"`
	Title              capability.OptionalField[string] `json:"title"`
	Note               capability.OptionalField[string] `json:"note"`
	NextAction         capability.OptionalField[string] `json:"next_action"`
	AcceptanceCriteria capability.OptionalField[string] `json:"acceptance_criteria"`
	Status             capability.OptionalField[string] `json:"status"`
	StatusLabelID      capability.OptionalField[string] `json:"status_label_id"`
	StatusReason       capability.OptionalField[string] `json:"status_reason"`
	Priority           capability.OptionalField[string] `json:"priority"`
	DueKind            capability.OptionalField[string] `json:"due_kind"`
	DueDay             capability.OptionalField[int64]  `json:"due_day"`
	DueAtMs            capability.OptionalField[int64]  `json:"due_at_ms"`
	RemindAtMs         capability.OptionalField[int64]  `json:"remind_at_ms"`
	OwnerUserID        capability.OptionalField[string] `json:"owner_user_id"`
}

type getTodoInput struct {
	TodoID       string `json:"todo_id"`
	IncludeLinks bool   `json:"include_links"`
}

type todoIDInput struct {
	TodoID string `json:"todo_id"`
}

type listActivitiesInput struct {
	TodoID string `json:"todo_id"`
	Limit  int    `json:"limit"`
}

type listTodosInput struct {
	Statuses        []string `json:"statuses"`
	OwnerUserID     *string  `json:"owner_user_id"`
	OwnerUnassigned bool     `json:"owner_unassigned"`
	SourceTypes     []string `json:"source_types"`
	SourceID        *string  `json:"source_id"`
	DueKind         *string  `json:"due_kind"`
	DueDayFrom      *int64   `json:"due_day_from"`
	DueDayTo        *int64   `json:"due_day_to"`
	DueAtFromMs     *int64   `json:"due_at_from_ms"`
	DueAtToMs       *int64   `json:"due_at_to_ms"`
	TagsAll         []string `json:"tags_all"`
	TagsAny         []string `json:"tags_any"`
	TagsNone        []string `json:"tags_none"`
	Q               string   `json:"q"`
	Sort            string   `json:"sort"`
	Limit           int      `json:"limit"`
	Cursor          string   `json:"cursor"`
}

type revisionActionInput struct {
	TodoID           string            `json:"todo_id"`
	ExpectedRevision platform.Revision `json:"expected_revision"`
}

type linkTodoInput struct {
	TodoID           string             `json:"todo_id"`
	ExpectedRevision platform.Revision  `json:"expected_revision"`
	Relation         string             `json:"relation"`
	TargetType       string             `json:"target_type"`
	TargetID         string             `json:"target_id"`
	TargetRevision   *platform.Revision `json:"target_revision"`
	LabelSnapshot    *string            `json:"label_snapshot"`
}

type unlinkTodoInput struct {
	TodoID           string            `json:"todo_id"`
	LinkID           string            `json:"link_id"`
	ExpectedRevision platform.Revision `json:"expected_revision"`
}

type addActivityInput struct {
	TodoID           string            `json:"todo_id"`
	ExpectedRevision platform.Revision `json:"expected_revision"`
	Body             string            `json:"body"`
}

type nearTextInput struct {
	Query string `json:"q"`
	Limit int    `json:"limit"`
}

type replaceTagsInput struct {
	TodoID           string                             `json:"todo_id"`
	ExpectedRevision platform.Revision                  `json:"expected_revision"`
	TagIDs           capability.OptionalField[[]string] `json:"tag_ids"`
}

type reorderTagsInput struct {
	TagIDs           []string          `json:"tag_ids"`
	ExpectedRevision platform.Revision `json:"expected_revision"`
}

type createTagInput struct {
	Name string `json:"name"`
}

type renameTagInput struct {
	TagID            string            `json:"tag_id"`
	ExpectedRevision platform.Revision `json:"expected_revision"`
	Name             string            `json:"name"`
}

type mergeTagsInput struct {
	SourceIDs       []string                     `json:"source_ids"`
	SourceRevisions map[string]platform.Revision `json:"source_revisions"`
	TargetID        *string                      `json:"target_id"`
	TargetRevision  *platform.Revision           `json:"target_revision"`
	TargetName      *string                      `json:"target_name"`
}

type deleteTagInput struct {
	TagID            string            `json:"tag_id"`
	ExpectedRevision platform.Revision `json:"expected_revision"`
}

type setTagColorInput struct {
	TagID            string            `json:"tag_id"`
	ExpectedRevision platform.Revision `json:"expected_revision"`
	Color            string            `json:"color"`
}

type createStatusLabelInput struct {
	Name   string `json:"name"`
	Bucket string `json:"bucket"`
}

type renameStatusLabelInput struct {
	StatusLabelID    string            `json:"status_label_id"`
	ExpectedRevision platform.Revision `json:"expected_revision"`
	Name             string            `json:"name"`
}

type archiveStatusLabelInput struct {
	StatusLabelID    string            `json:"status_label_id"`
	ExpectedRevision platform.Revision `json:"expected_revision"`
}

// CapabilityDefinitions returns all provider-neutral Todo and tag capability definitions.
func CapabilityDefinitions(todos *Service, tags *TagService, links *LinkService, statusLabels *StatusLabelService) []capability.Definition {
	if statusLabels == nil {
		statusLabels = NewStatusLabelService(nil, nil, nil)
	}
	statusEnum := []string{string(StatusOpen), string(StatusDoing), string(StatusWaiting), string(StatusBlocked), string(StatusDone), string(StatusCanceled)}
	priorityEnum := []string{string(PriorityP0), string(PriorityP1), string(PriorityP2), string(PriorityP3)}
	dueKindEnum := []string{string(DueNone), string(DueDate), string(DueDatetime)}
	sourceTypeEnum := []string{string(SourceManual), string(SourceConversation), string(SourceAgent), string(SourceRoutine), string(SourceMCP), string(SourceImport)}
	actorUserOrSystem := []identity.ActorType{identity.ActorUser, identity.ActorSystem}
	actorUserSystemMCP := []identity.ActorType{identity.ActorUser, identity.ActorSystem, identity.ActorMCPClient}

	tagNameInputSchema := map[string]any{"type": "string", "maxLength": MaxTagNameRunes}
	tagSchema := capability.ObjectSchema(map[string]any{
		"id":             capability.StringSchema(),
		"workspace_id":   capability.StringSchema(),
		"name":           capability.StringSchema(),
		"normalized_key": capability.StringSchema(),
		"category":       capability.NullableStringSchema(),
		"value":          capability.StringSchema(),
		"color":          capability.StringSchema(),
		"revision":       capability.IntegerSchema(),
		"created_at_ms":  capability.IntegerSchema(),
		"updated_at_ms":  capability.IntegerSchema(),
	}, "id", "workspace_id", "name", "normalized_key", "category", "value", "color", "revision", "created_at_ms", "updated_at_ms")
	statusLabelSchema := capability.ObjectSchema(map[string]any{
		"id":             capability.StringSchema(),
		"workspace_id":   capability.StringSchema(),
		"name":           capability.StringSchema(),
		"normalized_key": capability.StringSchema(),
		"bucket":         capability.EnumSchema(statusEnum...),
		"revision":       capability.IntegerSchema(),
		"created_at_ms":  capability.IntegerSchema(),
		"updated_at_ms":  capability.IntegerSchema(),
		"archived_at_ms": capability.NullableIntegerSchema(),
	}, "id", "workspace_id", "name", "normalized_key", "bucket", "revision", "created_at_ms", "updated_at_ms", "archived_at_ms")
	linkSchema := capability.ObjectSchema(map[string]any{
		"id":              capability.StringSchema(),
		"workspace_id":    capability.StringSchema(),
		"todo_id":         capability.StringSchema(),
		"relation":        capability.StringSchema(),
		"target_type":     capability.StringSchema(),
		"target_id":       capability.StringSchema(),
		"target_revision": capability.NullableIntegerSchema(),
		"label_snapshot":  capability.NullableStringSchema(),
		"created_by_type": capability.StringSchema(),
		"created_by_id":   capability.StringSchema(),
		"created_at_ms":   capability.IntegerSchema(),
	}, "id", "workspace_id", "todo_id", "relation", "target_type", "target_id", "target_revision", "label_snapshot", "created_by_type", "created_by_id", "created_at_ms")
	todoSchema := capability.ObjectSchema(map[string]any{
		"id":                  capability.StringSchema(),
		"workspace_id":        capability.StringSchema(),
		"owner_user_id":       capability.NullableStringSchema(),
		"title":               capability.StringSchema(),
		"note":                capability.NullableStringSchema(),
		"next_action":         capability.NullableStringSchema(),
		"acceptance_criteria": capability.NullableStringSchema(),
		"status":              capability.EnumSchema(statusEnum...),
		"status_label_id":     capability.NullableStringSchema(),
		"status_label":        capability.StringSchema(),
		"status_reason":       capability.NullableStringSchema(),
		"priority":            capability.NullableStringSchema(),
		"due_kind":            capability.EnumSchema(dueKindEnum...),
		"due_day":             capability.NullableIntegerSchema(),
		"due_at_ms":           capability.NullableIntegerSchema(),
		"remind_at_ms":        capability.NullableIntegerSchema(),
		"source_type":         capability.EnumSchema(sourceTypeEnum...),
		"source_id":           capability.NullableStringSchema(),
		"created_by_type":     capability.StringSchema(),
		"created_by_id":       capability.StringSchema(),
		"revision":            capability.IntegerSchema(),
		"created_at_ms":       capability.IntegerSchema(),
		"updated_at_ms":       capability.IntegerSchema(),
		"closed_at_ms":        capability.NullableIntegerSchema(),
		"deleted_at_ms":       capability.NullableIntegerSchema(),
		"tags":                capability.ArraySchema(tagSchema),
		"links":               capability.ArraySchema(linkSchema),
	}, "id", "workspace_id", "owner_user_id", "title", "note", "next_action", "acceptance_criteria", "status", "status_label_id", "status_label", "status_reason", "priority", "due_kind", "due_day", "due_at_ms", "remind_at_ms", "source_type", "source_id", "created_by_type", "created_by_id", "revision", "created_at_ms", "updated_at_ms", "closed_at_ms", "deleted_at_ms", "tags")
	pageSchema := capability.ObjectSchema(map[string]any{
		"items":       capability.ArraySchema(todoSchema),
		"next_cursor": capability.NullableStringSchema(),
		"has_more":    capability.BooleanSchema(),
	}, "items", "next_cursor", "has_more")
	tagListSchema := capability.ObjectSchema(map[string]any{
		"items":    capability.ArraySchema(tagSchema),
		"revision": capability.IntegerSchema(),
	}, "items", "revision")
	statusLabelListSchema := capability.ObjectSchema(map[string]any{"items": capability.ArraySchema(statusLabelSchema)}, "items")
	linkListSchema := capability.ObjectSchema(map[string]any{"items": capability.ArraySchema(linkSchema)}, "items")
	activitySchema := capability.ObjectSchema(map[string]any{
		"id":            capability.StringSchema(),
		"workspace_id":  capability.StringSchema(),
		"todo_id":       capability.StringSchema(),
		"kind":          capability.StringSchema(),
		"actor_type":    capability.StringSchema(),
		"actor_id":      capability.StringSchema(),
		"body":          capability.NullableStringSchema(),
		"data":          capability.AnySchema(),
		"created_at_ms": capability.IntegerSchema(),
	}, "id", "workspace_id", "todo_id", "kind", "actor_type", "actor_id", "body", "data", "created_at_ms")
	activityListSchema := capability.ObjectSchema(map[string]any{
		"items": capability.ArraySchema(activitySchema),
	}, "items")
	detailSchema := capability.ObjectSchema(map[string]any{
		"id":                  capability.StringSchema(),
		"workspace_id":        capability.StringSchema(),
		"owner_user_id":       capability.NullableStringSchema(),
		"title":               capability.StringSchema(),
		"note":                capability.NullableStringSchema(),
		"next_action":         capability.NullableStringSchema(),
		"acceptance_criteria": capability.NullableStringSchema(),
		"status":              capability.EnumSchema(statusEnum...),
		"status_label_id":     capability.NullableStringSchema(),
		"status_label":        capability.StringSchema(),
		"status_reason":       capability.NullableStringSchema(),
		"priority":            capability.NullableStringSchema(),
		"due_kind":            capability.EnumSchema(dueKindEnum...),
		"due_day":             capability.NullableIntegerSchema(),
		"due_at_ms":           capability.NullableIntegerSchema(),
		"remind_at_ms":        capability.NullableIntegerSchema(),
		"source_type":         capability.EnumSchema(sourceTypeEnum...),
		"source_id":           capability.NullableStringSchema(),
		"created_by_type":     capability.StringSchema(),
		"created_by_id":       capability.StringSchema(),
		"revision":            capability.IntegerSchema(),
		"created_at_ms":       capability.IntegerSchema(),
		"updated_at_ms":       capability.IntegerSchema(),
		"closed_at_ms":        capability.NullableIntegerSchema(),
		"deleted_at_ms":       capability.NullableIntegerSchema(),
		"tags":                capability.ArraySchema(tagSchema),
		"links":               capability.ArraySchema(linkSchema),
	}, "id", "workspace_id", "title", "status", "revision", "created_at_ms", "updated_at_ms", "tags")
	inputID := capability.StringSchema()
	expectedRevision := capability.IntegerSchema()

	return []capability.Definition{
		{
			Descriptor: capability.Descriptor{
				Name: CapabilityTodoList, Title: "List Todos", Description: "List Todos with filters, tags, full-text search, and cursor pagination.",
				InputSchema: capability.ObjectSchema(map[string]any{
					"statuses":         capability.ArraySchema(capability.StringSchema()),
					"owner_user_id":    capability.NullableStringSchema(),
					"owner_unassigned": capability.BooleanSchema(),
					"source_types":     capability.ArraySchema(capability.StringSchema()),
					"source_id":        capability.StringSchema(),
					"due_kind":         capability.StringSchema(),
					"due_day_from":     capability.IntegerSchema(),
					"due_day_to":       capability.IntegerSchema(),
					"due_at_from_ms":   capability.IntegerSchema(),
					"due_at_to_ms":     capability.IntegerSchema(),
					"tags_all":         capability.ArraySchema(capability.StringSchema()),
					"tags_any":         capability.ArraySchema(capability.StringSchema()),
					"tags_none":        capability.ArraySchema(capability.StringSchema()),
					"q":                capability.StringSchema(),
					"sort":             capability.StringSchema(),
					"limit":            capability.IntegerSchema(),
					"cursor":           capability.StringSchema(),
				}),
				OutputSchema: pageSchema, RequiredScope: capability.ScopeTodoRead, Idempotency: capability.IdempotencyNone,
				EmittedEvents: []string{}, TargetType: "todo", WorkspaceScoped: true,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				return capabilityListTodos(ctx, todos, call)
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name: CapabilityTodoGet, Title: "Get Todo", Description: "Read one Todo and optionally include its generic links.",
				InputSchema:  capability.ObjectSchema(map[string]any{"todo_id": inputID, "include_links": capability.BooleanSchema()}, "todo_id"),
				OutputSchema: detailSchema, RequiredScope: capability.ScopeTodoRead, Idempotency: capability.IdempotencyNone,
				EmittedEvents: []string{}, TargetType: "todo", WorkspaceScoped: true,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input getTodoInput
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				if input.IncludeLinks {
					item, items, err := links.GetDetail(ctx, call.Principal, platform.ID(input.TodoID))
					if err != nil {
						return nil, err
					}
					dto := toTodoDTO(item)
					linkDTOs := toLinkDTOs(items)
					dto.Links = &linkDTOs
					return TodoDetailDTO{TodoDTO: dto}, nil
				}
				item, err := todos.Get(ctx, call.Principal, platform.ID(input.TodoID))
				if err != nil {
					return nil, err
				}
				return TodoDetailDTO{TodoDTO: toTodoDTO(item)}, nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name: CapabilityTodoCreate, Title: "Create Todo", Description: "Create a Todo with optional tags, due data, reminder, and creation source.",
				InputSchema: capability.ObjectSchema(map[string]any{
					"title": capability.StringSchema(), "note": capability.NullableStringSchema(),
					"next_action": capability.NullableStringSchema(), "acceptance_criteria": capability.NullableStringSchema(),
					"status": capability.EnumSchema(string(StatusOpen), string(StatusDoing), string(StatusWaiting), string(StatusBlocked)), "status_label_id": capability.NullableStringSchema(), "status_reason": capability.NullableStringSchema(),
					"priority": capability.EnumSchema(priorityEnum...), "due_kind": capability.EnumSchema(dueKindEnum...),
					"due_day": capability.IntegerSchema(), "due_at_ms": capability.IntegerSchema(),
					"remind_at_ms": capability.IntegerSchema(), "owner_user_id": capability.StringSchema(),
					"tag_names": capability.ArraySchema(capability.StringSchema()), "source_type": capability.EnumSchema(sourceTypeEnum...),
					"source_id": capability.StringSchema(),
				}, "title"),
				OutputSchema: todoSchema, RequiredScope: capability.ScopeTodoWrite, Idempotency: capability.IdempotencyRequired,
				EmittedEvents: []string{outbox.TopicTodoCreated, outbox.TopicTagCreated}, TargetType: "todo", Mutating: true, WorkspaceScoped: true,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input createTodoInput
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				create, err := createInputFromDTO(input)
				if err != nil {
					return nil, err
				}
				if len(create.TagNames) > 0 {
					if canManageTags(call.Principal.Actor) {
						if !call.HasScope(capability.ScopeTagWrite) {
							return nil, platform.NewForbidden("creating a Todo with tags requires workspace.tag.write")
						}
					} else {
						missing, err := tags.MissingNames(ctx, call.Principal, create.TagNames)
						if err != nil {
							return nil, err
						}
						if len(missing) > 0 {
							return nil, platform.NewForbidden("only user or system actors can create tags; attach existing tags instead")
						}
					}
				}
				item, err := todos.Create(ctx, call.Principal, create)
				if err != nil {
					return nil, err
				}
				return toTodoDTO(item), nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name: CapabilityTodoUpdate, Title: "Update Todo", Description: "Partially update Todo fields with optimistic revision locking.",
				InputSchema:  updateSchema(inputID, expectedRevision),
				OutputSchema: todoSchema, RequiredScope: capability.ScopeTodoWrite, Idempotency: capability.IdempotencyOptional,
				ConditionalScopes: []capability.ConditionalScope{{
					Field: "status",
					In:    []string{string(StatusDone), string(StatusCanceled)},
					Scope: capability.ScopeTodoComplete,
				}},
				EmittedEvents: []string{outbox.TopicTodoUpdated, outbox.TopicTodoCompleted}, TargetType: "todo", Mutating: true, WorkspaceScoped: true,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input updateTodoInput
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				if input.StatusLabelID.Set && !input.StatusLabelID.IsNull {
					labelID, err := parseCapabilityID("status_label_id", input.StatusLabelID.Value)
					if err != nil {
						return nil, err
					}
					label, err := statusLabels.Get(ctx, call.Principal, labelID)
					if err != nil {
						return nil, err
					}
					if label.Bucket.IsClosed() && !call.HasScope(capability.ScopeTodoComplete) {
						return nil, platform.NewForbidden("changing a Todo into a closed state requires workspace.todo.complete")
					}
				}
				update, err := updateInputFromDTO(input, call)
				if err != nil {
					return nil, err
				}
				item, err := todos.Update(ctx, call.Principal, platform.ID(input.TodoID), input.ExpectedRevision, update)
				if err != nil {
					return nil, err
				}
				return toTodoDTO(item), nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name: CapabilityTodoComplete, Title: "Complete Todo", Description: "Mark an active Todo done with optimistic revision locking.",
				InputSchema:  capability.ObjectSchema(map[string]any{"todo_id": inputID, "expected_revision": expectedRevision}, "todo_id", "expected_revision"),
				OutputSchema: todoSchema, RequiredScope: capability.ScopeTodoComplete, Idempotency: capability.IdempotencyOptional,
				EmittedEvents: []string{outbox.TopicTodoCompleted}, TargetType: "todo", Mutating: true, WorkspaceScoped: true, AllowedActors: actorUserSystemMCP,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input revisionActionInput
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				item, err := todos.Complete(ctx, call.Principal, platform.ID(input.TodoID), input.ExpectedRevision)
				if err != nil {
					return nil, err
				}
				return toTodoDTO(item), nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name: CapabilityTodoReopen, Title: "Reopen Todo", Description: "Reopen a completed or canceled Todo with optimistic revision locking.",
				InputSchema:  capability.ObjectSchema(map[string]any{"todo_id": inputID, "expected_revision": expectedRevision}, "todo_id", "expected_revision"),
				OutputSchema: todoSchema, RequiredScope: capability.ScopeTodoComplete, Idempotency: capability.IdempotencyOptional,
				EmittedEvents: []string{outbox.TopicTodoReopened}, TargetType: "todo", Mutating: true, WorkspaceScoped: true, AllowedActors: actorUserSystemMCP,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input revisionActionInput
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				item, err := todos.Reopen(ctx, call.Principal, platform.ID(input.TodoID), input.ExpectedRevision)
				if err != nil {
					return nil, err
				}
				return toTodoDTO(item), nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name: CapabilityTodoDelete, Title: "Delete Todo", Description: "Soft-delete a Todo with optimistic revision locking.",
				InputSchema:   capability.ObjectSchema(map[string]any{"todo_id": inputID, "expected_revision": expectedRevision}, "todo_id", "expected_revision"),
				OutputSchema:  capability.ObjectSchema(map[string]any{"id": capability.StringSchema(), "deleted": capability.BooleanSchema(), "revision": capability.IntegerSchema()}, "id", "deleted", "revision"),
				RequiredScope: capability.ScopeTodoWrite, Idempotency: capability.IdempotencyOptional,
				EmittedEvents: []string{outbox.TopicTodoDeleted}, TargetType: "todo", Mutating: true, WorkspaceScoped: true, AllowedActors: actorUserOrSystem,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input revisionActionInput
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				current, err := todos.Get(ctx, call.Principal, platform.ID(input.TodoID))
				if err != nil {
					return nil, err
				}
				if err := todos.Delete(ctx, call.Principal, platform.ID(input.TodoID), input.ExpectedRevision); err != nil {
					return nil, err
				}
				return DeleteTodoDTO{ID: input.TodoID, Deleted: true, Revision: current.Revision.Next()}, nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name: CapabilityTodoLink, Title: "Link Todo", Description: "Attach a website URL or generic workspace-scoped reference to a Todo.",
				InputSchema: capability.ObjectSchema(map[string]any{
					"todo_id": inputID, "expected_revision": expectedRevision, "relation": capability.StringSchema(),
					"target_type": capability.StringSchema(), "target_id": capability.StringSchema(),
					"target_revision": capability.NullableIntegerSchema(), "label_snapshot": capability.NullableStringSchema(),
				}, "todo_id", "expected_revision", "relation", "target_type", "target_id"),
				OutputSchema:  capability.ObjectSchema(map[string]any{"todo": todoSchema, "link": linkSchema}, "todo", "link"),
				RequiredScope: capability.ScopeTodoWrite, Idempotency: capability.IdempotencyRequired,
				EmittedEvents: []string{outbox.TopicTodoUpdated}, TargetType: "todo", Mutating: true, WorkspaceScoped: true,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input linkTodoInput
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				item, link, err := links.Add(ctx, call.Principal, platform.ID(input.TodoID), input.ExpectedRevision, AddLinkInput{
					Relation: input.Relation, TargetType: input.TargetType, TargetID: input.TargetID,
					TargetRevision: input.TargetRevision, LabelSnapshot: input.LabelSnapshot,
				})
				if err != nil {
					return nil, err
				}
				return LinkResultDTO{Todo: toTodoDTO(item), Link: toLinkDTO(link)}, nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name: CapabilityTodoUnlink, Title: "Unlink Todo", Description: "Remove a generic Todo link and increment the Todo revision.",
				InputSchema:   capability.ObjectSchema(map[string]any{"todo_id": inputID, "link_id": inputID, "expected_revision": expectedRevision}, "todo_id", "link_id", "expected_revision"),
				OutputSchema:  capability.ObjectSchema(map[string]any{"todo": todoSchema, "removed_link_id": capability.StringSchema()}, "todo", "removed_link_id"),
				RequiredScope: capability.ScopeTodoWrite, Idempotency: capability.IdempotencyOptional,
				EmittedEvents: []string{outbox.TopicTodoUpdated}, TargetType: "todo", Mutating: true, WorkspaceScoped: true,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input unlinkTodoInput
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				item, err := links.Remove(ctx, call.Principal, platform.ID(input.TodoID), platform.ID(input.LinkID), input.ExpectedRevision)
				if err != nil {
					return nil, err
				}
				return UnlinkResultDTO{Todo: toTodoDTO(item), RemovedLinkID: input.LinkID}, nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name: CapabilityTodoListLinks, Title: "List Todo Links", Description: "List generic links attached to one active Todo.",
				InputSchema:  capability.ObjectSchema(map[string]any{"todo_id": inputID}, "todo_id"),
				OutputSchema: linkListSchema, RequiredScope: capability.ScopeTodoRead, Idempotency: capability.IdempotencyNone,
				EmittedEvents: []string{}, TargetType: "todo", WorkspaceScoped: true,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input todoIDInput
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				items, err := links.List(ctx, call.Principal, platform.ID(input.TodoID))
				if err != nil {
					return nil, err
				}
				return LinkListDTO{Items: toLinkDTOs(items)}, nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name: CapabilityTodoListActivities, Title: "List Todo Activities", Description: "List bounded activity records for one active Todo.",
				InputSchema:  capability.ObjectSchema(map[string]any{"todo_id": inputID, "limit": capability.IntegerSchema()}, "todo_id"),
				OutputSchema: activityListSchema, RequiredScope: capability.ScopeTodoRead, Idempotency: capability.IdempotencyNone,
				EmittedEvents: []string{}, TargetType: "todo", WorkspaceScoped: true,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input listActivitiesInput
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				items, err := todos.ListActivities(ctx, call.Principal, platform.ID(input.TodoID), input.Limit)
				if err != nil {
					return nil, err
				}
				return TodoActivityListDTO{Items: toActivityDTOs(items)}, nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name: CapabilityTodoAddActivity, Title: "Add Todo Activity", Description: "Append a user-visible comment activity to a Todo.",
				InputSchema:  capability.ObjectSchema(map[string]any{"todo_id": inputID, "expected_revision": expectedRevision, "body": capability.StringSchema()}, "todo_id", "expected_revision", "body"),
				OutputSchema: todoSchema, RequiredScope: capability.ScopeTodoWrite, Idempotency: capability.IdempotencyRequired,
				EmittedEvents: []string{outbox.TopicTodoActivityAdded}, TargetType: "todo", Mutating: true, WorkspaceScoped: true, AllowedActors: actorUserSystemMCP,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input addActivityInput
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				item, err := todos.AddActivity(ctx, call.Principal, platform.ID(input.TodoID), input.ExpectedRevision, AddActivityInput{Body: input.Body})
				if err != nil {
					return nil, err
				}
				return toTodoDTO(item), nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name: CapabilityTodoSearchTags, Title: "Search Tags", Description: "Search workspace tags by normalized substring with a bounded result count.",
				InputSchema:  capability.ObjectSchema(map[string]any{"q": capability.StringSchema(), "limit": capability.IntegerSchema()}),
				OutputSchema: tagListSchema, RequiredScope: capability.ScopeTagRead, Idempotency: capability.IdempotencyNone,
				EmittedEvents: []string{}, TargetType: "tag", WorkspaceScoped: true,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input nearTextInput
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				collection, err := tags.Search(ctx, call.Principal, input.Query, input.Limit)
				if err != nil {
					return nil, err
				}
				return toTagListDTO(collection), nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name: CapabilityTodoReorderTags, Title: "Reorder Tags", Description: "Replace the workspace tag display order with optimistic revision locking.",
				InputSchema: capability.ObjectSchema(map[string]any{
					"tag_ids":           capability.ArraySchema(capability.StringSchema()),
					"expected_revision": expectedRevision,
				}, "tag_ids", "expected_revision"),
				OutputSchema: tagListSchema, RequiredScope: capability.ScopeTagWrite, Idempotency: capability.IdempotencyOptional,
				EmittedEvents: []string{outbox.TopicTagOrderUpdated}, TargetType: "tag", Mutating: true, WorkspaceScoped: true, AllowedActors: actorUserSystemMCP,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input reorderTagsInput
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				ids := make([]platform.ID, 0, len(input.TagIDs))
				for _, raw := range input.TagIDs {
					id, err := parseCapabilityID("tag_ids", raw)
					if err != nil {
						return nil, err
					}
					ids = append(ids, id)
				}
				collection, err := tags.Reorder(ctx, call.Principal, ids, input.ExpectedRevision)
				if err != nil {
					return nil, err
				}
				return toTagListDTO(collection), nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name: CapabilityTodoReplaceTags, Title: "Replace Todo Tags", Description: "Replace all tag associations on one Todo with optimistic revision locking.",
				InputSchema:  capability.ObjectSchema(map[string]any{"todo_id": inputID, "expected_revision": expectedRevision, "tag_ids": capability.ArraySchema(capability.StringSchema())}, "todo_id", "expected_revision", "tag_ids"),
				OutputSchema: todoSchema, RequiredScope: capability.ScopeTodoWrite, Idempotency: capability.IdempotencyOptional,
				EmittedEvents: []string{outbox.TopicTodoTagsReplaced}, TargetType: "todo", Mutating: true, WorkspaceScoped: true,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input replaceTagsInput
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				if !input.TagIDs.Set || input.TagIDs.IsNull {
					return nil, platform.NewValidation("tag_ids", "required", "tag_ids must be an array")
				}
				tagIDs := make([]platform.ID, 0, len(input.TagIDs.Value))
				for _, raw := range input.TagIDs.Value {
					id, err := parseCapabilityID("tag_ids", raw)
					if err != nil {
						return nil, err
					}
					tagIDs = append(tagIDs, id)
				}
				item, err := todos.ReplaceTags(ctx, call.Principal, platform.ID(input.TodoID), input.ExpectedRevision, tagIDs)
				if err != nil {
					return nil, err
				}
				return toTodoDTO(item), nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name: CapabilityTodoCreateTag, Title: "Create Tag", Description: "Ensure one normalized workspace tag exists.",
				InputSchema:  capability.ObjectSchema(map[string]any{"name": tagNameInputSchema}, "name"),
				OutputSchema: tagSchema, RequiredScope: capability.ScopeTagWrite, Idempotency: capability.IdempotencyOptional,
				EmittedEvents: []string{outbox.TopicTagCreated}, TargetType: "tag", Mutating: true, WorkspaceScoped: true, AllowedActors: actorUserSystemMCP,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input createTagInput
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				items, err := tags.Ensure(ctx, call.Principal, []string{input.Name})
				if err != nil {
					return nil, err
				}
				if len(items) != 1 {
					return nil, platform.NewValidation("name", "invalid", "tag creation returned an unexpected result")
				}
				return toTagDTO(items[0]), nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name: CapabilityTodoRenameTag, Title: "Rename Tag", Description: "Rename a workspace tag and refresh affected Todo search projections.",
				InputSchema:  capability.ObjectSchema(map[string]any{"tag_id": inputID, "expected_revision": expectedRevision, "name": tagNameInputSchema}, "tag_id", "expected_revision", "name"),
				OutputSchema: tagSchema, RequiredScope: capability.ScopeTagWrite, Idempotency: capability.IdempotencyOptional,
				EmittedEvents: []string{outbox.TopicTagRenamed}, TargetType: "tag", Mutating: true, WorkspaceScoped: true, AllowedActors: actorUserSystemMCP,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input renameTagInput
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				item, err := tags.Rename(ctx, call.Principal, platform.ID(input.TagID), input.ExpectedRevision, input.Name)
				if err != nil {
					return nil, err
				}
				return toTagDTO(item), nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name: CapabilityTodoMergeTags, Title: "Merge Tags", Description: "Merge source tags into an existing or newly created target tag.",
				InputSchema: capability.ObjectSchema(map[string]any{
					"source_ids":       capability.ArraySchema(capability.StringSchema()),
					"source_revisions": map[string]any{"type": "object", "additionalProperties": capability.IntegerSchema()},
					"target_id":        capability.StringSchema(),
					"target_revision":  capability.IntegerSchema(),
					"target_name":      capability.StringSchema(),
				}, "source_ids", "source_revisions"),
				OutputSchema:  capability.ObjectSchema(map[string]any{"target": tagSchema, "merged_source_ids": capability.ArraySchema(capability.StringSchema()), "affected_todo_ids": capability.ArraySchema(capability.StringSchema())}, "target", "merged_source_ids", "affected_todo_ids"),
				RequiredScope: capability.ScopeTagWrite, Idempotency: capability.IdempotencyOptional,
				EmittedEvents: []string{outbox.TopicTagCreated, outbox.TopicTagMerged}, TargetType: "tag", Mutating: true, WorkspaceScoped: true, AllowedActors: actorUserSystemMCP,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input mergeTagsInput
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				sourceIDs, err := parseCapabilityIDs("source_ids", input.SourceIDs)
				if err != nil {
					return nil, err
				}
				sourceRevisions := make(map[platform.ID]platform.Revision, len(input.SourceRevisions))
				for rawID, revision := range input.SourceRevisions {
					id, err := parseCapabilityID("source_revisions", rawID)
					if err != nil {
						return nil, err
					}
					sourceRevisions[id] = revision
				}
				var targetID *platform.ID
				if input.TargetID != nil {
					id, err := parseCapabilityID("target_tag_id", *input.TargetID)
					if err != nil {
						return nil, err
					}
					targetID = &id
				}
				result, err := tags.Merge(ctx, call.Principal, MergeInput{
					SourceIDs:               sourceIDs,
					SourceExpectedRevisions: sourceRevisions,
					TargetID:                targetID,
					TargetExpectedRevision:  input.TargetRevision,
					TargetName:              input.TargetName,
				})
				if err != nil {
					return nil, err
				}
				merged := make([]string, 0, len(result.MergedSourceIDs))
				for _, id := range result.MergedSourceIDs {
					merged = append(merged, id.String())
				}
				affected := make([]string, 0, len(result.AffectedTodoIDs))
				for _, id := range result.AffectedTodoIDs {
					affected = append(affected, id.String())
				}
				return MergeTagsDTO{Target: toTagDTO(result.Target), MergedSourceIDs: merged, AffectedTodoIDs: affected}, nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name: CapabilityTodoDeleteTag, Title: "Delete Tag", Description: "Delete a workspace tag and all of its Todo associations.",
				InputSchema:   capability.ObjectSchema(map[string]any{"tag_id": inputID, "expected_revision": expectedRevision}, "tag_id", "expected_revision"),
				OutputSchema:  capability.ObjectSchema(map[string]any{"tag_id": capability.StringSchema(), "deleted": capability.BooleanSchema()}, "tag_id", "deleted"),
				RequiredScope: capability.ScopeTagWrite, Idempotency: capability.IdempotencyOptional,
				EmittedEvents: []string{outbox.TopicTagDeleted}, TargetType: "tag", Mutating: true, WorkspaceScoped: true, AllowedActors: actorUserSystemMCP,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input deleteTagInput
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				if err := tags.Delete(ctx, call.Principal, platform.ID(input.TagID), input.ExpectedRevision); err != nil {
					return nil, err
				}
				return DeleteTagDTO{TagID: input.TagID, Deleted: true}, nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name: CapabilityTodoSetTagColor, Title: "Set Tag Color", Description: "Set the base color for one tag or every tag sharing its category prefix.",
				InputSchema: capability.ObjectSchema(map[string]any{
					"tag_id": inputID, "expected_revision": expectedRevision, "color": capability.StringSchema(),
				}, "tag_id", "expected_revision", "color"),
				OutputSchema: tagSchema, RequiredScope: capability.ScopeTagWrite, Idempotency: capability.IdempotencyOptional,
				EmittedEvents: []string{outbox.TopicTagColorUpdated}, TargetType: "tag", Mutating: true, WorkspaceScoped: true, AllowedActors: actorUserSystemMCP,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input setTagColorInput
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				item, err := tags.SetColor(ctx, call.Principal, platform.ID(input.TagID), input.ExpectedRevision, input.Color)
				if err != nil {
					return nil, err
				}
				return toTagDTO(item), nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name: CapabilityTodoListStatusLabels, Title: "List Todo Status Labels", Description: "List active custom Todo status labels in bucket order.",
				InputSchema: capability.ObjectSchema(map[string]any{}), OutputSchema: statusLabelListSchema,
				RequiredScope: capability.ScopeTodoRead, Idempotency: capability.IdempotencyNone,
				EmittedEvents: []string{}, TargetType: "todo_status", WorkspaceScoped: true,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				items, err := statusLabels.List(ctx, call.Principal)
				if err != nil {
					return nil, err
				}
				return StatusLabelListDTO{Items: toStatusLabelDTOs(items)}, nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name: CapabilityTodoCreateStatusLabel, Title: "Create Todo Status Label", Description: "Create a custom Todo status display label bound to one lifecycle bucket.",
				InputSchema: capability.ObjectSchema(map[string]any{
					"name": capability.StringSchema(), "bucket": capability.EnumSchema(string(StatusOpen), string(StatusDoing), string(StatusWaiting), string(StatusBlocked), string(StatusDone), string(StatusCanceled)),
				}, "name", "bucket"),
				OutputSchema: statusLabelSchema, RequiredScope: capability.ScopeTodoWrite, Idempotency: capability.IdempotencyOptional,
				EmittedEvents: []string{outbox.TopicTodoStatusLabelCreated}, TargetType: "todo_status", Mutating: true, WorkspaceScoped: true, AllowedActors: actorUserOrSystem,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input createStatusLabelInput
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				item, err := statusLabels.Create(ctx, call.Principal, input.Name, Status(input.Bucket))
				if err != nil {
					return nil, err
				}
				return toStatusLabelDTO(item), nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name: CapabilityTodoRenameStatusLabel, Title: "Rename Todo Status Label", Description: "Rename a custom Todo status display label with optimistic revision locking.",
				InputSchema: capability.ObjectSchema(map[string]any{
					"status_label_id": inputID, "expected_revision": expectedRevision, "name": capability.StringSchema(),
				}, "status_label_id", "expected_revision", "name"),
				OutputSchema: statusLabelSchema, RequiredScope: capability.ScopeTodoWrite, Idempotency: capability.IdempotencyOptional,
				EmittedEvents: []string{outbox.TopicTodoStatusLabelRenamed}, TargetType: "todo_status", Mutating: true, WorkspaceScoped: true, AllowedActors: actorUserOrSystem,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input renameStatusLabelInput
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				item, err := statusLabels.Rename(ctx, call.Principal, platform.ID(input.StatusLabelID), input.ExpectedRevision, input.Name)
				if err != nil {
					return nil, err
				}
				return toStatusLabelDTO(item), nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name: CapabilityTodoArchiveStatusLabel, Title: "Archive Todo Status Label", Description: "Archive an unused custom Todo status label.",
				InputSchema: capability.ObjectSchema(map[string]any{
					"status_label_id": inputID, "expected_revision": expectedRevision,
				}, "status_label_id", "expected_revision"),
				OutputSchema: capability.ObjectSchema(map[string]any{
					"status_label_id": capability.StringSchema(), "archived": capability.BooleanSchema(),
				}, "status_label_id", "archived"),
				RequiredScope: capability.ScopeTodoWrite, Idempotency: capability.IdempotencyOptional,
				EmittedEvents: []string{outbox.TopicTodoStatusLabelArchived}, TargetType: "todo_status", Mutating: true, WorkspaceScoped: true, AllowedActors: actorUserOrSystem,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input archiveStatusLabelInput
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				if err := statusLabels.Archive(ctx, call.Principal, platform.ID(input.StatusLabelID), input.ExpectedRevision); err != nil {
					return nil, err
				}
				return ArchiveStatusLabelDTO{StatusLabelID: input.StatusLabelID, Archived: true}, nil
			},
		},
	}
}

func updateSchema(todoID, expectedRevision any) json.RawMessage {
	return capability.ObjectSchema(map[string]any{
		"todo_id": todoID, "expected_revision": expectedRevision,
		"title": capability.StringSchema(), "note": capability.NullableStringSchema(),
		"next_action": capability.NullableStringSchema(), "acceptance_criteria": capability.NullableStringSchema(),
		"status": capability.StringSchema(), "status_label_id": capability.NullableStringSchema(), "status_reason": capability.NullableStringSchema(),
		"priority": capability.NullableStringSchema(), "due_kind": capability.StringSchema(),
		"due_day": capability.NullableIntegerSchema(), "due_at_ms": capability.NullableIntegerSchema(),
		"remind_at_ms": capability.NullableIntegerSchema(), "owner_user_id": capability.NullableStringSchema(),
	}, "todo_id", "expected_revision")
}

func capabilityListTodos(ctx context.Context, service *Service, call capability.Call) (TodoPageDTO, error) {
	var input listTodosInput
	if err := capability.DecodeObject(call.Input, &input); err != nil {
		return TodoPageDTO{}, err
	}
	listInput := ListInput{
		SourceID: input.SourceID, Query: input.Q, Limit: input.Limit, Cursor: input.Cursor,
		TagsAll: input.TagsAll, TagsAny: input.TagsAny, TagsNone: input.TagsNone,
		Due: DueFilter{DayFrom: input.DueDayFrom, DayTo: input.DueDayTo},
	}
	for _, raw := range input.Statuses {
		listInput.Statuses = append(listInput.Statuses, Status(raw))
	}
	for _, raw := range input.SourceTypes {
		listInput.SourceTypes = append(listInput.SourceTypes, SourceType(raw))
	}
	if input.DueKind != nil {
		kind := DueKind(*input.DueKind)
		listInput.Due.Kind = &kind
	}
	if input.DueAtFromMs != nil {
		at, err := millisToTime("due_at_from_ms", *input.DueAtFromMs)
		if err != nil {
			return TodoPageDTO{}, err
		}
		listInput.Due.AtFrom = &at
	}
	if input.DueAtToMs != nil {
		at, err := millisToTime("due_at_to_ms", *input.DueAtToMs)
		if err != nil {
			return TodoPageDTO{}, err
		}
		listInput.Due.AtTo = &at
	}
	if input.OwnerUserID != nil || input.OwnerUnassigned {
		owner := &OwnerFilter{Unassigned: input.OwnerUnassigned}
		if input.OwnerUserID != nil {
			id, err := parseCapabilityID("owner_user_id", *input.OwnerUserID)
			if err != nil {
				return TodoPageDTO{}, err
			}
			owner.UserID = &id
		}
		listInput.Owner = owner
	}
	sortSpec, err := ParseSort(input.Sort)
	if err != nil {
		return TodoPageDTO{}, err
	}
	listInput.Sort = sortSpec
	page, err := service.List(ctx, call.Principal, listInput)
	if err != nil {
		return TodoPageDTO{}, err
	}
	items := make([]TodoDTO, 0, len(page.Items))
	for _, item := range page.Items {
		items = append(items, toTodoDTO(item))
	}
	var cursor *string
	if page.NextCursor != "" {
		value := page.NextCursor
		cursor = &value
	}
	return TodoPageDTO{Items: items, NextCursor: cursor, HasMore: page.HasMore}, nil
}

func createInputFromDTO(input createTodoInput) (CreateInput, error) {
	title, err := requiredCreateString("title", input.Title)
	if err != nil {
		return CreateInput{}, err
	}
	statusRaw, err := optionalCreateString("status", input.Status)
	if err != nil {
		return CreateInput{}, err
	}
	priorityRaw, err := optionalCreateString("priority", input.Priority)
	if err != nil {
		return CreateInput{}, err
	}
	dueKindRaw, err := optionalCreateString("due_kind", input.DueKind)
	if err != nil {
		return CreateInput{}, err
	}
	dueDay, err := optionalCreateInt64("due_day", input.DueDay)
	if err != nil {
		return CreateInput{}, err
	}
	dueAtMs, err := optionalCreateInt64("due_at_ms", input.DueAtMs)
	if err != nil {
		return CreateInput{}, err
	}
	due, err := dueFromFields(dueKindRaw, dueDay, dueAtMs)
	if err != nil {
		return CreateInput{}, err
	}
	remindAtMs, err := optionalCreateInt64("remind_at_ms", input.RemindAtMs)
	if err != nil {
		return CreateInput{}, err
	}
	var remindAt *time.Time
	if remindAtMs != nil {
		value, err := millisToTime("remind_at_ms", *remindAtMs)
		if err != nil {
			return CreateInput{}, err
		}
		remindAt = &value
	}
	ownerRaw, err := optionalCreateString("owner_user_id", input.OwnerUserID)
	if err != nil {
		return CreateInput{}, err
	}
	var owner *platform.ID
	if ownerRaw != nil {
		id, err := parseCapabilityID("owner_user_id", *ownerRaw)
		if err != nil {
			return CreateInput{}, err
		}
		owner = &id
	}
	status := Status("")
	if statusRaw != nil {
		status = Status(*statusRaw)
	}
	var priority *Priority
	if priorityRaw != nil {
		value := Priority(*priorityRaw)
		priority = &value
	}
	sourceTypeRaw, err := optionalCreateString("source_type", input.SourceType)
	if err != nil {
		return CreateInput{}, err
	}
	sourceID, err := optionalCreateString("source_id", input.SourceID)
	if err != nil {
		return CreateInput{}, err
	}
	source := Source{ID: sourceID}
	if sourceTypeRaw != nil {
		source.Type = SourceType(*sourceTypeRaw)
	}
	tagNames, err := optionalCreateStrings("tag_names", input.TagNames)
	if err != nil {
		return CreateInput{}, err
	}
	var statusLabelID *platform.ID
	if input.StatusLabelID.Set && !input.StatusLabelID.IsNull {
		id, err := parseCapabilityID("status_label_id", input.StatusLabelID.Value)
		if err != nil {
			return CreateInput{}, err
		}
		statusLabelID = &id
	}
	return CreateInput{
		Title: title, Note: optionalCreateNullableString(input.Note),
		NextAction:         optionalCreateNullableString(input.NextAction),
		AcceptanceCriteria: optionalCreateNullableString(input.AcceptanceCriteria),
		Status:             status, StatusLabelID: statusLabelID, StatusReason: optionalCreateNullableString(input.StatusReason),
		Priority: priority, Due: due, RemindAt: remindAt, Source: source,
		OwnerUserID: owner, TagNames: tagNames,
	}, nil
}

func requiredCreateString(field string, value capability.OptionalField[string]) (string, error) {
	if !value.Set {
		return "", platform.NewValidation(field, "required", field+" is required")
	}
	if value.IsNull {
		return "", platform.NewValidation(field, "invalid", field+" cannot be null")
	}
	return value.Value, nil
}

func optionalCreateNullableString(value capability.OptionalField[string]) *string {
	if !value.Set || value.IsNull {
		return nil
	}
	copied := value.Value
	return &copied
}

func optionalCreateString(field string, value capability.OptionalField[string]) (*string, error) {
	if !value.Set {
		return nil, nil
	}
	if value.IsNull {
		return nil, platform.NewValidation(field, "invalid", field+" cannot be null")
	}
	copied := value.Value
	return &copied, nil
}

func optionalCreateInt64(field string, value capability.OptionalField[int64]) (*int64, error) {
	if !value.Set {
		return nil, nil
	}
	if value.IsNull {
		return nil, platform.NewValidation(field, "invalid", field+" cannot be null")
	}
	copied := value.Value
	return &copied, nil
}

func optionalCreateStrings(field string, value capability.OptionalField[[]string]) ([]string, error) {
	if !value.Set {
		return nil, nil
	}
	if value.IsNull {
		return nil, platform.NewValidation(field, "invalid", field+" cannot be null")
	}
	return append([]string(nil), value.Value...), nil
}

func updateInputFromDTO(input updateTodoInput, call capability.Call) (UpdateInput, error) {
	var result UpdateInput
	if input.Title.Set {
		if input.Title.IsNull {
			return UpdateInput{}, platform.NewValidation("title", "required", "title cannot be null")
		}
		result.Title = Some(input.Title.Value)
	}
	if input.Note.Set {
		result.Note = optionalStringField(input.Note)
	}
	if input.NextAction.Set {
		result.NextAction = optionalStringField(input.NextAction)
	}
	if input.AcceptanceCriteria.Set {
		result.AcceptanceCriteria = optionalStringField(input.AcceptanceCriteria)
	}
	if input.StatusReason.Set {
		result.StatusReason = optionalStringField(input.StatusReason)
	}
	if input.Status.Set {
		if input.Status.IsNull {
			return UpdateInput{}, platform.NewValidation("status", "required", "status cannot be null")
		}
		if Status(input.Status.Value).IsClosed() && !call.HasScope(capability.ScopeTodoComplete) {
			return UpdateInput{}, platform.NewForbidden("changing a Todo into a closed state requires workspace.todo.complete")
		}
		result.Status = Some(Status(input.Status.Value))
	}
	if input.StatusLabelID.Set {
		if input.StatusLabelID.IsNull {
			result.StatusLabelID = Some[*platform.ID](nil)
		} else {
			id, err := parseCapabilityID("status_label_id", input.StatusLabelID.Value)
			if err != nil {
				return UpdateInput{}, err
			}
			result.StatusLabelID = Some(&id)
		}
	}
	if input.Priority.Set {
		if input.Priority.IsNull {
			result.Priority = Some[*Priority](nil)
		} else {
			value := Priority(input.Priority.Value)
			result.Priority = Some(&value)
		}
	}
	if input.OwnerUserID.Set {
		if input.OwnerUserID.IsNull {
			result.OwnerUserID = Some[*platform.ID](nil)
		} else {
			id, err := parseCapabilityID("owner_user_id", input.OwnerUserID.Value)
			if err != nil {
				return UpdateInput{}, err
			}
			result.OwnerUserID = Some(&id)
		}
	}
	if input.DueKind.Set || input.DueDay.Set || input.DueAtMs.Set {
		if !input.DueKind.Set || input.DueKind.IsNull {
			return UpdateInput{}, platform.NewValidation("due_kind", "required", "due_kind is required when updating due fields")
		}
		due := Due{Kind: DueKind(input.DueKind.Value)}
		if input.DueDay.Set && !input.DueDay.IsNull {
			value := input.DueDay.Value
			due.Day = &value
		}
		if input.DueAtMs.Set && !input.DueAtMs.IsNull {
			value, err := millisToTime("due_at_ms", input.DueAtMs.Value)
			if err != nil {
				return UpdateInput{}, err
			}
			due.At = &value
		}
		result.Due = Some(due)
	}
	if input.RemindAtMs.Set {
		if input.RemindAtMs.IsNull {
			result.RemindAt = Some[*time.Time](nil)
		} else {
			value, err := millisToTime("remind_at_ms", input.RemindAtMs.Value)
			if err != nil {
				return UpdateInput{}, err
			}
			result.RemindAt = Some(&value)
		}
	}
	return result, nil
}

func dueFromFields(kind *string, day, atMs *int64) (Due, error) {
	due := Due{Kind: DueNone}
	if kind != nil {
		due.Kind = DueKind(*kind)
	}
	if day != nil {
		value := *day
		due.Day = &value
	}
	if atMs != nil {
		value, err := millisToTime("due_at_ms", *atMs)
		if err != nil {
			return Due{}, err
		}
		due.At = &value
	}
	return due, nil
}

func optionalStringField(field capability.OptionalField[string]) Optional[*string] {
	if field.IsNull {
		return Some[*string](nil)
	}
	value := field.Value
	return Some(&value)
}

func millisToTime(field string, ms int64) (time.Time, error) {
	if ms <= 0 {
		return time.Time{}, platform.NewValidation(field, "invalid", field+" must be a positive Unix millisecond timestamp")
	}
	return platform.NormalizeTime(platform.TimeFromMillis(ms)), nil
}

func parseCapabilityID(field, raw string) (platform.ID, error) {
	id, err := platform.ParseID(raw)
	if err != nil {
		return "", platform.NewValidation(field, "invalid", field+" must be a canonical ULID")
	}
	return id, nil
}

func parseCapabilityIDs(field string, raw []string) ([]platform.ID, error) {
	ids := make([]platform.ID, 0, len(raw))
	for _, value := range raw {
		id, err := parseCapabilityID(field, value)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func toTodoDTO(item Todo) TodoDTO {
	tags := toTagDTOs(item.Tags)
	statusLabel := DefaultStatusLabel(item.Status)
	if item.StatusLabel != nil && item.StatusLabel.Bucket == item.Status {
		statusLabel = item.StatusLabel.Name
	}
	dto := TodoDTO{
		ID: item.ID.String(), WorkspaceID: item.WorkspaceID.String(),
		Title: item.Title, Note: item.Note, NextAction: item.NextAction,
		AcceptanceCriteria: item.AcceptanceCriteria, Status: string(item.Status),
		StatusLabel: statusLabel, StatusReason: item.StatusReason, DueKind: string(item.Due.Kind),
		SourceType: string(item.Source.Type), SourceID: item.Source.ID,
		CreatedByType: string(item.CreatedBy.Type), CreatedByID: item.CreatedBy.ID,
		Revision: item.Revision, CreatedAtMs: platform.UnixMillis(item.CreatedAt),
		UpdatedAtMs: platform.UnixMillis(item.UpdatedAt), Tags: tags,
	}
	if item.Links != nil {
		linkDTOs := toLinkDTOs(item.Links)
		dto.Links = &linkDTOs
	}
	if item.StatusLabelID != nil {
		value := item.StatusLabelID.String()
		dto.StatusLabelID = &value
	}
	if item.OwnerUserID != nil {
		value := item.OwnerUserID.String()
		dto.OwnerUserID = &value
	}
	if item.Priority != nil {
		value := string(*item.Priority)
		dto.Priority = &value
	}
	if item.Due.Day != nil {
		value := *item.Due.Day
		dto.DueDay = &value
	}
	if item.Due.At != nil {
		value := platform.UnixMillis(*item.Due.At)
		dto.DueAtMs = &value
	}
	if item.RemindAt != nil {
		value := platform.UnixMillis(*item.RemindAt)
		dto.RemindAtMs = &value
	}
	if item.ClosedAt != nil {
		value := platform.UnixMillis(*item.ClosedAt)
		dto.ClosedAtMs = &value
	}
	if item.DeletedAt != nil {
		value := platform.UnixMillis(*item.DeletedAt)
		dto.DeletedAtMs = &value
	}
	return dto
}

func toActivityDTOs(items []Activity) []TodoActivityDTO {
	result := make([]TodoActivityDTO, 0, len(items))
	for _, item := range items {
		result = append(result, toActivityDTO(item))
	}
	return result
}

func toActivityDTO(item Activity) TodoActivityDTO {
	var data json.RawMessage
	if len(item.Data) > 0 {
		data = append(json.RawMessage(nil), item.Data...)
	}
	return TodoActivityDTO{
		ID:          item.ID.String(),
		WorkspaceID: item.WorkspaceID.String(),
		TodoID:      item.TodoID.String(),
		Kind:        string(item.Kind),
		ActorType:   string(item.Actor.Type),
		ActorID:     item.Actor.ID,
		Body:        item.Body,
		Data:        data,
		CreatedAtMs: platform.UnixMillis(item.CreatedAt),
	}
}

func toTagListDTO(collection TagCollection) TagListDTO {
	return TagListDTO{Items: toTagDTOs(collection.Items), Revision: collection.Revision}
}

func toTagDTOs(items []Tag) []TagDTO {
	result := make([]TagDTO, 0, len(items))
	for _, item := range items {
		result = append(result, toTagDTO(item))
	}
	return result
}

func toTagDTO(item Tag) TagDTO {
	var category *string
	value := item.Name
	categoryName := strings.TrimSpace(item.CategoryName)
	if separator := strings.Index(item.Name, "::"); separator > 0 && strings.LastIndex(item.Name, "::") == separator {
		if categoryName == "" {
			categoryName = strings.TrimSpace(item.Name[:separator])
		}
		value = strings.TrimSpace(item.Name[separator+2:])
	}
	if categoryName != "" {
		prefix := categoryName
		category = &prefix
	}
	color := item.Color
	if color == "" {
		color = TagColorPalette[0]
	}
	return TagDTO{
		ID: item.ID.String(), WorkspaceID: item.WorkspaceID.String(), Name: item.Name,
		NormalizedKey: item.NormalizedKey, Category: category, Value: value, Color: color,
		Revision: item.Revision, CreatedAtMs: platform.UnixMillis(item.CreatedAt), UpdatedAtMs: platform.UnixMillis(item.UpdatedAt),
	}
}

func toStatusLabelDTOs(items []StatusLabel) []StatusLabelDTO {
	result := make([]StatusLabelDTO, 0, len(items))
	for _, item := range items {
		result = append(result, toStatusLabelDTO(item))
	}
	return result
}

func toStatusLabelDTO(item StatusLabel) StatusLabelDTO {
	var archivedAt *int64
	if item.ArchivedAt != nil {
		value := platform.UnixMillis(*item.ArchivedAt)
		archivedAt = &value
	}
	return StatusLabelDTO{
		ID: item.ID.String(), WorkspaceID: item.WorkspaceID.String(), Name: item.Name,
		NormalizedKey: item.NormalizedKey, Bucket: string(item.Bucket), Revision: item.Revision,
		CreatedAtMs: platform.UnixMillis(item.CreatedAt), UpdatedAtMs: platform.UnixMillis(item.UpdatedAt),
		ArchivedAtMs: archivedAt,
	}
}

func toLinkDTOs(items []Link) []TodoLinkDTO {
	result := make([]TodoLinkDTO, 0, len(items))
	for _, item := range items {
		result = append(result, toLinkDTO(item))
	}
	return result
}

func toLinkDTO(item Link) TodoLinkDTO {
	return TodoLinkDTO{
		ID: item.ID.String(), WorkspaceID: item.WorkspaceID.String(), TodoID: item.TodoID.String(),
		Relation: item.Relation, TargetType: item.TargetType, TargetID: item.TargetID,
		TargetRevision: item.TargetRevision, LabelSnapshot: item.LabelSnapshot,
		CreatedByType: string(item.CreatedBy.Type), CreatedByID: item.CreatedBy.ID,
		CreatedAtMs: platform.UnixMillis(item.CreatedAt),
	}
}
