import {
  Cancel,
  CheckForUpdate,
  Info,
  Invoke,
  RestartForUpdate,
  SelectDirectory,
  UpdateStatus,
} from "../../wailsjs/go/desktop/App";
import { BrowserOpenURL, ClipboardSetText, EventsOn } from "../../wailsjs/runtime/runtime";
import type {
  AddActivityInput,
  AgentRun,
  AgentRunIDInput,
  AppInfo,
  ArchiveStatusLabelInput,
  ArchiveStatusLabelResult,
  CapabilityDescriptor,
  ConnectionState,
  CreateStatusLabelInput,
  CreateTagInput,
  CreateTodoInput,
  DesktopCommand,
  DeleteTagInput,
  DeleteTagResult,
  DeleteTodoResult,
  GetTodoInput,
  IdempotentRequestOptions,
  LinkResult,
  LinkTodoInput,
  ListTodoActivitiesInput,
  ListTodosInput,
  LexiconLookupInput,
  LexiconLookupResult,
  MergeTagsInput,
  MergeTagsResult,
  CreateModelConnectionInput,
  CreatePortalPublicationInput,
  DeletePortalPublicationInput,
  DeletePortalPublicationResult,
  GetPortalPublicationInput,
  GetPortalQuestionInput,
  ListPortalPublicationsInput,
  ListPortalQuestionsInput,
  ModelBinding,
  ModelCatalog,
  ModelConnection,
  ModelProviderCatalogCache,
  ModelSettingsSnapshot,
  ModelSlot,
  PatchPortalPublicationInput,
  PortalPublication,
  PortalPublicationPage,
  PortalQuestionDetail,
  PortalSettings,
  PortalQuestionPage,
  RemoveModelConnectionInput,
  RemoveModelConnectionResult,
  SetModelSlotInput,
  SyncModelCatalogInput,
  UpdateModelConnectionInput,
  UpdateModelConnectionModelsInput,
  UpdatePortalSettingsInput,
  RenameStatusLabelInput,
  RenameTagInput,
  ReorderTagsInput,
  ReplaceTodoTagsInput,
  RequestOptions,
  RevisionActionInput,
  RotateFeatureKeyInput,
  SearchTagsInput,
  Session,
  SetFeatureEnabledInput,
  SetTagColorInput,
  SettingsCommandResult,
  SettingsSnapshot,
  StatusLabel,
  Tag,
  TagList,
  Todo,
  TranslateInput,
  TodoActivity,
  TodoDetail,
  TodoIDInput,
  TodoLink,
  TodoPage,
  UnlinkResult,
  UnlinkTodoInput,
  UpdateTodoInput,
  UpdateEvent,
  UpdatePhase,
  UpdateSnapshot,
  VerifyModelBindingInput,
  VerifyModelBindingResult,
  WorkbenchClient,
} from "./client";
import {
  WorkbenchError,
  type WorkbenchErrorCode,
  type WorkbenchFieldError,
} from "./errors";
import {
  WORKBENCH_EVENT_NAME,
  isEventEnvelope,
  isEventsSyncResponse,
  type EventBatch,
  type EventsAckResponse,
  type EventsSyncResponse,
} from "./events";
import { createRequestId } from "./ids";

export const DESKTOP_COMMAND_EVENT_NAME = "flanker:desktop-command";
export const UPDATE_EVENT_NAME = "flanker:update";

export interface WailsBridge {
  info(): Promise<AppInfo> | AppInfo;
  invoke(requestJSON: string): Promise<string> | string;
  cancel(requestID: string): Promise<void> | void;
  subscribe(eventName: string, listener: (payload: unknown) => void): () => void;
  updateStatus?(): Promise<UpdateSnapshot> | UpdateSnapshot;
  checkForUpdate?(): Promise<void> | void;
  restartForUpdate?(): Promise<void> | void;
  copyText?(text: string): Promise<void> | void;
  openExternalURL?(url: string): Promise<void> | void;
  selectDirectory?(title: string): Promise<string | null> | string | null;
}

export interface WailsClientOptions {
  bridge?: WailsBridge;
  maxAttempts?: number;
  retryDelayMs?: number;
}

export const defaultWailsBridge: WailsBridge = {
  async info() {
    const info = await Info();
    return { name: info.name, version: info.version };
  },
  async invoke(requestJSON: string) {
    return Invoke(requestJSON);
  },
  async cancel(requestID: string) {
    await Cancel(requestID);
  },
  subscribe(eventName: string, listener: (payload: unknown) => void) {
    return EventsOn(eventName, listener);
  },
  async updateStatus() {
    return (await UpdateStatus()) as unknown as UpdateSnapshot;
  },
  async checkForUpdate() {
    await CheckForUpdate();
  },
  async restartForUpdate() {
    await RestartForUpdate();
  },
  async copyText(text: string) {
    const copied = await ClipboardSetText(text);
    if (!copied) {
      throw new Error("clipboard unavailable");
    }
  },
  async openExternalURL(url: string) {
    BrowserOpenURL(url);
  },
  async selectDirectory(title: string) {
    const selected = await SelectDirectory(title);
    return selected || null;
  },
};

interface CapabilityOptions extends RequestOptions {
  retryable: boolean;
  requiredIdempotencyKey?: boolean;
  generation?: number;
}

interface CapabilityRequest {
  request_id: string;
  capability: string;
  input: unknown;
  idempotency_key?: string;
}

interface SyncTask {
  generation: number;
  promise: Promise<void>;
}

type SeenEventState = "buffered" | "delivered" | "acked";

type BridgeFailureCode = "bridge_unavailable" | "invalid_response";

class BridgeTransportError extends Error {
  readonly code: BridgeFailureCode;

  constructor(code: BridgeFailureCode, message = "bridge transport failed") {
    super(message);
    this.name = "BridgeTransportError";
    this.code = code;
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null;
}

function parseDesktopCommand(payload: unknown): DesktopCommand | null {
  if (!isRecord(payload)) {
    return null;
  }
  if (payload.command === "open-settings") {
    return {
      type: "open-settings",
      ...(typeof payload.category === "string" && payload.category
        ? { category: payload.category }
        : {}),
    };
  }
  if (payload.command === "open-todos") {
    return { type: "open-todos" };
  }
  if (payload.command === "open-todo" && typeof payload.todo_id === "string" && payload.todo_id) {
    return { type: "open-todo", todoId: payload.todo_id };
  }
  return null;
}

function optionalString(record: Record<string, unknown>, key: string): string | undefined {
  return typeof record[key] === "string" ? record[key] : undefined;
}

function optionalNumber(record: Record<string, unknown>, key: string): number | undefined {
  return typeof record[key] === "number" && Number.isFinite(record[key]) ? record[key] : undefined;
}

function parseUpdateEvent(payload: unknown): UpdateEvent | null {
  if (!isRecord(payload) || typeof payload.event !== "string") {
    return null;
  }
  const version = optionalString(payload, "version");
  const currentVersion = optionalString(payload, "current_version");
  const channel = optionalString(payload, "channel");
  const common = {
    ...(version ? { version } : {}),
    ...(currentVersion ? { current_version: currentVersion } : {}),
    ...(channel ? { channel } : {}),
  };
  switch (payload.event) {
    case "update.available":
    case "update.complete":
    case "update.not_available":
      return { event: payload.event, ...common };
    case "update.progress": {
      const phase = payload.phase;
      if (
        phase !== "waiting" &&
        phase !== "downloading" &&
        phase !== "verifying" &&
        phase !== "installing"
      ) {
        return null;
      }
      const downloaded = optionalNumber(payload, "downloaded");
      const total = optionalNumber(payload, "total");
      return {
        event: "update.progress",
        phase: phase as UpdatePhase,
        ...(downloaded !== undefined ? { downloaded } : {}),
        ...(total !== undefined ? { total } : {}),
      };
    }
    case "update.ready": {
      const release = optionalString(payload, "release");
      const sha256 = optionalString(payload, "sha256");
      return {
        event: "update.ready",
        ...common,
        ...(release ? { release } : {}),
        ...(sha256 ? { sha256 } : {}),
      };
    }
    case "update.error": {
      const code = optionalString(payload, "code");
      const message = optionalString(payload, "message");
      return {
        event: "update.error",
        ...(code ? { code } : {}),
        ...(message ? { message } : {}),
      };
    }
    default:
      return null;
  }
}

function parseUpdateSnapshot(value: unknown): UpdateSnapshot {
  if (!isRecord(value) || typeof value.state !== "string") {
    throw invalidResponseError("update status was malformed");
  }
  const snapshot: UpdateSnapshot = { state: value.state };
  for (const key of ["version", "current_version", "channel", "phase"] as const) {
    const text = optionalString(value, key);
    if (text !== undefined) {
      snapshot[key] = text;
    }
  }
  for (const key of ["downloaded", "total"] as const) {
    const number = optionalNumber(value, key);
    if (number !== undefined) {
      snapshot[key] = number;
    }
  }
  if (isRecord(value.error)) {
    snapshot.error = {
      code: optionalString(value.error, "code") ?? "update_failed",
      message: optionalString(value.error, "message") ?? "更新失败",
    };
  }
  if (isRecord(value.result)) {
    const status = value.result.status;
    if (
      typeof value.result.version === "string" &&
      typeof value.result.previous_version === "string" &&
      (status === "updated" || status === "failed" || status === "relaunch_failed")
    ) {
      snapshot.result = {
        schema_version: optionalNumber(value.result, "schema_version") ?? 1,
        version: value.result.version,
        previous_version: value.result.previous_version,
        status,
      };
      if (isRecord(value.result.error)) {
        snapshot.result.error = {
          code: optionalString(value.result.error, "code") ?? "update_failed",
          message: optionalString(value.result.error, "message") ?? "更新失败",
        };
      }
      if (isRecord(value.result.relaunch_error)) {
        snapshot.result.relaunch_error = {
          code: optionalString(value.result.relaunch_error, "code") ?? "relaunch_failed",
          message: optionalString(value.result.relaunch_error, "message") ?? "无法重新启动 Flanker",
        };
      }
    }
  }
  return snapshot;
}

function parseFieldErrors(value: unknown): WorkbenchFieldError[] {
  if (!Array.isArray(value)) {
    return [];
  }
  const errors: WorkbenchFieldError[] = [];
  for (const entry of value) {
    if (!isRecord(entry)) {
      continue;
    }
    errors.push({
      field: typeof entry.field === "string" ? entry.field : "",
      code: typeof entry.code === "string" ? entry.code : "invalid",
      message: typeof entry.message === "string" ? entry.message : "",
    });
  }
  return errors;
}

function parseEnvelope<T>(raw: string): T {
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw) as unknown;
  } catch {
    throw new BridgeTransportError("invalid_response", "response was not valid JSON");
  }
  if (!isRecord(parsed) || typeof parsed.request_id !== "string") {
    throw new BridgeTransportError("invalid_response", "response envelope was invalid");
  }
  if (isRecord(parsed.error)) {
    const error = parsed.error;
    const code = typeof error.code === "string" ? (error.code as WorkbenchErrorCode) : "internal_error";
    const message = typeof error.message === "string" ? error.message : "";
    const init: {
      field?: string;
      currentRevision?: number;
      details?: WorkbenchFieldError[];
      retryable?: boolean;
    } = {};
    if (typeof error.field === "string") {
      init.field = error.field;
    }
    if (typeof error.current_revision === "number") {
      init.currentRevision = error.current_revision;
    }
    const details = parseFieldErrors(error.errors);
    if (details.length > 0) {
      init.details = details;
    }
    if (typeof error.retryable === "boolean") {
      init.retryable = error.retryable;
    }
    throw new WorkbenchError(code, message, init);
  }
  if (!Object.prototype.hasOwnProperty.call(parsed, "data")) {
    throw new BridgeTransportError("invalid_response", "response envelope did not contain data");
  }
  return parsed.data as T;
}

function cancelledError(): WorkbenchError {
  return new WorkbenchError("cancelled", "operation was cancelled");
}

function bridgeFailureError(code: BridgeFailureCode): WorkbenchError {
  return new WorkbenchError(code, "bridge transport failed", { retryable: code === "bridge_unavailable" });
}

function invalidResponseError(message = "bridge returned an invalid response"): WorkbenchError {
  return new WorkbenchError("invalid_response", message);
}

function toWorkbenchError(error: unknown): WorkbenchError {
  if (error instanceof WorkbenchError) {
    return error;
  }
  return bridgeFailureError("bridge_unavailable");
}

function delay(ms: number): Promise<void> {
  if (ms <= 0) {
    return Promise.resolve();
  }
  return new Promise((resolve) => {
    globalThis.setTimeout(resolve, ms);
  });
}

function delayWithSignal(ms: number, signal?: AbortSignal): Promise<void> {
  if (!signal) {
    return delay(ms);
  }
  if (signal.aborted) {
    return Promise.reject(cancelledError());
  }
  if (ms <= 0) {
    return Promise.resolve();
  }
  return new Promise((resolve, reject) => {
    const timer = globalThis.setTimeout(() => {
      signal.removeEventListener("abort", onAbort);
      resolve();
    }, ms);
    const onAbort = () => {
      globalThis.clearTimeout(timer);
      signal.removeEventListener("abort", onAbort);
      reject(cancelledError());
    };
    signal.addEventListener("abort", onAbort, { once: true });
  });
}

function isCursorRegression(error: unknown): boolean {
  return (
    error instanceof WorkbenchError &&
    error.code === "conflict" &&
    error.details.some((detail) => detail.code === "cursor_regression")
  );
}

export class WailsWorkbenchClient implements WorkbenchClient {
  private readonly bridge: WailsBridge;
  private readonly maxAttempts: number;
  private readonly retryDelayMs: number;

  private state: ConnectionState = { status: "connecting" };
  private currentSession: Session | null = null;
  private connectionGeneration = 0;
  private connectPromise: { generation: number; promise: Promise<Session> } | null = null;
  private connectionAbort: AbortController | null = null;
  private eventUnsubscribe: (() => void) | null = null;
  private readonly eventListeners = new Set<(batch: EventBatch) => void>();
  private readonly connectionListeners = new Set<(state: ConnectionState) => void>();

  private preSessionEnvelopes: EventBatch[][] = [];
  private eventBuffer: EventBatch[] = [];
  private seenEventIDs = new Map<string, SeenEventState>();
  private syncTask: SyncTask | null = null;
  private syncQueued = false;
  private needsSyncAfterConnect = false;

  constructor(options: WailsClientOptions = {}) {
    this.bridge = options.bridge ?? defaultWailsBridge;
    this.maxAttempts = Math.max(1, options.maxAttempts ?? 3);
    this.retryDelayMs = Math.max(0, options.retryDelayMs ?? 75);
  }

  get connectionState(): ConnectionState {
    return this.state;
  }

  async info(): Promise<AppInfo> {
    try {
      const info = await this.bridge.info();
      return { name: info.name, version: info.version };
    } catch {
      throw bridgeFailureError("bridge_unavailable");
    }
  }

  async updateStatus(): Promise<UpdateSnapshot> {
    if (!this.bridge.updateStatus) {
      throw new WorkbenchError("bridge_unavailable", "当前环境不支持应用更新");
    }
    try {
      return parseUpdateSnapshot(await this.bridge.updateStatus());
    } catch (error) {
      if (error instanceof WorkbenchError) {
        throw error;
      }
      throw invalidResponseError("无法读取更新状态");
    }
  }

  async checkForUpdate(): Promise<void> {
    if (!this.bridge.checkForUpdate) {
      throw new WorkbenchError("bridge_unavailable", "当前环境不支持应用更新");
    }
    try {
      await this.bridge.checkForUpdate();
    } catch (error) {
      throw new WorkbenchError(
        "bridge_unavailable",
        error instanceof Error && error.message ? error.message : "无法启动更新程序",
      );
    }
  }

  async restartForUpdate(): Promise<void> {
    if (!this.bridge.restartForUpdate) {
      throw new WorkbenchError("bridge_unavailable", "当前环境不支持应用更新");
    }
    try {
      await this.bridge.restartForUpdate();
    } catch (error) {
      throw new WorkbenchError(
        "bridge_unavailable",
        error instanceof Error && error.message ? error.message : "无法启动更新程序",
      );
    }
  }

  subscribeUpdate(listener: (event: UpdateEvent) => void): () => void {
    return this.bridge.subscribe(UPDATE_EVENT_NAME, (payload) => {
      const event = parseUpdateEvent(payload);
      if (event) {
        listener(event);
      }
    });
  }

  async session(): Promise<Session> {
    if (this.currentSession && this.state.status === "ready") {
      return this.currentSession;
    }
    if (this.connectPromise) {
      return this.connectPromise.promise;
    }

    const generation = this.connectionGeneration + 1;
    this.connectionGeneration = generation;
    const controller = new AbortController();
    this.connectionAbort = controller;
    const promise = this.connect(generation, controller).finally(() => {
      if (this.connectPromise?.generation === generation) {
        this.connectPromise = null;
      }
    });
    this.connectPromise = { generation, promise };
    return promise;
  }

  async reconnect(): Promise<Session> {
    this.connectionGeneration += 1;
    const oldAbort = this.connectionAbort;
    this.connectionAbort = null;
    oldAbort?.abort();
    this.connectPromise = null;
    this.syncTask = null;
    this.syncQueued = false;
    this.needsSyncAfterConnect = false;
    this.disposeEventSubscription();
    this.currentSession = null;
    this.preSessionEnvelopes = [];
    this.eventBuffer = [];
    this.seenEventIDs.clear();
    this.setState({ status: "connecting" });
    return this.session();
  }

  async capabilities(): Promise<CapabilityDescriptor[]> {
    const result = await this.invokeCapability<{ capabilities?: unknown }>(
      "system.capabilities",
      {},
      { retryable: true },
    );
    if (!Array.isArray(result.capabilities)) {
      throw invalidResponseError("capability list was malformed");
    }
    return result.capabilities as CapabilityDescriptor[];
  }

  settings(): Promise<SettingsSnapshot> {
    return this.invokeCapability<SettingsSnapshot>("settings.get", {}, {
      retryable: true,
    });
  }

  setFeatureEnabled(input: SetFeatureEnabledInput): Promise<SettingsCommandResult> {
    return this.invokeCapability<SettingsCommandResult>("settings.set_feature_enabled", input, {
      retryable: false,
    });
  }

  rotateFeatureKey(input: RotateFeatureKeyInput): Promise<SettingsCommandResult> {
    return this.invokeCapability<SettingsCommandResult>("settings.rotate_feature_key", input, {
      retryable: false,
    });
  }

  modelCatalog(options?: RequestOptions): Promise<ModelCatalog> {
    return this.invokeCapability<ModelCatalog>("model.catalog.get", {}, {
      ...(options ?? {}),
      retryable: true,
    });
  }

  modelSettings(options?: RequestOptions): Promise<ModelSettingsSnapshot> {
    return this.invokeCapability<ModelSettingsSnapshot>("model.settings.get", {}, {
      ...(options ?? {}),
      retryable: true,
    });
  }

  createModelConnection(
    input: CreateModelConnectionInput,
    options?: RequestOptions,
  ): Promise<ModelConnection> {
    return this.mutation("model.connection.create", input, options);
  }

  updateModelConnection(
    input: UpdateModelConnectionInput,
    options?: RequestOptions,
  ): Promise<ModelConnection> {
    return this.mutation("model.connection.update", input, options);
  }

  removeModelConnection(
    input: RemoveModelConnectionInput,
    options?: RequestOptions,
  ): Promise<RemoveModelConnectionResult> {
    return this.mutation("model.connection.remove", input, options);
  }

  updateModelConnectionModels(
    input: UpdateModelConnectionModelsInput,
    options?: RequestOptions,
  ): Promise<{ items: ModelBinding[] }> {
    return this.mutation("model.connection.update_models", input, options);
  }

  syncModelCatalog(
    input: SyncModelCatalogInput,
    options?: RequestOptions,
  ): Promise<ModelProviderCatalogCache> {
    return this.mutation("model.connection.sync_catalog", input, options);
  }

  verifyModelBinding(
    input: VerifyModelBindingInput,
    options?: RequestOptions,
  ): Promise<VerifyModelBindingResult> {
    return this.mutation("model.binding.verify", input, options);
  }

  setModelSlot(input: SetModelSlotInput, options?: RequestOptions): Promise<ModelSlot> {
    return this.mutation("model.slot.set", input, options);
  }

  lookupTranslation(
    input: LexiconLookupInput,
    options?: RequestOptions,
  ): Promise<LexiconLookupResult> {
    return this.invokeCapability<LexiconLookupResult>("translation.lexicon.lookup", input, {
      ...(options ?? {}),
      retryable: true,
    });
  }

  translate(input: TranslateInput, options: IdempotentRequestOptions): Promise<AgentRun> {
    return this.mutation("translation.translate", input, options);
  }

  getAgentRun(input: AgentRunIDInput, options?: RequestOptions): Promise<AgentRun> {
    return this.invokeCapability<AgentRun>("agent.run.get", input, {
      ...(options ?? {}),
      retryable: true,
    });
  }

  portalSettings(options?: RequestOptions): Promise<PortalSettings> {
    return this.invokeCapability<PortalSettings>("portal.settings.get", {}, {
      ...(options ?? {}),
      retryable: true,
    });
  }

  updatePortalSettings(
    input: UpdatePortalSettingsInput,
    options?: RequestOptions,
  ): Promise<PortalSettings> {
    return this.mutation("portal.settings.patch", input, options);
  }

  listPortalPublications(
    input: ListPortalPublicationsInput = {},
    options?: RequestOptions,
  ): Promise<PortalPublicationPage> {
    return this.invokeCapability<PortalPublicationPage>("portal.publication.list", input, {
      ...(options ?? {}),
      retryable: true,
    });
  }

  getPortalPublication(
    input: GetPortalPublicationInput,
    options?: RequestOptions,
  ): Promise<PortalPublication> {
    return this.invokeCapability<PortalPublication>("portal.publication.get", input, {
      ...(options ?? {}),
      retryable: true,
    });
  }

  createPortalPublication(
    input: CreatePortalPublicationInput,
    options: IdempotentRequestOptions,
  ): Promise<PortalPublication> {
    return this.invokeCapability<PortalPublication>("portal.publication.create", input, {
      ...(options ?? {}),
      retryable: true,
      requiredIdempotencyKey: true,
    });
  }

  updatePortalPublication(
    input: PatchPortalPublicationInput,
    options?: RequestOptions,
  ): Promise<PortalPublication> {
    return this.mutation("portal.publication.patch", input, options);
  }

  deletePortalPublication(
    input: DeletePortalPublicationInput,
    options?: RequestOptions,
  ): Promise<DeletePortalPublicationResult> {
    return this.mutation("portal.publication.delete", input, options);
  }

  listPortalQuestions(
    input: ListPortalQuestionsInput = {},
    options?: RequestOptions,
  ): Promise<PortalQuestionPage> {
    return this.invokeCapability<PortalQuestionPage>("portal.question.list", input, {
      ...(options ?? {}),
      retryable: true,
    });
  }

  getPortalQuestion(
    input: GetPortalQuestionInput,
    options?: RequestOptions,
  ): Promise<PortalQuestionDetail> {
    return this.invokeCapability<PortalQuestionDetail>("portal.question.get", input, {
      ...(options ?? {}),
      retryable: true,
    });
  }

  async selectDirectory(title: string): Promise<string | null> {
    if (!this.bridge.selectDirectory) {
      return null;
    }
    const selected = await this.bridge.selectDirectory(title);
    const trimmed = selected?.trim();
    return trimmed ? trimmed : null;
  }

  async copyText(text: string): Promise<void> {
    try {
      if (this.bridge.copyText) {
        await this.bridge.copyText(text);
        return;
      }
      if (typeof navigator !== "undefined" && navigator.clipboard?.writeText) {
        await navigator.clipboard.writeText(text);
        return;
      }
    } catch {
      throw new WorkbenchError("bridge_unavailable", "无法写入剪贴板");
    }
    throw new WorkbenchError("bridge_unavailable", "当前环境不支持剪贴板");
  }

  async openExternalURL(url: string): Promise<void> {
    let parsed: URL;
    try {
      parsed = new URL(url);
    } catch {
      throw new WorkbenchError("validation_failed", "链接地址无效");
    }
    if ((parsed.protocol !== "http:" && parsed.protocol !== "https:") || !parsed.hostname) {
      throw new WorkbenchError("validation_failed", "仅支持打开 http 或 https 网站链接");
    }
    try {
      if (this.bridge.openExternalURL) {
        await this.bridge.openExternalURL(parsed.toString());
        return;
      }
      if (typeof window !== "undefined") {
        window.open(parsed.toString(), "_blank", "noopener,noreferrer");
        return;
      }
    } catch {
      throw new WorkbenchError("bridge_unavailable", "无法打开系统浏览器");
    }
    throw new WorkbenchError("bridge_unavailable", "当前环境不支持打开外部链接");
  }

  subscribe(listener: (batch: EventBatch) => void): () => void {
    const firstSubscriber = this.eventListeners.size === 0;
    this.eventListeners.add(listener);
    if (firstSubscriber) {
      this.ensureEventSubscription();
      if (this.currentSession && this.state.status === "ready") {
        this.requestEventSync();
      }
    }
    return () => {
      this.eventListeners.delete(listener);
      if (this.eventListeners.size > 0) {
        return;
      }
      this.disposeEventSubscription();
      this.preSessionEnvelopes = [];
      this.eventBuffer = [];
      this.needsSyncAfterConnect = false;
      for (const [id, state] of this.seenEventIDs) {
        if (state === "buffered") {
          this.seenEventIDs.delete(id);
        }
      }
    };
  }

  subscribeConnection(listener: (state: ConnectionState) => void): () => void {
    this.connectionListeners.add(listener);
    try {
      listener(this.state);
    } catch {
      // Listener failures must not break bridge state propagation.
    }
    return () => {
      this.connectionListeners.delete(listener);
    };
  }

  subscribeDesktopCommand(listener: (command: DesktopCommand) => void): () => void {
    return this.bridge.subscribe(DESKTOP_COMMAND_EVENT_NAME, (payload) => {
      const command = parseDesktopCommand(payload);
      if (command) {
        listener(command);
      }
    });
  }

  listTodos(input: ListTodosInput = {}, options?: RequestOptions): Promise<TodoPage> {
    return this.invokeCapability<TodoPage>("todo.list", input, {
      ...(options ?? {}),
      retryable: true,
    });
  }

  getTodo(input: GetTodoInput, options?: RequestOptions): Promise<TodoDetail> {
    return this.invokeCapability<TodoDetail>("todo.get", input, {
      ...(options ?? {}),
      retryable: true,
    });
  }

  createTodo(input: CreateTodoInput, options: IdempotentRequestOptions): Promise<Todo> {
    return this.invokeCapability<Todo>("todo.create", input, {
      ...(options ?? {}),
      retryable: true,
      requiredIdempotencyKey: true,
    });
  }

  updateTodo(input: UpdateTodoInput, options?: RequestOptions): Promise<Todo> {
    return this.mutation("todo.update", input, options);
  }

  completeTodo(input: RevisionActionInput, options?: RequestOptions): Promise<Todo> {
    return this.mutation("todo.complete", input, options);
  }

  reopenTodo(input: RevisionActionInput, options?: RequestOptions): Promise<Todo> {
    return this.mutation("todo.reopen", input, options);
  }

  deleteTodo(input: RevisionActionInput, options?: RequestOptions): Promise<DeleteTodoResult> {
    return this.mutation("todo.delete", input, options);
  }

  linkTodo(input: LinkTodoInput, options: IdempotentRequestOptions): Promise<LinkResult> {
    return this.invokeCapability<LinkResult>("todo.link", input, {
      ...(options ?? {}),
      retryable: true,
      requiredIdempotencyKey: true,
    });
  }

  unlinkTodo(input: UnlinkTodoInput, options?: RequestOptions): Promise<UnlinkResult> {
    return this.mutation("todo.unlink", input, options);
  }

  async listTodoLinks(input: TodoIDInput, options?: RequestOptions): Promise<TodoLink[]> {
    const result = await this.invokeCapability<{ items?: unknown }>("todo.list_links", input, {
      ...(options ?? {}),
      retryable: true,
    });
    if (!Array.isArray(result.items)) {
      throw invalidResponseError("Todo link list was malformed");
    }
    return result.items as TodoLink[];
  }

  async listTodoActivities(
    input: ListTodoActivitiesInput,
    options?: RequestOptions,
  ): Promise<TodoActivity[]> {
    const result = await this.invokeCapability<{ items?: unknown }>("todo.list_activities", input, {
      ...(options ?? {}),
      retryable: true,
    });
    if (!Array.isArray(result.items)) {
      throw invalidResponseError("Todo activity list was malformed");
    }
    return result.items as TodoActivity[];
  }

  addTodoActivity(input: AddActivityInput, options: IdempotentRequestOptions): Promise<Todo> {
    return this.invokeCapability<Todo>("todo.add_activity", input, {
      ...(options ?? {}),
      retryable: true,
      requiredIdempotencyKey: true,
    });
  }

  async listTags(input: SearchTagsInput = {}, options?: RequestOptions): Promise<TagList> {
    const result = await this.invokeCapability<{ items?: unknown; revision?: unknown }>(
      "todo.search_tags",
      input,
      {
        ...(options ?? {}),
        retryable: true,
      },
    );
    if (
      !Array.isArray(result.items) ||
      typeof result.revision !== "number" ||
      !Number.isInteger(result.revision) ||
      result.revision < 1
    ) {
      throw invalidResponseError("tag list was malformed");
    }
    return { items: result.items as Tag[], revision: result.revision };
  }

  async searchTags(input: SearchTagsInput = {}, options?: RequestOptions): Promise<Tag[]> {
    return (await this.listTags(input, options)).items;
  }

  reorderTags(input: ReorderTagsInput, options?: RequestOptions): Promise<TagList> {
    return this.mutation("todo.reorder_tags", input, options);
  }

  replaceTodoTags(input: ReplaceTodoTagsInput, options?: RequestOptions): Promise<Todo> {
    return this.mutation("todo.replace_tags", input, options);
  }

  createTag(input: CreateTagInput, options?: RequestOptions): Promise<Tag> {
    return this.mutation("todo.create_tag", input, options);
  }

  renameTag(input: RenameTagInput, options?: RequestOptions): Promise<Tag> {
    return this.mutation("todo.rename_tag", input, options);
  }

  mergeTags(input: MergeTagsInput, options?: RequestOptions): Promise<MergeTagsResult> {
    return this.mutation("todo.merge_tags", input, options);
  }

  deleteTag(input: DeleteTagInput, options?: RequestOptions): Promise<DeleteTagResult> {
    return this.mutation("todo.delete_tag", input, options);
  }

  setTagColor(input: SetTagColorInput, options?: RequestOptions): Promise<Tag> {
    return this.mutation("todo.set_tag_color", input, options);
  }

  async listStatusLabels(options?: RequestOptions): Promise<StatusLabel[]> {
    const result = await this.invokeCapability<{ items?: unknown }>("todo.list_status_labels", {}, {
      ...(options ?? {}),
      retryable: true,
    });
    if (!Array.isArray(result.items)) {
      throw invalidResponseError("status label list was malformed");
    }
    return result.items as StatusLabel[];
  }

  createStatusLabel(input: CreateStatusLabelInput, options?: RequestOptions): Promise<StatusLabel> {
    return this.mutation("todo.create_status_label", input, options);
  }

  renameStatusLabel(input: RenameStatusLabelInput, options?: RequestOptions): Promise<StatusLabel> {
    return this.mutation("todo.rename_status_label", input, options);
  }

  archiveStatusLabel(
    input: ArchiveStatusLabelInput,
    options?: RequestOptions,
  ): Promise<ArchiveStatusLabelResult> {
    return this.mutation("todo.archive_status_label", input, options);
  }

  private mutation<T>(
    capability: string,
    input: unknown,
    options?: RequestOptions,
  ): Promise<T> {
    return this.invokeCapability<T>(capability, input, {
      ...(options ?? {}),
      retryable: Boolean(options?.idempotencyKey),
    });
  }

  private async connect(generation: number, controller: AbortController): Promise<Session> {
    this.assertGeneration(generation, controller.signal);
    this.setState({ status: "connecting" });
    if (this.eventListeners.size > 0) {
      this.ensureEventSubscription();
    }
    try {
      const session = await this.invokeCapability<Session>("session.get", {}, {
        retryable: true,
        signal: controller.signal,
        generation,
      });
      this.assertGeneration(generation, controller.signal);
      if (!isRecord(session) || !isRecord(session.user) || typeof session.user.id !== "string") {
        throw invalidResponseError("session response was malformed");
      }
      this.currentSession = session;
      if (this.eventListeners.size > 0) {
        this.flushPreSessionEnvelopes();
        this.deliverBufferedEvents();
        await this.syncEventsUntilCaughtUp(generation, controller.signal);
        this.assertGeneration(generation, controller.signal);
      }
      this.setState({ status: "ready", session });
      if (this.needsSyncAfterConnect && this.eventListeners.size > 0) {
        this.needsSyncAfterConnect = false;
        this.requestEventSync();
      }
      return session;
    } catch (error) {
      if (generation !== this.connectionGeneration || controller.signal.aborted) {
        throw cancelledError();
      }
      const typed = toWorkbenchError(error);
      this.failCurrentConnection(generation, controller, typed);
      throw typed;
    }
  }

  private async syncEventsUntilCaughtUp(generation: number, signal: AbortSignal): Promise<void> {
    let cursor: string | undefined;
    for (let page = 0; page < 1000; page += 1) {
      this.assertGeneration(generation, signal);
      if (this.eventListeners.size === 0) {
        return;
      }
      const input: { limit: number; cursor?: string } = { limit: 100 };
      if (cursor) {
        input.cursor = cursor;
      }
      const response = await this.invokeCapability<EventsSyncResponse>("system.events.sync", input, {
        retryable: true,
        signal,
        generation,
      });
      this.assertGeneration(generation, signal);
      if (!isEventsSyncResponse(response)) {
        throw invalidResponseError("event sync response was malformed");
      }
      await this.processSyncPage(generation, signal, response);
      if (this.eventListeners.size === 0 || !response.has_more) {
        return;
      }
      if (!response.next_cursor || response.next_cursor === cursor) {
        return;
      }
      cursor = response.next_cursor;
    }
  }

  private async processSyncPage(
    generation: number,
    signal: AbortSignal,
    response: EventsSyncResponse,
  ): Promise<void> {
    this.assertGeneration(generation, signal);
    if (this.eventListeners.size === 0) {
      return;
    }
    const pageEventIDs = new Set<string>();
    let batchesValid = response.events.length === 0 || response.batches.length > 0;
    for (const batch of response.batches) {
      const ids = batch.event_ids ?? [];
      if (ids.length === 0) {
        batchesValid = false;
      }
      for (const id of ids) {
        pageEventIDs.add(id);
      }
    }
    for (const event of response.events) {
      pageEventIDs.add(event.id);
    }

    this.bufferBatches(response.batches);
    if (this.eventListeners.size === 0) {
      return;
    }
    this.deliverBufferedEvents();
    this.assertGeneration(generation, signal);
    if (!batchesValid || !response.next_cursor || pageEventIDs.size === 0) {
      return;
    }
    if (!this.areEventIDsDelivered(Array.from(pageEventIDs))) {
      return;
    }

    await this.ackCursor(response.next_cursor, generation, signal);
    this.assertGeneration(generation, signal);
    for (const id of pageEventIDs) {
      if (this.seenEventIDs.has(id)) {
        this.seenEventIDs.set(id, "acked");
      }
    }
    this.pruneAckedEventIDs();
  }

  private async ackCursor(cursor: string, generation: number, signal: AbortSignal): Promise<void> {
    this.assertGeneration(generation, signal);
    if (!cursor) {
      return;
    }
    try {
      await this.invokeCapability<EventsAckResponse>("system.events.ack", { cursor }, {
        retryable: true,
        signal,
        generation,
      });
    } catch (error) {
      if (isCursorRegression(error)) {
        return;
      }
      throw error;
    }
    this.assertGeneration(generation, signal);
  }

  private requestEventSync(): void {
    if (this.eventListeners.size === 0 || !this.currentSession || this.state.status !== "ready") {
      return;
    }
    if (this.syncTask) {
      this.syncQueued = true;
      return;
    }
    const controller = this.connectionAbort;
    if (!controller) {
      return;
    }
    const generation = this.connectionGeneration;
    const promise = this.syncEventsUntilCaughtUp(generation, controller.signal);
    this.syncTask = { generation, promise };
    void promise.then(
      () => {
        this.finishSyncTask(generation, promise, true);
      },
      (error: unknown) => {
        this.finishSyncTask(generation, promise, false);
        if (generation === this.connectionGeneration && !(error instanceof WorkbenchError && error.code === "cancelled")) {
          this.failCurrentConnection(generation, controller, toWorkbenchError(error));
        }
      },
    );
  }

  private finishSyncTask(generation: number, promise: Promise<void>, succeeded: boolean): void {
    if (this.syncTask?.promise !== promise) {
      return;
    }
    this.syncTask = null;
    if (!succeeded) {
      this.syncQueued = false;
      return;
    }
    if (
      this.syncQueued &&
      generation === this.connectionGeneration &&
      this.currentSession &&
      this.state.status === "ready"
    ) {
      this.syncQueued = false;
      this.requestEventSync();
    }
  }

  private failCurrentConnection(
    generation: number,
    controller: AbortController,
    error: WorkbenchError,
  ): void {
    if (generation !== this.connectionGeneration) {
      return;
    }
    if (this.connectionAbort === controller) {
      this.connectionAbort = null;
    }
    controller.abort();
    this.currentSession = null;
    this.syncTask = null;
    this.syncQueued = false;
    this.setState({ status: "offline", error });
  }

  private assertGeneration(generation: number, signal: AbortSignal): void {
    if (generation !== this.connectionGeneration || signal.aborted) {
      throw cancelledError();
    }
  }

  private async invokeCapability<T>(
    capability: string,
    input: unknown,
    options: CapabilityOptions,
  ): Promise<T> {
    if (options.requiredIdempotencyKey && !options.idempotencyKey) {
      throw new WorkbenchError("idempotency_key_required", "idempotency key is required", {
        field: "idempotency_key",
      });
    }
    if (options.idempotencyKey !== undefined && options.idempotencyKey.length === 0) {
      throw new WorkbenchError("invalid_idempotency_key", "idempotency key cannot be empty", {
        field: "idempotency_key",
      });
    }

    let generation = options.generation ?? this.connectionGeneration;
    if (options.signal?.aborted) {
      this.restoreAfterBridgeResponse(generation);
      throw cancelledError();
    }
    if (!this.isCurrentGeneration(generation)) {
      throw cancelledError();
    }
    if (options.signal?.aborted) {
      this.restoreAfterBridgeResponse(generation);
      throw cancelledError();
    }
    if (!this.isCurrentGeneration(generation)) {
      throw cancelledError();
    }

    const requestID = createRequestId();
    const request: CapabilityRequest = {
      request_id: requestID,
      capability,
      input,
    };
    if (options.idempotencyKey) {
      request.idempotency_key = options.idempotencyKey;
    }
    const rawRequest = JSON.stringify(request);
    const attempts = options.retryable || options.idempotencyKey ? this.maxAttempts : 1;
    let lastError: BridgeTransportError | null = null;

    for (let attempt = 1; attempt <= attempts; attempt += 1) {
      if (options.signal?.aborted) {
        this.restoreAfterBridgeResponse(generation);
        throw cancelledError();
      }
      if (!this.isCurrentGeneration(generation)) {
        throw cancelledError();
      }
      try {
        const rawResponse = await this.sendRequest(rawRequest, requestID, options.signal);
        if (options.signal?.aborted) {
          this.restoreAfterBridgeResponse(generation);
          throw cancelledError();
        }
        if (!this.isCurrentGeneration(generation)) {
          throw cancelledError();
        }
        const result = parseEnvelope<T>(rawResponse);
        this.restoreAfterBridgeResponse(generation);
        return result;
      } catch (error) {
        if (error instanceof WorkbenchError) {
          if (options.signal?.aborted || !this.isCurrentGeneration(generation)) {
            this.restoreAfterBridgeResponse(generation);
            throw cancelledError();
          }
          this.restoreAfterBridgeResponse(generation);
          throw error;
        }
        const transport = error instanceof BridgeTransportError
          ? error
          : new BridgeTransportError("bridge_unavailable", error instanceof Error ? error.message : undefined);
        if (options.signal?.aborted) {
          this.restoreAfterBridgeResponse(generation);
          throw cancelledError();
        }
        if (!this.isCurrentGeneration(generation)) {
          throw cancelledError();
        }
        lastError = transport;
        if (attempt < attempts) {
          this.setState({ status: "reconnecting", attempt });
          this.resubscribeEvents();
          try {
            await delayWithSignal(this.retryDelayMs * attempt, options.signal);
          } catch (abortError) {
            this.restoreAfterBridgeResponse(generation);
            throw abortError;
          }
          continue;
        }
      }
    }

    if (options.signal?.aborted) {
      this.restoreAfterBridgeResponse(generation);
      throw cancelledError();
    }
    if (!this.isCurrentGeneration(generation)) {
      throw cancelledError();
    }
    if (lastError) {
      const failure = bridgeFailureError(lastError.code);
      this.setState({ status: "offline", error: failure });
      throw failure;
    }
    const failure = bridgeFailureError("bridge_unavailable");
    this.setState({ status: "offline", error: failure });
    throw failure;
  }

  private isCurrentGeneration(generation: number): boolean {
    return generation === this.connectionGeneration;
  }

  private sendRequest(rawRequest: string, requestID: string, signal?: AbortSignal): Promise<string> {
    if (signal?.aborted) {
      return Promise.reject(cancelledError());
    }
    const invokePromise = Promise.resolve()
      .then(() => this.bridge.invoke(rawRequest))
      .then((response) => {
        if (typeof response !== "string") {
          throw new BridgeTransportError("invalid_response", "bridge did not return a string response");
        }
        return response;
      }, (error: unknown) => {
        if (error instanceof BridgeTransportError) {
          throw error;
        }
        throw new BridgeTransportError("bridge_unavailable", error instanceof Error ? error.message : undefined);
      });

    if (!signal) {
      return invokePromise;
    }

    return new Promise<string>((resolve, reject) => {
      let settled = false;
      const cleanup = () => {
        signal.removeEventListener("abort", onAbort);
      };
      const onAbort = () => {
        if (settled) {
          return;
        }
        settled = true;
        cleanup();
        try {
          void Promise.resolve(this.bridge.cancel(requestID)).catch(() => undefined);
        } catch {
          // Cancellation is best-effort after the caller aborts.
        }
        reject(cancelledError());
      };
      signal.addEventListener("abort", onAbort, { once: true });
      invokePromise.then(
        (response) => {
          if (settled) {
            return;
          }
          settled = true;
          cleanup();
          resolve(response);
        },
        (error: unknown) => {
          if (settled) {
            return;
          }
          settled = true;
          cleanup();
          reject(error);
        },
      );
      if (signal.aborted) {
        onAbort();
      }
    });
  }

  private restoreAfterBridgeResponse(generation: number): void {
    if (!this.isCurrentGeneration(generation)) {
      return;
    }
    if (this.state.status !== "reconnecting") {
      return;
    }
    if (this.currentSession) {
      this.setState({ status: "ready", session: this.currentSession });
    } else {
      this.setState({ status: "connecting" });
    }
  }

  private setState(state: ConnectionState): void {
    this.state = state;
    for (const listener of this.connectionListeners) {
      try {
        listener(state);
      } catch {
        // Connection subscribers are isolated from state updates.
      }
    }
  }

  private ensureEventSubscription(): void {
    if (this.eventUnsubscribe || this.eventListeners.size === 0) {
      return;
    }
    try {
      const unsubscribe = this.bridge.subscribe(WORKBENCH_EVENT_NAME, (payload) => {
        if (!isEventEnvelope(payload)) {
          return;
        }
        this.handleRealtimeEnvelope(payload.batches);
      });
      this.eventUnsubscribe = typeof unsubscribe === "function" ? unsubscribe : null;
    } catch {
      this.eventUnsubscribe = null;
    }
  }

  private disposeEventSubscription(): void {
    if (!this.eventUnsubscribe) {
      return;
    }
    try {
      this.eventUnsubscribe();
    } catch {
      // Subscription teardown is best-effort.
    }
    this.eventUnsubscribe = null;
  }

  private resubscribeEvents(): void {
    if (this.eventListeners.size === 0) {
      return;
    }
    this.disposeEventSubscription();
    this.ensureEventSubscription();
  }

  private handleRealtimeEnvelope(batches: EventBatch[]): void {
    if (this.eventListeners.size === 0) {
      return;
    }
    if (!this.currentSession) {
      if (batches.length > 0) {
        this.preSessionEnvelopes.push(batches);
      }
      return;
    }
    const matched = this.bufferBatches(batches);
    if (!matched || this.eventListeners.size === 0) {
      return;
    }
    this.deliverBufferedEvents();
    if (this.currentSession && this.state.status === "ready") {
      this.requestEventSync();
    } else if (this.currentSession) {
      this.needsSyncAfterConnect = true;
    }
  }

  private flushPreSessionEnvelopes(): void {
    const buffered = this.preSessionEnvelopes;
    this.preSessionEnvelopes = [];
    for (const batches of buffered) {
      this.bufferBatches(batches);
    }
  }

  private bufferBatches(batches: EventBatch[]): boolean {
    if (this.eventListeners.size === 0) {
      return false;
    }
    let matched = false;
    for (const batch of batches) {
      matched = true;
      const ids = batch.event_ids ?? [];
      if (ids.length > 0 && ids.every((id) => this.seenEventIDs.has(id))) {
        continue;
      }
      this.eventBuffer.push(batch);
      for (const id of ids) {
        if (!this.seenEventIDs.has(id)) {
          this.seenEventIDs.set(id, "buffered");
        }
      }
    }
    return matched;
  }

  private deliverBufferedEvents(): void {
    if (this.eventListeners.size === 0 || this.eventBuffer.length === 0) {
      return;
    }
    const buffered = this.eventBuffer;
    this.eventBuffer = [];
    for (const batch of buffered) {
      for (const listener of this.eventListeners) {
        try {
          listener(batch);
        } catch {
          // Event subscribers are isolated from one another.
        }
      }
      for (const id of batch.event_ids ?? []) {
        if (this.seenEventIDs.get(id) !== "acked") {
          this.seenEventIDs.set(id, "delivered");
        }
      }
    }
  }

  private areEventIDsDelivered(ids: string[]): boolean {
    if (ids.length === 0) {
      return false;
    }
    return ids.every((id) => {
      const state = this.seenEventIDs.get(id);
      return state === "delivered" || state === "acked";
    });
  }

  private pruneAckedEventIDs(): void {
    if (this.seenEventIDs.size <= 5000) {
      return;
    }
    for (const [id, state] of this.seenEventIDs) {
      if (this.seenEventIDs.size <= 5000) {
        break;
      }
      if (state === "acked") {
        this.seenEventIDs.delete(id);
      }
    }
  }
}

export const wailsClient = new WailsWorkbenchClient();
