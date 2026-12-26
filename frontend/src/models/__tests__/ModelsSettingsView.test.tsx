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
      ],
    },
  ],
};

function binding(overrides: Partial<ModelBinding> = {}): ModelBinding {
  return {
    id: "binding_1",
    workspace_id: "ws_1",
    connection_id: "connection_1",
    remote_model_id: "kimi-k3.2",
    display_name: "Kimi K3.2",
    alias: null,
    native_formats: ["chat"],
    recommended_format: "chat",
    upstream_format: null,
    resolved_base_url: null,
    capabilities: ["text"],
    verify_status: "unverified",
    revision: 1,
    created_at_ms: 0,
    updated_at_ms: 0,
    ...overrides,
  };
}

function connection(overrides: Partial<ModelConnection> = {}): ModelConnection {
  return {
    id: "connection_1",
    workspace_id: "ws_1",
    provider_key: "kimi",
    variant_key: "cn",
    provider_name: "Kimi",
    variant_name: "国内",
    name: "Kimi",
    endpoint_url: "https://api.moonshot.cn/v1",
    has_credential: false,
    enabled: true,
    verify_status: "unverified",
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
        follows_assistant: true,
        revision: 0,
        updated_at_ms: 0,
      },
    ],
    ...overrides,
  };
}

interface FakeClientOptions {
  snapshot?: ModelSettingsSnapshot;
  createError?: WorkbenchError;
  removeError?: WorkbenchError;
}

function createClient(options: FakeClientOptions = {}) {
  const state = { snapshot: options.snapshot ?? snapshot() };
  const createModelConnection = vi.fn(async (_input: Record<string, unknown>) =>
    connection(),
  );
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
  const updateModelConnection = vi.fn(async () => connection());
  const updateModelConnectionModels = vi.fn(async () => ({ items: [] }));
  const setModelSlot = vi.fn(async () => state.snapshot.slots[0]);
  const modelSettings = vi.fn(async () => state.snapshot);
  const modelCatalog = vi.fn(async () => catalog);

  const client = {
    connectionState: { status: "ready" },
    modelCatalog,
    modelSettings,
    createModelConnection: vi.fn(async (input: Record<string, unknown>) => {
      if (options.createError) {
        throw options.createError;
      }
      return createModelConnection(input);
    }),
    updateModelConnection,
    removeModelConnection,
    updateModelConnectionModels,
    setModelSlot,
    info: vi.fn(async () => ({ name: "Flanker", version: "0.0.2" })),
  } as unknown as WorkbenchClient;

  return { client, state, createModelConnection, removeModelConnection, setModelSlot };
}

describe("ModelsSettingsView", () => {
  it("renders usage slots and the empty connection state", async () => {
    const { client } = createClient();
    render(<ModelsSettingsView client={client} notify={() => {}} />);

    expect(await screen.findByText("默认助手")).toBeInTheDocument();
    expect(screen.getByText("快速任务")).toBeInTheDocument();
    expect(screen.getByText("复杂任务")).toBeInTheDocument();
    expect(await screen.findByText(/还没有模型连接/)).toBeInTheDocument();
  });

  it("creates a connection from the provider directory without network checks", async () => {
    const { client, createModelConnection } = createClient();
    render(<ModelsSettingsView client={client} notify={() => {}} />);

    fireEvent.click(await screen.findByRole("button", { name: "添加连接" }));
    fireEvent.click(await screen.findByRole("button", { name: /Kimi/ }));
    fireEvent.change(screen.getByLabelText("连接名称"), {
      target: { value: "我的 Kimi" },
    });
    fireEvent.change(screen.getByLabelText("API 密钥"), {
      target: { value: "sk-local-only" },
    });
    fireEvent.click(screen.getByRole("button", { name: "添加" }));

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
    });
  });

  it("keeps slot-protected connections from being removed", async () => {
    const { client, removeModelConnection } = createClient({
      snapshot: snapshot({
        connections: [connection()],
        bindings: [binding()],
        slots: [
          {
            slot_key: "assistant",
            label: "默认助手",
            connection_id: "connection_1",
            model_binding_id: "binding_1",
            display_name: "Kimi K3.2",
            follows_assistant: false,
            revision: 1,
            updated_at_ms: 0,
          },
          {
            slot_key: "quick",
            label: "快速任务",
            connection_id: "connection_1",
            model_binding_id: "binding_1",
            display_name: "Kimi K3.2",
            follows_assistant: false,
            revision: 1,
            updated_at_ms: 0,
          },
          {
            slot_key: "complex",
            label: "复杂任务",
            connection_id: "connection_1",
            model_binding_id: "binding_1",
            display_name: "Kimi K3.2",
            follows_assistant: false,
            revision: 1,
            updated_at_ms: 0,
          },
        ],
      }),
    });
    render(<ModelsSettingsView client={client} notify={() => {}} />);

    const row = await screen.findByRole("button", { name: /Kimi/ });
    fireEvent.click(row);

    const detail = await screen.findByText("API 地址");
    expect(detail).toBeInTheDocument();
    const removeButton = screen.getByRole("button", { name: "移除连接" });
    expect(removeButton).toBeDisabled();
    fireEvent.click(removeButton);
    expect(removeModelConnection).not.toHaveBeenCalled();
  });

  it("reports server side slot protection errors next to the action", async () => {
    const { client } = createClient({
      snapshot: snapshot({ connections: [connection()] }),
      removeError: new WorkbenchError(
        "validation_failed",
        "连接正被「默认助手」使用，无法移除或停用",
      ),
    });
    render(<ModelsSettingsView client={client} notify={() => {}} />);

    fireEvent.click(await screen.findByRole("button", { name: /Kimi/ }));
    const detail = await screen.findByRole("button", { name: "移除连接" });
    fireEvent.click(detail);

    expect(
      await screen.findByText("连接正被「默认助手」使用，无法移除或停用"),
    ).toBeInTheDocument();
  });

  it("assigns a slot to a locally stored model", async () => {
    const { client, setModelSlot } = createClient({
      snapshot: snapshot({
        connections: [connection()],
        bindings: [binding()],
      }),
    });
    render(<ModelsSettingsView client={client} notify={() => {}} />);

    const assistantRow = (await screen.findByText("默认助手")).closest("li");
    expect(assistantRow).not.toBeNull();
    fireEvent.click(within(assistantRow as HTMLElement).getByRole("button", { name: "选择模型" }));
    fireEvent.click(await screen.findByRole("button", { name: /Kimi K3.2/ }));

    await waitFor(() => {
      expect(setModelSlot).toHaveBeenCalledWith({
        slot_key: "assistant",
        connection_id: "connection_1",
        model_binding_id: "binding_1",
      });
    });
  });
});
