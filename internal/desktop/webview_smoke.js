void (async () => {
  const EVENT_NAME = "flanker:webview-smoke";
  const PROGRESS_EVENT = "flanker:webview-smoke-progress";
  const checks = {};
  const report = { ok: false, checks, error: "" };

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

  function clickButton(label) {
    const button = buttonByLabel(label);
    if (!button) {
      throw new Error(`button not found: ${label}`);
    }
    button.click();
    return button;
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
      return row && (row.textContent || "").includes("#冒烟") && quickInput.value === "";
    }, 10000, "Unicode quick-created Todo");
    checks.quick_create_unicode = true;

    const workbench = () => document.querySelector(".workbench");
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

    navButton("对话").click();
    await waitFor(() => document.querySelector("#conversation-pane"), 5000, "conversation pane");
    let pane = document.querySelector("#conversation-pane");
    if (pane.hidden) {
      clickButton("展开项目与会话栏");
      await waitFor(() => !document.querySelector("#conversation-pane").hidden, 3000, "conversation pane expansion");
    }
    clickButton("收起项目与会话栏");
    await waitFor(() => document.querySelector("#conversation-pane").hidden, 3000, "conversation pane collapse");
    navButton("待办").click();
    await waitFor(() => document.querySelector("#todo-view-title"), 5000, "Todo view after pane collapse");
    navButton("对话").click();
    await waitFor(() => document.querySelector("#conversation-pane"), 5000, "conversation pane after view switch");
    const paneCollapsed =
      document.querySelector("#conversation-pane").hidden &&
      readPreferences().conversationCollapsed === true &&
      workbench().classList.contains("nav-collapsed");
    requireCheck("pane_collapse_persistence", paneCollapsed, "pane collapse did not survive a view switch");

    navButton("待办").click();
    await waitFor(() => document.querySelector("#todo-view-title"), 5000, "Todo view for shortcuts");
    progress("pane-and-collapse-checks-passed");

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
    if (window.runtime && typeof window.runtime.WindowSetSize === "function") {
      window.runtime.WindowSetSize(390, 700);
      await waitFor(() => window.innerWidth <= 390, 5000, "narrow window resize");
      await waitFor(() => workbench().classList.contains("is-narrow"), 5000, "narrow workbench class");
      await microtasks(4);
    }
    const railRect = document.querySelector(".global-rail").getBoundingClientRect();
    const noHorizontalOverflow =
      document.documentElement.scrollWidth <= window.innerWidth + 1 &&
      document.body.scrollWidth <= window.innerWidth + 1;
    requireCheck(
      "responsive_390_no_overflow",
      noHorizontalOverflow && railRect.width <= 61,
      `390px layout overflowed: viewport=${window.innerWidth} scroll=${document.documentElement.scrollWidth} rail=${railRect.width}`,
    );

    report.ok = Object.values(checks).every(Boolean);
    report.error = report.ok ? "" : "one or more webview checks failed";
  } catch (error) {
    report.ok = false;
    report.error = String(error && error.message ? error.message : error).slice(0, 2000);
    progress("failed: " + report.error);
  }
  emitReport();
})();
