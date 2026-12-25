import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type {
  ArchiveStatusLabelInput,
  ArchiveStatusLabelResult,
  CreateStatusLabelInput,
  CreateTagInput,
  CreateTodoInput,
  DeleteTagInput,
  DeleteTagResult,
  IdempotentRequestOptions,
  MergeTagsInput,
  MergeTagsResult,
  RenameStatusLabelInput,
  RenameTagInput,
  RequestOptions,
  Session,
  SetTagColorInput,
  StatusLabel,
  Tag,
  Todo,
  TodoActivity,
  TodoDetail,
  TodoPage,
} from "../workbench/client";
import {
  isWorkbenchError,
  toastMessageForError,
  type WorkbenchError,
} from "../workbench/errors";
import type { EventBatch } from "../workbench/events";
import { createIdempotencyKey } from "../workbench/ids";
import type { WorkbenchClient } from "../workbench/client";
import {
  buildUpdateTodoInput,
  dedupeTodosById,
  draftFromTodo,
  groupTodos,
  isDraftDirty,
  isIncompleteStatus,
  reconcileDraftAfterSave,
  resolveTimeZone,
  sameStringSet,
  sameTodoCoreSnapshot,
  sameTodoDetailSnapshot,
  type TodoDraft,
  type TodoFilterMode,
  type TodoGroup,
} from "./todoPresentation";
import { readTodoCache, writeTodoCache } from "./todoCache";

export type TodoListStatus = "idle" | "loading" | "refreshing" | "ready" | "stale" | "error";

export interface TodoUndoState {
  todo: Todo;
  error: string | null;
  busy: boolean;
  retryable: boolean;
}

export interface TodoConflictState {
  latest: TodoDetail | null;
  attemptedRevision: number;
  message: string;
}

export interface TodoServerUpdateState {
  available: boolean;
  latest: TodoDetail | null;
  loading: boolean;
  error: string | null;
}

export interface TodoController {
  workspaceId: string | null;
  timeZone: string;
  todos: Todo[];
  groups: TodoGroup[];
  tags: Tag[];
  tagsError: string | null;
  tagsLoading: boolean;
  statusLabels: StatusLabel[];
  statusLabelsError: string | null;
  statusLabelsLoading: boolean;
  incompleteCount: number | null;
  listStatus: TodoListStatus;
  listError: string | null;
  staleAtMs: number | null;
  lastSyncedAtMs: number | null;
  nowMs: number;
  hasMore: boolean;
  loadingMore: boolean;
  loadMoreError: string | null;
  searchText: string;
  effectiveSearch: string;
  filterMode: TodoFilterMode;
  includedTagIds: string[];
  excludedTagIds: string[];
  hasActiveFilters: boolean;
  setSearchText: (value: string) => void;
  setFilterMode: (mode: TodoFilterMode) => void;
  toggleTagFilter: (tagId: string, exclude: boolean) => void;
  clearFilters: () => void;
  refreshAll: () => void;
  loadMore: () => void;
  createTodo: (input: CreateTodoInput, options: IdempotentRequestOptions) => Promise<Todo>;
  selectedId: string | null;
  selectedDetail: TodoDetail | null;
  selectedLoading: boolean;
  selectedError: string | null;
  inspectorOpen: boolean;
  selectTodo: (id: string) => void;
  closeInspector: () => void;
  draft: TodoDraft | null;
  draftDirty: boolean;
  updateDraft: (patch: Partial<TodoDraft>) => void;
  saving: boolean;
  saveError: string | null;
  saveDraft: () => Promise<void>;
  conflict: TodoConflictState | null;
  retryConflict: () => Promise<void>;
  discardAndReload: () => Promise<void>;
  serverUpdate: TodoServerUpdateState;
  viewLatest: () => Promise<void>;
  reloadLatest: () => Promise<void>;
  dismissServerUpdate: () => void;
  reopenSelected: () => Promise<void>;
  refreshTags: () => Promise<Tag[]>;
  reorderTags: (tagIds: string[], options?: RequestOptions) => Promise<Tag[]>;
  searchTagSuggestions: (query: string, signal?: AbortSignal) => Promise<Tag[]>;
  createTag: (input: CreateTagInput, options?: RequestOptions) => Promise<Tag>;
  renameTag: (input: RenameTagInput, options?: RequestOptions) => Promise<Tag>;
  mergeTags: (input: MergeTagsInput, options?: RequestOptions) => Promise<MergeTagsResult>;
  deleteTag: (input: DeleteTagInput, options?: RequestOptions) => Promise<DeleteTagResult>;
  setTagColor: (input: SetTagColorInput, options?: RequestOptions) => Promise<Tag>;
  refreshStatusLabels: () => Promise<StatusLabel[]>;
  createStatusLabel: (input: CreateStatusLabelInput, options?: RequestOptions) => Promise<StatusLabel>;
  renameStatusLabel: (input: RenameStatusLabelInput, options?: RequestOptions) => Promise<StatusLabel>;
  archiveStatusLabel: (
    input: ArchiveStatusLabelInput,
    options?: RequestOptions,
  ) => Promise<ArchiveStatusLabelResult>;
  addDraftTag: (tag: Tag) => void;
  removeDraftTag: (tagId: string) => void;
  tagAssociationError: string | null;
  retryTagAssociation: () => void;
  activities: TodoActivity[];
  activitiesLoading: boolean;
  activitiesError: string | null;
  reloadActivities: () => Promise<void>;
  addComment: (body: string) => Promise<Todo>;
  openExternalURL: (url: string) => Promise<void>;
  addWebsiteLink: (url: string, label?: string | null) => Promise<void>;
  removeWebsiteLink: (linkId: string) => Promise<void>;
  pendingTodoIds: string[];
  todoErrors: Record<string, string>;
  undo: TodoUndoState | null;
  completeTodo: (todo: Todo) => Promise<void>;
  reopenTodo: (todo: Todo) => Promise<void>;
  retryRowAction: (todoId: string) => Promise<void>;
  dismissRowError: (todoId: string) => void;
  undoCompletion: () => Promise<void>;
}

interface UseTodoControllerOptions {
  client: WorkbenchClient;
  session: Session | null;
  connectionStatus: "connecting" | "ready" | "reconnecting" | "offline";
  notify: (message: string) => void;
}

interface PendingEventRefresh {
  list: boolean;
  tags: boolean;
  statusLabels: boolean;
  count: boolean;
  selectedDetail: boolean;
  reminderTitles: Set<string>;
}

const EMPTY_QUERY_SIGNATURE = JSON.stringify({ q: "", mode: "all", include: [], exclude: [] });
const SEARCH_DEBOUNCE_MS = 250;
const EVENT_REFRESH_DEBOUNCE_MS = 80;
const UNDO_DURATION_MS = 6000;
const ACTIVITY_LIMIT = 100;
const MAX_COUNT_PAGES = 200;

function errorMessage(error: unknown): string {
  if (isWorkbenchError(error)) {
    return toastMessageForError(error);
  }
  if (error instanceof Error && error.message) {
    return error.message;
  }
  return "操作失败，请稍后重试";
}

function isCancelled(error: unknown): boolean {
  return isWorkbenchError(error) && error.code === "cancelled";
}

function isRevisionConflict(error: unknown): error is WorkbenchError {
  return isWorkbenchError(error) && error.code === "revision_conflict";
}

type IdempotencyAction =
  | "todo.complete"
  | "todo.reopen"
  | "todo.reopen.undo"
  | "todo.add_activity"
  | "todo.link";

interface CachedIdempotencyKey {
  key: string;
  signature: string;
}

function idempotencySignature(
  action: IdempotencyAction,
  todoId: string,
  expectedRevision: number,
  payload: Record<string, unknown>,
): string {
  return JSON.stringify({ action, todo_id: todoId, expected_revision: expectedRevision, payload });
}

function shouldRetainIdempotencyKey(error: unknown): boolean {
  if (!isWorkbenchError(error)) {
    return true;
  }
  if (
    error.code === "idempotency_conflict" ||
    error.code === "revision_conflict" ||
    error.code === "validation_failed" ||
    error.code === "invalid_request" ||
    error.code === "permission_denied" ||
    error.code === "unauthenticated" ||
    error.code === "not_found" ||
    error.code === "workspace_not_found" ||
    error.code === "capability_not_found" ||
    error.code === "actor_not_allowed" ||
    error.code === "approval_required" ||
    error.code === "invalid_transition" ||
    error.code === "conflict" ||
    error.code === "invalid_cursor" ||
    error.code === "invalid_sort" ||
    error.code === "idempotency_key_required" ||
    error.code === "invalid_idempotency_key"
  ) {
    return false;
  }
  return (
    error.retryable ||
    error.code === "bridge_unavailable" ||
    error.code === "timeout" ||
    error.code === "internal_error" ||
    error.code === "duplicate_request_id" ||
    error.code === "cancelled"
  );
}

function isNotFoundError(error: unknown): boolean {
  return isWorkbenchError(error) && error.code === "not_found";
}

function todoFromDetail(detail: TodoDetail): Todo {
  return { ...detail };
}

function makeQuerySignature(
  q: string,
  mode: TodoFilterMode,
  include: string[],
  exclude: string[],
): string {
  return JSON.stringify({
    q,
    mode: include.length > 0 ? mode : "all",
    include: [...new Set(include)].sort(),
    exclude: [...new Set(exclude)].sort(),
  });
}

export function useTodoController({
  client,
  session,
  connectionStatus,
  notify,
}: UseTodoControllerOptions): TodoController {
  const workspaceId = session?.workspace.id ?? null;
  const userId = session?.user.id ?? null;
  const identityKey = workspaceId && userId ? `${workspaceId}:${userId}` : null;
  const timeZone = resolveTimeZone(session?.workspace.default_timezone, session?.user.timezone);

  const [hydratedKey, setHydratedKey] = useState<string | null>(null);
  const [todos, setTodos] = useState<Todo[]>([]);
  const [tags, setTags] = useState<Tag[]>([]);
  const [tagsError, setTagsError] = useState<string | null>(null);
  const [tagsLoading, setTagsLoading] = useState(false);
  const [statusLabels, setStatusLabels] = useState<StatusLabel[]>([]);
  const [statusLabelsError, setStatusLabelsError] = useState<string | null>(null);
  const [statusLabelsLoading, setStatusLabelsLoading] = useState(false);
  const [incompleteCount, setIncompleteCount] = useState<number | null>(null);
  const [listStatus, setListStatus] = useState<TodoListStatus>("idle");
  const [listError, setListError] = useState<string | null>(null);
  const [staleAtMs, setStaleAtMs] = useState<number | null>(null);
  const [lastSyncedAtMs, setLastSyncedAtMs] = useState<number | null>(null);
  const [nowMs, setNowMs] = useState(() => Date.now());
  const [hasMore, setHasMore] = useState(false);
  const [loadingMore, setLoadingMore] = useState(false);
  const [loadMoreError, setLoadMoreError] = useState<string | null>(null);
  const [searchText, setSearchTextState] = useState("");
  const [effectiveSearch, setEffectiveSearchState] = useState("");
  const [filterMode, setFilterModeState] = useState<TodoFilterMode>("all");
  const [includedTagIds, setIncludedTagIdsState] = useState<string[]>([]);
  const [excludedTagIds, setExcludedTagIdsState] = useState<string[]>([]);
  const [refreshNonce, setRefreshNonce] = useState(0);
  const [selectedId, setSelectedIdState] = useState<string | null>(null);
  const [selectedDetail, setSelectedDetailState] = useState<TodoDetail | null>(null);
  const [selectedLoading, setSelectedLoading] = useState(false);
  const [selectedError, setSelectedError] = useState<string | null>(null);
  const [inspectorOpen, setInspectorOpenState] = useState(false);
  const [draft, setDraftState] = useState<TodoDraft | null>(null);
  const [saving, setSaving] = useState(false);
  const [saveError, setSaveError] = useState<string | null>(null);
  const [conflict, setConflictState] = useState<TodoConflictState | null>(null);
  const [serverUpdate, setServerUpdateState] = useState<TodoServerUpdateState>({
    available: false,
    latest: null,
    loading: false,
    error: null,
  });
  const [activities, setActivities] = useState<TodoActivity[]>([]);
  const [activitiesLoading, setActivitiesLoading] = useState(false);
  const [activitiesError, setActivitiesError] = useState<string | null>(null);
  const [tagAssociationError, setTagAssociationError] = useState<string | null>(null);
  const [pendingTodoIds, setPendingTodoIdsState] = useState<string[]>([]);
  const [todoErrors, setTodoErrorsState] = useState<Record<string, string>>({});
  const [undo, setUndoState] = useState<TodoUndoState | null>(null);

  const clientRef = useRef(client);
  const sessionRef = useRef(session);
  const timeZoneRef = useRef(timeZone);
  const notifyRef = useRef(notify);
  const connectionStatusRef = useRef(connectionStatus);

  useEffect(() => {
    clientRef.current = client;
    sessionRef.current = session;
    timeZoneRef.current = timeZone;
    notifyRef.current = notify;
    connectionStatusRef.current = connectionStatus;
  }, [client, connectionStatus, notify, session, timeZone]);

  const todosRef = useRef<Todo[]>([]);
  const tagsRef = useRef<Tag[]>([]);
  const tagOrderRevisionRef = useRef(1);
  const statusLabelsRef = useRef<StatusLabel[]>([]);
  const incompleteCountRef = useRef<number | null>(null);
  const listStatusRef = useRef<TodoListStatus>("idle");
  const effectiveSearchRef = useRef("");
  const filterModeRef = useRef<TodoFilterMode>("all");
  const includedTagIdsRef = useRef<string[]>([]);
  const excludedTagIdsRef = useRef<string[]>([]);
  const hasMoreRef = useRef(false);
  const nextCursorRef = useRef<string | null>(null);
  const selectedIdRef = useRef<string | null>(null);
  const selectedDetailRef = useRef<TodoDetail | null>(null);
  const draftRef = useRef<TodoDraft | null>(null);
  const inspectorOpenRef = useRef(false);
  const conflictRef = useRef<TodoConflictState | null>(null);
  const serverUpdateRef = useRef<TodoServerUpdateState>({
    available: false,
    latest: null,
    loading: false,
    error: null,
  });
  const activitiesRef = useRef<TodoActivity[]>([]);
  const pendingTodoIdsRef = useRef<string[]>([]);
  const todoErrorsRef = useRef<Record<string, string>>({});
  const undoRef = useRef<TodoUndoState | null>(null);

  const mountedRef = useRef(true);
  const listGenerationRef = useRef(0);
  const listAbortRef = useRef<AbortController | null>(null);
  const loadMoreAbortRef = useRef<AbortController | null>(null);
  const tagsGenerationRef = useRef(0);
  const tagsAbortRef = useRef<AbortController | null>(null);
  const statusLabelsGenerationRef = useRef(0);
  const statusLabelsAbortRef = useRef<AbortController | null>(null);
  const countGenerationRef = useRef(0);
  const countAbortRef = useRef<AbortController | null>(null);
  const selectedGenerationRef = useRef(0);
  const detailSequenceRef = useRef(0);
  const detailAbortRef = useRef<AbortController | null>(null);
  const activitiesSequenceRef = useRef(0);
  const activitiesAbortRef = useRef<AbortController | null>(null);
  const lastQuerySignatureRef = useRef<string | null>(null);
  const lastQueryInputRef = useRef<Record<string, unknown>>({});
  const lastQueryAttemptedRef = useRef(false);
  const lastServerSyncAtRef = useRef(0);
  const cacheLoadedAtRef = useRef(0);
  const cacheEligibleRef = useRef(false);
  const cachedCountRef = useRef<number | null>(null);
  const savingRef = useRef(false);
  const tagAutoTimerRef = useRef<number | null>(null);
  const tagSavePromiseRef = useRef<Promise<void> | null>(null);
  const tagSaveBusyRef = useRef(false);
  const tagAssociationRunnerRef = useRef<() => Promise<void>>(async () => undefined);
  const undoTimerRef = useRef<number | null>(null);
  const idempotencyKeysRef = useRef(new Map<string, CachedIdempotencyKey>());
  const undoRunIdRef = useRef(0);
  const undoDeadlineRef = useRef(0);
  const undoRequestBusyRef = useRef<number | null>(null);
  const eventTimerRef = useRef<number | null>(null);
  const pendingEventRefreshRef = useRef<PendingEventRefresh>({
    list: false,
    tags: false,
    statusLabels: false,
    count: false,
    selectedDetail: false,
    reminderTitles: new Set(),
  });
  const previousConnectionReadyRef = useRef(connectionStatus === "ready");
  const handleEventBatchRef = useRef<(batch: EventBatch) => void>(() => undefined);

  const setTodosState = useCallback((next: Todo[] | ((current: Todo[]) => Todo[])) => {
    const value = typeof next === "function" ? next(todosRef.current) : next;
    todosRef.current = value;
    if (mountedRef.current) {
      setTodos(value);
    }
  }, []);

  const setTagsState = useCallback((next: Tag[] | ((current: Tag[]) => Tag[])) => {
    const value = typeof next === "function" ? next(tagsRef.current) : next;
    tagsRef.current = value;
    if (mountedRef.current) {
      setTags(value);
    }
  }, []);

  const setStatusLabelsState = useCallback(
    (next: StatusLabel[] | ((current: StatusLabel[]) => StatusLabel[])) => {
      const value = typeof next === "function" ? next(statusLabelsRef.current) : next;
      statusLabelsRef.current = value;
      if (mountedRef.current) {
        setStatusLabels(value);
      }
    },
    [],
  );

  const setCountState = useCallback((next: number | null) => {
    incompleteCountRef.current = next;
    if (mountedRef.current) {
      setIncompleteCount(next);
    }
  }, []);

  const setListStatusState = useCallback((next: TodoListStatus) => {
    listStatusRef.current = next;
    if (mountedRef.current) {
      setListStatus(next);
    }
  }, []);

  const setEffectiveSearch = useCallback((next: string) => {
    effectiveSearchRef.current = next;
    if (mountedRef.current) {
      setEffectiveSearchState(next);
    }
  }, []);

  const setFilterMode = useCallback((next: TodoFilterMode) => {
    filterModeRef.current = next;
    if (mountedRef.current) {
      setFilterModeState(next);
    }
  }, []);

  const setIncludedTagIds = useCallback((next: string[] | ((current: string[]) => string[])) => {
    const value = typeof next === "function" ? next(includedTagIdsRef.current) : next;
    includedTagIdsRef.current = value;
    if (mountedRef.current) {
      setIncludedTagIdsState(value);
    }
  }, []);

  const setExcludedTagIds = useCallback((next: string[] | ((current: string[]) => string[])) => {
    const value = typeof next === "function" ? next(excludedTagIdsRef.current) : next;
    excludedTagIdsRef.current = value;
    if (mountedRef.current) {
      setExcludedTagIdsState(value);
    }
  }, []);

  const setSelectedId = useCallback((next: string | null) => {
    selectedIdRef.current = next;
    if (mountedRef.current) {
      setSelectedIdState(next);
    }
  }, []);

  const setSelectedDetail = useCallback((next: TodoDetail | null) => {
    selectedDetailRef.current = next;
    if (mountedRef.current) {
      setSelectedDetailState(next);
    }
  }, []);

  const setDraft = useCallback((next: TodoDraft | null) => {
    draftRef.current = next;
    if (mountedRef.current) {
      setDraftState(next);
    }
  }, []);

  const setInspectorOpen = useCallback((next: boolean) => {
    inspectorOpenRef.current = next;
    if (mountedRef.current) {
      setInspectorOpenState(next);
    }
  }, []);

  const setConflict = useCallback((next: TodoConflictState | null) => {
    conflictRef.current = next;
    if (mountedRef.current) {
      setConflictState(next);
    }
  }, []);

  const setServerUpdate = useCallback((next: TodoServerUpdateState) => {
    serverUpdateRef.current = next;
    if (mountedRef.current) {
      setServerUpdateState(next);
    }
  }, []);

  const setPendingTodoIds = useCallback((next: string[] | ((current: string[]) => string[])) => {
    const value = typeof next === "function" ? next(pendingTodoIdsRef.current) : next;
    pendingTodoIdsRef.current = value;
    if (mountedRef.current) {
      setPendingTodoIdsState(value);
    }
  }, []);

  const setTodoError = useCallback((todoId: string, message: string | null) => {
    const next = { ...todoErrorsRef.current };
    if (message === null) {
      delete next[todoId];
    } else {
      next[todoId] = message;
    }
    todoErrorsRef.current = next;
    if (mountedRef.current) {
      setTodoErrorsState(next);
    }
  }, []);

  const setUndo = useCallback(
    (
      next:
        | TodoUndoState
        | null
        | ((current: TodoUndoState | null) => TodoUndoState | null),
    ) => {
      const value = typeof next === "function" ? next(undoRef.current) : next;
      undoRef.current = value;
      if (mountedRef.current) {
        setUndoState(value);
      }
    },
    [],
  );

  const replaceTodoInList = useCallback(
    (todo: Todo | TodoDetail) => {
      const incoming = todoFromDetail(todo);
      const existing = todosRef.current;
      const current = existing.find((item) => item.id === incoming.id);
      if (current) {
        const next =
          incoming.links === undefined && current.links !== undefined
            ? { ...incoming, links: current.links }
            : incoming;
        setTodosState(existing.map((item) => (item.id === next.id ? next : item)));
      }
    },
    [setTodosState],
  );

  const getIdempotencyKey = useCallback(
    (
      action: IdempotencyAction,
      todoId: string,
      expectedRevision: number,
      payload: Record<string, unknown>,
    ): string => {
      const scope = `${action}:${todoId}`;
      const signature = idempotencySignature(action, todoId, expectedRevision, payload);
      const cached = idempotencyKeysRef.current.get(scope);
      if (cached?.signature === signature) {
        return cached.key;
      }
      const key = createIdempotencyKey();
      idempotencyKeysRef.current.set(scope, { key, signature });
      return key;
    },
    [],
  );

  const clearIdempotencyKey = useCallback(
    (action: IdempotencyAction, todoId: string, key?: string) => {
      const scope = `${action}:${todoId}`;
      const cached = idempotencyKeysRef.current.get(scope);
      if (cached && (key === undefined || cached.key === key)) {
        idempotencyKeysRef.current.delete(scope);
      }
    },
    [],
  );

  const releaseIdempotencyKeyAfterError = useCallback(
    (action: IdempotencyAction, todoId: string, key: string, error: unknown) => {
      if (!shouldRetainIdempotencyKey(error)) {
        clearIdempotencyKey(action, todoId, key);
      }
    },
    [clearIdempotencyKey],
  );

  const persistCacheNow = useCallback(
    (overrides?: { todos?: Todo[]; tags?: Tag[]; count?: number | null }) => {
      const currentSession = sessionRef.current;
      if (!currentSession || !cacheEligibleRef.current) {
        return;
      }
      if (
        effectiveSearchRef.current !== "" ||
        includedTagIdsRef.current.length > 0 ||
        excludedTagIdsRef.current.length > 0
      ) {
        return;
      }
      writeTodoCache(
        {
          saved_at_ms: lastServerSyncAtRef.current || cacheLoadedAtRef.current || Date.now(),
          incomplete_count: overrides?.count ?? incompleteCountRef.current,
          todos: overrides?.todos ?? todosRef.current,
          tags: overrides?.tags ?? tagsRef.current,
        },
        currentSession.workspace.id,
        currentSession.user.id,
      );
    },
    [],
  );

  const refreshTags = useCallback(async (): Promise<Tag[]> => {
    const currentClient = clientRef.current;
    const currentSession = sessionRef.current;
    if (!currentClient || !currentSession) {
      return tagsRef.current;
    }
    const generation = tagsGenerationRef.current + 1;
    tagsGenerationRef.current = generation;
    tagsAbortRef.current?.abort();
    const controller = new AbortController();
    tagsAbortRef.current = controller;
    setTagsLoading(true);
    try {
      const collection = await currentClient.listTags(
        { limit: 200 },
        { signal: controller.signal },
      );
      if (
        generation !== tagsGenerationRef.current ||
        controller.signal.aborted ||
        !mountedRef.current
      ) {
        return tagsRef.current;
      }
      tagOrderRevisionRef.current = collection.revision;
      setTagsState(collection.items);
      setTagsError(null);
      persistCacheNow({ tags: collection.items });
      return collection.items;
    } catch (error) {
      if (generation !== tagsGenerationRef.current || controller.signal.aborted || isCancelled(error)) {
        return tagsRef.current;
      }
      if (mountedRef.current) {
        setTagsError(errorMessage(error));
      }
      return tagsRef.current;
    } finally {
      if (generation === tagsGenerationRef.current && mountedRef.current) {
        setTagsLoading(false);
      }
    }
  }, [persistCacheNow, setTagsState]);

  const refreshStatusLabels = useCallback(async (): Promise<StatusLabel[]> => {
    const currentClient = clientRef.current;
    const currentSession = sessionRef.current;
    if (!currentClient || !currentSession) {
      return statusLabelsRef.current;
    }
    const generation = statusLabelsGenerationRef.current + 1;
    statusLabelsGenerationRef.current = generation;
    statusLabelsAbortRef.current?.abort();
    const controller = new AbortController();
    statusLabelsAbortRef.current = controller;
    setStatusLabelsLoading(true);
    try {
      const items = await currentClient.listStatusLabels({ signal: controller.signal });
      if (
        generation !== statusLabelsGenerationRef.current ||
        controller.signal.aborted ||
        !mountedRef.current
      ) {
        return statusLabelsRef.current;
      }
      setStatusLabelsState(items);
      setStatusLabelsError(null);
      return items;
    } catch (error) {
      if (generation !== statusLabelsGenerationRef.current || controller.signal.aborted || isCancelled(error)) {
        return statusLabelsRef.current;
      }
      if (mountedRef.current) {
        setStatusLabelsError(errorMessage(error));
      }
      return statusLabelsRef.current;
    } finally {
      if (generation === statusLabelsGenerationRef.current && mountedRef.current) {
        setStatusLabelsLoading(false);
      }
    }
  }, [setStatusLabelsState]);

  const refreshIncompleteCount = useCallback(async (): Promise<void> => {
    const currentClient = clientRef.current;
    const currentSession = sessionRef.current;
    if (!currentClient || !currentSession) {
      return;
    }
    const generation = countGenerationRef.current + 1;
    countGenerationRef.current = generation;
    countAbortRef.current?.abort();
    const controller = new AbortController();
    countAbortRef.current = controller;
    const seen = new Set<string>();
    let cursor: string | undefined;
    let count = 0;
    try {
      for (let pageIndex = 0; pageIndex < MAX_COUNT_PAGES; pageIndex += 1) {
        const input: Record<string, unknown> = {
          statuses: ["open", "doing", "waiting", "blocked"],
          limit: 200,
        };
        if (cursor) {
          input.cursor = cursor;
        }
        const page = await currentClient.listTodos(input, { signal: controller.signal });
        for (const item of page.items) {
          if (
            item.workspace_id === currentSession.workspace.id &&
            isIncompleteStatus(item.status) &&
            !seen.has(item.id)
          ) {
            seen.add(item.id);
            count += 1;
          }
        }
        if (!page.has_more || !page.next_cursor || page.next_cursor === cursor) {
          break;
        }
        cursor = page.next_cursor;
      }
      if (
        generation !== countGenerationRef.current ||
        controller.signal.aborted ||
        !mountedRef.current
      ) {
        return;
      }
      setCountState(count);
      cachedCountRef.current = count;
      persistCacheNow({ count });
    } catch (error) {
      if (generation !== countGenerationRef.current || controller.signal.aborted || isCancelled(error)) {
        return;
      }
      if (incompleteCountRef.current === null) {
        setCountState(cachedCountRef.current);
      }
    }
  }, [persistCacheNow, setCountState]);

  const handleSelectedTodoNotFound = useCallback(
    (todoId?: string) => {
      if (todoId && selectedIdRef.current !== todoId) {
        setRefreshNonce((value) => value + 1);
        void refreshIncompleteCount();
        return;
      }
      selectedGenerationRef.current += 1;
      detailSequenceRef.current += 1;
      detailAbortRef.current?.abort();
      detailAbortRef.current = null;
      activitiesSequenceRef.current += 1;
      activitiesAbortRef.current?.abort();
      activitiesAbortRef.current = null;
      setSelectedId(null);
      setSelectedDetail(null);
      setDraft(null);
      setSelectedLoading(false);
      setSelectedError(null);
      setInspectorOpen(false);
      setConflict(null);
      setServerUpdate({ available: false, latest: null, loading: false, error: null });
      setSaveError(null);
      setTagAssociationError(null);
      setActivities([]);
      setActivitiesLoading(false);
      setActivitiesError(null);
      setRefreshNonce((value) => value + 1);
      void refreshIncompleteCount();
    },
    [
      refreshIncompleteCount,
      setConflict,
      setDraft,
      setInspectorOpen,
      setSelectedDetail,
      setSelectedError,
      setSelectedId,
      setServerUpdate,
    ],
  );

  const refreshActivities = useCallback(async (todoId: string) => {
    const currentClient = clientRef.current;
    if (!currentClient || selectedIdRef.current !== todoId) {
      return;
    }
    const selection = selectedGenerationRef.current;
    const sequence = activitiesSequenceRef.current + 1;
    activitiesSequenceRef.current = sequence;
    activitiesAbortRef.current?.abort();
    const controller = new AbortController();
    activitiesAbortRef.current = controller;
    setActivitiesLoading(true);
    setActivitiesError(null);
    try {
      const items = await currentClient.listTodoActivities(
        { todo_id: todoId, limit: ACTIVITY_LIMIT },
        { signal: controller.signal },
      );
      if (
        selection !== selectedGenerationRef.current ||
        sequence !== activitiesSequenceRef.current ||
        selectedIdRef.current !== todoId ||
        controller.signal.aborted ||
        !mountedRef.current
      ) {
        return;
      }
      activitiesRef.current = items;
      setActivities(items);
    } catch (error) {
      if (
        selection !== selectedGenerationRef.current ||
        sequence !== activitiesSequenceRef.current ||
        selectedIdRef.current !== todoId ||
        controller.signal.aborted ||
        isCancelled(error)
      ) {
        return;
      }
      if (isNotFoundError(error)) {
        handleSelectedTodoNotFound(todoId);
        return;
      }
      setActivitiesError(errorMessage(error));
    } finally {
      if (
        sequence === activitiesSequenceRef.current &&
        selectedIdRef.current === todoId &&
        mountedRef.current
      ) {
        setActivitiesLoading(false);
      }
    }
  }, [handleSelectedTodoNotFound]);

  const applySelectedDetail = useCallback(
    (detail: TodoDetail) => {
      setSelectedDetail(detail);
      setDraft(draftFromTodo(detail, timeZoneRef.current));
      setConflict(null);
      setServerUpdate({ available: false, latest: null, loading: false, error: null });
      setSaveError(null);
      setTagAssociationError(null);
      setSelectedError(null);
      replaceTodoInList(detail);
    },
    [replaceTodoInList, setConflict, setDraft, setSelectedDetail, setServerUpdate],
  );

  const beginDetailRequest = useCallback((todoId: string) => {
    const sequence = detailSequenceRef.current + 1;
    detailSequenceRef.current = sequence;
    detailAbortRef.current?.abort();
    const controller = new AbortController();
    detailAbortRef.current = controller;
    return {
      sequence,
      controller,
      todoId,
      selection: selectedGenerationRef.current,
    };
  }, []);

  const isLatestDetailRequest = useCallback(
    (
      request: {
        sequence: number;
        controller: AbortController;
        todoId: string;
        selection: number;
      },
      detail?: TodoDetail,
    ): boolean => {
      if (
        request.sequence !== detailSequenceRef.current ||
        request.controller.signal.aborted ||
        request.selection !== selectedGenerationRef.current ||
        selectedIdRef.current !== request.todoId ||
        !mountedRef.current
      ) {
        return false;
      }
      if (!detail) {
        return true;
      }
      if (detail.id !== request.todoId || detail.workspace_id !== sessionRef.current?.workspace.id) {
        return false;
      }
      return true;
    },
    [],
  );

  const isAcceptableDetailRevision = useCallback(
    (detail: TodoDetail, expectedRevision?: number): boolean => {
      if (expectedRevision !== undefined && detail.revision !== expectedRevision) {
        return false;
      }
      const known = [
        selectedDetailRef.current,
        serverUpdateRef.current.latest,
        conflictRef.current?.latest ?? null,
      ].filter((item): item is TodoDetail => item !== null);
      if (known.some((item) => detail.revision < item.revision)) {
        return false;
      }
      if (
        known.some(
          (item) =>
            detail.revision === item.revision && !sameTodoCoreSnapshot(item, detail),
        )
      ) {
        return false;
      }
      return true;
    },
    [],
  );

  const loadSelectedTodo = useCallback(
    async (todoId: string) => {
      const currentClient = clientRef.current;
      if (!currentClient) {
        return;
      }
      selectedGenerationRef.current += 1;
      activitiesSequenceRef.current += 1;
      activitiesAbortRef.current?.abort();
      const request = beginDetailRequest(todoId);
      setSelectedLoading(true);
      setSelectedError(null);
      setSelectedDetail(null);
      setDraft(null);
      setConflict(null);
      setServerUpdate({ available: false, latest: null, loading: false, error: null });
      setSaveError(null);
      setTagAssociationError(null);
      setActivities([]);
      setActivitiesError(null);
      setActivitiesLoading(false);

      try {
        const detail = await currentClient.getTodo(
          { todo_id: todoId, include_links: true },
          { signal: request.controller.signal },
        );
        if (!isLatestDetailRequest(request, detail)) {
          return;
        }
        if (!isAcceptableDetailRevision(detail)) {
          return;
        }
        applySelectedDetail(detail);
      } catch (error) {
        if (!isLatestDetailRequest(request) || isCancelled(error)) {
          return;
        }
        if (isNotFoundError(error)) {
          handleSelectedTodoNotFound(todoId);
          return;
        }
        setSelectedError(errorMessage(error));
      } finally {
        if (
          request.sequence === detailSequenceRef.current &&
          selectedIdRef.current === todoId &&
          request.selection === selectedGenerationRef.current
        ) {
          setSelectedLoading(false);
        }
      }

      if (
        request.sequence === detailSequenceRef.current &&
        selectedIdRef.current === todoId &&
        request.selection === selectedGenerationRef.current
      ) {
        void refreshActivities(todoId);
      }
    },
    [
      applySelectedDetail,
      beginDetailRequest,
      handleSelectedTodoNotFound,
      isAcceptableDetailRevision,
      isLatestDetailRequest,
      refreshActivities,
      setConflict,
      setDraft,
      setSelectedDetail,
      setServerUpdate,
    ],
  );

  const isDraftDirtyNow = useCallback((): boolean => {
    const detail = selectedDetailRef.current;
    const currentDraft = draftRef.current;
    return Boolean(detail && currentDraft && isDraftDirty(currentDraft, detail, timeZoneRef.current));
  }, []);

  const refreshSelectedDetail = useCallback(
    async (preserveDraft: boolean, expectedRevision?: number) => {
      const currentClient = clientRef.current;
      const todoId = selectedIdRef.current;
      if (!currentClient || !todoId) {
        return;
      }
      const request = beginDetailRequest(todoId);
      try {
        const detail = await currentClient.getTodo(
          { todo_id: todoId, include_links: true },
          { signal: request.controller.signal },
        );
        if (!isLatestDetailRequest(request, detail)) {
          return;
        }
        if (!isAcceptableDetailRevision(detail, expectedRevision)) {
          return;
        }
        const baseline = selectedDetailRef.current;
        const changed = !baseline || !sameTodoDetailSnapshot(baseline, detail);
        setSelectedError(null);
        if (!changed) {
          return;
        }
        if (preserveDraft && isDraftDirtyNow()) {
          setServerUpdate({ available: true, latest: detail, loading: false, error: null });
        } else {
          applySelectedDetail(detail);
        }
        void refreshActivities(todoId);
      } catch (error) {
        if (!isLatestDetailRequest(request) || isCancelled(error)) {
          return;
        }
        if (isNotFoundError(error)) {
          handleSelectedTodoNotFound(todoId);
          return;
        }
        setSelectedError(errorMessage(error));
      }
    },
    [
      applySelectedDetail,
      beginDetailRequest,
      handleSelectedTodoNotFound,
      isAcceptableDetailRevision,
      isDraftDirtyNow,
      isLatestDetailRequest,
      refreshActivities,
      setSelectedError,
      setServerUpdate,
    ],
  );

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  useEffect(() => {
    const timer = window.setInterval(() => {
      setNowMs(Date.now());
    }, 60_000);
    return () => window.clearInterval(timer);
  }, []);

  useEffect(() => {
    listAbortRef.current?.abort();
    loadMoreAbortRef.current?.abort();
    tagsAbortRef.current?.abort();
    countAbortRef.current?.abort();
    detailAbortRef.current?.abort();
    activitiesAbortRef.current?.abort();
    detailSequenceRef.current += 1;
    activitiesSequenceRef.current += 1;
    if (eventTimerRef.current !== null) {
      window.clearTimeout(eventTimerRef.current);
      eventTimerRef.current = null;
    }
    if (tagAutoTimerRef.current !== null) {
      window.clearTimeout(tagAutoTimerRef.current);
      tagAutoTimerRef.current = null;
    }
    if (undoTimerRef.current !== null) {
      window.clearTimeout(undoTimerRef.current);
      undoTimerRef.current = null;
    }

    let active = true;
    const hydrateIdentityState = () => {
      if (!active) {
        return;
      }
      setUndo(null);
      setTodosState([]);
      setTagsState([]);
      tagOrderRevisionRef.current = 1;
      setTagsError(null);
      setTagsLoading(false);
      setStatusLabelsState([]);
      setStatusLabelsError(null);
      setStatusLabelsLoading(false);
      setCountState(null);
      setListStatusState("idle");
      setListError(null);
      setStaleAtMs(null);
      setLastSyncedAtMs(null);
      setHasMore(false);
      hasMoreRef.current = false;
      nextCursorRef.current = null;
      setLoadingMore(false);
      setLoadMoreError(null);
      setSearchTextState("");
      setEffectiveSearch("");
      setFilterMode("all");
      setIncludedTagIds([]);
      setExcludedTagIds([]);
      setSelectedId(null);
      setSelectedDetail(null);
      setSelectedLoading(false);
      setSelectedError(null);
      setInspectorOpen(false);
      setDraft(null);
      setSaving(false);
      savingRef.current = false;
      setSaveError(null);
      setConflict(null);
      setServerUpdate({ available: false, latest: null, loading: false, error: null });
      setActivities([]);
      activitiesRef.current = [];
      setActivitiesLoading(false);
      setActivitiesError(null);
      setTagAssociationError(null);
      setPendingTodoIds([]);
      todoErrorsRef.current = {};
      setTodoErrorsState({});
      lastQuerySignatureRef.current = null;
      lastQueryAttemptedRef.current = false;
      lastServerSyncAtRef.current = 0;
      cacheLoadedAtRef.current = 0;
      cacheEligibleRef.current = false;
      cachedCountRef.current = null;
      idempotencyKeysRef.current.clear();
      previousConnectionReadyRef.current = connectionStatusRef.current === "ready";
      setHydratedKey(null);

      if (!identityKey) {
        return;
      }

      const cached = readTodoCache(workspaceId ?? "", userId ?? "");
      if (cached) {
        setTodosState(cached.todos);
        setTagsState(cached.tags);
        setCountState(cached.incomplete_count);
        cachedCountRef.current = cached.incomplete_count;
        cacheLoadedAtRef.current = cached.saved_at_ms;
        setStaleAtMs(cached.saved_at_ms);
        setLastSyncedAtMs(cached.saved_at_ms);
        setListStatusState("refreshing");
        lastQuerySignatureRef.current = EMPTY_QUERY_SIGNATURE;
      }
      setHydratedKey(identityKey);
    };
    queueMicrotask(hydrateIdentityState);

    return () => {
      active = false;
      listAbortRef.current?.abort();
      loadMoreAbortRef.current?.abort();
      tagsAbortRef.current?.abort();
      statusLabelsAbortRef.current?.abort();
      countAbortRef.current?.abort();
      detailAbortRef.current?.abort();
      activitiesAbortRef.current?.abort();
      detailSequenceRef.current += 1;
      activitiesSequenceRef.current += 1;
    };
  }, [
    identityKey,
    setConflict,
    setCountState,
    setDraft,
    setEffectiveSearch,
    setExcludedTagIds,
    setFilterMode,
    setIncludedTagIds,
    setInspectorOpen,
    setListStatusState,
    setPendingTodoIds,
    setSelectedDetail,
    setSelectedId,
    setServerUpdate,
    setStatusLabelsState,
    setTagsState,
    setTodosState,
    setUndo,
    userId,
    workspaceId,
  ]);

  useEffect(() => {
    if (hydratedKey !== identityKey || !identityKey) {
      return;
    }
    let active = true;
    queueMicrotask(() => {
      if (!active) {
        return;
      }
      void refreshTags();
      void refreshStatusLabels();
      void refreshIncompleteCount();
    });
    return () => {
      active = false;
    };
  }, [hydratedKey, identityKey, refreshIncompleteCount, refreshStatusLabels, refreshTags]);

  useEffect(() => {
    if (hydratedKey !== identityKey || !identityKey) {
      return;
    }
    const normalized = searchText.trim();
    if (normalized === "") {
      setEffectiveSearch("");
      return;
    }
    const timer = window.setTimeout(() => {
      setEffectiveSearch(normalized);
    }, SEARCH_DEBOUNCE_MS);
    return () => window.clearTimeout(timer);
  }, [hydratedKey, identityKey, searchText, setEffectiveSearch]);

  useEffect(() => {
    if (hydratedKey !== identityKey) {
      return;
    }
    const validIds = new Set(tagsRef.current.map((tag) => tag.id));
    const nextIncluded = includedTagIdsRef.current.filter((id) => validIds.has(id));
    const nextExcluded = excludedTagIdsRef.current.filter((id) => validIds.has(id));
    if (nextIncluded.length !== includedTagIdsRef.current.length) {
      setIncludedTagIds(nextIncluded);
    }
    if (nextExcluded.length !== excludedTagIdsRef.current.length) {
      setExcludedTagIds(nextExcluded);
    }
  }, [hydratedKey, identityKey, setExcludedTagIds, setIncludedTagIds, tags]);

  const includedKeys = useMemo(
    () =>
      includedTagIds
        .map((id) => tags.find((tag) => tag.id === id)?.normalized_key)
        .filter((key): key is string => Boolean(key))
        .sort(),
    [includedTagIds, tags],
  );
  const excludedKeys = useMemo(
    () =>
      excludedTagIds
        .map((id) => tags.find((tag) => tag.id === id)?.normalized_key)
        .filter((key): key is string => Boolean(key))
        .sort(),
    [excludedTagIds, tags],
  );
  const querySignature = useMemo(
    () => makeQuerySignature(effectiveSearch, filterMode, includedKeys, excludedKeys),
    [effectiveSearch, excludedKeys, filterMode, includedKeys],
  );

  useEffect(() => {
    if (hydratedKey !== identityKey || !identityKey) {
      return;
    }
    const currentClient = clientRef.current;
    if (!currentClient) {
      return;
    }
    const generation = listGenerationRef.current + 1;
    listGenerationRef.current = generation;
    listAbortRef.current?.abort();
    loadMoreAbortRef.current?.abort();
    const controller = new AbortController();
    listAbortRef.current = controller;
    const queryChanged = lastQuerySignatureRef.current !== querySignature;
    const isDefaultQuery = querySignature === EMPTY_QUERY_SIGNATURE;

    if (queryChanged) {
      setTodosState([]);
      setHasMore(false);
      hasMoreRef.current = false;
      nextCursorRef.current = null;
      setLoadMoreError(null);
      setStaleAtMs(null);
    }
    const hasExistingItems = todosRef.current.length > 0 && !queryChanged;
    setListStatusState(hasExistingItems ? "refreshing" : "loading");
    setListError(null);
    setLoadingMore(false);
    lastQueryAttemptedRef.current = true;
    lastQuerySignatureRef.current = querySignature;

    const input: Record<string, unknown> = { limit: 50 };
    if (effectiveSearch) {
      input.q = effectiveSearch;
    }
    if (includedKeys.length > 0) {
      if (filterMode === "all") {
        input.tags_all = includedKeys;
      } else {
        input.tags_any = includedKeys;
      }
    }
    if (excludedKeys.length > 0) {
      input.tags_none = excludedKeys;
    }
    lastQueryInputRef.current = input;

    void (async () => {
      try {
        const page: TodoPage = await currentClient.listTodos(input, {
          signal: controller.signal,
        });
        if (
          generation !== listGenerationRef.current ||
          controller.signal.aborted ||
          !mountedRef.current
        ) {
          return;
        }
        const items = dedupeTodosById(page.items);
        setTodosState(items);
        setHasMore(page.has_more);
        hasMoreRef.current = page.has_more;
        nextCursorRef.current = page.next_cursor;
        setListStatusState("ready");
        setListError(null);
        setStaleAtMs(null);
        const syncedAt = Date.now();
        lastServerSyncAtRef.current = syncedAt;
        setLastSyncedAtMs(syncedAt);
        cacheEligibleRef.current = isDefaultQuery;
        if (isDefaultQuery) {
          persistCacheNow({ todos: items });
        }
      } catch (error) {
        if (
          generation !== listGenerationRef.current ||
          controller.signal.aborted ||
          isCancelled(error) ||
          !mountedRef.current
        ) {
          return;
        }
        if (todosRef.current.length > 0 && !queryChanged) {
          setListStatusState("stale");
          setListError(errorMessage(error));
          setStaleAtMs(
            cacheLoadedAtRef.current || lastServerSyncAtRef.current || Date.now(),
          );
        } else {
          setListStatusState("error");
          setListError(errorMessage(error));
        }
      }
    })();
  }, [
    effectiveSearch,
    excludedKeys,
    filterMode,
    hydratedKey,
    identityKey,
    includedKeys,
    persistCacheNow,
    querySignature,
    refreshNonce,
    setListStatusState,
    setTodosState,
  ]);

  const refreshAll = useCallback(() => {
    setRefreshNonce((value) => value + 1);
    void refreshTags();
    void refreshStatusLabels();
    void refreshIncompleteCount();
    if (selectedIdRef.current) {
      void refreshSelectedDetail(true);
    }
  }, [refreshIncompleteCount, refreshSelectedDetail, refreshStatusLabels, refreshTags]);

  useEffect(() => {
    const ready = connectionStatus === "ready";
    const wasReady = previousConnectionReadyRef.current;
    previousConnectionReadyRef.current = ready;
    if (!ready || wasReady || hydratedKey !== identityKey || !lastQueryAttemptedRef.current) {
      return;
    }
    refreshAll();
  }, [connectionStatus, hydratedKey, identityKey, refreshAll]);

  const setSearchText = useCallback(
    (value: string) => {
      setSearchTextState(value);
      if (value.trim() === "") {
        setEffectiveSearch("");
      }
    },
    [setEffectiveSearch],
  );

  const toggleTagFilter = useCallback(
    (tagId: string, exclude: boolean) => {
      if (exclude) {
        if (excludedTagIdsRef.current.includes(tagId)) {
          setExcludedTagIds((current) => current.filter((id) => id !== tagId));
        } else {
          setExcludedTagIds((current) =>
            current.includes(tagId) ? current : [...current, tagId],
          );
          setIncludedTagIds((current) => current.filter((id) => id !== tagId));
        }
        return;
      }
      if (includedTagIdsRef.current.includes(tagId)) {
        setIncludedTagIds((current) => current.filter((id) => id !== tagId));
      } else {
        setIncludedTagIds((current) => (current.includes(tagId) ? current : [...current, tagId]));
        setExcludedTagIds((current) => current.filter((id) => id !== tagId));
      }
    },
    [setExcludedTagIds, setIncludedTagIds],
  );

  const clearFilters = useCallback(() => {
    setSearchTextState("");
    setEffectiveSearch("");
    setFilterMode("all");
    setIncludedTagIds([]);
    setExcludedTagIds([]);
  }, [setEffectiveSearch, setExcludedTagIds, setFilterMode, setIncludedTagIds]);

  const loadMore = useCallback(() => {
    const currentClient = clientRef.current;
    if (
      !currentClient ||
      !hasMoreRef.current ||
      !nextCursorRef.current ||
      loadingMore
    ) {
      return;
    }
    const generation = listGenerationRef.current;
    const signature = lastQuerySignatureRef.current;
    const cursor = nextCursorRef.current;
    loadMoreAbortRef.current?.abort();
    const controller = new AbortController();
    loadMoreAbortRef.current = controller;
    setLoadingMore(true);
    setLoadMoreError(null);
    void (async () => {
      try {
        const page = await currentClient.listTodos(
          { ...lastQueryInputRef.current, cursor },
          { signal: controller.signal },
        );
        if (
          generation !== listGenerationRef.current ||
          signature !== lastQuerySignatureRef.current ||
          controller.signal.aborted ||
          !mountedRef.current
        ) {
          return;
        }
        setTodosState((current) => dedupeTodosById([...current, ...page.items]));
        setHasMore(page.has_more);
        hasMoreRef.current = page.has_more;
        nextCursorRef.current = page.next_cursor;
        if (cacheEligibleRef.current) {
          persistCacheNow({ todos: todosRef.current });
        }
      } catch (error) {
        if (
          generation !== listGenerationRef.current ||
          controller.signal.aborted ||
          isCancelled(error)
        ) {
          return;
        }
        setLoadMoreError(errorMessage(error));
      } finally {
        if (generation === listGenerationRef.current && mountedRef.current) {
          setLoadingMore(false);
        }
      }
    })();
  }, [loadingMore, persistCacheNow, setTodosState]);

  const createTodo = useCallback(
    async (input: CreateTodoInput, options: IdempotentRequestOptions): Promise<Todo> => {
      const currentClient = clientRef.current;
      if (!currentClient) {
        throw new Error("本地服务尚未连接");
      }
      const created = await currentClient.createTodo(input, options);
      if (cacheEligibleRef.current) {
        setTodosState((current) => dedupeTodosById([created, ...current]));
        persistCacheNow({ todos: todosRef.current });
      }
      void refreshIncompleteCount();
      setRefreshNonce((value) => value + 1);
      return created;
    },
    [persistCacheNow, refreshIncompleteCount, setTodosState],
  );

  const commitServerDetail = useCallback(
    (detail: TodoDetail) => {
      setSelectedDetail(detail);
      replaceTodoInList(detail);
      if (cacheEligibleRef.current) {
        persistCacheNow({ todos: todosRef.current });
      }
    },
    [persistCacheNow, replaceTodoInList, setSelectedDetail],
  );

  const commitServerTodo = useCallback(
    (todo: Todo) => {
      const links = selectedDetailRef.current?.links ?? [];
      commitServerDetail({ ...todo, links });
    },
    [commitServerDetail],
  );

  const applyTagTransformToLocalData = useCallback(
    (
      transformTags: (tags: Tag[]) => Tag[],
      transformDraftTagIds?: (tagIds: string[]) => string[],
    ) => {
      const detail = selectedDetailRef.current;
      if (detail) {
        setSelectedDetail({ ...detail, tags: transformTags(detail.tags) });
      }
      setTodosState((current) =>
        current.map((todo) => ({ ...todo, tags: transformTags(todo.tags) })),
      );
      const currentDraft = draftRef.current;
      if (currentDraft && transformDraftTagIds) {
        const nextTagIds = transformDraftTagIds(currentDraft.tagIds);
        if (!sameStringSet(currentDraft.tagIds, nextTagIds)) {
          setDraft({ ...currentDraft, tagIds: nextTagIds });
        }
      }
      if (cacheEligibleRef.current) {
        persistCacheNow({ todos: todosRef.current });
      }
    },
    [persistCacheNow, setDraft, setSelectedDetail, setTodosState],
  );

  const reorderTags = useCallback(
    async (tagIds: string[], options?: RequestOptions): Promise<Tag[]> => {
      const currentClient = clientRef.current;
      if (!currentClient) {
        throw new Error("本地服务尚未连接");
      }
      const collection = await currentClient.reorderTags(
        {
          tag_ids: tagIds,
          expected_revision: tagOrderRevisionRef.current,
        },
        options,
      );
      tagOrderRevisionRef.current = collection.revision;
      setTagsState(collection.items);
      const order = new Map(collection.items.map((tag, index) => [tag.id, index]));
      applyTagTransformToLocalData((items) =>
        [...items].sort((left, right) => {
          const leftIndex = order.get(left.id) ?? Number.MAX_SAFE_INTEGER;
          const rightIndex = order.get(right.id) ?? Number.MAX_SAFE_INTEGER;
          return leftIndex - rightIndex || left.id.localeCompare(right.id);
        }),
      );
      return collection.items;
    },
    [applyTagTransformToLocalData, setTagsState],
  );

  const handleRevisionConflict = useCallback(
    async (attemptedRevision: number): Promise<void> => {
      const todoId = selectedIdRef.current;
      const currentClient = clientRef.current;
      if (!todoId || !currentClient) {
        return;
      }
      const request = beginDetailRequest(todoId);
      let latest: TodoDetail | null = null;
      let message = "待办已被其他操作更新。草稿已保留，可基于最新版本重试。";
      try {
        latest = await currentClient.getTodo(
          { todo_id: todoId, include_links: true },
          { signal: request.controller.signal },
        );
        if (!isLatestDetailRequest(request, latest)) {
          return;
        }
        if (!isAcceptableDetailRevision(latest)) {
          latest = null;
          message = "待办已被更新，但读取到的最新版本早于当前版本，请重新刷新。";
        } else {
          void refreshActivities(todoId);
        }
      } catch (error) {
        if (!isLatestDetailRequest(request) || isCancelled(error)) {
          return;
        }
        if (isNotFoundError(error)) {
          handleSelectedTodoNotFound(todoId);
          return;
        }
        message = `待办已被更新，但读取最新版本失败：${errorMessage(error)}`;
      }
      if (selectedIdRef.current !== todoId) {
        return;
      }
      setConflict({ latest, attemptedRevision, message });
      if (latest) {
        setServerUpdate({ available: true, latest, loading: false, error: null });
      }
      notifyRef.current(message);
    },
    [
      beginDetailRequest,
      handleSelectedTodoNotFound,
      isAcceptableDetailRevision,
      isLatestDetailRequest,
      refreshActivities,
      setConflict,
      setServerUpdate,
    ],
  );

  const commitDraftAfterSave = useCallback(
    (savedDraft: TodoDraft) => {
      const finalDetail = selectedDetailRef.current;
      const currentDraft = draftRef.current;
      if (!finalDetail || !currentDraft) {
        return;
      }
      setDraft(reconcileDraftAfterSave(savedDraft, currentDraft, finalDetail, timeZoneRef.current));
    },
    [setDraft],
  );

  const saveDraftInternal = useCallback(
    async (options: { forceAll?: boolean; baseOverride?: TodoDetail } = {}): Promise<void> => {
      if (savingRef.current) {
        return;
      }
      const currentClient = clientRef.current;
      const todoId = selectedIdRef.current;
      const currentDraft = draftRef.current;
      if (!currentClient || !todoId || !currentDraft) {
        return;
      }
      savingRef.current = true;
      setSaving(true);
      setSaveError(null);
      setTagAssociationError(null);
      if (tagAutoTimerRef.current !== null) {
        window.clearTimeout(tagAutoTimerRef.current);
        tagAutoTimerRef.current = null;
      }
      if (tagSavePromiseRef.current) {
        await tagSavePromiseRef.current.catch(() => undefined);
      }
      const base = options.baseOverride ?? selectedDetailRef.current;
      if (!base) {
        savingRef.current = false;
        setSaving(false);
        return;
      }
      const savedDraft = draftRef.current ?? currentDraft;
      let serverUpdated = false;
      try {
        const updateInput = buildUpdateTodoInput(
          todoId,
          base.revision,
          savedDraft,
          base,
          timeZoneRef.current,
          { forceAll: options.forceAll },
        );
        const desiredTagIds = [...savedDraft.tagIds];
        let serverTodo: Todo = base;

        if (updateInput) {
          serverTodo = await currentClient.updateTodo(updateInput);
          serverUpdated = true;
          commitServerTodo(serverTodo);
        }

        const baseTags = serverTodo.tags.map((tag) => tag.id);
        if (!sameStringSet(desiredTagIds, baseTags)) {
          const tagUpdated = await currentClient.replaceTodoTags({
            todo_id: todoId,
            expected_revision: serverTodo.revision,
            tag_ids: desiredTagIds,
          });
          serverTodo = tagUpdated;
          serverUpdated = true;
          commitServerTodo(serverTodo);
        }

        if (!serverUpdated) {
          setSaveError("没有需要保存的更改");
          return;
        }
        commitDraftAfterSave(savedDraft);
        const finalDetail = selectedDetailRef.current;
        const currentDraft = draftRef.current;
        if (
          finalDetail &&
          currentDraft &&
          !sameStringSet(
            currentDraft.tagIds,
            finalDetail.tags.map((tag) => tag.id),
          )
        ) {
          if (tagAutoTimerRef.current !== null) {
            window.clearTimeout(tagAutoTimerRef.current);
          }
          tagAutoTimerRef.current = window.setTimeout(() => {
            tagAutoTimerRef.current = null;
            void tagAssociationRunnerRef.current();
          }, 0);
        }
        setConflict(null);
        setServerUpdate({ available: false, latest: null, loading: false, error: null });
        setTagAssociationError(null);
        setRefreshNonce((value) => value + 1);
        void refreshActivities(todoId);
        notifyRef.current("已保存待办");
      } catch (error) {
        if (isRevisionConflict(error)) {
          await handleRevisionConflict(base.revision);
        } else if (
          serverUpdated &&
          error instanceof Error &&
          !isWorkbenchError(error)
        ) {
          setSaveError(errorMessage(error));
        } else {
          const message = errorMessage(error);
          setSaveError(message);
          notifyRef.current(message);
        }
      } finally {
        savingRef.current = false;
        if (mountedRef.current) {
          setSaving(false);
        }
      }
    },
    [
      commitDraftAfterSave,
      commitServerTodo,
      handleRevisionConflict,
      refreshActivities,
      setConflict,
      setServerUpdate,
    ],
  );

  const retryConflict = useCallback(async (): Promise<void> => {
    const current = conflictRef.current;
    if (!current?.latest || !selectedIdRef.current) {
      return;
    }
    const latest = current.latest;
    setSelectedDetail(latest);
    replaceTodoInList(latest);
    setConflict(null);
    await saveDraftInternal({ forceAll: true, baseOverride: latest });
  }, [replaceTodoInList, saveDraftInternal, setConflict, setSelectedDetail]);

  const reloadLatest = useCallback(async (): Promise<void> => {
    const currentClient = clientRef.current;
    const todoId = selectedIdRef.current;
    if (!currentClient || !todoId) {
      return;
    }
    const request = beginDetailRequest(todoId);
    setServerUpdate({
      available: true,
      latest: serverUpdateRef.current.latest,
      loading: true,
      error: null,
    });
    try {
      const detail = await currentClient.getTodo(
        { todo_id: todoId, include_links: true },
        { signal: request.controller.signal },
      );
      if (!isLatestDetailRequest(request, detail) || !isAcceptableDetailRevision(detail)) {
        return;
      }
      applySelectedDetail(detail);
      void refreshActivities(todoId);
    } catch (error) {
      if (!isLatestDetailRequest(request) || isCancelled(error)) {
        return;
      }
      if (isNotFoundError(error)) {
        handleSelectedTodoNotFound(todoId);
        return;
      }
      const message = errorMessage(error);
      setSelectedError(message);
      setServerUpdate({
        available: true,
        latest: serverUpdateRef.current.latest,
        loading: false,
        error: message,
      });
    }
  }, [
    applySelectedDetail,
    beginDetailRequest,
    handleSelectedTodoNotFound,
    isAcceptableDetailRevision,
    isLatestDetailRequest,
    refreshActivities,
    setSelectedError,
    setServerUpdate,
  ]);

  const discardAndReload = useCallback(async (): Promise<void> => {
    if (tagAutoTimerRef.current !== null) {
      window.clearTimeout(tagAutoTimerRef.current);
      tagAutoTimerRef.current = null;
    }
    setConflict(null);
    await reloadLatest();
  }, [reloadLatest, setConflict]);

  const viewLatest = useCallback(async (): Promise<void> => {
    const currentClient = clientRef.current;
    const todoId = selectedIdRef.current;
    if (!currentClient || !todoId) {
      return;
    }
    const request = beginDetailRequest(todoId);
    setServerUpdate({
      available: true,
      latest: serverUpdateRef.current.latest,
      loading: true,
      error: null,
    });
    try {
      const detail = await currentClient.getTodo(
        { todo_id: todoId, include_links: true },
        { signal: request.controller.signal },
      );
      if (!isLatestDetailRequest(request, detail) || !isAcceptableDetailRevision(detail)) {
        return;
      }
      setSelectedError(null);
      setServerUpdate({ available: true, latest: detail, loading: false, error: null });
    } catch (error) {
      if (!isLatestDetailRequest(request) || isCancelled(error)) {
        return;
      }
      if (isNotFoundError(error)) {
        handleSelectedTodoNotFound(todoId);
        return;
      }
      const message = errorMessage(error);
      setSelectedError(message);
      setServerUpdate({
        available: true,
        latest: serverUpdateRef.current.latest,
        loading: false,
        error: message,
      });
    }
  }, [
    beginDetailRequest,
    handleSelectedTodoNotFound,
    isAcceptableDetailRevision,
    isLatestDetailRequest,
    setSelectedError,
    setServerUpdate,
  ]);

  const dismissServerUpdate = useCallback(() => {
    setServerUpdate({ available: false, latest: null, loading: false, error: null });
  }, [setServerUpdate]);

  const undoCompletion = useCallback(async (): Promise<void> => {
    const current = undoRef.current;
    const currentClient = clientRef.current;
    if (!current || !currentClient) {
      return;
    }
    const runId = undoRunIdRef.current;
    if (undoRequestBusyRef.current === runId || current.busy) {
      return;
    }
    if (undoDeadlineRef.current === 0 || Date.now() >= undoDeadlineRef.current) {
      setUndo(null);
      return;
    }
    const deadline = undoDeadlineRef.current;
    const todoId = current.todo.id;
    const expectedRevision = current.todo.revision;
    const key = getIdempotencyKey("todo.reopen.undo", todoId, expectedRevision, {});
    undoRequestBusyRef.current = runId;
    setUndo({ ...current, busy: true, error: null });
    setPendingTodoIds((ids) => (ids.includes(todoId) ? ids : [...ids, todoId]));
    try {
      const reopened = await currentClient.reopenTodo(
        { todo_id: todoId, expected_revision: expectedRevision },
        { idempotencyKey: key },
      );
      clearIdempotencyKey("todo.reopen.undo", todoId, key);
      const sameRun = runId === undoRunIdRef.current;
      if (sameRun) {
        if (undoTimerRef.current !== null) {
          window.clearTimeout(undoTimerRef.current);
          undoTimerRef.current = null;
        }
        undoDeadlineRef.current = 0;
        const activeUndo = undoRef.current;
        if (
          activeUndo?.todo.id === todoId &&
          activeUndo.todo.revision === expectedRevision
        ) {
          setUndo(null);
        }
      }
      if (selectedIdRef.current === reopened.id) {
        commitServerTodo(reopened);
        if (draftRef.current && draftRef.current.status === current.todo.status) {
          setDraft({ ...draftRef.current, status: "open" });
        }
        void refreshActivities(reopened.id);
      } else {
        replaceTodoInList(reopened);
      }
      void refreshIncompleteCount();
      setRefreshNonce((value) => value + 1);
      notifyRef.current(`已重新打开「${reopened.title}」`);
    } catch (error) {
      releaseIdempotencyKeyAfterError("todo.reopen.undo", todoId, key, error);
      const sameRun = runId === undoRunIdRef.current;
      const activeUndo = undoRef.current;
      const sameUndo =
        activeUndo?.todo.id === todoId &&
        activeUndo.todo.revision === expectedRevision;
      const withinWindow =
        sameRun &&
        Boolean(sameUndo) &&
        undoDeadlineRef.current === deadline &&
        Date.now() < deadline;
      const message = isRevisionConflict(error)
        ? "待办已有新修改，无法自动撤销；可重新打开列表中的待办。"
        : errorMessage(error);
      if (withinWindow && activeUndo) {
        setUndo({
          ...activeUndo,
          busy: false,
          retryable: !isRevisionConflict(error),
          error: message,
        });
        if (isRevisionConflict(error)) {
          void refreshSelectedDetail(true);
        }
      } else if (sameRun) {
        notifyRef.current(message);
      }
    } finally {
      if (undoRequestBusyRef.current === runId) {
        undoRequestBusyRef.current = null;
      }
      setPendingTodoIds((ids) => ids.filter((id) => id !== todoId));
    }
  }, [
    clearIdempotencyKey,
    commitServerTodo,
    getIdempotencyKey,
    refreshActivities,
    refreshIncompleteCount,
    refreshSelectedDetail,
    releaseIdempotencyKeyAfterError,
    replaceTodoInList,
    setDraft,
    setPendingTodoIds,
    setUndo,
  ]);

  const startUndo = useCallback(
    (todo: Todo) => {
      if (undoTimerRef.current !== null) {
        window.clearTimeout(undoTimerRef.current);
      }
      undoRunIdRef.current += 1;
      const runId = undoRunIdRef.current;
      undoDeadlineRef.current = Date.now() + UNDO_DURATION_MS;
      setUndo({ todo, error: null, busy: false, retryable: true });
      undoTimerRef.current = window.setTimeout(() => {
        undoTimerRef.current = null;
        if (undoRunIdRef.current !== runId) {
          return;
        }
        undoDeadlineRef.current = 0;
        setUndo((current) =>
          current?.todo.id === todo.id && current.todo.revision === todo.revision
            ? null
            : current,
        );
      }, UNDO_DURATION_MS);
    },
    [setUndo],
  );

  const completeTodo = useCallback(
    async (todo: Todo): Promise<void> => {
      const currentClient = clientRef.current;
      if (!currentClient || pendingTodoIdsRef.current.includes(todo.id)) {
        return;
      }
      if (!isIncompleteStatus(todo.status)) {
        await undoCompletion();
        return;
      }
      const key = getIdempotencyKey("todo.complete", todo.id, todo.revision, {});
      setPendingTodoIds((current) => [...current, todo.id]);
      setTodoError(todo.id, null);
      try {
        const completed = await currentClient.completeTodo(
          { todo_id: todo.id, expected_revision: todo.revision },
          { idempotencyKey: key },
        );
        clearIdempotencyKey("todo.complete", todo.id, key);
        replaceTodoInList(completed);
        if (selectedIdRef.current === completed.id) {
          if (isDraftDirtyNow()) {
            setServerUpdate({
              available: true,
              latest: { ...completed, links: selectedDetailRef.current?.links ?? [] },
              loading: false,
              error: null,
            });
          } else {
            commitServerTodo(completed);
          }
          void refreshActivities(completed.id);
        }
        startUndo(completed);
        void refreshIncompleteCount();
        setRefreshNonce((value) => value + 1);
        notifyRef.current(`已完成「${completed.title}」`);
      } catch (error) {
        releaseIdempotencyKeyAfterError("todo.complete", todo.id, key, error);
        if (isRevisionConflict(error)) {
          const trackSelected = selectedIdRef.current === todo.id;
          const request = trackSelected ? beginDetailRequest(todo.id) : null;
          try {
            const latest = await currentClient.getTodo(
              { todo_id: todo.id, include_links: true },
              request ? { signal: request.controller.signal } : undefined,
            );
            if (
              !request ||
              (isLatestDetailRequest(request, latest) && isAcceptableDetailRevision(latest))
            ) {
              replaceTodoInList(latest);
              if (selectedIdRef.current === latest.id) {
                if (isDraftDirtyNow()) {
                  setServerUpdate({
                    available: true,
                    latest,
                    loading: false,
                    error: null,
                  });
                } else {
                  applySelectedDetail(latest);
                }
              }
              setTodoError(todo.id, "待办已更新，已载入最新版本，请重试");
            } else {
              setTodoError(todo.id, "待办已更新，请刷新后重试");
            }
          } catch (latestError) {
            if (isNotFoundError(latestError)) {
              handleSelectedTodoNotFound(todo.id);
            } else {
              setTodoError(todo.id, errorMessage(error));
            }
          }
        } else {
          setTodoError(todo.id, errorMessage(error));
        }
        notifyRef.current(errorMessage(error));
      } finally {
        setPendingTodoIds((current) => current.filter((id) => id !== todo.id));
      }
    },
    [
      applySelectedDetail,
      beginDetailRequest,
      clearIdempotencyKey,
      commitServerTodo,
      getIdempotencyKey,
      handleSelectedTodoNotFound,
      isAcceptableDetailRevision,
      isDraftDirtyNow,
      isLatestDetailRequest,
      refreshActivities,
      refreshIncompleteCount,
      releaseIdempotencyKeyAfterError,
      replaceTodoInList,
      setPendingTodoIds,
      setServerUpdate,
      setTodoError,
      startUndo,
      undoCompletion,
    ],
  );

  const reopenTodo = useCallback(
    async (todo: Todo): Promise<void> => {
      const currentClient = clientRef.current;
      if (!currentClient || pendingTodoIdsRef.current.includes(todo.id)) {
        return;
      }
      const key = getIdempotencyKey("todo.reopen", todo.id, todo.revision, {});
      setPendingTodoIds((current) => [...current, todo.id]);
      setTodoError(todo.id, null);
      try {
        const reopened = await currentClient.reopenTodo(
          { todo_id: todo.id, expected_revision: todo.revision },
          { idempotencyKey: key },
        );
        clearIdempotencyKey("todo.reopen", todo.id, key);
        replaceTodoInList(reopened);
        if (undoRef.current?.todo.id === reopened.id) {
          if (undoTimerRef.current !== null) {
            window.clearTimeout(undoTimerRef.current);
            undoTimerRef.current = null;
          }
          undoDeadlineRef.current = 0;
          undoRunIdRef.current += 1;
          setUndo(null);
        }
        if (selectedIdRef.current === reopened.id) {
          commitServerTodo(reopened);
          if (draftRef.current && draftRef.current.status === todo.status) {
            setDraft({ ...draftRef.current, status: "open" });
          }
          void refreshActivities(reopened.id);
        }
        void refreshIncompleteCount();
        setRefreshNonce((value) => value + 1);
        notifyRef.current(`已重新打开「${reopened.title}」`);
      } catch (error) {
        releaseIdempotencyKeyAfterError("todo.reopen", todo.id, key, error);
        if (isRevisionConflict(error)) {
          const trackSelected = selectedIdRef.current === todo.id;
          const request = trackSelected ? beginDetailRequest(todo.id) : null;
          try {
            const latest = await currentClient.getTodo(
              { todo_id: todo.id, include_links: true },
              request ? { signal: request.controller.signal } : undefined,
            );
            if (
              !request ||
              (isLatestDetailRequest(request, latest) && isAcceptableDetailRevision(latest))
            ) {
              replaceTodoInList(latest);
              if (
                selectedIdRef.current === latest.id &&
                !isDraftDirtyNow()
              ) {
                applySelectedDetail(latest);
              }
              setTodoError(todo.id, "待办已更新，已载入最新版本，请重试");
            } else {
              setTodoError(todo.id, "待办已更新，请刷新后重试");
            }
          } catch (latestError) {
            if (isNotFoundError(latestError)) {
              handleSelectedTodoNotFound(todo.id);
            } else {
              setTodoError(todo.id, errorMessage(error));
            }
          }
        } else {
          setTodoError(todo.id, errorMessage(error));
        }
        notifyRef.current(errorMessage(error));
      } finally {
        setPendingTodoIds((current) => current.filter((id) => id !== todo.id));
      }
    },
    [
      applySelectedDetail,
      beginDetailRequest,
      clearIdempotencyKey,
      commitServerTodo,
      getIdempotencyKey,
      handleSelectedTodoNotFound,
      isAcceptableDetailRevision,
      isDraftDirtyNow,
      isLatestDetailRequest,
      refreshActivities,
      refreshIncompleteCount,
      releaseIdempotencyKeyAfterError,
      replaceTodoInList,
      setDraft,
      setPendingTodoIds,
      setTodoError,
      setUndo,
    ],
  );

  const reopenSelected = useCallback(async (): Promise<void> => {
    const currentClient = clientRef.current;
    const todoId = selectedIdRef.current;
    const detail = selectedDetailRef.current;
    if (!currentClient || !todoId || !detail || isIncompleteStatus(detail.status)) {
      return;
    }
    const key = getIdempotencyKey("todo.reopen", todoId, detail.revision, {});
    setPendingTodoIds((current) => (current.includes(todoId) ? current : [...current, todoId]));
    setSaveError(null);
    try {
      const reopened = await currentClient.reopenTodo(
        { todo_id: todoId, expected_revision: detail.revision },
        { idempotencyKey: key },
      );
      clearIdempotencyKey("todo.reopen", todoId, key);
      commitServerTodo(reopened);
      if (draftRef.current && draftRef.current.status === detail.status) {
        setDraft({ ...draftRef.current, status: "open" });
      }
      if (undoRef.current?.todo.id === reopened.id) {
        if (undoTimerRef.current !== null) {
          window.clearTimeout(undoTimerRef.current);
          undoTimerRef.current = null;
        }
        undoDeadlineRef.current = 0;
        undoRunIdRef.current += 1;
        setUndo(null);
      }
      void refreshIncompleteCount();
      void refreshActivities(todoId);
      setRefreshNonce((value) => value + 1);
      notifyRef.current(`已重新打开「${reopened.title}」`);
    } catch (error) {
      releaseIdempotencyKeyAfterError("todo.reopen", todoId, key, error);
      if (isRevisionConflict(error)) {
        await handleRevisionConflict(detail.revision);
      } else {
        const message = errorMessage(error);
        setSaveError(message);
        notifyRef.current(message);
      }
    } finally {
      setPendingTodoIds((current) => current.filter((id) => id !== todoId));
    }
  }, [
    clearIdempotencyKey,
    commitServerTodo,
    getIdempotencyKey,
    handleRevisionConflict,
    refreshActivities,
    refreshIncompleteCount,
    releaseIdempotencyKeyAfterError,
    setDraft,
    setPendingTodoIds,
    setSaveError,
    setUndo,
  ]);

  const retryRowAction = useCallback(
    async (todoId: string): Promise<void> => {
      const todo = todosRef.current.find((item) => item.id === todoId);
      if (!todo) {
        setTodoError(todoId, null);
        return;
      }
      if (todo.status === "done" || todo.status === "canceled") {
        await reopenTodo(todo);
      } else {
        await completeTodo(todo);
      }
    },
    [completeTodo, reopenTodo, setTodoError],
  );

  const dismissRowError = useCallback(
    (todoId: string) => {
      setTodoError(todoId, null);
    },
    [setTodoError],
  );

  const updateDraftField = useCallback(
    (patch: Partial<TodoDraft>) => {
      const current = draftRef.current;
      if (!current) {
        return;
      }
      setDraft({ ...current, ...patch });
      setSaveError(null);
      setTagAssociationError(null);
    },
    [setDraft],
  );

  const persistTagAssociations = useCallback(async (): Promise<void> => {
    if (tagSaveBusyRef.current || savingRef.current) {
      return;
    }
    const currentClient = clientRef.current;
    const todoId = selectedIdRef.current;
    const detail = selectedDetailRef.current;
    const currentDraft = draftRef.current;
    if (!currentClient || !todoId || !detail || !currentDraft) {
      return;
    }
    if (sameStringSet(currentDraft.tagIds, detail.tags.map((tag) => tag.id))) {
      return;
    }
    tagSaveBusyRef.current = true;
    const desiredTagIds = [...currentDraft.tagIds];
    const task = (async () => {
      try {
        const updated = await currentClient.replaceTodoTags({
          todo_id: todoId,
          expected_revision: detail.revision,
          tag_ids: desiredTagIds,
        });
        if (selectedIdRef.current !== todoId) {
          return;
        }
        commitServerTodo(updated);
        setTagAssociationError(null);
        if (
          draftRef.current &&
          !sameStringSet(draftRef.current.tagIds, updated.tags.map((tag) => tag.id))
        ) {
          if (tagAutoTimerRef.current !== null) {
            window.clearTimeout(tagAutoTimerRef.current);
          }
          tagAutoTimerRef.current = window.setTimeout(() => {
            tagAutoTimerRef.current = null;
            void tagAssociationRunnerRef.current();
          }, 0);
        }
      } catch (error) {
        if (selectedIdRef.current !== todoId) {
          return;
        }
        if (isRevisionConflict(error)) {
          await handleRevisionConflict(detail.revision);
        } else {
          const message = errorMessage(error);
          setTagAssociationError(message);
          notifyRef.current(message);
        }
      } finally {
        tagSaveBusyRef.current = false;
        tagSavePromiseRef.current = null;
      }
    })();
    tagSavePromiseRef.current = task;
    await task;
  }, [commitServerTodo, handleRevisionConflict]);

  useEffect(() => {
    tagAssociationRunnerRef.current = persistTagAssociations;
  }, [persistTagAssociations]);

  const scheduleTagAssociationSave = useCallback(() => {
    if (tagAutoTimerRef.current !== null) {
      window.clearTimeout(tagAutoTimerRef.current);
    }
    tagAutoTimerRef.current = window.setTimeout(() => {
      tagAutoTimerRef.current = null;
      void persistTagAssociations();
    }, 0);
  }, [persistTagAssociations]);

  const addDraftTag = useCallback(
    (tag: Tag) => {
      const current = draftRef.current;
      if (!current || current.tagIds.includes(tag.id)) {
        return;
      }
      if (!tagsRef.current.some((item) => item.id === tag.id)) {
        setTagsState((items) => [...items, tag]);
      }
      setDraft({ ...current, tagIds: [...current.tagIds, tag.id] });
      setTagAssociationError(null);
      scheduleTagAssociationSave();
    },
    [scheduleTagAssociationSave, setDraft, setTagsState],
  );

  const removeDraftTag = useCallback(
    (tagId: string) => {
      const current = draftRef.current;
      if (!current || !current.tagIds.includes(tagId)) {
        return;
      }
      setDraft({ ...current, tagIds: current.tagIds.filter((id) => id !== tagId) });
      setTagAssociationError(null);
      scheduleTagAssociationSave();
    },
    [scheduleTagAssociationSave, setDraft],
  );

  const retryTagAssociation = useCallback(() => {
    if (tagAutoTimerRef.current !== null) {
      window.clearTimeout(tagAutoTimerRef.current);
      tagAutoTimerRef.current = null;
    }
    setTagAssociationError(null);
    void persistTagAssociations();
  }, [persistTagAssociations]);

  const searchTagSuggestions = useCallback(async (query: string, signal?: AbortSignal): Promise<Tag[]> => {
    const currentClient = clientRef.current;
    if (!currentClient) {
      return [];
    }
    return currentClient.searchTags({ q: query, limit: 8 }, signal ? { signal } : undefined);
  }, []);

  const createTag = useCallback(
    async (input: CreateTagInput, options?: RequestOptions): Promise<Tag> => {
      const currentClient = clientRef.current;
      if (!currentClient) {
        throw new Error("本地服务尚未连接");
      }
      const tag = await currentClient.createTag(input, options);
      setTagsState((items) => {
        if (items.some((item) => item.id === tag.id)) {
          return items.map((item) => (item.id === tag.id ? tag : item));
        }
        return [...items, tag];
      });
      void refreshTags();
      return tag;
    },
    [refreshTags, setTagsState],
  );

  const renameTag = useCallback(
    async (input: RenameTagInput, options?: RequestOptions): Promise<Tag> => {
      const currentClient = clientRef.current;
      if (!currentClient) {
        throw new Error("本地服务尚未连接");
      }
      const tag = await currentClient.renameTag(input, options);
      setTagsState((items) =>
        items.map((item) => (item.id === tag.id ? tag : item)),
      );
      applyTagTransformToLocalData((items) =>
        items.map((item) => (item.id === tag.id ? tag : item)),
      );
      void refreshTags();
      setRefreshNonce((value) => value + 1);
      if (selectedIdRef.current) {
        void refreshSelectedDetail(true);
      }
      return tag;
    },
    [applyTagTransformToLocalData, refreshSelectedDetail, refreshTags, setTagsState],
  );

  const mergeTags = useCallback(
    async (input: MergeTagsInput, options?: RequestOptions): Promise<MergeTagsResult> => {
      const currentClient = clientRef.current;
      if (!currentClient) {
        throw new Error("本地服务尚未连接");
      }
      const result = await currentClient.mergeTags(input, options);
      const removed = new Set(result.merged_source_ids);
      const target = result.target;
      const mergeTags = (items: Tag[]): Tag[] => {
        const hadSource = items.some((item) => removed.has(item.id));
        const next = items
          .filter((item) => !removed.has(item.id))
          .map((item) => (item.id === target.id ? target : item));
        if (hadSource && !next.some((item) => item.id === target.id)) {
          next.push(target);
        }
        return next;
      };
      const mergeDraftTagIds = (tagIds: string[]): string[] => {
        if (!tagIds.some((id) => removed.has(id))) {
          return tagIds;
        }
        return [
          ...new Set([
            ...tagIds.filter((id) => !removed.has(id)),
            target.id,
          ]),
        ];
      };
      setTagsState((items) =>
        items
          .filter((item) => !removed.has(item.id))
          .map((item) => (item.id === target.id ? target : item)),
      );
      setIncludedTagIds((current) => current.filter((id) => !removed.has(id)));
      setExcludedTagIds((current) => current.filter((id) => !removed.has(id)));
      applyTagTransformToLocalData(mergeTags, mergeDraftTagIds);
      void refreshTags();
      setRefreshNonce((value) => value + 1);
      if (selectedIdRef.current) {
        void refreshSelectedDetail(true);
      }
      return result;
    },
    [
      applyTagTransformToLocalData,
      refreshSelectedDetail,
      refreshTags,
      setExcludedTagIds,
      setIncludedTagIds,
      setTagsState,
    ],
  );

  const deleteTag = useCallback(
    async (input: DeleteTagInput, options?: RequestOptions): Promise<DeleteTagResult> => {
      const currentClient = clientRef.current;
      if (!currentClient) {
        throw new Error("本地服务尚未连接");
      }
      const result = await currentClient.deleteTag(input, options);
      setTagsState((items) => items.filter((item) => item.id !== input.tag_id));
      setIncludedTagIds((current) => current.filter((id) => id !== input.tag_id));
      setExcludedTagIds((current) => current.filter((id) => id !== input.tag_id));
      applyTagTransformToLocalData(
        (items) => items.filter((item) => item.id !== input.tag_id),
        (tagIds) => tagIds.filter((id) => id !== input.tag_id),
      );
      void refreshTags();
      setRefreshNonce((value) => value + 1);
      if (selectedIdRef.current) {
        void refreshSelectedDetail(true);
      }
      return result;
    },
    [
      applyTagTransformToLocalData,
      refreshSelectedDetail,
      refreshTags,
      setExcludedTagIds,
      setIncludedTagIds,
      setTagsState,
    ],
  );

  const setTagColor = useCallback(
    async (input: SetTagColorInput, options?: RequestOptions): Promise<Tag> => {
      const currentClient = clientRef.current;
      if (!currentClient) {
        throw new Error("本地服务尚未连接");
      }
      const tag = await currentClient.setTagColor(input, options);
      const updateTags = (items: Tag[]): Tag[] =>
        items.map((item) =>
          item.id === tag.id ||
          (tag.category !== null && item.category === tag.category)
            ? { ...item, color: tag.color }
            : item,
        );
      setTagsState(updateTags);
      applyTagTransformToLocalData(updateTags);
      void refreshTags();
      setRefreshNonce((value) => value + 1);
      if (selectedIdRef.current) {
        void refreshSelectedDetail(true);
      }
      return tag;
    },
    [applyTagTransformToLocalData, refreshSelectedDetail, refreshTags, setTagsState],
  );

  const createStatusLabel = useCallback(
    async (input: CreateStatusLabelInput, options?: RequestOptions): Promise<StatusLabel> => {
      const currentClient = clientRef.current;
      if (!currentClient) {
        throw new Error("本地服务尚未连接");
      }
      const item = await currentClient.createStatusLabel(input, options);
      setStatusLabelsState((items) => [...items, item]);
      void refreshStatusLabels();
      return item;
    },
    [refreshStatusLabels, setStatusLabelsState],
  );

  const renameStatusLabel = useCallback(
    async (input: RenameStatusLabelInput, options?: RequestOptions): Promise<StatusLabel> => {
      const currentClient = clientRef.current;
      if (!currentClient) {
        throw new Error("本地服务尚未连接");
      }
      const item = await currentClient.renameStatusLabel(input, options);
      setStatusLabelsState((items) =>
        items.map((current) => (current.id === item.id ? item : current)),
      );
      const updateTodoLabel = <T extends Todo>(todo: T): T =>
        todo.status_label_id === item.id ? { ...todo, status_label: item.name } : todo;
      setTodosState((items) => items.map(updateTodoLabel));
      const detail = selectedDetailRef.current;
      if (detail && detail.status_label_id === item.id) {
        setSelectedDetail(updateTodoLabel(detail));
      }
      void refreshStatusLabels();
      setRefreshNonce((value) => value + 1);
      if (selectedIdRef.current) {
        void refreshSelectedDetail(true);
      }
      return item;
    },
    [refreshSelectedDetail, refreshStatusLabels, setSelectedDetail, setStatusLabelsState, setTodosState],
  );

  const archiveStatusLabel = useCallback(
    async (
      input: ArchiveStatusLabelInput,
      options?: RequestOptions,
    ): Promise<ArchiveStatusLabelResult> => {
      const currentClient = clientRef.current;
      if (!currentClient) {
        throw new Error("本地服务尚未连接");
      }
      const result = await currentClient.archiveStatusLabel(input, options);
      setStatusLabelsState((items) => items.filter((item) => item.id !== input.status_label_id));
      void refreshStatusLabels();
      return result;
    },
    [refreshStatusLabels, setStatusLabelsState],
  );

  const reloadSelectedActivities = useCallback(async (): Promise<void> => {
    const todoId = selectedIdRef.current;
    if (todoId) {
      await refreshActivities(todoId);
    }
  }, [refreshActivities]);

  const addComment = useCallback(
    async (body: string): Promise<Todo> => {
      const currentClient = clientRef.current;
      const todoId = selectedIdRef.current;
      const detail = selectedDetailRef.current;
      if (!currentClient || !todoId || !detail) {
        throw new Error("没有选中的待办");
      }
      const key = getIdempotencyKey("todo.add_activity", todoId, detail.revision, { body });
      try {
        const updated = await currentClient.addTodoActivity(
          { todo_id: todoId, expected_revision: detail.revision, body },
          { idempotencyKey: key },
        );
        clearIdempotencyKey("todo.add_activity", todoId, key);
        commitServerTodo(updated);
        void refreshActivities(todoId);
        setRefreshNonce((value) => value + 1);
        notifyRef.current("已添加评论");
        return updated;
      } catch (error) {
        releaseIdempotencyKeyAfterError("todo.add_activity", todoId, key, error);
        if (isRevisionConflict(error)) {
          await handleRevisionConflict(detail.revision);
        }
        throw error;
      }
    },
    [
      clearIdempotencyKey,
      commitServerTodo,
      getIdempotencyKey,
      handleRevisionConflict,
      refreshActivities,
      releaseIdempotencyKeyAfterError,
    ],
  );

  const openExternalURL = useCallback(async (url: string): Promise<void> => {
    const currentClient = clientRef.current;
    if (!currentClient) {
      throw new Error("本地服务尚未连接");
    }
    try {
      await currentClient.openExternalURL(url);
    } catch (error) {
      notifyRef.current(errorMessage(error));
      throw error;
    }
  }, []);

  const addWebsiteLink = useCallback(
    async (url: string, label?: string | null): Promise<void> => {
      const currentClient = clientRef.current;
      const todoId = selectedIdRef.current;
      const detail = selectedDetailRef.current;
      if (!currentClient || !todoId || !detail) {
        throw new Error("没有选中的待办");
      }
      const payload = {
        relation: "related",
        target_type: "url",
        target_id: url,
        label_snapshot: label?.trim() || null,
      };
      const key = getIdempotencyKey("todo.link", todoId, detail.revision, payload);
      try {
        const result = await currentClient.linkTodo(
          {
            todo_id: todoId,
            expected_revision: detail.revision,
            ...payload,
          },
          { idempotencyKey: key },
        );
        clearIdempotencyKey("todo.link", todoId, key);
        const links = [...(selectedDetailRef.current?.links ?? []), result.link];
        commitServerDetail({ ...result.todo, links });
        void refreshActivities(todoId);
        setRefreshNonce((value) => value + 1);
        notifyRef.current("已添加网站链接");
      } catch (error) {
        releaseIdempotencyKeyAfterError("todo.link", todoId, key, error);
        if (isRevisionConflict(error)) {
          await handleRevisionConflict(detail.revision);
        }
        throw error;
      }
    },
    [
      clearIdempotencyKey,
      commitServerDetail,
      getIdempotencyKey,
      handleRevisionConflict,
      refreshActivities,
      releaseIdempotencyKeyAfterError,
    ],
  );

  const removeWebsiteLink = useCallback(
    async (linkId: string): Promise<void> => {
      const currentClient = clientRef.current;
      const todoId = selectedIdRef.current;
      const detail = selectedDetailRef.current;
      if (!currentClient || !todoId || !detail) {
        throw new Error("没有选中的待办");
      }
      try {
        const result = await currentClient.unlinkTodo({
          todo_id: todoId,
          link_id: linkId,
          expected_revision: detail.revision,
        });
        const links = (selectedDetailRef.current?.links ?? []).filter(
          (link) => link.id !== result.removed_link_id,
        );
        commitServerDetail({ ...result.todo, links });
        void refreshActivities(todoId);
        setRefreshNonce((value) => value + 1);
        notifyRef.current("已移除链接");
      } catch (error) {
        if (isRevisionConflict(error)) {
          await handleRevisionConflict(detail.revision);
        }
        throw error;
      }
    },
    [commitServerDetail, handleRevisionConflict, refreshActivities],
  );

  useEffect(() => {
    handleEventBatchRef.current = (batch: EventBatch) => {
    if (!workspaceId || batch.workspace_id !== workspaceId) {
      return;
    }
    const pending = pendingEventRefreshRef.current;
    const topics = batch.topics ?? [];
    const hasTodoEvent = topics.some((topic) => topic.startsWith("todo."));
    const hasTagEvent = topics.some((topic) => topic.startsWith("tag."));
    const hasStatusLabelEvent = topics.some((topic) => topic.startsWith("todo.status-label-"));
    const hasReminder = topics.includes("reminder-due");
    const affected = new Set<string>();
    if (batch.todo_id) {
      affected.add(batch.todo_id);
    }
    if (batch.aggregate_type === "todo" && batch.aggregate_id) {
      affected.add(batch.aggregate_id);
    }
    for (const id of batch.affected_todo_ids ?? []) {
      affected.add(id);
    }
    for (const reminder of batch.reminder_due ?? []) {
      affected.add(reminder.todo_id);
      const title = todosRef.current.find((item) => item.id === reminder.todo_id)?.title;
      pending.reminderTitles.add(title ? `提醒：${title}` : "待办提醒已触发");
    }
    if (hasTodoEvent || hasTagEvent || hasReminder) {
      pending.list = true;
    }
    if (hasTagEvent) {
      pending.tags = true;
    }
    if (hasStatusLabelEvent) {
      pending.statusLabels = true;
    }
    if (hasTodoEvent) {
      pending.count = true;
    }
    if (selectedIdRef.current && affected.has(selectedIdRef.current)) {
      pending.selectedDetail = true;
    }
    if (eventTimerRef.current === null) {
      eventTimerRef.current = window.setTimeout(() => {
        eventTimerRef.current = null;
        const refresh = pendingEventRefreshRef.current;
        pendingEventRefreshRef.current = {
          list: false,
          tags: false,
          statusLabels: false,
          count: false,
          selectedDetail: false,
          reminderTitles: new Set(),
        };
        for (const message of refresh.reminderTitles) {
          notifyRef.current(message);
        }
        if (refresh.list) {
          setRefreshNonce((value) => value + 1);
        }
        if (refresh.tags) {
          void refreshTags();
        }
        if (refresh.statusLabels) {
          void refreshStatusLabels();
        }
        if (refresh.count) {
          void refreshIncompleteCount();
        }
        if (refresh.selectedDetail && selectedIdRef.current) {
          void refreshSelectedDetail(true);
        }
      }, EVENT_REFRESH_DEBOUNCE_MS);
    }
    };
  });

  useEffect(() => {
    if (!workspaceId) {
      return;
    }
    let unsubscribeEvents: (() => void) | undefined;
    try {
      unsubscribeEvents = client.subscribe?.((batch) => handleEventBatchRef.current(batch));
    } catch {
      unsubscribeEvents = undefined;
    }
    return () => {
      unsubscribeEvents?.();
    };
  }, [client, workspaceId]);

  useEffect(
    () => () => {
      if (eventTimerRef.current !== null) {
        window.clearTimeout(eventTimerRef.current);
      }
      if (tagAutoTimerRef.current !== null) {
        window.clearTimeout(tagAutoTimerRef.current);
      }
      if (undoTimerRef.current !== null) {
        window.clearTimeout(undoTimerRef.current);
      }
    },
    [],
  );

  const selectTodo = useCallback(
    (id: string) => {
      if (selectedIdRef.current === id) {
        setInspectorOpen(true);
        return;
      }
      if (isDraftDirtyNow()) {
        notifyRef.current("请先保存或放弃当前待办更改");
        return;
      }
      setSelectedId(id);
      setInspectorOpen(true);
      void loadSelectedTodo(id);
    },
    [isDraftDirtyNow, loadSelectedTodo, setInspectorOpen, setSelectedId],
  );

  const closeInspector = useCallback(() => {
    setInspectorOpen(false);
  }, [setInspectorOpen]);

  const groups = useMemo(
    () => groupTodos(todos, nowMs, timeZone),
    [nowMs, todos, timeZone],
  );
  const hasActiveFilters =
    searchText.trim() !== "" || includedTagIds.length > 0 || excludedTagIds.length > 0;

  const saveDraft = useCallback(async () => {
    await saveDraftInternal();
  }, [saveDraftInternal]);

  return {
    workspaceId,
    timeZone,
    todos,
    groups,
    tags,
    tagsError,
    tagsLoading,
    statusLabels,
    statusLabelsError,
    statusLabelsLoading,
    incompleteCount,
    listStatus,
    listError,
    staleAtMs,
    lastSyncedAtMs,
    nowMs,
    hasMore,
    loadingMore,
    loadMoreError,
    searchText,
    effectiveSearch,
    filterMode,
    includedTagIds,
    excludedTagIds,
    hasActiveFilters,
    setSearchText,
    setFilterMode,
    toggleTagFilter,
    clearFilters,
    refreshAll,
    loadMore,
    createTodo,
    selectedId,
    selectedDetail,
    selectedLoading,
    selectedError,
    inspectorOpen,
    selectTodo,
    closeInspector,
    draft,
    draftDirty: Boolean(
      selectedDetail && draft && isDraftDirty(draft, selectedDetail, timeZone),
    ),
    updateDraft: updateDraftField,
    saving,
    saveError,
    saveDraft,
    conflict,
    retryConflict,
    discardAndReload,
    serverUpdate,
    viewLatest,
    reloadLatest,
    dismissServerUpdate,
    reopenSelected,
    refreshTags,
    reorderTags,
    searchTagSuggestions,
    createTag,
    renameTag,
    mergeTags,
    deleteTag,
    setTagColor,
    refreshStatusLabels,
    createStatusLabel,
    renameStatusLabel,
    archiveStatusLabel,
    addDraftTag,
    removeDraftTag,
    tagAssociationError,
    retryTagAssociation,
    activities,
    activitiesLoading,
    activitiesError,
    reloadActivities: reloadSelectedActivities,
    addComment,
    openExternalURL,
    addWebsiteLink,
    removeWebsiteLink,
    pendingTodoIds,
    todoErrors,
    undo,
    completeTodo,
    reopenTodo,
    retryRowAction,
    dismissRowError,
    undoCompletion,
  };
}
