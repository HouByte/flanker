import { useEffect, useRef, type KeyboardEvent as ReactKeyboardEvent } from "react";
import type { ConnectionState, Session } from "../workbench/client";
import {
  connectionLabel,
  connectionTone,
  displayInitials,
  roleLabel,
} from "../app/format";
import { shortcutLabel } from "../app/platform";
import { Icon } from "./Icons";

interface AccountMenuProps {
  session: Session | null;
  connection: ConnectionState;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onOpenSettings: () => void;
  onShowHelp: () => void;
  onTooltipRequest?: (label: string | null, target?: HTMLElement) => void;
}

export function AccountMenu({
  session,
  connection,
  open,
  onOpenChange,
  onOpenSettings,
  onShowHelp,
  onTooltipRequest,
}: AccountMenuProps) {
  const triggerRef = useRef<HTMLButtonElement>(null);
  const menuRef = useRef<HTMLDivElement>(null);
  const firstItemRef = useRef<HTMLButtonElement>(null);
  const wasOpenRef = useRef(false);

  const displayName = session
    ? session.user.display_name
    : connection.status === "offline"
      ? "本地会话不可用"
      : "正在读取账户";
  const secondary = session
    ? `${roleLabel(session.role)} · ${session.workspace.name}`
    : connectionLabel(connection);

  useEffect(() => {
    if (!open) {
      return;
    }
    firstItemRef.current?.focus();
  }, [open]);

  useEffect(() => {
    if (open) {
      wasOpenRef.current = true;
      return;
    }
    if (wasOpenRef.current) {
      wasOpenRef.current = false;
      const active = document.activeElement;
      if (
        active === document.body ||
        active === null ||
        menuRef.current?.contains(active) ||
        active === triggerRef.current
      ) {
        triggerRef.current?.focus();
      }
    }
  }, [open]);

  useEffect(() => {
    if (!open) {
      return;
    }
    const handlePointerDown = (event: MouseEvent) => {
      const target = event.target;
      if (!(target instanceof Node)) {
        return;
      }
      if (triggerRef.current?.contains(target) || menuRef.current?.contains(target)) {
        return;
      }
      onOpenChange(false);
    };
    const handleFocusIn = (event: FocusEvent) => {
      const target = event.target;
      if (!(target instanceof Node)) {
        return;
      }
      if (triggerRef.current?.contains(target) || menuRef.current?.contains(target)) {
        return;
      }
      onOpenChange(false);
    };
    document.addEventListener("mousedown", handlePointerDown);
    document.addEventListener("focusin", handleFocusIn);
    return () => {
      document.removeEventListener("mousedown", handlePointerDown);
      document.removeEventListener("focusin", handleFocusIn);
    };
  }, [open, onOpenChange]);

  const handleMenuKeyDown = (event: ReactKeyboardEvent<HTMLDivElement>) => {
    if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      onOpenChange(false);
      triggerRef.current?.focus();
      return;
    }
    if (event.key !== "ArrowDown" && event.key !== "ArrowUp") {
      return;
    }
    event.preventDefault();
    const items = Array.from(
      menuRef.current?.querySelectorAll<HTMLButtonElement>('[role="menuitem"]') ?? [],
    );
    if (items.length === 0) {
      return;
    }
    const current = items.indexOf(document.activeElement as HTMLButtonElement);
    const direction = event.key === "ArrowDown" ? 1 : -1;
    const next = (current + direction + items.length) % items.length;
    items[next]?.focus();
  };

  const handleTooltip = (visible: boolean, target?: HTMLElement) => {
    if (visible && !open) {
      onTooltipRequest?.("账户与设置", target);
    } else {
      onTooltipRequest?.(null);
    }
  };

  return (
    <>
      <button
        ref={triggerRef}
        className="rail-account"
        type="button"
        aria-haspopup="menu"
        aria-expanded={open}
        aria-controls="account-menu"
        aria-label={session ? `账户与设置：${displayName}` : "账户与设置"}
        onClick={() => {
          onTooltipRequest?.(null);
          onOpenChange(!open);
        }}
        onMouseEnter={(event) => handleTooltip(true, event.currentTarget)}
        onMouseLeave={() => handleTooltip(false)}
        onFocus={(event) => handleTooltip(true, event.currentTarget)}
        onBlur={() => handleTooltip(false)}
      >
        <span className="account-avatar" aria-hidden="true">
          {session ? displayInitials(session.user.display_name) : "…"}
        </span>
        <span className="rail-account-copy">
          <span className="rail-account-name">{displayName}</span>
          <span className="rail-account-role">{secondary}</span>
        </span>
      </button>

      {open && (
        <div
          ref={menuRef}
          id="account-menu"
          className="account-menu"
          role="menu"
          aria-label="账户菜单"
          onKeyDown={handleMenuKeyDown}
        >
          <div className="account-menu-head">
            <div className="account-menu-name">{displayName}</div>
            <div className="account-menu-role">{secondary}</div>
            {session ? (
              <div className="account-menu-workspace">
                <Icon name="workspace" size={12} />
                <span>
                  {session.workspace.name} · {session.workspace.slug}
                </span>
                <span
                  className="status-dot"
                  data-state={connectionTone(connection)}
                  aria-hidden="true"
                />
              </div>
            ) : (
              <div className="account-menu-workspace">
                <span>{connectionLabel(connection)}</span>
              </div>
            )}
          </div>
          <button
            ref={firstItemRef}
            className="account-menu-item"
            type="button"
            role="menuitem"
            aria-keyshortcuts="Meta+, Control+,"
            onClick={() => {
              onOpenChange(false);
              onOpenSettings();
            }}
          >
            <Icon name="settings" size={14} />
            <span>设置</span>
            <kbd>{shortcutLabel(",")}</kbd>
          </button>
          <button
            className="account-menu-item"
            type="button"
            role="menuitem"
            onClick={() => {
              onOpenChange(false);
              onShowHelp();
            }}
          >
            <Icon name="help" size={14} />
            <span>帮助</span>
          </button>
        </div>
      )}
    </>
  );
}
