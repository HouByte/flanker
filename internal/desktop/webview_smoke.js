void (async () => {
  const EVENT_NAME = "flanker:webview-smoke";
  const PROGRESS_EVENT = "flanker:webview-smoke-progress";
  const PREFERENCE_STORAGE_KEY = "flanker.workbench.preferences.v1";
  const checks = {};
  const report = { ok: false, checks, error: "" };

  let preferenceSnapshot = { available: false, existed: false, raw: null };
  try {
    if (window.localStorage) {
      const raw = window.localStorage.getItem(PREFERENCE_STORAGE_KEY);
      preferenceSnapshot = { available: true, existed: raw !== null, raw };
    }
  } catch (error) {
    preferenceSnapshot = { available: false, existed: false, raw: null };
  }

  function restorePreferences() {
    if (!preferenceSnapshot.available) {
      return false;
    }
    try {
      if (preferenceSnapshot.existed) {
        window.localStorage.setItem(PREFERENCE_STORAGE_KEY, preferenceSnapshot.raw);
        return window.localStorage.getItem(PREFERENCE_STORAGE_KEY) === preferenceSnapshot.raw;
      }
      window.localStorage.removeItem(PREFERENCE_STORAGE_KEY);
      return window.localStorage.getItem(PREFERENCE_STORAGE_KEY) === null;
    } catch (error) {
      return false;
    }
  }

  function progress(step) {
    try {
      if (window.runtime && typeof window.runtime.EventsEmit === "function") {
        window.runtime.EventsEmit(PROGRESS_EVENT, step);
      }
    } catch (error) {
      // Progress reporting must never change the smoke outcome.
    }
  }

  function emitReport() {
    try {
      if (window.runtime && typeof window.runtime.EventsEmit === "function") {
        window.runtime.EventsEmit(EVENT_NAME, JSON.stringify(report));
      }
    } catch (error) {
      console.error("webview smoke report failed", error);
    }
  }

  async function microtasks(rounds = 4) {
    for (let index = 0; index < rounds; index += 1) {
      await Promise.resolve();
    }
  }

  function waitFor(predicate, timeoutMs, label) {
    return new Promise((resolve, reject) => {
      let settled = false;
      let observer;
      let deadlineTimer;
      const finish = (error, value) => {
        if (settled) {
          return;
        }
        settled = true;
        observer?.disconnect();
        if (deadlineTimer) {
          clearTimeout(deadlineTimer);
        }
        if (error) {
          reject(error);
        } else {
          resolve(value);
        }
      };
      const check = () => {
        try {
          const value = predicate();
          if (value) {
            finish(null, value);
          }
        } catch (error) {
          // The DOM may be between renders; a later mutation can satisfy the check.
        }
      };
      observer = new MutationObserver(check);
      observer.observe(document.documentElement, {
        subtree: true,
        childList: true,
        attributes: true,
        characterData: true,
      });
      deadlineTimer = setTimeout(() => {
        check();
        finish(new Error(`timeout waiting for ${label}`));
      }, timeoutMs);
      check();
    });
  }

  function requireCheck(name, condition, message) {
    const passed = Boolean(condition);
    checks[name] = passed;
    if (!passed) {
      throw new Error(message || `check failed: ${name}`);
    }
  }

  function keyEvent(key, options = {}) {
    const event = new KeyboardEvent("keydown", {
      key,
      code: options.code || key,
      bubbles: true,
      cancelable: true,
      metaKey: Boolean(options.metaKey),
      ctrlKey: Boolean(options.ctrlKey),
      altKey: Boolean(options.altKey),
      shiftKey: Boolean(options.shiftKey),
    });
    try {
      Object.defineProperty(event, "isComposing", { value: Boolean(options.isComposing) });
    } catch (error) {
      // Some WebKit builds expose isComposing through the constructor.
    }
    try {
      Object.defineProperty(event, "keyCode", { value: options.keyCode ?? 0 });
    } catch (error) {
      // keyCode is only used for IME compatibility checks.
    }
    return event;
  }

  function setNativeInputValue(element, value) {
    const prototype =
      element instanceof HTMLTextAreaElement
        ? HTMLTextAreaElement.prototype
        : HTMLInputElement.prototype;
    const setter = Object.getOwnPropertyDescriptor(prototype, "value")?.set;
    if (!setter) {
      throw new Error("native input value setter is unavailable");
    }
    setter.call(element, value);
    element.dispatchEvent(new Event("input", { bubbles: true }));
  }

  function buttonByLabel(label) {
    return Array.from(document.querySelectorAll("button")).find((button) =>
      (button.getAttribute("aria-label") || button.textContent || "").includes(label),
    );
  }

  function navButton(label) {
    return document.querySelector(`.rail-nav-item[aria-label="${label}"]`);
  }

  function workbench() {
    return document.querySelector(".workbench");
  }

  function isPanelLeftIcon(icon) {
    if (!icon) {
      return false;
    }
    const rect = icon.querySelector("rect");
    const paths = icon.querySelectorAll("path");
    const path = paths.length === 1 ? paths[0].getAttribute("d") || "" : "";
    const transform = getComputedStyle(icon).transform;
    return (
      rect?.getAttribute("x") === "3" &&
      rect?.getAttribute("y") === "4" &&
      rect?.getAttribute("width") === "18" &&
      rect?.getAttribute("height") === "16" &&
      path.replace(/\s+/g, " ") === "M9 4v16" &&
      (transform === "none" || transform === "matrix(1, 0, 0, 1, 0, 0)")
    );
  }

  function clickButton(label) {
    const button = buttonByLabel(label);
    if (!button) {
      throw new Error(`button not found: ${label}`);
    }
    button.click();
    return button;
  }

  async function openSettingsFromAccountMenu(label = "account menu for settings") {
    clickButton("账户与设置");
    const menu = await waitFor(
      () => document.querySelector("#account-menu"),
      3000,
      label,
    );
    const settingsItem = Array.from(menu.querySelectorAll('[role="menuitem"]')).find(
      (item) => (item.textContent || "").includes("设置"),
    );
    if (!settingsItem) {
      throw new Error("settings item not found in account menu");
    }
    settingsItem.click();
    await waitFor(() => document.querySelector(".settings-view"), 3000, "settings view");
  }

  function rowByTitle(title) {
    return Array.from(document.querySelectorAll(".todo-row")).find((row) =>
      (row.querySelector(".todo-row-title")?.textContent || "").includes(title),
    );
  }

  function readPreferences() {
    try {
      return JSON.parse(localStorage.getItem("flanker.workbench.preferences.v1") || "{}");
    } catch (error) {
      return {};
    }
  }

  let requestSequence = 0;
  async function invokeApp(request) {
    if (!window.go?.desktop?.App?.Invoke) {
      throw new Error("Wails App.Invoke binding is unavailable");
    }
    const raw = await window.go.desktop.App.Invoke(JSON.stringify(request));
    const envelope = JSON.parse(raw);
    if (envelope.error) {
      throw new Error(`${envelope.error.code || "error"}: ${envelope.error.message || "invoke failed"}`);
    }
    return envelope.data;
  }

  async function createScrollFixtures(workspaceID) {
    for (let index = 0; index < 24; index += 1) {
      requestSequence += 1;
      await invokeApp({
        request_id: `req-smoke-scroll-${requestSequence}`,
        workspace_id: workspaceID,
        capability: "todo.create",
        idempotency_key: `smoke-scroll-${index}`,
        input: { title: `滚动测试 ${String(index).padStart(2, "0")}` },
      });
    }
  }

  try {
    progress("script-started");
    await waitFor(() => window.runtime, 10000, "Wails runtime");
    progress("runtime-ready");
    await waitFor(
      () => window.go?.desktop?.App?.Invoke && document.querySelector("#root"),
      10000,
      "Wails bindings and React root",
    );
    progress("bindings-and-root-ready");
    await waitFor(
      () => {
        const status = document.querySelector(".rail-status");
        return status && (status.getAttribute("aria-label") || "").includes("本地核心已连接");
      },
      15000,
      "local core connection",
    );
    progress("core-connected");
    checks.connection_ready = true;

    await waitFor(() => workbench(), 10000, "workbench shell");
    if (workbench().classList.contains("nav-collapsed")) {
      clickButton("展开全局导航");
      await waitFor(() => !workbench().classList.contains("nav-collapsed"), 3000, "navigation expansion for shell checks");
    }
    const environment = await window.runtime.Environment();
    const rawPlatform = String(environment?.platform || "").toLowerCase();
    const expectedPlatform = rawPlatform === "darwin" ? "macos" : rawPlatform;
    await waitFor(
      () => workbench()?.dataset.platform === expectedPlatform,
      3000,
      "resolved window platform shell",
    );
    requireCheck(
      "platform_shell",
      (expectedPlatform === "macos" || expectedPlatform === "windows") &&
        workbench()?.dataset.platform === expectedPlatform,
      `platform shell did not match runtime platform ${rawPlatform}`,
    );
    const brand = document.querySelector(".rail-brand");
    const brandVisible = Boolean(
      brand && !brand.hidden && getComputedStyle(brand).display !== "none",
    );
    const brandExpected = expectedPlatform !== "macos";
    requireCheck(
      "platform_brand_visibility",
      brandVisible === brandExpected,
      `brand visibility was ${brandVisible}, expected ${brandExpected} on ${expectedPlatform}`,
    );
    const controls = document.querySelector(".window-controls");
    const controlButtons = controls ? Array.from(controls.querySelectorAll("button")) : [];
    const controlLabels = controlButtons.map((button) => button.getAttribute("aria-label") || "");
    const topbar = document.querySelector(".topbar");
    const expectedWindowsControls = expectedPlatform === "windows";
    const windowControlsCorrect = expectedWindowsControls
      ? Boolean(
          controls &&
            controlButtons.length === 3 &&
            controlButtons.every((button) => button.querySelector("svg")) &&
            controlLabels[0] === "最小化窗口" &&
            (controlLabels[1] === "最大化窗口" || controlLabels[1] === "还原窗口") &&
            controlLabels[2] === "关闭窗口" &&
            topbar?.classList.contains("has-window-controls"),
        )
      : controls === null && !topbar?.classList.contains("has-window-controls");
    requireCheck(
      "window_controls_presence",
      windowControlsCorrect,
      `window controls did not match ${expectedPlatform}`,
    );
    const railPanelIcon = buttonByLabel("收起全局导航")?.querySelector("svg");
    window.dispatchEvent(keyEvent("k", { code: "KeyK", metaKey: true }));
    const panelPalette = await waitFor(
      () => document.querySelector(".command-palette [role=\"dialog\"]"),
      3000,
      "command palette for panel icon",
    );
    await microtasks(6);
    const navToggleOption = Array.from(
      panelPalette.querySelectorAll('[role="option"]'),
    ).find((option) => (option.textContent || "").includes("切换全局导航"));
    const palettePanelIcon = navToggleOption?.querySelector("svg");
    requireCheck(
      "panel_left_icon",
      isPanelLeftIcon(railPanelIcon) && isPanelLeftIcon(palettePanelIcon),
      "rail and command palette did not share the arrowless panel-left icon",
    );
    window.dispatchEvent(keyEvent("Escape", { code: "Escape" }));
    await waitFor(
      () => !document.querySelector(".command-palette"),
      3000,
      "command palette close after panel icon check",
    );

    const todoNav = navButton("待办");
    await waitFor(() => todoNav && !todoNav.disabled, 10000, "Todo navigation button");
    todoNav.click();
    await waitFor(() => document.querySelector("#todo-view-title"), 10000, "Todo view");

    const quickInput = await waitFor(
      () => document.querySelector('input[aria-label="快速记录待办"]'),
      10000,
      "quick create input",
    );
    quickInput.focus();
    quickInput.dispatchEvent(new CompositionEvent("compositionstart", { bubbles: true, data: "中文" }));
    setNativeInputValue(quickInput, "中文组合中");
    await microtasks();
    quickInput.dispatchEvent(
      keyEvent("Enter", { code: "Enter", isComposing: true, keyCode: 229 }),
    );
    await microtasks(8);
    const guardHeld =
      quickInput.value === "中文组合中" &&
      document.querySelector(".todo-quick-submit")?.textContent?.trim() !== "创建中…" &&
      !rowByTitle("中文组合中") &&
      !rowByTitle("中文待办");
    requireCheck("composition_guard", guardHeld, "Enter during IME composition created a Todo");
    quickInput.dispatchEvent(new CompositionEvent("compositionend", { bubbles: true, data: "中文组合中" }));
    setNativeInputValue(quickInput, "中文待办 #冒烟");
    await microtasks();
    quickInput.dispatchEvent(keyEvent("Enter", { code: "Enter", isComposing: false, keyCode: 13 }));
    await waitFor(() => {
      const row = rowByTitle("中文待办");
      const tag = row?.querySelector(".todo-row-tag .todo-tag-single-label");
      return (
        row &&
        tag?.textContent?.trim() === "冒烟" &&
        !(row.textContent || "").includes("#冒烟") &&
        quickInput.value === ""
      );
    }, 10000, "Unicode quick-created Todo with parsed tag");
    checks.quick_create_unicode = true;

    setNativeInputValue(quickInput, "未标记事项");
    await microtasks();
    quickInput.dispatchEvent(keyEvent("Enter", { code: "Enter", isComposing: false, keyCode: 13 }));
    await waitFor(
      () => rowByTitle("未标记事项") && quickInput.value === "",
      10000,
      "untagged Todo for filter verification",
    );

    const findTagFilter = () =>
      Array.from(document.querySelectorAll(".todo-filter-tag")).find(
        (button) =>
          button.querySelector(".todo-tag-single-label")?.textContent?.trim() === "冒烟",
      );
    const tagFilter = await waitFor(findTagFilter, 5000, "tag filter button");
    tagFilter.click();
    await waitFor(
      () => {
        const current = findTagFilter();
        return (
          current &&
          current.getAttribute("aria-pressed") === "true" &&
          rowByTitle("中文待办") &&
          !rowByTitle("未标记事项") &&
          (document.querySelector(".todo-active-filter")?.textContent || "").includes("冒烟") &&
          !(document.querySelector(".todo-active-filter")?.textContent || "").includes("#冒烟")
        );
      },
      5000,
      "tag filter result",
    );
    clickButton("清除筛选");
    await waitFor(
      () => rowByTitle("中文待办") && rowByTitle("未标记事项") && !document.querySelector(".todo-active-filter"),
      5000,
      "tag filter clear",
    );
    checks.tag_filter = true;
    progress("tag-filter-check-passed");

    const dragRow = rowByTitle("中文待办");
    const dragTitle = dragRow?.querySelector(".todo-row-title");
    const dragEvents = new Set();
    const dragTypes = [
      "pointerdown",
      "pointermove",
      "pointerup",
      "dragstart",
      "dragover",
      "drop",
      "dragend",
    ];
    if (dragRow && dragTitle) {
      const listeners = dragTypes.map((type) => {
        const handler = () => dragEvents.add(type);
        dragRow.addEventListener(type, handler);
        return [type, handler];
      });
      const pointerEvent = (type) => {
        if (typeof PointerEvent === "function") {
          try {
            return new PointerEvent(type, {
              bubbles: true,
              cancelable: true,
              pointerId: 1,
              pointerType: "mouse",
            });
          } catch (error) {
            // Fall back to a basic event when synthetic pointer construction is unsupported.
          }
        }
        return new MouseEvent(type, { bubbles: true, cancelable: true });
      };
      const dragEvent = (type) => {
        if (typeof DragEvent === "function") {
          try {
            return new DragEvent(type, { bubbles: true, cancelable: true });
          } catch (error) {
            // Fall back to a basic event when synthetic drag construction is unsupported.
          }
        }
        return new Event(type, { bubbles: true, cancelable: true });
      };
      dragRow.dispatchEvent(pointerEvent("pointerdown"));
      dragRow.dispatchEvent(pointerEvent("pointermove"));
      dragRow.dispatchEvent(pointerEvent("pointerup"));
      dragRow.dispatchEvent(dragEvent("dragstart"));
      dragRow.dispatchEvent(dragEvent("dragover"));
      dragRow.dispatchEvent(dragEvent("drop"));
      dragRow.dispatchEvent(dragEvent("dragend"));
      for (const [type, handler] of listeners) {
        dragRow.removeEventListener(type, handler);
      }
    }
    let selectedText = "";
    try {
      if (dragTitle) {
        const range = document.createRange();
        range.selectNodeContents(dragTitle);
        const selection = window.getSelection();
        selection.removeAllRanges();
        selection.addRange(range);
        selectedText = selection.toString();
        selection.removeAllRanges();
      }
    } catch (error) {
      selectedText = "";
    }
    requireCheck(
      "drag_pointer_selection",
      Boolean(
        dragRow &&
          dragTitle &&
          dragTypes.every((type) => dragEvents.has(type)) &&
          selectedText.includes("中文待办"),
      ),
      "pointer, drag, or text selection event chain did not complete",
    );
    progress("drag-selection-check-passed");

    if (workbench().classList.contains("nav-collapsed")) {
      clickButton("展开全局导航");
      await waitFor(() => !workbench().classList.contains("nav-collapsed"), 3000, "navigation expansion");
    }
    clickButton("收起全局导航");
    await waitFor(() => workbench().classList.contains("nav-collapsed"), 3000, "navigation collapse");
    requireCheck(
      "nav_collapse_persistence",
      readPreferences().navCollapsed === true,
      "navigation collapse state was not persisted",
    );

    await openSettingsFromAccountMenu();
    const settingsPane = await waitFor(
      () => {
        const pane = document.querySelector("#settings-pane");
        return pane && !pane.hidden ? pane : null;
      },
      3000,
      "settings pane visible",
    );
    const visibleNav = Array.from(document.querySelectorAll(".rail-nav-item")).map(
      (item) => item.getAttribute("aria-label") || "",
    );
    const visibleSettings = Array.from(
      settingsPane.querySelectorAll(".settings-nav-item"),
    ).map((item) => (item.textContent || "").trim());
    const generalSettings = Array.from(
      settingsPane.querySelectorAll(".settings-nav-item"),
    ).find((item) => (item.textContent || "").trim() === "常规");
    if (generalSettings) {
      generalSettings.click();
    }
    const mcpSwitch = await waitFor(
      () => document.querySelector('.settings-switch[aria-label="MCP 服务开关"]'),
      5000,
      "MCP feature switch",
    );
    const incrementalVisibility =
      visibleNav.length === 1 &&
      visibleNav[0] === "待办" &&
      visibleSettings.length === 2 &&
      visibleSettings[0] === "常规" &&
      visibleSettings[1] === "关于" &&
      mcpSwitch.getAttribute("aria-checked") === "false" &&
      !document.querySelector('input[id="settings-endpoint-mcp_server"]') &&
      !document.querySelector('input[id="settings-api-key-mcp_server"]') &&
      !document.querySelector('button[aria-label*="接入提示词"]') &&
      !document.querySelector(".settings-card-grid");
    clickButton("收起设置分类栏");
    await waitFor(
      () =>
        document.querySelector("#settings-pane")?.hidden &&
        readPreferences().settingsCollapsed === true,
      3000,
      "settings pane collapse",
    );
    navButton("待办").click();
    await waitFor(() => document.querySelector("#todo-view-title"), 3000, "Todo view after settings collapse");
    await openSettingsFromAccountMenu("account menu for reopened settings");
    const collapsedPane = await waitFor(
      () => document.querySelector("#settings-pane"),
      3000,
      "settings pane after reopen",
    );
    const settingsPanePersisted =
      collapsedPane.hidden === true &&
      readPreferences().settingsCollapsed === true &&
      Boolean(buttonByLabel("展开设置分类栏"));
    clickButton("展开设置分类栏");
    await waitFor(
      () =>
        document.querySelector("#settings-pane")?.hidden === false &&
        readPreferences().settingsCollapsed === false,
      3000,
      "settings pane expansion after reopen",
    );
    navButton("待办").click();
    await waitFor(() => document.querySelector("#todo-view-title"), 3000, "Todo view for shortcuts");
    requireCheck(
      "settings_pane_persistence",
      incrementalVisibility && settingsPanePersisted,
      "settings pane persistence or disabled credential visibility changed",
    );
    progress("settings-pane-check-passed");

    progress("shortcut-meta-k-trigger");
    window.dispatchEvent(keyEvent("k", { code: "KeyK", metaKey: true }));
    progress("shortcut-meta-k-dispatched");
    const metaPalette = await waitFor(
      () => document.querySelector(".command-palette [role=\"dialog\"]"),
      3000,
      "Meta+K command palette",
    );
    await microtasks(6);
    progress("shortcut-meta-k-open");
    checks.shortcut_meta_k = metaPalette.contains(document.activeElement);
    window.dispatchEvent(keyEvent("Escape", { code: "Escape" }));
    await waitFor(() => !document.querySelector(".command-palette"), 3000, "Meta+K palette close");
    checks.command_palette_escape = true;
    progress("shortcut-meta-k-close");

    window.dispatchEvent(keyEvent("k", { code: "KeyK", ctrlKey: true }));
    await waitFor(
      () => document.querySelector(".command-palette [role=\"dialog\"]"),
      3000,
      "Ctrl+K command palette",
    );
    await microtasks(6);
    checks.shortcut_ctrl_k = true;
    progress("shortcut-ctrl-k-open");
    window.dispatchEvent(keyEvent("Escape", { code: "Escape" }));
    await waitFor(() => !document.querySelector(".command-palette"), 3000, "Ctrl+K palette close");

    progress("shortcut-ctrl-k-close");
    window.dispatchEvent(keyEvent(",", { code: "Comma", metaKey: true }));
    await waitFor(
      () =>
        document.querySelector(".settings-view") &&
        (document.querySelector(".topbar-breadcrumb")?.textContent || "").includes("设置"),
      3000,
      "Meta+, settings",
    );
    checks.shortcut_meta_comma = true;
    progress("shortcut-meta-comma-open");
    navButton("待办").click();
    await waitFor(() => document.querySelector("#todo-view-title"), 3000, "return from settings");

    window.dispatchEvent(keyEvent(",", { code: "Comma", ctrlKey: true }));
    await waitFor(
      () =>
        document.querySelector(".settings-view") &&
        (document.querySelector(".topbar-breadcrumb")?.textContent || "").includes("设置"),
      3000,
      "Ctrl+, settings",
    );
    checks.shortcut_ctrl_comma = true;
    progress("shortcut-ctrl-comma-open");
    navButton("待办").click();
    await waitFor(() => document.querySelector("#todo-view-title"), 3000, "return from Ctrl+, settings");

    progress("shortcuts-done");
    clickButton("管理标签");
    const tagDialog = await waitFor(
      () => document.querySelector(".tag-manager-dialog[role=\"dialog\"]"),
      3000,
      "tag manager dialog",
    );
    await microtasks(6);
    const dialogFocused = tagDialog.contains(document.activeElement);
    tagDialog.dispatchEvent(keyEvent("Escape", { code: "Escape" }));
    await waitFor(() => !document.querySelector(".tag-manager-dialog"), 3000, "tag manager close");
    requireCheck("dialog_escape", dialogFocused, "tag manager dialog did not take focus or close");
    progress("dialog-escape-passed");

    progress("shortcut-and-dialog-checks-passed");
    const session = await invokeApp({
      request_id: "req-smoke-session",
      capability: "session.get",
      input: {},
    });
    await createScrollFixtures(session.workspace.id);
    await waitFor(() => rowByTitle("滚动测试 23"), 15000, "scroll fixture rows");
    progress("scroll-fixtures-ready");
    const scroller = document.querySelector(".workspace-scroll");
    const scrollRange = scroller.scrollHeight - scroller.clientHeight;
    scroller.scrollTop = Math.min(360, Math.max(0, scrollRange));
    scroller.dispatchEvent(new Event("scroll", { bubbles: true }));
    requireCheck(
      "scrolling",
      scrollRange > 0 && scroller.scrollTop > 0,
      `scroll container did not scroll: range=${scrollRange} top=${scroller.scrollTop}`,
    );

    progress("scroll-check-passed");
    checks.window_resize = false;
    checks.responsive_390_no_overflow = false;
    if (!window.runtime || typeof window.runtime.WindowSetSize !== "function") {
      throw new Error("WindowSetSize is unavailable; 390px resize cannot be verified");
    }
    window.runtime.WindowSetSize(390, 700);
    await waitFor(() => window.innerWidth <= 390, 5000, "narrow window resize");
    await waitFor(() => workbench().classList.contains("is-narrow"), 5000, "narrow workbench class");
    await microtasks(4);
    const railRect = document.querySelector(".global-rail").getBoundingClientRect();
    const resizedTo390 = window.innerWidth <= 390 && workbench().classList.contains("is-narrow");
    const noHorizontalOverflow =
      document.documentElement.scrollWidth <= window.innerWidth + 1 &&
      document.body.scrollWidth <= window.innerWidth + 1;
    requireCheck(
      "window_resize",
      resizedTo390 && railRect.width <= 61,
      `390px resize failed: viewport=${window.innerWidth} rail=${railRect.width}`,
    );
    requireCheck(
      "responsive_390_no_overflow",
      noHorizontalOverflow && railRect.width <= 61,
      `390px layout overflowed: viewport=${window.innerWidth} scroll=${document.documentElement.scrollWidth} rail=${railRect.width}`,
    );

    window.dispatchEvent(keyEvent(",", { code: "Comma", metaKey: true }));
    await waitFor(
      () => {
        const pane = document.querySelector("#settings-pane");
        return document.querySelector(".settings-view") && pane && !pane.hidden;
      },
      3000,
      "narrow settings pane",
    );
    await microtasks(4);
    const narrowSettingsOpened =
      document.querySelector("#settings-pane")?.hidden === false &&
      Boolean(document.querySelector(".pane-scrim"));
    window.dispatchEvent(keyEvent("Escape", { code: "Escape" }));
    await waitFor(
      () =>
        document.querySelector("#settings-pane")?.hidden === true &&
        !document.querySelector(".pane-scrim"),
      3000,
      "settings pane escape",
    );
    requireCheck(
      "settings_pane_escape",
      narrowSettingsOpened,
      "narrow settings pane did not open or close with Escape",
    );
  } catch (error) {
    report.ok = false;
    report.error = String(error && error.message ? error.message : error).slice(0, 2000);
    progress("failed: " + report.error);
  } finally {
    checks.preferences_restored = restorePreferences();
    if (!checks.preferences_restored) {
      report.ok = false;
      if (!report.error) {
        report.error = "failed to restore the original workbench preferences";
      }
    }
    if (!report.error) {
      report.ok = Object.values(checks).every(Boolean);
      if (!report.ok) {
        report.error = "one or more webview checks failed";
      }
    }
  }
  emitReport();
})();
