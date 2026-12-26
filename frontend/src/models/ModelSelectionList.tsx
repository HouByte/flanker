import type { ModelCatalogModel } from "../workbench/client";
import {
  capabilityLabel,
  formatLabel,
  isModelSelectable,
  formatTokenLimit,
  isRuntimeFormat,
  preferredRuntimeFormat,
} from "./modelLabels";
import { ModelFormatExpander } from "./ModelFormatExpander";

interface ModelSelectionListProps {
  models: ModelCatalogModel[];
  selected: Record<string, boolean>;
  formats: Record<string, string | null>;
  expandedId: string | null;
  onToggle: (model: ModelCatalogModel) => void;
  onExpand: (model: ModelCatalogModel) => void;
  onFormatChange: (model: ModelCatalogModel, format: string | null) => void;
}

export function ModelSelectionList({
  models,
  selected,
  formats,
  expandedId,
  onToggle,
  onExpand,
  onFormatChange,
}: ModelSelectionListProps) {
  return (
    <div className="model-pick-list">
      <div className="model-pick-head">
        <span>模型</span>
        <span>上游格式</span>
        <span>能力</span>
        <span />
      </div>
      {models.map((model) => {
        const selectable = isModelSelectable(model);
        const preferred = preferredRuntimeFormat(model);
        const chosen = formats[model.id] ?? preferred;
        const expanded = expandedId === model.id;
        return (
          <div
            className={"model-pick-item" + (selectable ? "" : " is-disabled")}
            key={model.id}
          >
            <div className="model-pick-row model-pick-row-main">
              <label className="model-pick-main">
                <input
                  type="checkbox"
                  checked={Boolean(selected[model.id])}
                  disabled={!selectable}
                  onChange={() => onToggle(model)}
                />
                <span className="model-pick-copy">
                  <strong>{model.name}</strong>
                  <code>{model.id}</code>
                </span>
              </label>
              <span className="model-format-cell">
                <ModelFormatExpander
                  format={chosen}
                  recommended={choiceFallback(model.recommended_format, preferred)}
                />
              </span>
              <span className="model-cap-cell">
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
              <button
                className="model-more-btn"
                type="button"
                aria-expanded={expanded}
                onClick={() => onExpand(model)}
              >
                上游格式 ›
              </button>
            </div>
            {expanded ? (
              <div className="model-pick-advanced">
                <label htmlFor={"format-" + model.id}>上游格式</label>
                <select
                  id={"format-" + model.id}
                  value={chosen ?? model.recommended_format}
                  disabled={!selectable}
                  onChange={(event) => onFormatChange(model, event.target.value)}
                >
                  {model.native_formats.map((format) => (
                    <option
                      key={format}
                      value={format}
                      disabled={!isRuntimeFormat(format)}
                    >
                      {formatLabel(format)}
                    </option>
                  ))}
                </select>
              </div>
            ) : null}
          </div>
        );
      })}
    </div>
  );
}

function choiceFallback(recommended: string, preferred: string | null): string | null {
  return preferred ?? recommended;
}
