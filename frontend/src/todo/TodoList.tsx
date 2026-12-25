import { useState } from "react";
import { Icon } from "../components/Icons";
import type { Todo, TodoPriority } from "../workbench/client";
import {
  formatDueSummary,
  formatReminderSummary,
  formatSourceSummary,
  priorityLabel,
  statusLabel,
  websiteLinkLabel,
  websiteLinkURL,
} from "./todoPresentation";
import type { TodoController } from "./useTodoController";
import { orderTagsByWorkspace, tagVisualStyle } from "./tagVisual";

interface TodoListProps {
  controller: TodoController;
  onSelectTodo?: (id: string, opener: HTMLElement) => void;
}

function priorityTone(priority: TodoPriority): string {
  if (priority === "P0") {
    return "is-danger";
  }
  if (priority === "P1") {
    return "is-warning";
  }
  return "";
}

function TodoRow({
  todo,
  controller,
  overdue,
  onSelect,
}: {
  todo: Todo;
  controller: TodoController;
  overdue: boolean;
  onSelect: (id: string, opener: HTMLElement) => void;
}) {
  const pending = controller.pendingTodoIds.includes(todo.id);
  const error = controller.todoErrors[todo.id];
  const closed = todo.status === "done" || todo.status === "canceled";
  const due = formatDueSummary(todo, controller.timeZone);
  const reminder = formatReminderSummary(todo.remind_at_ms, controller.timeZone);
  const websiteLinks = (todo.links ?? []).filter((link) => websiteLinkURL(link) !== null);
  const primaryLink = websiteLinks.length === 1 ? websiteLinks[0] : null;
  const inlineLinks =
    websiteLinks.length > 1
      ? websiteLinks.filter((link) => Boolean(link.label_snapshot?.trim()))
      : [];
  const checkboxLabel =
    todo.status === "done"
      ? `重新打开待办：${todo.title}`
      : todo.status === "canceled"
        ? `重新打开已取消的待办：${todo.title}`
        : `标记完成：${todo.title}`;

  return (
    <div className="todo-row" role="listitem" data-selected={controller.selectedId === todo.id}>
      <button
        className={`todo-check${todo.status === "done" ? " is-done" : ""}${
          todo.status === "canceled" ? " is-canceled" : ""
        }${pending ? " is-pending" : ""}`}
        type="button"
        role="checkbox"
        aria-checked={todo.status === "done"}
        aria-label={checkboxLabel}
        aria-busy={pending}
        disabled={pending}
        onClick={() => {
          if (closed) {
            void controller.reopenTodo(todo);
          } else {
            void controller.completeTodo(todo);
          }
        }}
      >
        <span className="todo-checkbox-visual" aria-hidden="true">
          {todo.status === "done" && <Icon name="check" size={12} />}
          {todo.status === "canceled" && <Icon name="close" size={10} />}
        </span>
      </button>

      <div className="todo-row-body">
        <div className="todo-row-main">
          <div className="todo-row-line">
            {primaryLink ? (
              <a
                className="todo-row-title todo-row-title-link"
                href={websiteLinkURL(primaryLink) ?? undefined}
                title={primaryLink.target_id}
                onClick={(event) => {
                  event.preventDefault();
                  const url = websiteLinkURL(primaryLink);
                  if (url) {
                    void controller.openExternalURL(url).catch(() => undefined);
                  }
                }}
              >
                {todo.title}
              </a>
            ) : (
              <button
                className="todo-row-title-button"
                type="button"
                aria-label={`打开待办：${todo.title}`}
                aria-pressed={controller.selectedId === todo.id}
                onClick={(event) => onSelect(todo.id, event.currentTarget)}
              >
                <span className="todo-row-title">{todo.title}</span>
              </button>
            )}
            {todo.priority && (
              <span className={`todo-chip ${priorityTone(todo.priority)}`}>
                {priorityLabel(todo.priority)}
              </span>
            )}
            {(todo.status_label_id !== null ||
              todo.status === "doing" ||
              todo.status === "waiting" ||
              todo.status === "blocked" ||
              todo.status === "canceled") && (
              <span className="todo-chip todo-chip-muted">
                {todo.status_label || statusLabel(todo.status)}
              </span>
            )}
            {primaryLink && (
              <button
                className="todo-row-open-details"
                type="button"
                aria-label={`打开待办：${todo.title}`}
                title="打开待办详情"
                aria-pressed={controller.selectedId === todo.id}
                onClick={(event) => onSelect(todo.id, event.currentTarget)}
              >
                <Icon name="edit" size={12} />
              </button>
            )}
          </div>
          <span className="todo-row-meta">
            {orderTagsByWorkspace(todo.tags, controller.tags).map((tag) => {
                const included = controller.includedTagIds.includes(tag.id);
                const excluded = controller.excludedTagIds.includes(tag.id);
                const filterState = included ? "included" : excluded ? "excluded" : "none";
                return (
                  <button
                    className={`todo-row-tag is-filterable${tag.category ? " is-category" : ""}${
                      included ? " is-included" : excluded ? " is-excluded" : ""
                    }`}
                    key={tag.id}
                    type="button"
                    style={tagVisualStyle(tag.color)}
                    aria-label={`按标签筛选 ${tag.name}${included ? "，已包含" : excluded ? "，已排除" : ""}`}
                    aria-pressed={included || excluded}
                    data-filter-state={filterState}
                    title="点击筛选，Shift 点击排除"
                    onClick={(event) => controller.toggleTagFilter(tag.id, event.shiftKey)}
                  >
                    {tag.category ? (
                      <>
                        <span className="todo-tag-category-prefix">{tag.category}</span>
                        <span className="todo-tag-category-value">{tag.value}</span>
                      </>
                    ) : (
                      <span className="todo-tag-single-label">{tag.name}</span>
                    )}
                  </button>
                );
              })}
            {due && (
              <span className={`todo-meta-item${overdue ? " is-warning" : ""}`}>
                <Icon name="calendar" size={11} />
                到期 {due}
              </span>
            )}
            {reminder && (
              <span className="todo-meta-item">
                <Icon name="bell" size={11} />
                提醒 {reminder}
              </span>
            )}
            <span className="todo-meta-item">
              <Icon name="flag" size={11} />
              {formatSourceSummary(todo)}
            </span>
            {inlineLinks.map((link) => (
              <a
                className="todo-row-meta-link"
                key={link.id}
                href={websiteLinkURL(link) ?? undefined}
                title={link.target_id}
                onClick={(event) => {
                  event.preventDefault();
                  const url = websiteLinkURL(link);
                  if (url) {
                    void controller.openExternalURL(url).catch(() => undefined);
                  }
                }}
              >
                {websiteLinkLabel(link)}
              </a>
            ))}
          </span>
        </div>
        {pending && (
          <span className="todo-row-pending" role="status">
            {closed ? "正在重新打开…" : "正在完成…"}
          </span>
        )}
        {error && (
          <div className="todo-row-error" role="alert">
            <span>{error}</span>
            <button
              className="todo-text-button"
              type="button"
              onClick={() => void controller.retryRowAction(todo.id)}
            >
              重试
            </button>
            <button
              className="todo-text-button todo-text-button-muted"
              type="button"
              onClick={() => controller.dismissRowError(todo.id)}
            >
              关闭
            </button>
          </div>
        )}
      </div>
    </div>
  );
}

export function TodoList({ controller, onSelectTodo }: TodoListProps) {
  const [completedExpanded, setCompletedExpanded] = useState(false);

  if (
    (controller.listStatus === "idle" ||
      controller.listStatus === "loading" ||
      controller.listStatus === "refreshing") &&
    controller.todos.length === 0
  ) {
    return (
      <div className="todo-state-panel" role="status">
        <Icon name="todo" size={22} />
        <h2>正在加载待办</h2>
        <p>正在读取本地核心中的真实数据…</p>
      </div>
    );
  }

  if (controller.listStatus === "error" && controller.todos.length === 0) {
    return (
      <div className="todo-state-panel is-error" role="alert">
        <Icon name="todo" size={22} />
        <h2>待办加载失败</h2>
        <p>{controller.listError ?? "本地核心暂时不可用。"}</p>
        <button className="todo-button" type="button" onClick={controller.refreshAll}>
          重试
        </button>
      </div>
    );
  }

  if (controller.todos.length === 0) {
    return (
      <div className="todo-state-panel">
        <Icon name="todo" size={22} />
        <h2>{controller.hasActiveFilters ? "没有符合条件的待办" : "还没有待办"}</h2>
        <p>
          {controller.hasActiveFilters
            ? "调整搜索或标签条件，或清除筛选查看全部待办。"
            : "在上方快速记录一条，在详情中管理标签与状态。"}
        </p>
        {controller.hasActiveFilters && (
          <button className="todo-button" type="button" onClick={controller.clearFilters}>
            清除筛选
          </button>
        )}
      </div>
    );
  }

  return (
    <div className="todo-groups">
      {controller.groups.map((group) => {
        const collapsed = group.collapsible && !completedExpanded;
        const headingId = `todo-group-${group.id}`;
        const items = group.items;
        return (
          <section className="todo-group" key={group.id} aria-labelledby={headingId}>
            <div className="todo-group-header">
              {group.collapsible ? (
                <button
                  className="todo-group-toggle"
                  type="button"
                  aria-expanded={completedExpanded}
                  aria-controls="todo-completed-list"
                  aria-label={`${group.label}，${items.length} 项`}
                  onClick={() => setCompletedExpanded((current) => !current)}
                >
                  <Icon
                    name="chevron-down"
                    size={13}
                    className={completedExpanded ? "todo-chevron is-expanded" : "todo-chevron"}
                  />
                  <span id={headingId}>{group.label}</span>
                  <span className="todo-group-count">{items.length}</span>
                </button>
              ) : (
                <h2 id={headingId} className="todo-group-title">
                  {group.label}
                  <span className="todo-group-count">{items.length}</span>
                </h2>
              )}
            </div>
            {!collapsed && (
              <div
                className="todo-group-list"
                id={group.collapsible ? "todo-completed-list" : undefined}
                role="list"
                aria-labelledby={headingId}
              >
                {items.map((todo) => (
                  <TodoRow
                    key={todo.id}
                    todo={todo}
                    controller={controller}
                    overdue={group.id === "overdue"}
                    onSelect={(id, opener) =>
                      onSelectTodo ? onSelectTodo(id, opener) : controller.selectTodo(id)
                    }
                  />
                ))}
              </div>
            )}
          </section>
        );
      })}

      {controller.hasMore && (
        <div className="todo-load-more">
          <button
            className="todo-secondary-button"
            type="button"
            disabled={controller.loadingMore}
            onClick={controller.loadMore}
          >
            {controller.loadingMore ? "正在加载…" : "加载更多"}
          </button>
          {controller.loadMoreError && (
            <span className="todo-inline-error" role="alert">
              {controller.loadMoreError}
            </span>
          )}
        </div>
      )}
    </div>
  );
}
