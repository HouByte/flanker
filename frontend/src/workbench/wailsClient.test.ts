import { describe, expect, it, vi } from "vitest";
import type { Session, Todo } from "./client";
import { WorkbenchError, toastMessageForError } from "./errors";
import {
  WORKBENCH_EVENT_NAME,
  type EventBatch,
  type EventsSyncResponse,
} from "./events";
import {
  DESKTOP_COMMAND_EVENT_NAME,
  UPDATE_EVENT_NAME,
  WailsWorkbenchClient,
  type WailsBridge,
} from "./wailsClient";

interface SentRequest {
  request_id: string;
  capability: string;
  input: Record<string, unknown>;
  idempotency_key?: string;
}

const session: Session = {
  user: {
    id: "01ARZ3NDEKTSV4RRFFQ69G5FAW",
    display_name: "Local User",
    locale: "zh-CN",
    timezone: null,
  },
  scopes: [
    "system.read",
    "todo.read",
    "todo.write",
  ],
};

const alternateSession: Session = {
  ...session,
  user: {
    ...session.user,
    id: "01ARZ3NDEKTSV4RRFFQ69G5FB1",
    display_name: "Alternate User",
  },
};

const todo: Todo = {
  id: "01ARZ3NDEKTSV4RRFFQ69G5FAX",
  owner_user_id: null,
  title: "Ship M2",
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
  created_by_id: session.user.id,
  revision: 1,
  created_at_ms: 1000,
  updated_at_ms: 1000,
  closed_at_ms: null,
  deleted_at_ms: null,
  tags: [],
};

function envelope(requestID: string, data: unknown): string {
  return JSON.stringify({ request_id: requestID, data });
}

function emptySyncPage(): EventsSyncResponse {
  return { events: [], batches: [], next_cursor: "", has_more: false };
}

function syncPage(
  batches: EventBatch[],
  nextCursor: string,
  hasMore = false,
): EventsSyncResponse {
  const events = batches.flatMap((batch) =>
    (batch.event_ids ?? []).map((id) => ({
      id,
      topic: batch.topics[0] ?? "event",
      aggregate_type: batch.aggregate_type,
      aggregate_id: batch.aggregate_id,
      payload: {},
      occurred_at_ms: batch.occurred_at_ms,
      cursor: batch.cursor,
    })),
  );
  return { events, batches, next_cursor: nextCursor, has_more: hasMore };
}

function makeBatch(overrides: Partial<EventBatch> = {}): EventBatch {
  return {
    aggregate_type: "todo",
    aggregate_id: todo.id,
    todo_id: todo.id,
    revision: 2,
    topics: ["todo.updated"],
    occurred_at_ms: 1100,
    emitted_at_ms: 1140,
    event_ids: ["01ARZ3NDEKTSV4RRFFQ69G5FA1"],
    cursor: "cursor-1",
    ...overrides,
  };
}

function reminderBatch(eventID: string, cursor: string): EventBatch {
  return makeBatch({
    topics: ["reminder-due"],
    event_ids: [eventID],
    cursor,
    reminder_due: [
      {
        reminder_id: "01ARZ3NDEKTSV4RRFFQ69G5FAY",
        todo_id: todo.id,
        remind_at_ms: 2000,
        fired_at_ms: 2001,
        todo_revision: 2,
      },
    ],
  });
}

function ackSuccess(request: SentRequest): string {
  return envelope(request.request_id, {
    consumer_id: "server-derived-user",
    cursor: request.input.cursor,
    advanced: true,
  });
}

interface BridgeHarness {
  bridge: WailsBridge;
  requests: SentRequest[];
  invoke: ReturnType<typeof vi.fn>;
  cancel: ReturnType<typeof vi.fn>;
  subscribe: ReturnType<typeof vi.fn>;
  emit: (eventName: string, payload: unknown) => void;
}

interface HarnessOptions {
  sync?: (request: SentRequest) => Promise<string> | string;
  ack?: (request: SentRequest) => Promise<string> | string;
}

function createHarness(
  handler: (request: SentRequest) => Promise<string> | string,
  options: HarnessOptions = {},
): BridgeHarness {
  const requests: SentRequest[] = [];
  const listeners = new Map<number, { eventName: string; callback: (payload: unknown) => void }>();
  let token = 0;

  const invoke = vi.fn(async (raw: string) => {
    const request = JSON.parse(raw) as SentRequest;
    requests.push(request);
    if (request.capability === "system.events.sync") {
      return options.sync
        ? options.sync(request)
        : envelope(request.request_id, emptySyncPage());
    }
    if (request.capability === "system.events.ack") {
      return options.ack ? options.ack(request) : ackSuccess(request);
    }
    return handler(request);
  });
  const cancel = vi.fn(async () => undefined);
  const subscribe = vi.fn((eventName: string, callback: (payload: unknown) => void) => {
    token += 1;
    const id = token;
    listeners.set(id, { eventName, callback });
    return () => {
      listeners.delete(id);
    };
  });
  const emit = (eventName: string, payload: unknown) => {
    for (const listener of listeners.values()) {
      if (listener.eventName === eventName) {
        listener.callback(payload);
      }
    }
  };

  return {
    bridge: {
      info: vi.fn(async () => ({ name: "Flanker", version: "0.0.5" })),
      invoke,
      cancel,
      subscribe,
    },
    requests,
    invoke,
    cancel,
    subscribe,
    emit,
  };
}

describe("WailsWorkbenchClient", () => {
  it("forwards update RPCs and validated installer helper events", async () => {
    let listener: ((payload: unknown) => void) | undefined;
    const bridge: WailsBridge = {
      info: vi.fn(async () => ({ name: "Flanker", version: "1.2.3" })),
      invoke: vi.fn(async () => envelope("req_unused", {})),
      cancel: vi.fn(async () => undefined),
      subscribe: vi.fn((eventName: string, callback: (payload: unknown) => void) => {
        if (eventName === UPDATE_EVENT_NAME) {
          listener = callback;
        }
        return () => {
          listener = undefined;
        };
      }),
      updateStatus: vi.fn(async () => ({ state: "current", version: "1.2.3" })),
      checkForUpdate: vi.fn(async () => undefined),
      restartForUpdate: vi.fn(async () => undefined),
    };
    const client = new WailsWorkbenchClient({ bridge });
    const received: unknown[] = [];
    const unsubscribe = client.subscribeUpdate?.((event) => received.push(event));

    expect(await client.updateStatus?.()).toMatchObject({ state: "current", version: "1.2.3" });
    await client.checkForUpdate?.();
    await client.restartForUpdate?.();
    listener?.({ event: "update.progress", phase: "downloading", downloaded: 5, total: 10 });
    listener?.({ event: "update.error", code: "process_timeout", message: "timed out" });
    listener?.({ event: "update.progress", phase: "invented" });

    expect(received).toEqual([
      { event: "update.progress", phase: "downloading", downloaded: 5, total: 10 },
      { event: "update.error", code: "process_timeout", message: "timed out" },
    ]);
    expect(bridge.checkForUpdate).toHaveBeenCalledTimes(1);
    expect(bridge.restartForUpdate).toHaveBeenCalledTimes(1);
    unsubscribe?.();
  });

  it("forwards validated native desktop menu commands", () => {
    const harness = createHarness(() => envelope("req_unused", {}));
    const client = new WailsWorkbenchClient({ bridge: harness.bridge });
    const received: unknown[] = [];

    const unsubscribe = client.subscribeDesktopCommand((command) => {
      received.push(command);
    });
    harness.emit(DESKTOP_COMMAND_EVENT_NAME, {
      command: "open-settings",
      category: "about",
    });
    harness.emit(DESKTOP_COMMAND_EVENT_NAME, { command: "open-todos" });
    harness.emit(DESKTOP_COMMAND_EVENT_NAME, {
      command: "open-todo",
      todo_id: "01ARZ3NDEKTSV4RRFFQ69G5FAX",
    });
    harness.emit(DESKTOP_COMMAND_EVENT_NAME, { command: "unknown" });
    harness.emit(DESKTOP_COMMAND_EVENT_NAME, { command: "open-todo", todo_id: "" });
    unsubscribe();
    harness.emit(DESKTOP_COMMAND_EVENT_NAME, { command: "open-settings" });

    expect(received).toEqual([
      { type: "open-settings", category: "about" },
      { type: "open-todos" },
      { type: "open-todo", todoId: "01ARZ3NDEKTSV4RRFFQ69G5FAX" },
    ]);
  });

  it("loads the session, invokes Todo methods, and sends idempotency key", async () => {
    const harness = createHarness((request) => {
      if (request.capability === "session.get") {
        return envelope(request.request_id, session);
      }
      if (request.capability === "todo.create") {
        return envelope(request.request_id, todo);
      }
      return envelope(request.request_id, {});
    });
    const client = new WailsWorkbenchClient({ bridge: harness.bridge, retryDelayMs: 0 });

    const loaded = await client.session();
    expect(loaded.user.id).toBe(session.user.id);
    expect(client.connectionState).toEqual({ status: "ready", session });

    const created = await client.createTodo(
      { title: "Ship M2" },
      { idempotencyKey: "idem-client-1" },
    );
    expect(created.id).toBe(todo.id);

    const request = harness.requests.find((item) => item.capability === "todo.create");
    expect(request).toBeDefined();
    expect(request?.request_id).toMatch(/^req_/);
    expect(request?.idempotency_key).toBe("idem-client-1");
    expect(request?.input).toEqual({ title: "Ship M2" });
    expect(harness.requests.some((item) => item.capability === "system.events.sync")).toBe(false);
  });

  it("forwards Portal management capabilities and native directory selection", async () => {
    const portalPublication = {
      id: "pub_1",
      slug: "qa",
      portal_name: "产品答疑",
      portal_desc: "回答产品问题",
      prompt: "回答用中文",
      prompt_sha256: "a".repeat(64),
      knowledge_dirs: [],
      visibility: "open",
      model_binding_id: "binding_1",
      reasoning_effort: "medium",
      quick_links: [],
      status: "published",
      revision: 1,
      created_at_ms: 1,
      updated_at_ms: 1,
    };
    const harness = createHarness((request) => {
      if (request.capability === "session.get") {
        return envelope(request.request_id, session);
      }
      if (request.capability === "portal.publication.list") {
        return envelope(request.request_id, {
          items: [portalPublication],
          next_cursor: null,
          has_more: false,
        });
      }
      if (request.capability === "portal.publication.create") {
        return envelope(request.request_id, portalPublication);
      }
      if (request.capability === "portal.question.list") {
        return envelope(request.request_id, {
          items: [],
          next_cursor: null,
          has_more: false,
        });
      }
      if (request.capability === "portal.settings.get") {
        return envelope(request.request_id, {
          portal_name: "Agent 门户",
          revision: 1,
          created_at_ms: 1,
          updated_at_ms: 1,
        });
      }
      if (request.capability === "portal.settings.patch") {
        return envelope(request.request_id, {
          portal_name: "内部知识门户",
          revision: 2,
          created_at_ms: 1,
          updated_at_ms: 2,
        });
      }
      return envelope(request.request_id, {});
    });
    const selectDirectory = vi.fn(async () => "/projects/flanker");
    const client = new WailsWorkbenchClient({
      bridge: { ...harness.bridge, selectDirectory },
      retryDelayMs: 0,
    });

    await client.session();
    expect((await client.listPortalPublications({ limit: 20 })).items).toHaveLength(1);
    await client.createPortalPublication(
      {
        portal_name: "产品答疑",
        portal_desc: "回答产品问题",
        slug: "qa",
        prompt: "回答用中文",
        visibility: "open",
        model_binding_id: "binding_1",
        reasoning_effort: "medium",
        knowledge_dirs: [],
        quick_links: [],
      },
      { idempotencyKey: "idem-portal-create" },
    );
    await client.listPortalQuestions({ limit: 50 });
    expect((await client.portalSettings()).portal_name).toBe("Agent 门户");
    await client.updatePortalSettings(
      { portal_name: "内部知识门户", expected_revision: 1 },
      { idempotencyKey: "idem-portal-settings" },
    );
    expect(await client.selectDirectory?.("选择项目目录")).toBe("/projects/flanker");

    const listRequest = harness.requests.find(
      (request) => request.capability === "portal.publication.list",
    );
    expect(listRequest?.input).toEqual({ limit: 20 });
    const createRequest = harness.requests.find(
      (request) => request.capability === "portal.publication.create",
    );
    expect(createRequest?.idempotency_key).toBe("idem-portal-create");
    expect(createRequest?.input).toMatchObject({
      portal_name: "产品答疑",
      slug: "qa",
    });
    const questionRequest = harness.requests.find(
      (request) => request.capability === "portal.question.list",
    );
    expect(questionRequest?.input).toEqual({ limit: 50 });
    const settingsPatch = harness.requests.find(
      (request) => request.capability === "portal.settings.patch",
    );
    expect(settingsPatch?.input).toEqual({
      portal_name: "内部知识门户",
      expected_revision: 1,
    });
    expect(settingsPatch?.idempotency_key).toBe("idem-portal-settings");
    expect(selectDirectory).toHaveBeenCalledWith("选择项目目录");
  });

  it("maps gateway error envelopes to typed errors and safe toast messages", async () => {
    const harness = createHarness((request) => {
      if (request.capability === "session.get") {
        return envelope(request.request_id, session);
      }
      return JSON.stringify({
        request_id: request.request_id,
        error: {
          code: "revision_conflict",
          message: "SELECT * FROM todos /tmp/flanker.db password=secret",
          field: "expected_revision",
          current_revision: 7,
          errors: [
            {
              field: "expected_revision",
              code: "stale_revision",
              message: "current revision is 7",
            },
          ],
        },
      });
    });
    const client = new WailsWorkbenchClient({ bridge: harness.bridge, retryDelayMs: 0 });
    await client.session();

    let caught: unknown;
    try {
      await client.updateTodo({ todo_id: todo.id, expected_revision: 3, title: "Updated" });
    } catch (error) {
      caught = error;
    }

    expect(caught).toBeInstanceOf(WorkbenchError);
    const typed = caught as WorkbenchError;
    expect(typed.code).toBe("revision_conflict");
    expect(typed.field).toBe("expected_revision");
    expect(typed.currentRevision).toBe(7);
    expect(typed.details[0]?.code).toBe("stale_revision");
    expect(toastMessageForError(typed)).toBe("内容已被其他修改更新，请刷新后重试");
    expect(toastMessageForError(typed)).not.toContain("SELECT");
  });

  it("sends Cancel with the request ID and rejects promptly when AbortSignal aborts", async () => {
    let listStarted: (() => void) | null = null;
    const listStartedPromise = new Promise<void>((resolve) => {
      listStarted = resolve;
    });
    const harness = createHarness(async (request) => {
      if (request.capability === "session.get") {
        return envelope(request.request_id, session);
      }
      if (request.capability === "todo.list") {
        listStarted?.();
        return await new Promise<string>(() => undefined);
      }
      return envelope(request.request_id, {});
    });
    const client = new WailsWorkbenchClient({ bridge: harness.bridge, retryDelayMs: 0 });
    await client.session();

    const controller = new AbortController();
    const pending = client.listTodos({}, { signal: controller.signal });
    await listStartedPromise;
    const request = harness.requests.find((item) => item.capability === "todo.list");
    expect(request).toBeDefined();

    controller.abort();
    await expect(pending).rejects.toMatchObject({ code: "cancelled" });
    expect(harness.cancel).toHaveBeenCalledWith(request?.request_id);
  });

  it("delivers realtime batches to subscribers and does not ack them directly", async () => {
    const ackCalls: SentRequest[] = [];
    const harness = createHarness(
      (request) => envelope(request.request_id, session),
      {
        ack: (request) => {
          ackCalls.push(request);
          return ackSuccess(request);
        },
      },
    );
    const client = new WailsWorkbenchClient({ bridge: harness.bridge });
    await client.session();
    const received: EventBatch[] = [];
    const unsubscribe = client.subscribe((batch) => received.push(batch));

    expect(harness.subscribe).toHaveBeenCalledWith(WORKBENCH_EVENT_NAME, expect.any(Function));
    const batch = reminderBatch("01ARZ3NDEKTSV4RRFFQ69G5FA2", "cursor-4");
    harness.emit(WORKBENCH_EVENT_NAME, { batches: [batch], cursor: batch.cursor });
    expect(received).toEqual([batch]);
    expect(ackCalls).toHaveLength(0);

    unsubscribe();
    harness.emit(WORKBENCH_EVENT_NAME, { batches: [batch], cursor: batch.cursor });
    expect(received).toHaveLength(1);
  });

  it("retries bridge failures, resubscribes events, and restores a ready connection", async () => {
    let failures = 1;
    const harness = createHarness((request) => {
      if (request.capability === "session.get" && failures > 0) {
        failures -= 1;
        throw new Error("bridge temporarily unavailable");
      }
      return envelope(request.request_id, session);
    });
    const client = new WailsWorkbenchClient({
      bridge: harness.bridge,
      maxAttempts: 3,
      retryDelayMs: 0,
    });
    const received: EventBatch[] = [];
    client.subscribe((batch) => received.push(batch));

    const loaded = await client.session();
    expect(loaded.user.id).toBe(session.user.id);
    expect(client.connectionState.status).toBe("ready");

    const sessionRequests = harness.requests.filter((item) => item.capability === "session.get");
    expect(sessionRequests).toHaveLength(2);
    expect(sessionRequests[0]?.request_id).toBe(sessionRequests[1]?.request_id);
    expect(harness.subscribe.mock.calls.length).toBeGreaterThanOrEqual(2);

    const batch = makeBatch({ event_ids: ["01ARZ3NDEKTSV4RRFFQ69G5FA3"], cursor: "cursor-2" });
    harness.emit(WORKBENCH_EVENT_NAME, { batches: [batch], cursor: batch.cursor });
    expect(received).toEqual([batch]);

    await client.reconnect();
    expect(client.connectionState.status).toBe("ready");
    expect(harness.requests.filter((item) => item.capability === "session.get")).toHaveLength(3);
  });

  it("restores ready state when a retry returns a typed gateway error", async () => {
    let listCalls = 0;
    const harness = createHarness((request) => {
      if (request.capability === "session.get") {
        return envelope(request.request_id, session);
      }
      listCalls += 1;
      if (listCalls === 1) {
        throw new Error("bridge connection dropped");
      }
      return JSON.stringify({
        request_id: request.request_id,
        error: { code: "permission_denied", message: "denied" },
      });
    });
    const client = new WailsWorkbenchClient({
      bridge: harness.bridge,
      maxAttempts: 2,
      retryDelayMs: 0,
    });
    await client.session();

    await expect(client.listTodos()).rejects.toMatchObject({ code: "permission_denied" });
    expect(client.connectionState.status).toBe("ready");
  });

  it("reports invalid responses and enforces client-side idempotency requirements", async () => {
    const harness = createHarness((request) => {
      if (request.capability === "session.get") {
        return JSON.stringify({ request_id: request.request_id });
      }
      return envelope(request.request_id, {});
    });
    const client = new WailsWorkbenchClient({
      bridge: harness.bridge,
      maxAttempts: 1,
      retryDelayMs: 0,
    });

    await expect(client.session()).rejects.toMatchObject({ code: "invalid_response" });
    expect(client.connectionState.status).toBe("offline");

    const validHarness = createHarness((request) => envelope(request.request_id, session));
    const validClient = new WailsWorkbenchClient({ bridge: validHarness.bridge, retryDelayMs: 0 });
    await validClient.session();
    await expect(
      validClient.createTodo({ title: "Missing key" }, {} as never),
    ).rejects.toMatchObject({ code: "idempotency_key_required" });
    expect(validHarness.requests.filter((item) => item.capability === "todo.create")).toHaveLength(0);
  });

  it("unwraps list responses for links and tags", async () => {
    const harness = createHarness((request) => {
      if (request.capability === "session.get") {
        return envelope(request.request_id, session);
      }
      if (request.capability === "todo.list_links") {
        return envelope(request.request_id, {
          items: [
            {
              id: "01ARZ3NDEKTSV4RRFFQ69G5FAZ",
              todo_id: todo.id,
              relation: "related",
              target_type: "conversation",
              target_id: "conv-1",
              target_revision: null,
              label_snapshot: "Conversation",
              created_by_type: "user",
              created_by_id: session.user.id,
              created_at_ms: 1200,
            },
          ],
        });
      }
      if (request.capability === "todo.search_tags") {
        return envelope(request.request_id, {
          revision: 1,
          items: [
            {
              id: "01ARZ3NDEKTSV4RRFFQ69G5FB0",
              name: "desktop",
              normalized_key: "desktop",
              revision: 1,
              created_at_ms: 1000,
              updated_at_ms: 1000,
            },
          ],
        });
      }
      return envelope(request.request_id, {});
    });
    const client = new WailsWorkbenchClient({ bridge: harness.bridge });
    await client.session();

    const links = await client.listTodoLinks({ todo_id: todo.id });
    expect(links).toHaveLength(1);
    expect(links[0]?.target_id).toBe("conv-1");

    const tagList = await client.listTags({ q: "desk" });
    expect(tagList.revision).toBe(1);
    expect(tagList.items.map((tag) => tag.name)).toEqual(["desktop"]);
    const tags = await client.searchTags({ q: "desk" });
    expect(tags.map((tag) => tag.name)).toEqual(["desktop"]);
  });

  it("sends tag revisions for rename, merge, and delete", async () => {
    const tagID = "01ARZ3NDEKTSV4RRFFQ69G5FB0";
    const targetID = "01ARZ3NDEKTSV4RRFFQ69G5FB1";
    const tag = {
      id: tagID,
      name: "desktop",
      normalized_key: "desktop",
      revision: 2,
      created_at_ms: 1000,
      updated_at_ms: 1100,
    };
    const harness = createHarness((request) => {
      if (request.capability === "session.get") {
        return envelope(request.request_id, session);
      }
      if (request.capability === "todo.rename_tag") {
        return envelope(request.request_id, tag);
      }
      if (request.capability === "todo.merge_tags") {
        return envelope(request.request_id, {
          target: { ...tag, id: targetID, revision: 4 },
          merged_source_ids: [tagID],
          affected_todo_ids: [],
        });
      }
      if (request.capability === "todo.delete_tag") {
        return envelope(request.request_id, { tag_id: targetID, deleted: true });
      }
      if (request.capability === "todo.reorder_tags") {
        return envelope(request.request_id, { items: [tag], revision: 4 });
      }
      return envelope(request.request_id, {});
    });
    const client = new WailsWorkbenchClient({ bridge: harness.bridge });
    await client.session();

    await client.renameTag({ tag_id: tagID, expected_revision: 2, name: "Desktop" });
    await client.mergeTags({
      source_ids: [tagID],
      source_revisions: { [tagID]: 2 },
      target_id: targetID,
      target_revision: 3,
    });
    await client.deleteTag({ tag_id: targetID, expected_revision: 4 });
    const reordered = await client.reorderTags({
      tag_ids: [targetID, tagID],
      expected_revision: 3,
    });

    expect(reordered.revision).toBe(4);
    expect(harness.requests.find((item) => item.capability === "todo.rename_tag")?.input).toEqual({
      tag_id: tagID,
      expected_revision: 2,
      name: "Desktop",
    });
    expect(harness.requests.find((item) => item.capability === "todo.merge_tags")?.input).toEqual({
      source_ids: [tagID],
      source_revisions: { [tagID]: 2 },
      target_id: targetID,
      target_revision: 3,
    });
    expect(harness.requests.find((item) => item.capability === "todo.delete_tag")?.input).toEqual({
      tag_id: targetID,
      expected_revision: 4,
    });
    expect(harness.requests.find((item) => item.capability === "todo.reorder_tags")?.input).toEqual({
      tag_ids: [targetID, tagID],
      expected_revision: 3,
    });
  });

  it("does not become ready when event sync fails and retries on the next session", async () => {
    let syncAttempts = 0;
    const harness = createHarness(
      (request) => envelope(request.request_id, session),
      {
        sync: (request) => {
          syncAttempts += 1;
          if (syncAttempts === 1) {
            throw new Error("event sync transport failure");
          }
          return envelope(request.request_id, emptySyncPage());
        },
      },
    );
    const client = new WailsWorkbenchClient({
      bridge: harness.bridge,
      maxAttempts: 1,
      retryDelayMs: 0,
    });
    client.subscribe(() => undefined);

    await expect(client.session()).rejects.toMatchObject({ code: "bridge_unavailable" });
    expect(client.connectionState.status).toBe("offline");

    const loaded = await client.session();
    expect(loaded.user.id).toBe(session.user.id);
    expect(client.connectionState).toEqual({ status: "ready", session });
    expect(syncAttempts).toBe(2);
  });

  it("does not subscribe, sync, or buffer events until the first subscriber arrives", async () => {
    const reminder = reminderBatch("event-first-subscriber", "cursor-first-subscriber");
    const ackCalls: SentRequest[] = [];
    const harness = createHarness(
      (request) => envelope(request.request_id, session),
      {
        sync: (request) => envelope(request.request_id, syncPage([reminder], reminder.cursor)),
        ack: (request) => {
          ackCalls.push(request);
          return ackSuccess(request);
        },
      },
    );
    const client = new WailsWorkbenchClient({ bridge: harness.bridge, retryDelayMs: 0 });
    await client.session();
    expect(client.connectionState.status).toBe("ready");
    expect(harness.subscribe).not.toHaveBeenCalled();
    expect(harness.requests.some((item) => item.capability === "system.events.sync")).toBe(false);
    expect(ackCalls).toHaveLength(0);

    harness.emit(WORKBENCH_EVENT_NAME, { batches: [reminder], cursor: reminder.cursor });
    await Promise.resolve();
    expect(ackCalls).toHaveLength(0);

    const received: EventBatch[] = [];
    const unsubscribe = client.subscribe((batch) => received.push(batch));
    expect(harness.subscribe).toHaveBeenCalledTimes(1);
    await vi.waitFor(() => expect(received).toEqual([reminder]));
    await vi.waitFor(() => expect(ackCalls).toHaveLength(1));
    expect(ackCalls[0]?.input).toEqual({ cursor: reminder.cursor });
    expect(harness.requests.find((item) => item.capability === "system.events.sync")?.input)
      .not.toHaveProperty("consumer_id");

    unsubscribe();
    const secondReminder = reminderBatch("event-after-unsubscribe", "cursor-after-unsubscribe");
    harness.emit(WORKBENCH_EVENT_NAME, { batches: [secondReminder], cursor: secondReminder.cursor });
    await Promise.resolve();
    expect(received).toEqual([reminder]);
    expect(ackCalls).toHaveLength(1);
  });

  it("stops paged event sync when the last subscriber unsubscribes", async () => {
    let syncCalls = 0;
    let releaseFirstSync!: (response: string) => void;
    const firstSyncResponse = new Promise<string>((resolve) => {
      releaseFirstSync = resolve;
    });
    const ackCalls: SentRequest[] = [];
    const harness = createHarness(
      (request) => envelope(request.request_id, session),
      {
        sync: (request) => {
          syncCalls += 1;
          if (syncCalls === 1) {
            return firstSyncResponse;
          }
          return envelope(request.request_id, emptySyncPage());
        },
        ack: (request) => {
          ackCalls.push(request);
          return ackSuccess(request);
        },
      },
    );
    const client = new WailsWorkbenchClient({ bridge: harness.bridge });
    await client.session();

    const batch = reminderBatch("event-unsubscribed-sync", "cursor-unsubscribed-sync");
    const unsubscribe = client.subscribe(() => undefined);
    await vi.waitFor(() => expect(syncCalls).toBe(1));
    const syncRequest = harness.requests.find((item) => item.capability === "system.events.sync");
    unsubscribe();
    releaseFirstSync(envelope(syncRequest?.request_id ?? "", syncPage([batch], batch.cursor, true)));
    await Promise.resolve();
    await Promise.resolve();

    expect(syncCalls).toBe(1);
    expect(ackCalls).toHaveLength(0);
  });

  it("acks realtime overlap only through a continuous sync interval", async () => {
    const batch = makeBatch({ event_ids: ["event-live"], cursor: "cursor-live" });
    let syncCalls = 0;
    const ackCalls: SentRequest[] = [];
    const harness = createHarness(
      (request) => envelope(request.request_id, session),
      {
        sync: (request) => {
          syncCalls += 1;
          return envelope(
            request.request_id,
            syncCalls === 1 ? emptySyncPage() : syncPage([batch], "cursor-live"),
          );
        },
        ack: (request) => {
          ackCalls.push(request);
          return ackSuccess(request);
        },
      },
    );
    const client = new WailsWorkbenchClient({ bridge: harness.bridge, retryDelayMs: 0 });
    const received: EventBatch[] = [];
    client.subscribe((event) => received.push(event));
    await client.session();

    harness.emit(WORKBENCH_EVENT_NAME, { batches: [batch], cursor: batch.cursor });
    expect(received).toEqual([batch]);
    expect(ackCalls).toHaveLength(0);

    await vi.waitFor(() => expect(ackCalls).toHaveLength(1));
    expect(ackCalls[0]?.input).toEqual({ cursor: "cursor-live" });
    harness.emit(WORKBENCH_EVENT_NAME, { batches: [batch], cursor: batch.cursor });
    await Promise.resolve();
    expect(received).toHaveLength(1);
  });

  it("replays missed events after reconnect and reload", async () => {
    const batch1 = makeBatch({ event_ids: ["event-1"], cursor: "cursor-1" });
    const batch2 = makeBatch({
      event_ids: ["event-2"],
      cursor: "cursor-2",
      revision: 3,
      topics: ["todo.completed"],
    });
    const batch3 = makeBatch({
      event_ids: ["event-3"],
      cursor: "cursor-3",
      revision: 4,
      topics: ["todo.reopened"],
    });
    const pages = [syncPage([batch1], "cursor-1"), syncPage([batch2], "cursor-2"), syncPage([batch3], "cursor-3")];
    let syncIndex = 0;
    const ackCursors: unknown[] = [];
    const harness = createHarness(
      (request) => envelope(request.request_id, session),
      {
        sync: (request) => envelope(request.request_id, pages[syncIndex++] ?? emptySyncPage()),
        ack: (request) => {
          ackCursors.push(request.input.cursor);
          return ackSuccess(request);
        },
      },
    );
    const client = new WailsWorkbenchClient({ bridge: harness.bridge });
    const received: EventBatch[] = [];
    client.subscribe((batch) => received.push(batch));

    await client.session();
    expect(received).toEqual([batch1]);
    expect(ackCursors).toContain("cursor-1");

    await client.reconnect();
    expect(received).toEqual([batch1, batch2]);
    expect(ackCursors).toContain("cursor-2");

    const reloaded = new WailsWorkbenchClient({ bridge: harness.bridge });
    const reloadedReceived: EventBatch[] = [];
    reloaded.subscribe((batch) => reloadedReceived.push(batch));
    await reloaded.session();
    expect(reloadedReceived).toEqual([batch3]);
    expect(ackCursors).toContain("cursor-3");
  });

  it("retries a failed ack via sync replay after reconnect without losing reminder-due", async () => {
    let replayEnabled = false;
    let ackAttempts = 0;
    const reminder = reminderBatch("event-reminder-replay", "cursor-reminder-replay");
    const harness = createHarness(
      (request) => envelope(request.request_id, session),
      {
        sync: (request) => envelope(
          request.request_id,
          replayEnabled ? syncPage([reminder], reminder.cursor) : emptySyncPage(),
        ),
        ack: (request) => {
          ackAttempts += 1;
          if (ackAttempts === 1) {
            return JSON.stringify({
              request_id: request.request_id,
              error: { code: "internal_error", message: "temporary ack failure" },
            });
          }
          return ackSuccess(request);
        },
      },
    );
    const client = new WailsWorkbenchClient({ bridge: harness.bridge, retryDelayMs: 0 });
    const received: EventBatch[] = [];
    client.subscribe((batch) => received.push(batch));
    await client.session();

    replayEnabled = true;
    harness.emit(WORKBENCH_EVENT_NAME, { batches: [reminder], cursor: reminder.cursor });
    await vi.waitFor(() => expect(ackAttempts).toBe(1));
    await vi.waitFor(() => expect(client.connectionState.status).toBe("offline"));
    expect(received[0]?.topics).toContain("reminder-due");

    await client.reconnect();
    await vi.waitFor(() => expect(ackAttempts).toBe(2));
    expect(received).toHaveLength(2);
    expect(received[1]?.reminder_due).toHaveLength(1);
    expect(client.connectionState.status).toBe("ready");
  });

  it("ignores updates from superseded session attempts after reconnect", async () => {
    const runCase = async (settleOld: "resolve" | "reject") => {
      const pending: Array<{
        request: SentRequest;
        resolve: (value: string) => void;
        reject: (error: Error) => void;
      }> = [];
      const harness = createHarness((request) => {
        if (request.capability === "session.get") {
          return new Promise<string>((resolve, reject) => {
            pending.push({ request, resolve, reject });
          });
        }
        return envelope(request.request_id, {});
      });
      const client = new WailsWorkbenchClient({ bridge: harness.bridge, retryDelayMs: 0 });

      const first = client.session().then(() => null, (error: unknown) => error);
      await vi.waitFor(() => expect(pending).toHaveLength(1));
      const reconnect = client.reconnect();
      await vi.waitFor(() => expect(pending).toHaveLength(2));

      pending[1]?.resolve(envelope(pending[1].request.request_id, alternateSession));
      const loaded = await reconnect;
      expect(loaded.user.id).toBe(alternateSession.user.id);

      if (settleOld === "resolve") {
        pending[0]?.resolve(envelope(pending[0].request.request_id, session));
      } else {
        pending[0]?.reject(new Error("old session request failed"));
      }
      const firstError = await first;
      expect(firstError).toBeInstanceOf(WorkbenchError);
      expect((firstError as WorkbenchError).code).toBe("cancelled");
      expect(client.connectionState).toEqual({ status: "ready", session: alternateSession });
      expect((await client.session()).user.id).toBe(alternateSession.user.id);
    };

    await runCase("resolve");
    await runCase("reject");
  });

  it("reconnect cancels an in-flight ack and ignores its late completion", async () => {
    const reminder = reminderBatch("event-late-ack", "cursor-late-ack");
    const deferredAcks: Array<{
      request: SentRequest;
      resolve: (value: string) => void;
      reject: (error: Error) => void;
    }> = [];
    let syncCalls = 0;
    const harness = createHarness(
      (request) => envelope(request.request_id, session),
      {
        sync: (request) => {
          syncCalls += 1;
          if (syncCalls === 2) {
            return envelope(request.request_id, syncPage([reminder], reminder.cursor));
          }
          return envelope(request.request_id, emptySyncPage());
        },
        ack: (request) => new Promise<string>((resolve, reject) => {
          deferredAcks.push({ request, resolve, reject });
        }),
      },
    );
    const client = new WailsWorkbenchClient({ bridge: harness.bridge, retryDelayMs: 0 });
    client.subscribe(() => undefined);
    await client.session();

    harness.emit(WORKBENCH_EVENT_NAME, { batches: [reminder], cursor: reminder.cursor });
    await vi.waitFor(() => expect(deferredAcks).toHaveLength(1));
    const oldAckRequest = deferredAcks[0]?.request;

    const reconnectPromise = client.reconnect();
    await reconnectPromise;
    expect(harness.cancel).toHaveBeenCalledWith(oldAckRequest?.request_id);

    deferredAcks[0]?.resolve(ackSuccess(oldAckRequest as SentRequest));
    await Promise.resolve();
    await Promise.resolve();
    expect(deferredAcks).toHaveLength(1);
    expect(client.connectionState.status).toBe("ready");
  });

  it("reconnect clears queued events from the previous session", async () => {
    let sessionCalls = 0;
    const oldBatch = makeBatch({
      event_ids: ["old-session-event"],
      cursor: "old-cursor",
    });
    let syncCalls = 0;
    const harness = createHarness(
      (request) => {
        sessionCalls += 1;
        return envelope(request.request_id, sessionCalls === 1 ? session : alternateSession);
      },
      {
        sync: (request) => {
          syncCalls += 1;
          return envelope(request.request_id, syncCalls === 1 ? syncPage([oldBatch], oldBatch.cursor) : emptySyncPage());
        },
      },
    );
    const client = new WailsWorkbenchClient({ bridge: harness.bridge });
    await client.session();
    await client.reconnect();

    const received: EventBatch[] = [];
    client.subscribe((batch) => received.push(batch));
    await Promise.resolve();
    expect(received).toEqual([]);
  });

  it("restores ready state when an AbortSignal cancels an in-flight retry request", async () => {
    let listAttempts = 0;
    let retryStarted!: () => void;
    const retryStartedPromise = new Promise<void>((resolve) => {
      retryStarted = resolve;
    });
    const harness = createHarness((request) => {
      if (request.capability === "session.get") {
        return envelope(request.request_id, session);
      }
      if (request.capability === "todo.list") {
        listAttempts += 1;
        if (listAttempts === 1) {
          throw new Error("bridge connection dropped");
        }
        retryStarted();
        return new Promise<string>(() => undefined);
      }
      return envelope(request.request_id, {});
    });
    const client = new WailsWorkbenchClient({
      bridge: harness.bridge,
      maxAttempts: 3,
      retryDelayMs: 0,
    });
    await client.session();

    const controller = new AbortController();
    const pending = client.listTodos({}, { signal: controller.signal });
    await retryStartedPromise;
    const listRequest = harness.requests.find((item) => item.capability === "todo.list");
    await vi.waitFor(() => expect(client.connectionState.status).toBe("reconnecting"));
    controller.abort();

    await expect(pending).rejects.toMatchObject({ code: "cancelled" });
    expect(client.connectionState.status).toBe("ready");
    expect(harness.cancel).toHaveBeenCalledWith(listRequest?.request_id);
  });

  it("ignores a late public request failure after reconnect", async () => {
    let sessionCalls = 0;
    let listAttempts = 0;
    let retryStarted!: () => void;
    let rejectRetry!: (error: Error) => void;
    const retryStartedPromise = new Promise<void>((resolve) => {
      retryStarted = resolve;
    });
    const retryPromise = new Promise<string>((_resolve, reject) => {
      rejectRetry = reject;
    });
    const harness = createHarness((request) => {
      if (request.capability === "session.get") {
        sessionCalls += 1;
        return envelope(request.request_id, sessionCalls === 1 ? session : alternateSession);
      }
      if (request.capability === "todo.list") {
        listAttempts += 1;
        if (listAttempts === 1) {
          throw new Error("bridge connection dropped");
        }
        retryStarted();
        return retryPromise;
      }
      return envelope(request.request_id, {});
    });
    const client = new WailsWorkbenchClient({
      bridge: harness.bridge,
      maxAttempts: 2,
      retryDelayMs: 0,
    });
    await client.session();

    const pending = client.listTodos();
    await retryStartedPromise;
    await vi.waitFor(() => expect(client.connectionState.status).toBe("reconnecting"));
    await client.reconnect();
    expect(client.connectionState).toEqual({ status: "ready", session: alternateSession });

    rejectRetry(new Error("old bridge failure"));
    await expect(pending).rejects.toMatchObject({ code: "cancelled" });
    expect(client.connectionState).toEqual({ status: "ready", session: alternateSession });
  });

  it("lists Todo activities through the Todo capability", async () => {
    const activity = {
      id: "01ARZ3NDEKTSV4RRFFQ69G5FAZ",
      todo_id: todo.id,
      kind: "comment",
      actor_type: "user",
      actor_id: session.user.id,
      body: "Ready for review",
      data: null,
      created_at_ms: 1200,
    };
    const harness = createHarness((request) => {
      if (request.capability === "session.get") {
        return envelope(request.request_id, session);
      }
      if (request.capability === "todo.list_activities") {
        return envelope(request.request_id, { items: [activity] });
      }
      return envelope(request.request_id, {});
    });
    const client = new WailsWorkbenchClient({ bridge: harness.bridge });

    await client.session();
    const items = await client.listTodoActivities({ todo_id: todo.id, limit: 25 });
    expect(items).toEqual([activity]);

    const request = harness.requests.find(
      (item) => item.capability === "todo.list_activities",
    );
    expect(request?.input).toEqual({ todo_id: todo.id, limit: 25 });
    expect(request?.idempotency_key).toBeUndefined();
  });

  it("uses global settings capabilities and the bridge clipboard", async () => {
    const feature = {
      id: "local_service",
      title: "本地服务",
      description: "主窗口打开时自动启动，关闭时自动停止。",
      enabled: false,
      status: "stopped",
      api_key: "flk_test_key",
      can_rotate_key: true,
    };
    const harness = createHarness((request) => {
      if (request.capability === "session.get") {
        return envelope(request.request_id, session);
      }
      if (request.capability === "settings.get") {
        return envelope(request.request_id, { features: [feature] });
      }
      if (
        request.capability === "settings.set_feature_enabled" ||
        request.capability === "settings.rotate_feature_key"
      ) {
        return envelope(request.request_id, { ok: true, feature_id: "local_service" });
      }
      return envelope(request.request_id, {});
    });
    const copyText = vi.fn(async () => undefined);
    const openExternalURL = vi.fn(async (_url: string) => undefined);
    const client = new WailsWorkbenchClient({
      bridge: { ...harness.bridge, copyText, openExternalURL },
    });

    await client.session();
    expect(await client.settings()).toEqual({ features: [feature] });
    expect(
      await client.setFeatureEnabled({ feature_id: "local_service", enabled: true }),
    ).toEqual({ ok: true, feature_id: "local_service" });
    expect(await client.rotateFeatureKey({ feature_id: "local_service" })).toEqual({
      ok: true,
      feature_id: "local_service",
    });
    await client.copyText("flk_test_key");
    await client.openExternalURL("https://example.com/docs");

    const settingsRequest = harness.requests.find(
      (request) => request.capability === "settings.get",
    );
    expect(settingsRequest?.input).toEqual({});
    const toggleRequest = harness.requests.find(
      (request) => request.capability === "settings.set_feature_enabled",
    );
    expect(toggleRequest?.input).toEqual({ feature_id: "local_service", enabled: true });
    expect(toggleRequest?.idempotency_key).toBeUndefined();
    expect(copyText).toHaveBeenCalledWith("flk_test_key");
    expect(openExternalURL).toHaveBeenCalledWith("https://example.com/docs");
  });

  it("restores ready state when an AbortSignal cancels during retry backoff", async () => {
    let listRequests = 0;
    const harness = createHarness((request) => {
      if (request.capability === "session.get") {
        return envelope(request.request_id, session);
      }
      if (request.capability === "todo.list") {
        listRequests += 1;
        if (listRequests === 1) {
          throw new Error("bridge connection dropped");
        }
        return envelope(request.request_id, {
          items: [],
          next_cursor: null,
          has_more: false,
        });
      }
      return envelope(request.request_id, {});
    });
    const client = new WailsWorkbenchClient({
      bridge: harness.bridge,
      maxAttempts: 3,
      retryDelayMs: 1000,
    });
    await client.session();

    const controller = new AbortController();
    const pending = client.listTodos({}, { signal: controller.signal });
    await vi.waitFor(() => expect(client.connectionState.status).toBe("reconnecting"));
    controller.abort();

    await expect(pending).rejects.toMatchObject({ code: "cancelled" });
    expect(client.connectionState.status).toBe("ready");
    expect(listRequests).toBe(1);
  });
  it("routes model catalog sync and verification capabilities", async () => {
    const harness = createHarness((request) => {
      if (request.capability === "session.get") {
        return envelope(request.request_id, session);
      }
      if (request.capability === "model.connection.sync_catalog") {
        return envelope(request.request_id, {
              connection_id: "connection_1",
          models: [{ id: "MiniMax-M3", name: "MiniMax M3" }],
          synced_at_ms: 1,
          revision: 1,
        });
      }
      if (request.capability === "model.binding.verify") {
        return envelope(request.request_id, {
          connection: { id: "connection_1" },
          binding: { id: "binding_1" },
          run: { id: "verify_1", status: "verified", checks: [] },
        });
      }
      return envelope(request.request_id, {});
    });
    const client = new WailsWorkbenchClient({ bridge: harness.bridge });
    await client.session();

    await client.syncModelCatalog({ connection_id: "connection_1" });
    await client.verifyModelBinding({
      connection_id: "connection_1",
      model_binding_id: "binding_1",
    });

    const syncRequest = harness.requests.find(
      (request) => request.capability === "model.connection.sync_catalog",
    );
    expect(syncRequest?.input).toEqual({ connection_id: "connection_1" });
    const verifyRequest = harness.requests.find(
      (request) => request.capability === "model.binding.verify",
    );
    expect(verifyRequest?.input).toEqual({
      connection_id: "connection_1",
      model_binding_id: "binding_1",
    });
  });
});
