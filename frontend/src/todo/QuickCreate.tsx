import {
  useMemo,
  useRef,
  useState,
  type FormEvent,
  type KeyboardEvent,
} from "react";
import { Icon } from "../components/Icons";
import type { Tag } from "../workbench/client";
import {
  isWorkbenchError,
  toastMessageForError,
} from "../workbench/errors";
import { createIdempotencyKey } from "../workbench/ids";
import type { TodoController } from "./useTodoController";
import { parseQuickCreateText, tagNameLengthError } from "./todoPresentation";
import { orderTagsByWorkspace, tagVisualStyle } from "./tagVisual";

interface QuickCreateProps {
  controller: TodoController;
  notify: (message: string) => void;
}

interface ActiveTagToken {
  start: number;
  end: number;
  query: string;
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

function activeTagToken(value: string, caret: number): ActiveTagToken | null {
  const hashIndex = value.lastIndexOf("#", Math.max(0, caret - 1));
  if (hashIndex < 0) {
    return null;
  }
  if (hashIndex > 0 && !/\s/u.test(value[hashIndex - 1] ?? "")) {
    return null;
  }
  const query = value.slice(hashIndex + 1, caret);
  if (/[\s#]/u.test(query)) {
    return null;
  }
  let end = caret;
  while (end < value.length && !/[\s#]/u.test(value[end] ?? "")) {
    end += 1;
  }
  return { start: hashIndex, end, query };
}

function removeTagToken(value: string, token: ActiveTagToken): { value: string; caret: number } {
  const before = value.slice(0, token.start).replace(/\s+$/u, "");
  const after = value.slice(token.end).replace(/^\s+/u, "");
  const next = `${before}${before && after ? " " : ""}${after}`;
  return { value: next, caret: before.length };
}

function sameTagIds(left: Tag[], right: Tag[]): boolean {
  if (left.length !== right.length) {
    return false;
  }
  const rightIds = new Set(right.map((tag) => tag.id));
  return left.every((tag) => rightIds.has(tag.id));
}

export function QuickCreate({ controller, notify }: QuickCreateProps) {
  const [value, setValue] = useState("");
  const [caret, setCaret] = useState(0);
  const [dismissed, setDismissed] = useState(false);
  const [activeIndex, setActiveIndex] = useState(0);
  const [selectedTags, setSelectedTags] = useState<Tag[]>([]);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  const attemptRef = useRef<{ raw: string; idempotencyKey: string } | null>(null);

  const token = activeTagToken(value, caret);
  const normalizedQuery = token?.query.normalize("NFKC").trim().toLowerCase() ?? "";
  const tagMatches = useMemo(() => {
    if (!token) {
      return [];
    }
    const selectedIds = new Set(selectedTags.map((tag) => tag.id));
    return controller.tags
      .filter(
        (tag) =>
          !selectedIds.has(tag.id) &&
          (!normalizedQuery ||
            tag.name.normalize("NFKC").trim().toLowerCase().includes(normalizedQuery)),
      )
      .slice(0, 10);
  }, [controller.tags, normalizedQuery, selectedTags, token]);
  const tagMenuOpen = Boolean(token) && !dismissed;
  const tagQueryError = token ? tagNameLengthError(token.query) : null;
  const selectedOptionIndex = Math.min(activeIndex, Math.max(tagMatches.length - 1, 0));

  const focusInputAt = (nextValue: string, nextCaret: number) => {
    setValue(nextValue);
    setCaret(nextCaret);
    window.requestAnimationFrame(() => {
      const input = inputRef.current;
      if (!input) {
        return;
      }
      input.focus();
      input.setSelectionRange(nextCaret, nextCaret);
    });
  };

  const addTagFromToken = (tag: Tag) => {
    if (!token) {
      return;
    }
    setSelectedTags((current) =>
      current.some((item) => item.id === tag.id) ? current : [...current, tag],
    );
    const removed = removeTagToken(value, token);
    setDismissed(false);
    setActiveIndex(0);
    setError(null);
    focusInputAt(removed.value, removed.caret);
  };

  const submit = async () => {
    if (submitting) {
      return;
    }
    const raw = value;
    const submittedSelectedTags = selectedTags;
    const parsed = parseQuickCreateText(raw);
    if (!parsed.title) {
      setError("请填写待办标题");
      notify("请填写待办标题");
      inputRef.current?.focus();
      return;
    }
    const selectedNames = submittedSelectedTags.map((tag) => tag.name);
    const tagNames: string[] = [];
    const seenKeys = new Set<string>();
    for (const name of [...selectedNames, ...parsed.tagNames]) {
      const key = name.normalize("NFKC").trim().toLowerCase();
      if (key && !seenKeys.has(key)) {
        seenKeys.add(key);
        tagNames.push(name);
      }
    }
    if (!attemptRef.current || attemptRef.current.raw !== raw) {
      attemptRef.current = { raw, idempotencyKey: createIdempotencyKey() };
    }
    setSubmitting(true);
    setError(null);
    try {
      const created = await controller.createTodo(
        tagNames.length > 0
          ? { title: parsed.title, tag_names: tagNames }
          : { title: parsed.title },
        { idempotencyKey: attemptRef.current.idempotencyKey },
      );
      if (attemptRef.current.raw === raw) {
        attemptRef.current = null;
      }
      setValue((current) => (current === raw ? "" : current));
      setSelectedTags((current) =>
        sameTagIds(current, submittedSelectedTags) ? [] : current,
      );
      if (inputRef.current?.value === raw) {
        setError(null);
      }
      setDismissed(true);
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

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    void submit();
  };

  const handleKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.nativeEvent.isComposing || event.keyCode === 229) {
      return;
    }
    if (tagMenuOpen && tagQueryError) {
      event.preventDefault();
      setError(tagQueryError);
      notify(tagQueryError);
      return;
    }
    if (tagMenuOpen && tagMatches.length > 0) {
      if (event.key === "ArrowDown") {
        event.preventDefault();
        setActiveIndex((current) => (current + 1) % tagMatches.length);
        return;
      }
      if (event.key === "ArrowUp") {
        event.preventDefault();
        setActiveIndex((current) => (current - 1 + tagMatches.length) % tagMatches.length);
        return;
      }
      if (event.key === "Enter") {
        event.preventDefault();
        addTagFromToken(tagMatches[selectedOptionIndex] ?? tagMatches[0]!);
        return;
      }
      if (event.key === "Escape") {
        event.preventDefault();
        setDismissed(true);
        return;
      }
    }
    if (event.key !== "Enter") {
      return;
    }
    event.preventDefault();
    void submit();
  };

  return (
    <form className="todo-quick-create" onSubmit={handleSubmit}>
      <div className="todo-quick-row">
        <Icon name="plus" size={16} />
        <div className="todo-quick-input-wrap">
          <input
            ref={inputRef}
            type="text"
            aria-label="快速记录待办"
            aria-autocomplete="list"
            aria-expanded={tagMenuOpen}
            aria-controls="todo-quick-tag-suggestions"
            aria-activedescendant={
              tagMenuOpen && tagMatches.length > 0
                ? `todo-quick-tag-option-${tagMatches[selectedOptionIndex]?.id}`
                : undefined
            }
            placeholder="快速记录：写下要做的事，输入 # 选择标签"
            value={value}
            onChange={(event) => {
              const next = event.target.value;
              setValue(next);
              setCaret(event.target.selectionStart ?? next.length);
              setDismissed(false);
              setActiveIndex(0);
              if (attemptRef.current && attemptRef.current.raw !== next) {
                attemptRef.current = null;
              }
              if (error) {
                setError(null);
              }
            }}
            onSelect={(event) => {
              setCaret(event.currentTarget.selectionStart ?? value.length);
              setDismissed(false);
            }}
            onFocus={(event) => {
              setCaret(event.currentTarget.selectionStart ?? value.length);
              setDismissed(false);
            }}
            onBlur={() => setDismissed(true)}
            onKeyDown={handleKeyDown}
            autoComplete="off"
            maxLength={512}
          />
          {tagMenuOpen && (
            <div
              className="todo-quick-tag-menu"
              id="todo-quick-tag-suggestions"
              role="listbox"
              aria-label="快速选择标签"
            >
              {tagMatches.map((tag, index) => (
                <button
                  key={tag.id}
                  id={`todo-quick-tag-option-${tag.id}`}
                  className="todo-quick-tag-option"
                  type="button"
                  role="option"
                  aria-selected={index === selectedOptionIndex}
                  onMouseEnter={() => setActiveIndex(index)}
                  onMouseDown={(event) => {
                    event.preventDefault();
                    addTagFromToken(tag);
                  }}
                >
                  <span
                    className={`todo-row-tag todo-quick-tag-option-preview${tag.category ? " is-category" : ""}`}
                    style={tagVisualStyle(tag.color)}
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
                  <span className="todo-quick-tag-option-meta">
                    {tag.category ? "分类标签" : "单标签"}
                  </span>
                </button>
              ))}
              {tagMatches.length === 0 && (
                <div className="todo-quick-tag-empty">
                  {tagQueryError
                    ? tagQueryError
                    : normalizedQuery
                      ? `未找到匹配标签；回车仍可按 #${token?.query.trim()} 创建`
                      : "输入标签名称快速筛选"}
                </div>
              )}
            </div>
          )}
        </div>
        <span className="todo-quick-hint">Enter 创建</span>
        <button
          className="todo-button todo-button-primary todo-quick-submit"
          type="submit"
          disabled={submitting || (value.trim() === "" && selectedTags.length === 0)}
        >
          {submitting ? "创建中…" : "创建"}
        </button>
      </div>
      {selectedTags.length > 0 && (
        <div className="todo-quick-selected-tags" aria-label="已选标签">
          {orderTagsByWorkspace(selectedTags, controller.tags).map((tag) => (
            <span
              className="todo-inline-tag-item todo-quick-selected-tag-item"
              key={tag.id}
              style={tagVisualStyle(tag.color)}
            >
              <span
                className={`todo-row-tag todo-quick-selected-tag${tag.category ? " is-category" : ""}`}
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
              <span className="todo-inline-tag-actions todo-quick-selected-tag-actions">
                <button
                  className="todo-quick-selected-tag-remove"
                  type="button"
                  aria-label={`移除快速记录标签 ${tag.name}`}
                  onMouseDown={(event) => event.preventDefault()}
                  onClick={() => {
                    setSelectedTags((current) =>
                      current.filter((item) => item.id !== tag.id),
                    );
                    inputRef.current?.focus();
                  }}
                >
                  <Icon name="minus" size={9} />
                </button>
              </span>
            </span>
          ))}
        </div>
      )}
      {error && (
        <p className="todo-inline-error" role="alert">
          {error}
        </p>
      )}
    </form>
  );
}
