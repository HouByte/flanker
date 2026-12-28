import type {
  DueKind,
  Tag,
  Todo,
  TodoActivity,
  TodoPriority,
  TodoStatus,
  TodoLink,
  TodoDetail,
  UpdateTodoInput,
} from "../workbench/client";

export const TODO_GROUP_ORDER = [
  "overdue",
  "today",
  "upcoming",
  "waiting",
  "unscheduled",
  "completed",
] as const;

export type TodoGroupId = (typeof TODO_GROUP_ORDER)[number];
export type TodoFilterMode = "all" | "any";

export interface TodoGroup {
  id: TodoGroupId;
  label: string;
  items: Todo[];
  collapsible: boolean;
}

export interface TodoDraft {
  title: string;
  status: TodoStatus;
  statusLabelId: string | null;
  priority: TodoPriority | "";
  dueKind: DueKind;
  dueDate: string;
  dueDateTime: string;
  remindAt: string;
  nextAction: string;
  acceptanceCriteria: string;
  note: string;
  tagIds: string[];
}

export interface ParsedQuickCreate {
  title: string;
  tagNames: string[];
}

const GROUP_LABELS: Record<TodoGroupId, string> = {
  overdue: "已逾期",
  today: "今天",
  upcoming: "接下来",
  waiting: "等待与阻塞",
  unscheduled: "未排期",
  completed: "已完成",
};

const STATUS_LABELS: Record<TodoStatus, string> = {
  open: "未开始",
  doing: "进行中",
  waiting: "等待",
  blocked: "阻塞",
  done: "已完成",
  canceled: "已取消",
};

const PRIORITY_LABELS: Record<TodoPriority, string> = {
  P0: "P0 · 紧急",
  P1: "P1 · 高",
  P2: "P2 · 普通",
  P3: "P3 · 低",
};

const DUE_KIND_LABELS: Record<DueKind, string> = {
  none: "不设置",
  date: "日期",
  datetime: "日期与时间",
};

const SOURCE_LABELS: Record<string, string> = {
  manual: "手动记录",
  conversation: "对话",
  agent: "Agent",
  routine: "例程",
  mcp: "MCP",
  import: "导入",
};

const ACTIVITY_KIND_LABELS: Record<string, string> = {
  created: "创建待办",
  updated: "更新待办",
  status_changed: "变更状态",
  tags_changed: "更新标签",
  completed: "完成待办",
  reopened: "重新打开",
  deleted: "删除待办",
  comment: "添加评论",
  link_added: "添加关联",
  link_removed: "移除关联",
};

const ACTOR_LABELS: Record<string, string> = {
  user: "用户",
  system: "系统",
  mcp_client: "MCP 客户端",
  agent: "Agent",
  routine: "例程",
};

const MCP_CLIENT_ID_PREFIX = "mcp_client:";
const LEGACY_FINGERPRINT_PATTERN = /^[0-9a-f]{64}$/i;

function mcpClientLabel(identity: string | null): string | null {
  if (!identity) {
    return null;
  }
  if (identity.startsWith(MCP_CLIENT_ID_PREFIX)) {
    const rest = identity.slice(MCP_CLIENT_ID_PREFIX.length);
    const separator = rest.lastIndexOf(":");
    if (separator <= 0) {
      return null;
    }
    const label = rest.slice(0, separator).trim();
    return label || null;
  }
  if (LEGACY_FINGERPRINT_PATTERN.test(identity)) {
    return null;
  }
  return identity.trim() || null;
}

const INVALID_TIME_LABEL = "时间无效";
const INVALID_DATE_LABEL = "日期无效";
const formatterCache = new Map<string, Intl.DateTimeFormat>();

function dateTimeFormatter(timeZone: string): Intl.DateTimeFormat {
  const cached = formatterCache.get(timeZone);
  if (cached) {
    return cached;
  }
  const formatter = new Intl.DateTimeFormat("en-US", {
    timeZone,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hourCycle: "h23",
  });
  formatterCache.set(timeZone, formatter);
  return formatter;
}

export function resolveTimeZone(preferred?: string | null, fallback?: string | null): string {
  const candidates = [preferred, fallback, Intl.DateTimeFormat().resolvedOptions().timeZone, "UTC"];
  for (const candidate of candidates) {
    if (!candidate) {
      continue;
    }
    try {
      dateTimeFormatter(candidate);
      return candidate;
    } catch {
      continue;
    }
  }
  return "UTC";
}

interface ZonedParts {
  year: number;
  month: number;
  day: number;
  hour: number;
  minute: number;
  second: number;
}

function zonedParts(timestampMs: number, timeZone: string): ZonedParts | null {
  if (!Number.isFinite(timestampMs)) {
    return null;
  }
  const date = new Date(timestampMs);
  if (Number.isNaN(date.getTime())) {
    return null;
  }
  let parts: Intl.DateTimeFormatPart[];
  try {
    parts = dateTimeFormatter(timeZone).formatToParts(date);
  } catch {
    return null;
  }
  const values: Record<string, number> = {};
  for (const part of parts) {
    if (part.type !== "literal" && /^\d+$/.test(part.value)) {
      values[part.type] = Number(part.value);
    }
  }
  return {
    year: values.year ?? 1970,
    month: values.month ?? 1,
    day: values.day ?? 1,
    hour: values.hour ?? 0,
    minute: values.minute ?? 0,
    second: values.second ?? 0,
  };
}

function renderableParts(parts: ZonedParts | null): parts is ZonedParts {
  return parts !== null && parts.year >= 1 && parts.year <= 9999;
}

function epochDayDate(epochDay: number): Date | null {
  if (!Number.isFinite(epochDay)) {
    return null;
  }
  const date = new Date(epochDay * 86_400_000);
  if (Number.isNaN(date.getTime())) {
    return null;
  }
  const year = date.getUTCFullYear();
  if (year < 1 || year > 9999) {
    return null;
  }
  return date;
}

function pad2(value: number): string {
  return String(value).padStart(2, "0");
}

export function epochDayFromParts(year: number, month: number, day: number): number {
  return Math.floor(Date.UTC(year, month - 1, day) / 86_400_000);
}

export function epochDayForTimestamp(timestampMs: number, timeZone: string): number | null {
  const parts = zonedParts(timestampMs, timeZone);
  if (!renderableParts(parts)) {
    return null;
  }
  return epochDayFromParts(parts.year, parts.month, parts.day);
}

export function epochDayFromDateInput(value: string): number | null {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value);
  if (!match) {
    return null;
  }
  const year = Number(match[1]);
  const month = Number(match[2]);
  const day = Number(match[3]);
  const check = new Date(Date.UTC(year, month - 1, day));
  if (
    check.getUTCFullYear() !== year ||
    check.getUTCMonth() !== month - 1 ||
    check.getUTCDate() !== day
  ) {
    return null;
  }
  return epochDayFromParts(year, month, day);
}

export function dateInputFromEpochDay(epochDay: number): string {
  const date = epochDayDate(epochDay);
  if (!date) {
    return "";
  }
  return `${date.getUTCFullYear()}-${pad2(date.getUTCMonth() + 1)}-${pad2(date.getUTCDate())}`;
}

export function datetimeInputFromMs(timestampMs: number, timeZone: string): string {
  const parts = zonedParts(timestampMs, timeZone);
  if (!renderableParts(parts)) {
    return "";
  }
  return `${parts.year}-${pad2(parts.month)}-${pad2(parts.day)}T${pad2(parts.hour)}:${pad2(parts.minute)}`;
}

export function msFromDatetimeInput(value: string, timeZone: string): number | null {
  const match = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})(?::(\d{2}))?$/.exec(value);
  if (!match) {
    return null;
  }
  const year = Number(match[1]);
  const month = Number(match[2]);
  const day = Number(match[3]);
  const hour = Number(match[4]);
  const minute = Number(match[5]);
  const second = Number(match[6] ?? "0");
  const check = new Date(Date.UTC(year, month - 1, day, hour, minute, second));
  if (
    check.getUTCFullYear() !== year ||
    check.getUTCMonth() !== month - 1 ||
    check.getUTCDate() !== day ||
    check.getUTCHours() !== hour ||
    check.getUTCMinutes() !== minute ||
    check.getUTCSeconds() !== second
  ) {
    return null;
  }
  const targetWallMs = Date.UTC(year, month - 1, day, hour, minute, second);
  let candidate = targetWallMs;
  for (let attempt = 0; attempt < 3; attempt += 1) {
    const parts = zonedParts(candidate, timeZone);
    if (!parts) {
      return null;
    }
    const wallAtCandidate = Date.UTC(
      parts.year,
      parts.month - 1,
      parts.day,
      parts.hour,
      parts.minute,
      parts.second,
    );
    const difference = targetWallMs - wallAtCandidate;
    if (difference === 0) {
      break;
    }
    candidate += difference;
  }
  const finalParts = zonedParts(candidate, timeZone);
  if (
    !finalParts ||
    finalParts.year !== year ||
    finalParts.month !== month ||
    finalParts.day !== day ||
    finalParts.hour !== hour ||
    finalParts.minute !== minute
  ) {
    return null;
  }
  return candidate;
}

export const MAX_TAG_NAME_LENGTH = 24;

function canonicalTagName(raw: string): string | null {
  let name = raw.normalize("NFKC").trim().replace(/^#+/u, "");
  if (name.includes("::")) {
    const parts = name.split("::");
    if (parts.length !== 2) {
      return null;
    }
    const category = (parts[0] ?? "").split(/\s+/u).filter(Boolean).join(" ");
    const value = (parts[1] ?? "").split(/\s+/u).filter(Boolean).join(" ");
    if (!category || !value) {
      return null;
    }
    name = `${category}::${value}`;
  } else {
    name = name.split(/\s+/u).filter(Boolean).join(" ");
  }
  return name || null;
}

export function tagNameLengthError(raw: string): string | null {
  const name = canonicalTagName(raw);
  if (name && Array.from(name).length > MAX_TAG_NAME_LENGTH) {
    return `标签名称最多 ${MAX_TAG_NAME_LENGTH} 个字符`;
  }
  return null;
}

export function normalizeTagName(raw: string): { name: string; key: string } | null {
  const name = canonicalTagName(raw);
  if (!name || Array.from(name).length > MAX_TAG_NAME_LENGTH) {
    return null;
  }
  return { name, key: name.toLocaleLowerCase() };
}

export function parseQuickCreateText(raw: string): ParsedQuickCreate {
  const tokens = raw.normalize("NFKC").trim().split(/\s+/u).filter(Boolean);
  const titleTokens: string[] = [];
  const tagNames: string[] = [];
  const seen = new Set<string>();
  for (const token of tokens) {
    if (!token.startsWith("#")) {
      titleTokens.push(token);
      continue;
    }
    const candidate = token
      .replace(/^#+/u, "")
      .replace(/[,.;:!?，。；：！？、)）\]】]+$/u, "");
    const normalized = normalizeTagName(candidate);
    if (!normalized) {
      titleTokens.push(token);
      continue;
    }
    if (!seen.has(normalized.key)) {
      seen.add(normalized.key);
      tagNames.push(normalized.name);
    }
  }
  return { title: titleTokens.join(" "), tagNames };
}

function formatMonthDay(month: number, day: number): string {
  return `${month} 月 ${day} 日`;
}

function formatTime(parts: { hour: number; minute: number }): string {
  return `${pad2(parts.hour)}:${pad2(parts.minute)}`;
}

export function formatDateTime(timestampMs: number, timeZone: string): string {
  const parts = zonedParts(timestampMs, timeZone);
  if (!renderableParts(parts)) {
    return INVALID_TIME_LABEL;
  }
  return `${formatMonthDay(parts.month, parts.day)} ${formatTime(parts)}`;
}

export function formatEpochDay(epochDay: number): string {
  const date = epochDayDate(epochDay);
  if (!date) {
    return INVALID_DATE_LABEL;
  }
  return formatMonthDay(date.getUTCMonth() + 1, date.getUTCDate());
}

export function formatSyncTimestamp(timestampMs: number, timeZone: string): string {
  const parts = zonedParts(timestampMs, timeZone);
  if (!renderableParts(parts)) {
    return INVALID_TIME_LABEL;
  }
  return `${parts.year} 年 ${formatMonthDay(parts.month, parts.day)} ${formatTime(parts)}`;
}

export function formatActivityTimestamp(
  timestampMs: number,
  nowMs: number,
  timeZone: string,
): string {
  const target = zonedParts(timestampMs, timeZone);
  const now = zonedParts(nowMs, timeZone);
  if (!renderableParts(target) || !renderableParts(now)) {
    return INVALID_TIME_LABEL;
  }
  if (target.year === now.year && target.month === now.month && target.day === now.day) {
    return `今天 ${formatTime(target)}`;
  }
  if (target.year === now.year) {
    return `${formatMonthDay(target.month, target.day)} ${formatTime(target)}`;
  }
  return `${target.year} 年 ${formatMonthDay(target.month, target.day)} ${formatTime(target)}`;
}

export function statusLabel(status: TodoStatus): string {
  return STATUS_LABELS[status];
}

export function priorityLabel(priority: TodoPriority): string {
  return PRIORITY_LABELS[priority];
}

export function dueKindLabel(kind: DueKind): string {
  return DUE_KIND_LABELS[kind];
}

export function sourceTypeLabel(sourceType: string): string {
  return SOURCE_LABELS[sourceType] ?? sourceType;
}

export function activityKindLabel(kind: string): string {
  return ACTIVITY_KIND_LABELS[kind] ?? kind;
}

export function activityActorLabel(actorType: string, actorId: string, userName?: string): string {
  if (actorType === "user" && userName) {
    return userName;
  }
  const label = ACTOR_LABELS[actorType] ?? actorType;
  if (actorType === "mcp_client") {
    const client = mcpClientLabel(actorId);
    return client ? `${label} · ${client}` : label;
  }
  return actorId ? `${label} · ${actorId.slice(-6)}` : label;
}

export function formatDueSummary(todo: Todo, timeZone: string): string | null {
  if (todo.due_kind === "date" && todo.due_day !== null) {
    return formatEpochDay(todo.due_day);
  }
  if (todo.due_kind === "datetime" && todo.due_at_ms !== null) {
    return formatDateTime(todo.due_at_ms, timeZone);
  }
  return null;
}

export function formatReminderSummary(remindAtMs: number | null, timeZone: string): string | null {
  return remindAtMs === null ? null : formatDateTime(remindAtMs, timeZone);
}

export function formatSourceSummary(todo: Todo): string {
  const base = sourceTypeLabel(todo.source_type);
  if (todo.source_type === "mcp") {
    const client = mcpClientLabel(todo.source_id);
    return client ? `${base} · ${client}` : base;
  }
  return todo.source_id ? `${base} · ${todo.source_id}` : base;
}

export function formatLinkTarget(link: TodoLink): string {
  const label = link.label_snapshot?.trim() || link.target_type;
  return `${label} · ${link.target_id}`;
}

export function isWebsiteLink(link: TodoLink): boolean {
  return link.target_type.toLowerCase() === "url";
}

export function websiteLinkURL(link: TodoLink): string | null {
  return isWebsiteLink(link) ? normalizeWebsiteURL(link.target_id) : null;
}

export function normalizeWebsiteURL(raw: string): string | null {
  const value = raw.trim();
  if (!value) {
    return null;
  }
  const explicitScheme = /^([a-z][a-z\d+.-]*):\/\//i.exec(value);
  if (explicitScheme && !["http", "https"].includes(explicitScheme[1]!.toLowerCase())) {
    return null;
  }
  if (/^(javascript|data|file|mailto|tel):/i.test(value)) {
    return null;
  }
  const candidate = explicitScheme ? value : `https://${value}`;
  try {
    const url = new URL(candidate);
    if (url.protocol !== "http:" && url.protocol !== "https:") {
      return null;
    }
    if (!url.hostname || url.username || url.password) {
      return null;
    }
    return url.toString();
  } catch {
    return null;
  }
}

export function websiteLinkLabel(link: TodoLink): string {
  const label = link.label_snapshot?.trim();
  if (label) {
    return label;
  }
  try {
    const url = new URL(link.target_id);
    const path = `${url.pathname === "/" ? "" : url.pathname}${url.search}${url.hash}`;
    return `${url.hostname}${path}`;
  } catch {
    return link.target_id;
  }
}

export function activityDescription(
  activity: TodoActivity,
  userName: string | undefined,
  timeZone: string,
  nowMs: number,
): string {
  const actor = activityActorLabel(activity.actor_type, activity.actor_id, userName);
  const kind = activityKindLabel(activity.kind);
  const time = formatActivityTimestamp(activity.created_at_ms, nowMs, timeZone);
  return `${actor} · ${kind} · ${time}`;
}

export function activityChangedFields(activity: TodoActivity): string[] {
  if (typeof activity.data !== "object" || activity.data === null) {
    return [];
  }
  const changed = (activity.data as Record<string, unknown>).changed_fields;
  if (!Array.isArray(changed)) {
    return [];
  }
  return changed.filter((value): value is string => typeof value === "string");
}

function classifyTodo(todo: Todo, todayDay: number, timeZone: string): TodoGroupId {
  if (todo.status === "done" || todo.status === "canceled") {
    return "completed";
  }
  if (todo.status === "waiting" || todo.status === "blocked") {
    return "waiting";
  }
  if (todo.due_kind === "none") {
    return "unscheduled";
  }
  let dueDay: number | null = null;
  if (todo.due_kind === "date" && todo.due_day !== null && epochDayDate(todo.due_day)) {
    dueDay = todo.due_day;
  } else if (todo.due_kind === "datetime" && todo.due_at_ms !== null) {
    dueDay = epochDayForTimestamp(todo.due_at_ms, timeZone);
  }
  if (dueDay === null) {
    return "unscheduled";
  }
  if (dueDay < todayDay) {
    return "overdue";
  }
  if (dueDay === todayDay) {
    return "today";
  }
  return "upcoming";
}

export function groupTodos(items: Todo[], nowMs: number, timeZone: string): TodoGroup[] {
  const todayDay = epochDayForTimestamp(nowMs, timeZone) ?? 0;
  const grouped = new Map<TodoGroupId, Todo[]>();
  for (const item of items) {
    const group = classifyTodo(item, todayDay, timeZone);
    const bucket = grouped.get(group);
    if (bucket) {
      bucket.push(item);
    } else {
      grouped.set(group, [item]);
    }
  }
  return TODO_GROUP_ORDER.flatMap((id) => {
    const groupItems = grouped.get(id);
    if (!groupItems || groupItems.length === 0) {
      return [];
    }
    return [
      {
        id,
        label: GROUP_LABELS[id],
        items: groupItems,
        collapsible: id === "completed",
      } satisfies TodoGroup,
    ];
  });
}

export function isIncompleteStatus(status: TodoStatus): boolean {
  return status !== "done" && status !== "canceled";
}

export function sameStringSet(left: string[], right: string[]): boolean {
  if (new Set(left).size !== new Set(right).size) {
    return false;
  }
  const sortedLeft = [...new Set(left)].sort();
  const sortedRight = [...new Set(right)].sort();
  return sortedLeft.every((value, index) => value === sortedRight[index]);
}

export function dedupeTodosById(items: Todo[]): Todo[] {
  const seen = new Set<string>();
  const result: Todo[] = [];
  for (const item of items) {
    if (!seen.has(item.id)) {
      seen.add(item.id);
      result.push(item);
    }
  }
  return result;
}

export function draftFromTodo(todo: Todo, timeZone: string): TodoDraft {
  return {
    title: todo.title,
    status: todo.status,
    statusLabelId: todo.status_label_id,
    priority: todo.priority ?? "",
    dueKind: todo.due_kind,
    dueDate:
      todo.due_kind === "date" && todo.due_day !== null ? dateInputFromEpochDay(todo.due_day) : "",
    dueDateTime:
      todo.due_kind === "datetime" && todo.due_at_ms !== null
        ? datetimeInputFromMs(todo.due_at_ms, timeZone)
        : "",
    remindAt: todo.remind_at_ms === null ? "" : datetimeInputFromMs(todo.remind_at_ms, timeZone),
    nextAction: todo.next_action ?? "",
    acceptanceCriteria: todo.acceptance_criteria ?? "",
    note: todo.note ?? "",
    tagIds: todo.tags.map((tag) => tag.id),
  };
}

export function isDraftDirty(draft: TodoDraft, todo: Todo, timeZone: string): boolean {
  const base = draftFromTodo(todo, timeZone);
  return (
    draft.title !== base.title ||
    draft.status !== base.status ||
    draft.statusLabelId !== base.statusLabelId ||
    draft.priority !== base.priority ||
    draft.dueKind !== base.dueKind ||
    draft.dueDate !== base.dueDate ||
    draft.dueDateTime !== base.dueDateTime ||
    draft.remindAt !== base.remindAt ||
    draft.nextAction !== base.nextAction ||
    draft.acceptanceCriteria !== base.acceptanceCriteria ||
    draft.note !== base.note ||
    !sameStringSet(draft.tagIds, base.tagIds)
  );
}

export function buildUpdateTodoInput(
  todoId: string,
  expectedRevision: number,
  draft: TodoDraft,
  baseTodo: Todo,
  timeZone: string,
  options: { forceAll?: boolean } = {},
): UpdateTodoInput | null {
  const forceAll = options.forceAll === true;
  const base = draftFromTodo(baseTodo, timeZone);
  const input: UpdateTodoInput = {
    todo_id: todoId,
    expected_revision: expectedRevision,
  };
  let changed = false;

  if (forceAll || draft.title !== base.title) {
    const title = draft.title.trim();
    if (!title) {
      throw new Error("请填写待办标题");
    }
    input.title = title;
    changed = true;
  }
  if (forceAll || draft.status !== base.status) {
    input.status = draft.status;
    changed = true;
  }
  if (forceAll || draft.statusLabelId !== base.statusLabelId) {
    input.status_label_id = draft.statusLabelId;
    changed = true;
  }
  if (forceAll || draft.priority !== base.priority) {
    input.priority = draft.priority === "" ? null : draft.priority;
    changed = true;
  }
  if (
    forceAll ||
    draft.dueKind !== base.dueKind ||
    draft.dueDate !== base.dueDate ||
    draft.dueDateTime !== base.dueDateTime
  ) {
    if (draft.dueKind === "none") {
      input.due_kind = "none";
      input.due_day = null;
      input.due_at_ms = null;
    } else if (draft.dueKind === "date") {
      const day = epochDayFromDateInput(draft.dueDate);
      if (day === null) {
        throw new Error("请选择有效的到期日期");
      }
      input.due_kind = "date";
      input.due_day = day;
      input.due_at_ms = null;
    } else {
      const atMs = msFromDatetimeInput(draft.dueDateTime, timeZone);
      if (atMs === null) {
        throw new Error("请选择有效的到期时间");
      }
      input.due_kind = "datetime";
      input.due_day = null;
      input.due_at_ms = atMs;
    }
    changed = true;
  }
  if (forceAll || draft.remindAt !== base.remindAt) {
    if (draft.remindAt === "") {
      input.remind_at_ms = null;
    } else {
      const atMs = msFromDatetimeInput(draft.remindAt, timeZone);
      if (atMs === null) {
        throw new Error("请选择有效的提醒时间");
      }
      input.remind_at_ms = atMs;
    }
    changed = true;
  }
  if (forceAll || draft.nextAction !== base.nextAction) {
    input.next_action = draft.nextAction === "" ? null : draft.nextAction;
    changed = true;
  }
  if (forceAll || draft.acceptanceCriteria !== base.acceptanceCriteria) {
    input.acceptance_criteria = draft.acceptanceCriteria === "" ? null : draft.acceptanceCriteria;
    changed = true;
  }
  if (forceAll || draft.note !== base.note) {
    input.note = draft.note === "" ? null : draft.note;
    changed = true;
  }
  return changed ? input : null;
}

export function reconcileDraftAfterSave(
  savedDraft: TodoDraft,
  currentDraft: TodoDraft,
  finalTodo: Todo,
  timeZone: string,
): TodoDraft {
  const serverDraft = draftFromTodo(finalTodo, timeZone);
  return {
    title: currentDraft.title === savedDraft.title ? serverDraft.title : currentDraft.title,
    status: currentDraft.status === savedDraft.status ? serverDraft.status : currentDraft.status,
    statusLabelId:
      currentDraft.statusLabelId === savedDraft.statusLabelId
        ? serverDraft.statusLabelId
        : currentDraft.statusLabelId,
    priority:
      currentDraft.priority === savedDraft.priority ? serverDraft.priority : currentDraft.priority,
    dueKind:
      currentDraft.dueKind === savedDraft.dueKind ? serverDraft.dueKind : currentDraft.dueKind,
    dueDate:
      currentDraft.dueDate === savedDraft.dueDate ? serverDraft.dueDate : currentDraft.dueDate,
    dueDateTime:
      currentDraft.dueDateTime === savedDraft.dueDateTime
        ? serverDraft.dueDateTime
        : currentDraft.dueDateTime,
    remindAt:
      currentDraft.remindAt === savedDraft.remindAt ? serverDraft.remindAt : currentDraft.remindAt,
    nextAction:
      currentDraft.nextAction === savedDraft.nextAction
        ? serverDraft.nextAction
        : currentDraft.nextAction,
    acceptanceCriteria:
      currentDraft.acceptanceCriteria === savedDraft.acceptanceCriteria
        ? serverDraft.acceptanceCriteria
        : currentDraft.acceptanceCriteria,
    note: currentDraft.note === savedDraft.note ? serverDraft.note : currentDraft.note,
    tagIds: sameStringSet(currentDraft.tagIds, savedDraft.tagIds)
      ? serverDraft.tagIds
      : currentDraft.tagIds,
  };
}

export function todoSummary(todo: Todo, timeZone: string): string {
  const parts = [todo.title, todo.status_label || statusLabel(todo.status)];
  if (todo.priority) {
    parts.push(priorityLabel(todo.priority));
  }
  const due = formatDueSummary(todo, timeZone);
  if (due) {
    parts.push(`到期 ${due}`);
  }
  return parts.join(" · ");
}

export function findTag(tags: Tag[], id: string): Tag | undefined {
  return tags.find((tag) => tag.id === id);
}

function tagSnapshot(tag: Tag): string {
  return [
    tag.id,
    tag.name,
    tag.normalized_key,
    tag.category ?? "",
    tag.value,
    tag.color,
    tag.revision,
    tag.created_at_ms,
    tag.updated_at_ms,
  ].join("\u0000");
}

function linkSnapshot(link: TodoLink): string {
  return [
    link.id,
    link.todo_id,
    link.relation,
    link.target_type,
    link.target_id,
    link.target_revision ?? "",
    link.label_snapshot ?? "",
    link.created_by_type,
    link.created_by_id,
    link.created_at_ms,
  ].join("\u0000");
}

export function sameTodoCoreSnapshot(left: TodoDetail, right: TodoDetail): boolean {
  if (
    left.id !== right.id ||
    left.owner_user_id !== right.owner_user_id ||
    left.title !== right.title ||
    left.note !== right.note ||
    left.next_action !== right.next_action ||
    left.acceptance_criteria !== right.acceptance_criteria ||
    left.status !== right.status ||
    left.status_label_id !== right.status_label_id ||
    left.status_label !== right.status_label ||
    left.status_reason !== right.status_reason ||
    left.priority !== right.priority ||
    left.due_kind !== right.due_kind ||
    left.due_day !== right.due_day ||
    left.due_at_ms !== right.due_at_ms ||
    left.remind_at_ms !== right.remind_at_ms ||
    left.source_type !== right.source_type ||
    left.source_id !== right.source_id ||
    left.created_by_type !== right.created_by_type ||
    left.created_by_id !== right.created_by_id ||
    left.revision !== right.revision ||
    left.created_at_ms !== right.created_at_ms ||
    left.updated_at_ms !== right.updated_at_ms ||
    left.closed_at_ms !== right.closed_at_ms ||
    left.deleted_at_ms !== right.deleted_at_ms
  ) {
    return false;
  }
  const leftLinks = (left.links ?? []).map(linkSnapshot).sort();
  const rightLinks = (right.links ?? []).map(linkSnapshot).sort();
  return (
    leftLinks.length === rightLinks.length &&
    leftLinks.every((value, index) => value === rightLinks[index])
  );
}

export function sameTodoDetailSnapshot(left: TodoDetail, right: TodoDetail): boolean {
  if (!sameTodoCoreSnapshot(left, right)) {
    return false;
  }
  const leftTags = left.tags.map(tagSnapshot).sort();
  const rightTags = right.tags.map(tagSnapshot).sort();
  return (
    leftTags.length === rightTags.length &&
    leftTags.every((value, index) => value === rightTags[index])
  );
}
