import type { IconName } from "../components/Icons";

export const WORKBENCH_VIEWS = [
  {
    id: "console",
    label: "主控台",
    description: "工作台总览与本地连接状态",
    icon: "console",
    available: false,
  },
  {
    id: "todos",
    label: "待办",
    description: "管理需要完成和验收的事项",
    icon: "todo",
    available: true,
  },
  {
    id: "translate",
    label: "翻译",
    description: "高频词查本地词表，整句由模型翻译",
    icon: "translate",
    available: true,
  },
  {
    id: "conversation",
    label: "对话",
    description: "项目会话与上下文",
    icon: "conversation",
    available: false,
  },
  {
    id: "knowledge",
    label: "资料库",
    description: "导入文档、检索与引用",
    icon: "knowledge",
    available: false,
  },
  {
    id: "routines",
    label: "例程",
    description: "按计划运行的本地任务",
    icon: "routine",
    available: false,
  },
] as const satisfies ReadonlyArray<{
  id: string;
  label: string;
  description: string;
  icon: IconName;
  available: boolean;
}>;

export type WorkbenchView = (typeof WORKBENCH_VIEWS)[number]["id"];
export type WorkbenchViewMeta = (typeof WORKBENCH_VIEWS)[number];

export const AVAILABLE_WORKBENCH_VIEWS = WORKBENCH_VIEWS.filter(
  (view) => view.available,
);

export const SETTINGS_CATEGORIES = [
  {
    id: "general",
    label: "常规",
    group: "本地",
    icon: "settings",
    description: "外观与本地功能开关",
    available: true,
  },
  {
    id: "models",
    label: "模型",
    group: "本地",
    icon: "cpu",
    description: "模型连接、可用模型与用途槽位",
    available: true,
  },
  {
    id: "portal",
    label: "Portal",
    group: "能力",
    icon: "globe",
    description: "发布 Agent、门户链接与外部提问",
    available: true,
  },
  {
    id: "skills",
    label: "技能与工具",
    group: "能力",
    icon: "bolt",
    description: "技能启用与工具配置将在后续版本接入。",
    available: false,
  },
  {
    id: "connectors",
    label: "MCP 与连接器",
    group: "能力",
    icon: "link",
    description: "MCP、平台连接器与 Webhook 配置将在后续版本接入。",
    available: false,
  },
  {
    id: "usage",
    label: "用量与预算",
    group: "能力",
    icon: "chart",
    description: "模型用量与预算控制将在后续版本接入。",
    available: false,
  },
  {
    id: "security",
    label: "访问与安全",
    group: "治理",
    icon: "shield",
    description: "用户、角色、审批与访问边界配置将在后续版本接入。",
    available: false,
  },
  {
    id: "data",
    label: "数据与备份",
    group: "治理",
    icon: "database",
    description: "本地存储、备份与恢复设置将在后续版本接入。",
    available: false,
  },
  {
    id: "about",
    label: "关于",
    group: "应用",
    icon: "info",
    description: "版本、项目与许可信息",
    available: true,
  },
] as const satisfies ReadonlyArray<{
  id: string;
  label: string;
  group: "本地" | "能力" | "治理" | "应用";
  icon: IconName;
  description: string;
  available: boolean;
}>;

export type SettingsCategory = (typeof SETTINGS_CATEGORIES)[number]["id"];
export type SettingsCategoryMeta = (typeof SETTINGS_CATEGORIES)[number];

export const AVAILABLE_SETTINGS_CATEGORIES = SETTINGS_CATEGORIES.filter(
  (category) => category.available,
);

export function isSettingsCategoryVisible(
  category: SettingsCategoryMeta,
): boolean {
  return category.available;
}

export function visibleSettingsCategories(): SettingsCategoryMeta[] {
  return SETTINGS_CATEGORIES.filter(isSettingsCategoryVisible);
}

function firstAvailable<T>(items: readonly T[], label: string): T {
  const first = items[0];
  if (!first) {
    throw new Error(`at least one ${label} must be available`);
  }
  return first;
}

export const DEFAULT_WORKBENCH_VIEW_ID: WorkbenchView = firstAvailable(
  AVAILABLE_WORKBENCH_VIEWS,
  "workbench view",
).id;

export const DEFAULT_SETTINGS_CATEGORY_ID: SettingsCategory = firstAvailable(
  AVAILABLE_SETTINGS_CATEGORIES,
  "settings category",
).id;

export function isWorkbenchView(value: unknown): value is WorkbenchView {
  return typeof value === "string" && WORKBENCH_VIEWS.some((item) => item.id === value);
}

export function isAvailableWorkbenchView(value: unknown): value is WorkbenchView {
  return (
    typeof value === "string" &&
    AVAILABLE_WORKBENCH_VIEWS.some((item) => item.id === value)
  );
}

export function isSettingsCategory(value: unknown): value is SettingsCategory {
  return (
    typeof value === "string" &&
    SETTINGS_CATEGORIES.some((item) => item.id === value)
  );
}

export function isAvailableSettingsCategory(
  value: unknown,
): value is SettingsCategory {
  return (
    typeof value === "string" &&
    visibleSettingsCategories().some((item) => item.id === value)
  );
}

export function getWorkbenchView(id: WorkbenchView): WorkbenchViewMeta {
  return (
    AVAILABLE_WORKBENCH_VIEWS.find((item) => item.id === id) ??
    firstAvailable(AVAILABLE_WORKBENCH_VIEWS, "workbench view")
  );
}

export function getSettingsCategory(id: SettingsCategory): SettingsCategoryMeta {
  const visible = visibleSettingsCategories();
  return (
    visible.find((item) => item.id === id) ??
    firstAvailable(visible.length ? visible : AVAILABLE_SETTINGS_CATEGORIES, "settings category")
  );
}
