import type { ModelCatalogProvider, ModelCatalogVariant } from "../workbench/client";
import { Icon } from "../components/Icons";

export interface ConnectionDraft {
  name: string;
  endpointUrl: string;
  apiKey: string;
  authType: string;
  extraHeaders: string;
  revealKey: boolean;
}

interface ConnectionFormProps {
  provider: ModelCatalogProvider;
  variant: ModelCatalogVariant;
  draft: ConnectionDraft;
  busy?: boolean;
  error?: string | null;
  onChange: (patch: Partial<ConnectionDraft>) => void;
  onNext: () => void;
  onBack: () => void;
}

export function ConnectionForm({
  provider,
  variant,
  draft,
  busy = false,
  error,
  onChange,
  onNext,
  onBack,
}: ConnectionFormProps) {
  return (
    <div className="model-page">
      <header className="model-flow-head">
        <button className="btn ghost model-back-btn" type="button" onClick={onBack}>
          <Icon name="arrow-left" size={13} />
          返回
        </button>
        <div className="model-flow-copy">
          <h1>配置接入</h1>
        </div>
        <ol className="model-steps" aria-label="添加提供方进度">
          <li className="model-step is-active">
            <span className="model-step-dot">1</span>
            服务商与凭据
          </li>
          <li className="model-step">
            <span className="model-step-dot">2</span>
            选择模型
          </li>
        </ol>
      </header>
      <section className="model-config-panel">
        <div className="model-pane-hero">
          <span className="model-avatar">{provider.mark}</span>
          <div className="copy">
            <h2>{provider.name}</h2>
            <p>
              {variant.label} · {provider.domain}
            </p>
          </div>
          <button className="model-text-btn" type="button" onClick={onBack}>
            更换服务商
          </button>
        </div>
        <div className="model-form model-form-grid">
          <div className="model-field">
            <div className="model-field-head">
              <label htmlFor="model-connection-name">连接名称</label>
            </div>
            <input
              id="model-connection-name"
              className="settings-field-input"
              value={draft.name}
              placeholder={provider.name}
              autoComplete="off"
              onChange={(event) => onChange({ name: event.target.value })}
            />
          </div>
          <div className="model-field">
            <div className="model-field-head">
              <label htmlFor="model-connection-endpoint">API 地址</label>
              {draft.endpointUrl !== variant.endpoint ? (
                <button
                  className="model-field-link"
                  type="button"
                  onClick={() => onChange({ endpointUrl: variant.endpoint })}
                >
                  恢复推荐地址
                </button>
              ) : null}
            </div>
            <input
              id="model-connection-endpoint"
              className="settings-field-input"
              value={draft.endpointUrl}
              placeholder="https://api.example.com/v1"
              autoComplete="off"
              spellCheck={false}
              onChange={(event) => onChange({ endpointUrl: event.target.value })}
            />
          </div>
          <div className="model-field">
            <div className="model-field-head">
              <label htmlFor="model-connection-auth">鉴权方式</label>
            </div>
            <select
              id="model-connection-auth"
              className="settings-field-input"
              value={draft.authType}
              onChange={(event) => onChange({ authType: event.target.value })}
            >
              <option value="auto">自动（按上游格式推断）</option>
              <option value="bearer">Bearer Token</option>
              <option value="x-api-key">x-api-key</option>
              <option value="api-key">供应商 API Key</option>
              <option value="none">无鉴权</option>
            </select>
          </div>
          <div className="model-field">
            <div className="model-field-head">
              <label htmlFor="model-connection-key">API 密钥</label>
            </div>
            <div className="model-input-shell">
              <input
                id="model-connection-key"
                className="settings-field-input"
                type={draft.revealKey ? "text" : "password"}
                value={draft.apiKey}
                placeholder="粘贴 API 密钥"
                autoComplete="off"
                onChange={(event) => onChange({ apiKey: event.target.value })}
              />
              <button
                className="model-input-action"
                type="button"
                aria-label={draft.revealKey ? "隐藏密钥" : "显示密钥"}
                onClick={() => onChange({ revealKey: !draft.revealKey })}
              >
                <Icon name={draft.revealKey ? "eye-off" : "eye"} size={14} />
              </button>
            </div>
          </div>
          <div className="model-field">
            <div className="model-field-head">
              <label htmlFor="model-connection-headers">额外请求头（JSON，可选）</label>
            </div>
            <textarea
              id="model-connection-headers"
              className="settings-field-input"
              rows={2}
              value={draft.extraHeaders}
              placeholder='{"x-opencode-session":"session-id"}'
              spellCheck={false}
              onChange={(event) => onChange({ extraHeaders: event.target.value })}
            />
          </div>
        </div>
        {error ? (
          <p className="model-field-error" role="alert">
            {error}
          </p>
        ) : null}
        <div className="model-pane-footer">
          <div className="actions">
            <button className="btn ghost" type="button" onClick={onBack}>
              取消
            </button>
            <button
              className="btn primary"
              type="button"
              disabled={busy}
              onClick={onNext}
            >
              选择模型
            </button>
          </div>
        </div>
      </section>
    </div>
  );
}
