import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ModelsSettingsView } from "../ModelsSettingsView";
import type {
  ModelBinding,
  ModelCatalog,
  ModelConnection,
  ModelSettingsSnapshot,
  WorkbenchClient,
} from "../../workbench/client";
import { WorkbenchError } from "../../workbench/errors";

const catalog: ModelCatalog = {
  groups: ["推荐"],
  providers: [
    {
      key: "kimi",
      name: "Kimi",
      domain: "moonshot.cn",
      group: "推荐",
      mark: "K",
      description: "Moonshot 开放平台。",
      key_required: true,
      custom: false,
      variants: [
        {
          key: "cn",
          label: "国内",
          domain: "moonshot.cn",
          endpoint: "https://api.moonshot.cn/v1",
          protocols: [
            { id: "openai", label: "OpenAI 兼容", endpoint: "https://api.moonshot.cn/v1" },
          ],
        },
      ],
      models: [
        {
          id: "kimi-k3.2",
          name: "Kimi K3.2",
          family: "kimi",
          capabilities: ["text"],
          native_formats: ["chat"],
          recommended_format: "chat",
        },
        {
          id: "kimi-k3.2-flash",
          name: "Kimi K3.2 Flash",
          family: "kimi",
          capabilities: ["text"],
          native_formats: ["chat"],
          recommended_format: "chat",
        },
      ],
    },
  ],
};

function binding(overrides: Partial<ModelBinding> = {}): ModelBinding {
  return {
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
    supports_tools: false,
    supports_stream: false,
    supports_vision: false,
    context_window: 0,
    max_output_tokens: 0,
    verify_status: "unverified",
    last_verified_at_ms: null,
    revision: 1,
    created_at_ms: 0,
    updated_at_ms: 0,
    ...overrides,
  };
}

function connection(overrides: Partial<ModelConnection> = {}): ModelConnection {
  return {
    id: "connection_1",
    provider_key: "kimi",
    variant_key: "cn",
    provider_name: "Kimi",
    variant_name: "国内",
    name: "Kimi",
    endpoint_url: "https://api.moonshot.cn/v1",
    has_credential: false,
    auth_type: "auto",
    extra_headers: {},
    enabled: true,
    verify_status: "unverified",
    last_verified_at_ms: null,
    last_error_code: null,
    model_count: 1,
    revision: 1,
    created_at_ms: 0,
    updated_at_ms: 0,
    ...overrides,
  };
}

function snapshot(overrides: Partial<ModelSettingsSnapshot> = {}): ModelSettingsSnapshot {
  return {
    connections: [],
    bindings: [],
    slots: [
      {
        slot_key: "assistant",
        label: "默认助手",
        connection_id: null,
        model_binding_id: null,
        display_name: null,
        supports_tools: null,
        verify_status: null,
        follows_assistant: false,
        revision: 0,
        updated_at_ms: 0,
      },
      {
        slot_key: "quick",
        label: "快速任务",
        connection_id: null,
        model_binding_id: null,
        display_name: null,
        supports_tools: null,
        verify_status: null,
        follows_assistant: true,
        revision: 0,
        updated_at_ms: 0,
      },
      {
        slot_key: "complex",
        label: "复杂任务",
        connection_id: null,
        model_binding_id: null,
        display_name: null,
        supports_tools: null,
        verify_status: null,
        follows_assistant: true,
        revision: 0,
        updated_at_ms: 0,
      },
      {
        slot_key: "translation",
        label: "翻译",
        connection_id: null,
        model_binding_id: null,
        display_name: null,
        supports_tools: null,
        verify_status: null,
        follows_assistant: true,
        revision: 0,
        updated_at_ms: 0,
      },
    ],
    verification_runs: [],
    catalog_caches: [],
    ...overrides,
  };
}

interface FakeClientOptions {
  snapshot?: ModelSettingsSnapshot;
  removeError?: WorkbenchError;
  updateModelsError?: WorkbenchError;
}

function createClient(options: FakeClientOptions = {}) {
  const state = { snapshot: options.snapshot ?? snapshot() };
  const createModelConnection = vi.fn(async () => connection());
  const updateModelConnection = vi.fn(async () => connection());
  const updateModelConnectionModels = vi.fn(
    async (_input: { connection_id?: string; models?: unknown[] }) => {
    if (options.updateModelsError) {
      throw options.updateModelsError;
    }
    return { items: [] };
    },
  );
  const setModelSlot = vi.fn(async () => state.snapshot.slots[0]);
  const syncModelCatalog = vi.fn(async (input: { connection_id: string }) => {
    const models = [
      { id: "kimi-k3.2", name: "Kimi K3.2" },
      ...Array.from({ length: 10 }, (_, index) => ({
        id: `kimi-catalog-${index + 1}`,
        name: `Kimi Catalog ${index + 1}`,
      })),
    ];
    const cache = {
      connection_id: input.connection_id,
      models,
      synced_at_ms: 1,
      revision: 1,
    };
    state.snapshot = {
      ...state.snapshot,
      catalog_caches: [
        ...state.snapshot.catalog_caches.filter(
          (item) => item.connection_id !== input.connection_id,
        ),
        cache,
      ],
    };
    return cache;
  });
  const removeModelConnection = vi.fn(async (input: { connection_id: string }) => {
    if (options.removeError) {
      throw options.removeError;
    }
    state.snapshot = {
      ...state.snapshot,
      connections: state.snapshot.connections.filter(
        (item) => item.id !== input.connection_id,
      ),
    };
    return { id: input.connection_id, removed: true };
  });

  const client = {
    connectionState: { status: "ready" },
    modelCatalog: vi.fn(async () => catalog),
    modelSettings: vi.fn(async () => state.snapshot),
    createModelConnection,
    updateModelConnection,
    removeModelConnection,
    updateModelConnectionModels,
    setModelSlot,
    syncModelCatalog,
    info: vi.fn(async () => ({ name: "Flanker", version: "0.0.5" })),
  } as unknown as WorkbenchClient;

  return {
    client,
    state,
    createModelConnection,
    updateModelConnection,
    updateModelConnectionModels,
    setModelSlot,
    syncModelCatalog,
    removeModelConnection,
  };
}

describe("ModelsSettingsView", () => {
  it("shows only the translation usage slot and the empty connection state", async () => {
    const { client } = createClient();
    render(<ModelsSettingsView client={client} notify={() => {}} />);

    expect(await screen.findByText("模型用途")).toBeInTheDocument();
    expect(screen.getByText("翻译")).toBeInTheDocument();
    expect(screen.queryByText("默认助手")).not.toBeInTheDocument();
    expect(screen.queryByText("快速任务")).not.toBeInTheDocument();
    expect(screen.queryByText("复杂任务")).not.toBeInTheDocument();
    expect(screen.getByText("模型提供方连接")).toBeInTheDocument();
    expect(screen.getByText(/还没有模型提供方/)).toBeInTheDocument();
    expect(screen.queryAllByText("未验证").length).toBe(0);
  });

  it("walks the provider, credential and model steps before creating a connection", async () => {
    const { client, createModelConnection, updateModelConnectionModels } = createClient();
    render(<ModelsSettingsView client={client} notify={() => {}} />);

    fireEvent.click(await screen.findByRole("button", { name: /添加提供方/ }));
    expect(await screen.findByRole("heading", { name: "选择服务商" })).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: /Kimi/ }));
    expect(await screen.findByRole("heading", { name: "配置接入" })).toBeInTheDocument();

    fireEvent.change(screen.getByLabelText("连接名称"), { target: { value: "我的 Kimi" } });
    fireEvent.change(screen.getByLabelText("API 密钥"), { target: { value: "sk-local-only" } });
    fireEvent.click(screen.getByRole("button", { name: "选择模型" }));

    expect(await screen.findByRole("heading", { name: "选择模型" })).toBeInTheDocument();
    const modelRow = (await screen.findByText("Kimi K3.2")).closest("label");
    expect(modelRow).not.toBeNull();
    fireEvent.click(within(modelRow as HTMLElement).getByRole("checkbox"));
    fireEvent.click(screen.getByRole("button", { name: "保存" }));

    await waitFor(() => {
      expect(createModelConnection).toHaveBeenCalledWith(
        expect.objectContaining({
          provider_key: "kimi",
          variant_key: "cn",
          name: "我的 Kimi",
          endpoint_url: "https://api.moonshot.cn/v1",
          api_key: "sk-local-only",
        }),
      );
      expect(updateModelConnectionModels).toHaveBeenCalledWith(
        expect.objectContaining({
          connection_id: "connection_1",
          models: [expect.objectContaining({ remote_model_id: "kimi-k3.2" })],
        }),
      );
    });
  });

  it("assigns a locally stored model to a usage slot", async () => {
    const { client, setModelSlot } = createClient({
      snapshot: snapshot({
        connections: [connection()],
        bindings: [
          binding({
            capabilities: ["text", "image", "video"],
            verify_status: "verified",
            supports_tools: true,
          }),
        ],
      }),
    });
    render(<ModelsSettingsView client={client} notify={() => {}} />);

    const slotRow = (await screen.findByText("翻译")).closest(".model-slot-row");
    expect(slotRow).not.toBeNull();
    fireEvent.click(within(slotRow as HTMLElement).getByRole("button"));
    expect(await screen.findByRole("dialog", { name: /选择翻译模型/ })).toBeInTheDocument();
    const option = (await screen.findByText("Kimi K3.2")).closest("label");
    expect(option).not.toBeNull();
    expect(within(option as HTMLElement).getByText("文本")).toBeInTheDocument();
    expect(within(option as HTMLElement).getByText("图像")).toBeInTheDocument();
    expect(within(option as HTMLElement).getByText("视频")).toBeInTheDocument();
    expect(within(option as HTMLElement).getByText("工具调用")).toBeInTheDocument();

    fireEvent.click(await screen.findByText("Kimi K3.2"));
    fireEvent.click(screen.getByRole("button", { name: "保存" }));

    await waitFor(() => {
      expect(setModelSlot).toHaveBeenCalledWith({
        slot_key: "translation",
        connection_id: "connection_1",
        model_binding_id: "binding_1",
      });
    });
  });

  it("keeps a slot-protected connection from being disabled", async () => {
    const { client, updateModelConnection } = createClient({
      snapshot: snapshot({
        connections: [connection()],
        bindings: [binding()],
        slots: [
          {
            slot_key: "translation",
            label: "翻译",
            connection_id: "connection_1",
            model_binding_id: "binding_1",
            display_name: "Kimi K3.2",
            supports_tools: true,
            verify_status: "verified",
            follows_assistant: false,
            revision: 1,
            updated_at_ms: 0,
          },
        ],
      }),
    });
    render(<ModelsSettingsView client={client} notify={() => {}} />);

    const toggle = await screen.findByRole("switch", { name: /启用连接/ });
    expect(toggle).toBeEnabled();
    fireEvent.click(toggle);

    await waitFor(() => {
      expect(updateModelConnection).toHaveBeenCalledWith(
        expect.objectContaining({ enabled: false }),
      );
    });
  });
  it("shows unadded synced models and adds all in one action", async () => {
    const { client, syncModelCatalog, updateModelConnectionModels } = createClient({
      snapshot: snapshot({
        connections: [connection()],
        bindings: [binding()],
      }),
    });
    render(<ModelsSettingsView client={client} notify={() => {}} />);

    fireEvent.click(await screen.findByRole("button", { name: /Kimi/ }));
    fireEvent.click(await screen.findByRole("button", { name: "同步模型" }));
    await waitFor(() => {
      expect(syncModelCatalog).toHaveBeenCalledWith({ connection_id: "connection_1" });
    });
    expect(await screen.findByRole("heading", { name: "未添加模型" })).toBeInTheDocument();
    expect(screen.getByText("kimi-catalog-10")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "全部添加" }));
    await waitFor(() => {
      const call = updateModelConnectionModels.mock.calls.at(-1)?.[0] as
        | { models?: unknown[] }
        | undefined;
      expect(call?.models).toHaveLength(11);
    });
  });

  it("blocks unverified tool-less models from usage slots", async () => {
    const { client } = createClient({
      snapshot: snapshot({
        connections: [connection()],
        bindings: [binding()],
      }),
    });
    render(<ModelsSettingsView client={client} notify={() => {}} />);

    const slotRow = (await screen.findByText("翻译")).closest(".model-slot-row");
    expect(slotRow).not.toBeNull();
    fireEvent.click(within(slotRow as HTMLElement).getByRole("button"));
    const option = (await screen.findByText("Kimi K3.2")).closest("label");
    expect(option).not.toBeNull();
    expect(within(option as HTMLElement).getByRole("radio")).toBeDisabled();
    expect(within(option as HTMLElement).getByText("模型不可用，请重新保存")).toBeInTheDocument();
  });
  it("removes a new connection when automatic verification fails", async () => {
    const { client, removeModelConnection } = createClient({
      updateModelsError: new WorkbenchError(
        "validation_failed",
        "模型验证未通过，未保存：Kimi K3.2（rate_limited）",
      ),
    });
    render(<ModelsSettingsView client={client} notify={() => {}} />);

    fireEvent.click(await screen.findByRole("button", { name: /添加提供方/ }));
    fireEvent.click(await screen.findByRole("button", { name: /Kimi/ }));
    fireEvent.change(screen.getByLabelText("API 密钥"), { target: { value: "sk-local-only" } });
    fireEvent.click(screen.getByRole("button", { name: "选择模型" }));
    const modelRow = (await screen.findByText("Kimi K3.2")).closest("label");
    expect(modelRow).not.toBeNull();
    fireEvent.click(within(modelRow as HTMLElement).getByRole("checkbox"));
    fireEvent.click(screen.getByRole("button", { name: "保存" }));

    await waitFor(() => {
      expect(removeModelConnection).toHaveBeenCalledWith({
        connection_id: "connection_1",
        expected_revision: 1,
      });
    });
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "模型验证未通过，未保存：Kimi K3.2（rate_limited）",
    );
  });

  it("supports keyboard drawer dismissal and manual model IDs", async () => {
    const { client, updateModelConnectionModels } = createClient({
      snapshot: snapshot({
        connections: [connection()],
        bindings: [binding()],
      }),
    });
    render(<ModelsSettingsView client={client} notify={() => {}} />);

    fireEvent.click(await screen.findByRole("button", { name: /Kimi/ }));
    fireEvent.click(await screen.findByRole("button", { name: "管理模型" }));
    let drawer = await screen.findByRole("dialog", { name: "管理模型" });
    expect(within(drawer).getByLabelText("搜索模型")).toHaveFocus();
    fireEvent.keyDown(drawer, { key: "Escape" });
    await waitFor(() => {
      expect(screen.queryByRole("dialog", { name: "管理模型" })).not.toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole("button", { name: "管理模型" }));
    drawer = await screen.findByRole("dialog", { name: "管理模型" });
    fireEvent.change(within(drawer).getByLabelText("手动输入模型 ID"), {
      target: { value: "custom-manual-model" },
    });
    fireEvent.click(within(drawer).getByRole("button", { name: "添加模型 ID" }));
    fireEvent.click(within(drawer).getByRole("button", { name: "保存" }));

    await waitFor(() => {
      expect(updateModelConnectionModels).toHaveBeenCalledWith(
        expect.objectContaining({
          connection_id: "connection_1",
          models: expect.arrayContaining([
            expect.objectContaining({
              remote_model_id: "custom-manual-model",
              upstream_format: "chat",
            }),
          ]),
        }),
      );
    });
  });
});
