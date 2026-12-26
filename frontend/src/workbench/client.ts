import type { WorkbenchError } from "./errors";
import type { EventBatch } from "./events";

export interface AppInfo {
  name: string;
  version: string;
}

export type DesktopCommand =
  | { type: "open-settings"; category?: string }
  | { type: "open-todos" }
  | { type: "open-todo"; todoId: string };

export type TodoStatus = "open" | "doing" | "waiting" | "blocked" | "done" | "canceled";
export type TodoPriority = "P0" | "P1" | "P2" | "P3";
export type DueKind = "none" | "date" | "datetime";
export type SourceType = "manual" | "conversation" | "agent" | "routine" | "mcp" | "import";

export interface WorkspaceSummary {
  id: string;
  name: string;
  slug: string;
  status: "active" | "disabled";
  default_timezone: string;
}

export interface UserSummary {
  id: string;
  display_name: string;
  locale: string;
  timezone: string | null;
}

export interface Session {
  workspace: WorkspaceSummary;
  user: UserSummary;
  role: string;
  scopes: string[];
}

export interface CapabilityDescriptor {
  name: string;
  title: string;
  description: string;
  input_schema: Record<string, unknown>;
  output_schema: Record<string, unknown>;
  required_scope: string;
  approval_required: boolean;
  idempotency: "none" | "optional" | "required";
  idempotency_required: boolean;
  emitted_events: string[];
  mutating: boolean;
  workspace_scoped: boolean;
  allowed_actors?: string[];
}

export interface Tag {
  id: string;
  workspace_id: string;
  name: string;
  normalized_key: string;
  category: string | null;
  value: string;
  color: string;
  revision: number;
  created_at_ms: number;
  updated_at_ms: number;
}

export interface StatusLabel {
  id: string;
  workspace_id: string;
  name: string;
  normalized_key: string;
  bucket: TodoStatus;
  revision: number;
  created_at_ms: number;
  updated_at_ms: number;
  archived_at_ms: number | null;
}

export interface TodoLink {
  id: string;
  workspace_id: string;
  todo_id: string;
  relation: string;
  target_type: string;
  target_id: string;
  target_revision: number | null;
  label_snapshot: string | null;
  created_by_type: string;
  created_by_id: string;
  created_at_ms: number;
}

export interface Todo {
  id: string;
  workspace_id: string;
  owner_user_id: string | null;
  title: string;
  note: string | null;
  next_action: string | null;
  acceptance_criteria: string | null;
  status: TodoStatus;
  status_label_id: string | null;
  status_label: string;
  status_reason: string | null;
  priority: TodoPriority | null;
  due_kind: DueKind;
  due_day: number | null;
  due_at_ms: number | null;
  remind_at_ms: number | null;
  source_type: SourceType;
  source_id: string | null;
  created_by_type: string;
  created_by_id: string;
  revision: number;
  created_at_ms: number;
  updated_at_ms: number;
  closed_at_ms: number | null;
  deleted_at_ms: number | null;
  tags: Tag[];
  links?: TodoLink[];
}

export interface TodoDetail extends Todo {}

export interface TodoActivity {
  id: string;
  workspace_id: string;
  todo_id: string;
  kind: string;
  actor_type: string;
  actor_id: string;
  body: string | null;
  data: unknown;
  created_at_ms: number;
}

export interface TodoPage {
  items: Todo[];
  next_cursor: string | null;
  has_more: boolean;
}

export interface LinkResult {
  todo: Todo;
  link: TodoLink;
}

export interface UnlinkResult {
  todo: Todo;
  removed_link_id: string;
}

export interface DeleteTodoResult {
  id: string;
  deleted: boolean;
  revision: number;
}

export interface DeleteTagResult {
  tag_id: string;
  deleted: boolean;
}

export interface MergeTagsResult {
  target: Tag;
  merged_source_ids: string[];
  affected_todo_ids: string[];
}

export interface RequestOptions {
  signal?: AbortSignal;
  idempotencyKey?: string;
}

export type IdempotentRequestOptions = RequestOptions & {
  idempotencyKey: string;
};

export interface ListTodosInput {
  statuses?: TodoStatus[];
  owner_user_id?: string | null;
  owner_unassigned?: boolean;
  source_types?: SourceType[];
  source_id?: string;
  due_kind?: DueKind;
  due_day_from?: number;
  due_day_to?: number;
  due_at_from_ms?: number;
  due_at_to_ms?: number;
  tags_all?: string[];
  tags_any?: string[];
  tags_none?: string[];
  q?: string;
  sort?: string;
  limit?: number;
  cursor?: string;
}

export interface GetTodoInput {
  todo_id: string;
  include_links?: boolean;
}

export interface CreateTodoInput {
  title: string;
  note?: string | null;
  next_action?: string | null;
  acceptance_criteria?: string | null;
  status?: Exclude<TodoStatus, "done" | "canceled">;
  status_label_id?: string | null;
  status_reason?: string | null;
  priority?: TodoPriority;
  due_kind?: DueKind;
  due_day?: number;
  due_at_ms?: number;
  remind_at_ms?: number;
  owner_user_id?: string;
  tag_names?: string[];
  source_type?: SourceType;
  source_id?: string;
}

export interface UpdateTodoInput {
  todo_id: string;
  expected_revision: number;
  title?: string;
  note?: string | null;
  next_action?: string | null;
  acceptance_criteria?: string | null;
  status?: TodoStatus;
  status_label_id?: string | null;
  status_reason?: string | null;
  priority?: TodoPriority | null;
  due_kind?: DueKind;
  due_day?: number | null;
  due_at_ms?: number | null;
  remind_at_ms?: number | null;
  owner_user_id?: string | null;
}

export interface RevisionActionInput {
  todo_id: string;
  expected_revision: number;
}

export interface LinkTodoInput {
  todo_id: string;
  expected_revision: number;
  relation: string;
  target_type: string;
  target_id: string;
  target_revision?: number | null;
  label_snapshot?: string | null;
}

export interface UnlinkTodoInput {
  todo_id: string;
  link_id: string;
  expected_revision: number;
}

export interface TodoIDInput {
  todo_id: string;
}

export interface ListTodoActivitiesInput {
  todo_id: string;
  limit?: number;
}

export interface AddActivityInput {
  todo_id: string;
  expected_revision: number;
  body: string;
}

export interface SearchTagsInput {
  q?: string;
  limit?: number;
}

export interface TagList {
  items: Tag[];
  revision: number;
}

export interface ReorderTagsInput {
  tag_ids: string[];
  expected_revision: number;
}

export interface ReplaceTodoTagsInput {
  todo_id: string;
  expected_revision: number;
  tag_ids: string[];
}

export interface CreateTagInput {
  name: string;
}

export interface RenameTagInput {
  tag_id: string;
  expected_revision: number;
  name: string;
}

export interface MergeTagsInput {
  source_ids: string[];
  source_revisions: Record<string, number>;
  target_id?: string;
  target_revision?: number;
  target_name?: string;
}

export interface DeleteTagInput {
  tag_id: string;
  expected_revision: number;
}

export interface SetTagColorInput {
  tag_id: string;
  expected_revision: number;
  color: string;
}

export interface CreateStatusLabelInput {
  name: string;
  bucket: TodoStatus;
}

export interface RenameStatusLabelInput {
  status_label_id: string;
  expected_revision: number;
  name: string;
}

export interface ArchiveStatusLabelInput {
  status_label_id: string;
  expected_revision: number;
}

export interface ArchiveStatusLabelResult {
  status_label_id: string;
  archived: boolean;
}

export type SettingsFeatureStatus = "stopped" | "running" | "error";

export interface SettingsFeature {
  id: string;
  title: string;
  description: string;
  enabled: boolean;
  status: SettingsFeatureStatus;
  endpoint?: string;
  api_key?: string;
  can_rotate_key: boolean;
  error?: string;
}

export interface SettingsSnapshot {
  features: SettingsFeature[];
}

export interface SetFeatureEnabledInput {
  feature_id: string;
  enabled: boolean;
}

export interface RotateFeatureKeyInput {
  feature_id: string;
}

export interface SettingsCommandResult {
  ok: boolean;
  feature_id: string;
}

export type ConnectionState =
  | { status: "connecting" }
  | { status: "ready"; session: Session }
  | { status: "reconnecting"; attempt: number }
  | { status: "offline"; error: WorkbenchError };

export interface WorkbenchClient {
  readonly connectionState: ConnectionState;

  info(): Promise<AppInfo>;
  subscribeDesktopCommand?(listener: (command: DesktopCommand) => void): () => void;
  session(): Promise<Session>;
  capabilities(): Promise<CapabilityDescriptor[]>;
  reconnect(): Promise<Session>;
  settings(): Promise<SettingsSnapshot>;
  setFeatureEnabled(input: SetFeatureEnabledInput): Promise<SettingsCommandResult>;
  rotateFeatureKey(input: RotateFeatureKeyInput): Promise<SettingsCommandResult>;
  copyText(text: string): Promise<void>;
  openExternalURL(url: string): Promise<void>;

  subscribe(listener: (batch: EventBatch) => void): () => void;
  subscribeConnection(listener: (state: ConnectionState) => void): () => void;

  listTodos(input?: ListTodosInput, options?: RequestOptions): Promise<TodoPage>;
  getTodo(input: GetTodoInput, options?: RequestOptions): Promise<TodoDetail>;
  createTodo(input: CreateTodoInput, options: IdempotentRequestOptions): Promise<Todo>;
  updateTodo(input: UpdateTodoInput, options?: RequestOptions): Promise<Todo>;
  completeTodo(input: RevisionActionInput, options?: RequestOptions): Promise<Todo>;
  reopenTodo(input: RevisionActionInput, options?: RequestOptions): Promise<Todo>;
  deleteTodo(input: RevisionActionInput, options?: RequestOptions): Promise<DeleteTodoResult>;
  linkTodo(input: LinkTodoInput, options: IdempotentRequestOptions): Promise<LinkResult>;
  unlinkTodo(input: UnlinkTodoInput, options?: RequestOptions): Promise<UnlinkResult>;
  listTodoLinks(input: TodoIDInput, options?: RequestOptions): Promise<TodoLink[]>;
  listTodoActivities(input: ListTodoActivitiesInput, options?: RequestOptions): Promise<TodoActivity[]>;
  addTodoActivity(input: AddActivityInput, options: IdempotentRequestOptions): Promise<Todo>;
  listTags(input?: SearchTagsInput, options?: RequestOptions): Promise<TagList>;
  searchTags(input?: SearchTagsInput, options?: RequestOptions): Promise<Tag[]>;
  reorderTags(input: ReorderTagsInput, options?: RequestOptions): Promise<TagList>;
  replaceTodoTags(input: ReplaceTodoTagsInput, options?: RequestOptions): Promise<Todo>;
  createTag(input: CreateTagInput, options?: RequestOptions): Promise<Tag>;
  renameTag(input: RenameTagInput, options?: RequestOptions): Promise<Tag>;
  mergeTags(input: MergeTagsInput, options?: RequestOptions): Promise<MergeTagsResult>;
  deleteTag(input: DeleteTagInput, options?: RequestOptions): Promise<DeleteTagResult>;
  setTagColor(input: SetTagColorInput, options?: RequestOptions): Promise<Tag>;
  listStatusLabels(options?: RequestOptions): Promise<StatusLabel[]>;
  createStatusLabel(input: CreateStatusLabelInput, options?: RequestOptions): Promise<StatusLabel>;
  renameStatusLabel(input: RenameStatusLabelInput, options?: RequestOptions): Promise<StatusLabel>;
  archiveStatusLabel(
    input: ArchiveStatusLabelInput,
    options?: RequestOptions,
  ): Promise<ArchiveStatusLabelResult>;
}
