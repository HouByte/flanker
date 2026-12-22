package capability

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/HouByte/flanker/internal/identity"
)

func testDescriptor(name string) Descriptor {
	return Descriptor{
		Name:          name,
		Title:         "Test capability",
		Description:   "Exercises registry validation.",
		InputSchema:   ObjectSchema(map[string]any{}),
		OutputSchema:  ObjectSchema(map[string]any{}),
		Idempotency:   IdempotencyNone,
		EmittedEvents: []string{},
	}
}

func TestRegistryStoresImmutableDescriptorCopies(t *testing.T) {
	descriptor := testDescriptor("todo.example")
	descriptor.EmittedEvents = []string{"todo.updated"}
	handler := func(_ context.Context, _ Call) (any, error) { return map[string]any{"ok": true}, nil }

	registry, err := NewRegistry(Definition{Descriptor: descriptor, Handler: handler})
	if err != nil {
		t.Fatalf("NewRegistry() error = %v", err)
	}

	descriptor.InputSchema[0] = '['
	descriptor.EmittedEvents[0] = "tampered"

	got, ok := registry.Get("todo.example")
	if !ok {
		t.Fatal("registered capability was not found")
	}
	var schema map[string]any
	if err := json.Unmarshal(got.Descriptor.InputSchema, &schema); err != nil {
		t.Fatalf("registered input schema was corrupted: %v", err)
	}
	if got.Descriptor.EmittedEvents[0] != "todo.updated" {
		t.Fatalf("emitted events were mutated through caller slice: %+v", got.Descriptor.EmittedEvents)
	}

	got.Descriptor.EmittedEvents[0] = "mutated-again"
	again, _ := registry.Get("todo.example")
	if again.Descriptor.EmittedEvents[0] != "todo.updated" {
		t.Fatal("caller mutated registry descriptor through returned copy")
	}
}

func TestRegistryValidatesDefinitionsAndSortsNames(t *testing.T) {
	handler := func(_ context.Context, _ Call) (any, error) { return nil, nil }
	registry, err := NewRegistry(
		Definition{Descriptor: testDescriptor("todo.zeta"), Handler: handler},
		Definition{Descriptor: testDescriptor("todo.alpha"), Handler: handler},
	)
	if err != nil {
		t.Fatalf("NewRegistry() error = %v", err)
	}
	names := registry.Names()
	if len(names) != 2 || names[0] != "todo.alpha" || names[1] != "todo.zeta" {
		t.Fatalf("Names() = %v, want lexical order", names)
	}

	invalid := testDescriptor("todo.invalid")
	invalid.InputSchema = json.RawMessage(`not-json`)
	if _, err := NewRegistry(Definition{Descriptor: invalid, Handler: handler}); err == nil {
		t.Fatal("NewRegistry() accepted invalid schema")
	}
	if _, err := NewRegistry(
		Definition{Descriptor: testDescriptor("todo.same"), Handler: handler},
		Definition{Descriptor: testDescriptor("todo.same"), Handler: handler},
	); err == nil {
		t.Fatal("NewRegistry() accepted duplicate capability names")
	}
	if _, err := NewRegistry(Definition{Descriptor: testDescriptor("todo.missing-handler")}); err == nil {
		t.Fatal("NewRegistry() accepted missing handler")
	}
}

func TestDescriptorActorAndScopeValidation(t *testing.T) {
	descriptor := testDescriptor("todo.actor")
	descriptor.Mutating = true
	descriptor.Idempotency = IdempotencyOptional
	descriptor.WorkspaceScoped = true
	descriptor.RequiredScope = ScopeTodoWrite
	descriptor.TargetType = "todo"
	descriptor.AllowedActors = []identity.ActorType{identity.ActorUser, identity.ActorSystem}
	if err := descriptor.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	if !descriptor.AllowsActor(identity.ActorUser) || descriptor.AllowsActor(identity.ActorAgent) {
		t.Fatal("AllowsActor() did not honor the explicit actor list")
	}
	for _, scope := range AllScopes() {
		if !scope.Valid() {
			t.Fatalf("AllScopes() included invalid scope %q", scope)
		}
	}
	if Scope("unknown").Valid() {
		t.Fatal("unknown scope reported valid")
	}
}

func TestDecodeObjectRejectsUnknownFieldsAndTrailingData(t *testing.T) {
	var input struct {
		Title string `json:"title"`
	}
	if err := DecodeObject(json.RawMessage(`{"title":"ok"}`), &input); err != nil {
		t.Fatalf("DecodeObject() rejected valid input: %v", err)
	}
	if err := DecodeObject(json.RawMessage(`{"title":"ok","extra":true}`), &input); err == nil {
		t.Fatal("DecodeObject() accepted an unknown field")
	}
	if err := DecodeObject(json.RawMessage(`{"title":"ok"} {"title":"again"}`), &input); err == nil {
		t.Fatal("DecodeObject() accepted trailing JSON")
	}
}
