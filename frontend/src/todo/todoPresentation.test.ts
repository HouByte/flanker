import { describe, expect, it } from "vitest";
import type { Todo } from "../workbench/client";
import {
  activityActorLabel,
  buildUpdateTodoInput,
  draftFromTodo,
  epochDayFromParts,
  epochDayForTimestamp,
  dateInputFromEpochDay,
  datetimeInputFromMs,
  formatActivityTimestamp,
  formatDateTime,
  formatDueSummary,
  formatEpochDay,
  formatReminderSummary,
  formatSourceSummary,
  groupTodos,
  isWebsiteLink,
  normalizeWebsiteURL,
  websiteLinkLabel,
  isDraftDirty,
  tagNameLengthError,
  MAX_TAG_NAME_LENGTH,
  msFromDatetimeInput,
  normalizeTagName,
  parseQuickCreateText,
  sameStringSet,
} from "./todoPresentation";

function makeTodo(overrides: Partial<Todo>): Todo {
  return {
    id: "todo_1",
    owner_user_id: null,
    title: "Todo",
    note: null,
    next_action: null,
    acceptance_criteria: null,
    status: "open",
    status_label_id: null,
    status_label: "未开始",
    status_reason: null,
    priority: null,
    due_kind: "none",
    due_day: null,
    due_at_ms: null,
    remind_at_ms: null,
    source_type: "manual",
    source_id: null,
    created_by_type: "user",
    created_by_id: "user_1",
    revision: 1,
    created_at_ms: Date.UTC(2026, 11, 20, 0, 0, 0),
    updated_at_ms: Date.UTC(2026, 11, 20, 0, 0, 0),
    closed_at_ms: null,
    deleted_at_ms: null,
    tags: [],
    ...overrides,
  } as Todo;
}

describe("Todo presentation helpers", () => {
  it("limits normalized tag names to the shared maximum length", () => {
    const atLimit = "标".repeat(MAX_TAG_NAME_LENGTH);
    const overLimit = `${atLimit}签`;
    expect(normalizeTagName(atLimit)).toEqual({ name: atLimit, key: atLimit });
    expect(normalizeTagName(overLimit)).toBeNull();
    expect(tagNameLengthError(overLimit)).toBe(
      `标签名称最多 ${MAX_TAG_NAME_LENGTH} 个字符`,
    );
  });

  it("parses quick-create hashtags with NFKC, punctuation removal, and case-folded dedupe", () => {
    expect(parseQuickCreateText("  ＃设计  Release  #Work #work  #设计， ")).toEqual({
      title: "Release",
      tagNames: ["设计", "Work"],
    });
    expect(parseQuickCreateText("#only-tag")).toEqual({ title: "", tagNames: ["only-tag"] });
    expect(parseQuickCreateText("Title #")).toEqual({ title: "Title #", tagNames: [] });
  });


  it("shows MCP client names instead of legacy grant fingerprints", () => {
    const fingerprint = "3b757fd1818b5821268627e690ac740d344629238378abfa8f68ed436be6534e";
    expect(
      formatSourceSummary(
        makeTodo({
          source_type: "mcp",
          source_id: `mcp_client:Codex:${fingerprint}`,
        }),
      ),
    ).toBe("MCP · Codex");
    expect(formatSourceSummary(makeTodo({ source_type: "mcp", source_id: fingerprint }))).toBe("MCP");
    expect(activityActorLabel("mcp_client", `mcp_client:Claude Code:${fingerprint}`)).toBe(
      "MCP 客户端 · Claude Code",
    );
    expect(activityActorLabel("mcp_client", fingerprint)).toBe("MCP 客户端");
  });

  it("normalizes website links and derives readable link text", () => {
    expect(normalizeWebsiteURL("example.com/docs?q=1")).toBe("https://example.com/docs?q=1");
    expect(normalizeWebsiteURL("http://localhost:3000/todo")).toBe("http://localhost:3000/todo");
    expect(normalizeWebsiteURL("javascript:alert(1)")).toBeNull();
    expect(normalizeWebsiteURL("ftp://example.com/file")).toBeNull();
    expect(normalizeWebsiteURL("https://user:secret@example.com")).toBeNull();
    const link = {
      id: "link_1",
      todo_id: "todo_1",
      relation: "related",
      target_type: "url",
      target_id: "https://example.com/docs?q=1",
      target_revision: null,
      label_snapshot: null,
      created_by_type: "user",
      created_by_id: "user_1",
      created_at_ms: 1,
    };
    expect(isWebsiteLink(link)).toBe(true);
    expect(websiteLinkLabel(link)).toBe("example.com/docs?q=1");
    expect(websiteLinkLabel({ ...link, label_snapshot: "接口文档" })).toBe("接口文档");
  });

  it("groups Todos deterministically in the configured timezone", () => {
    const nowMs = Date.UTC(2026, 11, 22, 0, 0, 0);
    const today = epochDayFromParts(2026, 12, 22);
    const items = [
      makeTodo({ id: "overdue", due_kind: "date", due_day: today - 1 }),
      makeTodo({
        id: "today-datetime",
        due_kind: "datetime",
        due_at_ms: Date.UTC(2026, 11, 21, 17, 0, 0),
      }),
      makeTodo({ id: "upcoming", due_kind: "date", due_day: today + 2 }),
      makeTodo({ id: "waiting", status: "waiting", due_kind: "date", due_day: today - 5 }),
      makeTodo({ id: "blocked", status: "blocked" }),
      makeTodo({ id: "unscheduled" }),
      makeTodo({ id: "done", status: "done", closed_at_ms: nowMs }),
      makeTodo({ id: "canceled", status: "canceled", closed_at_ms: nowMs }),
    ];

    expect(epochDayForTimestamp(Date.UTC(2026, 11, 21, 17, 0, 0), "Asia/Shanghai")).toBe(today);
    expect(epochDayForTimestamp(Date.UTC(2026, 11, 21, 17, 0, 0), "UTC")).toBe(today - 1);

    const groups = groupTodos(items, nowMs, "Asia/Shanghai");
    expect(groups.map((group) => [group.id, group.label, group.items.map((item) => item.id)])).toEqual([
      ["overdue", "已逾期", ["overdue"]],
      ["today", "今天", ["today-datetime"]],
      ["upcoming", "接下来", ["upcoming"]],
      ["waiting", "等待与阻塞", ["waiting", "blocked"]],
      ["unscheduled", "未排期", ["unscheduled"]],
      ["completed", "已完成", ["done", "canceled"]],
    ]);
    expect(groups.find((group) => group.id === "completed")?.collapsible).toBe(true);
  });

  it("converts datetime-local values using the supplied timezone", () => {
    const utc = msFromDatetimeInput("2026-12-22T17:30", "Asia/Shanghai");
    expect(utc).toBe(Date.UTC(2026, 11, 22, 9, 30));
    expect(formatDateTime(utc as number, "Asia/Shanghai")).toBe("12 月 22 日 17:30");
    expect(msFromDatetimeInput("2026-02-30T17:30", "Asia/Shanghai")).toBeNull();
  });

  it("builds only changed update fields and preserves a pending draft on reconcile", () => {
    const base = makeTodo({
      title: "Original",
      priority: "P2",
      due_kind: "date",
      due_day: epochDayFromParts(2026, 12, 24),
      tags: [
        {
          id: "tag_1",
          name: "Design",
          normalized_key: "design",
          category: null,
          value: "Design",
          color: "#3F7FD9",
          revision: 1,
          created_at_ms: 1,
          updated_at_ms: 1,
        },
      ],
    });
    const draft = {
      ...draftFromTodo(base, "Asia/Shanghai"),
      title: "Updated",
      priority: "P1" as const,
      dueKind: "datetime" as const,
      dueDateTime: "2026-12-24T09:00",
      tagIds: ["tag_1", "tag_2"],
    };
    expect(isDraftDirty(draft, base, "Asia/Shanghai")).toBe(true);
    const input = buildUpdateTodoInput("todo_1", 3, draft, base, "Asia/Shanghai");
    expect(input).toMatchObject({
      todo_id: "todo_1",
      expected_revision: 3,
      title: "Updated",
      priority: "P1",
      due_kind: "datetime",
      due_day: null,
      due_at_ms: Date.UTC(2026, 11, 24, 1, 0),
    });
    expect(input).not.toHaveProperty("note");
    expect(sameStringSet(["a", "b"], ["b", "a"])).toBe(true);
  });

  it("handles out-of-range calendar values without throwing", () => {
    const badMs = 1e18;
    const badTodo = makeTodo({
      due_kind: "datetime",
      due_at_ms: badMs,
      remind_at_ms: badMs,
    });

    expect(formatDateTime(badMs, "Asia/Shanghai")).toBe("时间无效");
    expect(formatDueSummary(badTodo, "Asia/Shanghai")).toBe("时间无效");
    expect(formatReminderSummary(badMs, "Asia/Shanghai")).toBe("时间无效");
    expect(formatActivityTimestamp(badMs, Date.UTC(2026, 11, 22), "Asia/Shanghai")).toBe(
      "时间无效",
    );
    expect(formatEpochDay(1e18)).toBe("日期无效");
    expect(datetimeInputFromMs(badMs, "Asia/Shanghai")).toBe("");
    expect(dateInputFromEpochDay(1e18)).toBe("");

    const draft = draftFromTodo(badTodo, "Asia/Shanghai");
    expect(draft.dueDateTime).toBe("");
    expect(draft.remindAt).toBe("");
    expect(isDraftDirty(draft, badTodo, "Asia/Shanghai")).toBe(false);

    const groups = groupTodos([badTodo], Date.UTC(2026, 11, 22), "Asia/Shanghai");
    expect(groups.find((group) => group.id === "unscheduled")?.items.map((item) => item.id)).toEqual([
      "todo_1",
    ]);
  });
});
