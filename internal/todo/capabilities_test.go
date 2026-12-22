package todo

import (
	"testing"

	"github.com/HouByte/flanker/internal/capability"

	"github.com/HouByte/flanker/internal/outbox"
)

func TestCapabilityDescriptorsEmitKnownEvents(t *testing.T) {
	definitions := CapabilityDefinitions(NewService(nil, nil, nil), NewTagService(nil, nil, nil), NewLinkService(nil, nil, nil, nil))
	known := map[string]struct{}{
		outbox.TopicTodoCreated:       {},
		outbox.TopicTodoUpdated:       {},
		outbox.TopicTodoCompleted:     {},
		outbox.TopicTodoReopened:      {},
		outbox.TopicTodoDeleted:       {},
		outbox.TopicTodoActivityAdded: {},
		outbox.TopicTodoTagsReplaced:  {},
		outbox.TopicTagCreated:        {},
		outbox.TopicTagRenamed:        {},
		outbox.TopicTagMerged:         {},
		outbox.TopicTagDeleted:        {},
		outbox.TopicReminderDue:       {},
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
