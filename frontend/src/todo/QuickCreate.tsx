import { useRef, useState, type FormEvent, type KeyboardEvent } from "react";
import { Icon } from "../components/Icons";
import {
  isWorkbenchError,
  toastMessageForError,
} from "../workbench/errors";
import { createIdempotencyKey } from "../workbench/ids";
import type { TodoController } from "./useTodoController";
import { parseQuickCreateText } from "./todoPresentation";

interface QuickCreateProps {
  controller: TodoController;
  notify: (message: string) => void;
}

function messageForQuickCreate(error: unknown): string {
  if (isWorkbenchError(error)) {
    return toastMessageForError(error);
  }
  if (error instanceof Error && error.message) {
    return error.message;
  }
  return "创建失败，请稍后重试";
}

export function QuickCreate({ controller, notify }: QuickCreateProps) {
  const [value, setValue] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  const attemptRef = useRef<{ raw: string; idempotencyKey: string } | null>(null);

  const submit = async () => {
    if (submitting) {
      return;
    }
    const raw = value;
    if (!raw.trim()) {
      setError("请填写待办标题");
      inputRef.current?.focus();
      return;
    }
    if (!attemptRef.current || attemptRef.current.raw !== raw) {
      attemptRef.current = { raw, idempotencyKey: createIdempotencyKey() };
    }
    const parsed = parseQuickCreateText(raw);
    if (!parsed.title) {
      setError("请填写待办标题");
      notify("请填写待办标题");
      inputRef.current?.focus();
      return;
    }
    setSubmitting(true);
    setError(null);
    try {
      const created = await controller.createTodo(
        { title: parsed.title, tag_names: parsed.tagNames },
        { idempotencyKey: attemptRef.current.idempotencyKey },
      );
      if (attemptRef.current.raw === raw) {
        attemptRef.current = null;
      }
      setValue((current) => (current === raw ? "" : current));
      if (currentValueEquals(raw)) {
        setError(null);
      }
      notify(`已创建「${created.title}」`);
    } catch (caught) {
      const message = messageForQuickCreate(caught);
      setError(message);
      notify(message);
    } finally {
      setSubmitting(false);
      inputRef.current?.focus();
    }
  };

  const currentValueEquals = (raw: string) => {
    return inputRef.current?.value === raw;
  };

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    void submit();
  };

  const handleKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key !== "Enter") {
      return;
    }
    if (event.nativeEvent.isComposing || event.keyCode === 229) {
      return;
    }
    event.preventDefault();
    void submit();
  };

  return (
    <form className="todo-quick-create" onSubmit={handleSubmit}>
      <div className="todo-quick-row">
        <Icon name="plus" size={16} />
        <input
          ref={inputRef}
          type="text"
          aria-label="快速记录待办"
          placeholder="快速记录：写下要做的事，用 #标签 整理…"
          value={value}
          onChange={(event) => {
            const next = event.target.value;
            setValue(next);
            if (attemptRef.current && attemptRef.current.raw !== next) {
              attemptRef.current = null;
            }
            if (error) {
              setError(null);
            }
          }}
          onKeyDown={handleKeyDown}
          autoComplete="off"
          maxLength={512}
        />
        <span className="todo-quick-hint">Enter 创建</span>
        <button
          className="todo-button todo-button-primary todo-quick-submit"
          type="submit"
          disabled={submitting || value.trim() === ""}
        >
          {submitting ? "创建中…" : "创建"}
        </button>
      </div>
      {error && (
        <p className="todo-inline-error" role="alert">
          {error}
        </p>
      )}
    </form>
  );
}
