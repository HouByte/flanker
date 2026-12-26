import { useMemo, useState } from "react";
import type {
  ModelBinding,
  ModelBindingInput,
  ModelCatalogModel,
  ModelCatalogProvider,
  ModelCatalogVariant,
  ModelConnection,
  ModelRemoteCatalogModel,
  ModelSlotKey,
  WorkbenchClient,
} from "../workbench/client";
import { Icon } from "../components/Icons";
import { ConnectionDetail } from "./ConnectionDetail";
import { ConnectionForm, type ConnectionDraft } from "./ConnectionForm";
import { ModelDialog } from "./ModelDialog";
import { ModelManageDrawer } from "./ModelManageDrawer";
import { ModelSelectionList } from "./ModelSelectionList";
import { ModelSlotPanel } from "./ModelSlotPanel";
import { ProviderConnectionList } from "./ProviderConnectionList";
import { ProviderDirectory } from "./ProviderDirectory";
import { SlotPickerDrawer } from "./SlotPickerDrawer";
import {
  capabilityLabel,
  formatLabel,
  isModelSelectable,
  isRuntimeFormat,
  preferredRuntimeFormat,
} from "./modelLabels";
import { modelErrorMessage, useModelSettings } from "./useModelSettings";

type ModelView =
  | { kind: "overview" }
  | { kind: "directory" }
  | { kind: "config"; providerKey: string; variantKey: string }
  | { kind: "selection"; providerKey: string; variantKey: string }
  | { kind: "detail"; connectionId: string };

type ModelDialogState =
  | { kind: "format"; bindingId: string }
  | { kind: "endpoint"; connectionId: string }
  | { kind: "key"; connectionId: string }
  | null;

interface ModelsSettingsViewProps {
  client: WorkbenchClient;
  notify: (message: string) => void;
}

export function ModelsSettingsView({ client, notify }: ModelsSettingsViewProps) {
  const { status, error, catalog, snapshot, reload } = useModelSettings(client);
  const [view, setView] = useState<ModelView>({ kind: "overview" });
  const [draft, setDraft] = useState<ConnectionDraft>({
    name: "",
    endpointUrl: "",
    apiKey: "",
    authType: "auto",
    extraHeaders: "",
    revealKey: false,
  });
  const [selectedModels, setSelectedModels] = useState<Record<string, boolean>>({});
  const [modelFormats, setModelFormats] = useState<Record<string, string | null>>({});
  const [expandedModelId, setExpandedModelId] = useState<string | null>(null);
  const [modelQuery, setModelQuery] = useState("");
  const [modelCapability, setModelCapability] = useState("all");
  const [manageConnectionId, setManageConnectionId] = useState<string | null>(null);
  const [slotKey, setSlotKey] = useState<ModelSlotKey | null>(null);
  const [dialog, setDialog] = useState<ModelDialogState>(null);
  const [dialogValue, setDialogValue] = useState("");
  const [busy, setBusy] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);

  const run = async (action: () => Promise<void>) => {
    setBusy(true);
    setActionError(null);
    try {
      await action();
    } catch (nextError) {
      setActionError(modelErrorMessage(nextError));
    } finally {
      setBusy(false);
    }
  };

  const connections = useMemo(() => snapshot?.connections ?? [], [snapshot]);
  const bindings = useMemo(() => snapshot?.bindings ?? [], [snapshot]);
  const catalogCaches = useMemo(
    () => snapshot?.catalog_caches ?? [],
    [snapshot],
  );

  const provider = useMemo(() => {
    if (view.kind !== "config" && view.kind !== "selection") {
      return null;
    }
    return catalog?.providers.find((item) => item.key === view.providerKey) ?? null;
  }, [catalog, view]);

  const variant = useMemo(() => {
    if (view.kind !== "config" && view.kind !== "selection") {
      return null;
    }
    return provider?.variants.find((item) => item.key === view.variantKey) ?? null;
  }, [provider, view]);

  const detailConnection = useMemo(() => {
    if (view.kind !== "detail") {
      return null;
    }
    return connections.find((item) => item.id === view.connectionId) ?? null;
  }, [connections, view]);

  const manageConnection = useMemo(() => {
    if (!manageConnectionId) {
      return null;
    }
    return connections.find((item) => item.id === manageConnectionId) ?? null;
  }, [connections, manageConnectionId]);

  const models = useMemo(
    () => (provider?.models ?? []).filter((model) => model.available !== false),
    [provider],
  );

  const visibleModels = useMemo(() => {
    const needle = modelQuery.trim().toLowerCase();
    return models.filter((model) => {
      if (modelCapability !== "all" && !model.capabilities.includes(modelCapability)) {
        return false;
      }
      if (!needle) {
        return true;
      }
      return (
        model.name.toLowerCase().includes(needle) ||
        model.id.toLowerCase().includes(needle)
      );
    });
  }, [modelCapability, modelQuery, models]);

  const modelCapabilities = useMemo(() => {
    const values = new Set<string>();
    for (const model of models) {
      for (const item of model.capabilities) {
        values.add(item);
      }
    }
    return Array.from(values);
  }, [models]);

  const selectedCount = Object.values(selectedModels).filter(Boolean).length;

  if (status === "loading") {
    return <p className="model-panel-message">正在读取模型配置…</p>;
  }

  if (status === "error") {
    return (
      <section className="settings-panel">
        <p className="model-field-error" role="alert">{error ?? "无法读取模型配置"}</p>
        <button className="btn" type="button" onClick={() => void reload()}>
          重试
        </button>
      </section>
    );
  }

  const openDirectory = () => {
    setActionError(null);
    setView({ kind: "directory" });
  };

  const selectProvider = (
    nextProvider: ModelCatalogProvider,
    nextVariant: ModelCatalogVariant,
  ) => {
    setActionError(null);
    setDraft({
      name: "",
      endpointUrl: nextVariant.endpoint,
      apiKey: "",
      authType: "auto",
      extraHeaders: "",
      revealKey: false,
    });
    setSelectedModels({});
    setModelFormats({});
    setModelQuery("");
    setModelCapability("all");
    setView({
      kind: "config",
      providerKey: nextProvider.key,
      variantKey: nextVariant.key,
    });
  };

  const goToSelection = () => {
    if (!draft.endpointUrl.trim()) {
      setActionError("请填写 API 地址");
      return;
    }
    setActionError(null);
    setView({
      kind: "selection",
      providerKey: provider?.key ?? "",
      variantKey: variant?.key ?? "",
    });
  };

  const toggleModel = (model: ModelCatalogModel) => {
    if (!isModelSelectable(model)) {
      return;
    }
    setSelectedModels((current) => ({
      ...current,
      [model.id]: !current[model.id],
    }));
  };

  const setModelFormat = (model: ModelCatalogModel, format: string | null) => {
    setModelFormats((current) => ({ ...current, [model.id]: format }));
  };

  const createConnection = () => {
    if (!provider || !variant) {
      return;
    }
    if (!selectedCount) {
      setActionError("至少选择 1 个模型");
      return;
    }
    let extraHeaders: Record<string, string> | undefined;
    if (draft.extraHeaders.trim()) {
      try {
        const parsed: unknown = JSON.parse(draft.extraHeaders);
        if (
          !parsed ||
          typeof parsed !== "object" ||
          Array.isArray(parsed) ||
          Object.values(parsed).some((value) => typeof value !== "string")
        ) {
          throw new Error("invalid headers");
        }
        extraHeaders = Object.fromEntries(
          Object.entries(parsed as Record<string, string>).map(([key, value]) => [
            key,
            value.trim(),
          ]),
        );
      } catch {
        setActionError("额外请求头必须是字符串键值组成的 JSON 对象");
        return;
      }
    }
    void run(async () => {
      let created: ModelConnection | null = null;
      try {
        created = await client.createModelConnection({
          provider_key: provider.key,
          variant_key: variant.key,
          name: draft.name.trim() || undefined,
          endpoint_url: draft.endpointUrl.trim(),
          api_key: draft.apiKey.trim() || undefined,
          auth_type: draft.authType,
          extra_headers: extraHeaders,
        });
        const payload: ModelBindingInput[] = models
          .filter((model) => selectedModels[model.id])
          .map((model) => ({
            remote_model_id: model.id,
            display_name: model.name,
            native_formats: model.native_formats,
            recommended_format: model.recommended_format,
            upstream_format:
              modelFormats[model.id] ?? preferredRuntimeFormat(model),
            capabilities: model.capabilities,
          }));
        await client.updateModelConnectionModels({
          connection_id: created.id,
          expected_revision: created.revision,
          models: payload,
        });
      } catch (nextError) {
        if (created) {
          try {
            await client.removeModelConnection({
              connection_id: created.id,
              expected_revision: created.revision,
            });
          } catch {
            const latest = await client.modelSettings().catch(() => null);
            const current = latest?.connections.find((item) => item.id === created?.id);
            if (current) {
              await client.removeModelConnection({
                connection_id: current.id,
                expected_revision: current.revision,
              }).catch(() => undefined);
            }
          }
        }
        throw nextError;
      }
      setView({ kind: "detail", connectionId: created.id });
      notify("已保存");
      await reload();
    });
  };

  const toggleEnabled = (connection: ModelConnection) => {
    void run(async () => {
      await client.updateModelConnection({
        connection_id: connection.id,
        expected_revision: connection.revision,
        enabled: !connection.enabled,
      });
      await reload();
    });
  };

  const syncCatalog = (connection: ModelConnection) => {
    void run(async () => {
      const customFormat =
        connection.provider_key === "custom"
          ? bindings
              .filter((binding) => binding.connection_id === connection.id)
              .map((binding) => binding.upstream_format ?? binding.recommended_format)
              .find((format) => format && format !== "responses")
          : null;
      const cache = await client.syncModelCatalog({
        connection_id: connection.id,
        ...(customFormat ? { upstream_format: customFormat } : {}),
      });
      notify(`已同步 ${cache.models.length} 个模型`);
      await reload();
    });
  };

  const syncAll = () => {
    if (!connections.length) {
      return;
    }
    void run(async () => {
      let total = 0;
      for (const connection of connections) {
        const customFormat =
          connection.provider_key === "custom"
            ? bindings
                .filter((binding) => binding.connection_id === connection.id)
                .map((binding) => binding.upstream_format ?? binding.recommended_format)
                .find((format) => format && format !== "responses")
            : null;
        const cache = await client.syncModelCatalog({
          connection_id: connection.id,
          ...(customFormat ? { upstream_format: customFormat } : {}),
        });
        total += cache.models.length;
      }
      notify(`已同步 ${connections.length} 个连接，共 ${total} 个模型`);
      await reload();
    });
  };

  const applyModels = (
    connection: ModelConnection,
    payload: ModelBindingInput[],
    successMessage = "已保存",
  ) => {
    void run(async () => {
      await client.updateModelConnectionModels({
        connection_id: connection.id,
        expected_revision: connection.revision,
        models: payload,
      });
      setManageConnectionId(null);
      notify(successMessage);
      await reload();
    });
  };

  const bindingInput = (binding: ModelBinding): ModelBindingInput => ({
    remote_model_id: binding.remote_model_id,
    display_name: binding.display_name,
    alias: binding.alias,
    native_formats: binding.native_formats,
    recommended_format: binding.recommended_format,
    upstream_format: binding.upstream_format,
    resolved_base_url: binding.resolved_base_url,
    capabilities: binding.capabilities,
  });

  const addCatalogModels = (
    connection: ModelConnection,
    remoteModels: ModelRemoteCatalogModel[],
  ) => {
    const current = bindings.filter((item) => item.connection_id === connection.id);
    const boundIDs = new Set(current.map((item) => item.remote_model_id.toLowerCase()));
    const catalogProvider = catalog?.providers.find(
      (item) => item.key === connection.provider_key,
    );
    const variant = catalogProvider?.variants.find(
      (item) => item.key === connection.variant_key,
    );
    const fallbackFormats = Array.from(
      new Set(
        (variant?.protocols ?? [])
          .map((protocol) => (protocol.id === "openai" ? "chat" : protocol.id))
          .filter(isRuntimeFormat),
      ),
    );
    const additions = remoteModels
      .filter((remote) => remote.available !== false && !boundIDs.has(remote.id.toLowerCase()))
      .map((remote) => {
        const known = catalogProvider?.models.find(
          (item) => item.id.toLowerCase() === remote.id.toLowerCase(),
        );
        const knownFormats =
          known?.native_formats.filter(isRuntimeFormat) ?? [];
        const formats = knownFormats.length ? knownFormats : fallbackFormats;
        return {
          remote_model_id: remote.id,
          display_name: known?.name ?? remote.name ?? remote.id,
          native_formats: formats,
          recommended_format:
            (known && preferredRuntimeFormat(known)) ?? formats[0] ?? "chat",
          upstream_format:
            (known && preferredRuntimeFormat(known)) ?? formats[0] ?? "chat",
          capabilities: known?.capabilities ?? remote.capabilities ?? [],
        } satisfies ModelBindingInput;
      });
    if (!additions.length) {
      notify("目录中的模型均已绑定");
      return;
    }
    applyModels(
      connection,
      [...current.map(bindingInput), ...additions],
      `已添加并验证 ${additions.length} 个模型`,
    );
  };

  const removeBinding = (connection: ModelConnection, binding: ModelBinding) => {
    const current = bindings.filter((item) => item.connection_id === connection.id);
    applyModels(
      connection,
      current.filter((item) => item.id !== binding.id).map(bindingInput),
    );
  };

  const saveSlot = (binding: ModelBinding | null) => {
    if (!slotKey) {
      return;
    }
    void run(async () => {
      await client.setModelSlot({
        slot_key: slotKey,
        connection_id: binding?.connection_id ?? null,
        model_binding_id: binding?.id ?? null,
      });
      setSlotKey(null);
      notify("用途已更新");
      await reload();
    });
  };

  const replaceKey = (connection: ModelConnection) => {
    setDialogValue("");
    setDialog({ kind: "key", connectionId: connection.id });
  };

  const editEndpoint = (connection: ModelConnection) => {
    setDialogValue(connection.endpoint_url);
    setDialog({ kind: "endpoint", connectionId: connection.id });
  };

  const editFormat = (binding: ModelBinding) => {
    setDialogValue(binding.upstream_format ?? binding.recommended_format ?? "");
    setDialog({ kind: "format", bindingId: binding.id });
  };

  const confirmDialog = () => {
    if (!dialog) {
      return;
    }
    if (dialog.kind === "format") {
      const binding = bindings.find((item) => item.id === dialog.bindingId);
      const connection = binding
        ? (connections.find((item) => item.id === binding.connection_id) ?? null)
        : null;
      if (!binding || !connection) {
        setDialog(null);
        return;
      }
      void run(async () => {
        await client.updateModelConnectionModels({
          connection_id: connection.id,
          expected_revision: connection.revision,
          models: bindings
            .filter((item) => item.connection_id === connection.id)
            .map((item) => ({
              remote_model_id: item.remote_model_id,
              display_name: item.display_name,
              alias: item.alias,
              native_formats: item.native_formats,
              recommended_format: item.recommended_format,
              upstream_format:
                item.id === binding.id ? dialogValue || null : item.upstream_format,
              resolved_base_url: item.resolved_base_url,
              capabilities: item.capabilities,
            })),
        });
        setDialog(null);
        notify("上游格式已更新");
        await reload();
      });
      return;
    }
    const connection = connections.find((item) => item.id === dialog.connectionId);
    if (!connection) {
      setDialog(null);
      return;
    }
    void run(async () => {
      await client.updateModelConnection({
        connection_id: connection.id,
        expected_revision: connection.revision,
        ...(dialog.kind === "endpoint"
          ? { endpoint_url: dialogValue.trim() }
          : { api_key: dialogValue.trim() }),
      });
      setDialog(null);
      notify("连接已更新");
      await reload();
    });
  };
  const renderOverview = () => (
    <div className="model-page">
      <header className="model-overview-head">
        <div className="view-header">
          <p className="view-eyebrow">SETTINGS · MODELS</p>
          <h1>模型</h1>
        </div>
        <button className="btn primary model-head-action" type="button" onClick={openDirectory}>
          <Icon name="plus" size={13} />
          添加提供方
        </button>
      </header>
      <div className="model-overview-stack">
        <ModelSlotPanel snapshot={snapshot} onPick={(key) => setSlotKey(key)} />
        <section className="settings-panel" aria-label="模型提供方连接">
          <div className="model-panel-head">
            <div>
              <h2>模型提供方连接</h2>
            </div>
            <div className="model-panel-actions">
              <span className="model-count">{connections.length} 个连接</span>
              <button
                className="btn ghost"
                type="button"
                disabled={busy || !connections.length}
                onClick={syncAll}
              >
                同步全部
              </button>
            </div>
          </div>
          {connections.length ? (
            <ProviderConnectionList
              connections={connections}
              snapshot={snapshot}
              catalog={catalog}
              busyId={busy ? (detailConnection?.id ?? null) : null}
              onOpen={(connection) =>
                setView({ kind: "detail", connectionId: connection.id })
              }
              onToggleEnabled={toggleEnabled}
            />
          ) : (
            <p className="model-empty-state">
              <strong>还没有模型提供方</strong>
              <span>添加并启用第一个提供方后，才能选择默认模型。</span>
            </p>
          )}
        </section>
        {actionError ? (
          <p className="model-field-error" role="alert">{actionError}</p>
        ) : null}
      </div>
    </div>
  );

  const renderSelection = (providerKey: string, variantKey: string) => (
    <div className="model-page">
      <header className="model-flow-head">
        <button className="btn ghost model-back-btn" type="button" onClick={() => setView({ kind: "config", providerKey, variantKey })}>
          <Icon name="arrow-left" size={13} />
          返回
        </button>
        <div className="model-flow-copy">
          <h1>选择模型</h1>
        </div>
        <ol className="model-steps" aria-label="添加提供方进度">
          <li className="model-step is-done">
            <span className="model-step-dot">1</span>
            服务商与凭据
          </li>
          <li className="model-step is-active">
            <span className="model-step-dot">2</span>
            选择模型
          </li>
        </ol>
      </header>
      <div className="model-provider-strip">
        <span className="model-avatar sm">{provider?.mark ?? "·"}</span>
        <span className="copy">
          <strong>{provider?.name ?? ""}</strong>
          <span>
            {variant?.label ?? ""} · {draft.apiKey ? "已填写密钥" : "未填写密钥"}
          </span>
        </span>
        <button className="model-text-btn" type="button" onClick={() => setView({ kind: "config", providerKey, variantKey })}>
          修改凭据
        </button>
      </div>
      <div className="model-toolbar">
        <div className="model-search-shell">
          <Icon name="search" size={13} />
          <input
            className="model-search-input"
            type="search"
            value={modelQuery}
            placeholder="搜索模型名称或 ID…"
            aria-label="搜索模型"
            autoComplete="off"
            onChange={(event) => setModelQuery(event.target.value)}
          />
        </div>
        <div className="model-cap-tabs" role="group" aria-label="按能力筛选模型">
          <button
            className={"model-cap-tab" + (modelCapability === "all" ? " is-active" : "")}
            type="button"
            aria-pressed={modelCapability === "all"}
            onClick={() => setModelCapability("all")}
          >
            全部
            <span className="n">{models.length}</span>
          </button>
          {modelCapabilities.map((item) => (
            <button
              className={"model-cap-tab" + (modelCapability === item ? " is-active" : "")}
              type="button"
              key={item}
              aria-pressed={modelCapability === item}
              onClick={() => setModelCapability(item)}
            >
              {capabilityLabel(item)}
              <span className="n">
                {models.filter((model) => model.capabilities.includes(item)).length}
              </span>
            </button>
          ))}
        </div>
      </div>
      <div className="model-select-bar">
        <span className="copy">当前筛选 {visibleModels.length} 个模型</span>
        <button className="model-text-btn" type="button" onClick={() => {
          const next: Record<string, boolean> = {};
          for (const model of visibleModels) {
            if (isModelSelectable(model)) {
              next[model.id] = true;
            }
          }
          setSelectedModels((current) => ({ ...current, ...next }));
        }}>
          全选当前结果
        </button>
      </div>
      <ModelSelectionList
        models={visibleModels}
        selected={selectedModels}
        formats={modelFormats}
        expandedId={expandedModelId}
        onToggle={toggleModel}
        onExpand={(model) =>
          setExpandedModelId((current) => (current === model.id ? null : model.id))
        }
        onFormatChange={setModelFormat}
      />
      {actionError ? (
        <p className="model-field-error model-save-error" role="alert">{actionError}</p>
      ) : null}
      <div className="model-pane-footer">
        <span className="summary">
          {selectedCount ? "已选择 " + selectedCount + " 个模型" : "至少选择 1 个模型"}
        </span>
        <div className="actions">
          <button className="btn ghost" type="button" onClick={() => setView({ kind: "config", providerKey, variantKey })}>
            上一步
          </button>
          <button className="btn primary" type="button" disabled={busy || !selectedCount} onClick={createConnection}>
            保存
          </button>
        </div>
      </div>
    </div>
  );

  let content = renderOverview();
  if (view.kind === "directory") {
    content = (
      <ProviderDirectory
        catalog={catalog}
        onSelect={selectProvider}
        onBack={() => setView({ kind: "overview" })}
      />
    );
  } else if (view.kind === "config" && provider && variant) {
    content = (
      <ConnectionForm
        provider={provider}
        variant={variant}
        draft={draft}
        busy={busy}
        error={actionError}
        onChange={(patch) => setDraft((current) => ({ ...current, ...patch }))}
        onNext={goToSelection}
        onBack={() => setView({ kind: "overview" })}
      />
    );
  } else if (view.kind === "selection" && provider && variant) {
    content = renderSelection(view.providerKey, view.variantKey);
  } else if (view.kind === "detail" && detailConnection) {
    content = (
      <ConnectionDetail
        connection={detailConnection}
        bindings={bindings.filter((item) => item.connection_id === detailConnection.id)}
        slots={snapshot?.slots ?? []}
        catalog={catalog}
        catalogCache={
          catalogCaches.find((cache) => cache.connection_id === detailConnection.id) ?? null
        }
        busy={busy}
        error={actionError}
        onBack={() => setView({ kind: "overview" })}
        onManageModels={() => setManageConnectionId(detailConnection.id)}
        onReplaceKey={() => replaceKey(detailConnection)}
        onEditEndpoint={() => editEndpoint(detailConnection)}
        onRemoveBinding={(binding) => removeBinding(detailConnection, binding)}
        onEditFormat={editFormat}
        onSyncCatalog={() => syncCatalog(detailConnection)}
        onAddCatalogModels={(models) => addCatalogModels(detailConnection, models)}
      />
    );
  }

  return (
    <>
      {content}
      {manageConnection ? (
        <ModelManageDrawer
          provider={
            catalog?.providers.find((item) => item.key === manageConnection.provider_key) ?? {
              key: manageConnection.provider_key,
              name: manageConnection.provider_name,
              domain: "",
              group: "",
              mark: "·",
              description: "",
              key_required: false,
              custom: false,
              variants: [],
              models: [],
            }
          }
          existing={bindings.filter((item) => item.connection_id === manageConnection.id)}
          variantKey={manageConnection.variant_key}
          remoteModels={
            catalogCaches.find((cache) => cache.connection_id === manageConnection.id)?.models ?? []
          }
          busy={busy}
          error={actionError}
          onApply={(payload) => applyModels(manageConnection, payload)}
          onClose={() => setManageConnectionId(null)}
        />
      ) : null}
      {slotKey ? (
        <SlotPickerDrawer
          snapshot={snapshot}
          slotKey={slotKey}
          busy={busy}
          error={actionError}
          onSave={saveSlot}
          onClose={() => setSlotKey(null)}
        />
      ) : null}
      {dialog ? (
        <ModelDialog
          title={
            dialog.kind === "format"
              ? "模型上游格式"
              : dialog.kind === "endpoint"
                ? "编辑 API 地址"
                : "替换 API 密钥"
          }
          description={dialog.kind === "format" ? "调用该模型使用的上游协议。" : ""}
          fieldLabel={
            dialog.kind === "format" ? "上游格式" : dialog.kind === "endpoint" ? "API 地址" : "API 密钥"
          }
          selectOptions={
            dialog.kind === "format"
              ? (() => {
                  const binding = bindings.find((item) => item.id === dialog.bindingId);
                  return (binding?.native_formats ?? []).map((format) => ({
                    value: format,
                    label: formatLabel(format),
                  }));
                })()
              : undefined
          }
          selectValue={dialog.kind === "format" ? dialogValue : undefined}
          onSelectChange={(value) => setDialogValue(value)}
          inputValue={dialog.kind === "format" ? undefined : dialogValue}
          inputType={dialog.kind === "key" ? "password" : "text"}
          inputPlaceholder={dialog.kind === "endpoint" ? "https://api.example.com/v1" : "粘贴 API 密钥"}
          onInputChange={(value) => setDialogValue(value)}
          confirmLabel={dialog.kind === "format" ? "保存格式" : "保存"}
          busy={busy}
          error={actionError}
          onConfirm={confirmDialog}
          onCancel={() => setDialog(null)}
        />
      ) : null}
    </>
  );
}
