import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type FocusEvent as ReactFocusEvent,
  type KeyboardEvent as ReactKeyboardEvent,
} from "react";
import type {
  SettingsFeature,
  SettingsFeatureStatus,
  SettingsSnapshot,
  WorkbenchClient,
} from "../workbench/client";
import { toastMessageForError, WorkbenchError } from "../workbench/errors";
import {
  AVAILABLE_SETTINGS_CATEGORIES,
  getSettingsCategory,
  type SettingsCategory,
} from "../app/navigation";
import { trapFocusInContainer } from "../app/focus";
import { Icon } from "./Icons";

interface SettingsPaneProps {
  id?: string;
  visible?: boolean;
  trapFocus?: boolean;
  selectedCategory: SettingsCategory;
  onSelectCategory: (category: SettingsCategory) => void;
  onReturn: () => void;
  onClose?: () => void;
}

const SETTINGS_GROUPS = ["工作空间", "能力", "治理"] as const;

export function SettingsPane({
  id = "settings-pane",
  visible = true,
  trapFocus = false,
  selectedCategory,
  onSelectCategory,
  onReturn,
  onClose,
}: SettingsPaneProps) {
  const paneRef = useRef<HTMLElement>(null);
  const groups = SETTINGS_GROUPS.map((group) => ({
    group,
    categories: AVAILABLE_SETTINGS_CATEGORIES.filter((item) => item.group === group),
  })).filter((entry) => entry.categories.length > 0);

  useEffect(() => {
    if (!visible || !trapFocus) {
      return;
    }
    const target =
      paneRef.current?.querySelector<HTMLElement>(".pane-close") ?? paneRef.current;
    target?.focus();
  }, [visible, trapFocus]);

  const handleKeyDown = (event: ReactKeyboardEvent<HTMLElement>) => {
    if (trapFocus) {
      trapFocusInContainer(event, paneRef.current);
    }
  };

  return (
    <aside
      ref={paneRef}
      id={id}
      className="side-pane settings-pane"
      aria-label="设置分类"
      hidden={!visible}
      tabIndex={-1}
      onKeyDown={handleKeyDown}
    >
      <header className="side-pane-header">
        <div>
          <div className="side-pane-kicker">管理</div>
          <h2 className="side-pane-title">设置</h2>
        </div>
        {onClose && (
          <button
            className="icon-button pane-close"
            type="button"
            aria-label="关闭设置分类栏"
            onClick={onClose}
          >
            <Icon name="close" size={15} />
          </button>
        )}
      </header>

      <button className="settings-return" type="button" onClick={onReturn}>
        <Icon name="arrow-left" size={14} />
        <span>返回工作台</span>
      </button>

      <nav className="settings-nav" aria-label="设置分类导航">
        {groups.map(({ group, categories }) => (
          <div key={group} className="settings-group">
            {groups.length > 1 && <div className="settings-group-label">{group}</div>}
            <ul className="settings-nav-list">
              {categories.map((category) => {
                const current = selectedCategory === category.id;
                return (
                  <li key={category.id}>
                    <button
                      className={`settings-nav-item${current ? " is-current" : ""}`}
                      type="button"
                      aria-current={current ? "page" : undefined}
                      onClick={() => onSelectCategory(category.id)}
                    >
                      <Icon name={category.icon} size={15} />
                      <span>{category.label}</span>
                    </button>
                  </li>
                );
              })}
            </ul>
          </div>
        ))}
      </nav>
    </aside>
  );
}

interface SettingsContentProps {
  category: SettingsCategory;
  client: WorkbenchClient;
  notify: (message: string) => void;
}

function settingsErrorMessage(error: unknown): string {
  if (error instanceof WorkbenchError) {
    if (error.code === "validation_failed" && error.message) {
      return error.message;
    }
  }
  return toastMessageForError(error);
}

function featureStatusLabel(status: SettingsFeatureStatus): string {
  switch (status) {
    case "running":
      return "运行中";
    case "error":
      return "启动失败";
    default:
      return "未运行";
  }
}

function FeatureSwitch({
  checked,
  disabled,
  label,
  onChange,
}: {
  checked: boolean;
  disabled: boolean;
  label: string;
  onChange: (checked: boolean) => void;
}) {
  return (
    <button
      className={`settings-switch${checked ? " is-on" : ""}`}
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={label}
      disabled={disabled}
      onClick={() => onChange(!checked)}
    >
      <span className="settings-switch-thumb" aria-hidden="true" />
    </button>
  );
}

function selectAll(event: ReactFocusEvent<HTMLInputElement>) {
  event.currentTarget.select();
}

interface FeatureRowProps {
  feature: SettingsFeature;
  pending: boolean;
  rotating: boolean;
  confirmingReset: boolean;
  onToggle: (feature: SettingsFeature) => void;
  onCopy: (feature: SettingsFeature) => void;
  onRequestReset: (feature: SettingsFeature) => void;
  onConfirmReset: (feature: SettingsFeature) => void;
  onCancelReset: () => void;
}

function FeatureRow({
  feature,
  pending,
  rotating,
  confirmingReset,
  onToggle,
  onCopy,
  onRequestReset,
  onConfirmReset,
  onCancelReset,
}: FeatureRowProps) {
  const keyInputId = `settings-api-key-${feature.id}`;
  return (
    <article className="settings-feature" data-feature-id={feature.id}>
      <div className="settings-feature-row">
        <div className="settings-feature-copy">
          <div className="settings-feature-title-row">
            <h2>{feature.title}</h2>
            {feature.enabled && (
              <span className={`settings-status is-${feature.status}`}>
                {featureStatusLabel(feature.status)}
              </span>
            )}
          </div>
          <p>{feature.description}</p>
        </div>
        <FeatureSwitch
          checked={feature.enabled}
          disabled={pending || rotating}
          label={`${feature.title}开关`}
          onChange={() => onToggle(feature)}
        />
      </div>

      {feature.error && (
        <p className="settings-feature-error" role="alert">
          {feature.error}
        </p>
      )}

      {(feature.endpoint || (feature.can_rotate_key && feature.api_key)) && (
        <div className="settings-feature-details">
          {feature.endpoint && (
            <div className="settings-field">
              <label htmlFor={`settings-endpoint-${feature.id}`}>服务地址</label>
              <input
                id={`settings-endpoint-${feature.id}`}
                className="settings-field-input"
                type="text"
                readOnly
                spellCheck={false}
                value={feature.endpoint}
                onFocus={selectAll}
              />
            </div>
          )}

          {feature.can_rotate_key && feature.api_key && (
            <div className="settings-field">
              <label htmlFor={keyInputId}>API Key</label>
              <div className="settings-key-control">
                <input
                  id={keyInputId}
                  className="settings-field-input settings-key-input"
                  type="text"
                  readOnly
                  spellCheck={false}
                  autoComplete="off"
                  value={feature.api_key}
                  onFocus={selectAll}
                />
                <button
                  className="settings-button"
                  type="button"
                  onClick={() => onCopy(feature)}
                >
                  复制
                </button>
              </div>
            </div>
          )}

          {feature.can_rotate_key && feature.api_key && (
            confirmingReset ? (
              <div className="settings-confirm" role="alert">
                <p>重置后当前 Key 立即失效，客户端需要同步更新。</p>
                <div className="settings-confirm-actions">
                  <button
                    className="settings-button settings-button-danger"
                    type="button"
                    disabled={pending || rotating}
                    onClick={() => onConfirmReset(feature)}
                  >
                    {rotating ? "正在重置…" : "确认重置"}
                  </button>
                  <button
                    className="settings-button"
                    type="button"
                    disabled={rotating}
                    onClick={onCancelReset}
                  >
                    取消
                  </button>
                </div>
              </div>
            ) : (
              <div className="settings-reset-row">
                <span>客户端通过 X-API-Key 请求头使用此 Key。</span>
                <button
                  className="settings-button settings-button-danger-ghost"
                  type="button"
                  disabled={pending || rotating}
                  onClick={() => onRequestReset(feature)}
                >
                  重置 Key
                </button>
              </div>
            )
          )}
        </div>
      )}
    </article>
  );
}

function GeneralSettings({
  client,
  notify,
}: {
  client: WorkbenchClient;
  notify: (message: string) => void;
}) {
  const mountedRef = useRef(true);
  const requestSequenceRef = useRef(0);
  const [snapshot, setSnapshot] = useState<SettingsSnapshot | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [pendingFeature, setPendingFeature] = useState<string | null>(null);
  const [rotatingFeature, setRotatingFeature] = useState<string | null>(null);
  const [confirmingReset, setConfirmingReset] = useState<string | null>(null);

  const load = useCallback(async () => {
    const sequence = ++requestSequenceRef.current;
    try {
      const next = await client.settings();
      if (!mountedRef.current || sequence !== requestSequenceRef.current) {
        return;
      }
      setSnapshot(next);
      setLoadError(null);
    } catch (error) {
      if (!mountedRef.current || sequence !== requestSequenceRef.current) {
        return;
      }
      setLoadError(settingsErrorMessage(error));
    } finally {
      if (mountedRef.current && sequence === requestSequenceRef.current) {
        setLoading(false);
      }
    }
  }, [client]);

  useEffect(() => {
    mountedRef.current = true;
    void Promise.resolve().then(load);
    return () => {
      mountedRef.current = false;
      requestSequenceRef.current += 1;
    };
  }, [load]);

  const toggleFeature = useCallback(
    async (feature: SettingsFeature) => {
      const enabled = !feature.enabled;
      setPendingFeature(feature.id);
      setConfirmingReset(null);
      try {
        await client.setFeatureEnabled({ feature_id: feature.id, enabled });
        await load();
        notify(enabled ? `${feature.title}已开启` : `${feature.title}已关闭`);
      } catch (error) {
        notify(settingsErrorMessage(error));
        await load();
      } finally {
        setPendingFeature(null);
      }
    },
    [client, load, notify],
  );

  const copyFeatureKey = useCallback(
    async (feature: SettingsFeature) => {
      if (!feature.api_key) {
        return;
      }
      try {
        await client.copyText(feature.api_key);
        notify("API Key 已复制");
      } catch {
        notify("复制失败，请选中输入框内容手动复制");
      }
    },
    [client, notify],
  );

  const confirmReset = useCallback(
    async (feature: SettingsFeature) => {
      setRotatingFeature(feature.id);
      setConfirmingReset(null);
      try {
        await client.rotateFeatureKey({ feature_id: feature.id });
        await load();
        notify("API Key 已重置，请更新客户端配置");
      } catch (error) {
        notify(settingsErrorMessage(error));
        await load();
      } finally {
        setRotatingFeature(null);
      }
    },
    [client, load, notify],
  );

  if (loading && !snapshot) {
    return (
      <div className="settings-stack">
        <section className="settings-panel">
          <div className="settings-panel-message">正在读取设置…</div>
        </section>
      </div>
    );
  }

  if (loadError && !snapshot) {
    return (
      <div className="settings-stack">
        <section className="settings-panel settings-panel-message" role="alert">
          <span>{loadError}</span>
          <button className="settings-button" type="button" onClick={() => void load()}>
            重试
          </button>
        </section>
      </div>
    );
  }

  return (
    <div className="settings-stack">
      <section className="settings-panel">
        <div className="settings-row">
          <div className="settings-row-copy">
            <h2>外观</h2>
            <p>界面颜色自动跟随系统浅色或深色外观。</p>
          </div>
          <span className="settings-value">跟随系统</span>
        </div>
      </section>

      <section className="settings-panel" aria-label="本地功能">
        {snapshot?.features.length ? (
          snapshot.features.map((feature) => (
            <FeatureRow
              key={feature.id}
              feature={feature}
              pending={pendingFeature === feature.id}
              rotating={rotatingFeature === feature.id}
              confirmingReset={confirmingReset === feature.id}
              onToggle={(current) => void toggleFeature(current)}
              onCopy={(current) => void copyFeatureKey(current)}
              onRequestReset={(current) => setConfirmingReset(current.id)}
              onConfirmReset={(current) => void confirmReset(current)}
              onCancelReset={() => setConfirmingReset(null)}
            />
          ))
        ) : (
          <div className="settings-panel-message">当前没有可配置的本地功能</div>
        )}
        {loadError && snapshot && (
          <div className="settings-inline-error" role="alert">
            <span>{loadError}</span>
            <button className="settings-button" type="button" onClick={() => void load()}>
              重试
            </button>
          </div>
        )}
      </section>
    </div>
  );
}

export function SettingsContent({ category, client, notify }: SettingsContentProps) {
  if (category !== "general") {
    return null;
  }
  const meta = getSettingsCategory(category);
  return (
    <section className="view-page settings-view" aria-labelledby="view-title">
      <header className="view-header">
        <p className="view-eyebrow">设置</p>
        <h1 id="view-title">{meta.label}</h1>
        <p className="view-description">外观与本地功能开关。</p>
      </header>
      <GeneralSettings client={client} notify={notify} />
    </section>
  );
}
