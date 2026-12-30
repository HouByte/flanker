import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { App } from "./App";
import { PREFERENCES_STORAGE_KEY } from "./app/preferences";
import type {
  WindowChrome,
  WindowChromeState,
  WindowPlatform,
} from "./app/windowChrome";
import type {
  ConnectionState,
  DesktopCommand,
  Session,
  WorkbenchClient,
} from "./workbench/client";
import { WorkbenchError } from "./workbench/errors";

const session: Session = {
  user: {
    id: "user_lin",
    display_name: "Lin Chen",
    locale: "zh-CN",
    timezone: "Asia/Shanghai",
  },
  scopes: ["todo.read", "todo.write"],
};

interface ClientOptions {
  sessionError?: Error;
}

function createClient(options: ClientOptions = {}) {
  const listeners = new Set<(state: ConnectionState) => void>();
  const desktopCommandListeners = new Set<(command: DesktopCommand) => void>();
  const sessionMock = options.sessionError
    ? vi.fn().mockRejectedValue(options.sessionError)
    : vi.fn().mockResolvedValue(session);
  const subscribeConnection = vi.fn((listener: (state: ConnectionState) => void) => {
    listeners.add(listener);
    return () => {
      listeners.delete(listener);
    };
  });
  let settingsFeature = {
    id: "local_service",
    title: "本地服务",
    description: "主窗口打开时自动启动，关闭时自动停止。",
    enabled: false,
    status: "stopped" as "stopped" | "running" | "error",
    endpoint: undefined as string | undefined,
    api_key: undefined as string | undefined,
    can_rotate_key: false,
  };
  const settings = vi.fn(async () => ({
    features: [{ ...settingsFeature }],
  }));
  const setFeatureEnabled = vi.fn(async (input: { feature_id: string; enabled: boolean }) => {
    settingsFeature = {
      ...settingsFeature,
      enabled: input.enabled,
      status: input.enabled ? "running" : "stopped",
      endpoint: input.enabled ? "http://127.0.0.1:8720/flanker/mcp" : undefined,
      api_key: input.enabled ? "flk_test_key" : undefined,
      can_rotate_key: input.enabled,
    };
    return { ok: true, feature_id: input.feature_id };
  });
  const rotateFeatureKey = vi.fn(async (input: { feature_id: string }) => {
    settingsFeature = {
      ...settingsFeature,
      api_key: "flk_rotated_key",
    };
    return { ok: true, feature_id: input.feature_id };
  });
  const copyText = vi.fn(async (_text: string) => undefined);
  const info = vi.fn(async () => ({ name: "Flanker", version: "0.0.5" }));
  const openExternalURL = vi.fn(async (_url: string) => undefined);
  const modelSettings = vi.fn(async () => ({
    connections: [],
    bindings: [],
    slots: [],
    verification_runs: [],
    catalog_caches: [],
  }));
  const modelCatalog = vi.fn(async () => ({ groups: [], providers: [] }));
  const lookupTranslation = vi.fn(async (input: { term: string; source_lang: string; target_lang: string }) => ({
    found: false,
    term: input.term,
    source_lang: input.source_lang,
    target_lang: input.target_lang,
  }));
  const translate = vi.fn(async () => ({
    id: "run_model_missing",
    agent_key: "translation",
    agent_version: 1,
    prompt_version: 1,
    status: "failed" as const,
    error_code: "agent_model_unconfigured",
    usage: { input_tokens: 0, output_tokens: 0, total_tokens: 0 },
    created_at_ms: 1,
    revision: 2,
  }));
  const getAgentRun = vi.fn(async () => translate());
  const getTodo = vi.fn(async () => {
    throw new WorkbenchError("not_found", "Todo not found");
  });
  const subscribeDesktopCommand = vi.fn(
    (listener: (command: DesktopCommand) => void) => {
      desktopCommandListeners.add(listener);
      return () => {
        desktopCommandListeners.delete(listener);
      };
    },
  );
  const client = {
    connectionState: { status: "connecting" },
    session: sessionMock,
    subscribeConnection,
    subscribeDesktopCommand,
    subscribe: vi.fn(() => () => undefined),
    settings,
    setFeatureEnabled,
    rotateFeatureKey,
    copyText,
    info,
    openExternalURL,
    modelSettings,
    modelCatalog,
    lookupTranslation,
    translate,
    getAgentRun,
    listTodos: vi.fn(async () => ({ items: [], next_cursor: null, has_more: false })),
    listTags: vi.fn(async () => ({ items: [], revision: 1 })),
    searchTags: vi.fn(async () => []),
    reorderTags: vi.fn(async () => ({ items: [], revision: 2 })),
    listTodoActivities: vi.fn(async () => []),
    getTodo,
  } as unknown as WorkbenchClient;

  return {
    client,
    settings,
    setFeatureEnabled,
    rotateFeatureKey,
    copyText,
    info,
    openExternalURL,
    getTodo,
    lookupTranslation,
    translate,
    emitDesktopCommand(command: DesktopCommand) {
      act(() => {
        desktopCommandListeners.forEach((listener) => listener(command));
      });
    },
    emitConnection(state: ConnectionState) {
      act(() => {
        listeners.forEach((listener) => listener(state));
      });
    },
  };
}

function createWindowChromeHarness(
  platform: WindowPlatform,
  initialMaximised = false,
) {
  let maximised = initialMaximised;
  const listeners = new Set<(state: WindowChromeState) => void>();
  const platformMock = vi.fn(async () => platform);
  const minimise = vi.fn();
  const toggleMaximise = vi.fn();
  const isMaximised = vi.fn(async () => maximised);
  const hideToTray = vi.fn();
  const setBackgroundColour = vi.fn();
  const subscribeState = vi.fn((listener: (state: WindowChromeState) => void) => {
    listeners.add(listener);
    listener({ maximised });
    return () => {
      listeners.delete(listener);
    };
  });
  const chrome: WindowChrome = {
    platform: platformMock,
    minimise,
    toggleMaximise,
    isMaximised,
    hideToTray,
    setBackgroundColour,
    subscribeState,
  };
  return {
    chrome,
    platform: platformMock,
    minimise,
    toggleMaximise,
    isMaximised,
    hideToTray,
    setBackgroundColour,
    subscribeState,
    emitMaximised(next: boolean) {
      maximised = next;
      act(() => {
        listeners.forEach((listener) => listener({ maximised: next }));
      });
    },
  };
}

function readStoredPreferences() {
  return JSON.parse(
    window.localStorage.getItem(PREFERENCES_STORAGE_KEY) ?? "{}",
  ) as Record<string, unknown>;
}

type AppMatchMediaController = (() => void) & {
  setDark: (dark: boolean) => void;
};

function installAppMatchMedia(
  width: number,
  initialDark = false,
): AppMatchMediaController {
  const original = window.matchMedia;
  let dark = initialDark;
  const themeListeners = new Set<(event: MediaQueryListEvent) => void>();
  const match = (query: string) => {
    if (query.includes("prefers-color-scheme: dark")) {
      return dark;
    }
    if (query.includes("prefers-color-scheme: light")) {
      return !dark;
    }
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
      get matches() {
        return match(query);
      },
      media: query,
      onchange: null,
      addEventListener: vi.fn((event: string, listener: (value: MediaQueryListEvent) => void) => {
        if (event === "change" && query.includes("prefers-color-scheme: dark")) {
          themeListeners.add(listener);
        }
      }),
      removeEventListener: vi.fn((event: string, listener: (value: MediaQueryListEvent) => void) => {
        if (event === "change" && query.includes("prefers-color-scheme: dark")) {
          themeListeners.delete(listener);
        }
      }),
      addListener: vi.fn(),
      removeListener: vi.fn(),
      dispatchEvent: vi.fn(),
    })),
  });
  const restore = (() => {
    themeListeners.clear();
    Object.defineProperty(window, "matchMedia", {
      configurable: true,
      writable: true,
      value: original,
    });
  }) as AppMatchMediaController;
  restore.setDark = (nextDark: boolean) => {
    dark = nextDark;
    themeListeners.forEach((listener) => {
      listener({ matches: nextDark, media: "(prefers-color-scheme: dark)" } as MediaQueryListEvent);
    });
  };
  return restore;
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

async function openSettingsFromAccountMenu() {
  const trigger = await screen.findByRole("button", {
    name: "账户与设置：Lin Chen",
  });
  fireEvent.click(trigger);
  const menu = await screen.findByRole("menu", { name: "账户菜单" });
  fireEvent.click(within(menu).getByRole("menuitem", { name: /设置/ }));
  return document.getElementById("settings-pane") as HTMLElement;
}

afterEach(() => {
});

describe("App workbench shell", () => {
  it("renders Todo as the only released primary view and keeps real session data", async () => {
    const { client, emitConnection } = createClient();
    render(<App client={client} />);

    expect(
      await screen.findByRole("button", { name: "账户与设置：Lin Chen" }),
    ).toBeInTheDocument();
    expect(
      await screen.findByRole("status", { name: "连接状态：已连接" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("heading", { level: 1, name: "待办" })).toBeInTheDocument();
    expect(screen.getAllByText(/Lin Chen/).length).toBeGreaterThan(0);
    expect(screen.getAllByText(/Lin Chen/).length).toBeGreaterThan(0);
    expect(screen.getByText("Flanker / 工作台")).toBeInTheDocument();

    const rail = screen.getByRole("complementary", { name: "全局导航" });
    const railHeader = rail.querySelector(".rail-header");
    expect(railHeader?.firstElementChild).toHaveClass("rail-brand");
    expect(railHeader?.lastElementChild).toHaveClass("rail-collapse");
    const navButtons = Array.from(rail.querySelectorAll(".rail-nav-item"));
    expect(navButtons).toHaveLength(2);
    expect(navButtons[0]).toHaveAttribute("aria-label", "待办");
    expect(navButtons[1]).toHaveAttribute("aria-label", "翻译");
    expect(screen.queryByRole("button", { name: "主控台" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "对话" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "资料库" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "例程" })).not.toBeInTheDocument();
    expect(document.getElementById("conversation-pane")).toBeNull();
    expect(screen.queryByRole("complementary", { name: "当前上下文" })).not.toBeInTheDocument();

    emitConnection({ status: "reconnecting", attempt: 2 });

    expect(
      screen.getByRole("status", { name: "连接状态：正在重连" }),
    ).toBeInTheDocument();
  });

  it("renders Windows window controls, syncs maximise state, and closes to the tray", async () => {
    const harness = createWindowChromeHarness("windows");
    render(<App client={createClient().client} windowChrome={harness.chrome} />);
    await screen.findByRole("button", { name: "账户与设置：Lin Chen" });
    await waitFor(() =>
      expect(document.querySelector(".workbench")).toHaveAttribute("data-platform", "windows"),
    );

    const brand = document.querySelector(".rail-brand");
    expect(brand).not.toBeNull();
    expect(brand).not.toHaveAttribute("hidden");
    const controls = screen.getByRole("group", { name: "窗口控制" });
    expect(within(controls).getAllByRole("button")).toHaveLength(3);

    const title = document.querySelector(".topbar-title");
    expect(title).not.toBeNull();
    fireEvent.doubleClick(title as Element);
    expect(harness.toggleMaximise).toHaveBeenCalledTimes(1);
    fireEvent.doubleClick(screen.getByRole("button", { name: "打开命令面板" }));
    expect(harness.toggleMaximise).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByRole("button", { name: "最大化窗口" }));
    expect(harness.toggleMaximise).toHaveBeenCalledTimes(2);
    harness.emitMaximised(true);
    expect(screen.getByRole("button", { name: "还原窗口" })).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "最小化窗口" }));
    expect(harness.minimise).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByRole("button", { name: "关闭窗口" }));
    expect(harness.hideToTray).toHaveBeenCalledTimes(1);
  });

  it("uses macOS traffic-light chrome without Windows controls and shares the panel icon", async () => {
    const harness = createWindowChromeHarness("macos");
    render(<App client={createClient().client} windowChrome={harness.chrome} />);
    await screen.findByRole("button", { name: "账户与设置：Lin Chen" });
    await waitFor(() =>
      expect(document.querySelector(".workbench")).toHaveAttribute("data-platform", "macos"),
    );

    expect(document.querySelector(".rail-brand")).toHaveAttribute("hidden");
    expect(screen.queryByRole("group", { name: "窗口控制" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "最小化窗口" })).not.toBeInTheDocument();

    const railToggle = screen.getByRole("button", { name: "收起全局导航" });
    const railIcon = railToggle.querySelector("svg");
    expect(railIcon?.querySelector("rect")).not.toBeNull();
    expect(railIcon?.querySelectorAll("path")).toHaveLength(1);

    fireEvent.keyDown(window, { key: "k", metaKey: true });
    const command = await screen.findByRole("option", { name: /切换全局导航/ });
    expect(command.querySelector("svg")?.innerHTML).toBe(railIcon?.innerHTML);
  });

  it("keeps Windows controls and topbar actions available in the 390px shell", async () => {
    const restoreMatchMedia = installMatchMedia(390);
    try {
      const harness = createWindowChromeHarness("windows");
      render(<App client={createClient().client} windowChrome={harness.chrome} />);
      await screen.findByRole("button", { name: "账户与设置：Lin Chen" });
      await waitFor(() =>
        expect(document.querySelector(".workbench")).toHaveAttribute("data-platform", "windows"),
      );

      const workbench = document.querySelector(".workbench");
      expect(workbench).toHaveClass("is-narrow");
      expect(screen.getByRole("group", { name: "窗口控制" })).toBeInTheDocument();
      expect(screen.getByRole("button", { name: "打开命令面板" })).toBeInTheDocument();
      expect(document.querySelector(".topbar")).toHaveClass("has-window-controls");
      expect(document.querySelector(".topbar-title")).toHaveTextContent("待办");
    } finally {
      restoreMatchMedia();
    }
  });

  it("syncs the native window background with explicit and system themes", async () => {
    const restoreMatchMedia = installAppMatchMedia(1200, false);
    const harness = createWindowChromeHarness("windows");
    try {
      window.localStorage.setItem(PREFERENCES_STORAGE_KEY, JSON.stringify({ theme: "dark" }));
      render(<App client={createClient().client} windowChrome={harness.chrome} />);
      await screen.findByRole("button", { name: "账户与设置：Lin Chen" });
      await waitFor(() =>
        expect(harness.setBackgroundColour).toHaveBeenLastCalledWith(0, 0, 0, 1),
      );

      await openSettingsFromAccountMenu();
      fireEvent.click(await screen.findByRole("radio", { name: "浅色" }));
      await waitFor(() =>
        expect(harness.setBackgroundColour).toHaveBeenLastCalledWith(255, 255, 255, 1),
      );

      fireEvent.click(screen.getByRole("radio", { name: "跟随系统" }));
      await waitFor(() =>
        expect(harness.setBackgroundColour).toHaveBeenLastCalledWith(255, 255, 255, 1),
      );
      act(() => restoreMatchMedia.setDark(true));
      await waitFor(() =>
        expect(harness.setBackgroundColour).toHaveBeenLastCalledWith(0, 0, 0, 1),
      );
      act(() => restoreMatchMedia.setDark(false));
      await waitFor(() =>
        expect(harness.setBackgroundColour).toHaveBeenLastCalledWith(255, 255, 255, 1),
      );
    } finally {
      restoreMatchMedia();
    }
  });

  it("reports an unavailable local core honestly", async () => {
    const { client } = createClient({
      sessionError: new WorkbenchError("bridge_unavailable", "本地服务暂不可用"),
    });
    render(<App client={client} />);

    expect(
      await screen.findByRole("status", { name: "连接状态：已断开" }),
    ).toBeInTheDocument();
    expect(screen.getByText("本地会话不可用")).toBeInTheDocument();
    expect(screen.getByRole("heading", { level: 1, name: "待办" })).toBeInTheDocument();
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

  it("migrates old persisted views and categories while preserving collapse flags", async () => {
    window.localStorage.setItem(
      PREFERENCES_STORAGE_KEY,
      JSON.stringify({
        navCollapsed: true,
        conversationCollapsed: true,
        settingsCollapsed: true,
        activeView: "conversation",
        selectedSettingsCategory: "models",
        previousWorkbenchView: "knowledge",
      }),
    );
    render(<App client={createClient().client} />);
    await screen.findByRole("heading", { level: 1, name: "待办" });

    await waitFor(() => {
      const stored = readStoredPreferences();
      expect(stored.activeView).toBe("todos");
      expect(stored.previousWorkbenchView).toBe("todos");
      expect(stored.selectedSettingsCategory).toBe("models");
      expect(stored.navCollapsed).toBe(true);
      expect(stored.conversationCollapsed).toBe(true);
      expect(stored.settingsCollapsed).toBeUndefined();
    });

    fireEvent.keyDown(window, { key: ",", metaKey: true });
    expect(await screen.findByRole("heading", { level: 1, name: "模型" })).toBeInTheDocument();
    const settingsPane = document.getElementById("settings-pane") as HTMLElement;
    expect(settingsPane).not.toHaveAttribute("hidden");
    expect(within(settingsPane).getByRole("button", { name: "模型" })).toHaveAttribute(
      "aria-current",
      "page",
    );
  });

  it("opens settings with General, Models, Portal and About visible", async () => {
    render(<App client={createClient().client} />);
    await screen.findByRole("button", { name: "账户与设置：Lin Chen" });

    const settingsPane = await openSettingsFromAccountMenu();
    expect(settingsPane).not.toHaveAttribute("hidden");
    expect(screen.queryByText("管理")).not.toBeInTheDocument();
    expect(screen.queryByRole("complementary", { name: "全局导航" })).not.toBeInTheDocument();
    expect(document.querySelector(".topbar-leading")).toBeNull();
    const visibleCategories = Array.from(
      settingsPane.querySelectorAll(".settings-nav-item"),
    ).map((item) => (item.textContent ?? "").trim());
    expect(visibleCategories).toEqual(["常规", "模型", "Portal", "关于"]);
    expect(within(settingsPane).queryByText("开发者模式")).not.toBeInTheDocument();

    [
      "模型与路由",
      "技能与工具",
      "MCP 与连接器",
      "用量与预算",
      "访问与安全",
      "数据与备份",
      "Agent 管理",
    ].forEach((label) => {
      expect(within(settingsPane).queryByText(label)).not.toBeInTheDocument();
      expect(screen.queryByRole("heading", { name: label })).not.toBeInTheDocument();
    });

    expect(screen.getByRole("heading", { level: 1, name: "常规" })).toBeInTheDocument();
    expect(await screen.findByText("跟随系统")).toBeInTheDocument();
    expect(await screen.findByRole("switch", { name: "本地服务开关" })).toHaveAttribute(
      "aria-checked",
      "false",
    );
    expect(screen.queryByLabelText("API Key")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /复制接入提示词/ })).not.toBeInTheDocument();
    expect(screen.queryByLabelText("服务地址")).not.toBeInTheDocument();

    fireEvent.click(within(settingsPane).getByRole("button", { name: "返回工作台" }));
    expect(document.getElementById("settings-pane")).toBeNull();
    expect(screen.getByRole("heading", { level: 1, name: "待办" })).toBeInTheDocument();
    expect(readStoredPreferences().activeView).toBe("todos");
  });

  it("shows application metadata and project links on the About page", async () => {
    const { client, info, openExternalURL } = createClient();
    render(<App client={client} />);
    await screen.findByRole("button", { name: "账户与设置：Lin Chen" });

    const settingsPane = await openSettingsFromAccountMenu();
    fireEvent.click(within(settingsPane).getByRole("button", { name: "关于" }));

    expect(screen.getByRole("heading", { level: 1, name: "关于" })).toBeInTheDocument();
    expect(await screen.findByText("版本 0.0.5")).toBeInTheDocument();
    expect(screen.getByText("围绕任务、知识与执行构建的个人工作台。")).toBeInTheDocument();
    expect(info).toHaveBeenCalledTimes(1);
    expect(screen.getByText("MIT License")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "打开项目主页" }));
    await waitFor(() =>
      expect(openExternalURL).toHaveBeenCalledWith("https://github.com/HouByte/flanker"),
    );
    fireEvent.click(screen.getByRole("button", { name: "打开开源许可" }));
    await waitFor(() =>
      expect(openExternalURL).toHaveBeenCalledWith(
        "https://github.com/HouByte/flanker/blob/main/LICENSE",
      ),
    );
  });

  it("opens settings and About from native desktop menu commands", async () => {
    const { client, emitDesktopCommand, getTodo } = createClient();
    render(<App client={client} />);
    await screen.findByRole("button", { name: "账户与设置：Lin Chen" });

    emitDesktopCommand({ type: "open-settings" });
    expect(screen.getByRole("heading", { level: 1, name: "常规" })).toBeInTheDocument();

    emitDesktopCommand({ type: "open-settings", category: "about" });
    expect(screen.getByRole("heading", { level: 1, name: "关于" })).toBeInTheDocument();

    emitDesktopCommand({ type: "open-todos" });
    expect(screen.getByRole("heading", { level: 1, name: "待办" })).toBeInTheDocument();

    emitDesktopCommand({ type: "open-todo", todoId: "todo_from_panel" });
    expect(screen.getByRole("heading", { level: 1, name: "待办" })).toBeInTheDocument();
    await waitFor(() =>
      expect(getTodo).toHaveBeenCalledWith(
        { todo_id: "todo_from_panel", include_links: true },
        { signal: expect.anything() },
      ),
    );
  });

  it("keeps only settings in the account menu and closes it with outside focus or Escape", async () => {
    render(<App client={createClient().client} />);
    const trigger = await screen.findByRole("button", {
      name: "账户与设置：Lin Chen",
    });

    fireEvent.click(trigger);
    let menu = screen.getByRole("menu", { name: "账户菜单" });
    expect(within(menu).getAllByRole("menuitem")).toHaveLength(1);
    expect(within(menu).getByRole("menuitem", { name: /设置/ })).toBeInTheDocument();
    expect(within(menu).queryByText(/帮助/)).not.toBeInTheDocument();
    expect(within(menu).getByText("zh-CN")).toBeInTheDocument();

    fireEvent.mouseDown(document.body);
    expect(screen.queryByRole("menu", { name: "账户菜单" })).not.toBeInTheDocument();

    fireEvent.click(trigger);
    const outsideButton = screen.getByRole("button", { name: "待办" });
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
    fireEvent.click(screen.getByRole("menuitem", { name: /设置/ }));
    expect(document.getElementById("settings-pane")).not.toHaveAttribute("hidden");
    expect(screen.getByRole("heading", { level: 1, name: "常规" })).toBeInTheDocument();
    expect(screen.queryByText(/帮助中心尚未接入/)).not.toBeInTheDocument();
  });

  it("reveals local service connection actions only when enabled and copies a setup prompt", async () => {
    const { client, settings, setFeatureEnabled, rotateFeatureKey, copyText } = createClient();
    render(<App client={client} />);
    await screen.findByRole("button", { name: "账户与设置：Lin Chen" });

    await openSettingsFromAccountMenu();
    const featureSwitch = await screen.findByRole("switch", { name: "本地服务开关" });
    expect(featureSwitch).toHaveAttribute("aria-checked", "false");
    expect(screen.queryByLabelText("服务地址")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /复制.*接入提示词/ })).not.toBeInTheDocument();

    fireEvent.click(featureSwitch);
    await waitFor(() =>
      expect(setFeatureEnabled).toHaveBeenCalledWith({ feature_id: "local_service", enabled: true }),
    );
    await waitFor(() => expect(featureSwitch).toHaveAttribute("aria-checked", "true"));
    expect(await screen.findByDisplayValue("http://127.0.0.1:8720/flanker/mcp")).toBeInTheDocument();
    const addressCopy = screen.getByRole("button", { name: "复制本地服务地址" });
    expect(addressCopy).toHaveAttribute("title", "复制服务地址");
    expect(addressCopy).toHaveTextContent("");
    const keyInput = screen.getByLabelText("API Key");
    expect(keyInput).toHaveAttribute("type", "password");
    expect(keyInput).toHaveValue("flk_test_key");
    const revealKey = screen.getByRole("button", { name: "显示本地服务 API Key" });
    expect(revealKey).toHaveAttribute("title", "显示 API Key");
    expect(revealKey).toHaveTextContent("");
    fireEvent.click(revealKey);
    expect(keyInput).toHaveAttribute("type", "text");
    const hideKey = screen.getByRole("button", { name: "隐藏本地服务 API Key" });
    expect(hideKey).toHaveAttribute("title", "隐藏 API Key");
    expect(hideKey).toHaveAttribute("aria-pressed", "true");
    fireEvent.click(hideKey);
    expect(keyInput).toHaveAttribute("type", "password");
    const keyCopy = screen.getByRole("button", { name: "复制本地服务 API Key" });
    expect(keyCopy).toHaveAttribute("title", "复制 API Key");
    expect(keyCopy).toHaveTextContent("");
    const resetKey = screen.getByRole("button", { name: "重置本地服务 API Key" });
    expect(resetKey).toHaveAttribute("title", "重置 API Key");
    expect(resetKey).toHaveTextContent("");
    expect(settings).toHaveBeenCalledTimes(2);

    fireEvent.click(screen.getByRole("button", { name: "复制本地服务接入提示词" }));
    await waitFor(() => expect(copyText).toHaveBeenCalledTimes(1));
    const prompt = copyText.mock.calls[0]?.[0] ?? "";
    expect(prompt).toBe(
      [
        "请在当前 AI 客户端配置并连接 Flanker 的「本地服务」，连接后按服务端说明使用：",
        "",
        "- Transport: Streamable HTTP",
        "- URL: http://127.0.0.1:8720/flanker/mcp",
        "- Header: X-API-Key: flk_test_key",
      ].join("\n"),
    );
    expect(prompt).not.toContain("workspace_id");
    expect(await screen.findByText("接入提示词已复制")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "复制本地服务 API Key" }));
    await waitFor(() => expect(copyText).toHaveBeenLastCalledWith("flk_test_key"));
    expect(await screen.findByText("API Key 已复制")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "重置本地服务 API Key" }));
    expect(screen.getByText("重置后当前 Key 立即失效，客户端需要同步更新。")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "确认重置" }));
    await waitFor(() => expect(rotateFeatureKey).toHaveBeenCalledWith({ feature_id: "local_service" }));
    await waitFor(() => expect(keyInput).toHaveValue("flk_rotated_key"));
    expect(await screen.findByText("API Key 已重置，请更新客户端配置")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "复制本地服务接入提示词" }));
    await waitFor(() =>
      expect(copyText).toHaveBeenLastCalledWith(expect.stringContaining("flk_rotated_key")),
    );
  });

  it("switches and persists the three-way appearance mode", async () => {
    const { client } = createClient();
    render(<App client={client} />);
    await screen.findByRole("button", { name: "账户与设置：Lin Chen" });
    await openSettingsFromAccountMenu();

    expect(document.documentElement).not.toHaveAttribute("data-theme");
    const lightTheme = await screen.findByRole("radio", { name: "浅色" });
    fireEvent.click(lightTheme);
    expect(document.documentElement).toHaveAttribute("data-theme", "light");
    expect(readStoredPreferences().theme).toBe("light");

    fireEvent.click(screen.getByRole("radio", { name: "深色" }));
    expect(document.documentElement).toHaveAttribute("data-theme", "dark");
    expect(readStoredPreferences().theme).toBe("dark");

    fireEvent.click(screen.getByRole("radio", { name: "跟随系统" }));
    expect(document.documentElement).not.toHaveAttribute("data-theme");
    expect(readStoredPreferences().theme).toBe("system");
  });

  it("opens model settings from the settings navigation", async () => {
    render(<App client={createClient().client} />);
    await screen.findByRole("button", { name: "账户与设置：Lin Chen" });
    const settingsPane = await openSettingsFromAccountMenu();

    fireEvent.click(within(settingsPane).getByRole("button", { name: "模型" }));
    expect(await screen.findByRole("heading", { level: 1, name: "模型" })).toBeInTheDocument();
  });

  it("opens the translation workbench from the rail and links a missing model to settings", async () => {
    const harness = createClient();
    render(<App client={harness.client} />);
    await screen.findByRole("heading", { level: 1, name: "待办" });

    fireEvent.click(screen.getByRole("button", { name: "翻译" }));
    expect(await screen.findByRole("heading", { level: 1, name: "翻译" })).toBeInTheDocument();
    const rail = screen.getByRole("complementary", { name: "全局导航" });
    expect(within(rail).getByRole("button", { name: "翻译" })).toHaveAttribute("aria-current", "page");

    fireEvent.change(screen.getByLabelText("原文"), { target: { value: "Install the driver." } });
    const panels = screen.getByRole("region", { name: "翻译面板" });
    fireEvent.click(within(panels).getByRole("button", { name: "翻译" }));
    expect(await screen.findByText("翻译失败")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "去配置模型" }));
    expect(await screen.findByRole("heading", { level: 1, name: "模型" })).toBeInTheDocument();
    expect(document.getElementById("settings-pane")).not.toHaveAttribute("hidden");
  });

  it("limits the command palette to released pages, settings and layout controls", async () => {
    render(<App client={createClient().client} />);
    await screen.findByRole("button", { name: "账户与设置：Lin Chen" });

    fireEvent.keyDown(window, { key: "k", metaKey: true });
    const dialog = await screen.findByRole("dialog", { name: "命令面板" });
    const input = within(dialog).getByRole("combobox");
    expect(input).toHaveFocus();
    expect(within(dialog).getAllByRole("option")).toHaveLength(8);
    expect(within(dialog).getByRole("option", { name: /待办/ })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    expect(within(dialog).getByRole("option", { name: /翻译/ })).toBeInTheDocument();
    expect(within(dialog).getByRole("option", { name: /设置：模型/ })).toBeInTheDocument();
    expect(within(dialog).getByRole("option", { name: /设置：Portal/ })).toBeInTheDocument();
    expect(within(dialog).getByRole("option", { name: /设置：关于/ })).toBeInTheDocument();
    [
      "主控台",
      "对话",
      "资料库",
      "例程",
      "模型与路由",
      "技能与工具",
      "MCP 与连接器",
      "用量与预算",
      "访问与安全",
      "数据与备份",
      "帮助",
    ].forEach((label) => {
      expect(
        within(dialog).queryByRole("option", { name: new RegExp(label) }),
      ).not.toBeInTheDocument();
    });

    fireEvent.change(input, { target: { value: "资料库" } });
    expect(within(dialog).queryAllByRole("option")).toHaveLength(0);
    expect(within(dialog).getByText("没有匹配的命令")).toBeInTheDocument();

    fireEvent.change(input, { target: { value: "切换全局导航" } });
    const toggleNav = within(dialog).getByRole("option", { name: /切换全局导航/ });
    expect(toggleNav).toBeInTheDocument();
    fireEvent.keyDown(input, { key: "Enter" });
    expect(screen.getByRole("button", { name: "展开全局导航" })).toBeInTheDocument();
  });

  it("removes settings collapse from the layout command palette", async () => {
    render(<App client={createClient().client} />);
    await screen.findByRole("button", { name: "账户与设置：Lin Chen" });

    fireEvent.keyDown(window, { key: "k", metaKey: true });
    let dialog = await screen.findByRole("dialog", { name: "命令面板" });
    expect(within(dialog).getByRole("option", { name: /切换全局导航/ })).toBeInTheDocument();
    expect(
      within(dialog).queryByRole("option", { name: /设置.*折叠|切换设置分类栏|收起设置/ }),
    ).not.toBeInTheDocument();
    fireEvent.keyDown(within(dialog).getByRole("combobox"), { key: "Escape" });

    fireEvent.keyDown(window, { key: ",", metaKey: true });
    expect(document.getElementById("settings-pane")).not.toHaveAttribute("hidden");
    fireEvent.keyDown(window, { key: "k", metaKey: true });
    dialog = await screen.findByRole("dialog", { name: "命令面板" });
    expect(
      within(dialog).queryByRole("option", { name: /设置.*折叠|切换设置分类栏|收起设置/ }),
    ).not.toBeInTheDocument();
  });

  it("uses narrow settings overlays with focus trapping, focus return and Escape", async () => {
    const restoreMatchMedia = installMatchMedia(390);
    try {
      render(<App client={createClient().client} />);
      await screen.findByRole("button", { name: "账户与设置：Lin Chen" });

      expect(screen.queryByRole("button", { name: "对话" })).not.toBeInTheDocument();
      fireEvent.keyDown(window, { key: ",", metaKey: true });
      const settingsPane = document.getElementById("settings-pane") as HTMLElement;
      expect(settingsPane).not.toHaveAttribute("hidden");
      expect(screen.getByTestId("pane-scrim")).toBeInTheDocument();
      const closeSettings = screen.getByRole("button", { name: "关闭设置" });
      expect(closeSettings).toHaveFocus();

      const lastSetting = within(settingsPane).getByRole("button", { name: "关于" });
      lastSetting.focus();
      fireEvent.keyDown(lastSetting, { key: "Tab" });
      expect(closeSettings).toHaveFocus();

      expect(screen.queryByRole("complementary", { name: "全局导航" })).not.toBeInTheDocument();

      fireEvent.keyDown(window, { key: "Escape" });
      expect(document.getElementById("settings-pane")).toBeNull();
      expect(screen.queryByTestId("pane-scrim")).not.toBeInTheDocument();
      expect(screen.getByRole("button", { name: "账户与设置：Lin Chen" })).toHaveFocus();

      fireEvent.keyDown(window, { key: ",", metaKey: true });
      expect(document.getElementById("settings-pane")).not.toHaveAttribute("hidden");
      expect(screen.getByRole("button", { name: "关闭设置" })).toHaveFocus();
      fireEvent.click(screen.getByTestId("pane-scrim"));
      expect(document.getElementById("settings-pane")).toBeNull();
      expect(screen.queryByTestId("pane-scrim")).not.toBeInTheDocument();
    } finally {
      restoreMatchMedia();
    }
  });

  it("keeps the wide Todo inspector without the removed context aside", async () => {
    const restoreMatchMedia = installMatchMedia(1440);
    try {
      render(<App client={createClient().client} />);
      await screen.findByRole("button", { name: "账户与设置：Lin Chen" });

      const todoInspector = screen.getByRole("complementary", {
        name: "待办检查器",
      });
      expect(within(todoInspector).getByText("选择一条待办")).toBeInTheDocument();
      expect(screen.queryByRole("complementary", { name: "当前上下文" })).not.toBeInTheDocument();
      expect(screen.queryByTestId("pane-scrim")).not.toBeInTheDocument();
      expect(screen.getByRole("heading", { level: 1, name: "待办" })).toBeInTheDocument();
    } finally {
      restoreMatchMedia();
    }
  });
});
