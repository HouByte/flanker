import type {
  ModelBinding,
  ModelCatalog,
  ModelConnection,
  ModelSlot,
} from "../workbench/client";
import { ModelSelectionList } from "./ModelSelectionList";

interface ConnectionDetailProps {
  connection: ModelConnection;
  bindings: ModelBinding[];
  slots: ModelSlot[];
  catalog: ModelCatalog | null;
  busy?: boolean;
  onManageModels: () => void;
  onEdit: () => void;
  onRemove: () => void;
  onRemoveBinding?: (binding: ModelBinding) => void;
}

export function ConnectionDetail({
  connection,
  bindings,
  slots,
  catalog,
  busy = false,
  onManageModels,
  onEdit,
  onRemove,
  onRemoveBinding,
}: ConnectionDetailProps) {
  const provider = catalog?.providers.find(
    (item) => item.key === connection.provider_key,
  );
  const connectionSlots = slots.filter(
    (slot) => slot.connection_id === connection.id,
  );
  return (
    <div className="model-connection-detail">
      <dl className="model-detail-facts">
        <div>
          <dt>服务商</dt>
          <dd>
            {connection.provider_name} · {connection.variant_name}
          </dd>
        </div>
        <div>
          <dt>API 地址</dt>
          <dd className="model-mono">{connection.endpoint_url}</dd>
        </div>
        <div>
          <dt>API 密钥</dt>
          <dd>{connection.has_credential ? "已保存密钥引用" : "未设置"}</dd>
        </div>
        <div>
          <dt>连通性</dt>
          <dd>未验证</dd>
        </div>
      </dl>
      {provider?.description ? (
        <p className="model-detail-note">{provider.description}</p>
      ) : null}
      <div className="model-detail-actions">
        <button
          className="settings-button"
          type="button"
          disabled={busy}
          onClick={onManageModels}
        >
          管理模型
        </button>
        <button
          className="settings-button"
          type="button"
          disabled={busy}
          onClick={onEdit}
        >
          编辑连接
        </button>
        <button
          className="settings-button settings-button-danger"
          type="button"
          disabled={busy || connectionSlots.length > 0}
          title={
            connectionSlots.length
              ? "连接正在被「" + connectionSlots[0]?.label + "」使用，无法移除"
              : undefined
          }
          onClick={onRemove}
        >
          移除连接
        </button>
      </div>
      <ModelSelectionList
        bindings={bindings}
        protectedSlots={slots}
        onRemove={onRemoveBinding}
        emptyLabel="该连接还没有选择模型。"
      />
    </div>
  );
}
