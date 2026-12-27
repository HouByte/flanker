import { useCallback, useEffect, useRef, useState } from "react";
import {
  AVAILABLE_WORKBENCH_VIEWS,
  DEFAULT_SETTINGS_CATEGORY_ID,
  DEFAULT_WORKBENCH_VIEW_ID,
  getSettingsCategory,
  getWorkbenchView,
  isAvailableSettingsCategory,
  isAvailableWorkbenchView,
  visibleSettingsCategories,
  type SettingsCategory,
  type WorkbenchView,
} from "./app/navigation";
import {
  loadPreferences,
  savePreferences,
  type ThemeMode,
  type WorkbenchPreferences,
} from "./app/preferences";
import { useMediaQuery } from "./app/useMediaQuery";
import {
  windowChrome as defaultWindowChrome,
  type WindowChrome,
  type WindowPlatform,
} from "./app/windowChrome";
import {
  CommandPalette,
  type CommandPaletteCommand,
} from "./components/CommandPalette";
import { GlobalRail } from "./components/GlobalRail";
import { SettingsContent, SettingsPane } from "./components/SettingsPane";
import { ToastRegion, type ToastItem } from "./components/Toast";
import { Topbar } from "./components/Topbar";
import { WindowControls } from "./components/WindowControls";
import { TodoInspector } from "./todo/TodoInspector";
import { TodoWorkbench } from "./todo/TodoWorkbench";
import { useTodoController } from "./todo/useTodoController";
import { TranslationWorkbench } from "./translation/TranslationWorkbench";
import { updateResultNotice } from "./updater/state";
import { isWorkbenchError, WorkbenchError } from "./workbench/errors";
import type {
  ConnectionState,
  Session,
  WorkbenchClient,
} from "./workbench/client";
import { wailsClient } from "./workbench/wailsClient";

interface AppProps {
  client?: WorkbenchClient;
  windowChrome?: WindowChrome;
  initialPlatform?: WindowPlatform;
}

function fallbackConnectionError(error: unknown): WorkbenchError {
  if (isWorkbenchError(error)) {
    return error;
  }
  return new WorkbenchError(
    "bridge_unavailable",
    error instanceof Error && error.message ? error.message : "无法连接本地核心",
  );
}

export function App({
  client = wailsClient,
  windowChrome: chrome = defaultWindowChrome,
  initialPlatform,
}: AppProps) {
  const initialConnection =
    client.connectionState ?? ({ status: "connecting" } satisfies ConnectionState);

  const [connection, setConnection] = useState<ConnectionState>(initialConnection);
  const [session, setSession] = useState<Session | null>(() =>
    initialConnection.status === "ready" ? initialConnection.session : null,
  );
  const [preferences, setPreferences] = useState<WorkbenchPreferences>(() =>
    loadPreferences(),
  );
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [accountMenuOpen, setAccountMenuOpen] = useState(false);
  const [paletteOpen, setPaletteOpen] = useState(false);
  const [toasts, setToasts] = useState<ToastItem[]>([]);
  const [windowPlatform, setWindowPlatform] = useState<WindowPlatform | null>(
    initialPlatform ?? null,
  );
  const [windowMaximised, setWindowMaximised] = useState(false);

  const isNarrow = useMediaQuery("(max-width: 720px)");
  const isWide = useMediaQuery("(min-width: 1341px)");

  const toastSequenceRef = useRef(0);
  const updateResultShownRef = useRef(false);
  const toastTimersRef = useRef<number[]>([]);
  const paletteReturnFocusRef = useRef<HTMLElement | null>(null);
  const overlayReturnFocusRef = useRef<HTMLElement | null>(null);
  const overlayWasOpenRef = useRef(false);
  const todoInspectorReturnFocusRef = useRef<HTMLElement | null>(null);
  const todoInspectorWasOpenRef = useRef(false);

  useEffect(() => {
    let active = true;
    let unsubscribe: (() => void) | undefined;

    const applyConnection = (next: ConnectionState) => {
      if (!active) {
        return;
      }
      setConnection(next);
      if (next.status === "ready") {
        setSession(next.session);
      }
    };

    try {
      unsubscribe = client.subscribeConnection?.(applyConnection);
    } catch {
      unsubscribe = undefined;
    }

    client.session().then(
      (nextSession) => {
        if (!active) {
          return;
        }
        setSession(nextSession);
        setConnection({ status: "ready", session: nextSession });
      },
      (error: unknown) => {
        if (!active) {
          return;
        }
        setConnection({ status: "offline", error: fallbackConnectionError(error) });
      },
    );

    return () => {
      active = false;
      unsubscribe?.();
    };
  }, [client]);

  useEffect(() => {
    savePreferences(preferences);
  }, [preferences]);

  useEffect(() => {
    const root = document.documentElement;
    if (preferences.theme === "system") {
      root.removeAttribute("data-theme");
    } else {
      root.dataset.theme = preferences.theme;
    }
  }, [preferences.theme]);

  useEffect(() => {
    if (initialPlatform) {
      return;
    }
    let active = true;
    chrome.platform().then(
      (platform) => {
        if (active) {
          setWindowPlatform(platform);
        }
      },
      () => {
        if (active) {
          setWindowPlatform("other");
        }
      },
    );
    return () => {
      active = false;
    };
  }, [chrome, initialPlatform]);

  useEffect(
    () =>
      chrome.subscribeState((state) => {
        setWindowMaximised(state.maximised);
      }),
    [chrome],
  );

  useEffect(() => {
    const media =
      typeof window.matchMedia === "function"
        ? window.matchMedia("(prefers-color-scheme: dark)")
        : null;
    const applyBackground = () => {
      const dark =
        preferences.theme === "dark" ||
        (preferences.theme === "system" && (media?.matches ?? false));
      if (dark) {
        chrome.setBackgroundColour(0, 0, 0, 1);
      } else {
        chrome.setBackgroundColour(255, 255, 255, 1);
      }
    };
    applyBackground();
    if (
      preferences.theme !== "system" ||
      !media ||
      typeof media.addEventListener !== "function"
    ) {
      return;
    }
    media.addEventListener("change", applyBackground);
    return () => media.removeEventListener("change", applyBackground);
  }, [chrome, preferences.theme]);

  useEffect(() => {
    if (paletteOpen) {
      return;
    }
    const target = paletteReturnFocusRef.current;
    paletteReturnFocusRef.current = null;
    target?.focus();
  }, [paletteOpen]);

  useEffect(
    () => () => {
      toastTimersRef.current.forEach((timer) => window.clearTimeout(timer));
      toastTimersRef.current = [];
    },
    [],
  );

  const showToast = useCallback((message: string, durationMs = 4000) => {
    toastSequenceRef.current += 1;
    const id = toastSequenceRef.current;
    setToasts((current) => [...current.slice(-2), { id, message }]);
    const timer = window.setTimeout(() => {
      setToasts((current) => current.filter((toast) => toast.id !== id));
    }, durationMs);
    toastTimersRef.current.push(timer);
  }, []);

  useEffect(() => {
    if (!client.updateStatus) {
      return;
    }
    let active = true;
    client.updateStatus().then(
      (snapshot) => {
        const notice = snapshot.result ? updateResultNotice(snapshot.result) : null;
        if (active && notice && !updateResultShownRef.current) {
          updateResultShownRef.current = true;
          showToast(notice, 10000);
        }
      },
      () => undefined,
    );
    return () => {
      active = false;
    };
  }, [client, showToast]);

  const todo = useTodoController({
    client,
    session,
    connectionStatus: connection.status,
    notify: showToast,
  });

  const activeView = isAvailableWorkbenchView(preferences.activeView)
    ? preferences.activeView
    : DEFAULT_WORKBENCH_VIEW_ID;
  const selectedSettingsCategory = isAvailableSettingsCategory(
    preferences.selectedSettingsCategory,
  )
    ? preferences.selectedSettingsCategory
    : DEFAULT_SETTINGS_CATEGORY_ID;
  const isTodoView = !settingsOpen && activeView === "todos";
  const showTodoInspectorWide = isWide && isTodoView;
  const showTodoInspectorOverlay =
    !isWide && isTodoView && todo.inspectorOpen && todo.selectedId !== null;
  const showAside = showTodoInspectorWide;

  const openSettings = useCallback(
    (category?: SettingsCategory) => {
      if (isNarrow && !settingsOpen) {
        const active = document.activeElement;
        overlayReturnFocusRef.current =
          active instanceof HTMLElement && active !== document.body ? active : null;
        paletteReturnFocusRef.current = null;
      }
      setAccountMenuOpen(false);
      setPaletteOpen(false);
      setPreferences((current) => ({
        ...current,
        previousWorkbenchView: settingsOpen
          ? current.previousWorkbenchView
          : current.activeView,
        selectedSettingsCategory:
          category && isAvailableSettingsCategory(category)
            ? category
            : isAvailableSettingsCategory(current.selectedSettingsCategory)
              ? current.selectedSettingsCategory
              : DEFAULT_SETTINGS_CATEGORY_ID,
      }));
      setSettingsOpen(true);
    },
    [isNarrow, settingsOpen],
  );

  const navigateToView = useCallback((view: WorkbenchView) => {
    if (!isAvailableWorkbenchView(view)) {
      return;
    }
    setAccountMenuOpen(false);
    setPaletteOpen(false);
    setSettingsOpen(false);
    setPreferences((current) => ({ ...current, activeView: view }));
  }, []);

  const openModelSettings = useCallback(() => {
    setAccountMenuOpen(false);
    setPaletteOpen(false);
    setPreferences((current) => ({
      ...current,
      previousWorkbenchView: settingsOpen ? current.previousWorkbenchView : current.activeView,
      selectedSettingsCategory: "models",
    }));
    setSettingsOpen(true);
  }, [settingsOpen]);

  const returnToWorkbench = useCallback(() => {
    setSettingsOpen(false);
    setPreferences((current) => ({
      ...current,
      activeView: isAvailableWorkbenchView(current.previousWorkbenchView)
        ? current.previousWorkbenchView
        : DEFAULT_WORKBENCH_VIEW_ID,
    }));
  }, []);

  const changeTheme = useCallback((theme: ThemeMode) => {
    setPreferences((current) => ({ ...current, theme }));
  }, []);

  const toggleNav = useCallback(() => {
    setPreferences((current) => ({
      ...current,
      navCollapsed: !current.navCollapsed,
    }));
  }, []);

  const minimiseWindow = useCallback(() => {
    chrome.minimise();
  }, [chrome]);

  const toggleMaximiseWindow = useCallback(() => {
    chrome.toggleMaximise();
  }, [chrome]);

  const hideWindowToTray = useCallback(() => {
    chrome.hideToTray();
  }, [chrome]);

  const selectSettingsCategory = useCallback((category: SettingsCategory) => {
    if (!isAvailableSettingsCategory(category)) {
      return;
    }
    setPreferences((current) => ({
      ...current,
      selectedSettingsCategory: category,
    }));
  }, []);

  const selectTodoAction = todo.selectTodo;
  const closeInspectorAction = todo.closeInspector;

  useEffect(() => {
    return client.subscribeDesktopCommand?.((command) => {
      if (command.type === "open-settings") {
        openSettings(
          command.category && isAvailableSettingsCategory(command.category)
            ? command.category
            : undefined,
        );
        return;
      }
      if (command.type === "open-todos") {
        navigateToView("todos");
        return;
      }
      navigateToView("todos");
      selectTodoAction(command.todoId);
    });
  }, [client, navigateToView, openSettings, selectTodoAction]);

  const openPalette = useCallback(() => {
    paletteReturnFocusRef.current =
      document.activeElement instanceof HTMLElement ? document.activeElement : null;
    setAccountMenuOpen(false);
    setPaletteOpen(true);
  }, []);

  const closePalette = useCallback(() => {
    setPaletteOpen(false);
  }, []);

  const todoInspectorOpen = todo.inspectorOpen;

  const handleSelectTodo = useCallback(
    (id: string, opener: HTMLElement) => {
      if (!todoInspectorOpen) {
        todoInspectorReturnFocusRef.current = opener;
      }
      setAccountMenuOpen(false);
      setPaletteOpen(false);
      selectTodoAction(id);
    },
    [selectTodoAction, todoInspectorOpen],
  );

  const closeTodoInspector = useCallback(() => {
    closeInspectorAction();
  }, [closeInspectorAction]);

  useEffect(() => {
    if (showTodoInspectorOverlay) {
      todoInspectorWasOpenRef.current = true;
      return;
    }
    if (!todoInspectorWasOpenRef.current) {
      return;
    }
    todoInspectorWasOpenRef.current = false;
    const recorded = todoInspectorReturnFocusRef.current;
    todoInspectorReturnFocusRef.current = null;
    if (!isTodoView) {
      return;
    }
    const fallback = document.querySelector<HTMLElement>(".todo-workbench");
    const target = recorded && recorded.isConnected ? recorded : fallback;
    target?.focus();
  }, [isTodoView, showTodoInspectorOverlay]);

  useEffect(() => {
    const handleKeyDown = (event: KeyboardEvent) => {
      const modified = event.metaKey || event.ctrlKey;
      if (modified && !event.altKey && event.key.toLowerCase() === "k") {
        event.preventDefault();
        if (paletteOpen) {
          setPaletteOpen(false);
        } else {
          paletteReturnFocusRef.current =
            document.activeElement instanceof HTMLElement
              ? document.activeElement
              : null;
          setAccountMenuOpen(false);
          setPaletteOpen(true);
        }
        return;
      }
      if (modified && !event.altKey && event.key === ",") {
        event.preventDefault();
        openSettings();
        return;
      }
      if (event.key !== "Escape") {
        return;
      }
      if (paletteOpen) {
        setPaletteOpen(false);
        return;
      }
      if (accountMenuOpen) {
        setAccountMenuOpen(false);
        return;
      }
      if (showTodoInspectorOverlay) {
        closeTodoInspector();
        return;
      }
      if (isNarrow && settingsOpen) {
        returnToWorkbench();
      }
    };

    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, [
    accountMenuOpen,
    closeTodoInspector,
    isNarrow,
    openSettings,
    paletteOpen,
    returnToWorkbench,
    settingsOpen,
    showTodoInspectorOverlay,
  ]);

  const currentView = getWorkbenchView(activeView);
  const currentCategory = getSettingsCategory(selectedSettingsCategory);
  const topbarTitle = settingsOpen ? currentCategory.label : currentView.label;
  const topbarBreadcrumb = settingsOpen
    ? "Flanker / 设置"
    : "Flanker / 工作台";

  const showSettingsPane = settingsOpen;
  const showOverlay = isNarrow && settingsOpen;

  useEffect(() => {
    if (showOverlay) {
      overlayWasOpenRef.current = true;
      return;
    }
    if (!overlayWasOpenRef.current) {
      return;
    }
    overlayWasOpenRef.current = false;
    const recorded = overlayReturnFocusRef.current;
    overlayReturnFocusRef.current = null;
    const target =
      recorded && recorded.isConnected
        ? recorded
        : document.querySelector<HTMLElement>(".rail-account");
    target?.focus();
  }, [showOverlay]);

  const shellClasses = ["workbench"];
  if (preferences.navCollapsed) {
    shellClasses.push("nav-collapsed");
  }
  if (isNarrow) {
    shellClasses.push("is-narrow");
  }
  if (settingsOpen) {
    shellClasses.push("settings-shell");
  }
  if (!isNarrow && showSettingsPane) {
    shellClasses.push("has-settings");
  }
  if (showAside) {
    shellClasses.push("has-aside");
  }

  const closeOverlay = () => {
    returnToWorkbench();
  };

  const paletteCommands: CommandPaletteCommand[] = [
    ...AVAILABLE_WORKBENCH_VIEWS.map((view) => ({
      id: `view-${view.id}`,
      label: view.label,
      group: "页面",
      icon: view.icon,
      keywords: `${view.id} 打开 切换`,
      run: () => navigateToView(view.id),
    })),
    ...visibleSettingsCategories().map((category) => ({
      id: `settings-${category.id}`,
      label: `设置：${category.label}`,
      group: "设置",
      icon: category.icon,
      keywords: `${category.id} ${category.label} 打开设置`,
      run: () => openSettings(category.id),
    })),
    {
      id: "open-settings",
      label: "打开设置",
      group: "设置",
      icon: "settings",
      keywords: "settings 常规 配置",
      run: () => openSettings(),
    },
    ...(isNarrow
      ? []
      : [
          {
            id: "toggle-nav",
            label: "切换全局导航",
            group: "布局",
            icon: "panel-left" as const,
            keywords: "收起 展开 侧栏 nav",
            run: toggleNav,
          },
        ]),
  ];

  const windowControls =
    windowPlatform === "windows" ? (
      <WindowControls
        maximised={windowMaximised}
        onMinimise={minimiseWindow}
        onToggleMaximise={toggleMaximiseWindow}
        onClose={hideWindowToTray}
      />
    ) : undefined;

  return (
    <div
      className={shellClasses.join(" ")}
      data-platform={windowPlatform ?? undefined}
    >
      {!settingsOpen && (
        <GlobalRail
          session={session}
          connection={connection}
          activeView={activeView}
          settingsOpen={settingsOpen}
          navCollapsed={preferences.navCollapsed}
          forceCompact={isNarrow}
          hideBrand={windowPlatform === "macos"}
          todoIncompleteCount={todo.incompleteCount}
          accountMenuOpen={accountMenuOpen}
          onAccountMenuOpenChange={setAccountMenuOpen}
          onToggleNav={toggleNav}
          onSelectView={navigateToView}
          onOpenSettings={() => openSettings()}
        />
      )}

      {settingsOpen && (
        <SettingsPane
          visible={showSettingsPane}
          trapFocus={isNarrow && showSettingsPane}
          selectedCategory={selectedSettingsCategory}
          onSelectCategory={selectSettingsCategory}
          onReturn={returnToWorkbench}
          onClose={isNarrow && settingsOpen ? returnToWorkbench : undefined}
        />
      )}

      <main className="workbench-main">
        <Topbar
          breadcrumb={topbarBreadcrumb}
          title={topbarTitle}
          connection={connection}
          hideHeading={settingsOpen}
          windowControls={windowControls}
          onToggleMaximise={
            windowPlatform === "windows" ? toggleMaximiseWindow : undefined
          }
          onOpenPalette={openPalette}
        />
        <div className="workbench-scroll" id="workbench-content">
          {settingsOpen ? (
            <SettingsContent
              category={selectedSettingsCategory}
              client={client}
              notify={showToast}
              theme={preferences.theme}
              onThemeChange={changeTheme}
            />
          ) : activeView === "translate" ? (
            <TranslationWorkbench
              client={client}
              connection={connection}
              notify={showToast}
              onOpenModelSettings={openModelSettings}
            />
          ) : (
            <TodoWorkbench
              controller={todo}
              connection={connection}
              notify={showToast}
              onSelectTodo={handleSelectTodo}
            />
          )}
        </div>
      </main>

      {showTodoInspectorWide && (
        <TodoInspector
          key={todo.selectedId ?? "todo-inspector-empty"}
          controller={todo}
          overlay={false}
          userName={session?.user.display_name}
        />
      )}

      {showTodoInspectorOverlay && (
        <>
          <div
            className="todo-inspector-scrim"
            data-testid="todo-inspector-scrim"
            aria-hidden="true"
            onClick={closeTodoInspector}
          />
          <TodoInspector
            key={todo.selectedId ?? "todo-inspector-empty"}
            controller={todo}
            overlay
            userName={session?.user.display_name}
            onClose={closeTodoInspector}
          />
        </>
      )}

      {showOverlay && (
        <div
          className="pane-scrim"
          data-testid="pane-scrim"
          aria-hidden="true"
          onClick={closeOverlay}
        />
      )}

      <CommandPalette
        open={paletteOpen}
        commands={paletteCommands}
        onClose={closePalette}
      />

      <ToastRegion
        toasts={toasts}
        onDismiss={(id) =>
          setToasts((current) => current.filter((toast) => toast.id !== id))
        }
      />
    </div>
  );
}
