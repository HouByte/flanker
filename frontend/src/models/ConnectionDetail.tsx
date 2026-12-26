import type {
  ModelBinding,
  ModelCatalog,
  ModelConnection,
  ModelProviderCatalogCache,
  ModelRemoteCatalogModel,
  ModelSlot,
} from "../workbench/client";
import { Icon } from "../components/Icons";
import { authTypeLabel, capabilityLabel, formatTokenLimit } from "./modelLabels";
import { ModelFormatExpander } from "./ModelFormatExpander";

interface ConnectionDetailProps {
  connection: ModelConnection;
  bindings: ModelBinding[];
  slots: ModelSlot[];
  catalog: ModelCatalog | null;
  catalogCache: ModelProviderCatalogCache | null;
  busy?: boolean;
  error?: string | null;
  onBack: () => void;
  onManageModels: () => void;
  onReplaceKey: () => void;
  onEditEndpoint: () => void;
  onRemoveBinding: (binding: ModelBinding) => void;
  onEditFormat: (binding: ModelBinding) => void;
  onSyncCatalog: () => void;
  onAddCatalogModels: (models: ModelRemoteCatalogModel[]) => void;
}

export function ConnectionDetail({
  connection,
  bindings,
  slots,
  catalog,
  catalogCache,
  busy = false,
  error,
  onBack,
  onManageModels,
  onReplaceKey,
  onEditEndpoint,
  onRemoveBinding,
  onEditFormat,
  onSyncCatalog,
  onAddCatalogModels,
}: ConnectionDetailProps) {
  const provider = catalog?.providers.find(
    (item) => item.key === connection.provider_key,
  );
  const boundIDs = new Set(
    bindings.map((binding) => binding.remote_model_id.toLowerCase()),
  );
  const remoteModels = catalogCache?.models ?? [];
  const availableCatalogModels = remoteModels.filter(
    (model) => !boundIDs.has(model.id.toLowerCase()),
  );

  return (
    <div className="model-page">
      <header className="model-flow-head">
        <button className="btn ghost model-back-btn" type="button" onClick={onBack}>
          <Icon name="arrow-left" size={13} />
          返回
        </button>
        <div className="model-detail-head">
          <span className="model-avatar lg">{provider?.mark ?? "·"}</span>
          <div className="model-detail-copy">
            <h1>{connection.name}</h1>
          </div>
        </div>
      </header>
      <div className="model-detail-stack">
        <section className="settings-panel">
          <div className="model-panel-head">
            <div>
              <h2>连接</h2>
            </div>
          </div>
          <div className="model-setting-row">
            <div className="model-setting-copy">
              <strong>鉴权方式</strong>
              {Object.keys(connection.extra_headers).length ? (
                <span>额外请求头 {Object.keys(connection.extra_headers).join("、")}</span>
              ) : null}
            </div>
            <code className="model-setting-value">
              {authTypeLabel(connection.auth_type)}
            </code>
          </div>
          <div className="model-setting-row">
            <div className="model-setting-copy">
              <strong>API 密钥</strong>
            </div>
            <code className="model-setting-value">
              {connection.has_credential ? "已保存" : "未设置"}
            </code>
            <button className="btn ghost" type="button" disabled={busy} onClick={onReplaceKey}>
              替换密钥
            </button>
          </div>
          <div className="model-setting-row">
            <div className="model-setting-copy">
              <strong>API 地址</strong>
            </div>
            <code className="model-setting-value">{connection.endpoint_url}</code>
            <button className="btn ghost" type="button" disabled={busy} onClick={onEditEndpoint}>
              编辑
            </button>
          </div>
        </section>
        <section className="settings-panel">
          <div className="model-panel-head">
            <div>
              <h2>已添加模型</h2>
              <p>{bindings.length} 个模型</p>
            </div>
            <div className="model-panel-actions">
              <button
                className="btn"
                type="button"
                disabled={busy}
                onClick={onSyncCatalog}
              >
                同步模型
              </button>
              <button className="btn primary" type="button" disabled={busy} onClick={onManageModels}>
                管理模型
              </button>
            </div>
          </div>
          <div className="model-owned-rows">
            {bindings.map((binding) => {
              const usedBy = slots.filter(
                (slot) => slot.model_binding_id === binding.id,
              );
              return (
                <div className="model-owned-row" key={binding.id}>
                  <span className="model-avatar sm">
                    {provider?.mark ?? "·"}
                  </span>
                  <span className="model-owned-copy">
                    <strong>
                      <span>{binding.display_name}</span>
                    </strong>
                    <code>{binding.remote_model_id}</code>
                  </span>
                  <span className="model-cap-cell">
                    {binding.capabilities.map((capability) => (
                      <span className="model-cap" key={capability}>
                        {capabilityLabel(capability)}
                      </span>
                    ))}
                    {binding.supports_tools ? (
                      <span className="model-cap is-default">工具调用</span>
                    ) : null}
                    {binding.context_window > 0 ? (
                      <span className="model-cap">上下文 {formatTokenLimit(binding.context_window)}</span>
                    ) : null}
                  </span>
                  <ModelFormatExpander
                    format={binding.upstream_format}
                    recommended={binding.recommended_format}
                    onEdit={() => onEditFormat(binding)}
                  />
                  <div className="model-owned-actions">
                    <button
                      className="model-text-btn danger"
                      type="button"
                      disabled={busy || usedBy.length > 0}
                      title={
                        usedBy.length
                          ? "模型正在被「" + usedBy[0]?.label + "」使用，无法移除"
                          : undefined
                      }
                      onClick={() => onRemoveBinding(binding)}
                    >
                      移除
                    </button>
                  </div>
                </div>
              );
            })}
            {!bindings.length ? (
              <p className="model-empty-state">
                未添加模型
              </p>
            ) : null}
          </div>
        </section>
        {availableCatalogModels.length > 0 ? (
          <section className="settings-panel" aria-label="未添加模型">
            <div className="model-panel-head">
              <div>
                <h2>未添加模型</h2>
                <p>{availableCatalogModels.length} 个</p>
              </div>
              <div className="model-panel-actions">
                <button
                  className="btn"
                  type="button"
                  disabled={busy}
                  onClick={() => onAddCatalogModels(availableCatalogModels)}
                >
                  全部添加
                </button>
              </div>
            </div>
            <div className="model-owned-rows">
              {availableCatalogModels.map((remote) => (
                <div className="model-owned-row" key={remote.id}>
                  <span className="model-avatar sm">
                    {provider?.mark ?? "·"}
                  </span>
                  <span className="model-owned-copy">
                    <strong>
                      <span>{remote.name || remote.id}</span>
                    </strong>
                    <code>{remote.id}</code>
                  </span>
                  <span className="model-cap-cell">
                    {(remote.capabilities ?? []).map((capability) => (
                      <span className="model-cap" key={capability}>
                        {capabilityLabel(capability)}
                      </span>
                    ))}
                    {remote.context_window && remote.context_window > 0 ? (
                      <span className="model-cap">
                        上下文 {formatTokenLimit(remote.context_window)}
                      </span>
                    ) : null}
                  </span>
                </div>
              ))}
            </div>
          </section>
        ) : null}
        {error ? (
          <p className="model-field-error" role="alert">{error}</p>
        ) : null}
      </div>
    </div>
  );
}
