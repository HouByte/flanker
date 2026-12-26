import type {
  ModelBinding,
  ModelSettingsSnapshot,
  ModelSlotKey,
} from "../workbench/client";
import { ModelDrawer } from "./ModelDrawer";

interface SlotPickerDrawerProps {
  snapshot: ModelSettingsSnapshot | null;
  slotKey: ModelSlotKey;
  busy?: boolean;
  error?: string | null;
  onSelect: (binding: ModelBinding | null) => void;
  onClose: () => void;
}

export function SlotPickerDrawer({
  snapshot,
  slotKey,
  busy = false,
  error,
  onSelect,
  onClose,
}: SlotPickerDrawerProps) {
  const connections = snapshot?.connections ?? [];
  const bindings = snapshot?.bindings ?? [];
  const slot = snapshot?.slots.find((item) => item.slot_key === slotKey) ?? null;
  const label = slot?.label ?? slotKey;

  const groups = connections
    .map((connection) => ({
      connection,
      items: bindings.filter((binding) => binding.connection_id === connection.id),
    }))
    .filter((group) => group.items.length > 0);

  return (
    <ModelDrawer
      title={"选择" + label + "模型"}
      subtitle="选择本地已保存的模型，不会发起网络请求。"
      onClose={onClose}
      footer={
        <>
          <span className="model-drawer-summary">
            {slot?.follows_assistant ? "当前跟随默认助手" : "当前为独立指定"}
          </span>
          <button className="settings-button" type="button" onClick={onClose}>
            取消
          </button>
        </>
      }
    >
      {slotKey !== "assistant" ? (
        <button
          className="model-follow-option"
          type="button"
          disabled={busy}
          onClick={() => onSelect(null)}
        >
          <span className="model-pick-copy">
            <strong>跟随默认助手</strong>
            <span>使用默认助手当前选择的模型</span>
          </span>
        </button>
      ) : null}
      {groups.length ? (
        groups.map((group) => (
          <section className="model-pick-group" key={group.connection.id}>
            <h3>{group.connection.name}</h3>
            <ul className="model-pick-list">
              {group.items.map((binding) => (
                <li key={binding.id}>
                  <button
                    className={
                      "model-pick-row" +
                      (slot?.model_binding_id === binding.id ? " is-current" : "")
                    }
                    type="button"
                    disabled={busy}
                    onClick={() => onSelect(binding)}
                  >
                    <span className="model-pick-copy">
                      <strong>{binding.display_name}</strong>
                      <span>{binding.remote_model_id}</span>
                    </span>
                  </button>
                </li>
              ))}
            </ul>
          </section>
        ))
      ) : (
        <p className="model-empty-inline">
          还没有可用的模型，请先添加连接并选择模型。
        </p>
      )}
      {error ? (
        <p className="settings-inline-error" role="alert">
          {error}
        </p>
      ) : null}
    </ModelDrawer>
  );
}
