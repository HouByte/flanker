import type { WorkbenchError } from "./errors";
import type { EventBatch } from "./events";

export interface AppInfo {
  name: string;
  version: string;
}

export interface UpdateFailure {
  code: string;
  message: string;
}

export interface UpdateResult {
  schema_version: number;
  version: string;
  status: "updated" | "failed" | "relaunch_failed";
  previous_version: string;
  error?: UpdateFailure;
  relaunch_error?: UpdateFailure;
}

export type UpdatePhase = "waiting" | "downloading" | "verifying" | "installing";

export type UpdateEvent =
  | {
      event: "update.available" | "update.complete";
      version?: string;
      current_version?: string;
      channel?: string;
    }
  | {
      event: "update.not_available";
      version?: string;
      current_version?: string;
      channel?: string;
    }
  | {
      event: "update.progress";
      phase: UpdatePhase;
      downloaded?: number;
      total?: number;
    }
  | {
      event: "update.ready";
      version?: string;
      release?: string;
      sha256?: string;
    }
  | {
      event: "update.error";
      code?: string;
      message?: string;
    };

export interface UpdateSnapshot {
  state: string;
  version?: string;
  current_version?: string;
  channel?: string;
  phase?: UpdatePhase | string;
  downloaded?: number;
  total?: number;
  error?: UpdateFailure;
  result?: UpdateResult;
}

export type DesktopCommand =
  | { type: "open-settings"; category?: string }
  | { type: "open-todos" }
  | { type: "open-todo"; todoId: string };

export type TodoStatus = "open" | "doing" | "waiting" | "blocked" | "done" | "canceled";
export type TodoPriority = "P0" | "P1" | "P2" | "P3";
export type DueKind = "none" | "date" | "datetime";
export type SourceType = "manual" | "conversation" | "agent" | "routine" | "mcp" | "import";

export interface UserSummary {
  id: string;
  display_name: string;
  locale: string;
  timezone: string | null;
}

export interface Session {
  user: UserSummary;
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
  allowed_actors?: string[];
}

export interface Tag {
  id: string;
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

export type ModelSlotKey = "assistant" | "quick" | "complex" | "translation";

export interface ModelConnection {
  id: string;
  provider_key: string;
  variant_key: string;
  provider_name: string;
  variant_name: string;
  name: string;
  endpoint_url: string;
  has_credential: boolean;
  auth_type: string;
  extra_headers: Record<string, string>;
  enabled: boolean;
  verify_status: string;
  last_verified_at_ms: number | null;
  last_error_code: string | null;
  model_count: number;
  revision: number;
  created_at_ms: number;
  updated_at_ms: number;
}

export interface ModelBinding {
  id: string;
  connection_id: string;
  remote_model_id: string;
  display_name: string;
  alias: string | null;
  native_formats: string[];
  recommended_format: string | null;
  upstream_format: string | null;
  resolved_base_url: string | null;
  capabilities: string[];
  supports_tools: boolean;
  supports_stream: boolean;
  supports_vision: boolean;
  context_window: number;
  max_output_tokens: number;
  verify_status: string;
  last_verified_at_ms: number | null;
  revision: number;
  created_at_ms: number;
  updated_at_ms: number;
}

export interface ModelSlot {
  slot_key: ModelSlotKey;
  label: string;
  connection_id: string | null;
  model_binding_id: string | null;
  display_name: string | null;
  supports_tools: boolean | null;
  verify_status: string | null;
  follows_assistant: boolean;
  revision: number;
  updated_at_ms: number;
}

export interface ModelVerificationCheck {
  stage: string;
  status: string;
  error_code: string | null;
  latency_ms: number;
}

export interface ModelVerificationRun {
  id: string;
  connection_id: string;
  binding_id: string | null;
  upstream_format: string;
  status: string;
  error_code: string | null;
  latency_ms: number;
  checks: ModelVerificationCheck[];
  checked_at_ms: number;
  revision: number;
}

export interface ModelRemoteCatalogModel {
  id: string;
  name: string;
  owned_by?: string;
  family?: string;
  capabilities?: string[];
  available?: boolean;
  supports_tools?: boolean;
  supports_stream?: boolean;
  supports_vision?: boolean;
  context_window?: number;
  max_output_tokens?: number;
}

export interface ModelProviderCatalogCache {
  connection_id: string;
  models: ModelRemoteCatalogModel[];
  synced_at_ms: number;
  revision: number;
}

export interface ModelSettingsSnapshot {
  connections: ModelConnection[];
  bindings: ModelBinding[];
  slots: ModelSlot[];
  verification_runs: ModelVerificationRun[];
  catalog_caches: ModelProviderCatalogCache[];
}

export interface ModelCatalogProtocol {
  id: string;
  label: string;
  endpoint: string;
}

export interface ModelCatalogVariant {
  key: string;
  label: string;
  domain: string;
  endpoint: string;
  protocols: ModelCatalogProtocol[];
}

export interface ModelCatalogModel {
  id: string;
  name: string;
  family: string;
  capabilities: string[];
  native_formats: string[];
  recommended_format: string;
  available?: boolean;
  supports_tools?: boolean;
  supports_stream?: boolean;
  supports_vision?: boolean;
  context_window?: number;
  max_output_tokens?: number;
}

export interface ModelCatalogProvider {
  key: string;
  name: string;
  domain: string;
  group: string;
  mark: string;
  description: string;
  key_required: boolean;
  custom: boolean;
  variants: ModelCatalogVariant[];
  models: ModelCatalogModel[];
}

export interface ModelCatalog {
  groups: string[];
  providers: ModelCatalogProvider[];
}

export interface CreateModelConnectionInput {
  provider_key: string;
  variant_key?: string;
  name?: string;
  endpoint_url?: string;
  api_key?: string;
  auth_type?: string;
  extra_headers?: Record<string, string>;
  enabled?: boolean;
}

export interface UpdateModelConnectionInput {
  connection_id: string;
  expected_revision: number;
  name?: string | null;
  endpoint_url?: string | null;
  api_key?: string | null;
  auth_type?: string | null;
  extra_headers?: Record<string, string> | null;
  enabled?: boolean;
}

export interface RemoveModelConnectionInput {
  connection_id: string;
  expected_revision: number;
}

export interface ModelBindingInput {
  remote_model_id: string;
  display_name?: string;
  alias?: string | null;
  native_formats?: string[];
  recommended_format?: string | null;
  upstream_format?: string | null;
  resolved_base_url?: string | null;
  capabilities?: string[];
}

export interface UpdateModelConnectionModelsInput {
  connection_id: string;
  expected_revision: number;
  models: ModelBindingInput[];
}

export interface SyncModelCatalogInput {
  connection_id: string;
  upstream_format?: string;
}

export interface VerifyModelBindingInput {
  connection_id: string;
  model_binding_id: string;
}

export interface VerifyModelBindingResult {
  connection: ModelConnection;
  binding: ModelBinding;
  run: ModelVerificationRun;
}

export interface SetModelSlotInput {
  slot_key: ModelSlotKey;
  connection_id?: string | null;
  model_binding_id?: string | null;
}

export interface RemoveModelConnectionResult {
  id: string;
  removed: boolean;
}

export type TranslationPhonetic = "none" | "source" | "target" | "both";
export type TranslationPreserve = "markdown" | "code" | "plain";

export interface LexiconLookupInput {
  term: string;
  source_lang: string;
  target_lang: string;
}

export interface LexiconLookupResult {
  found: boolean;
  term: string;
  translation?: string;
  source_lang: string;
  target_lang: string;
  note?: string;
}

export interface TranslateSegment {
  id: string;
  text: string;
}

export interface TranslationGlossaryEntry {
  source: string;
  target: string;
}

export interface TranslateInput {
  segments: TranslateSegment[];
  source_lang: string;
  target_lang: string;
  domain?: string;
  glossary?: TranslationGlossaryEntry[];
  phonetic?: TranslationPhonetic;
  preserve?: TranslationPreserve[];
}

export interface TranslationPhoneticValue {
  scheme: string;
  value: string;
}

export interface TranslationSegmentResult {
  id: string;
  source_text: string;
  translated_text: string;
  target_phonetic?: TranslationPhoneticValue | null;
}

export interface TranslationResult {
  source_lang: string;
  target_lang: string;
  segments: TranslationSegmentResult[];
}

export type AgentRunStatus = "queued" | "running" | "succeeded" | "failed" | "canceled";

export interface AgentRunUsage {
  input_tokens: number;
  output_tokens: number;
  total_tokens: number;
}

export interface AgentRun {
  id: string;
  agent_key: string;
  agent_version: number;
  prompt_version: number;
  status: AgentRunStatus;
  input?: unknown;
  output?: TranslationResult | null;
  error_code?: string | null;
  usage: AgentRunUsage;
  model_binding_id?: string | null;
  created_at_ms: number;
  started_at_ms?: number | null;
  ended_at_ms?: number | null;
  revision: number;
}

export interface AgentRunIDInput {
  run_id: string;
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

export type PortalVisibility = "open" | "local";
export type PortalReasoningEffort = "low" | "medium" | "high";
export type PortalRunStatus = "queued" | "running" | "succeeded" | "failed" | "canceled";

export interface PortalSettings {
  portal_name: string;
  revision: number;
  created_at_ms: number;
  updated_at_ms: number;
}

export interface UpdatePortalSettingsInput {
  portal_name: string;
  expected_revision: number;
}

export interface PortalQuickLink {
  name: string;
  url: string;
}

export interface PortalPublication {
  id: string;
  slug: string;
  portal_name: string;
  portal_desc: string;
  prompt: string;
  prompt_sha256: string;
  knowledge_dirs: string[];
  visibility: PortalVisibility;
  model_binding_id: string;
  reasoning_effort: PortalReasoningEffort;
  quick_links: PortalQuickLink[];
  status: "published";
  revision: number;
  created_at_ms: number;
  updated_at_ms: number;
}

export interface PortalPublicationPage {
  items: PortalPublication[];
  next_cursor: string | null;
  has_more: boolean;
}

export interface ListPortalPublicationsInput {
  limit?: number;
  cursor?: string;
}

export interface GetPortalPublicationInput {
  publication_id: string;
}

export interface CreatePortalPublicationInput {
  portal_name: string;
  portal_desc: string;
  slug: string;
  prompt?: string;
  visibility: PortalVisibility;
  model_binding_id: string;
  reasoning_effort: PortalReasoningEffort;
  knowledge_dirs: string[];
  quick_links: PortalQuickLink[];
}

export interface PatchPortalPublicationInput {
  publication_id: string;
  expected_revision: number;
  portal_name?: string;
  portal_desc?: string;
  prompt?: string;
  visibility?: PortalVisibility;
  model_binding_id?: string;
  reasoning_effort?: PortalReasoningEffort;
  knowledge_dirs?: string[];
  quick_links?: PortalQuickLink[];
}

export interface DeletePortalPublicationInput {
  publication_id: string;
  expected_revision: number;
}

export interface DeletePortalPublicationResult {
  id: string;
  deleted: boolean;
  revision: number;
}

export interface PortalMessage {
  id: string;
  run_id: string;
  role: "user" | "assistant";
  content: string;
  status: string;
  error_code: string | null;
  created_at_ms: number;
  updated_at_ms: number;
}

export interface PortalQuestionSummary {
  id: string;
  publication_id: string | null;
  agent_slug: string;
  agent_name: string;
  visitor_ip: string | null;
  question: string;
  latest_run_id: string;
  status: PortalRunStatus;
  question_count: number;
  asked_at_ms: number;
  created_at_ms: number;
  updated_at_ms: number;
}

export interface PortalQuestionPage {
  items: PortalQuestionSummary[];
  next_cursor: string | null;
  has_more: boolean;
}

export interface PortalQuestionStep {
  run_id: string;
  sequence_no: number;
  kind: "model_call" | "tool_call" | "tool_result" | "message";
  label: string;
  content: string;
  error_code: string | null;
  created_at_ms: number;
}

export interface PortalQuestionDetail extends PortalQuestionSummary {
  messages: PortalMessage[];
  steps: PortalQuestionStep[];
}

export interface ListPortalQuestionsInput {
  publication_id?: string;
  limit?: number;
  cursor?: string;
}

export interface GetPortalQuestionInput {
  question_id: string;
}

export interface WorkbenchClient {
  readonly connectionState: ConnectionState;

  info(): Promise<AppInfo>;
  updateStatus?(): Promise<UpdateSnapshot>;
  checkForUpdate?(): Promise<void>;
  restartForUpdate?(): Promise<void>;
  subscribeUpdate?(listener: (event: UpdateEvent) => void): () => void;
  subscribeDesktopCommand?(listener: (command: DesktopCommand) => void): () => void;
  session(): Promise<Session>;
  capabilities(): Promise<CapabilityDescriptor[]>;
  reconnect(): Promise<Session>;
  settings(): Promise<SettingsSnapshot>;
  setFeatureEnabled(input: SetFeatureEnabledInput): Promise<SettingsCommandResult>;
  rotateFeatureKey(input: RotateFeatureKeyInput): Promise<SettingsCommandResult>;
  copyText(text: string): Promise<void>;
  openExternalURL(url: string): Promise<void>;
  selectDirectory?(title: string): Promise<string | null>;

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

  modelCatalog(options?: RequestOptions): Promise<ModelCatalog>;
  modelSettings(options?: RequestOptions): Promise<ModelSettingsSnapshot>;
  syncModelCatalog(
    input: SyncModelCatalogInput,
    options?: RequestOptions,
  ): Promise<ModelProviderCatalogCache>;
  verifyModelBinding(
    input: VerifyModelBindingInput,
    options?: RequestOptions,
  ): Promise<VerifyModelBindingResult>;
  createModelConnection(
    input: CreateModelConnectionInput,
    options?: RequestOptions,
  ): Promise<ModelConnection>;
  updateModelConnection(
    input: UpdateModelConnectionInput,
    options?: RequestOptions,
  ): Promise<ModelConnection>;
  removeModelConnection(
    input: RemoveModelConnectionInput,
    options?: RequestOptions,
  ): Promise<RemoveModelConnectionResult>;
  updateModelConnectionModels(
    input: UpdateModelConnectionModelsInput,
    options?: RequestOptions,
  ): Promise<{ items: ModelBinding[] }>;
  setModelSlot(input: SetModelSlotInput, options?: RequestOptions): Promise<ModelSlot>;

  lookupTranslation(
    input: LexiconLookupInput,
    options?: RequestOptions,
  ): Promise<LexiconLookupResult>;
  translate(input: TranslateInput, options: IdempotentRequestOptions): Promise<AgentRun>;
  getAgentRun(input: AgentRunIDInput, options?: RequestOptions): Promise<AgentRun>;

  portalSettings(options?: RequestOptions): Promise<PortalSettings>;
  updatePortalSettings(
    input: UpdatePortalSettingsInput,
    options?: RequestOptions,
  ): Promise<PortalSettings>;
  listPortalPublications(
    input?: ListPortalPublicationsInput,
    options?: RequestOptions,
  ): Promise<PortalPublicationPage>;
  getPortalPublication(
    input: GetPortalPublicationInput,
    options?: RequestOptions,
  ): Promise<PortalPublication>;
  createPortalPublication(
    input: CreatePortalPublicationInput,
    options: IdempotentRequestOptions,
  ): Promise<PortalPublication>;
  updatePortalPublication(
    input: PatchPortalPublicationInput,
    options?: RequestOptions,
  ): Promise<PortalPublication>;
  deletePortalPublication(
    input: DeletePortalPublicationInput,
    options?: RequestOptions,
  ): Promise<DeletePortalPublicationResult>;
  listPortalQuestions(
    input?: ListPortalQuestionsInput,
    options?: RequestOptions,
  ): Promise<PortalQuestionPage>;
  getPortalQuestion(
    input: GetPortalQuestionInput,
    options?: RequestOptions,
  ): Promise<PortalQuestionDetail>;
}
