import type {
  UpdateEvent,
  UpdatePhase,
  UpdateResult,
  UpdateSnapshot,
} from "../workbench/client";

export function applyUpdateEvent(
  current: UpdateSnapshot,
  event: UpdateEvent,
): UpdateSnapshot {
  switch (event.event) {
    case "update.available":
      return {
        ...current,
        state: "available",
        version: event.version,
        channel: event.channel ?? current.channel,
        phase: undefined,
        error: undefined,
      };
    case "update.not_available":
      return {
        ...current,
        state: "current",
        version: event.version,
        current_version: event.current_version,
        channel: event.channel ?? current.channel,
        phase: undefined,
        downloaded: undefined,
        total: undefined,
        error: undefined,
      };
    case "update.progress":
      return {
        ...current,
        state: event.phase,
        phase: event.phase,
        downloaded: event.phase === "waiting" ? undefined : (event.downloaded ?? current.downloaded),
        total: event.phase === "waiting" ? undefined : (event.total ?? current.total),
        error: undefined,
      };
    case "update.ready":
      return {
        ...current,
        state: "ready",
        version: event.version ?? current.version,
        phase: undefined,
        error: undefined,
      };
    case "update.complete":
      return {
        ...current,
        state: "complete",
        version: event.version ?? current.version,
        phase: undefined,
        error: undefined,
      };
    case "update.error":
      return {
        ...current,
        state: "error",
        phase: undefined,
        downloaded: undefined,
        total: undefined,
        error: {
          code: event.code ?? "update_failed",
          message: event.message ?? "更新失败，请稍后重试",
        },
      };
  }
}

export function updateProgressPercent(snapshot: UpdateSnapshot): number | null {
  if (
    snapshot.downloaded === undefined ||
    snapshot.total === undefined ||
    snapshot.total <= 0
  ) {
    return null;
  }
  return Math.max(0, Math.min(100, Math.floor((snapshot.downloaded / snapshot.total) * 100)));
}

export function updatePhaseLabel(phase: UpdatePhase | string | undefined): string {
  switch (phase) {
    case "waiting":
      return "正在等待 Flanker 退出";
    case "downloading":
      return "正在下载";
    case "verifying":
      return "正在校验";
    case "installing":
      return "正在安装";
    default:
      return "正在准备更新";
  }
}

export function updateResultNotice(result: UpdateResult): string | null {
  if (result.status !== "updated") {
    return null;
  }
  return `Flanker 更新成功：目标版本 ${result.version}，原版本 ${result.previous_version || "未知"}`;
}
