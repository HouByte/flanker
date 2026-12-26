import type { ModelSettingsSnapshot, ModelSlotKey } from "../workbench/client";
import { SLOT_LABELS, SLOT_ORDER, slotLabel } from "./modelLabels";

interface ModelSlotPanelProps {
  snapshot: ModelSettingsSnapshot | null;
  onPick: (slotKey: ModelSlotKey) => void;
}

export function ModelSlotPanel({ snapshot, onPick }: ModelSlotPanelProps) {
  const slots = snapshot?.slots ?? [];
  const bindings = snapshot?.bindings ?? [];
  const connections = snapshot?.connections ?? [];
  const assistant = slots.find((item) => item.slot_key === "assistant") ?? null;

  return (
    <section className="settings-panel model-slot-panel" aria-label="模型用途">
      <div className="model-panel-head">
        <div>
          <h2>模型用途</h2>
        </div>
      </div>
      <div className="model-slot-list">
        {SLOT_ORDER.map((key) => {
          const slot = slots.find((item) => item.slot_key === key) ?? null;
          const follows = slot?.follows_assistant ?? key !== "assistant";
          const ownBinding = slot?.model_binding_id
            ? (bindings.find((item) => item.id === slot.model_binding_id) ?? null)
            : null;
          const assistantBinding = assistant?.model_binding_id
            ? (bindings.find((item) => item.id === assistant.model_binding_id) ?? null)
            : null;
          const shown = ownBinding ?? (follows ? assistantBinding : null);
          const connection = shown
            ? (connections.find((item) => item.id === shown.connection_id) ?? null)
            : null;
          const title = ownBinding
            ? (shown?.display_name ?? "")
            : follows && assistantBinding
              ? "跟随默认助手"
              : "未设置";
          return (
            <div className="model-slot-row" key={key}>
              <span className="model-slot-label">
                {slot ? slotLabel(slot) : SLOT_LABELS[key]}
              </span>
              <button
                className={"model-slot-picker" + (follows ? " is-follow" : "")}
                type="button"
                onClick={() => onPick(key)}
              >
                {shown ? (
                  <span className="model-avatar sm">
                    {connection?.provider_name?.slice(0, 1) ?? "·"}
                  </span>
                ) : null}
                <span className="copy">
                  <strong>{title}</strong>
                </span>
              </button>
            </div>
          );
        })}
      </div>
    </section>
  );
}
