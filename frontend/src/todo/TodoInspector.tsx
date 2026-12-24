import {
  useEffect,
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
  dueKindLabel,
  formatDateTime,
  formatLinkTarget,
  activityActorLabel,
  formatSourceSummary,
  normalizeTagName,
  normalizeWebsiteURL,
  websiteLinkLabel,
  websiteLinkURL,
  priorityLabel,
  statusLabel,
  todoSummary,
} from "./todoPresentation";
import { TodoTimeline } from "./TodoTimeline";
import type { TodoController } from "./useTodoController";

interface TodoInspectorProps {
  controller: TodoController;
  overlay: boolean;
  userName?: string;
  onClose?: () => void;
}

const TAG_LISTBOX_ID = "todo-tag-suggestions";

interface TagAutocompleteOption {
  id: string;
  kind: "tag" | "create";
  name: string;
  tag?: Tag;
  disabled: boolean;
}

function inspectorError(error: unknown): string {
  if (isWorkbenchError(error)) {
    return toastMessageForError(error);
  }
  if (error instanceof Error && error.message) {
    return error.message;
  }
  return "操作失败，请稍后重试";
}

export function TodoInspector({
  controller,
  overlay,
  userName,
  onClose,
}: TodoInspectorProps) {
  const containerRef = useRef<HTMLElement>(null);
  const closeRef = useRef<HTMLButtonElement>(null);
  const [tagInput, setTagInput] = useState("");
  const [tagSuggestions, setTagSuggestions] = useState<Tag[]>([]);
  const [tagSuggestionsLoading, setTagSuggestionsLoading] = useState(false);
  const [tagAutocompleteOpen, setTagAutocompleteOpen] = useState(false);
  const [activeTagOptionId, setActiveTagOptionId] = useState<string | null>(null);
  const [tagInputError, setTagInputError] = useState<string | null>(null);
  const [tagCreating, setTagCreating] = useState(false);
  const [websiteLinkInput, setWebsiteLinkInput] = useState("");
  const [websiteLinkName, setWebsiteLinkName] = useState("");
  const [websiteLinkSubmitting, setWebsiteLinkSubmitting] = useState(false);
  const [removingLinkId, setRemovingLinkId] = useState<string | null>(null);
  const [websiteLinkError, setWebsiteLinkError] = useState<string | null>(null);
  const tagRequestSeqRef = useRef(0);
  const tagSearchAbortRef = useRef<AbortController | null>(null);
  const tagCreateAttemptRef = useRef<{ raw: string; key: string } | null>(null);
  const searchTagSuggestions = controller.searchTagSuggestions;

  useEffect(() => {
    if (overlay) {
      closeRef.current?.focus();
    }
  }, [overlay]);

  useEffect(() => {
    return () => {
      tagSearchAbortRef.current?.abort();
    };
  }, []);

  useEffect(() => {
    tagSearchAbortRef.current?.abort();
    const normalized = tagInput.trim();
    if (!normalized) {
      tagRequestSeqRef.current += 1;
      return;
    }
    const seq = tagRequestSeqRef.current + 1;
    tagRequestSeqRef.current = seq;
    const controllerAbort = new AbortController();
    tagSearchAbortRef.current = controllerAbort;
    const timer = window.setTimeout(() => {
      setTagSuggestionsLoading(true);
      void searchTagSuggestions(normalized, controllerAbort.signal)
        .then((items) => {
          if (seq === tagRequestSeqRef.current && !controllerAbort.signal.aborted) {
            setTagSuggestions(items);
          }
        })
        .catch((error: unknown) => {
          if (
            seq === tagRequestSeqRef.current &&
            !controllerAbort.signal.aborted &&
            !(isWorkbenchError(error) && error.code === "cancelled")
          ) {
            setTagInputError(inspectorError(error));
          }
        })
        .finally(() => {
          if (seq === tagRequestSeqRef.current && !controllerAbort.signal.aborted) {
            setTagSuggestionsLoading(false);
          }
        });
    }, 180);
    return () => window.clearTimeout(timer);
  }, [searchTagSuggestions, tagInput]);

  const detail = controller.selectedDetail;
  const draft = controller.draft;
  const selectedId = controller.selectedId;
  const closed = detail?.status === "done" || detail?.status === "canceled";
  const pending = selectedId ? controller.pendingTodoIds.includes(selectedId) : false;
  const websiteLinks = detail?.links?.filter((link) => websiteLinkURL(link) !== null) ?? [];
  const otherLinks =
    detail?.links?.filter((link) => websiteLinkURL(link) === null) ?? [];
  const linksLocked = controller.draftDirty || controller.saving || controller.conflict !== null;

  const openWebsiteLink = async (url: string) => {
    setWebsiteLinkError(null);
    try {
      await controller.openExternalURL(url);
    } catch (error) {
      setWebsiteLinkError(inspectorError(error));
    }
  };

  const addWebsiteLink = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const normalized = normalizeWebsiteURL(websiteLinkInput);
    if (!normalized) {
      setWebsiteLinkError("请输入 http:// 或 https:// 开头的网站链接");
      return;
    }
    setWebsiteLinkError(null);
    setWebsiteLinkSubmitting(true);
    try {
      await controller.addWebsiteLink(normalized, websiteLinkName.trim() || null);
      setWebsiteLinkInput("");
      setWebsiteLinkName("");
    } catch (error) {
      setWebsiteLinkError(inspectorError(error));
    } finally {
      setWebsiteLinkSubmitting(false);
    }
  };

  const removeWebsiteLink = async (linkId: string) => {
    setWebsiteLinkError(null);
    setRemovingLinkId(linkId);
    try {
      await controller.removeWebsiteLink(linkId);
    } catch (error) {
      setWebsiteLinkError(inspectorError(error));
    } finally {
      setRemovingLinkId(null);
    }
  };

  const normalizedTagInput = normalizeTagName(tagInput);
  const exactExistingTag = normalizedTagInput
    ? controller.tags.find((tag) => tag.normalized_key === normalizedTagInput.key)
    : undefined;
  const tagOptions: TagAutocompleteOption[] = [];
  if (tagInput.trim()) {
    for (const tag of tagSuggestions) {
      tagOptions.push({
        id: `todo-tag-option-${tag.id}`,
        kind: "tag",
        name: tag.name,
        tag,
        disabled: Boolean(draft?.tagIds.includes(tag.id)),
      });
    }
    if (normalizedTagInput && !exactExistingTag) {
      tagOptions.push({
        id: "todo-tag-option-create",
        kind: "create",
        name: normalizedTagInput.name,
        disabled: false,
      });
    }
  }
  const selectableTagOptions = tagOptions.filter((option) => !option.disabled);
  const activeTagOption =
    selectableTagOptions.find((option) => option.id === activeTagOptionId) ?? null;
  const tagListboxOpen = tagAutocompleteOpen && tagInput.trim() !== "";

  const clearTagSearch = () => {
    tagSearchAbortRef.current?.abort();
    tagRequestSeqRef.current += 1;
    setTagSuggestions([]);
    setTagSuggestionsLoading(false);
    setTagAutocompleteOpen(false);
    setActiveTagOptionId(null);
  };

  const activateTagOption = (option: TagAutocompleteOption) => {
    if (option.disabled) {
      return;
    }
    if (option.kind === "tag" && option.tag) {
      controller.addDraftTag(option.tag);
      setTagInput("");
      setTagInputError(null);
      tagCreateAttemptRef.current = null;
      clearTagSearch();
      return;
    }
    void addTagFromInput();
  };

  const addTagFromInput = async () => {
    if (!normalizedTagInput || tagCreating) {
      return;
    }
    if (exactExistingTag) {
      controller.addDraftTag(exactExistingTag);
      setTagInput("");
      setTagInputError(null);
      tagCreateAttemptRef.current = null;
      clearTagSearch();
      return;
    }
    if (!tagCreateAttemptRef.current || tagCreateAttemptRef.current.raw !== tagInput) {
      tagCreateAttemptRef.current = { raw: tagInput, key: createIdempotencyKey() };
    }
    setTagCreating(true);
    setTagInputError(null);
    try {
      const created = await controller.createTag(
        { name: normalizedTagInput.name },
        { idempotencyKey: tagCreateAttemptRef.current.key },
      );
      controller.addDraftTag(created);
      tagCreateAttemptRef.current = null;
      setTagInput("");
      clearTagSearch();
    } catch (error) {
      setTagInputError(inspectorError(error));
    } finally {
      setTagCreating(false);
    }
  };

  const handleInspectorKeyDown = (event: ReactKeyboardEvent<HTMLElement>) => {
    if (overlay && event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      onClose?.();
      return;
    }
    if (overlay) {
      trapFocusInContainer(event, containerRef.current);
    }
  };

  return (
    <aside
      ref={containerRef}
      className={`todo-inspector context-aside${overlay ? " is-overlay" : ""}`}
      aria-label="待办检查器"
      role={overlay ? "dialog" : undefined}
      aria-modal={overlay ? true : undefined}
      onKeyDown={handleInspectorKeyDown}
    >
      <div className="todo-inspector-header">
        <div className="todo-inspector-heading">
          <span className="context-kicker">待办检查器</span>
          <h2>{detail ? detail.title : "未选择待办"}</h2>
          {detail && (
            <div className="todo-inspector-meta">
              <span className="todo-revision">revision {detail.revision}</span>
              <span>{statusLabel(detail.status)}</span>
            </div>
          )}
        </div>
        {overlay && (
          <button
            ref={closeRef}
            className="todo-icon-button todo-inspector-close"
            type="button"
            aria-label="关闭待办检查器"
            onClick={onClose}
          >
            <Icon name="close" size={15} />
          </button>
        )}
      </div>

      {!selectedId && (
        <div className="todo-inspector-empty">
          <Icon name="todo" size={24} />
          <h3>选择一条待办</h3>
          <p>从左侧列表选择待办后，可在这里编辑字段、管理标签并查看动态时间线。</p>
        </div>
      )}

      {selectedId && controller.selectedLoading && (
        <div className="todo-inspector-empty" role="status">
          <p>正在加载待办详情…</p>
        </div>
      )}

      {selectedId && !controller.selectedLoading && controller.selectedError && !detail && (
        <div className="todo-inspector-empty" role="alert">
          <h3>无法加载待办</h3>
          <p>{controller.selectedError}</p>
          <button
            className="todo-button"
            type="button"
            onClick={() => void controller.discardAndReload()}
          >
            重试
          </button>
        </div>
      )}

      {selectedId && detail && draft && (
        <div className="todo-inspector-body">
          {controller.selectedError && (
            <section className="todo-alert is-danger" role="alert">
              <strong>无法刷新最新版本</strong>
              <p>{controller.selectedError}</p>
              <div className="todo-alert-actions">
                <button
                  className="todo-text-button"
                  type="button"
                  onClick={() => void controller.viewLatest()}
                >
                  重试
                </button>
              </div>
            </section>
          )}

          {controller.conflict && (
            <section className="todo-alert is-danger" role="alert">
              <strong>版本冲突</strong>
              <p>{controller.conflict.message}</p>
              {controller.conflict.latest && (
                <p className="todo-alert-summary">
                  最新 revision {controller.conflict.latest.revision} ·{" "}
                  {todoSummary(controller.conflict.latest, controller.timeZone)}
                </p>
              )}
              <div className="todo-alert-actions">
                {controller.conflict.latest && (
                  <button
                    className="todo-button todo-button-primary"
                    type="button"
                    onClick={() => void controller.retryConflict()}
                  >
                    基于最新版本重试
                  </button>
                )}
                <button
                  className="todo-secondary-button"
                  type="button"
                  onClick={() => void controller.discardAndReload()}
                >
                  放弃草稿并重新载入
                </button>
              </div>
            </section>
          )}

          {!controller.conflict && controller.serverUpdate.available && (
            <section className="todo-alert is-warning" role="status">
              <strong>服务器上有更新</strong>
              <p>当前草稿已保留，后台更新不会覆盖你的输入。</p>
              {controller.serverUpdate.latest && (
                <p className="todo-alert-summary">
                  最新 revision {controller.serverUpdate.latest.revision} ·{" "}
                  {todoSummary(controller.serverUpdate.latest, controller.timeZone)}
                </p>
              )}
              {controller.serverUpdate.error && (
                <p className="todo-inline-error" role="alert">
                  {controller.serverUpdate.error}
                </p>
              )}
              <div className="todo-alert-actions">
                <button
                  className="todo-button"
                  type="button"
                  disabled={controller.serverUpdate.loading}
                  onClick={() => void controller.viewLatest()}
                >
                  {controller.serverUpdate.loading ? "读取中…" : "查看最新"}
                </button>
                <button
                  className="todo-secondary-button"
                  type="button"
                  onClick={() => void controller.reloadLatest()}
                >
                  重新载入
                </button>
                <button
                  className="todo-text-button"
                  type="button"
                  onClick={controller.dismissServerUpdate}
                >
                  忽略
                </button>
              </div>
            </section>
          )}

          <section className="todo-inspector-section" aria-labelledby="todo-links-title">
            <div className="todo-section-heading">
              <h3 id="todo-links-title">网站链接</h3>
              {websiteLinks.length > 0 && (
                <span className="todo-section-count">{websiteLinks.length} 条</span>
              )}
            </div>
            {websiteLinks.length > 0 && (
              <ul className="todo-link-list">
                {websiteLinks.map((link) => {
                  const label = websiteLinkLabel(link);
                  return (
                    <li className="todo-website-link-row" key={link.id}>
                      <a
                        className="todo-website-link"
                        href={websiteLinkURL(link) ?? undefined}
                        title={link.target_id}
                        onClick={(event) => {
                          event.preventDefault();
                          const url = websiteLinkURL(link);
                          if (url) {
                            void openWebsiteLink(url);
                          }
                        }}
                      >
                        {label}
                      </a>
                      <button
                        className="todo-link-remove"
                        type="button"
                        aria-label={`移除链接：${label}`}
                        title={linksLocked ? "保存当前修改后再移除链接" : "移除链接"}
                        disabled={linksLocked || removingLinkId === link.id}
                        onClick={() => void removeWebsiteLink(link.id)}
                      >
                        <Icon name="close" size={12} />
                      </button>
                    </li>
                  );
                })}
              </ul>
            )}
            <form className="todo-link-form" onSubmit={(event) => void addWebsiteLink(event)}>
              <input
                className="todo-link-url-input"
                type="text"
                inputMode="url"
                aria-label="网站链接地址"
                placeholder="粘贴网站链接，例如 example.com/docs"
                value={websiteLinkInput}
                disabled={linksLocked || websiteLinkSubmitting}
                onChange={(event) => {
                  setWebsiteLinkInput(event.target.value);
                  setWebsiteLinkError(null);
                }}
              />
              <input
                className="todo-link-name-input"
                type="text"
                aria-label="链接名称（可选）"
                placeholder="链接名称（可选）"
                maxLength={255}
                value={websiteLinkName}
                disabled={linksLocked || websiteLinkSubmitting}
                onChange={(event) => {
                  setWebsiteLinkName(event.target.value);
                  setWebsiteLinkError(null);
                }}
              />
              <button
                className="todo-button"
                type="submit"
                disabled={linksLocked || websiteLinkSubmitting || !websiteLinkInput.trim()}
              >
                {websiteLinkSubmitting ? "添加中…" : "添加链接"}
              </button>
            </form>
            {linksLocked && (
              <p className="todo-link-hint">保存当前修改后再添加或移除链接。</p>
            )}
            {websiteLinkError && (
              <p className="todo-inline-error" role="alert">
                {websiteLinkError}
              </p>
            )}
          </section>

          <form
            className="todo-inspector-form"
            onSubmit={(event) => {
              event.preventDefault();
              void controller.saveDraft();
            }}
          >
            <div className="todo-field">
              <label htmlFor="todo-inspector-title">标题</label>
              <input
                id="todo-inspector-title"
                type="text"
                value={draft.title}
                maxLength={255}
                onChange={(event) => controller.updateDraft({ title: event.target.value })}
              />
            </div>

            <div className="todo-field-grid">
              <div className="todo-field">
                <label htmlFor="todo-inspector-status">状态</label>
                <select
                  id="todo-inspector-status"
                  value={draft.status}
                  disabled={closed}
                  onChange={(event) =>
                    controller.updateDraft({
                      status: event.target.value as typeof draft.status,
                    })
                  }
                >
                  <option value="open">{statusLabel("open")}</option>
                  <option value="doing">{statusLabel("doing")}</option>
                  <option value="waiting">{statusLabel("waiting")}</option>
                  <option value="blocked">{statusLabel("blocked")}</option>
                  <option value="done">{statusLabel("done")}</option>
                  <option value="canceled">{statusLabel("canceled")}</option>
                </select>
              </div>
              <div className="todo-field">
                <label htmlFor="todo-inspector-priority">优先级</label>
                <select
                  id="todo-inspector-priority"
                  value={draft.priority}
                  onChange={(event) =>
                    controller.updateDraft({
                      priority: event.target.value as typeof draft.priority,
                    })
                  }
                >
                  <option value="">无优先级</option>
                  <option value="P0">{priorityLabel("P0")}</option>
                  <option value="P1">{priorityLabel("P1")}</option>
                  <option value="P2">{priorityLabel("P2")}</option>
                  <option value="P3">{priorityLabel("P3")}</option>
                </select>
              </div>
            </div>

            <div className="todo-field">
              <label htmlFor="todo-inspector-tags">标签</label>
              <div className="todo-inspector-tags" id="todo-inspector-tags">
                {draft.tagIds.map((tagId) => {
                  const tag = controller.tags.find((item) => item.id === tagId);
                  if (!tag) {
                    return null;
                  }
                  return (
                    <button
                      key={tag.id}
                      className="todo-selected-tag"
                      type="button"
                      aria-label={`移除标签 ${tag.name}`}
                      onClick={() => controller.removeDraftTag(tag.id)}
                    >
                      <span>#{tag.name}</span>
                      <Icon name="close" size={10} />
                    </button>
                  );
                })}
                {draft.tagIds.length === 0 && (
                  <span className="todo-muted-copy">尚未添加标签</span>
                )}
              </div>
              <div className="todo-tag-input-row">
                <input
                  type="text"
                  role="combobox"
                  aria-label="添加标签"
                  aria-autocomplete="list"
                  aria-haspopup="listbox"
                  aria-expanded={tagListboxOpen}
                  aria-controls={TAG_LISTBOX_ID}
                  aria-invalid={Boolean(tagInputError)}
                  aria-activedescendant={
                    tagListboxOpen && activeTagOption ? activeTagOption.id : undefined
                  }
                  placeholder="搜索标签，或输入新名称后回车"
                  value={tagInput}
                  onChange={(event) => {
                    const next = event.target.value;
                    setTagInput(next);
                    setTagAutocompleteOpen(next.trim() !== "");
                    setActiveTagOptionId(null);
                    setTagSuggestions([]);
                    setTagSuggestionsLoading(false);
                    setTagInputError(null);
                    tagCreateAttemptRef.current = null;
                  }}
                  onKeyDown={(event) => {
                    if (event.nativeEvent.isComposing || event.keyCode === 229) {
                      return;
                    }
                    if (event.key === "ArrowDown" || event.key === "ArrowUp") {
                      if (selectableTagOptions.length === 0) {
                        return;
                      }
                      event.preventDefault();
                      setTagAutocompleteOpen(true);
                      const currentIndex = activeTagOption
                        ? selectableTagOptions.findIndex(
                            (option) => option.id === activeTagOption.id,
                          )
                        : -1;
                      const nextIndex =
                        event.key === "ArrowDown"
                          ? currentIndex < 0
                            ? 0
                            : (currentIndex + 1) % selectableTagOptions.length
                          : currentIndex < 0
                            ? selectableTagOptions.length - 1
                            : (currentIndex - 1 + selectableTagOptions.length) %
                              selectableTagOptions.length;
                      setActiveTagOptionId(selectableTagOptions[nextIndex]?.id ?? null);
                      return;
                    }
                    if (event.key === "Escape" && tagListboxOpen) {
                      event.preventDefault();
                      event.stopPropagation();
                      setTagAutocompleteOpen(false);
                      setActiveTagOptionId(null);
                      return;
                    }
                    if (event.key === "Enter") {
                      event.preventDefault();
                      if (tagListboxOpen && activeTagOption) {
                        activateTagOption(activeTagOption);
                      } else {
                        void addTagFromInput();
                      }
                    }
                  }}
                  autoComplete="off"
                />
                <button
                  className="todo-secondary-button"
                  type="button"
                  disabled={!normalizedTagInput || tagCreating}
                  onClick={() => void addTagFromInput()}
                >
                  {tagCreating ? "创建中…" : exactExistingTag ? "添加" : "创建并添加"}
                </button>
              </div>
              <div
                id={TAG_LISTBOX_ID}
                className="todo-autocomplete"
                role="listbox"
                aria-label="标签建议"
                hidden={!tagListboxOpen}
              >
                {tagListboxOpen && (
                  <>
                    {tagSuggestionsLoading && (
                      <p className="todo-muted-copy" role="presentation">
                        正在搜索标签…
                      </p>
                    )}
                    {tagOptions.map((option) => (
                      <button
                        key={option.id}
                        id={option.id}
                        className="todo-autocomplete-option"
                        type="button"
                        role="option"
                        aria-selected={activeTagOption?.id === option.id}
                        disabled={option.disabled}
                        onMouseEnter={() => {
                          if (!option.disabled) {
                            setActiveTagOptionId(option.id);
                          }
                        }}
                        onClick={() => activateTagOption(option)}
                      >
                        <span>
                          {option.kind === "create"
                            ? `创建标签 #${option.name}`
                            : `#${option.name}`}
                        </span>
                        <span className="todo-autocomplete-meta">
                          {option.kind === "create"
                            ? "新建"
                            : option.disabled
                              ? "已添加"
                              : "添加"}
                        </span>
                      </button>
                    ))}
                  </>
                )}
              </div>
              {tagInputError && (
                <p className="todo-inline-error" role="alert">
                  {tagInputError}
                </p>
              )}
              {controller.tagAssociationError && (
                <div className="todo-inline-alert" role="alert">
                  <span>{controller.tagAssociationError}</span>
                  <button
                    className="todo-text-button"
                    type="button"
                    onClick={controller.retryTagAssociation}
                  >
                    重试保存标签
                  </button>
                </div>
              )}
              {controller.draftDirty && (
                <p className="todo-draft-hint">草稿已修改，保存后写入本地核心。</p>
              )}
            </div>

            <div className="todo-field">
              <label htmlFor="todo-inspector-due-kind">到期</label>
              <div className="todo-due-row">
                <select
                  id="todo-inspector-due-kind"
                  value={draft.dueKind}
                  onChange={(event) =>
                    controller.updateDraft({
                      dueKind: event.target.value as typeof draft.dueKind,
                    })
                  }
                >
                  <option value="none">{dueKindLabel("none")}</option>
                  <option value="date">{dueKindLabel("date")}</option>
                  <option value="datetime">{dueKindLabel("datetime")}</option>
                </select>
                {draft.dueKind === "date" && (
                  <input
                    type="date"
                    aria-label="到期日期"
                    value={draft.dueDate}
                    onChange={(event) => controller.updateDraft({ dueDate: event.target.value })}
                  />
                )}
                {draft.dueKind === "datetime" && (
                  <input
                    type="datetime-local"
                    aria-label="到期时间"
                    value={draft.dueDateTime}
                    onChange={(event) =>
                      controller.updateDraft({ dueDateTime: event.target.value })
                    }
                  />
                )}
              </div>
            </div>

            <div className="todo-field">
              <label htmlFor="todo-inspector-remind">提醒时间</label>
              <div className="todo-reminder-row">
                <input
                  id="todo-inspector-remind"
                  type="datetime-local"
                  value={draft.remindAt}
                  onChange={(event) => controller.updateDraft({ remindAt: event.target.value })}
                />
                {draft.remindAt && (
                  <button
                    className="todo-text-button"
                    type="button"
                    onClick={() => controller.updateDraft({ remindAt: "" })}
                  >
                    清除
                  </button>
                )}
              </div>
            </div>

            <div className="todo-field">
              <label htmlFor="todo-inspector-next">下一步</label>
              <input
                id="todo-inspector-next"
                type="text"
                maxLength={500}
                value={draft.nextAction}
                onChange={(event) => controller.updateDraft({ nextAction: event.target.value })}
              />
            </div>

            <div className="todo-field">
              <label htmlFor="todo-inspector-acceptance">验收条件</label>
              <textarea
                id="todo-inspector-acceptance"
                rows={3}
                value={draft.acceptanceCriteria}
                onChange={(event) =>
                  controller.updateDraft({ acceptanceCriteria: event.target.value })
                }
              />
            </div>

            <div className="todo-field">
              <label htmlFor="todo-inspector-note">备注</label>
              <textarea
                id="todo-inspector-note"
                rows={4}
                value={draft.note}
                onChange={(event) => controller.updateDraft({ note: event.target.value })}
              />
            </div>

            {controller.saveError && (
              <p className="todo-inline-error" role="alert">
                {controller.saveError}
              </p>
            )}

            <div className="todo-inspector-actions">
              <button
                className="todo-button todo-button-primary"
                type="submit"
                disabled={!controller.draftDirty || controller.saving}
              >
                {controller.saving ? "保存中…" : "保存"}
              </button>
              {closed && (
                <button
                  className="todo-secondary-button"
                  type="button"
                  disabled={pending || controller.saving}
                  onClick={() => void controller.reopenSelected()}
                >
                  {pending ? "重新打开中…" : "重新打开"}
                </button>
              )}
            </div>
          </form>

          <section className="todo-inspector-section" aria-labelledby="todo-source-title">
            <div className="todo-section-heading">
              <h3 id="todo-source-title">来源</h3>
            </div>
            <dl className="todo-readonly-list">
              <div>
                <dt>创建来源</dt>
                <dd>{formatSourceSummary(detail)}</dd>
              </div>
              <div>
                <dt>创建者</dt>
                <dd>
                  {activityActorLabel(
                    detail.created_by_type,
                    detail.created_by_id,
                    userName,
                  )}
                </dd>
              </div>
              <div>
                <dt>创建时间</dt>
                <dd>{formatDateTime(detail.created_at_ms, controller.timeZone)}</dd>
              </div>
            </dl>
          </section>

          {otherLinks.length > 0 && (
            <section className="todo-inspector-section" aria-labelledby="todo-references-title">
              <div className="todo-section-heading">
                <h3 id="todo-references-title">关联引用</h3>
                <span className="todo-section-count">{otherLinks.length} 条</span>
              </div>
              <ul className="todo-link-list">
                {otherLinks.map((link) => (
                  <li key={link.id}>
                    <span className="todo-link-relation">{link.relation}</span>
                    <span className="todo-link-target">{formatLinkTarget(link)}</span>
                  </li>
                ))}
              </ul>
            </section>
          )}

          <TodoTimeline
            key={selectedId}
            controller={controller}
            userName={userName}
          />
        </div>
      )}
    </aside>
  );
}
