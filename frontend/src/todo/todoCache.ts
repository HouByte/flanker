import type { Tag, Todo, TodoStatus } from "../workbench/client";

export const TODO_CACHE_VERSION = 1;
export const TODO_CACHE_PREFIX = "flanker.todo.cache.v1";

export interface TodoCacheSnapshot {
  version: typeof TODO_CACHE_VERSION;
  workspace_id: string;
  user_id: string;
  saved_at_ms: number;
  incomplete_count: number | null;
  todos: Todo[];
  tags: Tag[];
}

const VALID_STATUSES = new Set<TodoStatus>([
  "open",
  "doing",
  "waiting",
  "blocked",
  "done",
  "canceled",
]);

function resolveStorage(storage?: Storage): Storage | null {
  if (storage) {
    return storage;
  }
  if (typeof window === "undefined") {
    return null;
  }
  try {
    return window.localStorage;
  } catch {
    return null;
  }
}

export function todoCacheKey(workspaceId: string, userId: string): string {
  return `${TODO_CACHE_PREFIX}:${workspaceId}:${userId}`;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isValidTag(value: unknown, expectedWorkspaceId: string): value is Tag {
  if (!isRecord(value)) {
    return false;
  }
  return (
    typeof value.id === "string" &&
    value.workspace_id === expectedWorkspaceId &&
    typeof value.name === "string" &&
    typeof value.normalized_key === "string" &&
    typeof value.revision === "number" &&
    typeof value.created_at_ms === "number" &&
    typeof value.updated_at_ms === "number"
  );
}

function isValidTodo(value: unknown, expectedWorkspaceId: string): value is Todo {
  if (!isRecord(value)) {
    return false;
  }
  return (
    typeof value.id === "string" &&
    value.workspace_id === expectedWorkspaceId &&
    typeof value.title === "string" &&
    typeof value.status === "string" &&
    VALID_STATUSES.has(value.status as TodoStatus) &&
    typeof value.due_kind === "string" &&
    typeof value.revision === "number" &&
    typeof value.created_at_ms === "number" &&
    typeof value.updated_at_ms === "number" &&
    Array.isArray(value.tags) &&
    value.tags.every((tag) => isValidTag(tag, expectedWorkspaceId))
  );
}

export function readTodoCache(
  workspaceId: string,
  userId: string,
  storage?: Storage,
): TodoCacheSnapshot | null {
  const target = resolveStorage(storage);
  if (!target || !workspaceId || !userId) {
    return null;
  }
  try {
    const raw = target.getItem(todoCacheKey(workspaceId, userId));
    if (!raw) {
      return null;
    }
    const parsed: unknown = JSON.parse(raw);
    if (!isRecord(parsed)) {
      return null;
    }
    if (
      parsed.version !== TODO_CACHE_VERSION ||
      parsed.workspace_id !== workspaceId ||
      parsed.user_id !== userId ||
      typeof parsed.saved_at_ms !== "number" ||
      !Number.isFinite(parsed.saved_at_ms) ||
      !Array.isArray(parsed.todos) ||
      !parsed.todos.every((todo) => isValidTodo(todo, workspaceId)) ||
      !Array.isArray(parsed.tags) ||
      !parsed.tags.every((tag) => isValidTag(tag, workspaceId))
    ) {
      return null;
    }
    if (
      parsed.incomplete_count !== null &&
      (typeof parsed.incomplete_count !== "number" ||
        !Number.isFinite(parsed.incomplete_count) ||
        parsed.incomplete_count < 0)
    ) {
      return null;
    }
    return {
      version: TODO_CACHE_VERSION,
      workspace_id: workspaceId,
      user_id: userId,
      saved_at_ms: parsed.saved_at_ms,
      incomplete_count: parsed.incomplete_count as number | null,
      todos: parsed.todos.slice(0, 200),
      tags: parsed.tags.slice(0, 200),
    };
  } catch {
    return null;
  }
}

export function writeTodoCache(
  snapshot: Omit<TodoCacheSnapshot, "version" | "workspace_id" | "user_id">,
  workspaceId: string,
  userId: string,
  storage?: Storage,
): void {
  const target = resolveStorage(storage);
  if (!target || !workspaceId || !userId) {
    return;
  }
  const payload: TodoCacheSnapshot = {
    version: TODO_CACHE_VERSION,
    workspace_id: workspaceId,
    user_id: userId,
    saved_at_ms: snapshot.saved_at_ms,
    incomplete_count: snapshot.incomplete_count,
    todos: snapshot.todos.slice(0, 200),
    tags: snapshot.tags.slice(0, 200),
  };
  try {
    target.setItem(todoCacheKey(workspaceId, userId), JSON.stringify(payload));
  } catch {
    // Cache writes are best-effort and must not block Todo operations.
  }
}

export function clearTodoCache(
  workspaceId: string,
  userId: string,
  storage?: Storage,
): void {
  const target = resolveStorage(storage);
  if (!target || !workspaceId || !userId) {
    return;
  }
  try {
    target.removeItem(todoCacheKey(workspaceId, userId));
  } catch {
    // Cache cleanup is best-effort.
  }
}
