import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type Dispatch,
  type SetStateAction,
} from "react";
import {
  SETTINGS_CATEGORIES,
  WORKBENCH_VIEWS,
  getSettingsCategory,
  getWorkbenchView,
  type SettingsCategory,
  type WorkbenchView,
} from "./app/navigation";
import {
  loadPreferences,
  savePreferences,
  type WorkbenchPreferences,
} from "./app/preferences";
import { useMediaQuery } from "./app/useMediaQuery";
import {
  CommandPalette,
  type CommandPaletteCommand,
} from "./components/CommandPalette";
import {
  EMPTY_CONVERSATION_DATA,
  RECENT_SECTION_ID,
  findConversationLocation,
  type ConversationData,
} from "./app/conversation";
import { ConversationPane } from "./components/ConversationPane";
import { ContextAside } from "./components/ContextAside";
import { GlobalRail } from "./components/GlobalRail";
import { PlaceholderView } from "./components/PlaceholderView";
import { SettingsContent, SettingsPane } from "./components/SettingsPane";
import { ToastRegion, type ToastItem } from "./components/Toast";
import { Topbar, type PanelToggle } from "./components/Topbar";
import { TodoInspector } from "./todo/TodoInspector";
import { TodoWorkbench } from "./todo/TodoWorkbench";
import { useTodoController } from "./todo/useTodoController";
import { isWorkbenchError, WorkbenchError } from "./workbench/errors";
import type {
  ConnectionState,
  Session,
  WorkbenchClient,
} from "./workbench/client";
import { wailsClient } from "./workbench/wailsClient";

interface AppProps {
  client?: WorkbenchClient;
  conversationData?: ConversationData;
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

function updatePreferences(
  setter: Dispatch<SetStateAction<WorkbenchPreferences>>,
  patch: Partial<WorkbenchPreferences>,
) {
  setter((current) => ({ ...current, ...patch }));
}

export function App({
  client = wailsClient,
  conversationData = EMPTY_CONVERSATION_DATA,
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
  const [expandedGroupId, setExpandedGroupId] = useState<string | null>(
    () =>
      conversationData.folders[0]?.id ??
      (conversationData.recent.length > 0 ? RECENT_SECTION_ID : null),
  );
  const [selectedConversationId, setSelectedConversationId] = useState<string | null>(
    null,
  );

  const isNarrow = useMediaQuery("(max-width: 720px)");
  const isWide = useMediaQuery("(min-width: 1341px)");

  const toastSequenceRef = useRef(0);
  const toastTimersRef = useRef<number[]>([]);
  const paletteReturnFocusRef = useRef<HTMLElement | null>(null);
  const panelToggleRef = useRef<HTMLButtonElement>(null);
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

  const showToast = useCallback((message: string) => {
    toastSequenceRef.current += 1;
    const id = toastSequenceRef.current;
    setToasts((current) => [...current.slice(-2), { id, message }]);
    const timer = window.setTimeout(() => {
      setToasts((current) => current.filter((toast) => toast.id !== id));
    }, 4000);
    toastTimersRef.current.push(timer);
  }, []);

  const todo = useTodoController({
    client,
    session,
    connectionStatus: connection.status,
    notify: showToast,
  });
  const isTodoView = !settingsOpen && preferences.activeView === "todos";
  const showTodoInspectorWide = isWide && isTodoView;
  const showTodoInspectorOverlay =
    !isWide && isTodoView && todo.inspectorOpen && todo.selectedId !== null;
  const showContextAside =
    isWide && !settingsOpen && preferences.activeView !== "conversation" && !isTodoView;
  const showAside = showTodoInspectorWide || showContextAside;

  const openSettings = useCallback(
    (category?: SettingsCategory) => {
      if (isNarrow && !settingsOpen) {
        const active = document.activeElement;
        overlayReturnFocusRef.current =
          active instanceof HTMLElement && active !== document.body
            ? active
            : panelToggleRef.current;
        paletteReturnFocusRef.current = null;
      }
      setAccountMenuOpen(false);
      setPaletteOpen(false);
      setPreferences((current) => ({
        ...current,
        previousWorkbenchView: settingsOpen
          ? current.previousWorkbenchView
          : current.activeView,
        ...(category ? { selectedSettingsCategory: category } : {}),
      }));
      setSettingsOpen(true);
    },
    [isNarrow, settingsOpen],
  );

  const navigateToView = useCallback(
    (view: WorkbenchView) => {
      if (
        isNarrow &&
        view === "conversation" &&
        !preferences.conversationCollapsed
      ) {
        const active = document.activeElement;
        overlayReturnFocusRef.current =
          active instanceof HTMLElement && active !== document.body ? active : null;
        paletteReturnFocusRef.current = null;
      }
      setAccountMenuOpen(false);
      setPaletteOpen(false);
      setSettingsOpen(false);
      setPreferences((current) => ({ ...current, activeView: view }));
    },
    [isNarrow, preferences.conversationCollapsed],
  );

  const returnToWorkbench = useCallback(() => {
    setSettingsOpen(false);
    setPreferences((current) => ({
      ...current,
      activeView: current.previousWorkbenchView,
    }));
  }, []);

  const toggleNav = useCallback(() => {
    setPreferences((current) => ({
      ...current,
      navCollapsed: !current.navCollapsed,
    }));
  }, []);

  const toggleConversationPane = useCallback(() => {
    setPreferences((current) => ({
      ...current,
      conversationCollapsed: !current.conversationCollapsed,
    }));
  }, []);

  const toggleSettingsPane = useCallback(() => {
    setPreferences((current) => ({
      ...current,
      settingsCollapsed: !current.settingsCollapsed,
    }));
  }, []);

  const handlePanelToggle = useCallback(() => {
    if (isNarrow) {
      overlayReturnFocusRef.current = panelToggleRef.current;
    }
    if (settingsOpen) {
      toggleSettingsPane();
    } else {
      toggleConversationPane();
    }
  }, [
    isNarrow,
    settingsOpen,
    toggleConversationPane,
    toggleSettingsPane,
  ]);

  const selectSettingsCategory = useCallback((category: SettingsCategory) => {
    setPreferences((current) => ({
      ...current,
      selectedSettingsCategory: category,
    }));
  }, []);

  const handleSelectConversation = useCallback(
    (entry: { id: string }) => {
      setSelectedConversationId(entry.id);
    },
    [],
  );

  const openPalette = useCallback(() => {
    paletteReturnFocusRef.current =
      document.activeElement instanceof HTMLElement ? document.activeElement : null;
    setAccountMenuOpen(false);
    setPaletteOpen(true);
  }, []);

  const closePalette = useCallback(() => {
    setPaletteOpen(false);
  }, []);

  const handleShowHelp = useCallback(() => {
    showToast("帮助中心尚未接入；当前版本仅提供本地工作台交互骨架。");
  }, [showToast]);

  const todoInspectorOpen = todo.inspectorOpen;
  const selectTodoAction = todo.selectTodo;
  const closeInspectorAction = todo.closeInspector;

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
      if (isNarrow && settingsOpen && !preferences.settingsCollapsed) {
        setPreferences((current) => ({ ...current, settingsCollapsed: true }));
        return;
      }
      if (
        isNarrow &&
        !settingsOpen &&
        preferences.activeView === "conversation" &&
        !preferences.conversationCollapsed
      ) {
        setPreferences((current) => ({ ...current, conversationCollapsed: true }));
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
    preferences.activeView,
    preferences.conversationCollapsed,
    preferences.settingsCollapsed,
    settingsOpen,
    showTodoInspectorOverlay,
  ]);

  const currentView = getWorkbenchView(preferences.activeView);
  const currentCategory = getSettingsCategory(preferences.selectedSettingsCategory);
  const workspaceName = session?.workspace.name ?? "本地工作台";
  const topbarTitle = settingsOpen ? currentCategory.label : currentView.label;
  const selectedConversation = findConversationLocation(
    conversationData,
    selectedConversationId,
  );
  let topbarBreadcrumb = `${workspaceName} / 工作台`;
  if (settingsOpen) {
    topbarBreadcrumb = `${workspaceName} / 设置`;
  } else if (preferences.activeView === "conversation") {
    topbarBreadcrumb = selectedConversation
      ? `${selectedConversation.groupLabel} / ${selectedConversation.entry.title}`
      : `${workspaceName} / 对话`;
  }

  const showConversationPane =
    preferences.activeView === "conversation" &&
    !settingsOpen &&
    !preferences.conversationCollapsed;
  const showSettingsPane = settingsOpen && !preferences.settingsCollapsed;
  const showOverlay =
    isNarrow && (showConversationPane || showSettingsPane);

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
      recorded && recorded.isConnected ? recorded : panelToggleRef.current;
    target?.focus();
  }, [showOverlay]);

  let panelToggle: PanelToggle | undefined;
  if (settingsOpen) {
    panelToggle = {
      controlsId: "settings-pane",
      expanded: !preferences.settingsCollapsed,
      label: preferences.settingsCollapsed ? "展开设置分类栏" : "收起设置分类栏",
      onToggle: handlePanelToggle,
    };
  } else if (preferences.activeView === "conversation") {
    panelToggle = {
      controlsId: "conversation-pane",
      expanded: !preferences.conversationCollapsed,
      label: preferences.conversationCollapsed
        ? "展开项目与会话栏"
        : "收起项目与会话栏",
      onToggle: handlePanelToggle,
    };
  }

  const shellClasses = ["workbench"];
  if (preferences.navCollapsed) {
    shellClasses.push("nav-collapsed");
  }
  if (isNarrow) {
    shellClasses.push("is-narrow");
  }
  if (!isNarrow && showConversationPane) {
    shellClasses.push("has-conversation");
  }
  if (!isNarrow && showSettingsPane) {
    shellClasses.push("has-settings");
  }
  if (showAside) {
    shellClasses.push("has-aside");
  }

  const closeOverlay = () => {
    if (settingsOpen) {
      updatePreferences(setPreferences, { settingsCollapsed: true });
    } else {
      updatePreferences(setPreferences, { conversationCollapsed: true });
    }
  };

  const paletteCommands: CommandPaletteCommand[] = [
    ...WORKBENCH_VIEWS.map((view) => ({
      id: `view-${view.id}`,
      label: view.label,
      group: "页面",
      icon: view.icon,
      keywords: `${view.id} 打开 切换`,
      run: () => navigateToView(view.id),
    })),
    ...SETTINGS_CATEGORIES.map((category) => ({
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
            icon: "panel-collapse" as const,
            keywords: "收起 展开 侧栏 nav",
            run: toggleNav,
          },
        ]),
    ...(!settingsOpen && preferences.activeView === "conversation"
      ? [
          {
            id: "toggle-conversation",
            label: "切换项目与会话栏",
            group: "布局",
            icon: "conversation" as const,
            keywords: "会话 侧栏 收起 展开",
            run: () => {
              if (isNarrow) {
                overlayReturnFocusRef.current = panelToggleRef.current;
                paletteReturnFocusRef.current = null;
              }
              toggleConversationPane();
            },
          },
        ]
      : []),
    ...(settingsOpen
      ? [
          {
            id: "toggle-settings",
            label: "切换设置分类栏",
            group: "布局",
            icon: "settings" as const,
            keywords: "设置 分类 侧栏 收起 展开",
            run: () => {
              if (isNarrow) {
                overlayReturnFocusRef.current = panelToggleRef.current;
                paletteReturnFocusRef.current = null;
              }
              toggleSettingsPane();
            },
          },
        ]
      : []),
  ];

  return (
    <div className={shellClasses.join(" ")}>
      <GlobalRail
        session={session}
        connection={connection}
        activeView={preferences.activeView}
        settingsOpen={settingsOpen}
        navCollapsed={preferences.navCollapsed}
        forceCompact={isNarrow}
        todoIncompleteCount={todo.incompleteCount}
        accountMenuOpen={accountMenuOpen}
        onAccountMenuOpenChange={setAccountMenuOpen}
        onToggleNav={toggleNav}
        onSelectView={navigateToView}
        onOpenSettings={() => openSettings()}
        onShowHelp={handleShowHelp}
      />

      {preferences.activeView === "conversation" && (
        <ConversationPane
          visible={showConversationPane}
          data={conversationData}
          trapFocus={isNarrow && showConversationPane}
          expandedGroupId={expandedGroupId}
          onExpandedGroupChange={setExpandedGroupId}
          selectedConversationId={selectedConversationId}
          onSelectConversation={handleSelectConversation}
          onClose={
            isNarrow && showConversationPane
              ? () => updatePreferences(setPreferences, { conversationCollapsed: true })
              : undefined
          }
        />
      )}

      {settingsOpen && (
        <SettingsPane
          visible={showSettingsPane}
          trapFocus={isNarrow && showSettingsPane}
          selectedCategory={preferences.selectedSettingsCategory}
          onSelectCategory={selectSettingsCategory}
          onReturn={returnToWorkbench}
          onClose={
            isNarrow && showSettingsPane
              ? () => updatePreferences(setPreferences, { settingsCollapsed: true })
              : undefined
          }
        />
      )}

      <main className="workspace-main">
        <Topbar
          breadcrumb={topbarBreadcrumb}
          title={topbarTitle}
          connection={connection}
          panelToggle={panelToggle}
          panelToggleRef={panelToggleRef}
          returnAction={
            settingsOpen && preferences.settingsCollapsed
              ? { label: "返回工作台", onClick: returnToWorkbench }
              : undefined
          }
          onOpenPalette={openPalette}
        />
        <div className="workspace-scroll" id="workspace-content">
          {settingsOpen ? (
            <SettingsContent
              category={preferences.selectedSettingsCategory}
              session={session}
              connection={connection}
            />
          ) : preferences.activeView === "todos" ? (
            <TodoWorkbench
              controller={todo}
              connection={connection}
              notify={showToast}
              onSelectTodo={handleSelectTodo}
            />
          ) : (
            <PlaceholderView
              view={preferences.activeView}
              session={session}
              connection={connection}
            />
          )}
        </div>
      </main>

      {showContextAside && <ContextAside session={session} connection={connection} />}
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
