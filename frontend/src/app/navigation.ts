import type { IconName } from "../components/Icons";

export const WORKBENCH_VIEWS = [
  {
    id: "console",
    label: "主控台",
    description: "工作台总览与本地连接状态",
    icon: "console",
  },
  {
    id: "todos",
    label: "待办",
    description: "管理需要完成和验收的事项",
    icon: "todo",
  },
  {
    id: "conversation",
    label: "对话",
    description: "项目会话与上下文",
    icon: "conversation",
  },
  {
    id: "knowledge",
    label: "知识库",
    description: "导入文档、检索与引用",
    icon: "knowledge",
  },
  {
    id: "routines",
    label: "例程",
    description: "按计划运行的本地任务",
    icon: "routine",
  },
] as const satisfies ReadonlyArray<{
  id: string;
  label: string;
  description: string;
  icon: IconName;
}>;

export type WorkbenchView = (typeof WORKBENCH_VIEWS)[number]["id"];
export type WorkbenchViewMeta = (typeof WORKBENCH_VIEWS)[number];

export const SETTINGS_CATEGORIES = [
  {
    id: "general",
    label: "常规",
    group: "工作空间",
    icon: "settings",
    description: "应用默认行为、外观与本地工作空间信息",
  },
  {
    id: "models",
    label: "模型与路由",
    group: "工作空间",
    icon: "cpu",
    description: "模型提供方、路由与降级策略将在后续版本接入。",
  },
  {
    id: "skills",
    label: "技能与工具",
    group: "能力",
    icon: "bolt",
    description: "技能启用与工具配置将在后续版本接入。",
  },
  {
    id: "connectors",
    label: "MCP 与连接器",
    group: "能力",
    icon: "link",
    description: "MCP 服务、平台连接器与 Webhook 配置将在后续版本接入。",
  },
  {
    id: "usage",
    label: "用量与预算",
    group: "能力",
    icon: "chart",
    description: "模型用量与预算控制将在后续版本接入。",
  },
  {
    id: "security",
    label: "访问与安全",
    group: "治理",
    icon: "shield",
    description: "用户、角色、审批与访问边界配置将在后续版本接入。",
  },
  {
    id: "data",
    label: "数据与备份",
    group: "治理",
    icon: "database",
    description: "本地存储、备份与恢复设置将在后续版本接入。",
  },
] as const satisfies ReadonlyArray<{
  id: string;
  label: string;
  group: "工作空间" | "能力" | "治理";
  icon: IconName;
  description: string;
}>;

export type SettingsCategory = (typeof SETTINGS_CATEGORIES)[number]["id"];
export type SettingsCategoryMeta = (typeof SETTINGS_CATEGORIES)[number];

export function isWorkbenchView(value: unknown): value is WorkbenchView {
  return typeof value === "string" && WORKBENCH_VIEWS.some((item) => item.id === value);
}

export function isSettingsCategory(value: unknown): value is SettingsCategory {
  return typeof value === "string" && SETTINGS_CATEGORIES.some((item) => item.id === value);
}

export function getWorkbenchView(id: WorkbenchView): WorkbenchViewMeta {
  return WORKBENCH_VIEWS.find((item) => item.id === id) ?? WORKBENCH_VIEWS[0];
}

export function getSettingsCategory(id: SettingsCategory): SettingsCategoryMeta {
  return SETTINGS_CATEGORIES.find((item) => item.id === id) ?? SETTINGS_CATEGORIES[0];
}
