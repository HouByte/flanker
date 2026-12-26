import { useMemo, useState } from "react";
import type {
  ModelBinding,
  ModelBindingInput,
  ModelCatalogProvider,
  ModelConnection,
  ModelSettingsSnapshot,
  ModelSlotKey,
  WorkbenchClient,
} from "../workbench/client";
import { ConnectionDetail } from "./ConnectionDetail";
import { ConnectionForm, type ConnectionFormValues } from "./ConnectionForm";
import { ModelManageDrawer } from "./ModelManageDrawer";
import { ModelSlotPanel } from "./ModelSlotPanel";
import { ProviderConnectionList } from "./ProviderConnectionList";
import { ProviderDirectory } from "./ProviderDirectory";
import { SlotPickerDrawer } from "./SlotPickerDrawer";
import {
  bindingsForConnection,
  modelErrorMessage,
  useModelSettings,
} from "./useModelSettings";

interface ModelsSettingsViewProps {
  client: WorkbenchClient;
  notify: (message: string) => void;
}

export function ModelsSettingsView({ client, notify }: ModelsSettingsViewProps) {
  const { status, error, catalog, snapshot, reload } = useModelSettings(client);
  const [expandedId, setExpandedId] = useState<string | null>(null);
  const [directoryOpen, setDirectoryOpen] = useState(false);
  const [formProvider, setFormProvider] = useState<ModelCatalogProvider | null>(null);
  const [editingConnection, setEditingConnection] = useState<ModelConnection | null>(null);
  const [managingConnection, setManagingConnection] = useState<ModelConnection | null>(null);
  const [slotKey, setSlotKey] = useState<ModelSlotKey | null>(null);
  const [busy, setBusy] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);

  const connections = useMemo(
    () => snapshot?.connections ?? [],
    [snapshot],
  );
  const expandedConnection = useMemo(
    () => connections.find((item) => item.id === expandedId) ?? null,
    [connections, expandedId],
  );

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

  const openCreate = (provider: ModelCatalogProvider) => {
    setDirectoryOpen(false);
    setEditingConnection(null);
    setFormProvider(provider);
  };

  const openEdit = (connection: ModelConnection) => {
    const provider =
      catalog?.providers.find((item) => item.key === connection.provider_key) ?? null;
    if (!provider) {
      setActionError("当前连接的服务商不在内置目录中，无法编辑。");
      return;
    }
    setFormProvider(provider);
    setEditingConnection(connection);
  };

  const submitConnection = (values: ConnectionFormValues) => {
    void run(async () => {
      if (editingConnection) {
        await client.updateModelConnection({
          connection_id: editingConnection.id,
          expected_revision: editingConnection.revision,
          name: values.name || null,
          endpoint_url: values.endpoint_url,
          api_key: values.api_key ? values.api_key : null,
          enabled: values.enabled,
        });
        notify("连接已更新");
      } else {
        await client.createModelConnection({
          provider_key: values.provider_key,
          variant_key: values.variant_key,
          name: values.name || undefined,
          endpoint_url: values.endpoint_url,
          api_key: values.api_key || undefined,
          enabled: values.enabled,
        });
        notify("连接已添加");
      }
      setFormProvider(null);
      setEditingConnection(null);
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

  const removeConnection = (connection: ModelConnection) => {
    void run(async () => {
      await client.removeModelConnection({
        connection_id: connection.id,
        expected_revision: connection.revision,
      });
      setExpandedId(null);
      notify("连接已移除");
      await reload();
    });
  };

  const applyModels = (connection: ModelConnection, models: ModelBindingInput[]) => {
    void run(async () => {
      await client.updateModelConnectionModels({
        connection_id: connection.id,
        expected_revision: connection.revision,
        models,
      });
      setManagingConnection(null);
      notify("模型已更新");
      await reload();
    });
  };

  const removeBinding = (connection: ModelConnection, binding: ModelBinding) => {
    const current = bindingsForConnection(snapshot, connection.id);
    const models = current
      .filter((item) => item.id !== binding.id)
      .map((item) => ({
        remote_model_id: item.remote_model_id,
        display_name: item.display_name,
        alias: item.alias,
        native_formats: item.native_formats,
        recommended_format: item.recommended_format,
        upstream_format: item.upstream_format,
        resolved_base_url: item.resolved_base_url,
        capabilities: item.capabilities,
      }));
    applyModels(connection, models);
  };

  const pickSlot = (binding: ModelBinding | null) => {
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
      notify("用途槽位已更新");
      await reload();
    });
  };

  if (status === "loading") {
    return <p className="model-panel-message">正在读取模型配置…</p>;
  }

  if (status === "error") {
    return (
      <div className="settings-panel">
        <p className="settings-inline-error" role="alert">
          {error ?? "无法读取模型配置"}
        </p>
        <button className="settings-button" type="button" onClick={() => void reload()}>
          重试
        </button>
      </div>
    );
  }

  const snapshotValue: ModelSettingsSnapshot | null = snapshot;

  return (
    <div className="settings-stack">
      <ModelSlotPanel
        snapshot={snapshotValue}
        onPick={(key) => setSlotKey(key)}
        busySlot={null}
      />

      <section className="settings-panel" aria-label="模型连接">
        <div className="model-section-head">
          <div>
            <h2>模型连接</h2>
            <p>连接保存在本地数据库，密钥只保存引用，不会验证连通性。</p>
          </div>
          <button
            className="settings-button settings-button-primary"
            type="button"
            onClick={() => setDirectoryOpen(true)}
          >
            添加连接
          </button>
        </div>

        <ProviderConnectionList
          connections={connections}
          snapshot={snapshotValue}
          catalog={catalog}
          expandedId={expandedId}
          busyId={busy ? (expandedConnection?.id ?? null) : null}
          onToggleExpand={(id) => setExpandedId((current) => (current === id ? null : id))}
          onToggleEnabled={toggleEnabled}
        />

        {expandedConnection ? (
          <ConnectionDetail
            connection={expandedConnection}
            bindings={bindingsForConnection(snapshotValue, expandedConnection.id)}
            slots={snapshotValue?.slots ?? []}
            catalog={catalog}
            busy={busy}
            onManageModels={() => setManagingConnection(expandedConnection)}
            onEdit={() => openEdit(expandedConnection)}
            onRemove={() => removeConnection(expandedConnection)}
            onRemoveBinding={(binding) => removeBinding(expandedConnection, binding)}
          />
        ) : null}

        {actionError ? (
          <p className="settings-inline-error" role="alert">
            {actionError}
          </p>
        ) : null}
      </section>

      {directoryOpen ? (
        <ProviderDirectory
          catalog={catalog}
          onSelect={openCreate}
          onClose={() => setDirectoryOpen(false)}
        />
      ) : null}

      {formProvider ? (
        <ConnectionForm
          provider={formProvider}
          connection={editingConnection}
          busy={busy}
          error={actionError}
          onSubmit={submitConnection}
          onClose={() => {
            setFormProvider(null);
            setEditingConnection(null);
          }}
        />
      ) : null}

      {managingConnection ? (
        <ModelManageDrawer
          provider={
            catalog?.providers.find(
              (item) => item.key === managingConnection.provider_key,
            ) ?? {
              key: managingConnection.provider_key,
              name: managingConnection.provider_name,
              domain: "",
              group: "",
              mark: "•",
              description: "",
              key_required: false,
              custom: false,
              variants: [],
              models: [],
            }
          }
          existing={bindingsForConnection(snapshotValue, managingConnection.id)}
          busy={busy}
          error={actionError}
          onApply={(models) => applyModels(managingConnection, models)}
          onClose={() => setManagingConnection(null)}
        />
      ) : null}

      {slotKey ? (
        <SlotPickerDrawer
          snapshot={snapshotValue}
          slotKey={slotKey}
          busy={busy}
          error={actionError}
          onSelect={pickSlot}
          onClose={() => setSlotKey(null)}
        />
      ) : null}
    </div>
  );
}
