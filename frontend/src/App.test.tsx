import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { App } from "./App";
import type { ConversationData } from "./app/conversation";
import { PREFERENCES_STORAGE_KEY } from "./app/preferences";
import type {
  ConnectionState,
  Session,
  WorkbenchClient,
} from "./workbench/client";
import { WorkbenchError } from "./workbench/errors";

const session: Session = {
  workspace: {
    id: "ws_studio",
    name: "Studio",
    slug: "studio",
    status: "active",
    default_timezone: "Asia/Shanghai",
  },
  user: {
    id: "user_lin",
    display_name: "Lin Chen",
    locale: "zh-CN",
    timezone: "Asia/Shanghai",
  },
  role: "owner",
  scopes: ["workspace.todo.read", "workspace.todo.write"],
};

const conversationFixture: ConversationData = {
  folders: [
    {
      id: "folder-alpha",
      name: "项目甲",
      conversations: [
        { id: "conv-1", title: "会话一", status: "idle" },
        { id: "conv-2", title: "会话二", status: "attention", meta: "待确认" },
      ],
    },
    {
      id: "folder-beta",
      name: "项目乙",
      conversations: [{ id: "conv-3", title: "会话三", status: "active" }],
    },
  ],
  recent: [{ id: "recent-1", title: "最近任务同步", status: "idle" }],
};

interface ClientOptions {
  sessionError?: Error;
}

function createClient(options: ClientOptions = {}) {
  const listeners = new Set<(state: ConnectionState) => void>();
  const sessionMock = options.sessionError
    ? vi.fn().mockRejectedValue(options.sessionError)
    : vi.fn().mockResolvedValue(session);
  const subscribeConnection = vi.fn((listener: (state: ConnectionState) => void) => {
    listeners.add(listener);
    return () => {
      listeners.delete(listener);
    };
  });
  const client = {
    connectionState: { status: "connecting" },
    session: sessionMock,
    subscribeConnection,
    subscribe: vi.fn(() => () => undefined),
    listTodos: vi.fn(async () => ({ items: [], next_cursor: null, has_more: false })),
    searchTags: vi.fn(async () => []),
    listTodoActivities: vi.fn(async () => []),
    getTodo: vi.fn(async () => {
      throw new WorkbenchError("not_found", "Todo not found");
    }),
  } as unknown as WorkbenchClient;

  return {
    client,
    emitConnection(state: ConnectionState) {
      act(() => {
        listeners.forEach((listener) => listener(state));
      });
    },
  };
}

function readStoredPreferences() {
  return JSON.parse(
    window.localStorage.getItem(PREFERENCES_STORAGE_KEY) ?? "{}",
  ) as Record<string, unknown>;
}

function installMatchMedia(width: number) {
  const original = window.matchMedia;
  const match = (query: string) => {
    const max = /max-width:\s*(\d+)px/.exec(query);
    if (max) {
      return width <= Number(max[1]);
    }
    const min = /min-width:\s*(\d+)px/.exec(query);
    if (min) {
      return width >= Number(min[1]);
    }
    return false;
  };
  Object.defineProperty(window, "matchMedia", {
    configurable: true,
    writable: true,
    value: vi.fn((query: string) => ({
      matches: match(query),
      media: query,
      onchange: null,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
      dispatchEvent: vi.fn(),
    })),
  });
  return () => {
    Object.defineProperty(window, "matchMedia", {
      configurable: true,
      writable: true,
      value: original,
    });
  };
}

describe("App workbench shell", () => {
  it("renders real session, account, workspace and connection updates", async () => {
    const { client, emitConnection } = createClient();
    render(<App client={client} />);

    expect(
      await screen.findByRole("button", { name: "账户与设置：Lin Chen" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("status", { name: "连接状态：已连接" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("heading", { level: 1, name: "主控台" })).toBeInTheDocument();
    expect(screen.getAllByText("Studio").length).toBeGreaterThan(0);
    expect(screen.getAllByText("Lin Chen").length).toBeGreaterThan(0);

    const rail = screen.getByRole("complementary", { name: "全局导航" });
    const railHeader = rail.querySelector(".rail-header");
    expect(railHeader?.firstElementChild).toHaveClass("rail-brand");
    expect(railHeader?.lastElementChild).toHaveClass("rail-collapse");

    emitConnection({ status: "reconnecting", attempt: 2 });

    expect(
      screen.getByRole("status", { name: "连接状态：正在重连" }),
    ).toBeInTheDocument();
    expect(screen.getByText(/第 2 次/)).toBeInTheDocument();
  });

  it("reports an unavailable local core honestly", async () => {
    const { client } = createClient({
      sessionError: new WorkbenchError("bridge_unavailable", "本地服务暂不可用"),
    });
    render(<App client={client} />);

    expect(
      await screen.findByRole("status", { name: "连接状态：已断开" }),
    ).toBeInTheDocument();
    expect(screen.getByText("本地服务暂不可用")).toBeInTheDocument();
    expect(screen.getByText("本地会话不可用")).toBeInTheDocument();
  });

  it("persists global rail collapse across remounts", async () => {
    const first = render(<App client={createClient().client} />);
    await screen.findByRole("button", { name: "账户与设置：Lin Chen" });

    fireEvent.click(screen.getByRole("button", { name: "收起全局导航" }));

    expect(screen.getByRole("button", { name: "展开全局导航" })).toHaveAttribute(
      "aria-expanded",
      "false",
    );
    expect(readStoredPreferences().navCollapsed).toBe(true);

    first.unmount();
    render(<App client={createClient().client} />);

    expect(screen.getByRole("button", { name: "展开全局导航" })).toHaveAttribute(
      "aria-expanded",
      "false",
    );
  });

  it("disables the rail collapse control while narrow without mutating desktop preference", async () => {
    const restoreMatchMedia = installMatchMedia(390);
    try {
      const first = render(<App client={createClient().client} />);
      await screen.findByRole("button", { name: "账户与设置：Lin Chen" });

      const forcedCollapse = screen.getByRole("button", {
        name: "窄屏下全局导航固定为图标栏",
      });
      expect(forcedCollapse).toBeDisabled();
      expect(forcedCollapse).toHaveAttribute("aria-expanded", "false");
      expect(readStoredPreferences().navCollapsed).toBe(false);

      fireEvent.click(forcedCollapse);
      expect(readStoredPreferences().navCollapsed).toBe(false);

      first.unmount();
      restoreMatchMedia();
      render(<App client={createClient().client} />);
      expect(screen.getByRole("button", { name: "收起全局导航" })).toBeEnabled();
    } finally {
      restoreMatchMedia();
    }
  });

  it("keeps conversation and settings pane collapse independent and preserves fixture selection", async () => {
    render(
      <App client={createClient().client} conversationData={conversationFixture} />,
    );
    await screen.findByRole("button", { name: "账户与设置：Lin Chen" });

    fireEvent.click(screen.getByRole("button", { name: "对话" }));
    const conversationPane = document.getElementById("conversation-pane");
    expect(conversationPane).not.toBeNull();
    expect(conversationPane).not.toHaveAttribute("hidden");
    expect(screen.getByText("Studio / 对话")).toBeInTheDocument();

    const projectA = screen.getByRole("button", { name: /项目甲/ });
    const projectB = screen.getByRole("button", { name: /项目乙/ });
    const recentToggle = screen.getByRole("button", { name: /最近会话/ });
    expect(projectA).toHaveAttribute("aria-expanded", "true");
    expect(projectB).toHaveAttribute("aria-expanded", "false");
    expect(recentToggle).toHaveAttribute("aria-expanded", "false");
    expect(screen.getByRole("img", { name: "项目状态：待确认" })).toBeInTheDocument();
    expect(screen.getByRole("img", { name: "项目状态：进行中" })).toBeInTheDocument();
    expect(screen.getByRole("img", { name: "最近会话状态：空闲" })).toBeInTheDocument();

    fireEvent.click(recentToggle);
    expect(projectA).toHaveAttribute("aria-expanded", "false");
    expect(projectB).toHaveAttribute("aria-expanded", "false");
    expect(recentToggle).toHaveAttribute("aria-expanded", "true");
    expect(
      [projectA, projectB, recentToggle].filter(
        (button) => button.getAttribute("aria-expanded") === "true",
      ),
    ).toHaveLength(1);
    expect(screen.getByRole("button", { name: "最近任务同步" })).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "最近任务同步" }));
    expect(screen.getByRole("button", { name: "最近任务同步" })).toHaveAttribute(
      "aria-current",
      "page",
    );
    expect(screen.getByText("最近会话 / 最近任务同步")).toBeInTheDocument();

    fireEvent.click(projectB);
    expect(projectA).toHaveAttribute("aria-expanded", "false");
    expect(projectB).toHaveAttribute("aria-expanded", "true");
    expect(recentToggle).toHaveAttribute("aria-expanded", "false");
    expect(
      [projectA, projectB, recentToggle].filter(
        (button) => button.getAttribute("aria-expanded") === "true",
      ),
    ).toHaveLength(1);

    fireEvent.click(screen.getByRole("button", { name: "会话三" }));
    expect(screen.getByRole("button", { name: "会话三" })).toHaveAttribute(
      "aria-current",
      "page",
    );
    expect(screen.getByText("项目乙 / 会话三")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "收起项目与会话栏" }));
    expect(conversationPane).toHaveAttribute("hidden");
    expect(readStoredPreferences().conversationCollapsed).toBe(true);

    fireEvent.keyDown(window, { key: ",", metaKey: true });
    const settingsPane = document.getElementById("settings-pane");
    expect(settingsPane).not.toBeNull();
    expect(settingsPane).not.toHaveAttribute("hidden");
    expect(conversationPane).toHaveAttribute("hidden");
    expect(readStoredPreferences().conversationCollapsed).toBe(true);
    expect(readStoredPreferences().settingsCollapsed).toBe(false);

    fireEvent.click(screen.getByRole("button", { name: "模型与路由" }));
    expect(
      screen.getByRole("heading", { level: 1, name: "模型与路由" }),
    ).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "收起设置分类栏" }));
    expect(settingsPane).toHaveAttribute("hidden");
    expect(readStoredPreferences().settingsCollapsed).toBe(true);
    expect(readStoredPreferences().conversationCollapsed).toBe(true);

    fireEvent.click(screen.getByRole("button", { name: "返回工作台" }));
    expect(document.getElementById("settings-pane")).toBeNull();
    expect(screen.getByRole("heading", { level: 1, name: "对话" })).toBeInTheDocument();
    expect(conversationPane).toHaveAttribute("hidden");

    fireEvent.click(screen.getByRole("button", { name: "展开项目与会话栏" }));
    expect(conversationPane).not.toHaveAttribute("hidden");
    expect(screen.getByRole("button", { name: /项目乙/ })).toHaveAttribute(
      "aria-expanded",
      "true",
    );
    expect(screen.getByRole("button", { name: "会话三" })).toHaveAttribute(
      "aria-current",
      "page",
    );
  });

  it("opens and closes the account menu with outside click, Escape and help feedback", async () => {
    render(<App client={createClient().client} />);
    const trigger = await screen.findByRole("button", {
      name: "账户与设置：Lin Chen",
    });

    fireEvent.click(trigger);
    let menu = screen.getByRole("menu", { name: "账户菜单" });
    expect(within(menu).getByText("所有者 · Studio")).toBeInTheDocument();
    expect(within(menu).getByText(/Studio · studio/)).toBeInTheDocument();

    fireEvent.mouseDown(document.body);
    expect(screen.queryByRole("menu", { name: "账户菜单" })).not.toBeInTheDocument();

    fireEvent.click(trigger);
    menu = screen.getByRole("menu", { name: "账户菜单" });
    const outsideButton = screen.getByRole("button", { name: "对话" });
    act(() => {
      outsideButton.focus();
    });
    expect(screen.queryByRole("menu", { name: "账户菜单" })).not.toBeInTheDocument();
    expect(trigger).toHaveAttribute("aria-expanded", "false");

    fireEvent.click(trigger);
    menu = screen.getByRole("menu", { name: "账户菜单" });
    fireEvent.keyDown(menu, { key: "Escape" });
    expect(screen.queryByRole("menu", { name: "账户菜单" })).not.toBeInTheDocument();

    fireEvent.click(trigger);
    fireEvent.click(screen.getByRole("menuitem", { name: /帮助/ }));
    expect(screen.getByText(/帮助中心尚未接入/)).toBeInTheDocument();
    expect(screen.queryByRole("menu", { name: "账户菜单" })).not.toBeInTheDocument();

    fireEvent.click(trigger);
    fireEvent.keyDown(window, { key: ",", metaKey: true });
    expect(screen.queryByRole("menu", { name: "账户菜单" })).not.toBeInTheDocument();
    expect(document.getElementById("settings-pane")).not.toHaveAttribute("hidden");
    expect(screen.getByRole("heading", { level: 1, name: "常规" })).toBeInTheDocument();
  });

  it("switches settings categories, omits Agent management and remembers the prior view", async () => {
    const first = render(<App client={createClient().client} />);
    await screen.findByRole("button", { name: "账户与设置：Lin Chen" });

    fireEvent.click(screen.getByRole("button", { name: "待办" }));
    fireEvent.click(screen.getByRole("button", { name: "账户与设置：Lin Chen" }));
    fireEvent.click(screen.getByRole("menuitem", { name: /设置/ }));

    const settingsPane = document.getElementById("settings-pane");
    expect(settingsPane).not.toBeNull();
    expect(settingsPane).not.toHaveAttribute("hidden");

    const categoryLabels = [
      "常规",
      "模型与路由",
      "技能与工具",
      "MCP 与连接器",
      "用量与预算",
      "访问与安全",
      "数据与备份",
    ];
    categoryLabels.forEach((label) => {
      expect(within(settingsPane as HTMLElement).getByRole("button", { name: label })).toBeInTheDocument();
    });
    expect(within(settingsPane as HTMLElement).queryByText("Agent 管理")).not.toBeInTheDocument();
    expect(screen.getByText("外观：跟随系统")).toBeInTheDocument();

    fireEvent.click(
      within(settingsPane as HTMLElement).getByRole("button", { name: "模型与路由" }),
    );
    expect(
      screen.getByRole("heading", { level: 1, name: "模型与路由" }),
    ).toBeInTheDocument();
    expect(screen.getByText("模型与路由尚未开放")).toBeInTheDocument();
    expect(readStoredPreferences().selectedSettingsCategory).toBe("models");

    fireEvent.click(
      within(settingsPane as HTMLElement).getByRole("button", { name: "返回工作台" }),
    );
    expect(document.getElementById("settings-pane")).toBeNull();
    expect(screen.getByRole("heading", { level: 1, name: "待办" })).toBeInTheDocument();
    expect(readStoredPreferences().activeView).toBe("todos");

    first.unmount();
    render(<App client={createClient().client} />);
    expect(screen.getByRole("heading", { level: 1, name: "待办" })).toBeInTheDocument();

    fireEvent.keyDown(window, { key: ",", ctrlKey: true });
    expect(
      screen.getByRole("heading", { level: 1, name: "模型与路由" }),
    ).toBeInTheDocument();
    const restoredSettingsPane = document.getElementById("settings-pane");
    expect(restoredSettingsPane).not.toBeNull();
    expect(
      within(restoredSettingsPane as HTMLElement).getByRole("button", {
        name: "模型与路由",
      }),
    ).toHaveAttribute("aria-current", "page");
  });

  it("shows an honest empty conversation skeleton without fake entries", async () => {
    render(<App client={createClient().client} />);
    await screen.findByRole("button", { name: "账户与设置：Lin Chen" });

    fireEvent.click(screen.getByRole("button", { name: "对话" }));
    const conversationPane = document.getElementById("conversation-pane");
    expect(conversationPane).not.toBeNull();
    expect(conversationPane).not.toHaveAttribute("hidden");
    expect(screen.getByText("暂无项目文件夹")).toBeInTheDocument();
    expect(screen.getByText("暂无最近会话")).toBeInTheDocument();
    expect(screen.getByText(/当前版本不展示示例项目或示例会话/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "新建会话" })).not.toBeInTheDocument();
    expect(screen.getByRole("heading", { level: 1, name: "对话" })).toBeInTheDocument();
    expect(screen.getByText("会话记录尚未接入")).toBeInTheDocument();
  });

  it("filters, navigates and toggles layout from the command palette", async () => {
    render(<App client={createClient().client} />);
    await screen.findByRole("button", { name: "账户与设置：Lin Chen" });

    fireEvent.keyDown(window, { key: "k", metaKey: true });
    const dialog = await screen.findByRole("dialog", { name: "命令面板" });
    const input = within(dialog).getByRole("combobox");
    expect(input).toHaveFocus();
    expect(within(dialog).getAllByRole("option").length).toBeGreaterThan(5);

    fireEvent.keyDown(input, { key: "ArrowDown" });
    expect(within(dialog).getByRole("option", { name: /待办/ })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    fireEvent.keyDown(input, { key: "Escape" });
    expect(screen.queryByRole("dialog", { name: "命令面板" })).not.toBeInTheDocument();

    fireEvent.keyDown(window, { key: "k", ctrlKey: true });
    const dialogTwo = await screen.findByRole("dialog", { name: "命令面板" });
    const inputTwo = within(dialogTwo).getByRole("combobox");
    fireEvent.change(inputTwo, { target: { value: "知识库" } });
    expect(within(dialogTwo).getAllByRole("option")).toHaveLength(1);
    fireEvent.keyDown(inputTwo, { key: "Enter" });
    expect(screen.queryByRole("dialog", { name: "命令面板" })).not.toBeInTheDocument();
    expect(screen.getByRole("heading", { level: 1, name: "知识库" })).toBeInTheDocument();

    fireEvent.keyDown(window, { key: "k", metaKey: true });
    const dialogThree = await screen.findByRole("dialog", { name: "命令面板" });
    const inputThree = within(dialogThree).getByRole("combobox");
    fireEvent.change(inputThree, { target: { value: "切换全局导航" } });
    expect(
      within(dialogThree).getByRole("option", { name: /切换全局导航/ }),
    ).toBeInTheDocument();
    fireEvent.keyDown(inputThree, { key: "Enter" });
    expect(screen.getByRole("button", { name: "展开全局导航" })).toBeInTheDocument();
  });

  it("scopes layout commands to the active context", async () => {
    render(<App client={createClient().client} />);
    await screen.findByRole("button", { name: "账户与设置：Lin Chen" });

    fireEvent.keyDown(window, { key: "k", metaKey: true });
    let dialog = await screen.findByRole("dialog", { name: "命令面板" });
    expect(within(dialog).getByRole("option", { name: /切换全局导航/ })).toBeInTheDocument();
    expect(
      within(dialog).queryByRole("option", { name: /切换项目与会话栏/ }),
    ).not.toBeInTheDocument();
    expect(
      within(dialog).queryByRole("option", { name: /切换设置分类栏/ }),
    ).not.toBeInTheDocument();
    fireEvent.keyDown(within(dialog).getByRole("combobox"), { key: "Escape" });

    fireEvent.click(screen.getByRole("button", { name: "对话" }));
    fireEvent.keyDown(window, { key: "k", metaKey: true });
    dialog = await screen.findByRole("dialog", { name: "命令面板" });
    expect(
      within(dialog).getByRole("option", { name: /切换项目与会话栏/ }),
    ).toBeInTheDocument();
    expect(
      within(dialog).queryByRole("option", { name: /切换设置分类栏/ }),
    ).not.toBeInTheDocument();
    const input = within(dialog).getByRole("combobox");
    fireEvent.change(input, { target: { value: "切换项目与会话栏" } });
    fireEvent.keyDown(input, { key: "Enter" });
    expect(screen.getByRole("button", { name: "展开项目与会话栏" })).toBeInTheDocument();

    fireEvent.keyDown(window, { key: ",", metaKey: true });
    fireEvent.keyDown(window, { key: "k", metaKey: true });
    dialog = await screen.findByRole("dialog", { name: "命令面板" });
    expect(
      within(dialog).getByRole("option", { name: /切换设置分类栏/ }),
    ).toBeInTheDocument();
    expect(
      within(dialog).queryByRole("option", { name: /切换项目与会话栏/ }),
    ).not.toBeInTheDocument();
  });

  it("uses overlays with focus trapping, focus return, scrims and account access at narrow widths", async () => {
    const restoreMatchMedia = installMatchMedia(390);
    try {
      render(
        <App client={createClient().client} conversationData={conversationFixture} />,
      );
      await screen.findByRole("button", { name: "账户与设置：Lin Chen" });

      fireEvent.keyDown(window, { key: "k", metaKey: true });
      const palette = await screen.findByRole("dialog", { name: "命令面板" });
      expect(
        within(palette).queryByRole("option", { name: /切换全局导航/ }),
      ).not.toBeInTheDocument();
      fireEvent.keyDown(within(palette).getByRole("combobox"), { key: "Escape" });

      fireEvent.click(screen.getByRole("button", { name: "对话" }));
      const conversationPane = document.getElementById("conversation-pane");
      expect(conversationPane).not.toBeNull();
      expect(conversationPane).not.toHaveAttribute("hidden");
      expect(screen.getByTestId("pane-scrim")).toBeInTheDocument();

      const closeConversation = screen.getByRole("button", {
        name: "关闭项目与会话栏",
      });
      expect(closeConversation).toHaveFocus();

      const paneButtons = Array.from(
        conversationPane?.querySelectorAll<HTMLElement>("button:not([disabled])") ?? [],
      );
      const lastPaneButton = paneButtons[paneButtons.length - 1];
      expect(lastPaneButton).toBeDefined();
      lastPaneButton?.focus();
      fireEvent.keyDown(lastPaneButton as HTMLElement, { key: "Tab" });
      expect(closeConversation).toHaveFocus();

      fireEvent.click(screen.getByRole("button", { name: "账户与设置：Lin Chen" }));
      expect(screen.getByRole("menu", { name: "账户菜单" })).toBeInTheDocument();
      fireEvent.click(screen.getByRole("menuitem", { name: /帮助/ }));
      expect(screen.getByText(/帮助中心尚未接入/)).toBeInTheDocument();
      expect(screen.queryByRole("menu", { name: "账户菜单" })).not.toBeInTheDocument();

      fireEvent.click(screen.getByTestId("pane-scrim"));
      expect(conversationPane).toHaveAttribute("hidden");
      expect(screen.getByRole("button", { name: "展开项目与会话栏" })).toHaveFocus();

      fireEvent.click(screen.getByRole("button", { name: "展开项目与会话栏" }));
      expect(screen.getByRole("button", { name: "关闭项目与会话栏" })).toHaveFocus();
      fireEvent.keyDown(window, { key: "Escape" });
      expect(conversationPane).toHaveAttribute("hidden");
      expect(screen.getByRole("button", { name: "展开项目与会话栏" })).toHaveFocus();

      fireEvent.keyDown(window, { key: ",", metaKey: true });
      const settingsPane = document.getElementById("settings-pane");
      expect(settingsPane).not.toBeNull();
      expect(settingsPane).not.toHaveAttribute("hidden");
      expect(screen.getByTestId("pane-scrim")).toBeInTheDocument();
      const closeSettings = screen.getByRole("button", { name: "关闭设置分类栏" });
      expect(closeSettings).toHaveFocus();

      fireEvent.click(closeSettings);
      expect(settingsPane).toHaveAttribute("hidden");
      expect(screen.queryByTestId("pane-scrim")).not.toBeInTheDocument();
      expect(
        screen.getByRole("button", { name: "展开设置分类栏" }),
      ).toHaveFocus();
    } finally {
      restoreMatchMedia();
    }
  });

  it("shows the optional context aside with real session info on wide screens", async () => {
    const restoreMatchMedia = installMatchMedia(1440);
    try {
      render(<App client={createClient().client} />);
      await screen.findByRole("button", { name: "账户与设置：Lin Chen" });

      const aside = screen.getByRole("complementary", { name: "当前上下文" });
      expect(within(aside).getAllByText("Studio").length).toBeGreaterThan(0);
      expect(within(aside).getAllByText("Lin Chen").length).toBeGreaterThan(0);
      expect(within(aside).getByText("已连接")).toBeInTheDocument();

      fireEvent.click(screen.getByRole("button", { name: "对话" }));
      expect(
        screen.queryByRole("complementary", { name: "当前上下文" }),
      ).not.toBeInTheDocument();

      fireEvent.click(screen.getByRole("button", { name: "待办" }));
      const todoInspector = screen.getByRole("complementary", {
        name: "待办检查器",
      });
      expect(within(todoInspector).getByText("选择一条待办")).toBeInTheDocument();
      expect(
        screen.queryByRole("complementary", { name: "当前上下文" }),
      ).not.toBeInTheDocument();

      fireEvent.keyDown(window, { key: ",", metaKey: true });
      expect(
        screen.queryByRole("complementary", { name: "当前上下文" }),
      ).not.toBeInTheDocument();
    } finally {
      restoreMatchMedia();
    }
  });
});
