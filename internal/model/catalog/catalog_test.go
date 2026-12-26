package catalog

import "testing"

func TestCatalogInvariants(t *testing.T) {
	providers := Providers()
	if len(providers) != 15 {
		t.Fatalf("provider count = %d, want 15", len(providers))
	}
	providerKeys := map[string]bool{}
	for _, provider := range providers {
		if provider.Key == "" || provider.Name == "" || provider.Group == "" {
			t.Fatalf("provider has empty identity fields: %+v", provider)
		}
		if providerKeys[provider.Key] {
			t.Fatalf("duplicate provider key %q", provider.Key)
		}
		providerKeys[provider.Key] = true
		if len(provider.Variants) == 0 || len(provider.Models) == 0 {
			t.Fatalf("provider %s must define variants and models", provider.Key)
		}
		variantKeys := map[string]bool{}
		for _, variant := range provider.Variants {
			if variant.Key == "" || variant.Label == "" {
				t.Fatalf("provider %s has invalid variant %+v", provider.Key, variant)
			}
			if variantKeys[variant.Key] {
				t.Fatalf("provider %s has duplicate variant %q", provider.Key, variant.Key)
			}
			variantKeys[variant.Key] = true
			if len(variant.Protocols) == 0 {
				t.Fatalf("provider %s variant %s has no protocols", provider.Key, variant.Key)
			}
		}
		modelIDs := map[string]bool{}
		for _, model := range provider.Models {
			if model.ID == "" || model.Name == "" {
				t.Fatalf("provider %s has invalid model %+v", provider.Key, model)
			}
			if modelIDs[model.ID] {
				t.Fatalf("provider %s has duplicate model %q", provider.Key, model.ID)
			}
			modelIDs[model.ID] = true
			if !contains(model.NativeFormats, model.RecommendedFormat) {
				t.Fatalf("model %s/%s recommends %q outside native formats %v", provider.Key, model.ID, model.RecommendedFormat, model.NativeFormats)
			}
		}
	}
}

func TestMiniMaxCNDefinesObservedModelsAndBothProtocols(t *testing.T) {
	provider, ok := FindProvider("minimax")
	if !ok {
		t.Fatal("minimax provider is missing")
	}
	variant, ok := FindVariant("minimax", "cn")
	if !ok {
		t.Fatal("minimax cn variant is missing")
	}
	protocols := map[string]bool{}
	for _, protocol := range variant.Protocols {
		protocols[protocol.ID] = true
	}
	if !protocols[ProtocolOpenAI] || !protocols[ProtocolAnthropic] {
		t.Fatalf("minimax cn protocols = %v, want OpenAI and Anthropic", protocols)
	}
	model, ok := FindModel(provider.Key, "MiniMax-M3")
	if !ok {
		t.Fatal("MiniMax-M3 is missing")
	}
	if !contains(model.NativeFormats, FormatChat) || !contains(model.NativeFormats, FormatAnthropic) {
		t.Fatalf("MiniMax-M3 formats = %v, want chat and anthropic", model.NativeFormats)
	}
	if _, found := FindModel("minimax", "DeepSeek-Flash"); found {
		t.Fatal("MiniMax built-in catalog must not attribute a DeepSeek model to MiniMax")
	}
}

func TestOllamaModelsPreferNativeProtocol(t *testing.T) {
	provider, ok := FindProvider("ollama")
	if !ok {
		t.Fatal("ollama provider is missing")
	}
	for _, model := range provider.Models {
		if model.RecommendedFormat != FormatOllama {
			t.Fatalf("Ollama model %s recommends %q, want ollama", model.ID, model.RecommendedFormat)
		}
	}
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
