import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { App } from "../App";
import { PREFERENCES_STORAGE_KEY } from "../app/preferences";
import type {
  AddActivityInput,
  ArchiveStatusLabelInput,
  ArchiveStatusLabelResult,
  ConnectionState,
  CreateStatusLabelInput,
  CreateTagInput,
  CreateTodoInput,
  DeleteTagInput,
  DeleteTagResult,
  IdempotentRequestOptions,
  ListTodoActivitiesInput,
  LinkResult,
  LinkTodoInput,
  ListTodosInput,
  MergeTagsInput,
  MergeTagsResult,
  RenameStatusLabelInput,
  RenameTagInput,
  ReorderTagsInput,
  ReplaceTodoTagsInput,
  Session,
  SetTagColorInput,
  StatusLabel,
  Tag,
  TagList,
  Todo,
  TodoActivity,
  TodoDetail,
  TodoLink,
  TodoPage,
  UnlinkResult,
  UnlinkTodoInput,
  UpdateTodoInput,
  WorkbenchClient,
} from "../workbench/client";
import type { EventBatch } from "../workbench/events";
import { WorkbenchError } from "../workbench/errors";
import { todoCacheKey, writeTodoCache } from "./todoCache";
import { epochDayFromParts } from "./todoPresentation";

const NOW = Date.UTC(2026, 11, 22, 0, 0, 0);
const USER_ID = "user_test";
const DEFAULT_STATUS_LABELS: Record<Todo["status"], string> = {
  open: "未开始",
  doing: "进行中",
  waiting: "等待",
  blocked: "阻塞",
  done: "已完成",
  canceled: "已取消",
};

const session: Session = {
  user: {
    id: USER_ID,
    display_name: "林测试",
    locale: "zh-CN",
    timezone: "Asia/Shanghai",
  },
  scopes: [
    "todo.read",
    "todo.write",
    "todo.complete",
    "tag.read",
    "tag.write",
  ],
};

function makeTag(overrides: Partial<Tag> & { id: string; name: string }): Tag {
  const key = overrides.name.normalize("NFKC").toLowerCase();
  return {
    id: overrides.id,
    name: overrides.name,
    normalized_key: overrides.normalized_key ?? key,
    category: overrides.category ?? null,
    value: overrides.value ?? overrides.name,
    color: overrides.color ?? "#3F7FD9",
    revision: overrides.revision ?? 1,
    created_at_ms: overrides.created_at_ms ?? NOW,
    updated_at_ms: overrides.updated_at_ms ?? NOW,
  };
}

function makeTodo(overrides: Partial<Todo> & { id: string }): Todo {
  return {
    id: overrides.id,
    owner_user_id: null,
    title: overrides.title ?? overrides.id,
    note: overrides.note ?? null,
    next_action: overrides.next_action ?? null,
    acceptance_criteria: overrides.acceptance_criteria ?? null,
    status: overrides.status ?? "open",
    status_label_id: overrides.status_label_id ?? null,
    status_label: overrides.status_label ?? DEFAULT_STATUS_LABELS[overrides.status ?? "open"],
    status_reason: overrides.status_reason ?? null,
    priority: overrides.priority ?? null,
    due_kind: overrides.due_kind ?? "none",
    due_day: overrides.due_day ?? null,
    due_at_ms: overrides.due_at_ms ?? null,
    remind_at_ms: overrides.remind_at_ms ?? null,
    source_type: overrides.source_type ?? "manual",
    source_id: overrides.source_id ?? null,
    created_by_type: overrides.created_by_type ?? "user",
    created_by_id: overrides.created_by_id ?? USER_ID,
    revision: overrides.revision ?? 1,
    created_at_ms: overrides.created_at_ms ?? NOW,
    updated_at_ms: overrides.updated_at_ms ?? NOW,
    closed_at_ms: overrides.closed_at_ms ?? null,
    deleted_at_ms: overrides.deleted_at_ms ?? null,
    tags: overrides.tags ?? [],
  };
}

function makeActivity(
  overrides: Partial<TodoActivity> & { id: string; todo_id: string },
): TodoActivity {
  return {
    id: overrides.id,
    todo_id: overrides.todo_id,
    kind: overrides.kind ?? "created",
    actor_type: overrides.actor_type ?? "user",
    actor_id: overrides.actor_id ?? USER_ID,
    body: overrides.body ?? null,
    data: overrides.data ?? null,
    created_at_ms: overrides.created_at_ms ?? NOW,
  };
}

interface HarnessOptions {
  todos?: Todo[];
  tags?: Tag[];
  statusLabels?: StatusLabel[];
  activities?: Record<string, TodoActivity[]>;
  links?: Record<string, TodoLink[]>;
  listError?: WorkbenchError;
}

function cloneTodo(todo: Todo): Todo {
  return {
    ...todo,
    tags: todo.tags.map((tag) => ({ ...tag })),
    ...(todo.links ? { links: todo.links.map((link) => ({ ...link })) } : {}),
  };
}

function createHarness(options: HarnessOptions = {}) {
  let sequence = 0;
  const state = {
    todos: (options.todos ?? []).map(cloneTodo),
    tags: (options.tags ?? []).map((tag) => ({ ...tag })),
    statusLabels: (options.statusLabels ?? []).map((item) => ({ ...item })),
    activities: new Map<string, TodoActivity[]>(
      Object.entries(options.activities ?? {}).map(([todoId, items]) => [
        todoId,
        items.map((item) => ({ ...item })),
      ]),
    ),
    links: new Map<string, TodoLink[]>(
      Object.entries(options.links ?? {}).map(([todoId, items]) => [
        todoId,
        items.map((item) => ({ ...item })),
      ]),
    ),
    listError: options.listError ?? null,
    tagOrderRevision: 1,
    connection: { status: "ready", session } as ConnectionState,
  };

  const eventListeners = new Set<(batch: EventBatch) => void>();
  const connectionListeners = new Set<(connection: ConnectionState) => void>();

  const nextId = (prefix: string) => {
    sequence += 1;
    return `${prefix}_${sequence}`;
  };
  const findTodo = (todoId: string): Todo => {
    const todo = state.todos.find((item) => item.id === todoId);
    if (!todo) {
      throw new WorkbenchError("not_found", "Todo not found");
    }
    return todo;
  };
  const findTag = (tagId: string): Tag => {
    const tag = state.tags.find((item) => item.id === tagId);
    if (!tag) {
      throw new WorkbenchError("not_found", "Tag not found");
    }
    return tag;
  };
  const findStatusLabel = (statusLabelId: string): StatusLabel => {
    const label = state.statusLabels.find((item) => item.id === statusLabelId);
    if (!label) {
      throw new WorkbenchError("not_found", "Status label not found");
    }
    return label;
  };
  const ensureTagByName = (rawName: string): Tag => {
    const name = rawName.normalize("NFKC").trim().replace(/^#+/, "");
    const key = name.toLowerCase();
    const existing = state.tags.find((tag) => tag.normalized_key === key);
    if (existing) {
      return existing;
    }
    const created = makeTag({ id: nextId("tag"), name });
    state.tags.push(created);
    state.tagOrderRevision += 1;
    return created;
  };
  const checkRevision = (todo: Todo, expected: number) => {
    if (todo.revision !== expected) {
      throw new WorkbenchError("revision_conflict", "conflict", {
        currentRevision: todo.revision,
      });
    }
  };

  const defaults = {
    listTodos: async (input: ListTodosInput = {}): Promise<TodoPage> => {
      if (state.listError) {
        throw state.listError;
      }
      let items = state.todos.map((todo) => ({
        ...cloneTodo(todo),
        links: (state.links.get(todo.id) ?? []).map((link) => ({ ...link })),
      }));
      if (input.statuses && input.statuses.length > 0) {
        items = items.filter((item) => input.statuses?.includes(item.status));
      }
      const query = input.q?.trim().toLowerCase();
      if (query) {
        items = items.filter((item) => {
          const haystack = [
            item.title,
            item.note ?? "",
            item.next_action ?? "",
            item.acceptance_criteria ?? "",
            item.tags.map((tag) => tag.name).join(" "),
          ]
            .join(" ")
            .toLowerCase();
          return haystack.includes(query);
        });
      }
      const keySet = (keys: string[]) => new Set(keys);
      if (input.tags_all?.length) {
        const wanted = keySet(input.tags_all);
        items = items.filter((item) =>
          item.tags.some((tag) => wanted.has(tag.normalized_key)),
        );
        if (wanted.size > 1) {
          items = items.filter((item) =>
            [...wanted].every((key) => item.tags.some((tag) => tag.normalized_key === key)),
          );
        }
      }
      if (input.tags_any?.length) {
        const wanted = keySet(input.tags_any);
        items = items.filter((item) =>
          item.tags.some((tag) => wanted.has(tag.normalized_key)),
        );
      }
      if (input.tags_none?.length) {
        const unwanted = keySet(input.tags_none);
        items = items.filter(
          (item) => !item.tags.some((tag) => unwanted.has(tag.normalized_key)),
        );
      }
      const limit = input.limit ?? 50;
      const offset = input.cursor ? Number(input.cursor) : 0;
      const pageItems = items.slice(offset, offset + limit);
      const hasMore = offset + limit < items.length;
      return {
        items: pageItems,
        next_cursor: hasMore ? String(offset + limit) : null,
        has_more: hasMore,
      };
    },
    getTodo: async ({ todo_id }: { todo_id: string; include_links?: boolean }): Promise<TodoDetail> => {
      const todo = findTodo(todo_id);
      return {
        ...cloneTodo(todo),
        links: (state.links.get(todo_id) ?? []).map((link) => ({ ...link })),
      };
    },
    createTodo: async (
      input: CreateTodoInput,
      _options: IdempotentRequestOptions,
    ): Promise<Todo> => {
      await Promise.resolve();
      const tags = (input.tag_names ?? []).map((name) => ({ ...ensureTagByName(name) }));
      const created = makeTodo({
        id: nextId("todo"),
        title: input.title,
        status: input.status ?? "open",
        tags,
        revision: 1,
      });
      state.todos.unshift(created);
      state.activities.set(created.id, [
        makeActivity({ id: nextId("activity"), todo_id: created.id, created_at_ms: NOW }),
      ]);
      return cloneTodo(created);
    },
    updateTodo: async (input: UpdateTodoInput): Promise<Todo> => {
      const todo = findTodo(input.todo_id);
      checkRevision(todo, input.expected_revision);
      const next: Todo = {
        ...todo,
        revision: todo.revision + 1,
        updated_at_ms: Date.now(),
        tags: todo.tags.map((tag) => ({ ...tag })),
      };
      if (input.title !== undefined) next.title = input.title;
      if (input.note !== undefined) next.note = input.note;
      if (input.next_action !== undefined) next.next_action = input.next_action;
      if (input.acceptance_criteria !== undefined) {
        next.acceptance_criteria = input.acceptance_criteria;
      }
      if (input.status !== undefined) next.status = input.status;
      if (input.status_label_id !== undefined) {
        next.status_label_id = input.status_label_id;
      }
      if (next.status_label_id) {
        next.status_label = findStatusLabel(next.status_label_id).name;
      } else {
        next.status_label = DEFAULT_STATUS_LABELS[next.status];
      }
      if (input.priority !== undefined) next.priority = input.priority;
      if (input.due_kind !== undefined) next.due_kind = input.due_kind;
      if (input.due_day !== undefined) next.due_day = input.due_day;
      if (input.due_at_ms !== undefined) next.due_at_ms = input.due_at_ms;
      if (input.remind_at_ms !== undefined) next.remind_at_ms = input.remind_at_ms;
      state.todos[state.todos.findIndex((item) => item.id === next.id)] = next;
      state.activities.set(next.id, [
        makeActivity({
          id: nextId("activity"),
          todo_id: next.id,
          kind: "updated",
          data: { changed_fields: Object.keys(input).filter((key) => !key.endsWith("_id")) },
          created_at_ms: Date.now(),
        }),
        ...(state.activities.get(next.id) ?? []),
      ]);
      return cloneTodo(next);
    },
    completeTodo: async (
      {
        todo_id,
        expected_revision,
      }: {
        todo_id: string;
        expected_revision: number;
      },
      _options?: IdempotentRequestOptions,
    ): Promise<Todo> => {
      const todo = findTodo(todo_id);
      checkRevision(todo, expected_revision);
      const completed: Todo = {
        ...todo,
        status: "done",
        status_label_id: null,
        status_label: DEFAULT_STATUS_LABELS.done,
        revision: todo.revision + 1,
        closed_at_ms: Date.now(),
        updated_at_ms: Date.now(),
        tags: todo.tags.map((tag) => ({ ...tag })),
      };
      state.todos[state.todos.findIndex((item) => item.id === completed.id)] = completed;
      state.activities.set(completed.id, [
        makeActivity({
          id: nextId("activity"),
          todo_id: completed.id,
          kind: "completed",
          created_at_ms: Date.now(),
        }),
        ...(state.activities.get(completed.id) ?? []),
      ]);
      return cloneTodo(completed);
    },
    reopenTodo: async (
      {
        todo_id,
        expected_revision,
      }: {
        todo_id: string;
        expected_revision: number;
      },
      _options?: IdempotentRequestOptions,
    ): Promise<Todo> => {
      const todo = findTodo(todo_id);
      checkRevision(todo, expected_revision);
      const reopened: Todo = {
        ...todo,
        status: "open",
        status_label_id: null,
        status_label: DEFAULT_STATUS_LABELS.open,
        revision: todo.revision + 1,
        closed_at_ms: null,
        updated_at_ms: Date.now(),
        tags: todo.tags.map((tag) => ({ ...tag })),
      };
      state.todos[state.todos.findIndex((item) => item.id === reopened.id)] = reopened;
      state.activities.set(reopened.id, [
        makeActivity({
          id: nextId("activity"),
          todo_id: reopened.id,
          kind: "reopened",
          created_at_ms: Date.now(),
        }),
        ...(state.activities.get(reopened.id) ?? []),
      ]);
      return cloneTodo(reopened);
    },
    replaceTodoTags: async (input: ReplaceTodoTagsInput): Promise<Todo> => {
      const todo = findTodo(input.todo_id);
      checkRevision(todo, input.expected_revision);
      const tags = input.tag_ids.map((id) => ({ ...findTag(id) }));
      const updated: Todo = {
        ...todo,
        tags,
        revision: todo.revision + 1,
        updated_at_ms: Date.now(),
      };
      state.todos[state.todos.findIndex((item) => item.id === updated.id)] = updated;
      state.activities.set(updated.id, [
        makeActivity({
          id: nextId("activity"),
          todo_id: updated.id,
          kind: "tags_changed",
          data: { changed_fields: ["tags"] },
          created_at_ms: Date.now(),
        }),
        ...(state.activities.get(updated.id) ?? []),
      ]);
      return cloneTodo(updated);
    },
    addTodoActivity: async (
      input: AddActivityInput,
      _options?: IdempotentRequestOptions,
    ): Promise<Todo> => {
      const todo = findTodo(input.todo_id);
      checkRevision(todo, input.expected_revision);
      const updated: Todo = {
        ...todo,
        revision: todo.revision + 1,
        updated_at_ms: Date.now(),
        tags: todo.tags.map((tag) => ({ ...tag })),
      };
      state.todos[state.todos.findIndex((item) => item.id === updated.id)] = updated;
      state.activities.set(updated.id, [
        makeActivity({
          id: nextId("activity"),
          todo_id: updated.id,
          kind: "comment",
          body: input.body,
          created_at_ms: Date.now(),
        }),
        ...(state.activities.get(updated.id) ?? []),
      ]);
      return cloneTodo(updated);
    },
    linkTodo: async (
      input: LinkTodoInput,
      _options: IdempotentRequestOptions,
    ): Promise<LinkResult> => {
      const todo = findTodo(input.todo_id);
      checkRevision(todo, input.expected_revision);
      const duplicate = (state.links.get(todo.id) ?? []).some(
        (link) =>
          link.relation === input.relation &&
          link.target_type === input.target_type &&
          link.target_id === input.target_id,
      );
      if (duplicate) {
        throw new WorkbenchError("conflict", "Todo is already linked to that target");
      }
      const link: TodoLink = {
        id: nextId("link"),
        todo_id: todo.id,
        relation: input.relation,
        target_type: input.target_type,
        target_id: input.target_id,
        target_revision: input.target_revision ?? null,
        label_snapshot: input.label_snapshot ?? null,
        created_by_type: "user",
        created_by_id: USER_ID,
        created_at_ms: Date.now(),
      };
      state.links.set(todo.id, [...(state.links.get(todo.id) ?? []), link]);
      const updated: Todo = {
        ...todo,
        revision: todo.revision + 1,
        updated_at_ms: Date.now(),
        tags: todo.tags.map((tag) => ({ ...tag })),
      };
      state.todos[state.todos.findIndex((item) => item.id === updated.id)] = updated;
      state.activities.set(updated.id, [
        makeActivity({
          id: nextId("activity"),
          todo_id: updated.id,
          kind: "link_added",
          data: { link_id: link.id, relation: link.relation, target_type: link.target_type, target_id: link.target_id },
          created_at_ms: Date.now(),
        }),
        ...(state.activities.get(updated.id) ?? []),
      ]);
      return { todo: cloneTodo(updated), link: { ...link } };
    },
    unlinkTodo: async (input: UnlinkTodoInput): Promise<UnlinkResult> => {
      const todo = findTodo(input.todo_id);
      checkRevision(todo, input.expected_revision);
      const links = state.links.get(todo.id) ?? [];
      if (!links.some((link) => link.id === input.link_id)) {
        throw new WorkbenchError("not_found", "Link not found");
      }
      state.links.set(
        todo.id,
        links.filter((link) => link.id !== input.link_id),
      );
      const updated: Todo = {
        ...todo,
        revision: todo.revision + 1,
        updated_at_ms: Date.now(),
        tags: todo.tags.map((tag) => ({ ...tag })),
      };
      state.todos[state.todos.findIndex((item) => item.id === updated.id)] = updated;
      state.activities.set(updated.id, [
        makeActivity({
          id: nextId("activity"),
          todo_id: updated.id,
          kind: "link_removed",
          data: { link_id: input.link_id, removed: true },
          created_at_ms: Date.now(),
        }),
        ...(state.activities.get(updated.id) ?? []),
      ]);
      return { todo: cloneTodo(updated), removed_link_id: input.link_id };
    },
    listTodoActivities: async (input: ListTodoActivitiesInput): Promise<TodoActivity[]> => {
      const items = [...(state.activities.get(input.todo_id) ?? [])];
      return items
        .sort((left, right) => right.created_at_ms - left.created_at_ms)
        .slice(0, input.limit ?? 50)
        .map((item) => ({ ...item }));
    },
    listTags: async (input: { q?: string; limit?: number } = {}): Promise<TagList> => {
      const q = input.q?.normalize("NFKC").trim().toLowerCase() ?? "";
      return {
        items: state.tags
          .filter(
            (tag) =>
              !q ||
              tag.normalized_key.includes(q) ||
              tag.name.normalize("NFKC").toLowerCase().includes(q),
          )
          .slice(0, input.limit ?? 50)
          .map((tag) => ({ ...tag })),
        revision: state.tagOrderRevision,
      };
    },
    searchTags: async (input: { q?: string; limit?: number } = {}): Promise<Tag[]> => {
      const q = input.q?.normalize("NFKC").trim().toLowerCase() ?? "";
      return state.tags
        .filter(
          (tag) =>
            !q ||
            tag.normalized_key.includes(q) ||
            tag.name.normalize("NFKC").toLowerCase().includes(q),
        )
        .slice(0, input.limit ?? 50)
        .map((tag) => ({ ...tag }));
    },
    reorderTags: async (input: ReorderTagsInput): Promise<TagList> => {
      if (input.expected_revision !== state.tagOrderRevision) {
        throw new WorkbenchError("revision_conflict", "conflict", {
          currentRevision: state.tagOrderRevision,
        });
      }
      if (
        input.tag_ids.length !== state.tags.length ||
        new Set(input.tag_ids).size !== state.tags.length
      ) {
        throw new WorkbenchError("validation_failed", "tag_ids must include every tag");
      }
      const byId = new Map(state.tags.map((tag) => [tag.id, tag]));
      const nextTags: Tag[] = [];
      for (const id of input.tag_ids) {
        const tag = byId.get(id);
        if (!tag) {
          throw new WorkbenchError("validation_failed", "unknown tag");
        }
        nextTags.push(tag);
      }
      state.tags = nextTags;
      state.tagOrderRevision += 1;
      const order = new Map(nextTags.map((tag, index) => [tag.id, index]));
      for (const todo of state.todos) {
        todo.tags = [...todo.tags].sort(
          (left, right) =>
            (order.get(left.id) ?? Number.MAX_SAFE_INTEGER) -
              (order.get(right.id) ?? Number.MAX_SAFE_INTEGER) ||
            left.id.localeCompare(right.id),
        );
      }
      return {
        items: state.tags.map((tag) => ({ ...tag })),
        revision: state.tagOrderRevision,
      };
    },
    createTag: async (input: CreateTagInput): Promise<Tag> => ({ ...ensureTagByName(input.name) }),
    renameTag: async (input: RenameTagInput): Promise<Tag> => {
      const tag = findTag(input.tag_id);
      checkRevision(tag as unknown as Todo, input.expected_revision);
      tag.name = input.name.normalize("NFKC").trim().replace(/^#+/, "");
      tag.normalized_key = tag.name.toLowerCase();
      tag.revision += 1;
      tag.updated_at_ms = Date.now();
      return { ...tag };
    },
    mergeTags: async (input: MergeTagsInput): Promise<MergeTagsResult> => {
      if (!input.target_id || input.target_revision === undefined) {
        throw new WorkbenchError("validation_failed", "target is required");
      }
      const target = findTag(input.target_id);
      checkRevision(target as unknown as Todo, input.target_revision);
      for (const sourceId of input.source_ids) {
        const source = findTag(sourceId);
        const expected = input.source_revisions[sourceId];
        if (expected === undefined) {
          throw new WorkbenchError("validation_failed", "source revision is required");
        }
        checkRevision(source as unknown as Todo, expected);
      }
      const sourceSet = new Set(input.source_ids);
      target.revision += 1;
      target.updated_at_ms = Date.now();
      state.tags = state.tags
        .filter((tag) => !sourceSet.has(tag.id))
        .map((tag) => (tag.id === target.id ? target : tag));
      for (const todo of state.todos) {
        const hadSource = todo.tags.some((tag) => sourceSet.has(tag.id));
        const hadTarget = todo.tags.some((tag) => tag.id === target.id);
        if (!hadSource && !hadTarget) {
          continue;
        }
        const nextTags = todo.tags
          .filter((tag) => !sourceSet.has(tag.id))
          .map((tag) => (tag.id === target.id ? { ...target } : tag));
        if (hadSource && !nextTags.some((tag) => tag.id === target.id)) {
          nextTags.push({ ...target });
        }
        todo.tags = nextTags;
      }
      return {
        target: { ...target },
        merged_source_ids: [...input.source_ids],
        affected_todo_ids: state.todos
          .filter((todo) => todo.tags.some((tag) => tag.id === target.id))
          .map((todo) => todo.id),
      };
    },
    deleteTag: async (input: DeleteTagInput): Promise<DeleteTagResult> => {
      const tag = findTag(input.tag_id);
      checkRevision(tag as unknown as Todo, input.expected_revision);
      state.tags = state.tags.filter((item) => item.id !== input.tag_id);
      for (const todo of state.todos) {
        todo.tags = todo.tags.filter((item) => item.id !== input.tag_id);
      }
      return { tag_id: input.tag_id, deleted: true };
    },
    setTagColor: async (input: SetTagColorInput): Promise<Tag> => {
      const tag = findTag(input.tag_id);
      checkRevision(tag as unknown as Todo, input.expected_revision);
      for (const item of state.tags) {
        if (item.id === tag.id || (tag.category && item.category === tag.category)) {
          item.color = input.color.toUpperCase();
          item.revision += 1;
          item.updated_at_ms = Date.now();
        }
      }
      return { ...tag };
    },
    listStatusLabels: async (): Promise<StatusLabel[]> =>
      state.statusLabels.map((item) => ({ ...item })),
    createStatusLabel: async (input: CreateStatusLabelInput): Promise<StatusLabel> => {
      const item: StatusLabel = {
        id: nextId("status"),
        name: input.name,
        normalized_key: input.name.toLowerCase(),
        bucket: input.bucket,
        revision: 1,
        created_at_ms: Date.now(),
        updated_at_ms: Date.now(),
        archived_at_ms: null,
      };
      state.statusLabels.push(item);
      return { ...item };
    },
    renameStatusLabel: async (input: RenameStatusLabelInput): Promise<StatusLabel> => {
      const item = findStatusLabel(input.status_label_id);
      checkRevision(item as unknown as Todo, input.expected_revision);
      item.name = input.name;
      item.normalized_key = input.name.toLowerCase();
      item.revision += 1;
      item.updated_at_ms = Date.now();
      for (const todo of state.todos) {
        if (todo.status_label_id === item.id) todo.status_label = item.name;
      }
      return { ...item };
    },
    archiveStatusLabel: async (
      input: ArchiveStatusLabelInput,
    ): Promise<ArchiveStatusLabelResult> => {
      const item = findStatusLabel(input.status_label_id);
      checkRevision(item as unknown as Todo, input.expected_revision);
      if (state.todos.some((todo) => todo.status_label_id === item.id)) {
        throw new WorkbenchError("conflict", "status label in use");
      }
      state.statusLabels = state.statusLabels.filter((entry) => entry.id !== item.id);
      return { status_label_id: item.id, archived: true };
    },
  };

  const listTodos = vi.fn(defaults.listTodos);
  const getTodo = vi.fn(defaults.getTodo);
  const createTodo = vi.fn(defaults.createTodo);
  const updateTodo = vi.fn(defaults.updateTodo);
  const completeTodo = vi.fn(defaults.completeTodo);
  const reopenTodo = vi.fn(defaults.reopenTodo);
  const replaceTodoTags = vi.fn(defaults.replaceTodoTags);
  const addTodoActivity = vi.fn(defaults.addTodoActivity);
  const linkTodo = vi.fn(defaults.linkTodo);
  const unlinkTodo = vi.fn(defaults.unlinkTodo);
  const listTodoActivities = vi.fn(defaults.listTodoActivities);
  const openExternalURL = vi.fn(async (_url: string) => undefined);
  const listTags = vi.fn(defaults.listTags);
  const searchTags = vi.fn(defaults.searchTags);
  const reorderTags = vi.fn(defaults.reorderTags);
  const createTag = vi.fn(defaults.createTag);
  const renameTag = vi.fn(defaults.renameTag);
  const mergeTags = vi.fn(defaults.mergeTags);
  const deleteTag = vi.fn(defaults.deleteTag);
  const setTagColor = vi.fn(defaults.setTagColor);
  const listStatusLabels = vi.fn(defaults.listStatusLabels);
  const createStatusLabel = vi.fn(defaults.createStatusLabel);
  const renameStatusLabel = vi.fn(defaults.renameStatusLabel);
  const archiveStatusLabel = vi.fn(defaults.archiveStatusLabel);

  const client = {
    get connectionState() {
      return state.connection;
    },
    info: vi.fn(async () => ({ name: "Flanker", version: "0.0.5" })),
    session: vi.fn(async () => session),
    capabilities: vi.fn(async () => []),
    reconnect: vi.fn(async () => session),
    subscribe: vi.fn((listener: (batch: EventBatch) => void) => {
      eventListeners.add(listener);
      return () => eventListeners.delete(listener);
    }),
    subscribeConnection: vi.fn((listener: (connection: ConnectionState) => void) => {
      connectionListeners.add(listener);
      listener(state.connection);
      return () => connectionListeners.delete(listener);
    }),
    listTodos,
    getTodo,
    createTodo,
    updateTodo,
    completeTodo,
    reopenTodo,
    deleteTodo: vi.fn(),
    linkTodo,
    unlinkTodo,
    openExternalURL,
    listTodoLinks: vi.fn(async ({ todo_id }: { todo_id: string }) => [
      ...(state.links.get(todo_id) ?? []),
    ]),
    listTodoActivities,
    addTodoActivity,
    listTags,
    searchTags,
    reorderTags,
    replaceTodoTags,
    createTag,
    renameTag,
    mergeTags,
    deleteTag,
    setTagColor,
    listStatusLabels,
    createStatusLabel,
    renameStatusLabel,
    archiveStatusLabel,
  } as unknown as WorkbenchClient;

  let eventSequence = 0;
  return {
    client,
    state,
    defaults,
    mocks: {
      listTodos,
      getTodo,
      createTodo,
      updateTodo,
      completeTodo,
      reopenTodo,
      replaceTodoTags,
      addTodoActivity,
      linkTodo,
      unlinkTodo,
      listTodoActivities,
      openExternalURL,
      listTags,
      searchTags,
      reorderTags,
      createTag,
      renameTag,
      mergeTags,
      deleteTag,
      setTagColor,
      listStatusLabels,
      createStatusLabel,
      renameStatusLabel,
      archiveStatusLabel,
    },
    emitBatch(overrides: Partial<EventBatch> & { todo_id?: string }) {
      eventSequence += 1;
      const todoId = overrides.todo_id;
      const batch: EventBatch = {
        aggregate_type: "todo",
        aggregate_id: todoId ?? "aggregate",
        todo_id: todoId,
        topics: ["todo.updated"],
        occurred_at_ms: Date.now(),
        emitted_at_ms: Date.now(),
        event_ids: [`event_${eventSequence}`],
        cursor: `cursor_${eventSequence}`,
        ...overrides,
      };
      act(() => {
        for (const listener of eventListeners) {
          listener(batch);
        }
      });
    },
    emitConnection(connection: ConnectionState) {
      state.connection = connection;
      act(() => {
        for (const listener of connectionListeners) {
          listener(connection);
        }
      });
    },
    apiRequestsWithoutCount() {
      return listTodos.mock.calls
        .map(([input]) => input as ListTodosInput | undefined)
        .filter((input) => !(input && Array.isArray(input.statuses)));
    },
  };
}

function installMatchMedia(width: number) {
  const original = window.matchMedia;
  const match = (query: string) => {
    const max = /max-width:\s*(\d+)px/.exec(query);
    if (max) {
      return width <= Number(max[1]);
    }
    const min = /min-width:\s*(\d+)px/.exec(query);
    if (min) {
      return width >= Number(min[1]);
    }
    return false;
  };
  Object.defineProperty(window, "matchMedia", {
    configurable: true,
    writable: true,
    value: vi.fn((query: string) => ({
      matches: match(query),
      media: query,
      onchange: null,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
      dispatchEvent: vi.fn(),
    })),
  });
  return () => {
    Object.defineProperty(window, "matchMedia", {
      configurable: true,
      writable: true,
      value: original,
    });
  };
}

async function flushAsync(rounds = 6) {
  for (let index = 0; index < rounds; index += 1) {
    await act(async () => {
      await Promise.resolve();
    });
  }
}

async function renderTodoApp(harness: ReturnType<typeof createHarness>, width = 1440) {
  const restoreMatchMedia = installMatchMedia(width);
  window.localStorage.setItem(
    PREFERENCES_STORAGE_KEY,
    JSON.stringify({
      navCollapsed: false,
      conversationCollapsed: false,
      activeView: "todos",
      selectedSettingsCategory: "general",
      previousWorkbenchView: "todos",
    }),
  );
  render(<App client={harness.client} />);
  await screen.findByRole("heading", { level: 1, name: "待办" });
  await flushAsync();
  return { restoreMatchMedia };
}

async function openTodoForInspection(title: string, expectedRole: "complementary" | "dialog" = "complementary") {
  fireEvent.click(screen.getByRole("button", { name: `打开待办：${title}` }));
  await flushAsync();
  await waitFor(() =>
    expect(screen.getByRole(expectedRole, { name: "待办检查器" })).toBeInTheDocument(),
  );
  await waitFor(() => expect(screen.getByLabelText("标题")).toBeInTheDocument());
  return screen.getByRole(expectedRole, { name: "待办检查器" });
}

function activateButtonFromKeyboard(button: HTMLElement) {
  button.focus();
  fireEvent.keyDown(button, { key: "Enter", code: "Enter" });
  // jsdom does not synthesize a button click from the browser's Enter default action.
  if (button instanceof HTMLButtonElement && !button.disabled) {
    button.click();
  }
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((resolvePromise, rejectPromise) => {
    resolve = resolvePromise;
    reject = rejectPromise;
  });
  return { promise, resolve, reject };
}

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

describe("Todo workbench", () => {
  it("shows real incomplete count in the rail badge and Todo header without fake data", async () => {
    const tags = [makeTag({ id: "tag_design", name: "设计" })];
    const harness = createHarness({
      tags,
      todos: [
        makeTodo({ id: "todo_open", title: "开放事项", tags: [tags[0] as Tag] }),
        makeTodo({ id: "todo_waiting", title: "等待事项", status: "waiting" }),
        makeTodo({ id: "todo_blocked", title: "阻塞事项", status: "blocked" }),
        makeTodo({ id: "todo_done", title: "完成事项", status: "done", closed_at_ms: NOW }),
      ],
    });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      await waitFor(() => expect(screen.getAllByText("3 项未完成").length).toBe(2));
      const rail = screen.getByRole("complementary", { name: "全局导航" });
      expect(rail.querySelector(".rail-badge")?.textContent).toBe("3");
      expect(
        harness.mocks.listTodos.mock.calls.some(
          ([input]) =>
            Array.isArray((input as ListTodosInput).statuses) &&
            (input as ListTodosInput).statuses?.join(",") === "open,doing,waiting,blocked",
        ),
      ).toBe(true);
      expect(screen.queryByText("演示待办")).not.toBeInTheDocument();

      fireEvent.click(screen.getByRole("button", { name: "收起全局导航" }));
      expect(rail.querySelector(".rail-badge")?.textContent).toBe("3");
    } finally {
      restoreMatchMedia();
    }
  });

  it("quick-creates plain titles, clears and keeps focus, and reuses the idempotency key after failure", async () => {
    const harness = createHarness();
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      const input = screen.getByLabelText("快速记录待办") as HTMLInputElement;
      fireEvent.change(input, { target: { value: "Review" } });
      fireEvent.keyDown(input, { key: "Enter" });
      await waitFor(() => expect(harness.mocks.createTodo).toHaveBeenCalledTimes(1));
      expect(harness.mocks.createTodo.mock.calls[0]?.[0]).toMatchObject({
        title: "Review",
      });
      const firstKey = harness.mocks.createTodo.mock.calls[0]?.[1]?.idempotencyKey;
      expect(typeof firstKey).toBe("string");
      await waitFor(() => expect(input.value).toBe(""));
      expect(input).toHaveFocus();
      expect(screen.getByText("已创建「Review」")).toBeInTheDocument();
      await waitFor(() => expect(screen.getByText("Review")).toBeInTheDocument());

      fireEvent.change(input, { target: { value: "Second entry" } });
      fireEvent.keyDown(input, { key: "Enter" });
      await waitFor(() => expect(harness.mocks.createTodo).toHaveBeenCalledTimes(2));
      expect(harness.mocks.createTodo.mock.calls[1]?.[1]?.idempotencyKey).not.toBe(firstKey);
      await waitFor(() => expect(input.value).toBe(""));
      expect(input).toHaveFocus();

      harness.mocks.createTodo.mockRejectedValueOnce(
        new WorkbenchError("bridge_unavailable", "offline", { retryable: true }),
      );
      fireEvent.change(input, { target: { value: "Fragile retry" } });
      fireEvent.keyDown(input, { key: "Enter" });
      await waitFor(() => expect(harness.mocks.createTodo).toHaveBeenCalledTimes(3));
      const failedKey = harness.mocks.createTodo.mock.calls[2]?.[1]?.idempotencyKey;
      await waitFor(() =>
        expect(screen.getAllByText("无法连接本地服务，请稍后重试").length).toBeGreaterThan(0),
      );
      expect(input.value).toBe("Fragile retry");
      expect(input).toHaveFocus();

      fireEvent.keyDown(input, { key: "Enter" });
      await waitFor(() => expect(harness.mocks.createTodo).toHaveBeenCalledTimes(4));
      expect(harness.mocks.createTodo.mock.calls[3]?.[1]?.idempotencyKey).toBe(failedKey);
      await waitFor(() => expect(input.value).toBe(""));
      expect(input).toHaveFocus();
    } finally {
      restoreMatchMedia();
    }
  });

  it("opens ordered tag suggestions from # in quick create and attaches them to the new Todo", async () => {
    const zeta = makeTag({ id: "tag_zeta", name: "Zeta" });
    const alpha = makeTag({ id: "tag_alpha", name: "Alpha" });
    const beta = makeTag({ id: "tag_beta", name: "Beta" });
    const harness = createHarness({ tags: [zeta, alpha, beta] });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      const input = screen.getByLabelText("快速记录待办") as HTMLInputElement;
      input.focus();
      fireEvent.change(input, { target: { value: "#", selectionStart: 1 } });
      const menu = await screen.findByRole("listbox", { name: "快速选择标签" });
      const options = within(menu).getAllByRole("option");
      expect(options.map((option) => option.textContent)).toEqual([
        "Zeta单标签",
        "Alpha单标签",
        "Beta单标签",
      ]);

      fireEvent.keyDown(input, { key: "Enter" });
      await waitFor(() => expect(input.value).toBe(""));
      expect(screen.getByLabelText("移除快速记录标签 Zeta")).toBeInTheDocument();

      fireEvent.change(input, { target: { value: "Task #Be", selectionStart: 8 } });
      await within(input.closest("form") as HTMLElement).findByRole("option", {
        name: /Beta/,
      });
      fireEvent.keyDown(input, { key: "Enter" });
      await waitFor(() => expect(input.value).toBe("Task"));
      fireEvent.keyDown(input, { key: "Enter" });
      await waitFor(() => expect(harness.mocks.createTodo).toHaveBeenCalledTimes(1));
      expect(harness.mocks.createTodo.mock.calls[0]?.[0]).toMatchObject({
        title: "Task",
        tag_names: ["Zeta", "Beta"],
      });
    } finally {
      restoreMatchMedia();
    }
  });

  it("ignores Enter during IME composition and submits after composition ends", async () => {
    const harness = createHarness();
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      const input = screen.getByLabelText("快速记录待办") as HTMLInputElement;
      fireEvent.change(input, { target: { value: "中文待办" } });
      fireEvent.keyDown(input, {
        key: "Enter",
        code: "Enter",
        keyCode: 229,
        isComposing: true,
      });
      await flushAsync();
      expect(harness.mocks.createTodo).not.toHaveBeenCalled();
      expect(input).toHaveValue("中文待办");

      fireEvent.keyDown(input, { key: "Enter", code: "Enter", keyCode: 13 });
      await waitFor(() => expect(harness.mocks.createTodo).toHaveBeenCalledTimes(1));
      expect(harness.mocks.createTodo.mock.calls[0]?.[0]).toMatchObject({
        title: "中文待办",
      });
      await waitFor(() => expect(input).toHaveValue(""));
    } finally {
      restoreMatchMedia();
    }
  });

  it("supports a keyboard-only Todo flow with overlay Escape at 390px", async () => {
    const harness = createHarness();
    const { restoreMatchMedia } = await renderTodoApp(harness, 390);
    try {
      expect(document.querySelector(".workbench")?.classList.contains("is-narrow")).toBe(true);
      const input = screen.getByLabelText("快速记录待办") as HTMLInputElement;
      input.focus();
      fireEvent.change(input, { target: { value: "键盘待办" } });
      fireEvent.keyDown(input, { key: "Enter", code: "Enter", keyCode: 13 });
      await waitFor(() => expect(harness.mocks.createTodo).toHaveBeenCalledTimes(1));

      const opener = await screen.findByRole("button", { name: "打开待办：键盘待办" });
      activateButtonFromKeyboard(opener);
      const inspector = await screen.findByRole("dialog", { name: "待办检查器" });
      const titleInput = within(inspector).getByLabelText("标题") as HTMLInputElement;
      titleInput.focus();
      fireEvent.change(titleInput, { target: { value: "键盘待办已更新" } });
      const save = within(inspector).getByRole("button", { name: "保存" });
      activateButtonFromKeyboard(save);
      await waitFor(() => expect(harness.mocks.updateTodo).toHaveBeenCalledTimes(1));
      await waitFor(() =>
        expect(screen.getByRole("button", { name: "打开待办：键盘待办已更新" })).toBeInTheDocument(),
      );

      fireEvent.keyDown(inspector, { key: "Escape", code: "Escape" });
      await waitFor(() =>
        expect(screen.queryByRole("dialog", { name: "待办检查器" })).not.toBeInTheDocument(),
      );
      expect(screen.getByRole("button", { name: "打开待办：键盘待办已更新" })).toHaveFocus();

      const complete = screen.getByRole("checkbox", { name: "标记完成：键盘待办已更新" });
      activateButtonFromKeyboard(complete);
      await waitFor(() => expect(harness.mocks.completeTodo).toHaveBeenCalledTimes(1));
      const undo = await screen.findByRole("button", { name: "撤销" });
      undo.focus();
      expect(undo).toHaveFocus();
      activateButtonFromKeyboard(undo);
      await waitFor(() => expect(harness.mocks.reopenTodo).toHaveBeenCalledTimes(1));
      await waitFor(() =>
        expect(screen.getByRole("checkbox", { name: "标记完成：键盘待办已更新" })).toBeInTheDocument(),
      );
    } finally {
      restoreMatchMedia();
    }
  });

  it("debounces search, combines all/any/exclude tag filters, and clears every filter", async () => {
    const design = makeTag({ id: "tag_design", name: "设计", normalized_key: "design" });
    const dev = makeTag({ id: "tag_dev", name: "开发", normalized_key: "dev" });
    const harness = createHarness({
      tags: [design, dev],
      todos: [
        makeTodo({ id: "todo_both", title: "Alpha design", tags: [design, dev] }),
        makeTodo({ id: "todo_design", title: "Beta design", tags: [design] }),
      ],
    });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      const baseline = harness.apiRequestsWithoutCount().length;
      vi.useFakeTimers();
      const search = screen.getByLabelText("搜索待办");
      fireEvent.change(search, { target: { value: "alpha" } });
      act(() => {
        vi.advanceTimersByTime(249);
      });
      expect(harness.apiRequestsWithoutCount().length).toBe(baseline);
      act(() => {
        vi.advanceTimersByTime(2);
      });
      await flushAsync();
      expect(harness.apiRequestsWithoutCount().at(-1)).toMatchObject({ q: "alpha", limit: 50 });

      vi.useRealTimers();
      const designButton = screen.getByRole("button", { name: "设计" });
      const devButton = screen.getByRole("button", { name: "开发" });
      fireEvent.click(designButton);
      await flushAsync();
      expect(harness.apiRequestsWithoutCount().at(-1)).toMatchObject({
        q: "alpha",
        tags_all: ["design"],
      });

      fireEvent.click(devButton);
      await flushAsync();
      expect(harness.apiRequestsWithoutCount().at(-1)).toMatchObject({
        tags_all: ["design", "dev"],
      });

      fireEvent.click(screen.getByRole("button", { name: /标签匹配方式：全部标签/ }));
      await flushAsync();
      expect(harness.apiRequestsWithoutCount().at(-1)).toMatchObject({
        tags_any: ["design", "dev"],
      });

      fireEvent.click(designButton, { shiftKey: true });
      await flushAsync();
      expect(harness.apiRequestsWithoutCount().at(-1)).toMatchObject({
        tags_any: ["dev"],
        tags_none: ["design"],
      });

      fireEvent.click(devButton, { shiftKey: true });
      await flushAsync();
      expect(harness.apiRequestsWithoutCount().at(-1)).toMatchObject({
        tags_none: ["design", "dev"],
      });
      expect(harness.apiRequestsWithoutCount().at(-1)).not.toHaveProperty("tags_any");

      fireEvent.click(screen.getAllByRole("button", { name: "清除筛选" })[0] as HTMLElement);
      await flushAsync();
      expect(harness.apiRequestsWithoutCount().at(-1)).toEqual({ limit: 50 });
      expect((search as HTMLInputElement).value).toBe("");
    } finally {
      restoreMatchMedia();
    }
  });

  it("does not let a stale aborted search response overwrite the latest query", async () => {
    const harness = createHarness({ todos: [makeTodo({ id: "todo_a", title: "Current" })] });
    const pendingResolvers: Array<() => void> = [];
    harness.mocks.listTodos.mockImplementation((input = {}) => {
      if (input.q === "old") {
        return new Promise<TodoPage>((resolve) => {
          pendingResolvers.push(() =>
            resolve({
              items: [makeTodo({ id: "todo_old", title: "Stale result" })],
              next_cursor: null,
              has_more: false,
            }),
          );
        });
      }
      if (input.q === "new") {
        return Promise.resolve({
          items: [makeTodo({ id: "todo_new", title: "Latest result" })],
          next_cursor: null,
          has_more: false,
        });
      }
      return harness.defaults.listTodos(input);
    });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      vi.useFakeTimers();
      const search = screen.getByLabelText("搜索待办");
      fireEvent.change(search, { target: { value: "old" } });
      act(() => {
        vi.advanceTimersByTime(251);
      });
      await flushAsync();
      fireEvent.change(search, { target: { value: "new" } });
      act(() => {
        vi.advanceTimersByTime(251);
      });
      await flushAsync();
      expect(screen.getByText("Latest result")).toBeInTheDocument();
      pendingResolvers.forEach((resolve) => resolve());
      await flushAsync();
      expect(screen.queryByText("Stale result")).not.toBeInTheDocument();
      expect(screen.getByText("Latest result")).toBeInTheDocument();
    } finally {
      vi.useRealTimers();
      restoreMatchMedia();
    }
  });

  it("groups Todos by calendar day in the local timezone and collapses completed items", async () => {
    vi.spyOn(Date, "now").mockReturnValue(NOW);
    const today = epochDayFromParts(2026, 12, 22);
    const harness = createHarness({
      todos: [
        makeTodo({ id: "todo_overdue", title: "Overdue item", due_kind: "date", due_day: today - 1 }),
        makeTodo({
          id: "todo_today",
          title: "Today item",
          due_kind: "datetime",
          due_at_ms: Date.UTC(2026, 11, 21, 17, 0, 0),
        }),
        makeTodo({ id: "todo_upcoming", title: "Upcoming item", due_kind: "date", due_day: today + 1 }),
        makeTodo({ id: "todo_waiting", title: "Waiting item", status: "waiting" }),
        makeTodo({ id: "todo_unscheduled", title: "Unscheduled item" }),
        makeTodo({ id: "todo_done", title: "Done item", status: "done", closed_at_ms: NOW }),
        makeTodo({ id: "todo_canceled", title: "Canceled item", status: "canceled", closed_at_ms: NOW }),
      ],
    });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      await waitFor(() => expect(screen.getByText("Overdue item")).toBeInTheDocument());
      expect(screen.getByRole("heading", { name: /已逾期/ })).toBeInTheDocument();
      expect(screen.getByRole("heading", { name: /今天/ })).toBeInTheDocument();
      expect(screen.getByRole("heading", { name: /接下来/ })).toBeInTheDocument();
      expect(screen.getByRole("heading", { name: /等待与阻塞/ })).toBeInTheDocument();
      expect(screen.getByRole("heading", { name: /未排期/ })).toBeInTheDocument();
      expect(screen.queryByText("Done item")).not.toBeInTheDocument();
      expect(screen.queryByText("Canceled item")).not.toBeInTheDocument();

      const completedToggle = screen.getByRole("button", { name: /已完成/ });
      expect(completedToggle).toHaveAttribute("aria-expanded", "false");
      fireEvent.click(completedToggle);
      expect(completedToggle).toHaveAttribute("aria-expanded", "true");
      expect(screen.getByText("Done item")).toBeInTheDocument();
      expect(screen.getByText("Canceled item")).toBeInTheDocument();
      expect(
        screen.getByRole("checkbox", { name: "重新打开待办：Done item" }),
      ).toHaveAttribute("aria-checked", "true");
      expect(
        screen.getByRole("checkbox", { name: "重新打开已取消的待办：Canceled item" }),
      ).toBeInTheDocument();
    } finally {
      restoreMatchMedia();
    }
  });

  it("completes immediately, supports 6s undo with the returned revision, and replaces prior undo", async () => {
    const first = makeTodo({ id: "todo_first", title: "First task", revision: 3 });
    const second = makeTodo({ id: "todo_second", title: "Second task", revision: 1 });
    const harness = createHarness({ todos: [first, second] });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      vi.useFakeTimers();
      fireEvent.click(screen.getByRole("checkbox", { name: "标记完成：First task" }));
      await flushAsync();
      expect(harness.mocks.completeTodo).toHaveBeenCalledWith(
        { todo_id: "todo_first", expected_revision: 3 },
        expect.objectContaining({ idempotencyKey: expect.any(String) }),
      );
      const undoCopy = () =>
        document.querySelector<HTMLElement>(".todo-undo-copy")?.textContent ?? null;
      expect(undoCopy()).toBe("已完成「First task」");
      expect(screen.getByRole("button", { name: "撤销" })).toBeInTheDocument();

      fireEvent.click(screen.getByRole("checkbox", { name: "标记完成：Second task" }));
      await flushAsync();
      expect(undoCopy()).toBe("已完成「Second task」");

      act(() => {
        vi.advanceTimersByTime(5999);
      });
      expect(undoCopy()).toBe("已完成「Second task」");
      act(() => {
        vi.advanceTimersByTime(1);
      });
      expect(undoCopy()).toBeNull();

      fireEvent.click(screen.getByRole("button", { name: /已完成/ }));
      fireEvent.click(screen.getByRole("checkbox", { name: "重新打开待办：First task" }));
      await flushAsync();
      expect(harness.mocks.reopenTodo).toHaveBeenLastCalledWith(
        { todo_id: "todo_first", expected_revision: 4 },
        expect.objectContaining({ idempotencyKey: expect.any(String) }),
      );
      fireEvent.click(screen.getByRole("checkbox", { name: "标记完成：First task" }));
      await flushAsync();
      fireEvent.click(screen.getByRole("button", { name: "撤销" }));
      await flushAsync();
      expect(harness.mocks.reopenTodo).toHaveBeenLastCalledWith(
        { todo_id: "todo_first", expected_revision: 6 },
        expect.objectContaining({ idempotencyKey: expect.any(String) }),
      );
      expect(screen.getByRole("checkbox", { name: "标记完成：First task" })).toBeInTheDocument();
      expect(undoCopy()).toBeNull();
    } finally {
      restoreMatchMedia();
    }
  });

  it("keeps Todo state and retries with the same key when completion fails", async () => {
    const harness = createHarness({ todos: [makeTodo({ id: "todo_retry", title: "Retry task" })] });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      harness.mocks.completeTodo.mockRejectedValueOnce(
        new WorkbenchError("bridge_unavailable", "offline"),
      );
      fireEvent.click(screen.getByRole("checkbox", { name: "标记完成：Retry task" }));
      await flushAsync();
      expect(harness.mocks.completeTodo).toHaveBeenCalledTimes(1);
      const firstKey = harness.mocks.completeTodo.mock.calls[0]?.[1]?.idempotencyKey;
      expect(screen.getByRole("checkbox", { name: "标记完成：Retry task" })).toHaveAttribute(
        "aria-checked",
        "false",
      );
      expect(
        screen.getAllByText("无法连接本地服务，请稍后重试").length,
      ).toBeGreaterThan(0);
      fireEvent.click(screen.getByRole("button", { name: "重试" }));
      await flushAsync();
      expect(harness.mocks.completeTodo).toHaveBeenCalledTimes(2);
      expect(harness.mocks.completeTodo.mock.calls[1]?.[1]?.idempotencyKey).toBe(firstKey);
      expect(screen.getAllByText(/已完成「Retry task」/).length).toBeGreaterThan(0);
      expect(document.querySelector(".todo-undo-copy")?.textContent).toBe(
        "已完成「Retry task」",
      );
    } finally {
      restoreMatchMedia();
    }
  });
  it("edits Todo fields, saves update then tags, shows real links and timeline, and preserves comments on failure", async () => {
    const design = makeTag({ id: "tag_design", name: "设计" });
    const dev = makeTag({ id: "tag_dev", name: "开发" });
    const todo = makeTodo({
      id: "todo_inspect",
      title: "需要检查的待办",
      priority: "P2",
      note: "旧备注",
      tags: [design],
      revision: 1,
    });
    const link: TodoLink = {
      id: "link_1",
      todo_id: todo.id,
      relation: "related",
      target_type: "knowledge_document",
      target_id: "doc_42",
      target_revision: 2,
      label_snapshot: "设计文档",
      created_by_type: "user",
      created_by_id: USER_ID,
      created_at_ms: NOW,
    };
    const harness = createHarness({
      todos: [todo],
      tags: [design, dev],
      links: { [todo.id]: [link] },
      activities: {
        [todo.id]: [
          makeActivity({ id: "act_comment", todo_id: todo.id, kind: "comment", body: "历史评论", created_at_ms: NOW - 1 }),
          makeActivity({ id: "act_reopen", todo_id: todo.id, kind: "reopened", created_at_ms: NOW - 2 }),
          makeActivity({ id: "act_done", todo_id: todo.id, kind: "completed", created_at_ms: NOW - 3 }),
          makeActivity({ id: "act_status", todo_id: todo.id, kind: "status_changed", created_at_ms: NOW - 4 }),
          makeActivity({ id: "act_created", todo_id: todo.id, kind: "created", created_at_ms: NOW - 5 }),
        ],
      },
    });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      const inspector = await openTodoForInspection("需要检查的待办");
      expect(within(inspector).getByText("设计文档 · doc_42")).toBeInTheDocument();
      expect(within(inspector).getAllByText("手动记录").length).toBeGreaterThan(0);
      expect(within(inspector).queryByText(/添加关联/)).not.toBeInTheDocument();
      expect(within(inspector).getByText(/· 创建待办 ·/)).toBeInTheDocument();
      expect(within(inspector).getByText("历史评论")).toBeInTheDocument();

      fireEvent.change(within(inspector).getByLabelText("标题"), {
        target: { value: "更新后的标题" },
      });
      fireEvent.change(within(inspector).getByLabelText("状态"), {
        target: { value: "default:doing" },
      });
      fireEvent.change(within(inspector).getByLabelText("优先级"), {
        target: { value: "P0" },
      });
      fireEvent.change(within(inspector).getByLabelText("到期"), {
        target: { value: "date" },
      });
      fireEvent.change(within(inspector).getByLabelText("到期日期"), {
        target: { value: "2026-12-24" },
      });
      fireEvent.change(within(inspector).getByLabelText("提醒时间"), {
        target: { value: "2026-12-23T09:30" },
      });
      fireEvent.change(within(inspector).getByLabelText("下一步"), {
        target: { value: "联系设计" },
      });
      fireEvent.change(within(inspector).getByLabelText("验收条件"), {
        target: { value: "通过评审" },
      });
      fireEvent.change(within(inspector).getByLabelText("备注"), {
        target: { value: "新备注" },
      });

      const tagInput = within(inspector).getByLabelText("添加标签");
      fireEvent.change(tagInput, { target: { value: "开发" } });
      const suggestion = await within(inspector).findByRole("option", {
        name: /开发/,
      });
      fireEvent.click(suggestion);
      fireEvent.click(within(inspector).getByRole("button", { name: "保存" }));

      await waitFor(() => expect(harness.mocks.updateTodo).toHaveBeenCalledTimes(1));
      await waitFor(() => expect(harness.mocks.replaceTodoTags).toHaveBeenCalledTimes(1));
      expect(harness.mocks.updateTodo.mock.calls[0]?.[0]).toMatchObject({
        todo_id: "todo_inspect",
        expected_revision: 1,
        title: "更新后的标题",
        status: "doing",
        priority: "P0",
        due_kind: "date",
        due_day: epochDayFromParts(2026, 12, 24),
        due_at_ms: null,
        remind_at_ms: Date.UTC(2026, 11, 23, 1, 30),
        next_action: "联系设计",
        acceptance_criteria: "通过评审",
        note: "新备注",
      });
      expect(harness.mocks.replaceTodoTags.mock.calls[0]?.[0]).toEqual({
        todo_id: "todo_inspect",
        expected_revision: 2,
        tag_ids: ["tag_design", "tag_dev"],
      });
      expect(harness.mocks.updateTodo.mock.invocationCallOrder[0]).toBeLessThan(
        harness.mocks.replaceTodoTags.mock.invocationCallOrder[0] ?? 0,
      );

      await waitFor(() => expect(screen.getByText("已保存待办")).toBeInTheDocument());
      const commentBox = within(inspector).getByLabelText("添加评论");
      harness.mocks.addTodoActivity.mockRejectedValueOnce(
        new WorkbenchError("bridge_unavailable", "offline"),
      );
      fireEvent.change(commentBox, { target: { value: "等待设计确认" } });
      fireEvent.click(within(inspector).getByRole("button", { name: "添加评论" }));
      await waitFor(() =>
        expect(within(inspector).getByText("无法连接本地服务，请稍后重试")).toBeInTheDocument(),
      );
      expect(commentBox).toHaveValue("等待设计确认");
      const failedKey = harness.mocks.addTodoActivity.mock.calls[0]?.[1]?.idempotencyKey;

      fireEvent.click(within(inspector).getByRole("button", { name: "添加评论" }));
      await waitFor(() => expect(harness.mocks.addTodoActivity).toHaveBeenCalledTimes(2));
      expect(harness.mocks.addTodoActivity.mock.calls[1]?.[1]?.idempotencyKey).toBe(failedKey);
      expect(harness.mocks.addTodoActivity.mock.calls[1]?.[0]).toMatchObject({
        todo_id: "todo_inspect",
        expected_revision: 3,
        body: "等待设计确认",
      });
      await waitFor(() => expect(commentBox).toHaveValue(""));
      await waitFor(() =>
        expect(within(inspector).getByText("等待设计确认")).toBeInTheDocument(),
      );
    } finally {
      restoreMatchMedia();
    }
  });

  it("opens one link directly from the list and lists only titled links when multiple", async () => {
    const single = makeTodo({ id: "todo_single", title: "单个链接任务" });
    const multiple = makeTodo({ id: "todo_multiple", title: "多个链接任务" });
    const makeLink = (id: string, todoId: string, targetId: string, label: string | null): TodoLink => ({
      id,
      todo_id: todoId,
      relation: "related",
      target_type: "url",
      target_id: targetId,
      target_revision: null,
      label_snapshot: label,
      created_by_type: "user",
      created_by_id: USER_ID,
      created_at_ms: NOW,
    });
    const harness = createHarness({
      todos: [single, multiple],
      links: {
        [single.id]: [makeLink("link_single", single.id, "https://example.com/docs", null)],
        [multiple.id]: [
          makeLink("link_api", multiple.id, "https://api.example.com", "API 文档"),
          makeLink("link_untitled", multiple.id, "https://untitled.example.com", null),
          makeLink("link_design", multiple.id, "https://design.example.com", "设计稿"),
        ],
      },
    });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      await flushAsync();
      const singleRow = screen.getByText("单个链接任务").closest(".todo-row");
      const multipleRow = screen.getByText("多个链接任务").closest(".todo-row");
      expect(singleRow).not.toBeNull();
      expect(multipleRow).not.toBeNull();

      const singleLink = within(singleRow as HTMLElement).getByRole("link", {
        name: "单个链接任务",
      });
      expect(singleLink).toHaveAttribute("href", "https://example.com/docs");
      fireEvent.click(singleLink);
      await waitFor(() =>
        expect(harness.mocks.openExternalURL).toHaveBeenCalledWith("https://example.com/docs"),
      );
      expect(screen.getByRole("heading", { level: 2, name: "未选择待办" })).toBeInTheDocument();
      fireEvent.click(
        within(singleRow as HTMLElement).getByRole("button", { name: "打开待办：单个链接任务" }),
      );
      expect(await screen.findByRole("heading", { level: 2, name: "单个链接任务" })).toBeInTheDocument();

      expect(within(multipleRow as HTMLElement).getByRole("link", { name: "API 文档" })).toBeInTheDocument();
      expect(within(multipleRow as HTMLElement).getByRole("link", { name: "设计稿" })).toBeInTheDocument();
      expect(
        within(multipleRow as HTMLElement).queryByRole("link", { name: "untitled.example.com" }),
      ).not.toBeInTheDocument();
    } finally {
      restoreMatchMedia();
    }
  });

  it("opens, adds, and removes website links through the system browser adapter", async () => {
    const todo = makeTodo({ id: "todo_web", title: "查看设计规范", revision: 1 });
    const existingLink: TodoLink = {
      id: "link_existing",
      todo_id: todo.id,
      relation: "related",
      target_type: "url",
      target_id: "https://example.com/design",
      target_revision: null,
      label_snapshot: "设计规范",
      created_by_type: "user",
      created_by_id: USER_ID,
      created_at_ms: NOW,
    };
    const harness = createHarness({
      todos: [todo],
      links: { [todo.id]: [existingLink] },
    });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      const inspector = await openTodoForInspection("查看设计规范");
      const existing = within(inspector).getByRole("link", { name: "设计规范" });
      expect(existing).toHaveAttribute("href", "https://example.com/design");
      expect(existing).toHaveAttribute("title", "https://example.com/design");
      fireEvent.click(existing);
      await waitFor(() =>
        expect(harness.mocks.openExternalURL).toHaveBeenCalledWith("https://example.com/design"),
      );

      const linkInput = within(inspector).getByLabelText("网站链接地址");
      const linkNameInput = within(inspector).getByLabelText("链接名称（可选）");
      fireEvent.change(linkInput, { target: { value: "javascript:alert(1)" } });
      fireEvent.click(within(inspector).getByRole("button", { name: "添加链接" }));
      expect(await within(inspector).findByText("请输入 http:// 或 https:// 开头的网站链接")).toBeInTheDocument();
      expect(harness.mocks.linkTodo).not.toHaveBeenCalled();

      fireEvent.change(linkInput, { target: { value: "docs.example.com/guide" } });
      fireEvent.change(linkNameInput, { target: { value: "接入说明" } });
      fireEvent.click(within(inspector).getByRole("button", { name: "添加链接" }));
      await waitFor(() =>
        expect(harness.mocks.linkTodo).toHaveBeenCalledWith(
          {
            todo_id: "todo_web",
            expected_revision: 1,
            relation: "related",
            target_type: "url",
            target_id: "https://docs.example.com/guide",
            label_snapshot: "接入说明",
          },
          expect.objectContaining({ idempotencyKey: expect.any(String) }),
        ),
      );
      expect(
        await within(inspector).findByRole("link", { name: "接入说明" }),
      ).toBeInTheDocument();

      fireEvent.click(
        within(inspector).getByRole("button", { name: "移除链接：接入说明" }),
      );
      await waitFor(() =>
        expect(harness.mocks.unlinkTodo).toHaveBeenCalledWith({
          todo_id: "todo_web",
          link_id: "link_1",
          expected_revision: 2,
        }),
      );
      await waitFor(() =>
        expect(
          within(inspector).queryByRole("link", { name: "接入说明" }),
        ).not.toBeInTheDocument(),
      );
      expect(within(inspector).getByRole("link", { name: "设计规范" })).toBeInTheDocument();
    } finally {
      restoreMatchMedia();
    }
  });

  it("keeps the draft on revision conflict, retries latest, and opts out of overwriting dirty server updates", async () => {
    const todo = makeTodo({ id: "todo_conflict", title: "Original", note: "old", revision: 1 });
    const harness = createHarness({ todos: [todo] });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      const inspector = await openTodoForInspection("Original");
      fireEvent.change(within(inspector).getByLabelText("标题"), {
        target: { value: "我的草稿" },
      });
      fireEvent.change(within(inspector).getByLabelText("备注"), {
        target: { value: "草稿备注" },
      });

      harness.state.todos[0] = {
        ...harness.state.todos[0]!,
        revision: 5,
        title: "服务器标题",
        note: "服务器备注",
      };
      harness.mocks.updateTodo.mockRejectedValueOnce(
        new WorkbenchError("revision_conflict", "stale", { currentRevision: 5 }),
      );
      fireEvent.click(within(inspector).getByRole("button", { name: "保存" }));
      await waitFor(() => expect(within(inspector).getByText("版本冲突")).toBeInTheDocument());
      expect(within(inspector).getByText(/最新 revision 5/)).toBeInTheDocument();
      expect(within(inspector).getByText(/服务器标题/)).toBeInTheDocument();
      expect(within(inspector).getByLabelText("标题")).toHaveValue("我的草稿");
      expect(within(inspector).getByLabelText("备注")).toHaveValue("草稿备注");

      fireEvent.click(within(inspector).getByRole("button", { name: "基于最新版本重试" }));
      await waitFor(() => expect(harness.mocks.updateTodo).toHaveBeenCalledTimes(2));
      expect(harness.mocks.updateTodo.mock.calls[1]?.[0]).toMatchObject({
        todo_id: "todo_conflict",
        expected_revision: 5,
        title: "我的草稿",
        note: "草稿备注",
      });
      await waitFor(() => expect(within(inspector).queryByText("版本冲突")).not.toBeInTheDocument());

      fireEvent.change(within(inspector).getByLabelText("标题"), {
        target: { value: "继续编辑" },
      });
      harness.state.todos[0] = {
        ...harness.state.todos[0]!,
        revision: 7,
        title: "后台更新标题",
        note: "后台更新备注",
      };
      harness.emitBatch({
        todo_id: "todo_conflict",
        revision: 7,
        topics: ["todo.updated"],
      });
      await waitFor(() => expect(within(inspector).getByText("服务器上有更新")).toBeInTheDocument());
      expect(within(inspector).getByText(/最新 revision 7/)).toBeInTheDocument();
      expect(within(inspector).getByText(/后台更新标题/)).toBeInTheDocument();
      expect(within(inspector).getByLabelText("标题")).toHaveValue("继续编辑");
      expect(within(inspector).getByRole("button", { name: "查看最新" })).toBeInTheDocument();
      expect(within(inspector).getByRole("button", { name: "重新载入" })).toBeInTheDocument();

      fireEvent.click(within(inspector).getByRole("button", { name: "重新载入" }));
      await waitFor(() =>
        expect(within(inspector).getByLabelText("标题")).toHaveValue("后台更新标题"),
      );
      expect(within(inspector).queryByText("服务器上有更新")).not.toBeInTheDocument();

      harness.state.todos[0] = {
        ...harness.state.todos[0]!,
        revision: 8,
        title: "无草稿刷新",
      };
      harness.emitBatch({
        todo_id: "todo_conflict",
        revision: 8,
        topics: ["todo.updated"],
      });
      await waitFor(() =>
        expect(within(inspector).getByLabelText("标题")).toHaveValue("无草稿刷新"),
      );
      expect(within(inspector).queryByText("服务器上有更新")).not.toBeInTheDocument();
    } finally {
      restoreMatchMedia();
    }
  });

  it("autocompletes tags, creates missing tags, and persists add/remove through replaceTodoTags", async () => {
    const design = makeTag({ id: "tag_design", name: "设计" });
    const dev = makeTag({ id: "tag_dev", name: "开发" });
    const todo = makeTodo({ id: "todo_tags", title: "标签任务", revision: 1 });
    const harness = createHarness({ todos: [todo], tags: [design, dev] });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      const inspector = await openTodoForInspection("标签任务");
      const tagInput = within(inspector).getByLabelText("添加标签");

      fireEvent.change(tagInput, { target: { value: "新标签" } });
      await waitFor(
        () =>
          expect(
            harness.mocks.searchTags.mock.calls.some(
              ([input]) => (input as { q?: string }).q === "新标签",
            ),
          ).toBe(true),
        { timeout: 1000 },
      );
      fireEvent.click(within(inspector).getByRole("button", { name: "创建并添加" }));
      await waitFor(() =>
        expect(harness.mocks.createTag).toHaveBeenCalledWith(
          { name: "新标签" },
          expect.objectContaining({ idempotencyKey: expect.any(String) }),
        ),
      );
      await waitFor(() => expect(harness.mocks.replaceTodoTags).toHaveBeenCalledTimes(1));
      const createdTag = harness.state.tags.find((tag) => tag.name === "新标签");
      expect(createdTag).toBeDefined();
      expect(harness.mocks.replaceTodoTags.mock.calls[0]?.[0]).toMatchObject({
        todo_id: "todo_tags",
        expected_revision: 1,
        tag_ids: [createdTag?.id],
      });

      fireEvent.change(tagInput, { target: { value: "设计" } });
      const designOption = await within(inspector).findByRole("option", {
        name: /设计/,
      });
      fireEvent.click(designOption);
      await waitFor(() => expect(harness.mocks.replaceTodoTags).toHaveBeenCalledTimes(2));
      expect(harness.mocks.replaceTodoTags.mock.calls[1]?.[0]).toMatchObject({
        expected_revision: 2,
        tag_ids: [createdTag?.id, "tag_design"],
      });

      fireEvent.click(within(inspector).getByRole("button", { name: "移除标签 设计" }));
      await waitFor(() => expect(harness.mocks.replaceTodoTags).toHaveBeenCalledTimes(3));
      expect(harness.mocks.replaceTodoTags.mock.calls[2]?.[0]).toMatchObject({
        expected_revision: 3,
        tag_ids: [createdTag?.id],
      });
    } finally {
      restoreMatchMedia();
    }
  });

  it("manages real tag revisions with conflict-safe rename, merge selection, and confirmed deletion", async () => {
    const design = makeTag({ id: "tag_design", name: "设计" });
    const dev = makeTag({ id: "tag_dev", name: "开发" });
    const todo = makeTodo({ id: "todo_tag_manager", title: "标签管理任务", tags: [design] });
    const harness = createHarness({ todos: [todo], tags: [design, dev] });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      fireEvent.click(screen.getByRole("button", { name: "设计" }));
      await flushAsync();
      const manageButton = screen.getByRole("button", { name: "管理标签" });
      fireEvent.click(manageButton);
      const dialog = await screen.findByRole("dialog", { name: "管理标签" });
      expect(within(dialog).getByRole("button", { name: "关闭标签管理" })).toHaveFocus();

      fireEvent.change(within(dialog).getByLabelText("创建标签"), {
        target: { value: "Ops" },
      });
      fireEvent.click(within(dialog).getByRole("button", { name: "创建标签" }));
      await waitFor(() => expect(within(dialog).getByText("Ops")).toBeInTheDocument());

      fireEvent.click(within(dialog).getByRole("button", { name: "重命名 设计" }));
      const renameInput = within(dialog).getByLabelText("重命名 设计");
      fireEvent.change(renameInput, { target: { value: "产品" } });
      harness.mocks.renameTag.mockRejectedValueOnce(
        new WorkbenchError("revision_conflict", "stale", { currentRevision: 2 }),
      );
      fireEvent.click(within(dialog).getByRole("button", { name: "保存" }));
      await waitFor(() =>
        expect(within(dialog).getByText("标签版本冲突")).toBeInTheDocument(),
      );
      expect(renameInput).toHaveValue("产品");
      await waitFor(() =>
        expect(within(dialog).getByText(/设计 revision 1/)).toBeInTheDocument(),
      );
      expect(within(dialog).getByRole("button", { name: "重试上次操作" })).toBeInTheDocument();

      fireEvent.click(within(dialog).getByRole("button", { name: "重试上次操作" }));
      await waitFor(() => expect(harness.mocks.renameTag).toHaveBeenCalledTimes(2));
      expect(harness.mocks.renameTag.mock.calls[1]?.[0]).toMatchObject({
        tag_id: "tag_design",
        expected_revision: 1,
        name: "产品",
      });
      await waitFor(() => expect(within(dialog).getByText("产品")).toBeInTheDocument());

      fireEvent.click(
        within(dialog).getByRole("checkbox", { name: "选择 开发 作为合并源" }),
      );
      fireEvent.click(within(dialog).getByRole("radio", { name: "将 产品 设为合并目标" }));
      harness.mocks.mergeTags.mockRejectedValueOnce(
        new WorkbenchError("revision_conflict", "stale", { currentRevision: 3 }),
      );
      fireEvent.click(within(dialog).getByRole("button", { name: "合并所选标签" }));
      await waitFor(() =>
        expect(within(dialog).getByText("标签版本冲突")).toBeInTheDocument(),
      );
      expect(
        within(dialog).getByRole("checkbox", { name: "选择 开发 作为合并源" }),
      ).toBeChecked();
      expect(
        within(dialog).getByRole("radio", { name: "将 产品 设为合并目标" }),
      ).toBeChecked();
      await waitFor(() =>
        expect(within(dialog).getByText(/产品 revision 2/)).toBeInTheDocument(),
      );
      expect(within(dialog).getByRole("button", { name: "重试上次操作" })).toBeInTheDocument();

      fireEvent.click(within(dialog).getByRole("button", { name: "重试上次操作" }));
      await waitFor(() => expect(harness.mocks.mergeTags).toHaveBeenCalledTimes(2));
      expect(harness.mocks.mergeTags.mock.calls[1]?.[0]).toEqual({
        source_ids: ["tag_dev"],
        source_revisions: { tag_dev: 1 },
        target_id: "tag_design",
        target_revision: 2,
      });
      await waitFor(() =>
        expect(
          within(dialog).queryByRole("checkbox", { name: "选择 开发 作为合并源" }),
        ).not.toBeInTheDocument(),
      );

      fireEvent.click(within(dialog).getByRole("button", { name: "删除 产品" }));
      expect(harness.mocks.deleteTag).not.toHaveBeenCalled();
      expect(within(dialog).getByText(/确认删除「产品」/)).toBeInTheDocument();
      harness.mocks.deleteTag.mockRejectedValueOnce(
        new WorkbenchError("revision_conflict", "stale", { currentRevision: 4 }),
      );
      fireEvent.click(within(dialog).getByRole("button", { name: "确认删除" }));
      await waitFor(() =>
        expect(within(dialog).getByText("标签版本冲突")).toBeInTheDocument(),
      );
      expect(within(dialog).getByRole("button", { name: "确认删除" })).toBeInTheDocument();
      await waitFor(() =>
        expect(within(dialog).getByText(/产品 revision 3/)).toBeInTheDocument(),
      );
      fireEvent.click(within(dialog).getByRole("button", { name: "重试上次操作" }));
      await waitFor(() => expect(harness.mocks.deleteTag).toHaveBeenCalledTimes(2));
      expect(harness.mocks.deleteTag.mock.calls[1]?.[0]).toEqual({
        tag_id: "tag_design",
        expected_revision: 3,
      });
      await waitFor(() => expect(within(dialog).queryByText("产品")).not.toBeInTheDocument());

      fireEvent.click(within(dialog).getByRole("button", { name: "关闭标签管理" }));
      await waitFor(() => expect(manageButton).toHaveFocus());
      expect(screen.queryByRole("button", { name: "产品" })).not.toBeInTheDocument();
    } finally {
      restoreMatchMedia();
    }
  });

  it("limits tag text and persists arrow-button tag ordering", async () => {
    const design = makeTag({ id: "tag_design", name: "设计" });
    const dev = makeTag({ id: "tag_dev", name: "开发" });
    const ops = makeTag({ id: "tag_ops", name: "运维" });
    const harness = createHarness({ tags: [design, dev, ops] });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      fireEvent.click(screen.getByRole("button", { name: "管理标签" }));
      const dialog = await screen.findByRole("dialog", { name: "管理标签" });
      const createInput = within(dialog).getByLabelText("创建标签") as HTMLInputElement;
      fireEvent.change(createInput, { target: { value: "x".repeat(25) } });
      expect(
        within(dialog).getByText("标签名称最多 24 个字符"),
      ).toBeInTheDocument();
      expect(within(dialog).getByRole("button", { name: "创建标签" })).toBeDisabled();
      fireEvent.change(createInput, { target: { value: "" } });

      expect(
        within(dialog)
          .getAllByRole("button", { name: /^上移 / })
          .map((button) => button.getAttribute("aria-label")),
      ).toEqual(["上移 设计", "上移 开发", "上移 运维"]);

      fireEvent.click(within(dialog).getByRole("button", { name: "下移 设计" }));
      await waitFor(() =>
        expect(harness.mocks.reorderTags).toHaveBeenCalledWith(
          {
            tag_ids: ["tag_dev", "tag_design", "tag_ops"],
            expected_revision: 1,
          },
          expect.objectContaining({ idempotencyKey: expect.any(String) }),
        ),
      );
      await waitFor(() =>
        expect(
          within(dialog)
            .getAllByRole("button", { name: /^上移 / })
            .map((button) => button.getAttribute("aria-label")),
        ).toEqual(["上移 开发", "上移 设计", "上移 运维"]),
      );
    } finally {
      restoreMatchMedia();
    }
  });

  it("renders cached Todos immediately, marks stale data on failure, and retries without trusting cache writes", async () => {
    const cachedTag = makeTag({ id: "tag_cache", name: "缓存标签" });
    const cachedTodo = makeTodo({
      id: "todo_cached",
      title: "Cached todo",
      tags: [cachedTag],
    });
    writeTodoCache(
      {
        saved_at_ms: Date.parse("2026-12-21T10:00:00.000Z"),
        incomplete_count: 1,
        todos: [cachedTodo],
        tags: [cachedTag],
      },
      USER_ID,
    );
    expect(window.localStorage.getItem(todoCacheKey(USER_ID))).not.toBeNull();
    const error = new WorkbenchError("bridge_unavailable", "offline", { retryable: true });
    const harness = createHarness({
      todos: [makeTodo({ id: "todo_fresh", title: "Fresh server todo" })],
      listError: error,
    });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      expect(screen.getByText("Cached todo")).toBeInTheDocument();
      await waitFor(() =>
        expect(screen.getByText("当前显示本地缓存，可能不是最新状态")).toBeInTheDocument(),
      );
      expect(screen.getByText(/上次同步：2026 年 12 月 21 日/)).toBeInTheDocument();
      expect(screen.getByRole("button", { name: "重试" })).toBeInTheDocument();
      for (const mutation of [
        harness.mocks.createTodo,
        harness.mocks.updateTodo,
        harness.mocks.completeTodo,
        harness.mocks.reopenTodo,
        harness.mocks.replaceTodoTags,
        harness.mocks.addTodoActivity,
        harness.mocks.createTag,
        harness.mocks.renameTag,
        harness.mocks.mergeTags,
        harness.mocks.deleteTag,
      ]) {
        expect(mutation).not.toHaveBeenCalled();
      }

      harness.state.listError = null;
      fireEvent.click(screen.getByRole("button", { name: "重试" }));
      await waitFor(() => expect(screen.getByText("Fresh server todo")).toBeInTheDocument());
      await waitFor(() =>
        expect(screen.queryByText("当前显示本地缓存，可能不是最新状态")).not.toBeInTheDocument(),
      );
    } finally {
      restoreMatchMedia();
    }
  });

  it("shows an honest error when there is no cache or backend data", async () => {
    const harness = createHarness({
      listError: new WorkbenchError("bridge_unavailable", "offline"),
    });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      await waitFor(() => expect(screen.getByText("待办加载失败")).toBeInTheDocument());
      expect(screen.queryByText("Cached todo")).not.toBeInTheDocument();
      expect(screen.getByRole("button", { name: "重试" })).toBeInTheDocument();
    } finally {
      restoreMatchMedia();
    }
  });

  it("opens a focus-managed inspector overlay on narrow screens and returns focus on Escape or scrim", async () => {
    const todo = makeTodo({ id: "todo_overlay", title: "Overlay task" });
    const harness = createHarness({ todos: [todo] });
    const { restoreMatchMedia } = await renderTodoApp(harness, 390);
    try {
      const row = screen.getByRole("button", { name: "打开待办：Overlay task" });
      fireEvent.click(row);
      const dialog = await screen.findByRole("dialog", { name: "待办检查器" });
      const close = within(dialog).getByRole("button", { name: "关闭待办检查器" });
      expect(close).toHaveFocus();
      expect(screen.getByTestId("todo-inspector-scrim")).toBeInTheDocument();

      const focusable = Array.from(
        dialog.querySelectorAll<HTMLElement>(
          "button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex='-1'])",
        ),
      );
      const last = focusable[focusable.length - 1];
      expect(last).toBeDefined();
      last?.focus();
      fireEvent.keyDown(last as HTMLElement, { key: "Tab" });
      expect(close).toHaveFocus();

      fireEvent.keyDown(close, { key: "Escape" });
      await waitFor(() =>
        expect(screen.queryByRole("dialog", { name: "待办检查器" })).not.toBeInTheDocument(),
      );
      expect(row).toHaveFocus();

      fireEvent.click(row);
      await screen.findByRole("dialog", { name: "待办检查器" });
      fireEvent.click(screen.getByTestId("todo-inspector-scrim"));
      await waitFor(() =>
        expect(screen.queryByRole("dialog", { name: "待办检查器" })).not.toBeInTheDocument(),
      );
      expect(row).toHaveFocus();

      const manageTags = screen.getByRole("button", { name: "管理标签" });
      fireEvent.click(manageTags);
      const tagDialog = await screen.findByRole("dialog", { name: "管理标签" });
      const tagClose = within(tagDialog).getByRole("button", { name: "关闭标签管理" });
      expect(tagClose).toHaveFocus();
      const tagFocusable = Array.from(
        tagDialog.querySelectorAll<HTMLElement>(
          "button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex='-1'])",
        ),
      );
      tagFocusable[tagFocusable.length - 1]?.focus();
      fireEvent.keyDown(tagFocusable[tagFocusable.length - 1] as HTMLElement, { key: "Tab" });
      expect(tagClose).toHaveFocus();
      fireEvent.keyDown(tagDialog, { key: "Escape" });
      await waitFor(() =>
        expect(screen.queryByRole("dialog", { name: "管理标签" })).not.toBeInTheDocument(),
      );
      expect(manageTags).toHaveFocus();
    } finally {
      restoreMatchMedia();
    }
  });

  it("renders the Todo inspector as a complementary wide column rather than an overlay", async () => {
    const harness = createHarness({ todos: [makeTodo({ id: "todo_wide", title: "Wide task" })] });
    const { restoreMatchMedia } = await renderTodoApp(harness, 1440);
    try {
      const inspector = screen.getByRole("complementary", { name: "待办检查器" });
      expect(within(inspector).getByText("选择一条待办")).toBeInTheDocument();
      fireEvent.click(screen.getByRole("button", { name: "打开待办：Wide task" }));
      await flushAsync();
      expect(screen.getByRole("complementary", { name: "待办检查器" })).toBeInTheDocument();
      expect(screen.queryByRole("dialog", { name: "待办检查器" })).not.toBeInTheDocument();
      expect(screen.queryByTestId("todo-inspector-scrim")).not.toBeInTheDocument();
    } finally {
      restoreMatchMedia();
    }
  });

  it("loads additional pages, dedupes by id, and keeps the final page stable", async () => {
    const todos = Array.from({ length: 51 }, (_, index) =>
      makeTodo({ id: `todo_page_${index}`, title: `Paged ${index}` }),
    );
    const harness = createHarness({ todos });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      const loadMoreButton = screen.getByRole("button", { name: "加载更多" });
      fireEvent.click(loadMoreButton);
      await waitFor(() => expect(screen.getByText("Paged 50")).toBeInTheDocument());
      expect(screen.queryByRole("button", { name: "加载更多" })).not.toBeInTheDocument();
      expect(
        harness.apiRequestsWithoutCount().some(
          (input) => (input as { cursor?: string }).cursor === "50",
        ),
      ).toBe(true);

      fireEvent.change(screen.getByLabelText("搜索待办"), {
        target: { value: "Paged" },
      });
      await waitFor(
        () =>
          expect(
            harness.apiRequestsWithoutCount().some(
              (input) => (input as { q?: string }).q === "Paged",
            ),
          ).toBe(true),
        { timeout: 1000 },
      );
      const resetRequest = harness
        .apiRequestsWithoutCount()
        .filter((input) => (input as { q?: string }).q === "Paged")
        .at(-1) as { cursor?: string; limit?: number } | undefined;
      expect(resetRequest?.cursor).toBeUndefined();
      expect(resetRequest?.limit).toBe(50);
      expect(screen.getByRole("button", { name: "加载更多" })).toBeInTheDocument();
    } finally {
      restoreMatchMedia();
    }
  });

  it("subscribes to domain events, refreshes affected data, surfaces reminders, and refetches after reconnect", async () => {
    const design = makeTag({ id: "tag_design", name: "设计" });
    const todoA = makeTodo({ id: "todo_event_a", title: "Task A", tags: [design] });
    const todoB = makeTodo({ id: "todo_event_b", title: "Task B" });
    const harness = createHarness({ todos: [todoA, todoB], tags: [design] });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      const inspector = await openTodoForInspection("Task A");
      expect(harness.mocks.getTodo).toHaveBeenCalledTimes(1);
      const initialDetailCalls = harness.mocks.getTodo.mock.calls.length;
      const initialTagLoads = harness.mocks.listTags.mock.calls.filter(
        ([input]) => (input as { limit?: number }).limit === 200,
      ).length;
      const initialListCalls = harness.apiRequestsWithoutCount().length;

      harness.state.todos[1] = {
        ...harness.state.todos[1]!,
        revision: 2,
        title: "Task B server edit",
      };
      harness.emitBatch({
        todo_id: "todo_event_b",
        aggregate_id: "todo_event_b",
        revision: 2,
        topics: ["todo.updated"],
      });
      await waitFor(() =>
        expect(harness.apiRequestsWithoutCount().length).toBeGreaterThan(initialListCalls),
      );
      expect(screen.getByText("Task B server edit")).toBeInTheDocument();
      expect(harness.mocks.getTodo.mock.calls.length).toBe(initialDetailCalls);

      harness.state.todos[0] = {
        ...harness.state.todos[0]!,
        revision: 3,
        title: "Task A server edit",
      };
      harness.emitBatch({
        aggregate_type: "tag",
        aggregate_id: "tag_design",
        topics: ["tag.renamed"],
        affected_todo_ids: ["todo_event_a"],
      });
      await waitFor(() => expect(harness.mocks.getTodo.mock.calls.length).toBe(initialDetailCalls + 1));
      await waitFor(() =>
        expect(within(inspector).getByLabelText("标题")).toHaveValue("Task A server edit"),
      );
      const refreshedTagLoads = harness.mocks.listTags.mock.calls.filter(
        ([input]) => (input as { limit?: number }).limit === 200,
      ).length;
      expect(refreshedTagLoads).toBeGreaterThan(initialTagLoads);

      harness.emitBatch({
        aggregate_type: "todo_reminder",
        aggregate_id: "reminder_1",
        todo_id: "todo_event_a",
        topics: ["reminder-due"],
        reminder_due: [
          {
            reminder_id: "reminder_1",
            todo_id: "todo_event_a",
            remind_at_ms: NOW,
            fired_at_ms: NOW,
            todo_revision: 3,
          },
        ],
      });
      await waitFor(() => expect(screen.getByText("提醒：Task A server edit")).toBeInTheDocument());

      const beforeReconnectList = harness.apiRequestsWithoutCount().length;
      const beforeReconnectDetail = harness.mocks.getTodo.mock.calls.length;
      harness.emitConnection({
        status: "offline",
        error: new WorkbenchError("bridge_unavailable", "offline"),
      });
      await waitFor(() => expect(screen.getByText(/当前显示本地缓存/)).toBeInTheDocument());
      harness.emitConnection({ status: "ready", session });
      await waitFor(() =>
        expect(harness.apiRequestsWithoutCount().length).toBeGreaterThan(beforeReconnectList),
      );
      await waitFor(() =>
        expect(harness.mocks.getTodo.mock.calls.length).toBeGreaterThan(beforeReconnectDetail),
      );
    } finally {
      restoreMatchMedia();
    }
  });

  it("drops out-of-order and regressed detail reads without overwriting the newest revision or dirty draft", async () => {
    const todo = makeTodo({ id: "todo_detail_race", title: "Race baseline", revision: 1 });
    const harness = createHarness({ todos: [todo] });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      const inspector = await openTodoForInspection("Race baseline");
      const titleInput = within(inspector).getByLabelText("标题");
      fireEvent.change(titleInput, { target: { value: "本地脏草稿" } });

      const pending: Array<ReturnType<typeof deferred<TodoDetail>>> = [];
      harness.mocks.getTodo.mockImplementation(() => {
        const request = deferred<TodoDetail>();
        pending.push(request);
        return request.promise;
      });

      harness.emitBatch({ todo_id: "todo_detail_race", revision: 2, topics: ["todo.updated"] });
      await waitFor(() => expect(pending).toHaveLength(1));
      harness.emitBatch({ todo_id: "todo_detail_race", revision: 3, topics: ["todo.updated"] });
      await waitFor(() => expect(pending).toHaveLength(2));

      const rev3Detail: TodoDetail = {
        ...cloneTodo(todo),
        revision: 3,
        updated_at_ms: NOW + 3000,
        title: "Revision 3 server",
        links: [],
      };
      await act(async () => {
        pending[1]?.resolve(rev3Detail);
        await Promise.resolve();
      });
      await flushAsync();
      await waitFor(() =>
        expect(within(inspector).getByText(/最新 revision 3/)).toBeInTheDocument(),
      );
      expect(within(inspector).getByText(/Revision 3 server/)).toBeInTheDocument();
      expect(titleInput).toHaveValue("本地脏草稿");

      await act(async () => {
        pending[0]?.resolve({
          ...rev3Detail,
          title: "Stale same revision",
        });
        await Promise.resolve();
      });
      await flushAsync();
      expect(within(inspector).getByText(/Revision 3 server/)).toBeInTheDocument();
      expect(within(inspector).queryByText(/Stale same revision/)).not.toBeInTheDocument();
      expect(titleInput).toHaveValue("本地脏草稿");

      harness.emitBatch({ todo_id: "todo_detail_race", revision: 4, topics: ["todo.updated"] });
      await waitFor(() => expect(pending).toHaveLength(3));
      await act(async () => {
        pending[2]?.resolve({
          ...cloneTodo(todo),
          revision: 2,
          title: "Regressed revision 2",
          links: [],
        });
        await Promise.resolve();
      });
      await flushAsync();
      expect(within(inspector).getByText(/最新 revision 3/)).toBeInTheDocument();
      expect(within(inspector).queryByText(/Regressed revision 2/)).not.toBeInTheDocument();
      expect(titleInput).toHaveValue("本地脏草稿");

      harness.emitBatch({ todo_id: "todo_detail_race", revision: 4, topics: ["todo.updated"] });
      await waitFor(() => expect(pending).toHaveLength(4));
      await act(async () => {
        pending[3]?.resolve({
          ...rev3Detail,
          title: "Unexpected same revision 3",
        });
        await Promise.resolve();
      });
      await flushAsync();
      expect(within(inspector).getByText(/最新 revision 3/)).toBeInTheDocument();
      expect(within(inspector).getByText(/Revision 3 server/)).toBeInTheDocument();
      expect(
        within(inspector).queryByText(/Unexpected same revision 3/),
      ).not.toBeInTheDocument();
      expect(titleInput).toHaveValue("本地脏草稿");
    } finally {
      restoreMatchMedia();
    }
  });

  it("binds comment keys to revision and body, rotating after a lost response and an idempotency conflict", async () => {
    const todo = makeTodo({ id: "todo_comment_keys", title: "Comment key task", revision: 1 });
    const harness = createHarness({ todos: [todo] });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      const inspector = await openTodoForInspection("Comment key task");
      const commentInput = within(inspector).getByLabelText("添加评论");
      const submitButton = within(inspector).getByRole("button", { name: "添加评论" });
      const originalAddActivity = harness.defaults.addTodoActivity;
      harness.mocks.addTodoActivity.mockImplementationOnce(async (input, options) => {
        await originalAddActivity(input!, options);
        throw new WorkbenchError("bridge_unavailable", "response lost", { retryable: true });
      });

      fireEvent.change(commentInput, { target: { value: "同步评论" } });
      fireEvent.click(submitButton);
      await waitFor(() => expect(harness.mocks.addTodoActivity).toHaveBeenCalledTimes(1));
      const firstKey = harness.mocks.addTodoActivity.mock.calls[0]?.[1]?.idempotencyKey;
      expect(typeof firstKey).toBe("string");
      await waitFor(() =>
        expect(
          within(inspector).getAllByText("无法连接本地服务，请稍后重试").length,
        ).toBeGreaterThan(0),
      );
      expect(commentInput).toHaveValue("同步评论");

      const getTodoBeforeRefresh = harness.mocks.getTodo.mock.calls.length;
      harness.emitBatch({ todo_id: "todo_comment_keys", revision: 2, topics: ["todo.updated"] });
      await waitFor(() =>
        expect(harness.mocks.getTodo.mock.calls.length).toBeGreaterThan(getTodoBeforeRefresh),
      );
      await flushAsync();
      expect(commentInput).toHaveValue("同步评论");

      fireEvent.click(submitButton);
      await waitFor(() => expect(harness.mocks.addTodoActivity).toHaveBeenCalledTimes(2));
      const secondKey = harness.mocks.addTodoActivity.mock.calls[1]?.[1]?.idempotencyKey;
      expect(harness.mocks.addTodoActivity.mock.calls[1]?.[0]).toMatchObject({
        todo_id: "todo_comment_keys",
        expected_revision: 2,
        body: "同步评论",
      });
      expect(secondKey).not.toBe(firstKey);
      await waitFor(() => expect(commentInput).toHaveValue(""));

      harness.mocks.addTodoActivity.mockRejectedValueOnce(
        new WorkbenchError("idempotency_conflict", "key was already used"),
      );
      fireEvent.change(commentInput, { target: { value: "冲突后重试" } });
      fireEvent.click(submitButton);
      await waitFor(() => expect(harness.mocks.addTodoActivity).toHaveBeenCalledTimes(3));
      const conflictedKey = harness.mocks.addTodoActivity.mock.calls[2]?.[1]?.idempotencyKey;
      expect(commentInput).toHaveValue("冲突后重试");

      fireEvent.click(submitButton);
      await waitFor(() => expect(harness.mocks.addTodoActivity).toHaveBeenCalledTimes(4));
      const rotatedKey = harness.mocks.addTodoActivity.mock.calls[3]?.[1]?.idempotencyKey;
      expect(rotatedKey).not.toBe(conflictedKey);
      await waitFor(() => expect(commentInput).toHaveValue(""));

      harness.mocks.addTodoActivity.mockRejectedValueOnce(
        new WorkbenchError("bridge_unavailable", "offline"),
      );
      fireEvent.change(commentInput, { target: { value: "载荷 A" } });
      fireEvent.click(submitButton);
      await waitFor(() => expect(harness.mocks.addTodoActivity).toHaveBeenCalledTimes(5));
      const payloadKeyA = harness.mocks.addTodoActivity.mock.calls[4]?.[1]?.idempotencyKey;
      fireEvent.change(commentInput, { target: { value: "载荷 B" } });
      fireEvent.click(submitButton);
      await waitFor(() => expect(harness.mocks.addTodoActivity).toHaveBeenCalledTimes(6));
      const payloadKeyB = harness.mocks.addTodoActivity.mock.calls[5]?.[1]?.idempotencyKey;
      expect(payloadKeyB).not.toBe(payloadKeyA);
      expect(harness.mocks.addTodoActivity.mock.calls[5]?.[0]).toMatchObject({
        body: "载荷 B",
      });
    } finally {
      restoreMatchMedia();
    }
  });

  it("binds completion and reopen keys to revisions and rotates each action after idempotency conflict", async () => {
    const todoA = makeTodo({ id: "todo_key_a", title: "Key completion A", revision: 1 });
    const todoB = makeTodo({ id: "todo_key_b", title: "Key completion B", revision: 1 });
    const todoC = makeTodo({
      id: "todo_key_c",
      title: "Key reopen C",
      status: "done",
      closed_at_ms: NOW,
      revision: 2,
    });
    const harness = createHarness({ todos: [todoA, todoB, todoC] });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      harness.mocks.completeTodo.mockRejectedValueOnce(
        new WorkbenchError("bridge_unavailable", "offline"),
      );
      fireEvent.click(screen.getByRole("checkbox", { name: "标记完成：Key completion A" }));
      await waitFor(() => expect(harness.mocks.completeTodo).toHaveBeenCalledTimes(1));
      const firstAKey = harness.mocks.completeTodo.mock.calls[0]?.[1]?.idempotencyKey;
      expect(screen.getByRole("button", { name: "重试" })).toBeInTheDocument();

      harness.state.todos[0] = {
        ...harness.state.todos[0]!,
        revision: 2,
        title: "Key completion A revised",
      };
      harness.emitBatch({ todo_id: "todo_key_a", revision: 2, topics: ["todo.updated"] });
      await waitFor(() =>
        expect(
          screen.getByRole("button", { name: "打开待办：Key completion A revised" }),
        ).toBeInTheDocument(),
      );
      fireEvent.click(screen.getByRole("button", { name: "重试" }));
      await waitFor(() => expect(harness.mocks.completeTodo).toHaveBeenCalledTimes(2));
      expect(harness.mocks.completeTodo.mock.calls[1]?.[0]).toMatchObject({
        todo_id: "todo_key_a",
        expected_revision: 2,
      });
      expect(harness.mocks.completeTodo.mock.calls[1]?.[1]?.idempotencyKey).not.toBe(firstAKey);

      harness.mocks.completeTodo.mockRejectedValueOnce(
        new WorkbenchError("idempotency_conflict", "duplicate key with different input"),
      );
      fireEvent.click(screen.getByRole("checkbox", { name: "标记完成：Key completion B" }));
      await waitFor(() => expect(harness.mocks.completeTodo).toHaveBeenCalledTimes(3));
      const conflictedBKey = harness.mocks.completeTodo.mock.calls[2]?.[1]?.idempotencyKey;
      fireEvent.click(screen.getByRole("button", { name: "重试" }));
      await waitFor(() => expect(harness.mocks.completeTodo).toHaveBeenCalledTimes(4));
      expect(harness.mocks.completeTodo.mock.calls[3]?.[1]?.idempotencyKey).not.toBe(
        conflictedBKey,
      );

      fireEvent.click(screen.getByRole("button", { name: /已完成/ }));
      harness.mocks.reopenTodo.mockRejectedValueOnce(
        new WorkbenchError("idempotency_conflict", "duplicate key with different input"),
      );
      fireEvent.click(screen.getByRole("checkbox", { name: "重新打开待办：Key reopen C" }));
      await waitFor(() => expect(harness.mocks.reopenTodo).toHaveBeenCalledTimes(1));
      const conflictedReopenKey = harness.mocks.reopenTodo.mock.calls[0]?.[1]?.idempotencyKey;
      expect(screen.getByRole("button", { name: "重试" })).toBeInTheDocument();
      fireEvent.click(screen.getByRole("button", { name: "重试" }));
      await waitFor(() => expect(harness.mocks.reopenTodo).toHaveBeenCalledTimes(2));
      expect(harness.mocks.reopenTodo.mock.calls[1]?.[0]).toMatchObject({
        todo_id: "todo_key_c",
        expected_revision: 2,
      });
      expect(harness.mocks.reopenTodo.mock.calls[1]?.[1]?.idempotencyKey).not.toBe(
        conflictedReopenKey,
      );
    } finally {
      restoreMatchMedia();
    }
  });

  it("does not show a server-update banner when reconnect refreshes an unchanged baseline", async () => {
    const todo = makeTodo({ id: "todo_reconnect_same", title: "Reconnect stable", revision: 2 });
    const harness = createHarness({ todos: [todo] });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      const inspector = await openTodoForInspection("Reconnect stable");
      const titleInput = within(inspector).getByLabelText("标题");
      fireEvent.change(titleInput, { target: { value: "未保存草稿" } });
      const before = harness.mocks.getTodo.mock.calls.length;

      harness.emitConnection({
        status: "offline",
        error: new WorkbenchError("bridge_unavailable", "offline"),
      });
      harness.emitConnection({ status: "ready", session });
      await waitFor(() => expect(harness.mocks.getTodo.mock.calls.length).toBeGreaterThan(before));
      await flushAsync();

      expect(titleInput).toHaveValue("未保存草稿");
      expect(within(inspector).queryByText("服务器上有更新")).not.toBeInTheDocument();
      expect(within(inspector).queryByText("无法刷新最新版本")).not.toBeInTheDocument();
    } finally {
      restoreMatchMedia();
    }
  });

  it("updates merged tag baselines locally and preserves other dirty fields without a false update banner", async () => {
    const design = makeTag({ id: "tag_design", name: "设计" });
    const dev = makeTag({ id: "tag_dev", name: "开发" });
    const ops = makeTag({ id: "tag_ops", name: "运维" });
    const todo = makeTodo({
      id: "todo_merge_dirty",
      title: "Merge draft",
      tags: [design, dev, ops],
      revision: 1,
    });
    const harness = createHarness({ todos: [todo], tags: [design, dev, ops] });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      const inspector = await openTodoForInspection("Merge draft");
      const titleInput = within(inspector).getByLabelText("标题");
      fireEvent.change(titleInput, { target: { value: "Merge draft edited" } });
      const getTodoBeforeMerge = harness.mocks.getTodo.mock.calls.length;

      fireEvent.click(screen.getByRole("button", { name: "管理标签" }));
      const dialog = await screen.findByRole("dialog", { name: "管理标签" });
      fireEvent.click(
        within(dialog).getByRole("checkbox", { name: "选择 开发 作为合并源" }),
      );
      fireEvent.click(within(dialog).getByRole("radio", { name: "将 设计 设为合并目标" }));
      fireEvent.click(within(dialog).getByRole("button", { name: "合并所选标签" }));
      await waitFor(() => expect(harness.mocks.mergeTags).toHaveBeenCalledTimes(1));
      await waitFor(() =>
        expect(within(dialog).queryByRole("checkbox", { name: "选择 开发 作为合并源" })).not.toBeInTheDocument(),
      );
      fireEvent.click(within(dialog).getByRole("button", { name: "删除 运维" }));
      fireEvent.click(within(dialog).getByRole("button", { name: "确认删除" }));
      await waitFor(() => expect(harness.mocks.deleteTag).toHaveBeenCalledTimes(1));
      await waitFor(() => expect(within(dialog).queryByText("运维")).not.toBeInTheDocument());
      fireEvent.click(within(dialog).getByRole("button", { name: "关闭标签管理" }));
      await waitFor(() =>
        expect(harness.mocks.getTodo.mock.calls.length).toBeGreaterThan(getTodoBeforeMerge),
      );
      await flushAsync();

      expect(titleInput).toHaveValue("Merge draft edited");
      expect(screen.queryByText("服务器上有更新")).not.toBeInTheDocument();
      expect(screen.getByText("草稿已修改，保存后写入本地核心。")).toBeInTheDocument();

      fireEvent.click(within(inspector).getByRole("button", { name: "保存" }));
      await waitFor(() => expect(harness.mocks.updateTodo).toHaveBeenCalledTimes(1));
      expect(harness.mocks.updateTodo.mock.calls[0]?.[0]).toMatchObject({
        todo_id: "todo_merge_dirty",
        expected_revision: 1,
        title: "Merge draft edited",
      });
      expect(harness.mocks.replaceTodoTags).not.toHaveBeenCalled();
    } finally {
      restoreMatchMedia();
    }
  });

  it("clears the inspector when a background refresh reports not_found and refreshes list and counts", async () => {
    const todo = makeTodo({ id: "todo_deleted_bg", title: "Queued for deletion" });
    const harness = createHarness({ todos: [todo] });
    const { restoreMatchMedia } = await renderTodoApp(harness, 390);
    try {
      const dialog = await openTodoForInspection("Queued for deletion", "dialog");
      expect(within(dialog).getByLabelText("标题")).toHaveValue("Queued for deletion");
      const countBefore = harness.mocks.listTodos.mock.calls.length;

      harness.state.todos = [];
      harness.emitBatch({ todo_id: "todo_deleted_bg", revision: 2, topics: ["todo.deleted"] });
      await waitFor(() =>
        expect(screen.queryByRole("dialog", { name: "待办检查器" })).not.toBeInTheDocument(),
      );
      expect(screen.queryByLabelText("标题")).not.toBeInTheDocument();
      expect(screen.queryByText("动态时间线")).not.toBeInTheDocument();
      await waitFor(() => expect(screen.getByText("还没有待办")).toBeInTheDocument());
      expect(harness.mocks.listTodos.mock.calls.length).toBeGreaterThan(countBefore);
    } finally {
      restoreMatchMedia();
    }
  });

  it("shows non-not_found background refresh errors above an editable detail and clears them on success", async () => {
    const todo = makeTodo({ id: "todo_refresh_error", title: "Refresh error task", revision: 1 });
    const harness = createHarness({ todos: [todo] });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      const inspector = await openTodoForInspection("Refresh error task");
      const noteInput = within(inspector).getByLabelText("备注");
      harness.mocks.getTodo.mockRejectedValueOnce(
        new WorkbenchError("bridge_unavailable", "offline"),
      );
      harness.emitBatch({ todo_id: "todo_refresh_error", revision: 2, topics: ["todo.updated"] });
      await waitFor(() =>
        expect(within(inspector).getByText("无法刷新最新版本")).toBeInTheDocument(),
      );
      expect(within(inspector).getByText("无法连接本地服务，请稍后重试")).toBeInTheDocument();
      expect(within(inspector).getByLabelText("标题")).toBeEnabled();
      fireEvent.change(noteInput, { target: { value: "仍可继续编辑" } });
      expect(noteInput).toHaveValue("仍可继续编辑");

      harness.emitBatch({ todo_id: "todo_refresh_error", revision: 2, topics: ["todo.updated"] });
      await waitFor(() =>
        expect(within(inspector).queryByText("无法刷新最新版本")).not.toBeInTheDocument(),
      );
      expect(noteInput).toHaveValue("仍可继续编辑");
    } finally {
      restoreMatchMedia();
    }
  });

  it("prevents duplicate undo attempts, disables the completed row, and keeps the remaining 6s window for retry", async () => {
    const todo = makeTodo({ id: "todo_undo_retry", title: "Undo retry task", revision: 1 });
    const harness = createHarness({ todos: [todo] });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      vi.useFakeTimers();
      fireEvent.click(screen.getByRole("checkbox", { name: "标记完成：Undo retry task" }));
      await flushAsync();
      const pending = deferred<Todo>();
      harness.mocks.reopenTodo.mockImplementationOnce(() => pending.promise);
      fireEvent.click(screen.getByRole("button", { name: "撤销" }));
      await flushAsync();
      expect(harness.mocks.reopenTodo).toHaveBeenCalledTimes(1);
      const firstKey = harness.mocks.reopenTodo.mock.calls[0]?.[1]?.idempotencyKey;
      const busyUndoButton = screen.getByRole("button", { name: "撤销中…" });
      expect(busyUndoButton).toBeDisabled();
      fireEvent.click(busyUndoButton);
      await flushAsync();
      expect(harness.mocks.reopenTodo).toHaveBeenCalledTimes(1);

      fireEvent.click(screen.getByRole("button", { name: /已完成/ }));
      const completedCheckbox = screen.getByRole("checkbox", {
        name: "重新打开待办：Undo retry task",
      });
      expect(completedCheckbox).toBeDisabled();
      expect(screen.getByText("正在重新打开…")).toBeInTheDocument();

      act(() => {
        vi.advanceTimersByTime(2000);
      });
      await act(async () => {
        pending.reject(new WorkbenchError("bridge_unavailable", "offline"));
        await Promise.resolve();
      });
      await flushAsync();
      expect(document.querySelector(".todo-undo-copy")?.textContent).toBe(
        "已完成「Undo retry task」",
      );
      expect(
        screen.getAllByText("无法连接本地服务，请稍后重试").length,
      ).toBeGreaterThan(0);
      expect(completedCheckbox).not.toBeDisabled();

      act(() => {
        vi.advanceTimersByTime(3999);
      });
      expect(document.querySelector(".todo-undo-copy")?.textContent).toBe(
        "已完成「Undo retry task」",
      );
      fireEvent.click(screen.getByRole("button", { name: "重试撤销" }));
      await flushAsync();
      expect(harness.mocks.reopenTodo).toHaveBeenCalledTimes(2);
      expect(harness.mocks.reopenTodo.mock.calls[1]?.[0]).toMatchObject({
        todo_id: "todo_undo_retry",
        expected_revision: 2,
      });
      expect(harness.mocks.reopenTodo.mock.calls[1]?.[1]?.idempotencyKey).toBe(firstKey);
      expect(document.querySelector(".todo-undo-bar")).toBeNull();
      expect(
        screen.getByRole("checkbox", { name: "标记完成：Undo retry task" }),
      ).toBeInTheDocument();
    } finally {
      vi.useRealTimers();
      restoreMatchMedia();
    }
  });

  it("does not resurrect the undo bar when an in-flight undo rejects after six seconds", async () => {
    const todo = makeTodo({ id: "todo_undo_late", title: "Late undo task", revision: 1 });
    const harness = createHarness({ todos: [todo] });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      vi.useFakeTimers();
      fireEvent.click(screen.getByRole("checkbox", { name: "标记完成：Late undo task" }));
      await flushAsync();
      const pending = deferred<Todo>();
      harness.mocks.reopenTodo.mockImplementationOnce(() => pending.promise);
      fireEvent.click(screen.getByRole("button", { name: "撤销" }));
      await flushAsync();
      expect(harness.mocks.reopenTodo).toHaveBeenCalledTimes(1);

      act(() => {
        vi.advanceTimersByTime(6000);
      });
      expect(document.querySelector(".todo-undo-bar")).toBeNull();

      await act(async () => {
        pending.reject(new WorkbenchError("bridge_unavailable", "offline"));
        await Promise.resolve();
      });
      await flushAsync();
      expect(document.querySelector(".todo-undo-bar")).toBeNull();
      expect(
        screen.queryByRole("button", { name: "重试撤销" }),
      ).not.toBeInTheDocument();
      expect(
        screen.getAllByText("无法连接本地服务，请稍后重试").length,
      ).toBeGreaterThan(0);
    } finally {
      vi.useRealTimers();
      restoreMatchMedia();
    }
  });

  it("invalidates an older undo attempt when a new completion replaces the undo bar", async () => {
    const first = makeTodo({ id: "todo_undo_first", title: "Undo first", revision: 1 });
    const second = makeTodo({ id: "todo_undo_second", title: "Undo second", revision: 1 });
    const harness = createHarness({ todos: [first, second] });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      vi.useFakeTimers();
      fireEvent.click(screen.getByRole("checkbox", { name: "标记完成：Undo first" }));
      await flushAsync();
      const pending = deferred<Todo>();
      harness.mocks.reopenTodo.mockImplementationOnce(() => pending.promise);
      fireEvent.click(screen.getByRole("button", { name: "撤销" }));
      await flushAsync();

      fireEvent.click(screen.getByRole("checkbox", { name: "标记完成：Undo second" }));
      await flushAsync();
      expect(document.querySelector(".todo-undo-copy")?.textContent).toBe(
        "已完成「Undo second」",
      );

      await act(async () => {
        pending.resolve({
          ...cloneTodo(first),
          status: "open",
          revision: 3,
          closed_at_ms: null,
          updated_at_ms: Date.now(),
        });
        await Promise.resolve();
      });
      await flushAsync();
      expect(document.querySelector(".todo-undo-copy")?.textContent).toBe(
        "已完成「Undo second」",
      );
      expect(screen.queryByRole("button", { name: "重试撤销" })).not.toBeInTheDocument();
    } finally {
      vi.useRealTimers();
      restoreMatchMedia();
    }
  });

  it("rotates the undo idempotency key after an idempotency conflict while retaining the bar", async () => {
    const todo = makeTodo({ id: "todo_undo_conflict", title: "Undo conflict task", revision: 1 });
    const harness = createHarness({ todos: [todo] });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      fireEvent.click(screen.getByRole("checkbox", { name: "标记完成：Undo conflict task" }));
      await waitFor(() => expect(screen.getByRole("button", { name: "撤销" })).toBeInTheDocument());
      harness.mocks.reopenTodo.mockRejectedValueOnce(
        new WorkbenchError("idempotency_conflict", "key conflict"),
      );
      fireEvent.click(screen.getByRole("button", { name: "撤销" }));
      await waitFor(() =>
        expect(screen.getByRole("button", { name: "重试撤销" })).toBeInTheDocument(),
      );
      const conflictedKey = harness.mocks.reopenTodo.mock.calls[0]?.[1]?.idempotencyKey;
      fireEvent.click(screen.getByRole("button", { name: "重试撤销" }));
      await waitFor(() => expect(harness.mocks.reopenTodo).toHaveBeenCalledTimes(2));
      expect(harness.mocks.reopenTodo.mock.calls[1]?.[1]?.idempotencyKey).not.toBe(
        conflictedKey,
      );
      await waitFor(() => expect(document.querySelector(".todo-undo-bar")).toBeNull());
    } finally {
      restoreMatchMedia();
    }
  });

  it("provides an ARIA combobox with arrow navigation, Enter selection/creation, and Escape dismissal", async () => {
    const design = makeTag({ id: "tag_design", name: "设计" });
    const dev = makeTag({ id: "tag_dev", name: "开发" });
    const harness = createHarness({
      todos: [makeTodo({ id: "todo_combobox", title: "Combobox task" })],
      tags: [design, dev],
    });
    const { restoreMatchMedia } = await renderTodoApp(harness, 390);
    try {
      const dialog = await openTodoForInspection("Combobox task", "dialog");
      const combobox = within(dialog).getByRole("combobox", { name: "添加标签" });
      fireEvent.change(combobox, { target: { value: "设" } });
      const designOption = await within(dialog).findByRole("option", {
        name: /设计/,
      });
      const listbox = within(dialog).getByRole("listbox", { name: "标签建议" });
      expect(listbox).toHaveAttribute("id", "todo-tag-suggestions");
      expect(combobox).toHaveAttribute("aria-expanded", "true");
      expect(combobox).toHaveAttribute("aria-controls", "todo-tag-suggestions");
      expect(combobox).not.toHaveAttribute("aria-activedescendant");

      fireEvent.keyDown(combobox, { key: "ArrowDown" });
      expect(combobox).toHaveAttribute("aria-activedescendant", designOption.id);
      expect(designOption).toHaveAttribute("aria-selected", "true");
      fireEvent.keyDown(combobox, { key: "ArrowDown" });
      expect(combobox).toHaveAttribute("aria-activedescendant", "todo-tag-option-create");
      fireEvent.keyDown(combobox, { key: "ArrowUp" });
      expect(combobox).toHaveAttribute("aria-activedescendant", designOption.id);

      fireEvent.keyDown(combobox, { key: "Escape" });
      expect(combobox).toHaveValue("设");
      expect(combobox).toHaveAttribute("aria-expanded", "false");
      expect(combobox).not.toHaveAttribute("aria-activedescendant");
      expect(screen.queryByRole("listbox", { name: "标签建议" })).not.toBeInTheDocument();
      expect(screen.getByRole("dialog", { name: "待办检查器" })).toBeInTheDocument();

      fireEvent.change(combobox, { target: { value: "开发" } });
      await within(dialog).findByRole("option", { name: /开发/ });
      fireEvent.keyDown(combobox, { key: "ArrowDown" });
      fireEvent.keyDown(combobox, { key: "Enter" });
      expect(combobox).toHaveValue("");
      expect(combobox).toHaveAttribute("aria-expanded", "false");
      await waitFor(() =>
        expect(within(dialog).getByRole("button", { name: "移除标签 开发" })).toBeInTheDocument(),
      );
      await waitFor(() => expect(harness.mocks.replaceTodoTags).toHaveBeenCalledTimes(1));

      fireEvent.change(combobox, { target: { value: "新标签" } });
      await within(dialog).findByRole("option", { name: /创建标签 新标签/ });
      fireEvent.keyDown(combobox, { key: "ArrowDown" });
      expect(combobox).toHaveAttribute("aria-activedescendant", "todo-tag-option-create");
      fireEvent.keyDown(combobox, { key: "Enter" });
      await waitFor(() =>
        expect(harness.mocks.createTag).toHaveBeenCalledWith(
          { name: "新标签" },
          expect.objectContaining({ idempotencyKey: expect.any(String) }),
        ),
      );
      await waitFor(() =>
        expect(within(dialog).getByRole("button", { name: "移除标签 新标签" })).toBeInTheDocument(),
      );
      expect(combobox).toHaveValue("");
      expect(combobox).toHaveAttribute("aria-expanded", "false");
      await waitFor(() => expect(harness.mocks.replaceTodoTags).toHaveBeenCalledTimes(2));
    } finally {
      restoreMatchMedia();
    }
  });

  it("disables conflicting tag mutations while one is pending and clears only the initiating edit", async () => {
    const design = makeTag({ id: "tag_design", name: "设计" });
    const dev = makeTag({ id: "tag_dev", name: "开发" });
    const harness = createHarness({
      todos: [makeTodo({ id: "todo_tag_pending", title: "Tag pending task" })],
      tags: [design, dev],
    });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      fireEvent.click(screen.getByRole("button", { name: "管理标签" }));
      const dialog = await screen.findByRole("dialog", { name: "管理标签" });
      fireEvent.click(within(dialog).getByRole("button", { name: "重命名 设计" }));
      fireEvent.change(within(dialog).getByLabelText("重命名 设计"), {
        target: { value: "设计新版" },
      });
      const pending = deferred<Tag>();
      harness.mocks.renameTag.mockImplementationOnce(() => pending.promise);
      fireEvent.click(within(dialog).getByRole("button", { name: "保存" }));
      await waitFor(() => expect(harness.mocks.renameTag).toHaveBeenCalledTimes(1));

      const renameDev = within(dialog).getByRole("button", { name: "重命名 开发" });
      expect(renameDev).toBeDisabled();
      expect(within(dialog).getByLabelText("创建标签")).toBeDisabled();
      expect(within(dialog).getByRole("button", { name: "合并所选标签" })).toBeDisabled();
      expect(within(dialog).getByRole("button", { name: "删除 开发" })).toBeDisabled();
      expect(
        within(dialog).getByRole("checkbox", { name: "选择 开发 作为合并源" }),
      ).toBeDisabled();
      expect(
        within(dialog).getByRole("radio", { name: "将 开发 设为合并目标" }),
      ).toBeDisabled();
      fireEvent.click(renameDev);
      expect(
        within(dialog).queryByRole("textbox", { name: "重命名 开发" }),
      ).not.toBeInTheDocument();

      const original = harness.state.tags.find((tag) => tag.id === "tag_design");
      expect(original).toBeDefined();
      const updated: Tag = {
        ...original!,
        name: "设计新版",
        normalized_key: "设计新版",
        revision: original!.revision + 1,
        updated_at_ms: NOW + 1000,
      };
      harness.state.tags = harness.state.tags.map((tag) =>
        tag.id === updated.id ? updated : tag,
      );
      await act(async () => {
        pending.resolve(updated);
        await Promise.resolve();
      });
      await flushAsync();
      await waitFor(() =>
        expect(within(dialog).getByText("设计新版")).toBeInTheDocument(),
      );
      expect(within(dialog).queryByLabelText("重命名 设计")).not.toBeInTheDocument();
      expect(within(dialog).getByRole("button", { name: "重命名 开发" })).toBeEnabled();

      fireEvent.click(within(dialog).getByRole("button", { name: "重命名 开发" }));
      const otherRename = within(dialog).getByRole("textbox", { name: "重命名 开发" });
      fireEvent.change(otherRename, { target: { value: "开发新版" } });
      expect(otherRename).toHaveValue("开发新版");
      expect(within(dialog).getByText("设计新版")).toBeInTheDocument();
    } finally {
      restoreMatchMedia();
    }
  });

  it("collapses overflowing filter tags into a one-line overflow popover", async () => {
    const tags = Array.from({ length: 6 }, (_, index) =>
      makeTag({ id: `tag_overflow_${index}`, name: `标签${index + 1}` }),
    );
    const harness = createHarness({ tags });
    const originalRect = HTMLElement.prototype.getBoundingClientRect;
    const rect = (width: number) =>
      ({
        x: 0,
        y: 0,
        width,
        height: 24,
        top: 0,
        right: width,
        bottom: 24,
        left: 0,
        toJSON: () => ({}),
      }) as DOMRect;
    const rectSpy = vi
      .spyOn(HTMLElement.prototype, "getBoundingClientRect")
      .mockImplementation(function (this: HTMLElement) {
        if (this.classList.contains("todo-filter-tags")) {
          return rect(280);
        }
        if (this.hasAttribute("data-measure-tag")) {
          return rect(70);
        }
        if (this.hasAttribute("data-measure-overflow")) {
          return rect(86);
        }
        return rect(0);
      });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      const more = await screen.findByRole("button", {
        name: "显示其余 4 个标签",
      });
      expect(more).toHaveTextContent("更多 4");
      fireEvent.click(more);
      const popover = screen.getByRole("dialog", { name: "其余标签" });
      fireEvent.click(within(popover).getByRole("button", { name: "标签5" }));
      await waitFor(() =>
        expect(
          within(popover).getByRole("button", { name: "标签5，已包含" }),
        ).toBeInTheDocument(),
      );
      expect(within(popover).getByRole("button", { name: /标签6/ })).toBeInTheDocument();
    } finally {
      rectSpy.mockRestore();
      expect(HTMLElement.prototype.getBoundingClientRect).toBe(originalRect);
      restoreMatchMedia();
    }
  });

  it("renders category tag groups without hash text and edits shared category color", async () => {
    const milestone48 = makeTag({
      id: "tag_m48",
      name: "里程碑::v48",
      normalized_key: "里程碑::v48",
      category: "里程碑",
      value: "v48",
      color: "#3F7FD9",
    });
    const milestone49 = makeTag({
      id: "tag_m49",
      name: "里程碑::v49",
      normalized_key: "里程碑::v49",
      category: "里程碑",
      value: "v49",
      color: "#3F7FD9",
    });
    const single = makeTag({ id: "tag_flanker", name: "flanker", color: "#2F8C86" });
    const todo48 = makeTodo({
      id: "todo_m48",
      title: "里程碑任务",
      tags: [single, milestone48],
    });
    const todo49 = makeTodo({
      id: "todo_m49",
      title: "另一里程碑任务",
      tags: [milestone49],
    });
    const harness = createHarness({
      todos: [todo48, todo49],
      tags: [single, milestone48, milestone49],
    });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      expect(document.querySelector(".todo-filter-tag-group")).toBeNull();
      expect(
        [...document.querySelectorAll<HTMLElement>(".todo-filter-tag.is-category")].map(
          (tag) => tag.textContent,
        ),
      ).toEqual(["里程碑v48", "里程碑v49"]);
      expect(document.querySelector(".todo-row-tag.is-category")?.textContent).toBe("里程碑v48");
      const toolbarFilter = screen.getByRole("button", { name: "里程碑::v48" });
      expect(toolbarFilter).toBeInTheDocument();
      expect(screen.queryByText("#flanker")).not.toBeInTheDocument();
      expect(screen.queryByText("::v48")).not.toBeInTheDocument();
      fireEvent.click(screen.getByRole("button", { name: "按标签筛选 里程碑::v48" }));
      await waitFor(() =>
        expect(screen.queryByText("另一里程碑任务")).not.toBeInTheDocument(),
      );
      expect(toolbarFilter).toHaveAttribute("aria-pressed", "true");
      fireEvent.click(toolbarFilter);
      await waitFor(() => expect(screen.getByText("另一里程碑任务")).toBeInTheDocument());
      fireEvent.click(toolbarFilter);
      await waitFor(() =>
        expect(screen.queryByText("另一里程碑任务")).not.toBeInTheDocument(),
      );

      const inspector = await openTodoForInspection("里程碑任务");
      const selectedTag = inspector.querySelector(".todo-selected-tag.is-category");
      expect(selectedTag?.textContent).toBe("里程碑v48");
      expect(selectedTag?.querySelector(".todo-tag-remove")).toBeNull();
      expect(
        inspector.querySelector(".todo-selected-tag-actions .todo-tag-remove"),
      ).not.toBeNull();
      const categoryColor = within(inspector).getByLabelText("修改分类颜色 里程碑");
      fireEvent.change(categoryColor, { target: { value: "#b85c75" } });
      await waitFor(() =>
        expect(harness.mocks.setTagColor).toHaveBeenCalledWith(
          {
            tag_id: "tag_m48",
            expected_revision: 1,
            color: "#b85c75",
          },
          undefined,
        ),
      );
      await waitFor(() =>
        expect(harness.state.tags.find((tag) => tag.id === "tag_m49")?.color).toBe("#B85C75"),
      );
    } finally {
      restoreMatchMedia();
    }
  });

  it("creates, renames, selects, and deletes custom Todo status labels", async () => {
    const external: StatusLabel = {
      id: "status_external",
      name: "等外部确认",
      normalized_key: "等外部确认",
      bucket: "waiting",
      revision: 1,
      created_at_ms: NOW,
      updated_at_ms: NOW,
      archived_at_ms: null,
    };
    const todo = makeTodo({
      id: "todo_custom_status",
      title: "状态任务",
      status: "waiting",
      status_label_id: external.id,
      status_label: external.name,
    });
    const harness = createHarness({ todos: [todo], statusLabels: [external] });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      const inspector = await openTodoForInspection("状态任务");
      const statusSelect = within(inspector).getByLabelText("状态") as HTMLSelectElement;
      expect(statusSelect.value).toBe("label:status_external");
      fireEvent.click(within(inspector).getByRole("button", { name: "管理" }));
      expect(inspector.querySelector(".todo-field-grid #todo-status-manager")).toBeNull();
      expect(inspector.querySelector("#todo-status-manager")).not.toBeNull();

      fireEvent.change(within(inspector).getByLabelText("新状态名称"), {
        target: { value: "联调中" },
      });
      fireEvent.change(within(inspector).getByLabelText("状态所属阶段"), {
        target: { value: "doing" },
      });
      fireEvent.click(within(inspector).getByRole("button", { name: "添加状态" }));
      await waitFor(() =>
        expect(harness.mocks.createStatusLabel).toHaveBeenCalledWith(
          { name: "联调中", bucket: "doing" },
          undefined,
        ),
      );
      await waitFor(() =>
        expect(within(inspector).getByRole("button", { name: "重命名状态 联调中" })).toBeInTheDocument(),
      );

      fireEvent.click(within(inspector).getByRole("button", { name: "重命名状态 联调中" }));
      fireEvent.change(within(inspector).getByLabelText("重命名状态 联调中"), {
        target: { value: "开发联调" },
      });
      fireEvent.click(within(inspector).getByRole("button", { name: "保存状态 联调中" }));
      await waitFor(() =>
        expect(harness.mocks.renameStatusLabel).toHaveBeenCalledWith(
          expect.objectContaining({ name: "开发联调" }),
          undefined,
        ),
      );

      const created = harness.state.statusLabels.find((item) => item.name === "开发联调");
      expect(created).toBeDefined();
      fireEvent.change(statusSelect, { target: { value: `label:${created?.id}` } });
      fireEvent.click(within(inspector).getByRole("button", { name: "保存" }));
      await waitFor(() =>
        expect(harness.mocks.updateTodo).toHaveBeenCalledWith(
          expect.objectContaining({
            status: "doing",
            status_label_id: created?.id,
          }),
        ),
      );

      fireEvent.change(within(inspector).getByLabelText("新状态名称"), {
        target: { value: "临时状态" },
      });
      fireEvent.click(within(inspector).getByRole("button", { name: "添加状态" }));
      await waitFor(() =>
        expect(within(inspector).getByRole("button", { name: "删除状态 临时状态" })).toBeInTheDocument(),
      );
      fireEvent.click(within(inspector).getByRole("button", { name: "删除状态 临时状态" }));
      await waitFor(() => expect(harness.mocks.archiveStatusLabel).toHaveBeenCalled());
    } finally {
      restoreMatchMedia();
    }
  });

  it("keeps the inspector draft clean after completing a listed Todo", async () => {
    const harness = createHarness({
      todos: [
        makeTodo({ id: "todo_complete_open", title: "待完成" }),
        makeTodo({ id: "todo_complete_other", title: "另一个待办" }),
      ],
    });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      await openTodoForInspection("待完成");
      fireEvent.click(screen.getByRole("checkbox", { name: "标记完成：待完成" }));
      await waitFor(() => expect(harness.mocks.completeTodo).toHaveBeenCalledTimes(1));
      await flushAsync();
      expect(screen.queryByText("草稿已修改，保存后写入本地核心。")).not.toBeInTheDocument();
      const inspector = screen.getByRole("complementary", { name: "待办检查器" });
      expect(
        (within(inspector).getByRole("button", { name: "保存" }) as HTMLButtonElement).disabled,
      ).toBe(true);

      fireEvent.click(screen.getByRole("button", { name: "打开待办：另一个待办" }));
      await flushAsync();
      expect(screen.queryByText("请先保存或放弃当前待办更改")).not.toBeInTheDocument();
      await waitFor(() =>
        expect((screen.getByLabelText("标题") as HTMLInputElement).value).toBe("另一个待办"),
      );
    } finally {
      restoreMatchMedia();
    }
  });

  it("clears the custom status label from the inspector draft when a listed Todo is completed", async () => {
    const external: StatusLabel = {
      id: "status_complete_external",
      name: "等外部确认",
      normalized_key: "等外部确认",
      bucket: "waiting",
      revision: 1,
      created_at_ms: NOW,
      updated_at_ms: NOW,
      archived_at_ms: null,
    };
    const harness = createHarness({
      todos: [
        makeTodo({
          id: "todo_complete_label",
          title: "带状态任务",
          status: "waiting",
          status_label_id: external.id,
          status_label: external.name,
        }),
      ],
      statusLabels: [external],
    });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      await openTodoForInspection("带状态任务");
      fireEvent.click(screen.getByRole("checkbox", { name: "标记完成：带状态任务" }));
      await waitFor(() => expect(harness.mocks.completeTodo).toHaveBeenCalledTimes(1));
      await flushAsync();
      const inspector = screen.getByRole("complementary", { name: "待办检查器" });
      expect((within(inspector).getByLabelText("状态") as HTMLSelectElement).value).toBe(
        "default:done",
      );
      expect(screen.queryByText("草稿已修改，保存后写入本地核心。")).not.toBeInTheDocument();
    } finally {
      restoreMatchMedia();
    }
  });

  it("keeps the inspector draft clean after reopening a listed Todo", async () => {
    const harness = createHarness({
      todos: [
        makeTodo({
          id: "todo_reopen_done",
          title: "已完成待办",
          status: "done",
          closed_at_ms: NOW,
        }),
        makeTodo({ id: "todo_reopen_other", title: "另一个待办" }),
      ],
    });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      fireEvent.click(screen.getByRole("button", { name: /已完成/ }));
      await openTodoForInspection("已完成待办");
      fireEvent.click(screen.getByRole("checkbox", { name: "重新打开待办：已完成待办" }));
      await waitFor(() => expect(harness.mocks.reopenTodo).toHaveBeenCalledTimes(1));
      await flushAsync();
      expect(screen.queryByText("草稿已修改，保存后写入本地核心。")).not.toBeInTheDocument();

      fireEvent.click(screen.getByRole("button", { name: "打开待办：另一个待办" }));
      await flushAsync();
      expect(screen.queryByText("请先保存或放弃当前待办更改")).not.toBeInTheDocument();
      await waitFor(() =>
        expect((screen.getByLabelText("标题") as HTMLInputElement).value).toBe("另一个待办"),
      );
    } finally {
      restoreMatchMedia();
    }
  });


  it("keeps the inspector draft clean after reopening from the inspector", async () => {
    const harness = createHarness({
      todos: [
        makeTodo({
          id: "todo_inspector_reopen",
          title: "待重开待办",
          status: "done",
          closed_at_ms: NOW,
        }),
      ],
    });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      fireEvent.click(screen.getByRole("button", { name: /已完成/ }));
      await openTodoForInspection("待重开待办");
      fireEvent.click(
        within(screen.getByRole("complementary", { name: "待办检查器" })).getByRole("button", {
          name: "重新打开",
        }),
      );
      await waitFor(() => expect(harness.mocks.reopenTodo).toHaveBeenCalledTimes(1));
      await flushAsync();
      expect(screen.queryByText("草稿已修改，保存后写入本地核心。")).not.toBeInTheDocument();
      const inspector = screen.getByRole("complementary", { name: "待办检查器" });
      expect((within(inspector).getByLabelText("状态") as HTMLSelectElement).value).toBe(
        "default:open",
      );
      expect(
        (within(inspector).getByRole("button", { name: "保存" }) as HTMLButtonElement).disabled,
      ).toBe(true);
    } finally {
      restoreMatchMedia();
    }
  });


  it("renders out-of-range timestamps from external writers without crashing or marking a draft dirty", async () => {
    const harness = createHarness({
      todos: [
        makeTodo({
          id: "todo_out_of_range_time",
          title: "异常时间",
          due_kind: "datetime",
          due_at_ms: 1e18,
          remind_at_ms: 1e18,
        }),
      ],
    });
    const { restoreMatchMedia } = await renderTodoApp(harness);
    try {
      await waitFor(() =>
        expect(screen.getByRole("button", { name: "打开待办：异常时间" })).toBeInTheDocument(),
      );
      expect(screen.getAllByText(/时间无效/).length).toBeGreaterThan(0);

      await openTodoForInspection("异常时间");
      expect(screen.queryByText("草稿已修改，保存后写入本地核心。")).not.toBeInTheDocument();
      expect((screen.getByLabelText("标题") as HTMLInputElement).value).toBe("异常时间");
    } finally {
      restoreMatchMedia();
    }
  });
});
