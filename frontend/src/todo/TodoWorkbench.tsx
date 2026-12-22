import { useEffect, useRef, useState } from "react";
import type { ConnectionState } from "../workbench/client";
import { Icon } from "../components/Icons";
import { formatSyncTimestamp } from "./todoPresentation";
import { QuickCreate } from "./QuickCreate";
import { TagManagerDialog } from "./TagManagerDialog";
import { TodoList } from "./TodoList";
import { TodoToolbar } from "./TodoToolbar";
import { TodoUndoBar } from "./TodoUndoBar";
import type { TodoController } from "./useTodoController";

interface TodoWorkbenchProps {
  controller: TodoController;
  connection: ConnectionState;
  notify: (message: string) => void;
  onSelectTodo?: (id: string, opener: HTMLElement) => void;
}

export function TodoWorkbench({
  controller,
  connection,
  notify,
  onSelectTodo,
}: TodoWorkbenchProps) {
  const [tagManagerOpen, setTagManagerOpen] = useState(false);
  const manageTagsButtonRef = useRef<HTMLButtonElement>(null);
  const tagManagerWasOpenRef = useRef(false);

  useEffect(() => {
    if (tagManagerOpen) {
      tagManagerWasOpenRef.current = true;
      return;
    }
    if (tagManagerWasOpenRef.current) {
      tagManagerWasOpenRef.current = false;
      manageTagsButtonRef.current?.focus();
    }
  }, [tagManagerOpen]);

  const offlineWithData = connection.status !== "ready" && controller.todos.length > 0;
  const stale = controller.listStatus === "stale" && controller.todos.length > 0;
  const showBanner = stale || offlineWithData;
  const bannerTime = controller.staleAtMs ?? controller.lastSyncedAtMs;

  return (
    <section className="todo-workbench" aria-labelledby="todo-view-title" tabIndex={-1}>
      <header className="todo-view-header">
        <div className="todo-view-heading">
          <p className="todo-eyebrow">TODO · 个人意图</p>
          <h1 id="todo-view-title">待办</h1>
          <p className="todo-sub">
            快速记下要做的事，用多个标签整理；所有写入、版本和活动记录都来自本地核心。
          </p>
        </div>
        <div className="todo-head-meta">
          <span className="todo-count-chip">
            {controller.incompleteCount === null
              ? "未完成数量同步中"
              : `${controller.incompleteCount} 项未完成`}
          </span>
          {controller.tags.length > 0 && (
            <span className="todo-count-chip todo-count-chip-muted">
              {controller.tags.length} 个标签
            </span>
          )}
        </div>
      </header>

      {showBanner && (
        <div className="todo-stale-banner" role="status">
          <Icon name="refresh" size={14} />
          <div className="todo-stale-copy">
            <strong>当前显示本地缓存，可能不是最新状态</strong>
            <span>
              {bannerTime
                ? `上次同步：${formatSyncTimestamp(bannerTime, controller.timeZone)}`
                : "尚未完成首次同步"}
              {controller.listError ? ` · ${controller.listError}` : ""}
            </span>
          </div>
          <button className="todo-button" type="button" onClick={controller.refreshAll}>
            重试
          </button>
        </div>
      )}

      <QuickCreate controller={controller} notify={notify} />

      <TodoToolbar
        controller={controller}
        manageTagsButtonRef={manageTagsButtonRef}
        onManageTags={() => setTagManagerOpen(true)}
      />

      <TodoList controller={controller} onSelectTodo={onSelectTodo} />

      <TodoUndoBar controller={controller} />

      {tagManagerOpen && (
        <TagManagerDialog
          controller={controller}
          notify={notify}
          onClose={() => setTagManagerOpen(false)}
        />
      )}
    </section>
  );
}
