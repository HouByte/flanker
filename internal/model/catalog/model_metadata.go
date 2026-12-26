package catalog

import "strings"

// ModelMetadata is locally maintained model information that provider /models
// endpoints do not expose.
type ModelMetadata struct {
	Capabilities    []string
	Available       bool
	SupportsTools   bool
	SupportsStream  bool
	SupportsVision  bool
	ContextWindow   int
	MaxOutputTokens int
}

func chatMetadata(capabilities []string, contextWindow, maxOutputTokens int) ModelMetadata {
	return ModelMetadata{
		Capabilities:    capabilities,
		Available:       true,
		SupportsTools:   true,
		SupportsStream:  true,
		SupportsVision:  hasCapability(capabilities, CapabilityImage),
		ContextWindow:   contextWindow,
		MaxOutputTokens: maxOutputTokens,
	}
}

func embeddingMetadata(contextWindow int) ModelMetadata {
	return ModelMetadata{
		Capabilities:  []string{CapabilityEmbedding},
		Available:     true,
		ContextWindow: contextWindow,
	}
}

func unavailableMetadata() ModelMetadata {
	return ModelMetadata{Capabilities: []string{CapabilityText}}
}

// Reconciled on 2026-12-26 from official provider catalogs. Official model
// limits take precedence over aggregator-reported endpoint limits.
var modelMetadata = map[string]ModelMetadata{
	"deepseek/deepseek-flash": {
		Capabilities:    []string{CapabilityText, CapabilityImage},
		Available:       true,
		SupportsTools:   true,
		SupportsStream:  true,
		SupportsVision:  true,
		ContextWindow:   1_000_000,
		MaxOutputTokens: 384_000,
	},
	"deepseek/deepseek-v4-pro": {
		Capabilities:    []string{CapabilityText},
		Available:       true,
		SupportsTools:   true,
		SupportsStream:  true,
		ContextWindow:   1_000_000,
		MaxOutputTokens: 384_000,
	},

	"qwen/qwen4-max":          chatMetadata([]string{CapabilityText, CapabilityImage, CapabilityVideo}, 1_000_000, 131_072),
	"qwen/qwen3.7-plus":       chatMetadata([]string{CapabilityText, CapabilityImage, CapabilityVideo}, 1_000_000, 131_072),
	"qwen/qwen3.8-flash":      chatMetadata([]string{CapabilityText, CapabilityImage, CapabilityVideo}, 1_000_000, 131_072),
	"qwen/qwen3.8-omni-flash": chatMetadata([]string{CapabilityText, CapabilityImage, CapabilityAudio, CapabilityVideo}, 1_000_000, 131_072),

	"kimi/kimi-k3.1-pro":           chatMetadata([]string{CapabilityText, CapabilityImage, CapabilityVideo}, 1_048_576, 1_048_576),
	"kimi/kimi-k3.1-pro-highspeed": chatMetadata([]string{CapabilityText, CapabilityImage, CapabilityVideo}, 1_048_576, 1_048_576),
	"kimi/kimi-k3":                 chatMetadata([]string{CapabilityText, CapabilityImage, CapabilityVideo}, 1_048_576, 1_048_576),
	"kimi/kimi-k3.2-flash":         unavailableMetadata(),

	"zhipu/glm-5.4":       chatMetadata([]string{CapabilityText, CapabilityImage, CapabilityVideo}, 1_000_000, 131_072),
	"zhipu/glm-5.3":       chatMetadata([]string{CapabilityText}, 1_000_000, 131_072),
	"zhipu/glm-5.3-flash": chatMetadata([]string{CapabilityText, CapabilityImage, CapabilityVideo}, 1_000_000, 131_072),
	"zhipu/embedding-3":   embeddingMetadata(8_192),

	"minimax/minimax-m4": {
		Capabilities:    []string{CapabilityText, CapabilityImage, CapabilityVideo},
		Available:       true,
		SupportsTools:   true,
		SupportsStream:  true,
		SupportsVision:  true,
		ContextWindow:   1_000_000,
		MaxOutputTokens: 256_000,
	},
	"minimax/minimax-m4-highspeed": {
		Capabilities:    []string{CapabilityText, CapabilityImage, CapabilityVideo},
		Available:       true,
		SupportsTools:   true,
		SupportsStream:  true,
		SupportsVision:  true,
		ContextWindow:   1_000_000,
		MaxOutputTokens: 256_000,
	},
	"minimax/minimax-internal-model": {
		Capabilities:    []string{CapabilityText, CapabilityImage, CapabilityVideo},
		Available:       true,
		SupportsTools:   true,
		SupportsStream:  true,
		SupportsVision:  true,
		ContextWindow:   1_000_000,
		MaxOutputTokens: 256_000,
	},
	"minimax/minimax-m3.1-flash": {
		Capabilities:    []string{CapabilityText, CapabilityImage, CapabilityVideo},
		Available:       true,
		SupportsTools:   true,
		SupportsStream:  true,
		SupportsVision:  true,
		ContextWindow:   1_000_000,
		MaxOutputTokens: 512_000,
	},
	"minimax/minimax-m3": {
		Capabilities:    []string{CapabilityText, CapabilityImage, CapabilityVideo},
		Available:       true,
		SupportsTools:   true,
		SupportsStream:  true,
		SupportsVision:  true,
		ContextWindow:   1_000_000,
		MaxOutputTokens: 512_000,
	},
	"minimax/deepseek-flash": {
		Capabilities:    []string{CapabilityText, CapabilityImage},
		Available:       true,
		SupportsTools:   true,
		SupportsStream:  true,
		SupportsVision:  true,
		ContextWindow:   1_000_000,
		MaxOutputTokens: 384_000,
	},
	"minimax/minimax-m2.7":           unavailableMetadata(),
	"minimax/minimax-m2.7-highspeed": unavailableMetadata(),
	"minimax/minimax-m2.5":           unavailableMetadata(),
	"minimax/minimax-m2.5-highspeed": unavailableMetadata(),
	"minimax/minimax-m2.1":           unavailableMetadata(),
	"minimax/minimax-m2.1-highspeed": unavailableMetadata(),
	"minimax/minimax-m2":             unavailableMetadata(),

	"volcengine/doubao-seed-evolving":           chatMetadata([]string{CapabilityText, CapabilityImage, CapabilityAudio, CapabilityVideo}, 1_048_576, 262_144),
	"volcengine/doubao-seed-2-2-turbo-261215":   chatMetadata([]string{CapabilityText, CapabilityImage, CapabilityAudio, CapabilityVideo}, 1_048_576, 262_144),
	"volcengine/doubao-seed-2-1-pro-260915":     chatMetadata([]string{CapabilityText, CapabilityImage, CapabilityVideo}, 1_048_576, 262_144),
	"volcengine/doubao-seed-2-1-lite-260915":    chatMetadata([]string{CapabilityText, CapabilityImage, CapabilityAudio, CapabilityVideo}, 1_048_576, 262_144),
	"volcengine/doubao-embedding-vision-251215": embeddingMetadata(131_072),

	"xiaomi/mimo-v2.6-pro":            chatMetadata([]string{CapabilityText, CapabilityImage, CapabilityAudio, CapabilityVideo}, 1_048_576, 131_072),
	"xiaomi/mimo-v2.6-flash":          chatMetadata([]string{CapabilityText, CapabilityImage, CapabilityAudio, CapabilityVideo}, 1_048_576, 131_072),
	"xiaomi/mimo-v2.6-pro-ultraspeed": chatMetadata([]string{CapabilityText, CapabilityImage, CapabilityAudio, CapabilityVideo}, 1_048_576, 131_072),

	"opencode/gpt-6-luna":          chatMetadata([]string{CapabilityText, CapabilityImage}, 1_050_000, 128_000),
	"opencode/claude-haiku-5-5":    chatMetadata([]string{CapabilityText, CapabilityImage}, 1_000_000, 128_000),
	"opencode/deepseek-v4.1-flash": chatMetadata([]string{CapabilityText, CapabilityImage}, 1_000_000, 384_000),

	"openai/gpt-6.3-astra": chatMetadata([]string{CapabilityText, CapabilityImage, CapabilityAudio}, 1_050_000, 128_000),
	"openai/gpt-6.2-sol":   chatMetadata([]string{CapabilityText, CapabilityImage}, 1_050_000, 128_000),
	"openai/gpt-6.1-terra": chatMetadata([]string{CapabilityText, CapabilityImage}, 1_050_000, 128_000),
	"openai/gpt-6-luna":    chatMetadata([]string{CapabilityText, CapabilityImage}, 1_050_000, 128_000),

	"anthropic/claude-fable-5-2":  chatMetadata([]string{CapabilityText, CapabilityImage}, 1_000_000, 128_000),
	"anthropic/claude-opus-5-6":   chatMetadata([]string{CapabilityText, CapabilityImage}, 1_000_000, 128_000),
	"anthropic/claude-sonnet-5-6": chatMetadata([]string{CapabilityText, CapabilityImage}, 1_000_000, 128_000),
	"anthropic/claude-haiku-5-5":  chatMetadata([]string{CapabilityText, CapabilityImage}, 1_000_000, 128_000),

	"openrouter/anthropic/claude-sonnet-5.6":  chatMetadata([]string{CapabilityText, CapabilityImage}, 1_000_000, 128_000),
	"openrouter/openai/gpt-6.3-astra":         chatMetadata([]string{CapabilityText, CapabilityImage, CapabilityAudio}, 1_050_000, 128_000),
	"openrouter/deepseek/deepseek-v4.1-flash": chatMetadata([]string{CapabilityText, CapabilityImage}, 1_048_576, 384_000),
	"openrouter/qwen/qwen4-max":               chatMetadata([]string{CapabilityText, CapabilityImage, CapabilityVideo}, 1_000_000, 131_072),

	"siliconflow/deepseek-ai/deepseek-v4.1-flash": chatMetadata([]string{CapabilityText, CapabilityImage}, 1_048_576, 384_000),
	"siliconflow/qwen/qwen3.8-27b":                chatMetadata([]string{CapabilityText, CapabilityImage}, 262_144, 131_072),
	"siliconflow/zai-org/glm-5.3-flash":           chatMetadata([]string{CapabilityText, CapabilityImage}, 1_048_576, 131_072),
	"siliconflow/baai/bge-m3":                     embeddingMetadata(8_192),

	"modelscope/deepseek-ai/deepseek-v4.1-flash-1214": chatMetadata([]string{CapabilityText, CapabilityImage}, 1_000_000, 384_000),
	"modelscope/qwen/qwen4-35b-a3b":                   chatMetadata([]string{CapabilityText, CapabilityImage, CapabilityVideo}, 1_048_576, 262_144),
	"modelscope/qwen/qwen3.8-flash-next":              chatMetadata([]string{CapabilityText, CapabilityImage, CapabilityVideo}, 262_144, 131_072),
	"modelscope/moonshotai/kimi-k3.1-pro":             chatMetadata([]string{CapabilityText, CapabilityImage, CapabilityVideo}, 1_048_576, 1_048_576),

	"ollama/qwen3.5:9b": {
		Capabilities:    []string{CapabilityText, CapabilityImage},
		Available:       true,
		SupportsTools:   true,
		SupportsStream:  true,
		SupportsVision:  true,
		ContextWindow:   262_144,
		MaxOutputTokens: 65_536,
	},
	"ollama/gemma4:12b": {
		Capabilities:   []string{CapabilityText, CapabilityImage},
		Available:      true,
		SupportsTools:  true,
		SupportsStream: true,
		SupportsVision: true,
		ContextWindow:  262_144,
	},
	"ollama/gemma3:12b": {
		Capabilities:    []string{CapabilityText, CapabilityImage},
		Available:       true,
		SupportsStream:  true,
		SupportsVision:  true,
		ContextWindow:   131_072,
		MaxOutputTokens: 131_072,
	},
}

var providerLatestModel = map[string]string{
	"deepseek":    "deepseek-flash",
	"qwen":        "qwen4-max",
	"kimi":        "kimi-k3.1-pro",
	"zhipu":       "glm-5.4",
	"minimax":     "minimax-m4",
	"volcengine":  "doubao-seed-evolving",
	"xiaomi":      "mimo-v2.6-pro",
	"opencode":    "gpt-6-luna",
	"openai":      "gpt-6.3-astra",
	"anthropic":   "claude-opus-5-6",
	"openrouter":  "anthropic/claude-sonnet-5.6",
	"siliconflow": "deepseek-ai/deepseek-v4.1-flash",
	"modelscope":  "qwen/qwen4-35b-a3b",
	"ollama":      "qwen3.5:9b",
}

var providerLatestEmbedding = map[string]string{
	"zhipu":       "embedding-3",
	"volcengine":  "doubao-embedding-vision-251215",
	"siliconflow": "baai/bge-m3",
}

// LookupModelMetadata returns exact metadata or a provider-scoped fallback for
// models introduced after the maintained catalog was updated.
func LookupModelMetadata(providerKey, modelID string) (ModelMetadata, bool) {
	provider := strings.ToLower(strings.TrimSpace(providerKey))
	model := strings.ToLower(strings.TrimSpace(modelID))
	if metadata, ok := modelMetadata[provider+"/"+model]; ok {
		return cloneModelMetadata(metadata), true
	}
	if strings.Contains(model, "rerank") {
		return ModelMetadata{Capabilities: []string{CapabilityRerank}, Available: true}, true
	}
	if strings.Contains(model, "embed") {
		if latest, ok := providerLatestEmbedding[provider]; ok {
			if metadata, ok := modelMetadata[provider+"/"+latest]; ok {
				return cloneModelMetadata(metadata), true
			}
		}
		return ModelMetadata{Capabilities: []string{CapabilityEmbedding}, Available: true}, true
	}
	if latest, ok := providerLatestModel[provider]; ok {
		if metadata, ok := modelMetadata[provider+"/"+latest]; ok {
			return cloneModelMetadata(metadata), true
		}
	}
	return ModelMetadata{}, false
}

func cloneModelMetadata(metadata ModelMetadata) ModelMetadata {
	metadata.Capabilities = append([]string(nil), metadata.Capabilities...)
	return metadata
}

func hasCapability(capabilities []string, target string) bool {
	for _, capability := range capabilities {
		if capability == target {
			return true
		}
	}
	return false
}
