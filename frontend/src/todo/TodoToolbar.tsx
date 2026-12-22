import type { Ref } from "react";
import { Icon } from "../components/Icons";
import type { TodoController } from "./useTodoController";

interface TodoToolbarProps {
  controller: TodoController;
  manageTagsButtonRef: Ref<HTMLButtonElement>;
  onManageTags: () => void;
}

function filterSummary(controller: TodoController): string {
  const included = controller.includedTagIds
    .map((id) => controller.tags.find((tag) => tag.id === id)?.name)
    .filter((name): name is string => Boolean(name));
  const excluded = controller.excludedTagIds
    .map((id) => controller.tags.find((tag) => tag.id === id)?.name)
    .filter((name): name is string => Boolean(name));
  const parts: string[] = [];
  if (controller.searchText.trim()) {
    parts.push(`搜索「${controller.searchText.trim()}」`);
  }
  if (included.length > 0) {
    parts.push(`${controller.filterMode === "all" ? "同时包含" : "任一包含"} ${included.map((name) => `#${name}`).join(" ")}`);
  }
  if (excluded.length > 0) {
    parts.push(`排除 ${excluded.map((name) => `#${name}`).join(" ")}`);
  }
  return parts.join(" · ");
}

export function TodoToolbar({
  controller,
  manageTagsButtonRef,
  onManageTags,
}: TodoToolbarProps) {
  const summary = filterSummary(controller);
  const countLabel =
    controller.listStatus === "idle" ||
    controller.listStatus === "loading" ||
    (controller.listStatus === "refreshing" && controller.todos.length === 0)
      ? "正在加载…"
      : controller.hasMore
        ? `已加载 ${controller.todos.length} 项`
        : `${controller.todos.length} 项`;

  return (
    <div className="todo-toolbar-shell">
      <div className="todo-toolbar">
        <label className="todo-search">
          <Icon name="search" size={14} />
          <span className="sr-only">搜索待办</span>
          <input
            type="search"
            aria-label="搜索待办"
            placeholder="搜索标题、备注和标签"
            value={controller.searchText}
            onChange={(event) => controller.setSearchText(event.target.value)}
            autoComplete="off"
          />
        </label>

        <div className="todo-filter-tags" role="group" aria-label="标签筛选">
          {controller.tags.map((tag) => {
            const included = controller.includedTagIds.includes(tag.id);
            const excluded = controller.excludedTagIds.includes(tag.id);
            const state = included ? "included" : excluded ? "excluded" : "none";
            return (
              <button
                key={tag.id}
                className={`todo-filter-tag is-${state}`}
                type="button"
                aria-pressed={included || excluded}
                aria-label={`${tag.name}${included ? "，已包含" : excluded ? "，已排除" : ""}`}
                data-filter-state={state}
                onClick={(event) => controller.toggleTagFilter(tag.id, event.shiftKey)}
                onKeyDown={(event) => {
                  if (event.key === "Enter" && event.shiftKey) {
                    event.preventDefault();
                    controller.toggleTagFilter(tag.id, true);
                  }
                }}
              >
                #{tag.name}
              </button>
            );
          })}
          {controller.tags.length === 0 && !controller.tagsError && (
            <span className="todo-muted-copy">
              {controller.tagsLoading ? "标签加载中…" : "暂无标签"}
            </span>
          )}
          {controller.tagsError && (
            <button
              className="todo-text-button"
              type="button"
              onClick={() => void controller.refreshTags()}
            >
              标签加载失败，重试
            </button>
          )}
        </div>

        <div className="todo-toolbar-actions">
          <button
            className="todo-secondary-button"
            type="button"
            aria-label={`标签匹配方式：${controller.filterMode === "all" ? "全部标签" : "任一标签"}`}
            onClick={() =>
              controller.setFilterMode(controller.filterMode === "all" ? "any" : "all")
            }
          >
            {controller.filterMode === "all" ? "全部标签" : "任一标签"}
          </button>
          <button
            ref={manageTagsButtonRef}
            className="todo-secondary-button"
            type="button"
            onClick={onManageTags}
          >
            <Icon name="tag" size={14} />
            管理标签
          </button>
        </div>
      </div>

      <div className="todo-result-line">
        <span role="status" aria-live="polite">
          {countLabel}
        </span>
        {controller.listStatus === "refreshing" && <span>正在刷新…</span>}
        {summary && <span className="todo-active-filter">{summary}</span>}
        <span className="todo-result-hint">Shift 点击标签可排除</span>
        {controller.hasActiveFilters && (
          <button className="todo-text-button" type="button" onClick={controller.clearFilters}>
            清除筛选
          </button>
        )}
      </div>
    </div>
  );
}
