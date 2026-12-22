import type { ConnectionState, WorkspaceSummary } from "../workbench/client";

export type ConnectionTone = "ready" | "pending" | "offline";

const ROLE_LABELS: Record<string, string> = {
  owner: "所有者",
  admin: "管理员",
  member: "成员",
};

export function roleLabel(role: string): string {
  return ROLE_LABELS[role] ?? (role || "未知角色");
}

export function workspaceStatusLabel(status: WorkspaceSummary["status"]): string {
  return status === "active" ? "可用" : "已停用";
}

export function connectionLabel(connection: ConnectionState): string {
  switch (connection.status) {
    case "ready":
      return "已连接";
    case "reconnecting":
      return "正在重连";
    case "offline":
      return "已断开";
    default:
      return "正在连接";
  }
}

export function connectionDescription(connection: ConnectionState): string {
  switch (connection.status) {
    case "ready":
      return `本地核心已连接 · ${connection.session.workspace.name}`;
    case "reconnecting":
      return `本地核心连接中断，正在尝试重连（第 ${connection.attempt} 次）`;
    case "offline":
      return connection.error.message || "无法连接本地核心";
    default:
      return "正在连接本地核心";
  }
}

export function connectionTone(connection: ConnectionState): ConnectionTone {
  if (connection.status === "ready") {
    return "ready";
  }
  if (connection.status === "offline") {
    return "offline";
  }
  return "pending";
}

export function displayInitials(name: string): string {
  const trimmed = name.trim();
  if (!trimmed) {
    return "本";
  }
  const parts = trimmed.split(/\s+/).filter(Boolean);
  if (parts.length > 1) {
    return `${Array.from(parts[0] ?? "")[0] ?? ""}${Array.from(parts[1] ?? "")[0] ?? ""}`.toUpperCase();
  }
  return Array.from(trimmed).slice(0, 2).join("").toUpperCase();
}
