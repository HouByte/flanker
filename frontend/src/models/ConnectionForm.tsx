import { useState } from "react";
import type { ModelCatalogProvider, ModelConnection } from "../workbench/client";
import { ModelDrawer } from "./ModelDrawer";

export interface ConnectionFormValues {
  provider_key: string;
  variant_key: string;
  name: string;
  endpoint_url: string;
  api_key: string;
  enabled: boolean;
}

interface ConnectionFormProps {
  provider: ModelCatalogProvider;
  connection?: ModelConnection | null;
  busy?: boolean;
  error?: string | null;
  onSubmit: (values: ConnectionFormValues) => void;
  onClose: () => void;
}

export function ConnectionForm({
  provider,
  connection,
  busy = false,
  error,
  onSubmit,
  onClose,
}: ConnectionFormProps) {
  const firstVariant = provider.variants[0];
  const [variantKey, setVariantKey] = useState(
    connection?.variant_key ?? firstVariant?.key ?? "",
  );
  const [name, setName] = useState(connection?.name ?? "");
  const [endpoint, setEndpoint] = useState(
    connection?.endpoint_url ?? firstVariant?.endpoint ?? "",
  );
  const [apiKey, setApiKey] = useState("");
  const [enabled, setEnabled] = useState(connection?.enabled ?? true);
  const [fieldError, setFieldError] = useState<string | null>(null);

  const variant = provider.variants.find((item) => item.key === variantKey) ?? firstVariant;

  const handleVariantChange = (nextKey: string) => {
    setVariantKey(nextKey);
    const nextVariant = provider.variants.find((item) => item.key === nextKey);
    if (!connection && nextVariant) {
      setEndpoint(nextVariant.endpoint);
    }
  };

  const handleSubmit = (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!endpoint.trim()) {
      setFieldError("请填写 API 地址");
      return;
    }
    setFieldError(null);
    onSubmit({
      provider_key: provider.key,
      variant_key: variantKey,
      name: name.trim(),
      endpoint_url: endpoint.trim(),
      api_key: apiKey,
      enabled,
    });
  };

  return (
    <ModelDrawer
      title={connection ? "编辑连接" : "添加连接"}
      subtitle={provider.name + " · 仅保存在本地，不会验证连通性。"}
      onClose={onClose}
      footer={
        <>
          <span className="model-drawer-summary">
            {variant ? variant.label : ""}
          </span>
          <button
            className="settings-button"
            type="button"
            onClick={onClose}
          >
            取消
          </button>
          <button
            className="settings-button settings-button-primary"
            type="submit"
            form="model-connection-form"
            disabled={busy}
          >
            {connection ? "保存" : "添加"}
          </button>
        </>
      }
    >
      <form
        id="model-connection-form"
        className="settings-stack"
        onSubmit={handleSubmit}
      >
        {provider.variants.length > 1 ? (
          <label className="settings-field">
            <span>版本</span>
            <select
              className="settings-field-input"
              aria-label="版本"
              value={variantKey}
              onChange={(event) => handleVariantChange(event.target.value)}
            >
              {provider.variants.map((item) => (
                <option key={item.key} value={item.key}>
                  {item.label}
                </option>
              ))}
            </select>
          </label>
        ) : (
          <div className="settings-field">
            <span>版本</span>
            <p className="settings-field-hint">{variant?.label ?? "默认"}</p>
          </div>
        )}

        <label className="settings-field">
          <span>连接名称</span>
          <input
            className="settings-field-input"
            aria-label="连接名称"
            value={name}
            placeholder={provider.name}
            autoComplete="off"
            onChange={(event) => setName(event.target.value)}
          />
          <p className="settings-field-hint">
            留空时使用服务商名称，冲突时自动追加版本名。
          </p>
        </label>

        <label className="settings-field">
          <span>API 地址</span>
          <input
            className="settings-field-input"
            aria-label="API 地址"
            value={endpoint}
            placeholder="https://api.example.com/v1"
            autoComplete="off"
            spellCheck={false}
            onChange={(event) => setEndpoint(event.target.value)}
          />
          {fieldError ? (
            <p className="settings-field-error" role="alert">
              {fieldError}
            </p>
          ) : null}
        </label>

        <label className="settings-field">
          <span>API 密钥</span>
          <input
            className="settings-field-input"
            aria-label="API 密钥"
            type="password"
            value={apiKey}
            placeholder={connection?.has_credential ? "已保存密钥，留空表示不修改" : "可选"}
            autoComplete="off"
            onChange={(event) => setApiKey(event.target.value)}
          />
          <p className="settings-field-hint">
            密钥只写入本地密钥库，数据库中仅保存引用。
          </p>
        </label>

        <div className="settings-field">
          <span>启用连接</span>
          <button
            className={"settings-switch" + (enabled ? " is-on" : "")}
            type="button"
            role="switch"
            aria-checked={enabled}
            aria-label="启用连接"
            onClick={() => setEnabled(!enabled)}
          >
            <span className="settings-switch-thumb" aria-hidden="true" />
          </button>
        </div>

        {error ? (
          <p className="settings-inline-error" role="alert">
            {error}
          </p>
        ) : null}
      </form>
    </ModelDrawer>
  );
}
