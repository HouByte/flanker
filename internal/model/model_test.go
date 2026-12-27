package model

import (
	"testing"

	"github.com/HouByte/flanker/internal/model/catalog"
	"github.com/HouByte/flanker/internal/platform"
)

func TestDefaultConnectionNameFallsBackToVariantThenSequence(t *testing.T) {
	provider, ok := catalog.FindProvider("kimi")
	if !ok {
		t.Fatal("kimi provider is missing from the catalog")
	}
	variant, ok := catalog.FindVariant("kimi", "cn")
	if !ok {
		t.Fatal("kimi cn variant is missing from the catalog")
	}

	if name := DefaultConnectionName(provider, variant, map[string]bool{}); name != "Kimi" {
		t.Fatalf("first name = %q, want Kimi", name)
	}
	taken := map[string]bool{NormalizeNameKey("Kimi"): true}
	if name := DefaultConnectionName(provider, variant, taken); name != "Kimi · 国内" {
		t.Fatalf("variant name = %q, want Kimi · 国内", name)
	}
	taken[NormalizeNameKey("Kimi · 国内")] = true
	if name := DefaultConnectionName(provider, variant, taken); name != "Kimi · 国内 2" {
		t.Fatalf("sequence name = %q, want Kimi · 国内 2", name)
	}
}

func TestSlotLabelsAndValidity(t *testing.T) {
	if !SlotAssistant.Valid() || !SlotQuick.Valid() || !SlotComplex.Valid() || !SlotTranslation.Valid() {
		t.Fatal("documented slots must be valid")
	}
	if SlotKey("embedding").Valid() {
		t.Fatal("unknown slot must not be valid")
	}
	if SlotAssistant.Label() != "默认助手" || SlotQuick.Label() != "快速任务" || SlotComplex.Label() != "复杂任务" || SlotTranslation.Label() != "翻译" {
		t.Fatal("slot labels must match the documented wording")
	}
	if !SlotQuick.FollowsAssistant() || !SlotComplex.FollowsAssistant() || !SlotTranslation.FollowsAssistant() || SlotAssistant.FollowsAssistant() {
		t.Fatal("only quick, complex, and translation slots may follow the assistant slot")
	}
	if len(SlotKeys()) != 4 {
		t.Fatalf("slot keys = %v, want 4 slots", SlotKeys())
	}
}

func TestEffectiveSlotFallsBackToAssistant(t *testing.T) {
	connectionID := platform.ID("01J0000000000000000000000B")
	bindingID := platform.ID("01J0000000000000000000000C")

	settings := Settings{
		Slots: []SlotAssignment{{
			SlotKey:        SlotAssistant,
			ConnectionID:   &connectionID,
			ModelBindingID: &bindingID,
			Revision:       platform.InitialRevision,
		}},
	}

	assistant, ok := settings.EffectiveSlot(SlotAssistant)
	if !ok || assistant.ModelBindingID == nil || *assistant.ModelBindingID != bindingID {
		t.Fatalf("assistant slot = %+v, want the assigned binding", assistant)
	}
	quick, ok := settings.EffectiveSlot(SlotQuick)
	if !ok || quick.ModelBindingID == nil || *quick.ModelBindingID != bindingID {
		t.Fatalf("quick slot = %+v, want the assistant binding", quick)
	}

	settings.Slots = append(settings.Slots, SlotAssignment{
		SlotKey:        SlotQuick,
		ConnectionID:   &connectionID,
		ModelBindingID: &bindingID,
		Revision:       platform.InitialRevision,
	})
	if len(settings.Slots) != 2 {
		t.Fatalf("slot count = %d, want 2", len(settings.Slots))
	}
}
