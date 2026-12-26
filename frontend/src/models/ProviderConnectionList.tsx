import type {
  ModelCatalog,
  ModelConnection,
  ModelSettingsSnapshot,
  ModelSlot,
} from "../workbench/client";

interface ProviderConnectionListProps {
  connections: ModelConnection[];
  snapshot: ModelSettingsSnapshot | null;
  catalog: ModelCatalog | null;
  expandedId: string | null;
  busyId: string | null;
  onToggleExpand: (connectionId: string) => void;
  onToggleEnabled: (connection: ModelConnection) => void;
}

function slotsFor(
  snapshot: ModelSettingsSnapshot | null,
  connectionId: string,
): ModelSlot[] {
  if (!snapshot) {
    return [];
  }
  return snapshot.slots.filter((slot) => slot.connection_id === connectionId);
}

export function ProviderConnectionList({
  connections,
  snapshot,
  catalog,
  expandedId,
  busyId,
  onToggleExpand,
  onToggleEnabled,
}: ProviderConnectionListProps) {
  if (connections.length === 0) {
    return (
      <p className="model-empty-inline">
        还没有模型连接。添加连接后即可选择该连接下的模型。
      </p>
    );
  }

  return (
    <ul className="model-connection-list">
      {connections.map((connection) => {
        const used = slotsFor(snapshot, connection.id);
        const provider = catalog?.providers.find(
          (item) => item.key === connection.provider_key,
        );
        const expanded = expandedId === connection.id;
        return (
          <li className="model-connection-item" key={connection.id}>
            <div className="model-connection-row">
              <button
                className="model-connection-main"
                type="button"
                aria-expanded={expanded}
                onClick={() => onToggleExpand(connection.id)}
              >
                <span className="model-avatar" aria-hidden="true">
                  {provider?.mark ?? "•"}
                </span>
                <span className="model-provider-copy">
                  <strong>{connection.name}</strong>
                  <span>
                    {connection.provider_name} · {connection.variant_name} ·{" "}
                    {connection.endpoint_url}
                  </span>
                </span>
              </button>
              <span className="model-chip">未验证</span>
              <span className="model-count">{connection.model_count} 个模型</span>
              {used.length ? (
                <span className="model-chip is-linked">
                  {used[0]?.label} 使用中
                </span>
              ) : null}
              <button
                className={"settings-switch" + (connection.enabled ? " is-on" : "")}
                type="button"
                role="switch"
                aria-checked={connection.enabled}
                aria-label={"启用连接 " + connection.name}
                disabled={busyId === connection.id || (!connection.enabled && used.length > 0)}
                title={
                  !connection.enabled && used.length
                    ? "连接正在被「" + used[0]?.label + "」使用，无法停用"
                    : undefined
                }
                onClick={() => onToggleEnabled(connection)}
              >
                <span className="settings-switch-thumb" aria-hidden="true" />
              </button>
            </div>
          </li>
        );
      })}
    </ul>
  );
}
