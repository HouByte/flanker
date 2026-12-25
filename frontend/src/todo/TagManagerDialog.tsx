import {
  useEffect,
  useMemo,
  useRef,
  useState,
  type FormEvent,
  type KeyboardEvent as ReactKeyboardEvent,
} from "react";
import { trapFocusInContainer } from "../app/focus";
import { Icon } from "../components/Icons";
import {
  isWorkbenchError,
  toastMessageForError,
} from "../workbench/errors";
import { createIdempotencyKey } from "../workbench/ids";
import type { Tag } from "../workbench/client";
import {
  MAX_TAG_NAME_LENGTH,
  normalizeTagName,
  tagNameLengthError,
} from "./todoPresentation";
import type { TodoController } from "./useTodoController";
import { tagVisualStyle } from "./tagVisual";

interface TagManagerDialogProps {
  controller: TodoController;
  notify: (message: string) => void;
  onClose: () => void;
}

type ConflictOperation = "rename" | "merge" | "delete" | null;
type MutationKind = "create" | "rename" | "merge" | "delete";

function managerError(error: unknown): string {
  if (isWorkbenchError(error)) {
    return toastMessageForError(error);
  }
  if (error instanceof Error && error.message) {
    return error.message;
  }
  return "操作失败，请稍后重试";
}

export function TagManagerDialog({
  controller,
  notify,
  onClose,
}: TagManagerDialogProps) {
  const dialogRef = useRef<HTMLElement>(null);
  const closeRef = useRef<HTMLButtonElement>(null);
  const createInputRef = useRef<HTMLInputElement>(null);
  const [createName, setCreateName] = useState("");
  const [createError, setCreateError] = useState<string | null>(null);
  const [creating, setCreating] = useState(false);
  const [renameId, setRenameId] = useState<string | null>(null);
  const [renameName, setRenameName] = useState("");
  const [renameError, setRenameError] = useState<string | null>(null);
  const [renaming, setRenaming] = useState(false);
  const [sourceIds, setSourceIds] = useState<string[]>([]);
  const [targetId, setTargetId] = useState<string | null>(null);
  const [mergeError, setMergeError] = useState<string | null>(null);
  const [merging, setMerging] = useState(false);
  const [deleteConfirmId, setDeleteConfirmId] = useState<string | null>(null);
  const [deleteError, setDeleteError] = useState<string | null>(null);
  const [deletingId, setDeletingId] = useState<string | null>(null);
  const [conflictMessage, setConflictMessage] = useState<string | null>(null);
  const [conflictOperation, setConflictOperation] = useState<ConflictOperation>(null);
  const createAttemptRef = useRef<{ raw: string; key: string } | null>(null);
  const renameAttemptRef = useRef<{ signature: string; key: string } | null>(null);
  const mergeAttemptRef = useRef<{ signature: string; key: string } | null>(null);
  const deleteAttemptRef = useRef<{ signature: string; key: string } | null>(null);
  const [mutationKind, setMutationKind] = useState<MutationKind | null>(null);
  const [reorderBusy, setReorderBusy] = useState(false);
  const [reorderError, setReorderError] = useState<string | null>(null);
  const [draggingTagId, setDraggingTagId] = useState<string | null>(null);
  const mutationTokenRef = useRef(0);
  const mutationInFlightRef = useRef(false);
  const reorderAttemptRef = useRef<{ signature: string; key: string } | null>(null);

  useEffect(() => {
    closeRef.current?.focus();
  }, []);

  const tagsById = useMemo(
    () => new Map(controller.tags.map((tag) => [tag.id, tag])),
    [controller.tags],
  );
  const selectedSources = sourceIds
    .map((id) => tagsById.get(id))
    .filter((tag): tag is NonNullable<typeof tag> => Boolean(tag));
  const mergeSignature = `${[...sourceIds].sort().join(",")}|${targetId ?? ""}`;
  const createLengthError = tagNameLengthError(createName);
  const renameLengthError = renameId ? tagNameLengthError(renameName) : null;

  const mutationBusy = mutationKind !== null || reorderBusy;

  const beginMutation = (kind: MutationKind): number | null => {
    if (mutationInFlightRef.current || reorderBusy) {
      return null;
    }
    mutationTokenRef.current += 1;
    mutationInFlightRef.current = true;
    setMutationKind(kind);
    return mutationTokenRef.current;
  };

  const endMutation = (token: number) => {
    if (mutationTokenRef.current !== token) {
      return;
    }
    mutationInFlightRef.current = false;
    setMutationKind(null);
  };

  const saveTagOrder = async (nextTags: Tag[]) => {
    if (reorderBusy || mutationInFlightRef.current || nextTags.length < 2) {
      return;
    }
    const tagIds = nextTags.map((tag) => tag.id);
    const signature = tagIds.join(",");
    if (!reorderAttemptRef.current || reorderAttemptRef.current.signature !== signature) {
      reorderAttemptRef.current = { signature, key: createIdempotencyKey() };
    }
    const key = reorderAttemptRef.current.key;
    setReorderBusy(true);
    setReorderError(null);
    try {
      await controller.reorderTags(tagIds, { idempotencyKey: key });
      reorderAttemptRef.current = null;
      setConflictMessage(null);
      setConflictOperation(null);
    } catch (error) {
      if (isWorkbenchError(error) && error.code === "revision_conflict") {
        reorderAttemptRef.current = null;
        setReorderError("标签顺序已被其他操作更新，已载入最新顺序；请重新调整。");
        await controller.refreshTags();
      } else {
        if (isWorkbenchError(error) && error.code === "idempotency_conflict") {
          reorderAttemptRef.current = null;
        }
        setReorderError(managerError(error));
      }
    } finally {
      setReorderBusy(false);
    }
  };

  const moveTagByOffset = (index: number, offset: -1 | 1) => {
    const target = index + offset;
    if (target < 0 || target >= controller.tags.length) {
      return;
    }
    const next = [...controller.tags];
    const [moved] = next.splice(index, 1);
    if (!moved) {
      return;
    }
    next.splice(target, 0, moved);
    void saveTagOrder(next);
  };

  const moveDraggedTagTo = (draggedId: string, targetId: string) => {
    if (draggedId === targetId) {
      return;
    }
    const next = [...controller.tags];
    const from = next.findIndex((tag) => tag.id === draggedId);
    const to = next.findIndex((tag) => tag.id === targetId);
    if (from < 0 || to < 0) {
      return;
    }
    const [moved] = next.splice(from, 1);
    if (!moved) {
      return;
    }
    next.splice(to, 0, moved);
    void saveTagOrder(next);
  };

  const handleRevisionConflict = async (
    operation: Exclude<ConflictOperation, null>,
    relatedTagIds: string[],
  ) => {
    setConflictOperation(operation);
    setConflictMessage("标签已被其他操作更新，正在载入最新版本并保留当前输入与选择…");
    const latest = await controller.refreshTags();
    const summaries = relatedTagIds.map((id) => {
      const tag = latest.find((item) => item.id === id);
      return tag ? `${tag.name} revision ${tag.revision}` : `${id} 已不存在`;
    });
    setConflictMessage(
      `标签已被其他操作更新，已重新载入最新版本；当前输入与选择已保留。${
        summaries.length > 0 ? ` 最新：${summaries.join("、")}。` : ""
      } 核对后可重试。`,
    );
  };

  const submitRename = async (tagId: string) => {
    if (renaming || mutationInFlightRef.current) {
      return;
    }
    const tag = tagsById.get(tagId);
    const lengthError = tagNameLengthError(renameName);
    if (lengthError) {
      setRenameError(lengthError);
      return;
    }
    const normalized = normalizeTagName(renameName);
    if (!tag) {
      const message = "标签已不存在，已保留当前输入，请核对最新标签后重试";
      setRenameError(message);
      setConflictMessage(message);
      return;
    }
    if (!normalized) {
      setRenameError("请输入新的标签名称");
      return;
    }
    const token = beginMutation("rename");
    if (token === null) {
      return;
    }
    const submittedName = renameName;
    const signature = `${tag.id}:${tag.revision}:${submittedName}`;
    if (!renameAttemptRef.current || renameAttemptRef.current.signature !== signature) {
      renameAttemptRef.current = { signature, key: createIdempotencyKey() };
    }
    const key = renameAttemptRef.current.key;
    setRenaming(true);
    setRenameError(null);
    try {
      const renamed = await controller.renameTag(
        { tag_id: tag.id, expected_revision: tag.revision, name: normalized.name },
        { idempotencyKey: key },
      );
      if (mutationTokenRef.current !== token) {
        return;
      }
      renameAttemptRef.current = null;
      setRenameId((current) => (current === tagId ? null : current));
      setRenameName((current) => (current === submittedName ? "" : current));
      setConflictMessage(null);
      setConflictOperation(null);
      notify(`已重命名为 ${renamed.name}`);
    } catch (error) {
      if (mutationTokenRef.current !== token) {
        return;
      }
      if (isWorkbenchError(error) && error.code === "revision_conflict") {
        renameAttemptRef.current = null;
        await handleRevisionConflict("rename", [tagId]);
      } else {
        if (isWorkbenchError(error) && error.code === "idempotency_conflict") {
          renameAttemptRef.current = null;
        }
        setRenameError(managerError(error));
      }
    } finally {
      if (mutationTokenRef.current === token) {
        setRenaming(false);
        endMutation(token);
      }
    }
  };

  const submitMerge = async () => {
    if (merging || mutationInFlightRef.current) {
      return;
    }
    if (selectedSources.length === 0) {
      setMergeError("请至少选择一个合并源标签");
      return;
    }
    if (!targetId) {
      setMergeError("请选择一个合并目标标签");
      return;
    }
    const target = tagsById.get(targetId);
    if (!target) {
      const message = "合并目标已不存在，请核对最新标签后重试";
      setMergeError(message);
      setConflictMessage(message);
      return;
    }
    if (sourceIds.includes(targetId)) {
      setMergeError("合并目标不能同时作为合并源");
      return;
    }
    if (selectedSources.length !== sourceIds.length) {
      const message = "部分合并源已不存在，请核对最新标签后重试";
      setMergeError(message);
      setConflictMessage(message);
      return;
    }
    const token = beginMutation("merge");
    if (token === null) {
      return;
    }
    const submittedSources = selectedSources.map((source) => ({
      id: source.id,
      revision: source.revision,
    }));
    const submittedTargetId = targetId;
    const submittedSignature = mergeSignature;
    const sourceRevisions: Record<string, number> = {};
    for (const source of submittedSources) {
      sourceRevisions[source.id] = source.revision;
    }
    if (!mergeAttemptRef.current || mergeAttemptRef.current.signature !== submittedSignature) {
      mergeAttemptRef.current = { signature: submittedSignature, key: createIdempotencyKey() };
    }
    const key = mergeAttemptRef.current.key;
    setMerging(true);
    setMergeError(null);
    try {
      const result = await controller.mergeTags(
        {
          source_ids: submittedSources.map((source) => source.id),
          source_revisions: sourceRevisions,
          target_id: submittedTargetId,
          target_revision: target.revision,
        },
        { idempotencyKey: key },
      );
      if (mutationTokenRef.current !== token) {
        return;
      }
      mergeAttemptRef.current = null;
      const submittedIds = submittedSources.map((source) => source.id).sort().join(",");
      setSourceIds((current) =>
        [...current].sort().join(",") === submittedIds ? [] : current,
      );
      setTargetId((current) => (current === submittedTargetId ? null : current));
      setConflictMessage(null);
      setConflictOperation(null);
      notify(`已将 ${result.merged_source_ids.length} 个标签合并到 ${result.target.name}`);
    } catch (error) {
      if (mutationTokenRef.current !== token) {
        return;
      }
      if (isWorkbenchError(error) && error.code === "revision_conflict") {
        mergeAttemptRef.current = null;
        await handleRevisionConflict("merge", [
          ...submittedSources.map((source) => source.id),
          submittedTargetId,
        ]);
      } else {
        if (isWorkbenchError(error) && error.code === "idempotency_conflict") {
          mergeAttemptRef.current = null;
        }
        setMergeError(managerError(error));
      }
    } finally {
      if (mutationTokenRef.current === token) {
        setMerging(false);
        endMutation(token);
      }
    }
  };

  const submitDelete = async (tagId: string) => {
    if (deletingId || mutationInFlightRef.current) {
      return;
    }
    const tag = tagsById.get(tagId);
    if (!tag) {
      const message = "标签已不存在，请核对最新标签后重试";
      setDeleteError(message);
      setConflictMessage(message);
      return;
    }
    const token = beginMutation("delete");
    if (token === null) {
      return;
    }
    const signature = `${tag.id}:${tag.revision}`;
    if (!deleteAttemptRef.current || deleteAttemptRef.current.signature !== signature) {
      deleteAttemptRef.current = { signature, key: createIdempotencyKey() };
    }
    const key = deleteAttemptRef.current.key;
    const renameWasTag = renameId === tagId;
    setDeletingId(tagId);
    setDeleteError(null);
    try {
      await controller.deleteTag(
        { tag_id: tag.id, expected_revision: tag.revision },
        { idempotencyKey: key },
      );
      if (mutationTokenRef.current !== token) {
        return;
      }
      deleteAttemptRef.current = null;
      setDeleteConfirmId((current) => (current === tagId ? null : current));
      setSourceIds((current) => current.filter((id) => id !== tagId));
      setTargetId((current) => (current === tagId ? null : current));
      if (renameWasTag) {
        setRenameId((current) => (current === tagId ? null : current));
        setRenameName((current) => (renameWasTag ? "" : current));
      }
      setConflictMessage(null);
      setConflictOperation(null);
      notify(`已删除标签 ${tag.name}`);
    } catch (error) {
      if (mutationTokenRef.current !== token) {
        return;
      }
      if (isWorkbenchError(error) && error.code === "revision_conflict") {
        deleteAttemptRef.current = null;
        await handleRevisionConflict("delete", [tagId]);
      } else {
        if (isWorkbenchError(error) && error.code === "idempotency_conflict") {
          deleteAttemptRef.current = null;
        }
        setDeleteError(managerError(error));
      }
    } finally {
      if (mutationTokenRef.current === token) {
        setDeletingId(null);
        endMutation(token);
      }
    }
  };

  const retryConflictOperation = () => {
    if (mutationInFlightRef.current) {
      return;
    }
    setConflictMessage(null);
    if (conflictOperation === "rename" && renameId) {
      void submitRename(renameId);
    } else if (conflictOperation === "merge") {
      void submitMerge();
    } else if (conflictOperation === "delete" && deleteConfirmId) {
      void submitDelete(deleteConfirmId);
    }
  };

  const submitCreate = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (creating || mutationInFlightRef.current) {
      return;
    }
    const lengthError = tagNameLengthError(createName);
    if (lengthError) {
      setCreateError(lengthError);
      createInputRef.current?.focus();
      return;
    }
    const normalized = normalizeTagName(createName);
    if (!normalized) {
      setCreateError("请输入标签名称");
      createInputRef.current?.focus();
      return;
    }
    const token = beginMutation("create");
    if (token === null) {
      return;
    }
    const submittedName = createName;
    if (!createAttemptRef.current || createAttemptRef.current.raw !== submittedName) {
      createAttemptRef.current = { raw: submittedName, key: createIdempotencyKey() };
    }
    const key = createAttemptRef.current.key;
    setCreating(true);
    setCreateError(null);
    try {
      const tag = await controller.createTag(
        { name: normalized.name },
        { idempotencyKey: key },
      );
      if (mutationTokenRef.current !== token) {
        return;
      }
      createAttemptRef.current = null;
      setCreateName((current) => (current === submittedName ? "" : current));
      setConflictMessage(null);
      setConflictOperation(null);
      notify(`已创建标签 ${tag.name}`);
      createInputRef.current?.focus();
    } catch (error) {
      if (mutationTokenRef.current !== token) {
        return;
      }
      if (isWorkbenchError(error) && error.code === "idempotency_conflict") {
        createAttemptRef.current = null;
      }
      setCreateError(managerError(error));
    } finally {
      if (mutationTokenRef.current === token) {
        setCreating(false);
        endMutation(token);
      }
    }
  };

  const handleDialogKeyDown = (event: ReactKeyboardEvent<HTMLElement>) => {
    if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      onClose();
      return;
    }
    trapFocusInContainer(event, dialogRef.current);
  };

  return (
    <div
      className="todo-dialog-scrim"
      role="presentation"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) {
          onClose();
        }
      }}
    >
      <section
        ref={dialogRef}
        className="tag-manager-dialog"
        role="dialog"
        aria-modal="true"
        aria-labelledby="tag-manager-title"
        onKeyDown={handleDialogKeyDown}
      >
        <header className="tag-manager-header">
          <div>
            <span className="context-kicker">标签管理</span>
            <h2 id="tag-manager-title">管理标签</h2>
            <p>创建、重命名、排序、合并或删除工作空间中的真实标签；修订冲突不会丢失当前输入。</p>
          </div>
          <button
            ref={closeRef}
            className="todo-icon-button"
            type="button"
            aria-label="关闭标签管理"
            onClick={onClose}
          >
            <Icon name="close" size={16} />
          </button>
        </header>

        <div className="tag-manager-scroll">
          {conflictMessage && (
            <div className="todo-alert is-danger" role="alert">
              <strong>标签版本冲突</strong>
              <p>{conflictMessage}</p>
              <div className="todo-alert-actions">
                <button
                  className="todo-button todo-button-primary"
                  type="button"
                  disabled={mutationBusy || !conflictOperation}
                  onClick={retryConflictOperation}
                >
                  重试上次操作
                </button>
              </div>
            </div>
          )}

          {controller.tagsError && (
            <div className="todo-inline-alert" role="alert">
              <span>{controller.tagsError}</span>
              <button
                className="todo-text-button"
                type="button"
                disabled={mutationBusy}
                onClick={() => void controller.refreshTags()}
              >
                重试加载标签
              </button>
            </div>
          )}

          <form className="tag-create-form" onSubmit={submitCreate}>
            <label htmlFor="tag-manager-new-name">创建标签</label>
            <div className="tag-create-row">
              <input
                ref={createInputRef}
                id="tag-manager-new-name"
                type="text"
                placeholder={`输入标签名称，例如 设计（最多 ${MAX_TAG_NAME_LENGTH} 个字符）`}
                value={createName}
                disabled={mutationBusy}
                onChange={(event) => {
                  setCreateName(event.target.value);
                  setCreateError(null);
                  createAttemptRef.current = null;
                }}
              />
              <button
                className="todo-button todo-button-primary"
                type="submit"
                disabled={creating || mutationBusy || Boolean(createLengthError) || !normalizeTagName(createName)}
              >
                {creating ? "创建中…" : "创建标签"}
              </button>
            </div>
            <p className="tag-create-hint">
              最多 {MAX_TAG_NAME_LENGTH} 个字符；分类标签使用 <code>分类::名称</code>。
            </p>
            {(createError || createLengthError) && (
              <p className="todo-inline-error" role="alert">
                {createError || createLengthError}
              </p>
            )}
          </form>

          <section className="tag-merge-panel" aria-labelledby="tag-merge-title">
            <div className="todo-section-heading">
              <h3 id="tag-merge-title">合并标签</h3>
              <span className="todo-section-count">
                已选 {sourceIds.length} 个合并源
                {targetId ? ` · 目标 ${tagsById.get(targetId)?.name ?? ""}` : ""}
              </span>
            </div>
            <p className="todo-muted-copy">
              勾选要合并的源标签，再选择一个目标标签。源标签的 Todo 关联会转到目标标签。
            </p>
            <div className="tag-merge-actions">
              <button
                className="todo-button todo-button-primary"
                type="button"
                disabled={merging || mutationBusy || sourceIds.length === 0 || !targetId}
                onClick={() => void submitMerge()}
              >
                <Icon name="merge" size={14} />
                {merging ? "合并中…" : "合并所选标签"}
              </button>
              <button
                className="todo-secondary-button"
                type="button"
                disabled={mutationBusy || (sourceIds.length === 0 && !targetId)}
                onClick={() => {
                  setSourceIds([]);
                  setTargetId(null);
                  setMergeError(null);
                  mergeAttemptRef.current = null;
                }}
              >
                清除选择
              </button>
            </div>
            {mergeError && (
              <p className="todo-inline-error" role="alert">
                {mergeError}
              </p>
            )}
          </section>

          <section aria-labelledby="tag-list-title">
            <div className="todo-section-heading">
              <h3 id="tag-list-title">工作空间标签</h3>
              <span className="tag-order-status" role="status" aria-live="polite">
                {reorderBusy ? "正在保存顺序…" : `${controller.tags.length} 个`}
              </span>
            </div>
            {controller.tags.length > 1 && (
              <p className="todo-muted-copy">
                拖动左侧手柄，或使用上下按钮调整顺序；筛选栏与待办中的标签会同步。
              </p>
            )}
            {reorderError && (
              <p className="todo-inline-error" role="alert">
                {reorderError}
              </p>
            )}
            {controller.tags.length === 0 && (
              <div className="todo-state-panel todo-state-panel-compact">
                <p>
                  {controller.tagsLoading
                    ? "正在加载标签…"
                    : "还没有标签。可在上方创建，或在待办详情中新建。"}
                </p>
              </div>
            )}
            <ul className="tag-manager-list">
              {controller.tags.map((tag, index) => {
                const isRename = renameId === tag.id;
                const isDeleteConfirm = deleteConfirmId === tag.id;
                const isSource = sourceIds.includes(tag.id);
                return (
                  <li
                    key={tag.id}
                    className={`tag-manager-row${draggingTagId === tag.id ? " is-dragging" : ""}`}
                    onDragOver={(event) => {
                      if (draggingTagId && draggingTagId !== tag.id) {
                        event.preventDefault();
                        event.dataTransfer.dropEffect = "move";
                      }
                    }}
                    onDrop={(event) => {
                      if (!draggingTagId) {
                        return;
                      }
                      event.preventDefault();
                      moveDraggedTagTo(draggingTagId, tag.id);
                      setDraggingTagId(null);
                    }}
                  >
                    <div className="tag-order-controls" role="group" aria-label={`排序 ${tag.name}`}>
                      <button
                        className="tag-order-handle"
                        type="button"
                        draggable={!mutationBusy}
                        aria-label={`拖动排序 ${tag.name}`}
                        title="拖动排序；聚焦后按 ↑/↓ 移动"
                        disabled={mutationBusy}
                        onDragStart={(event) => {
                          if (mutationBusy) {
                            event.preventDefault();
                            return;
                          }
                          setDraggingTagId(tag.id);
                          event.dataTransfer.effectAllowed = "move";
                          event.dataTransfer.setData("text/plain", tag.id);
                        }}
                        onDragEnd={() => setDraggingTagId(null)}
                        onKeyDown={(event) => {
                          if (event.key === "ArrowUp") {
                            event.preventDefault();
                            moveTagByOffset(index, -1);
                          } else if (event.key === "ArrowDown") {
                            event.preventDefault();
                            moveTagByOffset(index, 1);
                          }
                        }}
                      >
                        <Icon name="grip" size={14} />
                      </button>
                      <button
                        className="tag-order-move"
                        type="button"
                        aria-label={`上移 ${tag.name}`}
                        title="上移"
                        disabled={mutationBusy || index === 0}
                        onClick={() => moveTagByOffset(index, -1)}
                      >
                        <Icon name="chevron-up" size={12} />
                      </button>
                      <button
                        className="tag-order-move"
                        type="button"
                        aria-label={`下移 ${tag.name}`}
                        title="下移"
                        disabled={mutationBusy || index === controller.tags.length - 1}
                        onClick={() => moveTagByOffset(index, 1)}
                      >
                        <Icon name="chevron-down" size={12} />
                      </button>
                    </div>
                    <div className="tag-manager-selectors">
                      <label className="tag-checkbox-label">
                        <input
                          type="checkbox"
                          checked={isSource}
                          disabled={mutationBusy || tag.id === targetId}
                          aria-label={`选择 ${tag.name} 作为合并源`}
                          onChange={(event) => {
                            setMergeError(null);
                            mergeAttemptRef.current = null;
                            if (event.target.checked) {
                              setSourceIds((current) => [...current, tag.id]);
                              setTargetId((current) => (current === tag.id ? null : current));
                            } else {
                              setSourceIds((current) => current.filter((id) => id !== tag.id));
                            }
                          }}
                        />
                        <span className="tag-selector-caption">源</span>
                      </label>
                      <label className="tag-radio-label">
                        <input
                          type="radio"
                          name="tag-merge-target"
                          checked={targetId === tag.id}
                          disabled={mutationBusy || isSource}
                          aria-label={`将 ${tag.name} 设为合并目标`}
                          onChange={() => {
                            setMergeError(null);
                            mergeAttemptRef.current = null;
                            setTargetId(tag.id);
                            setSourceIds((current) => current.filter((id) => id !== tag.id));
                          }}
                        />
                        <span className="tag-selector-caption">目标</span>
                      </label>
                    </div>

                    <div className="tag-manager-main">
                      {isRename ? (
                        <div className="tag-rename-row">
                          <input
                            type="text"
                            aria-label={`重命名 ${tag.name}`}
                            value={renameName}
                            disabled={mutationBusy}
                            onChange={(event) => {
                              setRenameName(event.target.value);
                              setRenameError(null);
                              renameAttemptRef.current = null;
                            }}
                            onKeyDown={(event) => {
                              if (event.key === "Enter") {
                                event.preventDefault();
                                void submitRename(tag.id);
                              }
                            }}
                          />
                          <button
                            className="todo-button todo-button-primary"
                            type="button"
                            disabled={
                              renaming ||
                              mutationBusy ||
                              Boolean(renameLengthError) ||
                              !normalizeTagName(renameName)
                            }
                            onClick={() => void submitRename(tag.id)}
                          >
                            {renaming ? "保存中…" : "保存"}
                          </button>
                          <button
                            className="todo-secondary-button"
                            type="button"
                            disabled={renaming || mutationBusy}
                            onClick={() => {
                              setRenameId(null);
                              setRenameName("");
                              setRenameError(null);
                              renameAttemptRef.current = null;
                            }}
                          >
                            取消
                          </button>
                        </div>
                      ) : (
                        <div className="tag-manager-name-row">
                          <span
                            className={`tag-manager-badge todo-row-tag${tag.category ? " is-category" : ""}`}
                            style={tagVisualStyle(tag.color)}
                            title={tag.name}
                          >
                            {tag.category ? (
                              <>
                                <span className="todo-tag-category-prefix">{tag.category}</span>
                                <span className="todo-tag-category-value">{tag.value}</span>
                              </>
                            ) : (
                              <span className="todo-tag-single-label">{tag.name}</span>
                            )}
                          </span>
                          <span className="tag-revision">revision {tag.revision}</span>
                        </div>
                      )}
                      {(renameError || renameLengthError) && isRename && (
                        <p className="todo-inline-error" role="alert">
                          {renameError || renameLengthError}
                        </p>
                      )}
                    </div>

                    {!isRename && (
                      <div className="tag-manager-actions">
                        <button
                          className="todo-secondary-button"
                          type="button"
                          aria-label={`重命名 ${tag.name}`}
                          disabled={mutationBusy}
                          onClick={() => {
                            setRenameId(tag.id);
                            setRenameName(tag.name);
                            setRenameError(null);
                            renameAttemptRef.current = null;
                          }}
                        >
                          <Icon name="edit" size={13} />
                          重命名
                        </button>
                        {isDeleteConfirm ? (
                          <>
                            <button
                              className="todo-button todo-button-danger"
                              type="button"
                              disabled={deletingId === tag.id || mutationBusy}
                              onClick={() => void submitDelete(tag.id)}
                            >
                              {deletingId === tag.id ? "删除中…" : "确认删除"}
                            </button>
                            <button
                              className="todo-secondary-button"
                              type="button"
                              disabled={deletingId === tag.id || mutationBusy}
                              onClick={() => {
                                setDeleteConfirmId(null);
                                setDeleteError(null);
                                deleteAttemptRef.current = null;
                              }}
                            >
                              取消
                            </button>
                          </>
                        ) : (
                          <button
                            className="todo-secondary-button todo-danger-ghost"
                            type="button"
                            aria-label={`删除 ${tag.name}`}
                            disabled={mutationBusy}
                            onClick={() => {
                              setDeleteConfirmId(tag.id);
                              setDeleteError(null);
                              deleteAttemptRef.current = null;
                            }}
                          >
                            <Icon name="trash" size={13} />
                            删除
                          </button>
                        )}
                      </div>
                    )}

                    {isDeleteConfirm && (
                      <div className="tag-delete-confirm" role="alert">
                        <p>
                          确认删除「{tag.name}」？该标签会从所有待办中移除，此操作不可撤销。
                        </p>
                        {deleteError && deletingId !== tag.id && (
                          <p className="todo-inline-error" role="alert">
                            {deleteError}
                          </p>
                        )}
                      </div>
                    )}
                  </li>
                );
              })}
            </ul>
          </section>
        </div>
      </section>
    </div>
  );
}
