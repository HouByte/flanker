import type { MouseEvent as ReactMouseEvent, ReactNode } from "react";
import type { ConnectionState } from "../workbench/client";
import { connectionLabel, connectionTone } from "../app/format";
import { shortcutLabel } from "../app/platform";
import { Icon } from "./Icons";

interface TopbarProps {
  breadcrumb: string;
  title: string;
  connection: ConnectionState;
  hideHeading?: boolean;
  windowControls?: ReactNode;
  onToggleMaximise?: () => void;
  returnAction?: {
    label: string;
    onClick: () => void;
  };
  onOpenPalette: () => void;
}

export function Topbar({
  breadcrumb,
  title,
  connection,
  hideHeading = false,
  windowControls,
  onToggleMaximise,
  returnAction,
  onOpenPalette,
}: TopbarProps) {
  const statusLabel = connectionLabel(connection);
  const handleDoubleClick = (event: ReactMouseEvent<HTMLElement>) => {
    if (!onToggleMaximise) {
      return;
    }
    const target = event.target;
    if (
      target instanceof Element &&
      target.closest(
        "button, input, textarea, select, a, [role='button'], [contenteditable='true']",
      )
    ) {
      return;
    }
    onToggleMaximise();
  };

  return (
    <header
      className={`topbar${windowControls ? " has-window-controls" : ""}`}
      onDoubleClick={handleDoubleClick}
    >
      {!hideHeading && (
        <div className="topbar-leading">
          <div className="topbar-heading">
            <span className="topbar-breadcrumb">{breadcrumb}</span>
            <span className="topbar-title">{title}</span>
          </div>
        </div>
      )}

      <div className="topbar-actions">
        <div
          className="connection-pill"
          data-state={connectionTone(connection)}
          role="status"
          aria-live="polite"
          aria-label={`连接状态：${statusLabel}`}
        >
          <span
            className="status-dot"
            data-state={connectionTone(connection)}
            aria-hidden="true"
          />
          <span>{statusLabel}</span>
        </div>

        {returnAction && (
          <button
            className="topbar-return"
            type="button"
            aria-label={returnAction.label}
            title={returnAction.label}
            onClick={returnAction.onClick}
          >
            <Icon name="arrow-left" size={14} />
            <span>{returnAction.label}</span>
          </button>
        )}

        <button
          className="command-trigger"
          type="button"
          aria-label="打开命令面板"
          aria-keyshortcuts="Meta+K Control+K"
          aria-haspopup="dialog"
          onClick={onOpenPalette}
        >
          <Icon name="search" size={15} />
          <span className="command-trigger-label">搜索与导航</span>
          <kbd className="command-trigger-kbd">{shortcutLabel("K")}</kbd>
        </button>
      </div>
      {windowControls}
    </header>
  );
}
