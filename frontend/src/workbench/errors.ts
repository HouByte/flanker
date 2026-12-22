export type WorkbenchErrorCode =
  | "invalid_request"
  | "unauthenticated"
  | "permission_denied"
  | "workspace_not_found"
  | "capability_not_found"
  | "actor_not_allowed"
  | "approval_required"
  | "idempotency_key_required"
  | "invalid_idempotency_key"
  | "idempotency_conflict"
  | "validation_failed"
  | "not_found"
  | "revision_conflict"
  | "conflict"
  | "invalid_transition"
  | "invalid_cursor"
  | "invalid_sort"
  | "cancelled"
  | "timeout"
  | "internal_error"
  | "bridge_unavailable"
  | "invalid_response"
  | "duplicate_request_id"
  | (string & {});

export interface WorkbenchFieldError {
  field: string;
  code: string;
  message: string;
}

export interface WorkbenchErrorInit {
  field?: string;
  currentRevision?: number;
  details?: WorkbenchFieldError[];
  retryable?: boolean;
}

export class WorkbenchError extends Error {
  readonly code: WorkbenchErrorCode;
  readonly field?: string;
  readonly currentRevision?: number;
  readonly details: WorkbenchFieldError[];
  readonly retryable: boolean;

  constructor(code: WorkbenchErrorCode, message: string, init: WorkbenchErrorInit = {}) {
    super(message);
    this.name = "WorkbenchError";
    this.code = code;
    this.field = init.field;
    this.currentRevision = init.currentRevision;
    this.details = init.details ?? [];
    this.retryable = init.retryable ?? false;
  }
}

export function isWorkbenchError(value: unknown): value is WorkbenchError {
  return value instanceof WorkbenchError;
}

const ERROR_MESSAGES: Record<string, string> = {
  invalid_request: "请求格式有误，请重试",
  unauthenticated: "本地身份不可用，请重新打开应用",
  permission_denied: "当前账户没有执行此操作的权限",
  workspace_not_found: "当前工作区不可用",
  capability_not_found: "当前版本不支持此操作",
  actor_not_allowed: "当前操作者不能执行此操作",
  approval_required: "此操作需要先获得批准",
  idempotency_key_required: "重复请求标识缺失，请重试",
  invalid_idempotency_key: "重复请求标识无效，请重试",
  idempotency_conflict: "重复请求与之前的内容不一致，请重新发起操作",
  validation_failed: "提交的内容不符合要求，请检查后重试",
  not_found: "请求的内容不存在或已被删除",
  revision_conflict: "内容已被其他修改更新，请刷新后重试",
  conflict: "操作与现有数据冲突，请刷新后重试",
  invalid_transition: "当前状态不支持此操作",
  invalid_cursor: "列表已变化，请刷新后重试",
  invalid_sort: "排序方式不受支持",
  cancelled: "操作已取消",
  timeout: "操作超时，请稍后重试",
  internal_error: "本地服务暂时不可用，请稍后重试",
  bridge_unavailable: "无法连接本地服务，请稍后重试",
  invalid_response: "本地服务返回了无法识别的结果",
  duplicate_request_id: "请求处理中，请稍后重试",
};

const DEFAULT_ERROR_MESSAGE = "操作失败，请稍后重试";

export function toastMessageForError(error: unknown): string {
  if (error instanceof WorkbenchError) {
    return ERROR_MESSAGES[error.code] ?? DEFAULT_ERROR_MESSAGE;
  }
  return DEFAULT_ERROR_MESSAGE;
}
