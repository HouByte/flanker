import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { PortalSettingsView } from "./PortalSettingsView";
import type {
  ModelSettingsSnapshot,
  PortalPublication,
  PortalQuestionDetail,
  PortalQuestionSummary,
  SettingsSnapshot,
  WorkbenchClient,
} from "../workbench/client";
import { WorkbenchError } from "../workbench/errors";

const publication: PortalPublication = {
  id: "pub_1",
  slug: "qa",
  portal_name: "产品答疑",
  portal_desc: "按产品文档回答问题",
  prompt: "回答用中文，先给结论。",
  prompt_sha256: "a".repeat(64),
  knowledge_dirs: [],
  visibility: "open",
  model_binding_id: "binding_1",
  reasoning_effort: "medium",
  quick_links: [],
  status: "published",
  revision: 1,
  created_at_ms: 1,
  updated_at_ms: 1,
};

const question: PortalQuestionSummary = {
  id: "session_1",
  publication_id: publication.id,
  agent_slug: "qa",
  agent_name: "产品答疑",
  visitor_ip: "192.168.1.42",
  question: "订单接口为什么返回 422？",
  latest_run_id: "run_1",
  status: "failed",
  question_count: 2,
  asked_at_ms: Date.UTC(2026, 11, 30, 2, 30),
  created_at_ms: Date.UTC(2026, 11, 30, 2, 20),
  updated_at_ms: Date.UTC(2026, 11, 30, 2, 30),
};

const detail: PortalQuestionDetail = {
  ...question,
  messages: [
    {
      id: "run_1:user",
      run_id: "run_1",
      role: "user",
      content: "订单接口为什么返回 422？",
      status: "sent",
      error_code: null,
      created_at_ms: question.created_at_ms,
      updated_at_ms: question.created_at_ms,
    },
    {
      id: "run_1:assistant",
      run_id: "run_1",
      role: "assistant",
      content: "422 表示请求体校验失败。",
      status: "failed",
      error_code: "model_error",
      created_at_ms: question.created_at_ms,
      updated_at_ms: question.updated_at_ms,
    },
  ],
  steps: [
    {
      run_id: "run_1",
      sequence_no: 2,
      kind: "tool_result",
      label: "工具结果 · todo.create",
      content: "not allowed",
      error_code: "permission_denied",
      created_at_ms: question.updated_at_ms,
    },
  ],
};

const modelSnapshot: ModelSettingsSnapshot = {
  connections: [
    {
      id: "connection_1",
      provider_key: "kimi",
      variant_key: "cn",
      provider_name: "Kimi",
      variant_name: "国内",
      name: "Kimi",
      endpoint_url: "https://api.moonshot.cn/v1",
      has_credential: true,
      auth_type: "auto",
      extra_headers: {},
      enabled: true,
      verify_status: "verified",
      last_verified_at_ms: 1,
      last_error_code: null,
      model_count: 1,
      revision: 1,
      created_at_ms: 1,
      updated_at_ms: 1,
    },
  ],
  bindings: [
    {
      id: "binding_1",
      connection_id: "connection_1",
      remote_model_id: "kimi-k3.2",
      display_name: "Kimi K3.2",
      alias: null,
      native_formats: ["chat"],
      recommended_format: "chat",
      upstream_format: null,
      resolved_base_url: null,
      capabilities: ["text"],
      supports_tools: true,
      supports_stream: true,
      supports_vision: false,
      context_window: 128000,
      max_output_tokens: 8192,
      verify_status: "verified",
      last_verified_at_ms: 1,
      revision: 1,
      created_at_ms: 1,
      updated_at_ms: 1,
    },
  ],
  slots: [],
  verification_runs: [],
  catalog_caches: [],
};

function settingsSnapshot(enabled = true): SettingsSnapshot {
  return {
    features: [
      {
        id: "local_service",
        title: "本地服务",
        description: "MCP、REST 与 Portal 共用端口",
        enabled,
        status: enabled ? "running" : "stopped",
        endpoint: enabled ? "http://127.0.0.1:8720/flanker/mcp" : undefined,
        api_key: "flk_test",
        can_rotate_key: enabled,
      },
    ],
  };
}

function createClient(options: { localServiceEnabled?: boolean } = {}) {
  const listPortalPublications = vi.fn(async () => ({
    items: [publication],
    next_cursor: null,
    has_more: false,
  }));
  const getPortalPublication = vi.fn(async () => publication);
  const createPortalPublication = vi.fn(async (input: Record<string, unknown>) => ({
    ...publication,
    ...input,
    id: "pub_2",
    status: "published" as const,
    revision: 1,
  }));
  const updatePortalPublication = vi.fn(async (input: Record<string, unknown>) => ({
    ...publication,
    ...input,
    revision: 2,
  }));
  const deletePortalPublication = vi.fn(async () => ({
    id: publication.id,
    deleted: true,
    revision: 2,
  }));
  const listPortalQuestions = vi.fn(async () => ({
    items: [question],
    next_cursor: null,
    has_more: false,
  }));
  const getPortalQuestion = vi.fn(async () => detail);
  const createTodo = vi.fn(async () => ({ id: "todo_1", revision: 1 }));
  const linkTodo = vi.fn(async () => ({
    todo: { id: "todo_1", revision: 3 },
    link: { id: "link_1" },
  }));
  const copyText = vi.fn(async () => undefined);
  const selectDirectory = vi.fn(async () => "/projects/flanker");
  const portalSettings = vi.fn(async () => ({
    portal_name: "Agent 门户",
    revision: 1,
    created_at_ms: 1,
    updated_at_ms: 1,
  }));
  const updatePortalSettings = vi.fn(async (input: Record<string, unknown>) => ({
    portal_name: String(input.portal_name),
    revision: 2,
    created_at_ms: 1,
    updated_at_ms: 2,
  }));

  const client = {
    settings: vi.fn(async () => settingsSnapshot(options.localServiceEnabled ?? true)),
    listPortalPublications,
    getPortalPublication,
    createPortalPublication,
    updatePortalPublication,
    deletePortalPublication,
    modelSettings: vi.fn(async () => modelSnapshot),
    listPortalQuestions,
    getPortalQuestion,
    createTodo,
    linkTodo,
    copyText,
    selectDirectory,
    portalSettings,
    updatePortalSettings,
  } as unknown as WorkbenchClient;

  return {
    client,
    listPortalPublications,
    getPortalPublication,
    createPortalPublication,
    updatePortalPublication,
    deletePortalPublication,
    listPortalQuestions,
    getPortalQuestion,
    createTodo,
    linkTodo,
    copyText,
    portalSettings,
    updatePortalSettings,
  };
}

describe("PortalSettingsView", () => {
  it("copies the Portal service base URL from the status row", async () => {
    const harness = createClient();
    const notify = vi.fn();
    render(<PortalSettingsView client={harness.client} notify={notify} />);
    expect(await screen.findByText("本地服务已开启 · http://127.0.0.1:8720/portal/")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "复制门户地址" }));
    await waitFor(() =>
      expect(harness.copyText).toHaveBeenCalledWith("http://127.0.0.1:8720/portal/"),
    );
    expect(notify).toHaveBeenCalledWith("已复制门户地址");
  });

  it("updates the site-level Portal name without renaming published agents", async () => {
    const harness = createClient();
    const notify = vi.fn();
    render(<PortalSettingsView client={harness.client} notify={notify} />);
    expect(await screen.findByDisplayValue("Agent 门户")).toBeInTheDocument();
    expect(await screen.findByText("产品答疑")).toBeInTheDocument();

    fireEvent.change(screen.getByLabelText("门户名称"), { target: { value: "内部知识门户" } });
    fireEvent.click(screen.getByRole("button", { name: "保存" }));
    await waitFor(() =>
      expect(harness.updatePortalSettings).toHaveBeenCalledWith(
        { portal_name: "内部知识门户", expected_revision: 1 },
        expect.objectContaining({ idempotencyKey: expect.any(String) }),
      ),
    );
    expect(notify).toHaveBeenCalledWith("门户名称已保存");
    expect(screen.getByLabelText("门户名称")).toHaveValue("内部知识门户");
    expect(screen.getByText("产品答疑")).toBeInTheDocument();
  });

  it("lists publications and creates a new Portal agent from the desktop form", async () => {
    const harness = createClient();
    const notify = vi.fn();
    render(<PortalSettingsView client={harness.client} notify={notify} />);

    expect(await screen.findByRole("heading", { level: 1, name: "Portal" })).toBeInTheDocument();
    expect(await screen.findByText("产品答疑")).toBeInTheDocument();
    expect(screen.getByText("本地服务已开启 · http://127.0.0.1:8720/portal/")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "复制 产品答疑 链接" }));
    await waitFor(() =>
      expect(harness.copyText).toHaveBeenCalledWith("http://127.0.0.1:8720/portal/qa/"),
    );

    fireEvent.click(screen.getByRole("button", { name: "发布 Agent" }));
    expect(await screen.findByRole("heading", { name: "发布 Portal Agent" })).toBeInTheDocument();

    fireEvent.change(screen.getByLabelText("Agent 名称"), { target: { value: "资料助手" } });
    fireEvent.change(screen.getByLabelText("路径"), { target: { value: "docs" } });
    fireEvent.change(screen.getByLabelText("门户描述"), { target: { value: "整理文档并回答问题" } });
    await screen.findByRole("option", { name: "Kimi · Kimi K3.2" });
    fireEvent.change(screen.getByLabelText("模型"), { target: { value: "binding_1" } });
    fireEvent.click(screen.getByRole("button", { name: "选择目录" }));
    await waitFor(() =>
      expect(screen.getByLabelText("项目目录")).toHaveValue("/projects/flanker"),
    );
    fireEvent.click(screen.getByRole("button", { name: "添加链接" }));
    fireEvent.change(screen.getByLabelText("快捷链接名称 1"), { target: { value: "状态页" } });
    fireEvent.change(screen.getByLabelText("快捷链接地址 1"), {
      target: { value: "https://status.example.com" },
    });
    fireEvent.change(screen.getByLabelText("规则提示词"), {
      target: { value: "回答用中文，先给结论。\n没有依据时明确说明。" },
    });
    fireEvent.click(screen.getByRole("button", { name: "发布" }));

    await waitFor(() => {
      expect(harness.createPortalPublication).toHaveBeenCalledWith(
        expect.objectContaining({
          portal_name: "资料助手",
          portal_desc: "整理文档并回答问题",
          slug: "docs",
          prompt: "回答用中文，先给结论。\n没有依据时明确说明。",
          visibility: "open",
          model_binding_id: "binding_1",
          reasoning_effort: "medium",
          knowledge_dirs: ["/projects/flanker"],
          quick_links: [{ name: "状态页", url: "https://status.example.com" }],
        }),
        expect.objectContaining({ idempotencyKey: expect.any(String) }),
      );
    });
    expect(notify).toHaveBeenCalledWith("Portal 已发布");
  });

  it("publishes with an empty user prompt while showing the built-in merge rule", async () => {
    const harness = createClient();
    render(<PortalSettingsView client={harness.client} notify={() => {}} />);
    await screen.findByText("产品答疑");
    fireEvent.click(screen.getByRole("button", { name: "发布 Agent" }));
    expect(await screen.findByRole("heading", { name: "发布 Portal Agent" })).toBeInTheDocument();
    expect(
      screen.getByText("留空时使用系统内置规则；填写后与内置规则合并，冲突时以这里为准。"),
    ).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("Agent 名称"), { target: { value: "默认规则" } });
    fireEvent.change(screen.getByLabelText("路径"), { target: { value: "default-rules" } });
    await screen.findByRole("option", { name: "Kimi · Kimi K3.2" });
    fireEvent.change(screen.getByLabelText("模型"), { target: { value: "binding_1" } });
    fireEvent.click(screen.getByRole("button", { name: "发布" }));

    await waitFor(() => {
      expect(harness.createPortalPublication).toHaveBeenCalledWith(
        expect.objectContaining({
          portal_name: "默认规则",
          slug: "default-rules",
          prompt: "",
        }),
        expect.objectContaining({ idempotencyKey: expect.any(String) }),
      );
    });
  });

  it("replays an external question and converts it with idempotent Todo capabilities", async () => {
    const harness = createClient();
    const notify = vi.fn();
    render(<PortalSettingsView client={harness.client} notify={notify} />);
    await screen.findByText("产品答疑");

    fireEvent.click(screen.getByRole("tab", { name: "外部提问" }));
    expect(await screen.findByText("订单接口为什么返回 422？")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /订单接口为什么返回 422/ }));

    expect(await screen.findByRole("dialog")).toBeInTheDocument();
    expect(await screen.findByText("422 表示请求体校验失败。")).toBeInTheDocument();
    expect(screen.getByText("工具结果 · todo.create")).toBeInTheDocument();
    expect(screen.getByText("permission_denied")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "转为待办" }));
    await waitFor(() => {
      expect(harness.createTodo).toHaveBeenCalledWith(
        expect.objectContaining({
          title: expect.stringContaining("订单接口为什么返回 422"),
          source_type: "agent",
          source_id: "run_1",
        }),
        { idempotencyKey: "portal_todo_run_1" },
      );
      expect(harness.linkTodo).toHaveBeenCalledWith(
        expect.objectContaining({
          todo_id: "todo_1",
          expected_revision: 1,
          relation: "source",
          target_type: "portal_session",
          target_id: "session_1",
        }),
        { idempotencyKey: "portal_link_run_1" },
      );
    });
    expect(await screen.findByRole("button", { name: "已转为待办" })).toBeDisabled();
    expect(notify).toHaveBeenCalledWith("已转为待办");
  });

  it("deletes a publication only after explicit confirmation", async () => {
    const harness = createClient();
    const notify = vi.fn();
    render(<PortalSettingsView client={harness.client} notify={notify} />);
    await screen.findByText("产品答疑");

    fireEvent.click(screen.getByRole("button", { name: "编辑" }));
    expect(await screen.findByRole("heading", { name: "编辑 Portal Agent" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "删除发布" }));
    expect(screen.getByText("删除后 /portal/qa/ 不再可访问，外部提问记录保留。")).toBeInTheDocument();
    expect(harness.client.deletePortalPublication).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: "确认删除" }));
    await waitFor(() =>
      expect(harness.client.deletePortalPublication).toHaveBeenCalledWith(
        { publication_id: "pub_1", expected_revision: 1 },
        expect.objectContaining({ idempotencyKey: expect.any(String) }),
      ),
    );
    expect(notify).toHaveBeenCalledWith("已删除发布，历史外部提问保留");
  });

  it("disables copying Portal links while the local service is stopped", async () => {
    const harness = createClient({ localServiceEnabled: false });
    render(<PortalSettingsView client={harness.client} notify={() => {}} />);

    expect(
      await screen.findByText("本地服务已关闭，外部访客无法访问。请到「常规」开启。"),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "复制 产品答疑 链接" })).toBeDisabled();
  });

  it("keeps the edit form open and reports a revision conflict", async () => {
    const harness = createClient();
    vi.mocked(harness.client.updatePortalPublication).mockRejectedValueOnce(
      new WorkbenchError("revision_conflict", "内容已被其他修改更新，请刷新后重试"),
    );
    render(<PortalSettingsView client={harness.client} notify={() => {}} />);
    await screen.findByText("产品答疑");

    fireEvent.click(screen.getByRole("button", { name: "编辑" }));
    expect(await screen.findByRole("heading", { name: "编辑 Portal Agent" })).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("Agent 名称"), { target: { value: "产品答疑 Pro" } });
    fireEvent.click(screen.getByRole("button", { name: "保存" }));

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "内容已被其他修改更新，请刷新后重试",
    );
    expect(screen.getByLabelText("Agent 名称")).toHaveValue("产品答疑 Pro");
  });
});
