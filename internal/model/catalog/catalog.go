// Package catalog holds the built-in provider, variant, and model metadata.
//
// The catalog is static product metadata. It never describes a verified
// endpoint, and nothing in this package performs network access.
package catalog

// Provider groups used to lay out the provider directory.
const (
	// GroupRecommended covers directly supported first-party providers.
	GroupRecommended = "推荐"
	// GroupCloud covers aggregation gateways and multi-model platforms.
	GroupCloud = "聚合与云服务"
	// GroupLocal covers providers served from the local machine.
	GroupLocal = "本地部署"
	// GroupCustom covers user-supplied gateways and self-hosted services.
	GroupCustom = "自定义接口"
)

// Model capability tags.
const (
	// CapabilityText marks models that produce text.
	CapabilityText = "text"
	// CapabilityImage marks models that accept or produce images.
	CapabilityImage = "image"
	// CapabilityEmbedding marks models that produce embeddings.
	CapabilityEmbedding = "embedding"
	// CapabilityAudio marks models that process audio.
	CapabilityAudio = "audio"
	// CapabilityVideo marks models that process video.
	CapabilityVideo = "video"
	// CapabilityRerank marks models that rerank documents.
	CapabilityRerank = "rerank"
)

// Upstream protocol identifiers used by model bindings.
const (
	// ProtocolOpenAI is the OpenAI-compatible chat and responses protocol.
	ProtocolOpenAI = "openai"
	// ProtocolAnthropic is the Anthropic Messages protocol.
	ProtocolAnthropic = "anthropic"
	// ProtocolGemini is the Gemini native protocol.
	ProtocolGemini = "gemini"
	// ProtocolOllama is the Ollama native protocol.
	ProtocolOllama = "ollama"
)

// Upstream format identifiers used by model bindings.
const (
	// FormatResponses is the OpenAI Responses format.
	FormatResponses = "responses"
	// FormatChat is the OpenAI Chat Completions format.
	FormatChat = "chat"
	// FormatAnthropic is the Anthropic Messages format.
	FormatAnthropic = "anthropic"
	// FormatGemini is the Gemini native format.
	FormatGemini = "gemini"
	// FormatEmbedding is the embeddings format.
	FormatEmbedding = "embedding"
)

// Protocol describes one upstream protocol entry offered by a variant.
type Protocol struct {
	ID       string
	Label    string
	Endpoint string
}

// Variant is one commercial or regional shape of a provider.
type Variant struct {
	Key       string
	Label     string
	Domain    string
	Protocols []Protocol
	Endpoint  string
}

// Model is one built-in model entry of a provider.
type Model struct {
	ID                string
	Name              string
	Family            string
	Capabilities      []string
	NativeFormats     []string
	RecommendedFormat string
}

// Provider is one built-in model provider.
type Provider struct {
	Key         string
	Name        string
	Domain      string
	Group       string
	Mark        string
	Description string
	KeyRequired bool
	Custom      bool
	Variants    []Variant
	Models      []Model
}

func protocol(id, label, endpoint string) Protocol {
	return Protocol{ID: id, Label: label, Endpoint: endpoint}
}

func chatModel(id, name, family string, capabilities ...string) Model {
	formats := []string{FormatChat}
	if len(capabilities) == 1 && capabilities[0] == CapabilityEmbedding {
		formats = []string{FormatEmbedding}
	}
	return Model{
		ID:                id,
		Name:              name,
		Family:            family,
		Capabilities:      capabilities,
		NativeFormats:     formats,
		RecommendedFormat: formats[0],
	}
}

func catalog() []Provider {
	return []Provider{
		{
			Key: "deepseek", Name: "深度求索", Domain: "deepseek.com", Group: GroupRecommended, Mark: "深",
			Description: "DeepSeek 官方 API，支持对话、视觉理解与向量模型。", KeyRequired: true,
			Variants: []Variant{{
				Key: "standard", Label: "按量付费",
				Protocols: []Protocol{
					protocol(ProtocolOpenAI, "OpenAI 兼容", "https://api.deepseek.com"),
					protocol(ProtocolAnthropic, "Anthropic 兼容", "https://api.deepseek.com/anthropic/v1"),
				},
			}},
			Models: []Model{
				chatModel("deepseek-v4.1-flash", "DeepSeek-V4.1-Flash", "deepseek", CapabilityText),
				chatModel("deepseek-v4.1-pro", "DeepSeek-V4.1-Pro", "deepseek", CapabilityText),
				chatModel("deepseek-embedding-v2", "DeepSeek-Embedding-V2", "embedding", CapabilityEmbedding),
				chatModel("deepseek-vl-v3", "DeepSeek-VL-V3", "vision", CapabilityText, CapabilityImage),
			},
		},
		{
			Key: "qwen", Name: "千问", Domain: "qianwenaiapi.com", Group: GroupRecommended, Mark: "千",
			Description: "百炼兼容模式。官方地址会按 Workspace 和地域区分，请确保 API 地址与密钥地域一致。", KeyRequired: true,
			Variants: []Variant{{
				Key: "compatible", Label: "兼容模式",
				Protocols: []Protocol{protocol(ProtocolOpenAI, "OpenAI 兼容", "https://maas.qianwenaiapi.com/compatible-mode/v1")},
			}},
			Models: []Model{
				chatModel("qwen4-max", "Qwen4 Max", "qwen", CapabilityText),
				chatModel("qwen3.8-omni-flash", "Qwen3.8 Omni Flash", "qwen", CapabilityText, CapabilityImage),
				chatModel("qwen3.6-plus", "Qwen3.6 Plus", "qwen", CapabilityText),
			},
		},
		{
			Key: "kimi", Name: "Kimi", Domain: "moonshot.cn", Group: GroupRecommended, Mark: "K",
			Description: "Moonshot 开放平台，国内与国际服务使用不同地址。", KeyRequired: true,
			Variants: []Variant{
				{
					Key: "cn", Label: "国内", Domain: "moonshot.cn",
					Protocols: []Protocol{protocol(ProtocolOpenAI, "OpenAI 兼容", "https://api.moonshot.cn/v1")},
				},
				{
					Key: "intl", Label: "国外", Domain: "moonshot.ai",
					Protocols: []Protocol{protocol(ProtocolOpenAI, "OpenAI 兼容", "https://api.moonshot.ai/v1")},
				},
			},
			Models: []Model{
				chatModel("kimi-k3.2", "Kimi K3.2", "kimi", CapabilityText),
				chatModel("kimi-k3.2-flash", "Kimi K3.2 Flash", "kimi", CapabilityText),
			},
		},
		{
			Key: "zhipu", Name: "智谱", Domain: "bigmodel.cn", Group: GroupRecommended, Mark: "智",
			Description: "GLM 系列模型，国内与海外站使用不同基础地址。", KeyRequired: true,
			Variants: []Variant{
				{
					Key: "cn", Label: "国内", Domain: "bigmodel.cn",
					Protocols: []Protocol{protocol(ProtocolOpenAI, "OpenAI 兼容", "https://open.bigmodel.cn/api/paas/v4")},
				},
				{
					Key: "intl", Label: "国外", Domain: "z.ai",
					Protocols: []Protocol{protocol(ProtocolOpenAI, "OpenAI 兼容", "https://api.z.ai/api/paas/v4")},
				},
			},
			Models: []Model{
				chatModel("glm-6", "GLM-6", "glm", CapabilityText),
				chatModel("glm-6v", "GLM-6V", "glm", CapabilityText, CapabilityImage),
				chatModel("embedding-4", "Embedding-4", "embedding", CapabilityEmbedding),
			},
		},
		{
			Key: "minimax", Name: "MiniMax", Domain: "minimaxi.com", Group: GroupRecommended, Mark: "M",
			Description: "MiniMax 开放平台，国内与国际站提供不同地址，也提供 Anthropic 兼容入口。", KeyRequired: true,
			Variants: []Variant{
				{
					Key: "cn", Label: "国内", Domain: "minimaxi.com",
					Protocols: []Protocol{
						protocol(ProtocolOpenAI, "OpenAI 兼容", "https://api.minimaxi.com/v1"),
						protocol(ProtocolAnthropic, "Anthropic 兼容", "https://api.minimaxi.com/anthropic/v1"),
					},
				},
				{
					Key: "intl", Label: "国外", Domain: "minimax.io",
					Protocols: []Protocol{
						protocol(ProtocolOpenAI, "OpenAI 兼容", "https://api.minimax.io/v1"),
						protocol(ProtocolAnthropic, "Anthropic 兼容", "https://api.minimax.io/anthropic/v1"),
					},
				},
			},
			Models: []Model{
				chatModel("minimax-m4", "MiniMax M4", "minimax", CapabilityText),
				chatModel("minimax-m3.1-flash", "MiniMax M3.1 Flash", "minimax", CapabilityText),
				chatModel("minimax-embedding-2", "MiniMax Embedding 2", "embedding", CapabilityEmbedding),
			},
		},
		{
			Key: "volcengine", Name: "火山引擎", Domain: "volcengine.com", Group: GroupRecommended, Mark: "火",
			Description: "火山方舟按套餐提供不同 API 路径：Agent Plan、Coding Plan 与按量付费。", KeyRequired: true,
			Variants: []Variant{
				{
					Key: "agent", Label: "Agent Plan",
					Protocols: []Protocol{protocol(ProtocolOpenAI, "OpenAI 兼容", "https://ark.cn-beijing.volces.com/api/plan/v3")},
				},
				{
					Key: "coding", Label: "Coding Plan",
					Protocols: []Protocol{protocol(ProtocolOpenAI, "OpenAI 兼容", "https://ark.cn-beijing.volces.com/api/coding/v3")},
				},
				{
					Key: "payg", Label: "按量付费",
					Protocols: []Protocol{protocol(ProtocolOpenAI, "OpenAI 兼容", "https://ark.cn-beijing.volces.com/api/v3")},
				},
			},
			Models: []Model{
				chatModel("doubao-pro-2.0", "Doubao Pro 2.0", "doubao", CapabilityText),
				chatModel("doubao-vision-2.0", "Doubao Vision 2.0", "doubao", CapabilityText, CapabilityImage),
				chatModel("doubao-embedding-2", "Doubao Embedding 2", "embedding", CapabilityEmbedding),
			},
		},
		{
			Key: "xiaomi", Name: "小米 MiMo", Domain: "xiaomimimo.com", Group: GroupRecommended, Mark: "米",
			Description: "Xiaomi MiMo API；OpenAI 兼容地址需要带 /v1 前缀。", KeyRequired: true,
			Variants: []Variant{{
				Key: "standard", Label: "按量付费",
				Protocols: []Protocol{protocol(ProtocolOpenAI, "OpenAI 兼容", "https://api.xiaomimimo.com/v1")},
			}},
			Models: []Model{
				chatModel("mimo-v2-pro", "MiMo V2 Pro", "mimo", CapabilityText),
				chatModel("mimo-vl", "MiMo VL", "mimo", CapabilityText, CapabilityImage),
			},
		},
		{
			Key: "opencode", Name: "OpenCode", Domain: "opencode.ai", Group: GroupRecommended, Mark: "OC",
			Description: "OpenCode 编程订阅与按量付费使用不同基础地址；编程订阅聊天请求需要会话头。", KeyRequired: true,
			Variants: []Variant{
				{
					Key: "coding", Label: "编程订阅",
					Protocols: []Protocol{protocol(ProtocolOpenAI, "OpenAI 兼容", "https://api.opencode.ai/v1")},
				},
				{
					Key: "payg", Label: "按量付费",
					Protocols: []Protocol{protocol(ProtocolOpenAI, "OpenAI 兼容", "https://api.opencode.ai/api/v1")},
				},
			},
			Models: []Model{
				{
					ID: "gpt-6-luna", Name: "GPT-6 Luna", Family: "gpt-6",
					Capabilities:  []string{CapabilityText},
					NativeFormats: []string{FormatResponses}, RecommendedFormat: FormatResponses,
				},
				chatModel("deepseek-v4.1-flash", "DeepSeek-V4.1-Flash", "deepseek", CapabilityText),
				{
					ID: "claude-haiku-5-5", Name: "Claude Haiku 5.5", Family: "claude-5",
					Capabilities:  []string{CapabilityText},
					NativeFormats: []string{FormatAnthropic}, RecommendedFormat: FormatAnthropic,
				},
			},
		},
		{
			Key: "openai", Name: "OpenAI", Domain: "openai.com", Group: GroupCloud, Mark: "O",
			Description: "OpenAI 官方 API，同时提供 Chat Completions 与 Responses 入口。", KeyRequired: true,
			Variants: []Variant{{
				Key: "standard", Label: "按量付费",
				Protocols: []Protocol{protocol(ProtocolOpenAI, "OpenAI 兼容", "https://api.openai.com/v1")},
			}},
			Models: []Model{
				{
					ID: "gpt-5.6-luna", Name: "GPT-5.6 Luna", Family: "gpt-5.6",
					Capabilities:  []string{CapabilityText},
					NativeFormats: []string{FormatResponses, FormatChat}, RecommendedFormat: FormatResponses,
				},
				{
					ID: "gpt-5.6-sol", Name: "GPT-5.6 Sol", Family: "gpt-5.6",
					Capabilities:  []string{CapabilityText, CapabilityImage},
					NativeFormats: []string{FormatResponses, FormatChat}, RecommendedFormat: FormatResponses,
				},
				chatModel("text-embedding-4-large", "Text Embedding 4 Large", "embedding", CapabilityEmbedding),
			},
		},
		{
			Key: "anthropic", Name: "Anthropic", Domain: "anthropic.com", Group: GroupCloud, Mark: "A",
			Description: "Claude 模型；原生 Messages 和 OpenAI 兼容入口都存在。", KeyRequired: true,
			Variants: []Variant{{
				Key: "standard", Label: "按量付费",
				Protocols: []Protocol{
					protocol(ProtocolOpenAI, "OpenAI 兼容", "https://api.anthropic.com/v1"),
					protocol(ProtocolAnthropic, "Anthropic 兼容", "https://api.anthropic.com/v1"),
				},
			}},
			Models: []Model{
				{
					ID: "claude-sonnet-4.6", Name: "Claude Sonnet 4.6", Family: "claude-4.6",
					Capabilities:  []string{CapabilityText, CapabilityImage},
					NativeFormats: []string{FormatAnthropic}, RecommendedFormat: FormatAnthropic,
				},
				{
					ID: "claude-haiku-4.6", Name: "Claude Haiku 4.6", Family: "claude-4.6",
					Capabilities:  []string{CapabilityText},
					NativeFormats: []string{FormatAnthropic}, RecommendedFormat: FormatAnthropic,
				},
			},
		},
		{
			Key: "openrouter", Name: "OpenRouter", Domain: "openrouter.ai", Group: GroupCloud, Mark: "OR",
			Description: "多模型聚合网关，模型目录与聊天接口均为 OpenAI 兼容。", KeyRequired: true,
			Variants: []Variant{{
				Key: "standard", Label: "按量付费",
				Protocols: []Protocol{protocol(ProtocolOpenAI, "OpenAI 兼容", "https://openrouter.ai/api/v1")},
			}},
			Models: []Model{
				chatModel("anthropic/claude-sonnet-4.6", "Claude Sonnet 4.6", "claude-4.6", CapabilityText, CapabilityImage),
				chatModel("deepseek/deepseek-v4.1-flash", "DeepSeek-V4.1-Flash", "deepseek", CapabilityText),
			},
		},
		{
			Key: "siliconflow", Name: "硅基流动", Domain: "siliconflow.cn", Group: GroupCloud, Mark: "硅",
			Description: "聚合多家开源模型，按账号权限读取模型目录。", KeyRequired: true,
			Variants: []Variant{{
				Key: "standard", Label: "按量付费",
				Protocols: []Protocol{protocol(ProtocolOpenAI, "OpenAI 兼容", "https://api.siliconflow.cn/v1")},
			}},
			Models: []Model{
				chatModel("Qwen/Qwen3.5-72B", "Qwen3.5 72B", "qwen", CapabilityText),
				chatModel("deepseek-ai/DeepSeek-VL", "DeepSeek VL", "deepseek", CapabilityText, CapabilityImage),
				chatModel("BAAI/bge-m3", "BGE M3", "embedding", CapabilityEmbedding),
			},
		},
		{
			Key: "modelscope", Name: "ModelScope", Domain: "modelscope.cn", Group: GroupCloud, Mark: "MS",
			Description: "魔搭 ModelScope 推理服务，使用 OpenAI 兼容接口。", KeyRequired: true,
			Variants: []Variant{{
				Key: "standard", Label: "按量付费",
				Protocols: []Protocol{protocol(ProtocolOpenAI, "OpenAI 兼容", "https://api-inference.modelscope.cn/v1")},
			}},
			Models: []Model{
				chatModel("deepseek-ai/DeepSeek-V4-Flash", "DeepSeek-V4-Flash", "deepseek", CapabilityText),
				chatModel("Qwen/Qwen4-Max", "Qwen4 Max", "qwen", CapabilityText),
			},
		},
		{
			Key: "ollama", Name: "Ollama", Domain: "localhost:11434", Group: GroupLocal, Mark: "OL",
			Description: "连接本机 Ollama 服务；首期通过 OpenAI 兼容地址接入，Ollama 原生协议后续补充。", KeyRequired: false,
			Variants: []Variant{{
				Key: "local", Label: "本机",
				Protocols: []Protocol{
					protocol(ProtocolOpenAI, "OpenAI 兼容", "http://localhost:11434/v1"),
					protocol(ProtocolOllama, "Ollama 原生", "http://localhost:11434"),
				},
			}},
			Models: []Model{
				chatModel("qwen3.5:14b", "Qwen3.5 14B", "qwen", CapabilityText),
				chatModel("gemma3:12b", "Gemma 3 12B", "gemma", CapabilityText, CapabilityImage),
			},
		},
		{
			Key: "custom", Name: "自定义提供方", Domain: "自定义地址", Group: GroupCustom, Mark: "接",
			Description: "连接私有网关或自建推理服务；模型级上游格式默认 Chat Completions，可按模型覆盖。",
			KeyRequired: false, Custom: true,
			Variants: []Variant{{
				Key: "custom", Label: "自定义",
				Protocols: []Protocol{
					protocol(ProtocolOpenAI, "OpenAI 兼容", ""),
					protocol(ProtocolAnthropic, "Anthropic 兼容", ""),
					protocol(ProtocolGemini, "Gemini 原生", ""),
					protocol(ProtocolOllama, "Ollama 原生", ""),
				},
			}},
			Models: []Model{
				chatModel("private-chat", "Private Chat", "private", CapabilityText),
				chatModel("private-embedding", "Private Embedding", "embedding", CapabilityEmbedding),
			},
		},
	}
}

// Providers returns the built-in provider catalog.
func Providers() []Provider {
	providers := catalog()
	for index := range providers {
		for variantIndex := range providers[index].Variants {
			variant := &providers[index].Variants[variantIndex]
			variant.Endpoint = preferredEndpoint(variant.Protocols)
		}
	}
	return providers
}

// Groups returns the provider groups in display order.
func Groups() []string {
	return []string{GroupRecommended, GroupCloud, GroupLocal, GroupCustom}
}

// FindProvider returns the built-in provider with the supplied key.
func FindProvider(key string) (Provider, bool) {
	for _, provider := range Providers() {
		if provider.Key == key {
			return provider, true
		}
	}
	return Provider{}, false
}

// FindVariant returns one variant of a built-in provider.
func FindVariant(providerKey, variantKey string) (Variant, bool) {
	provider, ok := FindProvider(providerKey)
	if !ok {
		return Variant{}, false
	}
	for _, variant := range provider.Variants {
		if variant.Key == variantKey {
			return variant, true
		}
	}
	return Variant{}, false
}

// FindModel returns one built-in model of a provider.
func FindModel(providerKey, modelID string) (Model, bool) {
	provider, ok := FindProvider(providerKey)
	if !ok {
		return Model{}, false
	}
	for _, model := range provider.Models {
		if model.ID == modelID {
			return model, true
		}
	}
	return Model{}, false
}

func preferredEndpoint(protocols []Protocol) string {
	for _, item := range protocols {
		if item.ID == ProtocolOpenAI {
			return item.Endpoint
		}
	}
	if len(protocols) == 0 {
		return ""
	}
	return protocols[0].Endpoint
}
