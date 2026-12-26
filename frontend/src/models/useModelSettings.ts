import { useCallback, useEffect, useState } from "react";
import type {
  ModelBinding,
  ModelCatalog,
  ModelConnection,
  ModelSettingsSnapshot,
  ModelSlot,
  WorkbenchClient,
} from "../workbench/client";
import { WorkbenchError, toastMessageForError } from "../workbench/errors";

export type ModelSettingsStatus = "loading" | "ready" | "error";

export interface ModelSettingsView {
  status: ModelSettingsStatus;
  error: string | null;
  catalog: ModelCatalog | null;
  snapshot: ModelSettingsSnapshot | null;
  reload: () => Promise<void>;
}

export function modelErrorMessage(error: unknown): string {
  if (error instanceof WorkbenchError) {
    if (
      error.code === "validation_failed" ||
      error.code === "conflict" ||
      error.code === "not_found"
    ) {
      if (error.message) {
        return error.message;
      }
    }
  }
  return toastMessageForError(error);
}

export function useModelSettings(client: WorkbenchClient): ModelSettingsView {
  const [status, setStatus] = useState<ModelSettingsStatus>("loading");
  const [error, setError] = useState<string | null>(null);
  const [catalog, setCatalog] = useState<ModelCatalog | null>(null);
  const [snapshot, setSnapshot] = useState<ModelSettingsSnapshot | null>(null);

  const reload = useCallback(async () => {
    setStatus("loading");
    setError(null);
    try {
      const [nextCatalog, nextSettings] = await Promise.all([
        client.modelCatalog(),
        client.modelSettings(),
      ]);
      setCatalog(nextCatalog);
      setSnapshot(nextSettings);
      setStatus("ready");
    } catch (nextError) {
      setError(modelErrorMessage(nextError));
      setStatus("error");
    }
  }, [client]);

  useEffect(() => {
    void Promise.resolve().then(() => reload());
  }, [reload]);

  return { status, error, catalog, snapshot, reload };
}

export function bindingsForConnection(
  snapshot: ModelSettingsSnapshot | null,
  connectionId: string,
): ModelBinding[] {
  if (!snapshot) {
    return [];
  }
  return snapshot.bindings.filter((binding) => binding.connection_id === connectionId);
}

export function connectionById(
  snapshot: ModelSettingsSnapshot | null,
  connectionId: string,
): ModelConnection | null {
  if (!snapshot) {
    return null;
  }
  return snapshot.connections.find((item) => item.id === connectionId) ?? null;
}

export function slotByKey(
  snapshot: ModelSettingsSnapshot | null,
  slotKey: string,
): ModelSlot | null {
  if (!snapshot) {
    return null;
  }
  return snapshot.slots.find((slot) => slot.slot_key === slotKey) ?? null;
}

export function slotsUsingConnection(
  snapshot: ModelSettingsSnapshot | null,
  connectionId: string,
): ModelSlot[] {
  if (!snapshot) {
    return [];
  }
  return snapshot.slots.filter((slot) => slot.connection_id === connectionId);
}

export function slotsUsingBinding(
  snapshot: ModelSettingsSnapshot | null,
  bindingId: string,
): ModelSlot[] {
  if (!snapshot) {
    return [];
  }
  return snapshot.slots.filter((slot) => slot.model_binding_id === bindingId);
}
