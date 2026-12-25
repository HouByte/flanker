import { describe, expect, it } from "vitest";
import type { Tag, Todo } from "../workbench/client";
import {
  TODO_CACHE_VERSION,
  readTodoCache,
  todoCacheKey,
  writeTodoCache,
} from "./todoCache";

const tag: Tag = {
  id: "tag_1",
  workspace_id: "ws_1",
  name: "Design",
  normalized_key: "design",
  category: null,
  value: "Design",
  color: "#3F7FD9",
  revision: 1,
  created_at_ms: 1000,
  updated_at_ms: 1000,
};

const todo: Todo = {
  id: "todo_1",
  workspace_id: "ws_1",
  owner_user_id: null,
  title: "Cached Todo",
  note: null,
  next_action: null,
  acceptance_criteria: null,
  status: "open",
  status_label_id: null,
  status_label: "未开始",
  status_reason: null,
  priority: "P1",
  due_kind: "none",
  due_day: null,
  due_at_ms: null,
  remind_at_ms: null,
  source_type: "manual",
  source_id: null,
  created_by_type: "user",
  created_by_id: "user_1",
  revision: 1,
  created_at_ms: 1000,
  updated_at_ms: 1000,
  closed_at_ms: null,
  deleted_at_ms: null,
  tags: [tag],
};

describe("Todo read cache", () => {
  it("round-trips workspace and user scoped cache snapshots", () => {
    const storage = window.localStorage;
    writeTodoCache(
      {
        saved_at_ms: 2000,
        incomplete_count: 1,
        todos: [todo],
        tags: [tag],
      },
      "ws_1",
      "user_1",
      storage,
    );

    expect(todoCacheKey("ws_1", "user_1")).not.toBe(todoCacheKey("ws_1", "user_2"));
    expect(readTodoCache("ws_1", "user_1", storage)).toEqual({
      version: TODO_CACHE_VERSION,
      workspace_id: "ws_1",
      user_id: "user_1",
      saved_at_ms: 2000,
      incomplete_count: 1,
      todos: [todo],
      tags: [tag],
    });
    expect(readTodoCache("ws_1", "user_2", storage)).toBeNull();
    expect(readTodoCache("ws_2", "user_1", storage)).toBeNull();
  });

  it("rejects nested Todos and tags from another workspace", () => {
    const storage = window.localStorage;
    writeTodoCache(
      {
        saved_at_ms: 2000,
        incomplete_count: 1,
        todos: [todo],
        tags: [tag],
      },
      "ws_1",
      "user_1",
      storage,
    );
    const key = todoCacheKey("ws_1", "user_1");
    const original = JSON.parse(storage.getItem(key) ?? "{}") as Record<string, unknown>;

    const nestedTodo = structuredClone(original);
    ((nestedTodo.todos as Array<Record<string, unknown>>)[0]!).workspace_id = "ws_other";
    storage.setItem(key, JSON.stringify(nestedTodo));
    expect(readTodoCache("ws_1", "user_1", storage)).toBeNull();

    const nestedTodoTag = structuredClone(original);
    const todoTags = (nestedTodoTag.todos as Array<{ tags: Array<Record<string, unknown>> }>)[0]!
      .tags;
    todoTags[0]!.workspace_id = "ws_other";
    storage.setItem(key, JSON.stringify(nestedTodoTag));
    expect(readTodoCache("ws_1", "user_1", storage)).toBeNull();

    const topLevelTag = structuredClone(original);
    ((topLevelTag.tags as Array<Record<string, unknown>>)[0]!).workspace_id = "ws_other";
    storage.setItem(key, JSON.stringify(topLevelTag));
    expect(readTodoCache("ws_1", "user_1", storage)).toBeNull();
  });

  it("rejects corrupt, stale-schema, or cross-workspace payloads", () => {
    const storage = window.localStorage;
    const key = todoCacheKey("ws_1", "user_1");
    storage.setItem(key, "{not json");
    expect(readTodoCache("ws_1", "user_1", storage)).toBeNull();

    storage.setItem(
      key,
      JSON.stringify({
        version: 99,
        workspace_id: "ws_1",
        user_id: "user_1",
        saved_at_ms: 2000,
        incomplete_count: 1,
        todos: [todo],
        tags: [tag],
      }),
    );
    expect(readTodoCache("ws_1", "user_1", storage)).toBeNull();

    storage.setItem(
      key,
      JSON.stringify({
        version: TODO_CACHE_VERSION,
        workspace_id: "ws_other",
        user_id: "user_1",
        saved_at_ms: 2000,
        incomplete_count: 1,
        todos: [todo],
        tags: [tag],
      }),
    );
    expect(readTodoCache("ws_1", "user_1", storage)).toBeNull();
  });
});
