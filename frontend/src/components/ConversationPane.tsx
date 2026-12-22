import { useEffect, useRef, useState, type KeyboardEvent as ReactKeyboardEvent } from "react";
import {
  EMPTY_CONVERSATION_DATA,
  RECENT_SECTION_ID,
  aggregateConversationStatus,
  conversationStatusLabel,
  type ConversationData,
  type ConversationEntry,
  type ConversationStatus,
} from "../app/conversation";
import { trapFocusInContainer } from "../app/focus";
import { Icon } from "./Icons";

interface ConversationPaneProps {
  id?: string;
  visible?: boolean;
  trapFocus?: boolean;
  data?: ConversationData;
  expandedGroupId?: string | null;
  onExpandedGroupChange?: (groupId: string | null) => void;
  selectedConversationId?: string | null;
  onSelectConversation?: (entry: ConversationEntry) => void;
  onClose?: () => void;
}

interface ConversationEntryButtonProps {
  entry: ConversationEntry;
  selected: boolean;
  onSelect?: (entry: ConversationEntry) => void;
}

function ConversationEntryButton({
  entry,
  selected,
  onSelect,
}: ConversationEntryButtonProps) {
  return (
    <button
      className={`conversation-entry${selected ? " is-selected" : ""}`}
      type="button"
      aria-current={selected ? "page" : undefined}
      disabled={!onSelect}
      onClick={() => onSelect?.(entry)}
    >
      <span
        className="conversation-status-dot"
        data-state={entry.status ?? "idle"}
        aria-hidden="true"
      />
      <span className="conversation-entry-title">{entry.title}</span>
      {entry.meta && <span className="conversation-entry-meta">{entry.meta}</span>}
    </button>
  );
}

function AggregateStatus({
  status,
  label,
}: {
  status: ConversationStatus | null;
  label: string;
}) {
  if (!status) {
    return null;
  }
  return (
    <span
      className="folder-aggregate"
      data-state={status}
      role="img"
      aria-label={`${label}：${conversationStatusLabel(status)}`}
    >
      <span
        className="conversation-status-dot"
        data-state={status}
        aria-hidden="true"
      />
    </span>
  );
}

export function ConversationPane({
  id = "conversation-pane",
  visible = true,
  trapFocus = false,
  data = EMPTY_CONVERSATION_DATA,
  expandedGroupId,
  onExpandedGroupChange,
  selectedConversationId,
  onSelectConversation,
  onClose,
}: ConversationPaneProps) {
  const paneRef = useRef<HTMLElement>(null);
  const [internalExpanded, setInternalExpanded] = useState<string | null>(
    () =>
      data.folders[0]?.id ??
      (data.recent.length > 0 ? RECENT_SECTION_ID : null),
  );
  const expanded =
    expandedGroupId === undefined ? internalExpanded : expandedGroupId;
  const setExpanded = (next: string | null) => {
    if (expandedGroupId === undefined) {
      setInternalExpanded(next);
    }
    onExpandedGroupChange?.(next);
  };

  useEffect(() => {
    if (!visible || !trapFocus) {
      return;
    }
    const target =
      paneRef.current?.querySelector<HTMLElement>(".pane-close") ?? paneRef.current;
    target?.focus();
  }, [visible, trapFocus]);

  const projectsTitleId = `${id}-projects-title`;
  const recentTitleId = `${id}-recent-title`;
  const recentListId = `${id}-recent-list`;
  const recentExpanded = expanded === RECENT_SECTION_ID;
  const recentStatus = aggregateConversationStatus(data.recent);

  const handleKeyDown = (event: ReactKeyboardEvent<HTMLElement>) => {
    if (trapFocus) {
      trapFocusInContainer(event, paneRef.current);
    }
  };

  return (
    <aside
      ref={paneRef}
      id={id}
      className="side-pane conversation-pane"
      aria-label="项目与会话"
      hidden={!visible}
      tabIndex={-1}
      onKeyDown={handleKeyDown}
    >
      <header className="side-pane-header">
        <div>
          <div className="side-pane-kicker">对话</div>
          <h2 className="side-pane-title">项目与会话</h2>
        </div>
        {onClose && (
          <button
            className="icon-button pane-close"
            type="button"
            aria-label="关闭项目与会话栏"
            onClick={onClose}
          >
            <Icon name="close" size={15} />
          </button>
        )}
      </header>

      <div className="side-pane-scroll">
        <section className="pane-section" aria-labelledby={projectsTitleId}>
          <div className="pane-section-head">
            <h3 id={projectsTitleId}>项目文件夹</h3>
            {data.folders.length > 0 && (
              <span className="pane-count">{data.folders.length}</span>
            )}
          </div>

          {data.folders.length === 0 ? (
            <div className="pane-empty">
              <Icon name="folder" size={20} />
              <p>暂无项目文件夹</p>
              <span>本地核心暂未提供项目记录。</span>
            </div>
          ) : (
            <ul className="folder-list">
              {data.folders.map((folder, index) => {
                const isExpanded = expanded === folder.id;
                const listId = `${id}-folder-${index}`;
                const status = aggregateConversationStatus(folder.conversations);
                return (
                  <li key={folder.id} className="folder-group">
                    <button
                      className="folder-toggle"
                      type="button"
                      aria-expanded={isExpanded}
                      aria-controls={listId}
                      onClick={() => setExpanded(isExpanded ? null : folder.id)}
                    >
                      <Icon name="folder" size={15} />
                      <span className="folder-name">{folder.name}</span>
                      <AggregateStatus status={status} label="项目状态" />
                      <span className="folder-count">{folder.conversations.length}</span>
                      <Icon
                        name="chevron-down"
                        size={13}
                        className={`folder-chevron${isExpanded ? " is-expanded" : ""}`}
                      />
                    </button>
                    {isExpanded && (
                      <ul id={listId} className="folder-conversations">
                        {folder.conversations.length === 0 ? (
                          <li className="conversation-empty">暂无会话</li>
                        ) : (
                          folder.conversations.map((entry) => (
                            <li key={entry.id}>
                              <ConversationEntryButton
                                entry={entry}
                                selected={selectedConversationId === entry.id}
                                onSelect={onSelectConversation}
                              />
                            </li>
                          ))
                        )}
                      </ul>
                    )}
                  </li>
                );
              })}
            </ul>
          )}
        </section>

        <section className="pane-section" aria-labelledby={recentTitleId}>
          {data.recent.length === 0 ? (
            <>
              <div className="pane-section-head">
                <h3 id={recentTitleId}>最近会话</h3>
              </div>
              <div className="pane-empty pane-empty-compact">
                <p>暂无最近会话</p>
                <span>本地核心暂未提供会话记录。</span>
              </div>
            </>
          ) : (
            <>
              <div className="pane-section-head recent-section-head">
                <button
                  className="folder-toggle recent-toggle"
                  type="button"
                  aria-expanded={recentExpanded}
                  aria-controls={recentListId}
                  onClick={() =>
                    setExpanded(recentExpanded ? null : RECENT_SECTION_ID)
                  }
                >
                  <Icon name="routine" size={15} />
                  <span id={recentTitleId} className="folder-name">
                    最近会话
                  </span>
                  <AggregateStatus status={recentStatus} label="最近会话状态" />
                  <span className="folder-count">{data.recent.length}</span>
                  <Icon
                    name="chevron-down"
                    size={13}
                    className={`folder-chevron${recentExpanded ? " is-expanded" : ""}`}
                  />
                </button>
              </div>
              {recentExpanded && (
                <ul id={recentListId} className="folder-conversations recent-list">
                  {data.recent.map((entry) => (
                    <li key={entry.id}>
                      <ConversationEntryButton
                        entry={entry}
                        selected={selectedConversationId === entry.id}
                        onSelect={onSelectConversation}
                      />
                    </li>
                  ))}
                </ul>
              )}
            </>
          )}
        </section>

        {data.folders.length === 0 && data.recent.length === 0 && (
          <div className="pane-footnote">
            会话功能将在后续阶段接入，当前版本不展示示例项目或示例会话。
          </div>
        )}
      </div>
    </aside>
  );
}
