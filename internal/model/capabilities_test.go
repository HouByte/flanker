package model

import (
	"testing"

	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/identity"
)

func TestCapabilityDescriptorsAreValidAndScopedToModelScopes(t *testing.T) {
	definitions := CapabilityDefinitions(NewService(nil, nil, nil, nil))
	byName := make(map[string]capability.Descriptor, len(definitions))
	for _, definition := range definitions {
		descriptor := definition.Descriptor
		if err := descriptor.Validate(); err != nil {
			t.Fatalf("descriptor %s is invalid: %v", descriptor.Name, err)
		}
		byName[descriptor.Name] = descriptor
	}

	expected := []string{
		CapabilityModelCatalogGet,
		CapabilityModelSettingsGet,
		CapabilityModelConnectionCreate,
		CapabilityModelConnectionUpdate,
		CapabilityModelConnectionRemove,
		CapabilityModelConnectionUpdateModels,
		CapabilityModelConnectionSyncCatalog,
		CapabilityModelBindingVerify,
		CapabilityModelSlotSet,
	}
	for _, name := range expected {
		if _, ok := byName[name]; !ok {
			t.Fatalf("capability %s is missing", name)
		}
	}
	if len(byName) != len(expected) {
		t.Fatalf("capability count = %d, want %d", len(byName), len(expected))
	}

	for _, name := range []string{
		CapabilityModelCatalogGet,
		CapabilityModelSettingsGet,
	} {
		descriptor := byName[name]
		if descriptor.RequiredScope != capability.ScopeModelRead {
			t.Fatalf("%s required scope = %q, want %q", name, descriptor.RequiredScope, capability.ScopeModelRead)
		}
		if descriptor.Mutating {
			t.Fatalf("%s must not be mutating", name)
		}
	}

	for _, name := range []string{
		CapabilityModelConnectionCreate,
		CapabilityModelConnectionUpdate,
		CapabilityModelConnectionRemove,
		CapabilityModelConnectionUpdateModels,
		CapabilityModelConnectionSyncCatalog,
		CapabilityModelBindingVerify,
		CapabilityModelSlotSet,
	} {
		descriptor := byName[name]
		if descriptor.RequiredScope != capability.ScopeModelWrite {
			t.Fatalf("%s required scope = %q, want %q", name, descriptor.RequiredScope, capability.ScopeModelWrite)
		}
		if !descriptor.Mutating {
			t.Fatalf("%s must be mutating", name)
		}
		if descriptor.Idempotency == capability.IdempotencyNone {
			t.Fatalf("%s must declare idempotency", name)
		}
		for _, actor := range descriptor.AllowedActors {
			if actor != identity.ActorUser {
				t.Fatalf("%s allows actor %q, want user only", name, actor)
			}
		}
	}
}
