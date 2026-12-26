import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type FocusEvent as ReactFocusEvent,
  type KeyboardEvent as ReactKeyboardEvent,
} from "react";
import type { ThemeMode } from "../app/preferences";
import type {
  AppInfo,
  SettingsFeature,
  SettingsFeatureStatus,
  SettingsSnapshot,
  WorkbenchClient,
} from "../workbench/client";
import { toastMessageForError, WorkbenchError } from "../workbench/errors";
import {
  getSettingsCategory,
  visibleSettingsCategories,
  type SettingsCategory,
} from "../app/navigation";
import { ModelsSettingsView } from "../models/ModelsSettingsView";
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

const SETTINGS_GROUPS = ["工作空间", "能力", "治理", "应用"] as const;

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
    categories: visibleSettingsCategories().filter((item) => item.group === group),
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
  theme: ThemeMode;
  onThemeChange: (theme: ThemeMode) => void;
  developerMode?: boolean;
  onDeveloperModeChange?: (enabled: boolean) => void;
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

const THEME_OPTIONS: ReadonlyArray<{ value: ThemeMode; label: string }> = [
  { value: "system", label: "跟随系统" },
  { value: "light", label: "浅色" },
  { value: "dark", label: "深色" },
];

function ThemeSlider({
  value,
  onChange,
}: {
  value: ThemeMode;
  onChange: (theme: ThemeMode) => void;
}) {
  const optionRefs = useRef<Array<HTMLButtonElement | null>>([]);

  const moveSelection = (index: number, direction: number) => {
    const next = (index + direction + THEME_OPTIONS.length) % THEME_OPTIONS.length;
    const option = THEME_OPTIONS[next];
    if (!option) {
      return;
    }
    onChange(option.value);
    optionRefs.current[next]?.focus();
  };

  return (
    <div
      className="settings-theme-slider"
      data-theme-mode={value}
      role="radiogroup"
      aria-label="外观模式"
    >
      <span className="settings-theme-thumb" aria-hidden="true" />
      {THEME_OPTIONS.map((option, index) => {
        const checked = option.value === value;
        return (
          <button
            key={option.value}
            ref={(node) => {
              optionRefs.current[index] = node;
            }}
            type="button"
            role="radio"
            aria-checked={checked}
            tabIndex={checked ? 0 : -1}
            onClick={() => onChange(option.value)}
            onKeyDown={(event) => {
              if (event.key === "ArrowLeft" || event.key === "ArrowUp") {
                event.preventDefault();
                moveSelection(index, -1);
              } else if (event.key === "ArrowRight" || event.key === "ArrowDown") {
                event.preventDefault();
                moveSelection(index, 1);
              }
            }}
          >
            {option.label}
          </button>
        );
      })}
    </div>
  );
}

function selectAll(event: ReactFocusEvent<HTMLInputElement>) {
  event.currentTarget.select();
}

function featureSetupPrompt(feature: SettingsFeature): string {
  return [
    `请在当前 AI 客户端配置并连接 Flanker 的「${feature.title}」，连接后按服务端说明使用：`,
    "",
    "- Transport: Streamable HTTP",
    `- URL: ${feature.endpoint ?? ""}`,
    `- Header: X-API-Key: ${feature.api_key ?? ""}`,
  ].join("\n");
}

interface FeatureRowProps {
  feature: SettingsFeature;
  pending: boolean;
  rotating: boolean;
  confirmingReset: boolean;
  keyVisible: boolean;
  onToggle: (feature: SettingsFeature) => void;
  onToggleKeyVisibility: () => void;
  onCopyEndpoint: (feature: SettingsFeature) => void;
  onCopyKey: (feature: SettingsFeature) => void;
  onCopyPrompt: (feature: SettingsFeature) => void;
  onRequestReset: (feature: SettingsFeature) => void;
  onConfirmReset: (feature: SettingsFeature) => void;
  onCancelReset: () => void;
}

function FeatureRow({
  feature,
  pending,
  rotating,
  confirmingReset,
  keyVisible,
  onToggle,
  onToggleKeyVisibility,
  onCopyEndpoint,
  onCopyKey,
  onCopyPrompt,
  onRequestReset,
  onConfirmReset,
  onCancelReset,
}: FeatureRowProps) {
  const endpointInputId = `settings-endpoint-${feature.id}`;
  const keyInputId = `settings-api-key-${feature.id}`;
  const showCredentials =
    feature.enabled && feature.can_rotate_key && Boolean(feature.api_key);
  const canCopyPrompt =
    showCredentials && feature.status === "running" && Boolean(feature.endpoint);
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

      {(feature.endpoint || showCredentials) && (
        <div className="settings-feature-details">
          {feature.endpoint && (
            <div className="settings-field">
              <label htmlFor={endpointInputId}>服务地址</label>
              <div className="settings-input-shell">
                <input
                  id={endpointInputId}
                  className="settings-field-input settings-input-with-action"
                  type="text"
                  readOnly
                  spellCheck={false}
                  value={feature.endpoint}
                  onFocus={selectAll}
                />
                <div className="settings-input-actions">
                  <button
                    className="settings-input-action"
                    type="button"
                    aria-label={`复制 ${feature.title}地址`}
                    title="复制服务地址"
                    onClick={() => onCopyEndpoint(feature)}
                  >
                    <Icon name="copy" size={14} />
                  </button>
                </div>
              </div>
            </div>
          )}

          {showCredentials && feature.api_key && (
            <>
              <div className="settings-field">
                <label htmlFor={keyInputId}>API Key</label>
                <div className="settings-input-shell settings-credential-shell">
                  <input
                    id={keyInputId}
                    className="settings-field-input settings-credential-input"
                    type={keyVisible ? "text" : "password"}
                    readOnly
                    autoComplete="off"
                    spellCheck={false}
                    value={feature.api_key}
                  />
                  <div className="settings-input-actions">
                    <button
                      className="settings-input-action"
                      type="button"
                      aria-label={`${keyVisible ? "隐藏" : "显示"} ${feature.title} API Key`}
                      title={keyVisible ? "隐藏 API Key" : "显示 API Key"}
                      aria-pressed={keyVisible}
                      onClick={onToggleKeyVisibility}
                    >
                      <Icon name={keyVisible ? "eye-off" : "eye"} size={15} />
                    </button>
                    <button
                      className="settings-input-action"
                      type="button"
                      aria-label={`复制 ${feature.title} API Key`}
                      title="复制 API Key"
                      onClick={() => onCopyKey(feature)}
                    >
                      <Icon name="copy" size={14} />
                    </button>
                    <button
                      className="settings-input-action is-danger"
                      type="button"
                      aria-label={`重置 ${feature.title} API Key`}
                      title="重置 API Key"
                      disabled={pending || rotating || confirmingReset}
                      onClick={() => onRequestReset(feature)}
                    >
                      <Icon name="refresh" size={14} />
                    </button>
                  </div>
                </div>
                <span className="settings-field-hint">客户端通过 X-API-Key 请求头使用此 Key。</span>
              </div>

              <div className="settings-credential-row">
                <span>复制接入提示词，可直接交给 AI 客户端完成配置。</span>
                <button
                  className="settings-button settings-button-primary"
                  type="button"
                  aria-label={`复制 ${feature.title}接入提示词`}
                  disabled={!canCopyPrompt}
                  onClick={() => onCopyPrompt(feature)}
                >
                  复制接入提示词
                </button>
              </div>

              {confirmingReset && (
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
              )}
            </>
          )}
        </div>
      )}
    </article>
  );
}

function GeneralSettings({
  client,
  notify,
  theme,
  onThemeChange,
  developerMode,
  onDeveloperModeChange,
}: {
  client: WorkbenchClient;
  notify: (message: string) => void;
  theme: ThemeMode;
  onThemeChange: (theme: ThemeMode) => void;
  developerMode?: boolean;
  onDeveloperModeChange?: (enabled: boolean) => void;
}) {
  const mountedRef = useRef(true);
  const requestSequenceRef = useRef(0);
  const [snapshot, setSnapshot] = useState<SettingsSnapshot | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [pendingFeature, setPendingFeature] = useState<string | null>(null);
  const [rotatingFeature, setRotatingFeature] = useState<string | null>(null);
  const [confirmingReset, setConfirmingReset] = useState<string | null>(null);
  const [revealedFeature, setRevealedFeature] = useState<string | null>(null);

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
      setRevealedFeature(null);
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

  const copyFeatureEndpoint = useCallback(
    async (feature: SettingsFeature) => {
      if (!feature.endpoint) {
        return;
      }
      try {
        await client.copyText(feature.endpoint);
        notify("服务地址已复制");
      } catch {
        notify("复制失败，请选中输入框内容手动复制");
      }
    },
    [client, notify],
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

  const copyFeaturePrompt = useCallback(
    async (feature: SettingsFeature) => {
      if (!feature.endpoint || !feature.api_key) {
        return;
      }
      try {
        await client.copyText(featureSetupPrompt(feature));
        notify("接入提示词已复制");
      } catch {
        notify("复制失败，请稍后重试");
      }
    },
    [client, notify],
  );

  const confirmReset = useCallback(
    async (feature: SettingsFeature) => {
      setRotatingFeature(feature.id);
      setConfirmingReset(null);
      setRevealedFeature(null);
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
        <div className="settings-row settings-appearance-row">
          <div className="settings-row-copy">
            <h2>外观</h2>
            <p>选择跟随系统、浅色或深色外观。</p>
          </div>
          <ThemeSlider value={theme} onChange={onThemeChange} />
        </div>
        {onDeveloperModeChange ? (
          <div className="settings-row">
            <div className="settings-row-copy">
              <h2>开发者模式</h2>
              <p>显示尚未发布的设置页面，例如模型配置。</p>
            </div>
            <FeatureSwitch
              checked={Boolean(developerMode)}
              disabled={false}
              label="开发者模式开关"
              onChange={(checked) => onDeveloperModeChange(checked)}
            />
          </div>
        ) : null}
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
              keyVisible={revealedFeature === feature.id}
              onToggle={(current) => void toggleFeature(current)}
              onToggleKeyVisibility={() =>
                setRevealedFeature((current) => (current === feature.id ? null : feature.id))
              }
              onCopyEndpoint={(current) => void copyFeatureEndpoint(current)}
              onCopyKey={(current) => void copyFeatureKey(current)}
              onCopyPrompt={(current) => void copyFeaturePrompt(current)}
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

const ABOUT_LINKS = [
  {
    id: "repository",
    title: "项目主页",
    description: "查看 Flanker 源码、版本记录与使用说明。",
    url: "https://github.com/HouByte/flanker",
  },
  {
    id: "license",
    title: "开源许可",
    description: "Flanker 使用 MIT License 开源。",
    url: "https://github.com/HouByte/flanker/blob/main/LICENSE",
  },
  {
    id: "notices",
    title: "第三方声明",
    description: "内置运行时、技能与依赖的许可说明。",
    url: "https://github.com/HouByte/flanker/blob/main/THIRD_PARTY_NOTICES.md",
  },
] as const;

function AboutSettings({
  client,
  notify,
}: {
  client: WorkbenchClient;
  notify: (message: string) => void;
}) {
  const [info, setInfo] = useState<AppInfo | null>(null);
  const [infoState, setInfoState] = useState<"loading" | "ready" | "error">("loading");

  useEffect(() => {
    let active = true;
    client.info().then(
      (next) => {
        if (!active) {
          return;
        }
        setInfo(next);
        setInfoState("ready");
      },
      () => {
        if (active) {
          setInfoState("error");
        }
      },
    );
    return () => {
      active = false;
    };
  }, [client]);

  const versionLabel = info
    ? `版本 ${info.version}`
    : infoState === "error"
      ? "版本信息不可用"
      : "正在读取版本…";

  const openLink = useCallback(
    async (url: string) => {
      try {
        await client.openExternalURL(url);
      } catch {
        notify("无法打开外部链接");
      }
    },
    [client, notify],
  );

  return (
    <div className="settings-stack">
      <section className="settings-panel about-hero" aria-labelledby="about-product-name">
        <div className="about-mark" aria-hidden="true">
          F
        </div>
        <div className="about-identity">
          <div className="about-name-row">
            <h2 id="about-product-name">{info?.name ?? "Flanker"}</h2>
            <span className="about-version" aria-live="polite">
              {versionLabel}
            </span>
          </div>
          <p>围绕任务、知识与执行构建的个人工作台。</p>
        </div>
      </section>

      <section className="settings-panel" aria-label="应用信息">
        <dl className="about-facts">
          <div className="about-fact">
            <dt>应用版本</dt>
            <dd>{info?.version ?? "—"}</dd>
          </div>
          <div className="about-fact">
            <dt>开源许可</dt>
            <dd>MIT License</dd>
          </div>
          <div className="about-fact">
            <dt>版权</dt>
            <dd>Copyright © 2026 HouByte</dd>
          </div>
        </dl>
      </section>

      <section className="settings-panel about-links" aria-label="项目与许可">
        {ABOUT_LINKS.map((link) => (
          <div className="about-link-row" key={link.id}>
            <div className="about-link-copy">
              <h2>{link.title}</h2>
              <p>{link.description}</p>
            </div>
            <button
              className="settings-button about-link-button"
              type="button"
              aria-label={`打开${link.title}`}
              onClick={() => void openLink(link.url)}
            >
              <span>打开</span>
              <Icon name="arrow-up-right" size={13} />
            </button>
          </div>
        ))}
      </section>
    </div>
  );
}

export function SettingsContent({
  category,
  client,
  notify,
  theme,
  onThemeChange,
  developerMode,
  onDeveloperModeChange,
}: SettingsContentProps) {
  if (category !== "general" && category !== "about" && category !== "models") {
    return null;
  }
  const meta = getSettingsCategory(category);
  return (
    <section className="view-page settings-view" aria-labelledby="view-title">
      <header className="view-header">
        <p className="view-eyebrow">设置</p>
        <h1 id="view-title">{meta.label}</h1>
        <p className="view-description">{meta.description}。</p>
      </header>
      {category === "general" ? (
        <GeneralSettings
          client={client}
          notify={notify}
          theme={theme}
          onThemeChange={onThemeChange}
          developerMode={developerMode}
          onDeveloperModeChange={onDeveloperModeChange}
        />
      ) : category === "models" ? (
        <ModelsSettingsView client={client} notify={notify} />
      ) : (
        <AboutSettings client={client} notify={notify} />
      )}
    </section>
  );
}
