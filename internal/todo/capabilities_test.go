package todo

import (
	"testing"

	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/identity"

	"github.com/HouByte/flanker/internal/outbox"
)

func TestCapabilityDescriptorsEmitKnownEvents(t *testing.T) {
	definitions := CapabilityDefinitions(NewService(nil, nil, nil), NewTagService(nil, nil, nil), NewLinkService(nil, nil, nil, nil), NewStatusLabelService(nil, nil, nil))
	known := map[string]struct{}{
		outbox.TopicTodoCreated:             {},
		outbox.TopicTodoUpdated:             {},
		outbox.TopicTodoCompleted:           {},
		outbox.TopicTodoReopened:            {},
		outbox.TopicTodoDeleted:             {},
		outbox.TopicTodoActivityAdded:       {},
		outbox.TopicTodoTagsReplaced:        {},
		outbox.TopicTagCreated:              {},
		outbox.TopicTagRenamed:              {},
		outbox.TopicTagMerged:               {},
		outbox.TopicTagDeleted:              {},
		outbox.TopicTagColorUpdated:         {},
		outbox.TopicTagOrderUpdated:         {},
		outbox.TopicTodoStatusLabelCreated:  {},
		outbox.TopicTodoStatusLabelRenamed:  {},
		outbox.TopicTodoStatusLabelArchived: {},
		outbox.TopicReminderDue:             {},
	}

	foundReplaceTags := false
	foundListActivities := false
	for _, definition := range definitions {
		descriptor := definition.Descriptor
		if err := descriptor.Validate(); err != nil {
			t.Fatalf("descriptor %s is invalid: %v", descriptor.Name, err)
		}
		for _, event := range descriptor.EmittedEvents {
			if _, ok := known[event]; !ok {
				t.Errorf("descriptor %s declares unknown event %q", descriptor.Name, event)
			}
		}
		if descriptor.Name == CapabilityTodoListActivities {
			foundListActivities = true
			if descriptor.RequiredScope != capability.ScopeTodoRead || descriptor.Mutating || len(descriptor.EmittedEvents) != 0 {
				t.Fatalf("list_activities descriptor = %+v", descriptor)
			}
		}
		if descriptor.Name == CapabilityTodoReplaceTags {
			foundReplaceTags = true
			if len(descriptor.EmittedEvents) != 1 || descriptor.EmittedEvents[0] != outbox.TopicTodoTagsReplaced {
				t.Fatalf("replace_tags emitted events = %v, want [%s]", descriptor.EmittedEvents, outbox.TopicTodoTagsReplaced)
			}
		}
	}
	if !foundReplaceTags {
		t.Fatalf("capability %s is missing", CapabilityTodoReplaceTags)
	}
	if !foundListActivities {
		t.Fatalf("capability %s is missing", CapabilityTodoListActivities)
	}
}

func TestTodoLifecycleConditionalAndMCPDescriptors(t *testing.T) {
	definitions := CapabilityDefinitions(NewService(nil, nil, nil), NewTagService(nil, nil, nil), NewLinkService(nil, nil, nil, nil), NewStatusLabelService(nil, nil, nil))
	byName := make(map[string]capability.Descriptor, len(definitions))
	for _, definition := range definitions {
		byName[definition.Descriptor.Name] = definition.Descriptor
	}
	update := byName[CapabilityTodoUpdate]
	if len(update.ConditionalScopes) != 1 || update.ConditionalScopes[0].Field != "status" ||
		update.ConditionalScopes[0].Scope != capability.ScopeTodoComplete {
		t.Fatalf("todo.update conditional scopes = %+v", update.ConditionalScopes)
	}
	if len(update.ConditionalScopes[0].In) != 2 || update.ConditionalScopes[0].In[0] != string(StatusDone) ||
		update.ConditionalScopes[0].In[1] != string(StatusCanceled) {
		t.Fatalf("todo.update conditional values = %+v", update.ConditionalScopes[0].In)
	}
	for _, capabilityName := range []string{CapabilityTodoComplete, CapabilityTodoReopen} {
		descriptor := byName[capabilityName]
		if descriptor.RequiredScope != capability.ScopeTodoComplete || !descriptor.AllowsActor(identity.ActorMCPClient) {
			t.Fatalf("%s descriptor = %+v, want complete scope and MCP actor", capabilityName, descriptor)
		}
	}
}
func TestTagDTOFallsBackToLegacyScopedName(t *testing.T) {
	dto := toTagDTO(Tag{
		ID:            "tag_m48",
		WorkspaceID:   "ws_test",
		Name:          "里程碑::v48",
		NormalizedKey: "里程碑::v48",
		Color:         "#112233",
	})
	if dto.Category == nil || *dto.Category != "里程碑" || dto.Value != "v48" {
		t.Fatalf("legacy scoped tag DTO = %+v, want category 里程碑 and value v48", dto)
	}
}
