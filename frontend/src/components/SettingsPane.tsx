import { useEffect, useRef, type KeyboardEvent as ReactKeyboardEvent } from "react";
import type { ConnectionState, Session } from "../workbench/client";
import {
  AVAILABLE_SETTINGS_CATEGORIES,
  getSettingsCategory,
  type SettingsCategory,
} from "../app/navigation";
import {
  connectionDescription,
  connectionLabel,
  connectionTone,
  roleLabel,
  workspaceStatusLabel,
} from "../app/format";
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
        {SETTINGS_GROUPS.map((group) => {
          const categories = AVAILABLE_SETTINGS_CATEGORIES.filter(
            (item) => item.group === group,
          );
          if (categories.length === 0) {
            return null;
          }
          return (
            <div key={group} className="settings-group">
              <div className="settings-group-label">{group}</div>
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
          );
        })}
      </nav>
    </aside>
  );
}

interface SettingsContentProps {
  category: SettingsCategory;
  session: Session | null;
  connection: ConnectionState;
}

function PropertyRow({
  label,
  value,
  stacked = false,
}: {
  label: string;
  value: string;
  stacked?: boolean;
}) {
  return (
    <div className={`property-row${stacked ? " is-stacked" : ""}`}>
      <dt>{label}</dt>
      <dd>{value}</dd>
    </div>
  );
}

function GeneralSettings({
  session,
  connection,
}: {
  session: Session | null;
  connection: ConnectionState;
}) {
  const workspace = session?.workspace;
  const user = session?.user;
  return (
    <div className="settings-card-grid">
      <section className="panel-card">
        <div className="panel-card-heading">
          <Icon name="settings" size={16} />
          <h2>外观</h2>
        </div>
        <dl className="property-list">
          <PropertyRow label="外观：跟随系统" value="自动" />
        </dl>
        <p className="panel-card-note">
          界面颜色会自动跟随操作系统的浅色或深色外观；第一版不提供手动主题切换。
        </p>
      </section>

      <section className="panel-card">
        <div className="panel-card-heading">
          <Icon name="workspace" size={16} />
          <h2>当前工作空间</h2>
        </div>
        <dl className="property-list">
          <PropertyRow label="名称" value={workspace?.name ?? "尚未读取"} />
          <PropertyRow label="标识" value={workspace?.slug ?? "尚未读取"} />
          <PropertyRow label="时区" value={workspace?.default_timezone ?? "尚未读取"} />
          <PropertyRow
            label="状态"
            value={workspace ? workspaceStatusLabel(workspace.status) : "尚未读取"}
          />
        </dl>
      </section>

      <section className="panel-card">
        <div className="panel-card-heading">
          <Icon name="user" size={16} />
          <h2>当前账户</h2>
        </div>
        <dl className="property-list">
          <PropertyRow label="名称" value={user?.display_name ?? "尚未读取"} />
          <PropertyRow
            label="角色"
            value={session ? roleLabel(session.role) : "尚未读取"}
          />
          <PropertyRow label="语言" value={user?.locale ?? "尚未读取"} />
        </dl>
      </section>

      <section className="panel-card">
        <div className="panel-card-heading">
          <Icon name="link" size={16} />
          <h2>本地连接</h2>
        </div>
        <dl className="property-list">
          <PropertyRow label="状态" value={connectionLabel(connection)} />
          <PropertyRow
            label="说明"
            value={connectionDescription(connection)}
            stacked
          />
        </dl>
        <div className="connection-detail">
          <span
            className="status-dot"
            data-state={connectionTone(connection)}
            aria-hidden="true"
          />
          <span>所有读写都通过本地能力网关</span>
        </div>
      </section>
    </div>
  );
}

export function SettingsContent({
  category,
  session,
  connection,
}: SettingsContentProps) {
  const meta = getSettingsCategory(category);
  return (
    <section className="view-page settings-view" aria-labelledby="view-title">
      <header className="view-header">
        <p className="view-eyebrow">设置 · {meta.group}</p>
        <h1 id="view-title">{meta.label}</h1>
        <p className="view-description">{meta.description}</p>
      </header>

      {category === "general" ? (
        <GeneralSettings session={session} connection={connection} />
      ) : (
        <div className="empty-panel">
          <div className="empty-panel-icon">
            <Icon name={meta.icon} size={24} />
          </div>
          <h2>{meta.label}尚未开放</h2>
          <p>{meta.description}</p>
          <span>当前版本只提供交互骨架，不展示演示设置或可操作的假控件。</span>
        </div>
      )}
    </section>
  );
}
