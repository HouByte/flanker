import {
  useEffect,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent as ReactKeyboardEvent,
} from "react";
import type {
  ModelBinding,
  ModelBindingInput,
  ModelCatalogModel,
  ModelCatalogProvider,
  ModelRemoteCatalogModel,
} from "../workbench/client";
import { trapFocusInContainer } from "../app/focus";
import { Icon } from "../components/Icons";
import {
  capabilityLabel,
  formatTokenLimit,
  isModelSelectable,
  preferredRuntimeFormat,
} from "./modelLabels";
import { ModelFormatExpander } from "./ModelFormatExpander";

interface ModelManageDrawerProps {
  provider: ModelCatalogProvider;
  variantKey?: string;
  remoteModels?: ModelRemoteCatalogModel[];
  existing: ModelBinding[];
  busy?: boolean;
  error?: string | null;
  onApply: (models: ModelBindingInput[]) => void;
  onClose: () => void;
}

export function ModelManageDrawer({
  provider,
  variantKey,
  remoteModels = [],
  existing,
  busy = false,
  error,
  onApply,
  onClose,
}: ModelManageDrawerProps) {
  const [query, setQuery] = useState("");
  const [capability, setCapability] = useState("all");
  const [manualValue, setManualValue] = useState("");
  const [manualIDs, setManualIDs] = useState<string[]>([]);
  const panelRef = useRef<HTMLElement>(null);
  const [selected, setSelected] = useState<string[]>(() =>
    existing.map((binding) => binding.remote_model_id),
  );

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

  const existingByRemoteID = useMemo(() => {
    const map = new Map<string, ModelBinding>();
    for (const binding of existing) {
      map.set(binding.remote_model_id.toLowerCase(), binding);
    }
    return map;
  }, [existing]);

  const catalogModels = useMemo<ModelCatalogModel[]>(() => {
    const variant =
      provider.variants.find((item) => item.key === variantKey) ??
      provider.variants[0] ??
      null;
    const formats = Array.from(
      new Set(
        (variant?.protocols ?? []).map((protocol) => {
          if (protocol.id === "openai") {
            return "chat";
          }
          return protocol.id;
        }),
      ),
    );
    const models = new Map(
      provider.models
        .filter((model) => model.available !== false)
        .map((model) => [model.id, model] as const),
    );
    for (const remote of remoteModels) {
      if (remote.available === false) {
        continue;
      }
      if (models.has(remote.id)) {
        continue;
      }
      models.set(remote.id, {
        id: remote.id,
        name: remote.name || remote.id,
        family: remote.family || remote.owned_by || "远程目录",
        capabilities: remote.capabilities ?? [],
        native_formats: formats,
        recommended_format: formats[0] ?? "chat",
        available: remote.available,
        supports_tools: remote.supports_tools,
        supports_stream: remote.supports_stream,
        supports_vision: remote.supports_vision,
        context_window: remote.context_window,
        max_output_tokens: remote.max_output_tokens,
      });
    }
    for (const id of manualIDs) {
      if (models.has(id)) {
        continue;
      }
      models.set(id, {
        id,
        name: id,
        family: "手动添加",
        capabilities: [],
        native_formats: formats,
        recommended_format: formats[0] ?? "chat",
        available: true,
        supports_tools: true,
        supports_stream: true,
        supports_vision: true,
        context_window: 0,
        max_output_tokens: 0,
      });
    }
    return Array.from(models.values());
  }, [manualIDs, provider, remoteModels, variantKey]);
  const catalogIDs = new Set(catalogModels.map((model) => model.id.toLowerCase()));
  const customModels = existing.filter(
    (binding) => !catalogIDs.has(binding.remote_model_id.toLowerCase()),
  );
  const selectedKeys = new Set(selected.map((id) => id.toLowerCase()));
  const isSelected = (id: string) => selectedKeys.has(id.toLowerCase());

  const capabilities = useMemo(() => {
    const values = new Set<string>();
    for (const model of catalogModels) {
      for (const item of model.capabilities) {
        values.add(item);
      }
    }
    return Array.from(values);
  }, [catalogModels]);

  const visibleModels = catalogModels.filter((model) => {
    if (capability !== "all" && !model.capabilities.includes(capability)) {
      return false;
    }
    const needle = query.trim().toLowerCase();
    if (!needle) {
      return true;
    }
    return (
      model.name.toLowerCase().includes(needle) ||
      model.id.toLowerCase().includes(needle)
    );
  });

  const groups = useMemo(() => {
    const map = new Map<string, typeof catalogModels>();
    for (const model of visibleModels) {
      const family = model.family || model.id;
      const items = map.get(family) ?? [];
      items.push(model);
      map.set(family, items);
    }
    return Array.from(map.entries());
  }, [visibleModels]);

  const toggle = (remoteModelID: string) => {
    const key = remoteModelID.toLowerCase();
    setSelected((current) =>
      current.some((item) => item.toLowerCase() === key)
        ? current.filter((item) => item.toLowerCase() !== key)
        : [...current, remoteModelID],
    );
  };

  const addManualModel = () => {
    const id = manualValue.trim();
    if (!id) {
      return;
    }
    if (!catalogModels.some((model) => model.id === id)) {
      setManualIDs((current) => [...current, id]);
    }
    setSelected((current) =>
      current.some((item) => item.toLowerCase() === id.toLowerCase())
        ? current
        : [...current, id],
    );
    setManualValue("");
  };

  const handleApply = () => {
    const models: ModelBindingInput[] = [];
    for (const model of catalogModels) {
      if (!isSelected(model.id) || !isModelSelectable(model)) {
        continue;
      }
      const previous = existingByRemoteID.get(model.id.toLowerCase());
      models.push({
        remote_model_id: model.id,
        display_name: previous?.display_name ?? model.name,
        alias: previous?.alias ?? null,
        native_formats: previous?.native_formats ?? model.native_formats,
        recommended_format: previous?.recommended_format ?? model.recommended_format,
        upstream_format:
          previous?.upstream_format ?? preferredRuntimeFormat(model),
        resolved_base_url: previous?.resolved_base_url ?? null,
        capabilities: previous?.capabilities ?? model.capabilities,
      });
    }
    for (const binding of customModels) {
      if (!isSelected(binding.remote_model_id)) {
        continue;
      }
      models.push({
        remote_model_id: binding.remote_model_id,
        display_name: binding.display_name,
        alias: binding.alias,
        native_formats: binding.native_formats,
        recommended_format: binding.recommended_format,
        upstream_format: binding.upstream_format,
        resolved_base_url: binding.resolved_base_url,
        capabilities: binding.capabilities,
      });
    }
    onApply(models);
  };

  return (
    <div className="model-drawer-layer">
      <div className="model-drawer-scrim" aria-hidden="true" onClick={onClose} />
      <aside
        className="model-drawer"
        role="dialog"
        aria-modal="true"
        aria-label="管理模型"
        ref={panelRef}
        tabIndex={-1}
        onKeyDown={handleKeyDown}
      >
        <div className="model-drawer-head">
          <div className="copy">
            <h2>管理模型</h2>
          </div>
          <button className="icon-button" type="button" aria-label="关闭管理模型" onClick={onClose}>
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
                <span className="n">{catalogModels.length}</span>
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
                    {catalogModels.filter((model) =>
                      model.capabilities.includes(item),
                    ).length}
                  </span>
                </button>
              ))}
              <button
                className="model-text-btn danger"
                type="button"
                onClick={() => setSelected([])}
              >
                移除全部模型
              </button>
            </div>
          </div>
        </div>
        <div className="model-manual-add">
          <input
            className="settings-field-input"
            value={manualValue}
            placeholder="手动输入模型 ID"
            aria-label="手动输入模型 ID"
            autoComplete="off"
            spellCheck={false}
            onChange={(event) => setManualValue(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === "Enter") {
                event.preventDefault();
                addManualModel();
              }
            }}
          />
          <button
            className="btn ghost"
            type="button"
            disabled={!manualValue.trim()}
            onClick={addManualModel}
          >
            添加模型 ID
          </button>
        </div>
        <div className="model-drawer-list">
          {groups.map(([family, models]) => (
            <div className="model-drawer-group" key={family}>
              <div className="model-drawer-group-head">
                <span>{family}</span>
                <span className="n">{models.length}</span>
              </div>
              <div className="model-drawer-options">
                {models.map((model) => (
                  <label
                    className={"model-pick-row" +
                      (isSelected(model.id) ? " is-selected" : "")}
                    key={model.id}
                  >
                    <input
                      type="checkbox"
                      checked={isSelected(model.id)}
                      disabled={!isModelSelectable(model)}
                      onChange={() => toggle(model.id)}
                    />
                    <span className="model-pick-copy">
                      <strong>{model.name}</strong>
                      <code>{model.id}</code>
                    </span>
                    <span className="model-cap-list">
                      <ModelFormatExpander
                        format={null}
                        recommended={model.recommended_format}
                            />
                      {model.capabilities.map((capability) => (
                        <span className="model-cap" key={capability}>
                          {capabilityLabel(capability)}
                        </span>
                      ))}
                      {model.context_window && model.context_window > 0 ? (
                        <span className="model-cap">
                          上下文 {formatTokenLimit(model.context_window)}
                        </span>
                      ) : null}
                    </span>
                  </label>
                ))}
              </div>
            </div>
          ))}
          {!groups.length ? (
            <p className="model-empty-state">没有匹配的模型。</p>
          ) : null}
          {error ? (
            <p className="model-field-error" role="alert">
              {error}
            </p>
          ) : null}
        </div>
        <div className="model-drawer-foot">
          <span className="summary">
            已选 {selectedKeys.size} / {catalogModels.length + customModels.length}
          </span>
          <button className="btn ghost" type="button" onClick={onClose}>
            取消
          </button>
          <button className="btn primary" type="button" disabled={busy} onClick={handleApply}>
            保存
          </button>
        </div>
      </aside>
    </div>
  );
}
