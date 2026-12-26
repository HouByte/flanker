import {
  useEffect,
  useRef,
  type KeyboardEvent as ReactKeyboardEvent,
  type ReactNode,
} from "react";
import { trapFocusInContainer } from "../app/focus";
import { Icon } from "../components/Icons";

interface ModelDrawerProps {
  title: string;
  subtitle?: string;
  onClose: () => void;
  children: ReactNode;
  footer?: ReactNode;
  wide?: boolean;
}

export function ModelDrawer({
  title,
  subtitle,
  onClose,
  children,
  footer,
  wide = false,
}: ModelDrawerProps) {
  const panelRef = useRef<HTMLElement>(null);
  const returnFocusRef = useRef<HTMLElement | null>(null);

  useEffect(() => {
    returnFocusRef.current = document.activeElement as HTMLElement | null;
    const panel = panelRef.current;
    const firstField =
      panel?.querySelector<HTMLElement>("button:not([disabled]), input, select") ?? panel;
    firstField?.focus();
    return () => {
      returnFocusRef.current?.focus?.();
    };
  }, []);

  const handleKeyDown = (event: ReactKeyboardEvent<HTMLElement>) => {
    if (event.key === "Escape") {
      event.stopPropagation();
      onClose();
      return;
    }
    trapFocusInContainer(event, panelRef.current);
  };

  return (
    <div className="model-drawer-layer">
      <div className="model-drawer-scrim" aria-hidden="true" onClick={onClose} />
      <aside
        className={"model-drawer" + (wide ? " is-wide" : "")}
        role="dialog"
        aria-modal="true"
        aria-label={title}
        ref={panelRef}
        tabIndex={-1}
        onKeyDown={handleKeyDown}
      >
        <header className="model-drawer-head">
          <div className="model-drawer-copy">
            <h2>{title}</h2>
            {subtitle ? <p>{subtitle}</p> : null}
          </div>
          <button
            className="icon-button"
            type="button"
            aria-label={"关闭" + title}
            onClick={onClose}
          >
            <Icon name="close" size={15} />
          </button>
        </header>
        <div className="model-drawer-body">{children}</div>
        {footer ? <footer className="model-drawer-foot">{footer}</footer> : null}
      </aside>
    </div>
  );
}
