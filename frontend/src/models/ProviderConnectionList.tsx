import type {
  ModelCatalog,
  ModelConnection,
  ModelSettingsSnapshot,
} from "../workbench/client";

interface ProviderConnectionListProps {
  connections: ModelConnection[];
  snapshot: ModelSettingsSnapshot | null;
  catalog: ModelCatalog | null;
  busyId: string | null;
  onOpen: (connection: ModelConnection) => void;
  onToggleEnabled: (connection: ModelConnection) => void;
}

export function ProviderConnectionList({
  connections,
  snapshot,
  catalog,
  busyId,
  onOpen,
  onToggleEnabled,
}: ProviderConnectionListProps) {
  return (
    <div className="model-connection-rows">
      {connections.map((connection) => {
        const provider = catalog?.providers.find(
          (item) => item.key === connection.provider_key,
        );
        const used = (snapshot?.slots ?? []).filter(
          (item) => item.connection_id === connection.id,
        );
        return (
          <div className="model-provider-row" key={connection.id}>
            <button
              className="model-provider-main"
              type="button"
              onClick={() => onOpen(connection)}
            >
              <span className="model-avatar">
                {provider?.mark ?? "·"}
              </span>
              <span className="model-provider-copy">
                <strong>{connection.name}</strong>
              </span>
            </button>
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
        );
      })}
    </div>
  );
}
