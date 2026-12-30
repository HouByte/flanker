import type {
  PortalReasoningEffort,
  PortalRunStatus,
  PortalVisibility,
} from "../workbench/client";
import { toastMessageForError, WorkbenchError } from "../workbench/errors";

export function portalErrorMessage(error: unknown): string {
  if (
    error instanceof WorkbenchError &&
    ["validation_failed", "conflict", "revision_conflict", "not_found"].includes(
      error.code,
    ) &&
    error.message
  ) {
    return error.message;
  }
  return toastMessageForError(error);
}

export function formatPortalTime(value: number): string {
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) {
    return "—";
  }
  const pad = (part: number) => String(part).padStart(2, "0");
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

export function visibilityLabel(value: PortalVisibility): string {
  return value === "local" ? "仅本机" : "对外开放";
}

export function reasoningEffortLabel(value: PortalReasoningEffort): string {
  switch (value) {
    case "low":
      return "低";
    case "high":
      return "高";
    default:
      return "中";
  }
}

export function portalRunStatusLabel(value: PortalRunStatus | string): string {
  switch (value) {
    case "queued":
      return "排队中";
    case "running":
      return "回答中";
    case "succeeded":
      return "已回答";
    case "failed":
      return "失败";
    case "canceled":
      return "已取消";
    default:
      return value || "未知";
  }
}

export function portalBaseURL(endpoint: string | undefined): string | null {
  if (!endpoint) {
    return null;
  }
  try {
    return new URL(endpoint).origin;
  } catch {
    return null;
  }
}

export function truncateRunes(value: string, limit: number): string {
  const runes = Array.from(value);
  if (runes.length <= limit) {
    return value;
  }
  return `${runes.slice(0, Math.max(0, limit - 1)).join("")}…`;
}

export function portalTodoTitle(question: string): string {
  return `回复外部提问：${truncateRunes(question.trim(), 120)}`;
}
