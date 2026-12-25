import {
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type Ref,
} from "react";
import { Icon } from "../components/Icons";
import type { Tag } from "../workbench/client";
import type { TodoController } from "./useTodoController";
import { fitVisibleTagCount } from "./tagOverflow";
import { tagVisualStyle } from "./tagVisual";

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
    parts.push(`${controller.filterMode === "all" ? "同时包含" : "任一包含"} ${included.join(" ")}`);
  }
  if (excluded.length > 0) {
    parts.push(`排除 ${excluded.join(" ")}`);
  }
  return parts.join(" · ");
}

function TagLabel({ tag }: { tag: Tag }) {
  return tag.category ? (
    <>
      <span className="todo-tag-category-prefix">{tag.category}</span>
      <span className="todo-tag-category-value">{tag.value}</span>
    </>
  ) : (
    <span className="todo-tag-single-label">{tag.name}</span>
  );
}

export function TodoToolbar({
  controller,
  manageTagsButtonRef,
  onManageTags,
}: TodoToolbarProps) {
  const stripRef = useRef<HTMLDivElement>(null);
  const measureRef = useRef<HTMLDivElement>(null);
  const overflowTriggerRef = useRef<HTMLButtonElement>(null);
  const popoverRef = useRef<HTMLDivElement>(null);
  const [visibleCount, setVisibleCount] = useState(controller.tags.length);
  const [overflowOpenCount, setOverflowOpenCount] = useState<number | null>(null);
  const [overflowQuery, setOverflowQuery] = useState("");
  const summary = filterSummary(controller);

  useLayoutEffect(() => {
    const strip = stripRef.current;
    const measure = measureRef.current;
    if (!strip || !measure) {
      return;
    }
    const recalculate = () => {
      const width = strip.getBoundingClientRect().width || strip.clientWidth;
      const tagNodes = Array.from(
        measure.querySelectorAll<HTMLElement>("[data-measure-tag]"),
      );
      if (!width || tagNodes.length === 0) {
        setVisibleCount(controller.tags.length);
        return;
      }
      const widths = tagNodes.map((node) => node.getBoundingClientRect().width);
      const overflowWidth = Math.max(
        measure.querySelector<HTMLElement>("[data-measure-overflow]")?.getBoundingClientRect()
          .width ?? 0,
        72,
      );
      setVisibleCount(fitVisibleTagCount(widths, width, 5, overflowWidth));
    };
    recalculate();
    const observer =
      typeof ResizeObserver === "undefined" ? null : new ResizeObserver(recalculate);
    observer?.observe(strip);
    window.addEventListener("resize", recalculate);
    return () => {
      observer?.disconnect();
      window.removeEventListener("resize", recalculate);
    };
  }, [
    controller.excludedTagIds,
    controller.includedTagIds,
    controller.tags,
  ]);

  const shownCount = Math.min(visibleCount, controller.tags.length);
  const visibleTags = controller.tags.slice(0, shownCount);
  const hiddenTags = controller.tags.slice(shownCount);
  const overflowOpen =
    overflowOpenCount !== null && overflowOpenCount === hiddenTags.length;
  useEffect(() => {
    if (!overflowOpen) {
      return;
    }
    const handleMouseDown = (event: MouseEvent) => {
      const target = event.target as Node;
      if (
        popoverRef.current?.contains(target) ||
        overflowTriggerRef.current?.contains(target)
      ) {
        return;
      }
      setOverflowOpenCount(null);
    };
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key !== "Escape") {
        return;
      }
      setOverflowOpenCount(null);
      overflowTriggerRef.current?.focus();
    };
    document.addEventListener("mousedown", handleMouseDown);
    document.addEventListener("keydown", handleKeyDown);
    return () => {
      document.removeEventListener("mousedown", handleMouseDown);
      document.removeEventListener("keydown", handleKeyDown);
    };
  }, [overflowOpen]);

  const hiddenActiveCount = hiddenTags.filter(
    (tag) =>
      controller.includedTagIds.includes(tag.id) ||
      controller.excludedTagIds.includes(tag.id),
  ).length;
  const filteredHiddenTags = useMemo(() => {
    const query = overflowQuery.normalize("NFKC").trim().toLowerCase();
    if (!query) {
      return hiddenTags;
    }
    return hiddenTags.filter((tag) =>
      tag.name.normalize("NFKC").toLowerCase().includes(query),
    );
  }, [hiddenTags, overflowQuery]);

  const renderFilterTag = (tag: Tag, idPrefix: string) => {
    const included = controller.includedTagIds.includes(tag.id);
    const excluded = controller.excludedTagIds.includes(tag.id);
    const state = included ? "included" : excluded ? "excluded" : "none";
    return (
      <button
        key={`${idPrefix}-${tag.id}`}
        className={`todo-filter-tag${tag.category ? " is-category" : ""} is-${state}`}
        type="button"
        aria-pressed={included || excluded}
        aria-label={`${tag.name}${included ? "，已包含" : excluded ? "，已排除" : ""}`}
        data-filter-state={state}
        style={tagVisualStyle(tag.color)}
        title={tag.name}
        onClick={(event) => controller.toggleTagFilter(tag.id, event.shiftKey)}
        onKeyDown={(event) => {
          if (event.key === "Enter" && event.shiftKey) {
            event.preventDefault();
            controller.toggleTagFilter(tag.id, true);
          }
        }}
      >
        <TagLabel tag={tag} />
      </button>
    );
  };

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

        <div
          ref={stripRef}
          className="todo-filter-tags"
          role="group"
          aria-label="标签筛选"
        >
          {visibleTags.map((tag) => renderFilterTag(tag, "bar"))}
          {hiddenTags.length > 0 && (
            <button
              ref={overflowTriggerRef}
              className={`todo-filter-more${hiddenActiveCount > 0 ? " is-active" : ""}`}
              type="button"
              aria-haspopup="dialog"
              aria-expanded={overflowOpen}
              aria-controls="todo-tag-overflow"
              aria-label={`显示其余 ${hiddenTags.length} 个标签${
                hiddenActiveCount > 0 ? `，其中 ${hiddenActiveCount} 个已筛选` : ""
              }`}
              title="展开其余标签"
              onClick={() => {
                setOverflowOpenCount(overflowOpen ? null : hiddenTags.length);
                setOverflowQuery("");
              }}
            >
              更多 {hiddenTags.length}
              <Icon name="chevron-down" size={11} />
            </button>
          )}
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
          <div ref={measureRef} className="todo-filter-tag-measure" aria-hidden="true">
            {controller.tags.map((tag) => {
              const included = controller.includedTagIds.includes(tag.id);
              const excluded = controller.excludedTagIds.includes(tag.id);
              return (
                <span
                  key={`measure-${tag.id}`}
                  data-measure-tag
                  className={`todo-filter-tag-probe${tag.category ? " is-category" : ""}${
                    included ? " is-included" : excluded ? " is-excluded" : ""
                  }`}
                  style={tagVisualStyle(tag.color)}
                >
                  <TagLabel tag={tag} />
                </span>
              );
            })}
            <span data-measure-overflow className="todo-filter-more-probe">
              更多 {controller.tags.length}
            </span>
          </div>
          {overflowOpen && hiddenTags.length > 0 && (
            <div
              ref={popoverRef}
              id="todo-tag-overflow"
              className="todo-tag-overflow-popover"
              role="dialog"
              aria-label="其余标签"
            >
              <div className="todo-tag-overflow-head">
                <div>
                  <strong>其余标签</strong>
                  <span>{hiddenTags.length} 个</span>
                </div>
                <button
                  className="todo-icon-button"
                  type="button"
                  aria-label="关闭其余标签"
                  onClick={() => {
                    setOverflowOpenCount(null);
                    overflowTriggerRef.current?.focus();
                  }}
                >
                  <Icon name="close" size={13} />
                </button>
              </div>
              {hiddenTags.length > 8 && (
                <label className="todo-tag-overflow-search">
                  <Icon name="search" size={13} />
                  <span className="sr-only">搜索其余标签</span>
                  <input
                    type="search"
                    placeholder="搜索其余标签"
                    value={overflowQuery}
                    onChange={(event) => setOverflowQuery(event.target.value)}
                    autoComplete="off"
                  />
                </label>
              )}
              <div className="todo-tag-overflow-list">
                {filteredHiddenTags.map((tag) => renderFilterTag(tag, "overflow"))}
                {filteredHiddenTags.length === 0 && (
                  <span className="todo-muted-copy">没有匹配的标签</span>
                )}
              </div>
            </div>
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
