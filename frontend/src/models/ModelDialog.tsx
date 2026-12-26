import { useEffect, useRef, type KeyboardEvent as ReactKeyboardEvent } from "react";
import { trapFocusInContainer } from "../app/focus";

interface ModelDialogOption {
  value: string;
  label: string;
}

interface ModelDialogProps {
  title: string;
  description: string;
  fieldLabel: string;
  hint?: string;
  selectOptions?: ModelDialogOption[];
  selectValue?: string;
  onSelectChange?: (value: string) => void;
  inputValue?: string;
  inputPlaceholder?: string;
  inputType?: string;
  onInputChange?: (value: string) => void;
  confirmLabel: string;
  busy?: boolean;
  error?: string | null;
  onConfirm: () => void;
  onCancel: () => void;
}

export function ModelDialog({
  title,
  description,
  fieldLabel,
  hint,
  selectOptions,
  selectValue,
  onSelectChange,
  inputValue,
  inputPlaceholder,
  inputType,
  onInputChange,
  confirmLabel,
  busy = false,
  error,
  onConfirm,
  onCancel,
}: ModelDialogProps) {
  const panelRef = useRef<HTMLElement>(null);

  useEffect(() => {
    const target = panelRef.current?.querySelector<HTMLElement>("select, input");
    target?.focus();
  }, []);

  const handleKeyDown = (event: ReactKeyboardEvent<HTMLElement>) => {
    if (event.key === "Escape") {
      onCancel();
      return;
    }
    trapFocusInContainer(event, panelRef.current);
  };

  return (
    <div className="model-dialog-layer">
      <div className="model-dialog-scrim" aria-hidden="true" onClick={onCancel} />
      <section
        className="model-dialog"
        role="dialog"
        aria-modal="true"
        aria-label={title}
        ref={panelRef}
        tabIndex={-1}
        onKeyDown={handleKeyDown}
      >
        <h2>{title}</h2>
        {description ? <p>{description}</p> : null}
        <div className="model-field">
          <div className="model-field-head">
            <label>{fieldLabel}</label>
          </div>
          {selectOptions ? (
            <select
              className="settings-field-input"
              value={selectValue ?? ""}
              onChange={(event) => onSelectChange?.(event.target.value)}
            >
              {selectOptions.map((option) => (
                <option key={option.value} value={option.value}>
                  {option.label}
                </option>
              ))}
            </select>
          ) : (
            <input
              className="settings-field-input"
              type={inputType ?? "text"}
              value={inputValue ?? ""}
              placeholder={inputPlaceholder}
              autoComplete="off"
              spellCheck={false}
              onChange={(event) => onInputChange?.(event.target.value)}
            />
          )}
          {hint ? <p className="model-field-hint">{hint}</p> : null}
          {error ? (
            <p className="model-field-error" role="alert">
              {error}
            </p>
          ) : null}
        </div>
        <div className="model-dialog-actions">
          <button className="btn ghost" type="button" onClick={onCancel}>
            取消
          </button>
          <button className="btn primary" type="button" disabled={busy} onClick={onConfirm}>
            {confirmLabel}
          </button>
        </div>
      </section>
    </div>
  );
}
