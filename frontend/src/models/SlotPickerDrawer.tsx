import {
  useEffect,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent as ReactKeyboardEvent,
} from "react";
import type {
  ModelBinding,
  ModelSettingsSnapshot,
  ModelSlotKey,
} from "../workbench/client";
import { trapFocusInContainer } from "../app/focus";
import { Icon } from "../components/Icons";
import { SLOT_LABELS, capabilityLabel } from "./modelLabels";
import { ModelFormatExpander } from "./ModelFormatExpander";

interface SlotPickerDrawerProps {
  snapshot: ModelSettingsSnapshot | null;
  slotKey: ModelSlotKey;
  busy?: boolean;
  error?: string | null;
  onSave: (binding: ModelBinding | null) => void;
  onClose: () => void;
}

export function SlotPickerDrawer({
  snapshot,
  slotKey,
  busy = false,
  error,
  onSave,
  onClose,
}: SlotPickerDrawerProps) {
  const [query, setQuery] = useState("");
  const [capability, setCapability] = useState("all");
  const panelRef = useRef<HTMLElement>(null);
  useEffect(() => {
    const previous = document.activeElement;
    panelRef.current?.querySelector<HTMLElement>("input")?.focus();
    return () => {
      if (previous instanceof HTMLElement) {
        previous.focus();
      }
    };
  }, []);

  const handleKeyDown = (event: ReactKeyboardEvent<HTMLElement>) => {
    if (event.key === "Escape") {
      onClose();
      return;
    }
    trapFocusInContainer(event, panelRef.current);
  };

  const connections = useMemo(() => snapshot?.connections ?? [], [snapshot]);
  const bindings = useMemo(() => snapshot?.bindings ?? [], [snapshot]);
  const slot = snapshot?.slots.find((item) => item.slot_key === slotKey) ?? null;
  const [pickedId, setPickedId] = useState<string | null>(slot?.model_binding_id ?? null);

  const capabilities = useMemo(() => {
    const values = new Set<string>();
    for (const binding of bindings) {
      for (const item of binding.capabilities) {
        values.add(item);
      }
    }
    return Array.from(values);
  }, [bindings]);

  const groups = useMemo(() => {
    const needle = query.trim().toLowerCase();
    return connections
      .map((connection) => ({
        connection,
        items: bindings.filter((binding) => {
          if (binding.connection_id !== connection.id) {
            return false;
          }
          if (capability !== "all" && !binding.capabilities.includes(capability)) {
            return false;
          }
          if (!needle) {
            return true;
          }
          return (
            binding.display_name.toLowerCase().includes(needle) ||
            binding.remote_model_id.toLowerCase().includes(needle)
          );
        }),
      }))
      .filter((group) => group.items.length > 0);
  }, [bindings, capability, connections, query]);

  const label = SLOT_LABELS[slotKey];

  return (
    <div className="model-drawer-layer">
      <div className="model-drawer-scrim" aria-hidden="true" onClick={onClose} />
      <aside
        className="model-drawer"
        role="dialog"
        aria-modal="true"
        aria-label={"选择" + label + "模型"}
        ref={panelRef}
        tabIndex={-1}
        onKeyDown={handleKeyDown}
      >
        <div className="model-drawer-head">
          <div className="copy">
            <h2>{"选择" + label + "模型"}</h2>
          </div>
          <button className="icon-button" type="button" aria-label="关闭模型选择" onClick={onClose}>
            <Icon name="close" size={15} />
          </button>
        </div>
        <div className="model-drawer-tools">
          <div className="model-toolbar">
            <div className="model-search-shell">
              <Icon name="search" size={13} />
              <input
                className="model-search-input"
                type="search"
                value={query}
                placeholder="搜索模型…"
                aria-label="搜索模型"
                autoComplete="off"
                onChange={(event) => setQuery(event.target.value)}
              />
            </div>
            <div className="model-cap-tabs" role="group" aria-label="按能力筛选模型">
              <button
                className={"model-cap-tab" + (capability === "all" ? " is-active" : "")}
                type="button"
                aria-pressed={capability === "all"}
                onClick={() => setCapability("all")}
              >
                全部
                <span className="n">{bindings.length}</span>
              </button>
              {capabilities.map((item) => (
                <button
                  className={"model-cap-tab" + (capability === item ? " is-active" : "")}
                  type="button"
                  key={item}
                  aria-pressed={capability === item}
                  onClick={() => setCapability(item)}
                >
                  {capabilityLabel(item)}
                  <span className="n">
                    {bindings.filter((binding) =>
                      binding.capabilities.includes(item),
                    ).length}
                  </span>
                </button>
              ))}
            </div>
          </div>
        </div>
        <div className="model-drawer-list">
          {slotKey !== "assistant" ? (
            <button
              className={"model-slot-drawer-follow" +
                (pickedId === null ? " is-selected" : "")}
              type="button"
              disabled={busy}
              onClick={() => setPickedId(null)}
            >
              <span className="model-follow-radio" aria-hidden="true" />
              <strong>跟随默认助手</strong>
              <span>使用默认助手当前选择的模型</span>
            </button>
          ) : null}
          {groups.map((group) => (
            <div className="model-drawer-group" key={group.connection.id}>
              <div className="model-drawer-group-head">
                <span>{group.connection.name}</span>
                <span className="n">{group.items.length}</span>
              </div>
              <div className="model-drawer-options">
                {group.items.map((binding) => {
                  const reason = !group.connection.enabled
                    ? "连接已停用"
                    : binding.verify_status !== "verified"
                      ? "模型不可用，请重新保存"
                      : !binding.supports_tools
                        ? "不支持工具调用"
                        : null;
                  return (
                    <label
                      className={
                        "model-pick-row" +
                        (pickedId === binding.id ? " is-selected" : "") +
                        (reason ? " is-disabled" : "")
                      }
                      title={reason ?? undefined}
                      key={binding.id}
                    >
                      <input
                        type="radio"
                        name={"slot-model-" + slotKey}
                        checked={pickedId === binding.id}
                        disabled={Boolean(reason)}
                        onChange={() => setPickedId(binding.id)}
                      />
                      <span className="model-pick-copy">
                        <strong>{binding.display_name}</strong>
                        <code>{binding.remote_model_id}</code>
                      </span>
                      <span className="model-cap-list">
                        {binding.capabilities.map((item) => (
                          <span className="model-cap" key={item}>
                            {capabilityLabel(item)}
                          </span>
                        ))}
                        {binding.supports_tools ? (
                          <span className="model-cap is-default">工具调用</span>
                        ) : null}
                        {reason ? (
                          <span className="model-pick-reason">{reason}</span>
                        ) : (
                          <ModelFormatExpander
                            format={binding.upstream_format}
                            recommended={binding.recommended_format}
                                  />
                        )}
                      </span>
                    </label>
                  );
                })}
              </div>
            </div>
          ))}
          {!groups.length ? (
            <p className="model-empty-state">
              还没有可用的模型，请先添加连接并选择模型。
            </p>
          ) : null}
          {error ? (
            <p className="model-field-error" role="alert">
              {error}
            </p>
          ) : null}
        </div>
        <div className="model-drawer-foot">
          <span className="summary">
            {pickedId === null ? "跟随默认助手" : "指定模型"}
          </span>
          <button className="btn ghost" type="button" onClick={onClose}>
            取消
          </button>
          <button
            className="btn primary"
            type="button"
            disabled={busy}
            onClick={() => {
              const binding =
                pickedId === null
                  ? null
                  : (bindings.find((item) => item.id === pickedId) ?? null);
              onSave(binding);
            }}
          >
            保存
          </button>
        </div>
      </aside>
    </div>
  );
}
