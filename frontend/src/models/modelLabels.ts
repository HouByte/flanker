import type {
  ModelCatalogModel,
  ModelSlot,
  ModelSlotKey,
} from "../workbench/client";

export const FORMAT_LABELS: Record<string, string> = {
  responses: "Responses（暂不支持）",
  chat: "Chat Completions",
  anthropic: "Anthropic Messages",
  gemini: "Gemini Native",
  embedding: "Embeddings",
  ollama: "Ollama 原生",
};

export const CAPABILITY_LABELS: Record<string, string> = {
  text: "文本",
  image: "图像",
  embedding: "嵌入",
  audio: "音频",
  video: "视频",
  rerank: "重排",
};

export const SLOT_LABELS: Record<ModelSlotKey, string> = {
  assistant: "默认助手",
  quick: "快速任务",
  complex: "复杂任务",
  translation: "翻译",
};

export const SLOT_HINTS: Record<ModelSlotKey, string> = {
  assistant: "所有对话默认使用的模型。",
  quick: "后台短任务的默认模型，未设置时跟随默认助手。",
  complex: "长时间推理任务的默认模型，未设置时跟随默认助手。",
  translation: "翻译 Agent 使用的模型，未设置时跟随默认助手。",
};

export const SLOT_ORDER: ModelSlotKey[] = ["assistant", "quick", "complex", "translation"];

export function formatLabel(format: string | null | undefined): string {
  if (!format) {
    return "未声明";
  }
  return FORMAT_LABELS[format] ?? format;
}

export function capabilityLabel(capability: string): string {
  return CAPABILITY_LABELS[capability] ?? capability;
}

export function slotLabel(slot: ModelSlot): string {
  return slot.label || SLOT_LABELS[slot.slot_key];
}


const runtimeFormats = new Set(["chat", "anthropic", "gemini", "ollama"]);

export function isRuntimeFormat(format: string | null | undefined): boolean {
  return Boolean(format && runtimeFormats.has(format));
}

export function preferredRuntimeFormat(
  model: Pick<ModelCatalogModel, "native_formats" | "recommended_format">,
): string | null {
  if (isRuntimeFormat(model.recommended_format)) {
    return model.recommended_format;
  }
  return model.native_formats.find(isRuntimeFormat) ?? null;
}

export function isModelSelectable(model: ModelCatalogModel): boolean {
  return model.available !== false && preferredRuntimeFormat(model) !== null;
}


export const AUTH_TYPE_LABELS: Record<string, string> = {
  auto: "自动推断",
  bearer: "Bearer Token",
  "x-api-key": "x-api-key",
  "api-key": "供应商 API Key",
  none: "无鉴权",
};

export function authTypeLabel(value: string): string {
  return AUTH_TYPE_LABELS[value] ?? value;
}


export function formatTokenLimit(value: number | null | undefined): string {
  if (!value || value <= 0) {
    return "";
  }
  if (value >= 1_000_000) {
    const millions = value / 1_000_000;
    return `${Number.isInteger(millions) ? millions : millions.toFixed(1)}M`;
  }
  if (value >= 1_000) {
    const thousands = value / 1_000;
    return `${Number.isInteger(thousands) ? thousands : thousands.toFixed(1)}K`;
  }
  return String(value);
}
