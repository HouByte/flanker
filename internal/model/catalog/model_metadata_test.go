package catalog

import (
	"strings"
	"testing"
)

func TestMaintainedCatalogMetadataIsComplete(t *testing.T) {
	for _, provider := range Providers() {
		if provider.Custom {
			continue
		}
		for _, model := range provider.Models {
			key := strings.ToLower(provider.Key + "/" + model.ID)
			metadata, ok := modelMetadata[key]
			if !ok {
				t.Errorf("catalog model %s has no exact maintained metadata", key)
				continue
			}
			if !metadata.Available || !model.Available {
				t.Errorf("catalog model %s must be available", key)
			}
			if metadata.ContextWindow <= 0 || model.ContextWindow <= 0 {
				t.Errorf("catalog model %s context window = %d/%d, want positive", key, metadata.ContextWindow, model.ContextWindow)
			}
			if len(metadata.Capabilities) == 0 || len(model.Capabilities) == 0 {
				t.Errorf("catalog model %s has no capabilities", key)
			}
			if metadata.SupportsVision != hasCapability(metadata.Capabilities, CapabilityImage) {
				t.Errorf("catalog model %s vision flag does not match capabilities %v", key, metadata.Capabilities)
			}
			if hasCapability(metadata.Capabilities, CapabilityEmbedding) {
				if metadata.SupportsTools || metadata.SupportsStream || metadata.SupportsVision {
					t.Errorf("embedding model %s has chat capabilities: %+v", key, metadata)
				}
				continue
			}
			if !metadata.SupportsStream || !model.SupportsStream {
				t.Errorf("chat model %s must support streaming", key)
			}
		}
	}
}

func TestProviderFallbacksCoverEverySupportedProvider(t *testing.T) {
	for _, provider := range Providers() {
		if provider.Custom {
			if _, ok := providerLatestModel[provider.Key]; ok {
				t.Fatalf("custom provider must not have a provider-wide fallback")
			}
			continue
		}
		latest, ok := providerLatestModel[provider.Key]
		if !ok {
			t.Errorf("provider %s has no fallback model", provider.Key)
			continue
		}
		latestMetadata, ok := modelMetadata[provider.Key+"/"+latest]
		if !ok || !latestMetadata.Available {
			t.Errorf("provider %s fallback %s has no available metadata", provider.Key, latest)
			continue
		}
		fallback, ok := LookupModelMetadata(provider.Key, "future-model-not-yet-in-catalog")
		if !ok {
			t.Errorf("provider %s unknown model did not resolve fallback", provider.Key)
			continue
		}
		if fallback.ContextWindow != latestMetadata.ContextWindow ||
			fallback.MaxOutputTokens != latestMetadata.MaxOutputTokens ||
			fallback.SupportsTools != latestMetadata.SupportsTools ||
			fallback.SupportsVision != latestMetadata.SupportsVision {
			t.Errorf("provider %s fallback = %+v, want %+v", provider.Key, fallback, latestMetadata)
		}
	}
}

func TestLookupModelMetadataDoesNotTreatSpecialModelsAsChat(t *testing.T) {
	embedding, ok := LookupModelMetadata("zhipu", "future-embedding-model")
	if !ok || !hasCapability(embedding.Capabilities, CapabilityEmbedding) || embedding.SupportsTools {
		t.Fatalf("future embedding metadata = %+v, want embedding only", embedding)
	}
	if embedding.ContextWindow != 8_192 {
		t.Fatalf("future zhipu embedding context = %d, want maintained embedding fallback 8192", embedding.ContextWindow)
	}

	reranker, ok := LookupModelMetadata("siliconflow", "BAAI/future-reranker")
	if !ok || len(reranker.Capabilities) != 1 || reranker.Capabilities[0] != CapabilityRerank {
		t.Fatalf("future reranker metadata = %+v, want rerank only", reranker)
	}
	if reranker.SupportsTools || reranker.SupportsStream || reranker.SupportsVision {
		t.Fatalf("future reranker metadata = %+v, want no chat capabilities", reranker)
	}
}

func TestMaintainedModelValues(t *testing.T) {
	tests := []struct {
		provider  string
		model     string
		context   int
		output    int
		tools     bool
		stream    bool
		vision    bool
		required  []string
		forbidden []string
	}{
		{provider: "deepseek", model: "deepseek-flash", context: 1_000_000, output: 384_000, tools: true, stream: true, vision: true, required: []string{CapabilityText, CapabilityImage}},
		{provider: "deepseek", model: "deepseek-v4-pro", context: 1_000_000, output: 384_000, tools: true, stream: true, vision: false, required: []string{CapabilityText}, forbidden: []string{CapabilityImage}},
		{provider: "qwen", model: "qwen4-max", context: 1_000_000, output: 131_072, tools: true, stream: true, vision: true, required: []string{CapabilityText, CapabilityImage, CapabilityVideo}},
		{provider: "qwen", model: "qwen3.8-omni-flash", context: 1_000_000, output: 131_072, tools: true, stream: true, vision: true, required: []string{CapabilityText, CapabilityImage, CapabilityAudio, CapabilityVideo}},
		{provider: "kimi", model: "kimi-k3.1-pro", context: 1_048_576, output: 1_048_576, tools: true, stream: true, vision: true, required: []string{CapabilityText, CapabilityImage, CapabilityVideo}},
		{provider: "zhipu", model: "glm-5.4", context: 1_000_000, output: 131_072, tools: true, stream: true, vision: true, required: []string{CapabilityText, CapabilityImage, CapabilityVideo}},
		{provider: "zhipu", model: "glm-5.3", context: 1_000_000, output: 131_072, tools: true, stream: true, vision: false, required: []string{CapabilityText}, forbidden: []string{CapabilityImage}},
		{provider: "zhipu", model: "embedding-3", context: 8_192, output: 0, tools: false, stream: false, vision: false, required: []string{CapabilityEmbedding}},
		{provider: "minimax", model: "minimax-m4", context: 1_000_000, output: 256_000, tools: true, stream: true, vision: true, required: []string{CapabilityText, CapabilityImage, CapabilityVideo}},
		{provider: "minimax", model: "minimax-m3.1-flash", context: 1_000_000, output: 512_000, tools: true, stream: true, vision: true, required: []string{CapabilityText, CapabilityImage, CapabilityVideo}},
		{provider: "minimax", model: "deepseek-flash", context: 1_000_000, output: 384_000, tools: true, stream: true, vision: true, required: []string{CapabilityText, CapabilityImage}, forbidden: []string{CapabilityVideo}},
		{provider: "volcengine", model: "doubao-seed-evolving", context: 1_048_576, output: 262_144, tools: true, stream: true, vision: true, required: []string{CapabilityText, CapabilityImage, CapabilityAudio, CapabilityVideo}},
		{provider: "volcengine", model: "doubao-embedding-vision-251215", context: 131_072, output: 0, tools: false, stream: false, vision: false, required: []string{CapabilityEmbedding}},
		{provider: "xiaomi", model: "mimo-v2.6-pro", context: 1_048_576, output: 131_072, tools: true, stream: true, vision: true, required: []string{CapabilityText, CapabilityImage, CapabilityAudio, CapabilityVideo}},
		{provider: "opencode", model: "gpt-6-luna", context: 1_050_000, output: 128_000, tools: true, stream: true, vision: true, required: []string{CapabilityText, CapabilityImage}},
		{provider: "openai", model: "gpt-6.3-astra", context: 1_050_000, output: 128_000, tools: true, stream: true, vision: true, required: []string{CapabilityText, CapabilityImage, CapabilityAudio}},
		{provider: "anthropic", model: "claude-opus-5-6", context: 1_000_000, output: 128_000, tools: true, stream: true, vision: true, required: []string{CapabilityText, CapabilityImage}},
		{provider: "openrouter", model: "anthropic/claude-sonnet-5.6", context: 1_000_000, output: 128_000, tools: true, stream: true, vision: true, required: []string{CapabilityText, CapabilityImage}},
		{provider: "siliconflow", model: "deepseek-ai/DeepSeek-V4.1-Flash", context: 1_048_576, output: 384_000, tools: true, stream: true, vision: true, required: []string{CapabilityText, CapabilityImage}},
		{provider: "siliconflow", model: "BAAI/bge-m3", context: 8_192, output: 0, tools: false, stream: false, vision: false, required: []string{CapabilityEmbedding}},
		{provider: "modelscope", model: "Qwen/Qwen4-35B-A3B", context: 1_048_576, output: 262_144, tools: true, stream: true, vision: true, required: []string{CapabilityText, CapabilityImage, CapabilityVideo}},
		{provider: "ollama", model: "qwen3.5:9b", context: 262_144, output: 65_536, tools: true, stream: true, vision: true, required: []string{CapabilityText, CapabilityImage}},
		{provider: "ollama", model: "gemma4:12b", context: 262_144, output: 0, tools: true, stream: true, vision: true, required: []string{CapabilityText, CapabilityImage}},
		{provider: "ollama", model: "gemma3:12b", context: 131_072, output: 131_072, tools: false, stream: true, vision: true, required: []string{CapabilityText, CapabilityImage}},
	}

	for _, test := range tests {
		t.Run(test.provider+"/"+test.model, func(t *testing.T) {
			metadata, ok := LookupModelMetadata(test.provider, test.model)
			if !ok {
				t.Fatal("metadata is missing")
			}
			if !metadata.Available {
				t.Fatal("metadata must be available")
			}
			if metadata.ContextWindow != test.context || metadata.MaxOutputTokens != test.output {
				t.Fatalf("limits = %d/%d, want %d/%d", metadata.ContextWindow, metadata.MaxOutputTokens, test.context, test.output)
			}
			if metadata.SupportsTools != test.tools || metadata.SupportsStream != test.stream || metadata.SupportsVision != test.vision {
				t.Fatalf("capability flags = tools:%v stream:%v vision:%v, want %v/%v/%v",
					metadata.SupportsTools, metadata.SupportsStream, metadata.SupportsVision,
					test.tools, test.stream, test.vision)
			}
			for _, capability := range test.required {
				if !hasCapability(metadata.Capabilities, capability) {
					t.Errorf("capabilities = %v, missing %s", metadata.Capabilities, capability)
				}
			}
			for _, capability := range test.forbidden {
				if hasCapability(metadata.Capabilities, capability) {
					t.Errorf("capabilities = %v, must not include %s", metadata.Capabilities, capability)
				}
			}
		})
	}
}

func TestRetiredAndUnverifiedModelsAreUnavailableOrRemoved(t *testing.T) {
	unavailable := []struct {
		provider string
		model    string
	}{
		{provider: "minimax", model: "MiniMax-M2.7"},
		{provider: "minimax", model: "MiniMax-M2.7-highspeed"},
		{provider: "minimax", model: "MiniMax-M2.5"},
		{provider: "minimax", model: "MiniMax-M2.5-highspeed"},
		{provider: "minimax", model: "MiniMax-M2.1"},
		{provider: "minimax", model: "MiniMax-M2"},
		{provider: "kimi", model: "kimi-k3.2-flash"},
	}
	for _, item := range unavailable {
		metadata, ok := LookupModelMetadata(item.provider, item.model)
		if !ok || metadata.Available {
			t.Errorf("%s/%s metadata = %+v, want maintained unavailable entry", item.provider, item.model, metadata)
		}
	}

	removed := []struct {
		provider string
		model    string
	}{
		{provider: "deepseek", model: "deepseek-v4.1-flash"},
		{provider: "deepseek", model: "deepseek-v4.1-pro"},
		{provider: "deepseek", model: "deepseek-embedding-v2"},
		{provider: "deepseek", model: "deepseek-vl-v3"},
		{provider: "qwen", model: "qwen3.6-plus"},
		{provider: "kimi", model: "kimi-k3.2"},
		{provider: "zhipu", model: "glm-6"},
		{provider: "zhipu", model: "glm-6v"},
		{provider: "zhipu", model: "embedding-4"},
		{provider: "volcengine", model: "doubao-pro-2.0"},
		{provider: "volcengine", model: "doubao-vision-2.0"},
		{provider: "volcengine", model: "doubao-embedding-2"},
		{provider: "xiaomi", model: "mimo-v2-pro"},
		{provider: "xiaomi", model: "mimo-vl"},
		{provider: "openai", model: "text-embedding-4-large"},
		{provider: "anthropic", model: "claude-sonnet-4.6"},
		{provider: "anthropic", model: "claude-haiku-4.6"},
		{provider: "siliconflow", model: "Qwen/Qwen3.5-72B"},
		{provider: "siliconflow", model: "deepseek-ai/DeepSeek-VL"},
		{provider: "modelscope", model: "deepseek-ai/DeepSeek-V4-Flash"},
		{provider: "modelscope", model: "Qwen/Qwen4-Max"},
		{provider: "ollama", model: "qwen3.5:14b"},
	}
	for _, item := range removed {
		if _, found := FindModel(item.provider, item.model); found {
			t.Errorf("obsolete or unverified model %s/%s is still in the built-in catalog", item.provider, item.model)
		}
	}
}

func TestMiniMaxUnavailableEntriesDoNotPoisonFallback(t *testing.T) {
	unknown, ok := LookupModelMetadata("minimax", "MiniMax-Future")
	if !ok {
		t.Fatal("MiniMax unknown model must have a provider fallback")
	}
	if !unknown.Available || !unknown.SupportsVision || !unknown.SupportsTools || !unknown.SupportsStream {
		t.Fatalf("unknown MiniMax metadata = %+v, want current baseline", unknown)
	}
	if unknown.ContextWindow != 1_000_000 || unknown.MaxOutputTokens != 256_000 {
		t.Fatalf("unknown MiniMax context/output = %d/%d, want 1000000/256000", unknown.ContextWindow, unknown.MaxOutputTokens)
	}
}

func TestNoOrphanedMetadataEntries(t *testing.T) {
	catalogKeys := map[string]bool{}
	for _, provider := range Providers() {
		for _, model := range provider.Models {
			catalogKeys[strings.ToLower(provider.Key+"/"+model.ID)] = true
		}
	}
	extra := map[string]bool{
		"minimax/deepseek-flash":         true,
		"minimax/minimax-internal-model": true,
		"minimax/minimax-m2.7":           true,
		"minimax/minimax-m2.7-highspeed": true,
		"minimax/minimax-m2.5":           true,
		"minimax/minimax-m2.5-highspeed": true,
		"minimax/minimax-m2.1":           true,
		"minimax/minimax-m2.1-highspeed": true,
		"minimax/minimax-m2":             true,
		"kimi/kimi-k3.2-flash":           true,
	}
	for key := range modelMetadata {
		if catalogKeys[key] || extra[key] {
			continue
		}
		t.Errorf("metadata entry %s is not in the catalog or an explicit remote-only entry", key)
	}
	for provider, latest := range providerLatestEmbedding {
		if _, ok := modelMetadata[provider+"/"+latest]; !ok {
			t.Errorf("embedding fallback %s/%s has no metadata", provider, latest)
		}
	}
}
