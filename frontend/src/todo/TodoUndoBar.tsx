import { Icon } from "../components/Icons";
import type { TodoController } from "./useTodoController";

interface TodoUndoBarProps {
  controller: TodoController;
}

export function TodoUndoBar({ controller }: TodoUndoBarProps) {
  const undo = controller.undo;
  if (!undo) {
    return null;
  }
  return (
    <div className="todo-undo-bar" role="status" aria-live="polite">
      <span className="todo-undo-icon" aria-hidden="true">
        <Icon name="check" size={13} />
      </span>
      <span className="todo-undo-copy">已完成「{undo.todo.title}」</span>
      {undo.error && (
        <span className="todo-undo-error" role="alert">
          {undo.error}
        </span>
      )}
      <button
        className="todo-button todo-button-primary todo-undo-button"
        type="button"
        disabled={undo.busy || !undo.retryable}
        onClick={() => void controller.undoCompletion()}
      >
        {undo.busy
          ? "撤销中…"
          : !undo.retryable
            ? "无法撤销"
            : undo.error
              ? "重试撤销"
              : "撤销"}
      </button>
    </div>
  );
}
