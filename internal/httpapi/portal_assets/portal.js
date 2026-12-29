const app = document.getElementById("app");
const compositionEnterGuardMs = 100;

const state = {
  mode: "boot",
  agents: [],
  agent: null,
  sessions: [],
  activeSessionId: null,
  detail: null,
  draft: "",
  composing: false,
  compositionEndedAt: 0,
  sending: false,
  error: "",
  eventSource: null,
  live: true,
  loadError: "",
  sessionError: "",
};

class ApiError extends Error {
  constructor(message, status, code) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = code || "";
  }
}

async function api(path, options = {}) {
  const config = { credentials: "same-origin", ...options };
  const headers = new Headers(options.headers || {});
  if (config.body !== undefined && !headers.has("Content-Type")) {
    headers.set("Content-Type", "application/json");
  }
  if (!headers.has("Idempotency-Key") && options.method && options.method !== "GET") {
    headers.set("Idempotency-Key", makeIdempotencyKey());
  }
  config.headers = headers;
  const response = await fetch(path, config);
  let envelope = null;
  try {
    envelope = await response.json();
  } catch {
    throw new ApiError("服务返回了无法识别的响应", response.status, "");
  }
  if (!response.ok) {
    throw new ApiError(envelope?.detail || "请求失败，请稍后重试", response.status, envelope?.code || "");
  }
  return envelope?.data;
}

function makeIdempotencyKey() {
  if (globalThis.crypto?.randomUUID) return globalThis.crypto.randomUUID();
  return `portal-${Date.now()}-${Math.random().toString(16).slice(2)}`;
}

function el(tag, props = {}, ...children) {
  const node = document.createElement(tag);
  for (const [key, value] of Object.entries(props || {})) {
    if (value === undefined || value === null || value === false) continue;
    if (key === "class") node.className = value;
    else if (key === "text") node.textContent = value;
    else if (key === "dataset") Object.assign(node.dataset, value);
    else if (key.startsWith("on") && typeof value === "function") node.addEventListener(key.slice(2).toLowerCase(), value);
    else if (key in node && key !== "list") node[key] = value;
    else node.setAttribute(key, String(value));
  }
  for (const child of children.flat()) {
    if (child === null || child === undefined || child === false) continue;
    node.append(child instanceof Node ? child : document.createTextNode(String(child)));
  }
  return node;
}

function svg(paths, size = 16) {
  const ns = "http://www.w3.org/2000/svg";
  const node = document.createElementNS(ns, "svg");
  node.setAttribute("width", size);
  node.setAttribute("height", size);
  node.setAttribute("viewBox", "0 0 24 24");
  node.setAttribute("fill", "none");
  node.setAttribute("stroke", "currentColor");
  node.setAttribute("stroke-width", "1.8");
  node.setAttribute("stroke-linecap", "round");
  node.setAttribute("stroke-linejoin", "round");
  node.setAttribute("aria-hidden", "true");
  for (const d of paths) {
    const path = document.createElementNS(ns, "path");
    path.setAttribute("d", d);
    node.append(path);
  }
  return node;
}

function iconChevronLeft() { return svg(["M14.5 5.5 8 12l6.5 6.5"], 14); }
function iconPlus() { return svg(["M12 5v14M5 12h14"], 13); }
function iconArrow() { return svg(["M5 12h14M13 6l6 6-6 6"], 14); }
function iconExternal() { return svg(["M9 5h10v10", "M19 5 8 16", "M14 19H5V10"], 13); }
function iconSend() { return svg(["M12 19V5", "M6 11l6-6 6 6"], 17); }
function iconWarning() { return svg(["M12 4 3 20h18L12 4z", "M12 9v5", "M12 17.2v.2"], 16); }
function iconChat() { return svg(["M20 12.2c0 3.5-3.6 6.3-8 6.3a9.6 9.6 0 0 1-2.7-.4L4 20l1.5-3.7C4.5 15 4 13.7 4 12.2 4 8.7 7.6 6 12 6s8 2.7 8 6.2z"], 14); }

function initialOf(value) {
  const text = String(value || "A").trim();
  return text ? Array.from(text)[0].toUpperCase() : "A";
}

function formatRelative(ms) {
  const time = Number(ms || 0);
  if (!time) return "";
  const delta = Math.max(0, Date.now() - time);
  const minute = 60_000;
  const hour = 60 * minute;
  const day = 24 * hour;
  if (delta < minute) return "刚刚";
  if (delta < hour) return `${Math.floor(delta / minute)} 分钟前`;
  if (delta < day) return `${Math.floor(delta / hour)} 小时前`;
  if (delta < 7 * day) return `${Math.floor(delta / day)} 天前`;
  const date = new Date(time);
  return `${date.getMonth() + 1}月${date.getDate()}日`;
}

function navigation() {
  history.pushState({}, "", "/portal/");
  route();
}

function openAgent(slug) {
  closeEvents();
  state.activeSessionId = null;
  state.detail = null;
  state.sessionError = "";
  history.pushState({}, "", `/portal/${encodeURIComponent(slug)}/`);
  route();
}

function route() {
  const path = location.pathname;
  if (path === "/portal" || path === "/portal/") {
    loadDirectory();
    return;
  }
  const match = path.match(/^\/portal\/([a-z0-9][a-z0-9-]*)\/$/);
  if (match) {
    loadAgent(match[1]);
    return;
  }
  state.mode = "missing";
  state.sessionError = "页面不存在";
  render();
}

async function loadDirectory() {
  closeEvents();
  state.mode = "loading-directory";
  state.loadError = "";
  render();
  try {
    const data = await api("/flanker/portal/api/v1/agents");
    state.agents = data?.items || [];
    state.mode = "directory";
    document.title = "Flanker 门户";
  } catch (error) {
    state.mode = "unavailable";
    state.loadError = userError(error);
  }
  render();
}

async function loadAgent(slug) {
  closeEvents();
  state.mode = "loading-agent";
  state.agent = null;
  state.sessions = [];
  state.activeSessionId = null;
  state.detail = null;
  state.sessionError = "";
  state.error = "";
  render();
  try {
    const [agent, sessionPage] = await Promise.all([
      api(`/flanker/portal/api/v1/agents/${encodeURIComponent(slug)}`),
      api("/flanker/portal/api/v1/sessions?limit=50").catch(() => ({ items: [] })),
    ]);
    state.agent = agent;
    state.sessions = (sessionPage?.items || []).filter((item) => item.agent_slug === slug);
    document.title = `${agent.name} · Flanker 门户`;
    state.mode = "agent";
    if (state.sessions.length > 0) {
      await selectSession(state.sessions[0].id, true);
    } else {
      render();
    }
  } catch (error) {
    if (error instanceof ApiError && error.status === 404) {
      state.mode = "missing";
      state.sessionError = "这个 Agent 不存在或已下线";
    } else {
      state.mode = "unavailable";
      state.loadError = userError(error);
    }
    render();
  }
}

async function selectSession(sessionId, shouldRender = true) {
  if (!state.agent) return;
  state.activeSessionId = sessionId;
  state.sessionError = "";
  state.error = "";
  try {
    const detail = await api(`/flanker/portal/api/v1/sessions/${encodeURIComponent(sessionId)}`);
    if (state.activeSessionId !== sessionId) return;
    state.detail = detail;
    upsertSessionSummary(detail);
    connectEvents(sessionId);
    if (shouldRender) render();
    scrollToLatest();
  } catch (error) {
    state.activeSessionId = null;
    state.detail = null;
    state.sessionError = userError(error);
    if (shouldRender) render();
  }
}

function upsertSessionSummary(detail) {
  if (!detail) return;
  const summary = {
    id: detail.id,
    agent_slug: detail.agent_slug,
    agent_name: detail.agent_name,
    title: detail.title,
    status: detail.status,
    revision: detail.revision,
    created_at_ms: detail.created_at_ms,
    updated_at_ms: detail.updated_at_ms,
  };
  const index = state.sessions.findIndex((item) => item.id === detail.id);
  if (index >= 0) state.sessions[index] = summary;
  else state.sessions.unshift(summary);
  state.sessions.sort((a, b) => (b.updated_at_ms || 0) - (a.updated_at_ms || 0));
}

function connectEvents(sessionId) {
  closeEvents();
  if (!("EventSource" in globalThis)) return;
  const source = new EventSource(`/flanker/portal/api/v1/sessions/${encodeURIComponent(sessionId)}/events`);
  state.eventSource = source;
  source.addEventListener("session.updated", (event) => {
    if (state.activeSessionId !== sessionId) return;
    try {
      const detail = JSON.parse(event.data);
      state.live = true;
      state.detail = detail;
      upsertSessionSummary(detail);
      render();
      scrollToLatest();
    } catch {
      // Ignore malformed stream frames and let a reconnect resync the session.
    }
  });
  source.onopen = () => {
    state.live = true;
    renderConnectionState();
  };
  source.onerror = () => {
    state.live = false;
    renderConnectionState();
  };
}

function closeEvents() {
  if (state.eventSource) {
    state.eventSource.close();
    state.eventSource = null;
  }
  state.live = true;
}

function startNewSession() {
  closeEvents();
  state.activeSessionId = null;
  state.detail = null;
  state.error = "";
  state.sessionError = "";
  render();
  focusComposer();
}

async function sendMessage() {
  const message = state.draft.trim();
  if (!message || state.sending || !state.agent) return;
  state.sending = true;
  state.error = "";
  render();
  try {
    let sessionId = state.activeSessionId;
    if (!sessionId) {
      const session = await api(`/flanker/portal/api/v1/agents/${encodeURIComponent(state.agent.slug)}/sessions`, { method: "POST" });
      sessionId = session.id;
      state.activeSessionId = sessionId;
      state.sessions.unshift(session);
      connectEvents(sessionId);
    }
    const result = await api(`/flanker/portal/api/v1/sessions/${encodeURIComponent(sessionId)}/messages`, {
      method: "POST",
      body: JSON.stringify({ message }),
    });
    state.detail = result.session;
    upsertSessionSummary(result.session);
    state.draft = "";
    state.sending = false;
    render();
    scrollToLatest();
    focusComposer();
  } catch (error) {
    state.sending = false;
    state.error = userError(error);
    render();
    focusComposer();
  }
}

function userError(error) {
  if (!(error instanceof ApiError)) return "网络连接失败，请稍后重试。";
  if (error.status === 429) return error.message || "提问太频繁了，请稍后再试。";
  if (error.status === 404) return "内容不存在或已下线。";
  return error.message || "操作失败，请稍后重试。";
}

function runErrorMessage(message) {
  switch (message.error_code) {
    case "agent_model_unconfigured":
    case "agent_model_not_verified":
    case "agent_model_connection_disabled":
      return "这个 Agent 暂时不可用，请稍后再试。";
    case "agent_model_failed":
      return "暂时没有响应，请稍后重试。";
    case "agent_timeout":
      return "回答超时了，请重试。";
    case "agent_output_invalid":
      return "没有得到有效回答，请重试。";
    default:
      return "这次回答没有完成，请稍后重试。";
  }
}

function topbar(showStatus = false) {
  return el("header", { class: "topbar" },
    el("a", { class: "brand", href: "/portal/" },
      el("span", { class: "brand-mark", "aria-hidden": "true" }),
      el("span", { text: "Flanker" }),
    ),
    showStatus
      ? el("div", { class: "topbar-note", id: "connection-state" },
          el("span", { class: `status-dot ${state.live ? "" : "offline"}`, "aria-hidden": "true" }),
          el("span", { text: state.live ? "已连接" : "正在重连…" }),
        )
      : null,
  );
}

function renderConnectionState() {
  const target = document.getElementById("connection-state");
  if (!target) return;
  target.replaceChildren(
    el("span", { class: `status-dot ${state.live ? "" : "offline"}`, "aria-hidden": "true" }),
    el("span", { text: state.live ? "已连接" : "正在重连…" }),
  );
}

function render() {
  if (!app) return;
  const active = document.activeElement;
  const keepComposerFocus = active instanceof HTMLTextAreaElement && active.id === "composer-input";
  const selectionStart = keepComposerFocus ? active.selectionStart : null;
  const selectionEnd = keepComposerFocus ? active.selectionEnd : null;
  let content;
  switch (state.mode) {
    case "directory":
      content = renderDirectory();
      break;
    case "agent":
      content = renderAgent();
      break;
    case "missing":
      content = renderMissing();
      break;
    case "unavailable":
      content = renderUnavailable();
      break;
    case "loading-agent":
      content = el("div", { class: "center-state" },
        el("div", { class: "boot-mark", "aria-hidden": "true" }),
        el("span", { text: "正在打开 Agent…" }),
      );
      break;
    default:
      content = el("div", { class: "center-state" },
        el("div", { class: "boot-mark", "aria-hidden": "true" }),
        el("span", { text: "正在载入…" }),
      );
  }
  app.replaceChildren(content);
  restoreComposerDraft();
  if (keepComposerFocus) {
    const textarea = document.getElementById("composer-input");
    if (textarea) {
      textarea.focus({ preventScroll: true });
      if (selectionStart !== null && selectionEnd !== null) {
        textarea.setSelectionRange(selectionStart, selectionEnd);
      }
    }
  }
}

function renderDirectory() {
  const cards = state.agents.map((agent) => {
    const avatar = el("span", { class: "agent-avatar", "aria-hidden": "true", text: initialOf(agent.name) });
    return el("a", {
      class: "agent-card",
      href: `/portal/${encodeURIComponent(agent.slug)}/`,
      onClick: (event) => {
        event.preventDefault();
        openAgent(agent.slug);
      },
    },
      el("div", { class: "agent-card-head" },
        avatar,
        el("h2", { text: agent.name }),
      ),
      el("p", { text: agent.description || "可以直接向这个 Agent 提问。" }),
      el("div", { class: "agent-card-foot" },
        el("span", { text: "开始提问" }),
        el("span", { class: "agent-card-arrow", "aria-hidden": "true" }, iconArrow()),
      ),
    );
  });
  const body = cards.length
    ? el("div", { class: "agent-grid" }, cards)
    : el("div", { class: "empty-panel" },
        el("h2", { text: "暂时没有可用的 Agent" }),
        el("p", { text: "请稍后再来看看。" }),
      );
  return el("div", {},
    topbar(false),
    el("main", { class: "directory" },
      el("section", { class: "hero" },
        el("p", { class: "eyebrow", text: "Agent Portal" }),
        el("h1", { text: "Flanker 门户" }),
        el("p", { text: "选择一个 Agent 提问。" }),
        el("div", { class: "hero-meta" },
          el("span", { class: "meta-chip" }, el("span", { class: "status-dot", "aria-hidden": "true" }), el("span", { text: `${state.agents.length} 个 Agent 可用` })),
          el("span", { class: "meta-chip", text: "同一浏览器会保留我的提问" }),
        ),
      ),
      body,
    ),
  );
}

function renderAgent() {
  const agent = state.agent;
  const stream = renderChatStream();
  return el("div", { class: "portal-shell" },
    topbar(true),
    el("div", { class: "portal-body" },
      renderSidebar(agent),
      el("main", { class: "chat-pane" },
        el("div", { class: "chat-head" },
          el("div", { class: "chat-head-title" },
            el("span", { class: "status-dot", "aria-hidden": "true" }),
            el("span", { text: agent.name }),
          ),
        ),
        stream,
        renderComposer(),
      ),
    ),
  );
}

function renderSidebar(agent) {
  const sessionNodes = state.sessions.map((session) => {
    const active = session.id === state.activeSessionId;
    return el("button", {
      class: `session-item ${active ? "active" : ""}`,
      type: "button",
      onClick: () => selectSession(session.id),
      "aria-current": active ? "true" : undefined,
    },
      iconChat(),
      el("span", { class: "session-title", text: session.title || "新对话" }),
      el("span", { class: "session-time", text: formatRelative(session.updated_at_ms) }),
    );
  });
  const quickLinks = (agent.quick_links || []).map((link) => {
    let safeURL = "#";
    try {
      const parsed = new URL(link.url);
      if (parsed.protocol === "http:" || parsed.protocol === "https:") safeURL = parsed.href;
    } catch {
      safeURL = "#";
    }
    return el("a", { class: "quick-link", href: safeURL, target: "_blank", rel: "noopener noreferrer" },
      iconExternal(),
      el("span", { text: link.name }),
      el("span", { class: "arrow", text: "↗" }),
    );
  });
  return el("aside", { class: "portal-sidebar", "aria-label": "Agent 导航" },
    el("a", {
      class: "back-link",
      href: "/portal/",
      onClick: (event) => {
        event.preventDefault();
        navigation();
      },
    }, iconChevronLeft(), el("span", { text: "全部 Agent" })),
    el("section", { class: "sidebar-agent" },
      el("div", { class: "sidebar-agent-head" },
        el("span", { class: "agent-avatar", "aria-hidden": "true", text: initialOf(agent.name) }),
        el("h1", { text: agent.name }),
      ),
      el("p", { text: agent.description || "可以直接向这个 Agent 提问。" }),
    ),
    el("section", { class: "sidebar-section" },
      el("div", { class: "section-head" },
        el("span", { text: "我的提问" }),
        el("button", { class: "new-chat", type: "button", onClick: startNewSession }, iconPlus(), el("span", { text: "新对话" })),
      ),
      sessionNodes.length
        ? el("div", { class: "session-list" }, sessionNodes)
        : el("div", { class: "sidebar-empty", text: "提问后，会话会保留在这里。" }),
    ),
    quickLinks.length
      ? el("section", { class: "sidebar-section" },
          el("div", { class: "section-head" }, el("span", { text: "快捷链接" })),
          el("div", { class: "quick-list" }, quickLinks),
        )
      : null,
  );
}

function renderChatStream() {
  const messages = state.detail?.messages || [];
  let inner;
  if (messages.length === 0) {
    inner = el("div", { class: "chat-empty" },
      el("span", { class: "agent-avatar", "aria-hidden": "true", text: initialOf(state.agent.name) }),
      el("h2", { text: state.agent.name }),
      el("p", { text: state.agent.description || "输入你的问题，开始这段对话。" }),
    );
  } else {
    inner = messages.map(renderMessage);
  }
  return el("div", { class: "chat-stream", id: "chat-stream" },
    el("div", { class: "chat-inner" }, inner),
  );
}

function renderMessage(message) {
  const isUser = message.role === "user";
  const pending = !isUser && (message.status === "queued" || message.status === "running");
  const failed = !isUser && message.status === "failed";
  if (failed) {
    return el("div", { class: "message-row assistant" },
      el("span", { class: "message-avatar", "aria-hidden": "true", text: "AI" }),
      el("div", { class: "message-body" },
        el("div", { class: "message-meta" }, el("span", { text: state.agent?.name || "Agent" }), el("span", { text: formatRelative(message.created_at_ms) })),
        el("div", { class: "message-error" }, iconWarning(), el("span", { text: runErrorMessage(message) })),
      ),
    );
  }
  const bubble = pending
    ? el("div", { class: "message-bubble" },
        el("span", { class: "thinking-dots", "aria-hidden": "true" }, el("i"), el("i"), el("i")),
        el("span", { text: message.status === "queued" ? "排队中…" : "正在思考…" }),
      )
    : el("div", { class: "message-bubble", text: message.content || "" });
  return el("div", { class: `message-row ${isUser ? "user" : "assistant"} ${pending ? "pending" : ""}` },
    el("span", { class: "message-avatar", "aria-hidden": "true", text: isUser ? "我" : "AI" }),
    el("div", { class: "message-body" },
      el("div", { class: "message-meta" },
        el("span", { text: isUser ? "我" : (state.agent?.name || "Agent") }),
        el("span", { text: formatRelative(message.created_at_ms) }),
      ),
      bubble,
    ),
  );
}

function composerNote() {
  const answering = (state.detail?.messages || []).some((item) => item.role === "assistant" && (item.status === "queued" || item.status === "running"));
  if (state.sending) return "正在发送…";
  if (answering) return "Agent 正在回答…";
  return state.draft.length > 3600 ? `${state.draft.length} / 4000` : "";
}

function renderComposer() {
  const textarea = el("textarea", {
    id: "composer-input",
    rows: 3,
    maxlength: 4000,
    placeholder: `向 ${state.agent?.name || "Agent"} 提问…`,
    "aria-label": "输入问题",
    onInput: (event) => {
      state.draft = event.target.value;
      autoSize(event.target);
      const send = document.getElementById("send-button");
      if (send) send.disabled = state.sending || !state.draft.trim();
      const note = document.getElementById("composer-note");
      if (note) note.textContent = composerNote();
    },
    onCompositionstart: () => {
      state.composing = true;
      state.compositionEndedAt = 0;
    },
    onCompositionend: () => {
      state.composing = false;
      state.compositionEndedAt = Date.now();
    },
    onKeydown: (event) => {
      if (event.key !== "Enter" || event.shiftKey) return;
      const recentCompositionEnd = Date.now() - state.compositionEndedAt < compositionEnterGuardMs;
      if (state.composing || event.isComposing || event.keyCode === 229 || recentCompositionEnd) return;
      event.preventDefault();
      sendMessage();
    },
  });
  textarea.value = state.draft;
  const notice = state.error || state.sessionError
    ? el("div", { class: "notice", role: "alert" },
        el("span", { text: state.error || state.sessionError }),
        el("button", { type: "button", "aria-label": "关闭提示", onClick: () => { state.error = ""; state.sessionError = ""; render(); } }, "关闭"),
      )
    : null;
  return el("div", { class: "composer-wrap" },
    el("div", { class: "composer" },
      notice,
      el("div", { class: "composer-box" },
        textarea,
        el("div", { class: "composer-bar" },
          el("span", { class: "composer-note", id: "composer-note", role: "status", text: composerNote() }),
          el("button", {
            id: "send-button",
            class: "send-button",
            type: "button",
            "aria-label": "发送问题",
            title: "发送（Enter）",
            disabled: state.sending || !state.draft.trim(),
            onClick: sendMessage,
          }, iconSend()),
        ),
      ),
    ),
  );
}

function autoSize(textarea) {
  textarea.style.height = "auto";
  textarea.style.height = `${Math.min(textarea.scrollHeight, 200)}px`;
}

function restoreComposerDraft() {
  const textarea = document.getElementById("composer-input");
  if (!textarea) return;
  autoSize(textarea);
}

function focusComposer() {
  requestAnimationFrame(() => {
    const textarea = document.getElementById("composer-input");
    if (textarea) textarea.focus({ preventScroll: true });
  });
}

function scrollToLatest() {
  requestAnimationFrame(() => {
    const stream = document.getElementById("chat-stream");
    if (stream) stream.scrollTop = stream.scrollHeight;
  });
}

function renderMissing() {
  return el("div", { class: "center-state" },
    topbar(false),
    el("div", { class: "center-panel" },
      el("span", { class: "agent-avatar", "aria-hidden": "true", text: "?" }),
      el("h1", { text: "找不到这个页面" }),
      el("p", { text: state.sessionError || "这个 Agent 不存在或已下线。" }),
      el("div", { class: "center-actions" },
        el("a", { class: "button primary", href: "/portal/" }, el("span", { text: "返回门户" })),
      ),
    ),
  );
}

function renderUnavailable() {
  return el("div", { class: "center-state" },
    topbar(false),
    el("div", { class: "center-panel" },
      el("span", { class: "agent-avatar", "aria-hidden": "true", text: "!" }),
      el("h1", { text: "暂时无法连接" }),
      el("p", { text: state.loadError || "暂时无法连接到 Flanker，请稍后重试。" }),
      el("div", { class: "center-actions" },
        el("button", { class: "button primary", type: "button", onClick: () => route() }, el("span", { text: "重新加载" })),
        el("a", { class: "button", href: "/portal/" }, el("span", { text: "返回门户" })),
      ),
    ),
  );
}

window.addEventListener("popstate", () => {
  closeEvents();
  route();
});

route();
