import type { Ref } from "react";
import type { ConnectionState } from "../workbench/client";
import { connectionLabel, connectionTone } from "../app/format";
import { shortcutLabel } from "../app/platform";
import { Icon } from "./Icons";

export interface PanelToggle {
  controlsId: string;
  expanded: boolean;
  label: string;
  onToggle: () => void;
}

interface TopbarProps {
  breadcrumb: string;
  title: string;
  connection: ConnectionState;
  panelToggle?: PanelToggle;
  panelToggleRef?: Ref<HTMLButtonElement>;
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
  panelToggle,
  panelToggleRef,
  returnAction,
  onOpenPalette,
}: TopbarProps) {
  const statusLabel = connectionLabel(connection);
  return (
    <header className="topbar">
      <div className="topbar-leading">
        {panelToggle && (
          <button
            ref={panelToggleRef}
            className="icon-button panel-toggle"
            type="button"
            aria-controls={panelToggle.controlsId}
            aria-expanded={panelToggle.expanded}
            aria-label={panelToggle.label}
            onClick={panelToggle.onToggle}
          >
            <Icon
              name={panelToggle.expanded ? "panel-collapse" : "panel-expand"}
              size={16}
            />
          </button>
        )}
        <div className="topbar-heading">
          <span className="topbar-breadcrumb">{breadcrumb}</span>
          <span className="topbar-title">{title}</span>
        </div>
      </div>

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
    </header>
  );
}
