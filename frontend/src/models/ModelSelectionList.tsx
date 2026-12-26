import { useState } from "react";
import type { ModelBinding, ModelSlot } from "../workbench/client";
import { ModelFormatExpander } from "./ModelFormatExpander";
import { capabilityLabel } from "./modelLabels";

interface ModelSelectionListProps {
  bindings: ModelBinding[];
  protectedSlots?: ModelSlot[];
  onRemove?: (binding: ModelBinding) => void;
  emptyLabel?: string;
}

export function ModelSelectionList({
  bindings,
  protectedSlots = [],
  onRemove,
  emptyLabel = "还没有选择模型",
}: ModelSelectionListProps) {
  const [expandedId, setExpandedId] = useState<string | null>(null);

  if (bindings.length === 0) {
    return <p className="model-empty-inline">{emptyLabel}</p>;
  }

  return (
    <div className="model-model-list">
      <div className="model-model-row is-head" role="presentation">
        <span>模型</span>
        <span>上游格式</span>
        <span>能力</span>
        <span>操作</span>
      </div>
      {bindings.map((binding) => {
        const usedBy = protectedSlots.filter(
          (slot) => slot.model_binding_id === binding.id,
        );
        const used = usedBy.length > 0;
        return (
          <div className="model-model-row" key={binding.id}>
            <div className="model-model-name">
              <strong>{binding.display_name}</strong>
              <span>{binding.remote_model_id}</span>
              {binding.alias ? (
                <span className="model-model-alias">别名：{binding.alias}</span>
              ) : null}
            </div>
            <div className="model-model-format">
              <ModelFormatExpander
                binding={binding}
                expanded={expandedId === binding.id}
                onToggle={() =>
                  setExpandedId((current) =>
                    current === binding.id ? null : binding.id,
                  )
                }
              />
            </div>
            <div className="model-model-capabilities">
              {binding.capabilities.length ? (
                binding.capabilities.map((capability) => (
                  <span className="model-badge" key={capability}>
                    {capabilityLabel(capability)}
                  </span>
                ))
              ) : (
                <span className="model-badge is-muted">未声明</span>
              )}
            </div>
            <div className="model-model-actions">
              {onRemove ? (
                <button
                  className="settings-button"
                  type="button"
                  disabled={used}
                  title={
                    used
                      ? "模型正在被「" +
                        usedBy[0]?.label +
                        "」使用，无法移除"
                      : undefined
                  }
                  onClick={() => onRemove(binding)}
                >
                  移除
                </button>
              ) : null}
            </div>
          </div>
        );
      })}
    </div>
  );
}
