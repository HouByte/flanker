import { useMemo, useState } from "react";
import type {
  ModelBinding,
  ModelBindingInput,
  ModelCatalogProvider,
} from "../workbench/client";
import { ModelDrawer } from "./ModelDrawer";
import { capabilityLabel } from "./modelLabels";

interface ModelManageDrawerProps {
  provider: ModelCatalogProvider;
  existing: ModelBinding[];
  busy?: boolean;
  error?: string | null;
  onApply: (models: ModelBindingInput[]) => void;
  onClose: () => void;
}

export function ModelManageDrawer({
  provider,
  existing,
  busy = false,
  error,
  onApply,
  onClose,
}: ModelManageDrawerProps) {
  const [query, setQuery] = useState("");
  const [capability, setCapability] = useState("all");
  const [selected, setSelected] = useState<string[]>(() =>
    existing.map((binding) => binding.remote_model_id),
  );

  const existingByRemoteID = useMemo(() => {
    const map = new Map<string, ModelBinding>();
    for (const binding of existing) {
      map.set(binding.remote_model_id, binding);
    }
    return map;
  }, [existing]);

  const catalogModels = provider.models;
  const customModels = existing.filter(
    (binding) => !catalogModels.some((model) => model.id === binding.remote_model_id),
  );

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

  const toggle = (remoteModelID: string) => {
    setSelected((current) =>
      current.includes(remoteModelID)
        ? current.filter((item) => item !== remoteModelID)
        : [...current, remoteModelID],
    );
  };

  const handleApply = () => {
    const models: ModelBindingInput[] = [];
    for (const model of catalogModels) {
      if (!selected.includes(model.id)) {
        continue;
      }
      const previous = existingByRemoteID.get(model.id);
      models.push({
        remote_model_id: model.id,
        display_name: previous?.display_name ?? model.name,
        alias: previous?.alias ?? null,
        native_formats: previous?.native_formats ?? model.native_formats,
        recommended_format: previous?.recommended_format ?? model.recommended_format,
        upstream_format: previous?.upstream_format ?? null,
        resolved_base_url: previous?.resolved_base_url ?? null,
        capabilities: previous?.capabilities ?? model.capabilities,
      });
    }
    for (const binding of customModels) {
      if (!selected.includes(binding.remote_model_id)) {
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
    <ModelDrawer
      title="管理模型"
      subtitle={provider.name + " · 仅记录本地模型信息，不发起网络请求。"}
      onClose={onClose}
      wide
      footer={
        <>
          <span className="model-drawer-summary">
            已选择 {selected.length} 个模型
          </span>
          <button className="settings-button" type="button" onClick={onClose}>
            取消
          </button>
          <button
            className="settings-button settings-button-primary"
            type="button"
            disabled={busy}
            onClick={handleApply}
          >
            应用更改
          </button>
        </>
      }
    >
      <div className="model-directory-tools">
        <input
          className="model-search-input"
          type="search"
          value={query}
          placeholder="搜索模型…"
          aria-label="搜索模型"
          autoComplete="off"
          onChange={(event) => setQuery(event.target.value)}
        />
        <div className="model-cap-tabs" role="group" aria-label="按能力筛选模型">
          <button
            className={"model-cap-tab" + (capability === "all" ? " is-current" : "")}
            type="button"
            aria-pressed={capability === "all"}
            onClick={() => setCapability("all")}
          >
            全部
          </button>
          {capabilities.map((item) => (
            <button
              className={
                "model-cap-tab" + (capability === item ? " is-current" : "")
              }
              key={item}
              type="button"
              aria-pressed={capability === item}
              onClick={() => setCapability(item)}
            >
              {capabilityLabel(item)}
            </button>
          ))}
        </div>
      </div>
      <ul className="model-pick-list">
        {visibleModels.map((model) => (
          <li key={model.id}>
            <label className="model-pick-row">
              <input
                type="checkbox"
                checked={selected.includes(model.id)}
                onChange={() => toggle(model.id)}
              />
              <span className="model-pick-copy">
                <strong>{model.name}</strong>
                <span>{model.id}</span>
              </span>
              <span className="model-pick-capabilities">
                {model.capabilities.map((item) => (
                  <span className="model-badge" key={item}>
                    {capabilityLabel(item)}
                  </span>
                ))}
              </span>
            </label>
          </li>
        ))}
        {customModels.map((binding) => (
          <li key={binding.id}>
            <label className="model-pick-row">
              <input
                type="checkbox"
                checked={selected.includes(binding.remote_model_id)}
                onChange={() => toggle(binding.remote_model_id)}
              />
              <span className="model-pick-copy">
                <strong>{binding.display_name}</strong>
                <span>{binding.remote_model_id}</span>
              </span>
              <span className="model-pick-capabilities">
                <span className="model-badge is-muted">自定义</span>
              </span>
            </label>
          </li>
        ))}
        {!visibleModels.length && !customModels.length ? (
          <li className="model-empty-inline">没有匹配的模型。</li>
        ) : null}
      </ul>
      {error ? (
        <p className="settings-inline-error" role="alert">
          {error}
        </p>
      ) : null}
    </ModelDrawer>
  );
}
