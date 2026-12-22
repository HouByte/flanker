import { describe, expect, it } from "vitest";
import { WorkbenchError, toastMessageForError } from "./errors";

describe("toastMessageForError", () => {
  it("maps stable machine codes to user-facing Chinese messages", () => {
    const cases: Array<[string, string]> = [
      ["revision_conflict", "内容已被其他修改更新，请刷新后重试"],
      ["permission_denied", "当前账户没有执行此操作的权限"],
      ["not_found", "请求的内容不存在或已被删除"],
      ["idempotency_conflict", "重复请求与之前的内容不一致，请重新发起操作"],
      ["invalid_transition", "当前状态不支持此操作"],
      ["internal_error", "本地服务暂时不可用，请稍后重试"],
    ];

    for (const [code, expected] of cases) {
      const error = new WorkbenchError(code, "SELECT * FROM internal_secrets /tmp/db");
      expect(toastMessageForError(error)).toBe(expected);
    }
  });

  it("never exposes raw internal messages", () => {
    const error = new WorkbenchError("unknown_code", "panic: mysql password=secret");
    expect(toastMessageForError(error)).toBe("操作失败，请稍后重试");
    expect(toastMessageForError(new Error("raw sqlite path"))).toBe("操作失败，请稍后重试");
  });

  it("preserves typed error metadata", () => {
    const error = new WorkbenchError("revision_conflict", "conflict", {
      field: "expected_revision",
      currentRevision: 9,
      retryable: false,
    });
    expect(error.code).toBe("revision_conflict");
    expect(error.field).toBe("expected_revision");
    expect(error.currentRevision).toBe(9);
  });
});
