import type { ModelSettingsSnapshot, ModelSlotKey } from "../workbench/client";
import { slotLabel } from "./modelLabels";

const SLOT_ORDER: ModelSlotKey[] = ["assistant", "quick", "complex"];

const SLOT_LABELS: Record<ModelSlotKey, string> = {
  assistant: "默认助手",
  quick: "快速任务",
  complex: "复杂任务",
};

const SLOT_HINTS: Record<ModelSlotKey, string> = {
  assistant: "所有对话默认使用的模型。",
  quick: "后台短任务的默认模型，未设置时跟随默认助手。",
  complex: "长时间推理任务的默认模型，未设置时跟随默认助手。",
};

interface ModelSlotPanelProps {
  snapshot: ModelSettingsSnapshot | null;
  onPick: (slotKey: ModelSlotKey) => void;
  busySlot?: ModelSlotKey | null;
}

export function ModelSlotPanel({ snapshot, onPick, busySlot }: ModelSlotPanelProps) {
  const slots = snapshot?.slots ?? [];
  const assistant = slots.find((item) => item.slot_key === "assistant") ?? null;
  const assistantBound = Boolean(assistant?.model_binding_id);
  return (
    <section className="settings-panel model-slot-panel" aria-label="用途槽位">
      <div className="model-section-head">
        <div>
          <h2>用途槽位</h2>
          <p>为不同任务指定默认模型，未验证的连接不会被自动选中。</p>
        </div>
      </div>
      <ul className="model-slot-list">
        {SLOT_ORDER.map((key) => {
          const slot = slots.find((item) => item.slot_key === key) ?? null;
          const follows = slot?.follows_assistant ?? key !== "assistant";
          const label = slot ? slotLabel(slot) : SLOT_LABELS[key];
          const description = slot?.display_name
            ? slot.display_name
            : follows && assistantBound
              ? "跟随默认助手"
              : "未设置";
          return (
            <li className="model-slot-row" key={key}>
              <div className="model-slot-copy">
                <strong>{label}</strong>
                <span>{SLOT_HINTS[key]}</span>
              </div>
              <div className="model-slot-value">
                <span className="model-slot-model">{description}</span>
                <button
                  className="settings-button"
                  type="button"
                  disabled={busySlot === key}
                  onClick={() => onPick(key)}
                >
                  选择模型
                </button>
              </div>
            </li>
          );
        })}
      </ul>
    </section>
  );
}
