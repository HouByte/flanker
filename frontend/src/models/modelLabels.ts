import type { ModelSlot } from "../workbench/client";

export const FORMAT_LABELS: Record<string, string> = {
  responses: "Responses",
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
  return slot.label || slot.slot_key;
}
