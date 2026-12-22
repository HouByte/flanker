import { useState } from "react";
import type { ConnectionState, Session } from "../workbench/client";
import { WORKBENCH_VIEWS, type WorkbenchView } from "../app/navigation";
import { connectionLabel, connectionTone } from "../app/format";
import { AccountMenu } from "./AccountMenu";
import { Icon } from "./Icons";

interface GlobalRailProps {
  id?: string;
  session: Session | null;
  connection: ConnectionState;
  activeView: WorkbenchView;
  settingsOpen: boolean;
  navCollapsed: boolean;
  forceCompact: boolean;
  todoIncompleteCount: number | null;
  accountMenuOpen: boolean;
  onAccountMenuOpenChange: (open: boolean) => void;
  onToggleNav: () => void;
  onSelectView: (view: WorkbenchView) => void;
  onOpenSettings: () => void;
  onShowHelp: () => void;
}

interface RailTooltipState {
  label: string;
  top: number;
  left: number;
}

export function GlobalRail({
  id = "global-rail",
  session,
  connection,
  activeView,
  settingsOpen,
  navCollapsed,
  forceCompact,
  todoIncompleteCount,
  accountMenuOpen,
  onAccountMenuOpenChange,
  onToggleNav,
  onSelectView,
  onOpenSettings,
  onShowHelp,
}: GlobalRailProps) {
  const [tooltip, setTooltip] = useState<RailTooltipState | null>(null);
  const compact = navCollapsed || forceCompact;
  const navId = `${id}-nav`;
  const statusText =
    connection.status === "ready" && session
      ? `本地核心已连接 · ${session.workspace.name}`
      : connectionLabel(connection);

  const handleTooltipRequest = (label: string | null, target?: HTMLElement) => {
    if (!label || !target || !compact) {
      setTooltip(null);
      return;
    }
    const rect = target.getBoundingClientRect();
    setTooltip({
      label,
      top: rect.top + rect.height / 2,
      left: rect.right + 10,
    });
  };

  const clearTooltip = () => setTooltip(null);

  return (
    <aside className="global-rail" aria-label="全局导航">
      <div className="rail-header">
        <div className="rail-brand" aria-hidden="true">
          <span className="rail-mark">F</span>
          <span className="rail-wordmark">FLANKER</span>
        </div>
        <button
          className="rail-collapse"
          type="button"
          aria-controls={navId}
          aria-expanded={forceCompact ? false : !navCollapsed}
          aria-label={
            forceCompact
              ? "窄屏下全局导航固定为图标栏"
              : navCollapsed
                ? "展开全局导航"
                : "收起全局导航"
          }
          disabled={forceCompact}
          onClick={() => {
            if (forceCompact) {
              return;
            }
            clearTooltip();
            onToggleNav();
          }}
        >
          <Icon
            name={forceCompact || navCollapsed ? "chevrons-right" : "chevrons-left"}
            size={15}
          />
        </button>
      </div>

      <nav id={navId} className="rail-nav" aria-label="主导航">
        <div className="rail-group-label">工作台</div>
        {WORKBENCH_VIEWS.map((view) => {
          const current = !settingsOpen && activeView === view.id;
          const todoCount = view.id === "todos" ? todoIncompleteCount : null;
          const descriptionId =
            todoCount !== null ? `${id}-todo-incomplete-count` : undefined;
          return (
            <button
              key={view.id}
              className={`rail-nav-item${current ? " is-current" : ""}`}
              type="button"
              aria-label={view.label}
              aria-current={current ? "page" : undefined}
              aria-describedby={descriptionId}
              onClick={() => {
                clearTooltip();
                onSelectView(view.id);
              }}
              onMouseEnter={(event) => handleTooltipRequest(view.label, event.currentTarget)}
              onMouseLeave={clearTooltip}
              onFocus={(event) => handleTooltipRequest(view.label, event.currentTarget)}
              onBlur={clearTooltip}
            >
              <Icon name={view.icon} size={17} />
              <span className="rail-label">{view.label}</span>
              {todoCount !== null && (
                <>
                  <span className="rail-badge" aria-hidden="true">
                    {todoCount > 99 ? "99+" : todoCount}
                  </span>
                  <span id={descriptionId} className="sr-only">
                    {todoCount} 项未完成
                  </span>
                </>
              )}
            </button>
          );
        })}
      </nav>

      <div className="rail-foot">
        <div
          className="rail-status"
          aria-label={`连接状态：${statusText}`}
          onMouseEnter={(event) => handleTooltipRequest(statusText, event.currentTarget)}
          onMouseLeave={clearTooltip}
        >
          <span
            className="status-dot"
            data-state={connectionTone(connection)}
            aria-hidden="true"
          />
          <span className="rail-status-copy">{statusText}</span>
        </div>
        <AccountMenu
          session={session}
          connection={connection}
          open={accountMenuOpen}
          onOpenChange={onAccountMenuOpenChange}
          onOpenSettings={onOpenSettings}
          onShowHelp={onShowHelp}
          onTooltipRequest={handleTooltipRequest}
        />
      </div>

      {tooltip && compact && (
        <div
          className="rail-tooltip"
          role="tooltip"
          style={{ top: tooltip.top, left: tooltip.left }}
        >
          {tooltip.label}
        </div>
      )}
    </aside>
  );
}
