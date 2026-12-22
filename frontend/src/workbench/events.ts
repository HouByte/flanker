export const WORKBENCH_EVENT_NAME = "flanker:events";

export interface ReminderDueEvent {
  reminder_id: string;
  todo_id: string;
  remind_at_ms: number;
  fired_at_ms: number;
  todo_revision: number;
}

export interface EventBatch {
  workspace_id: string;
  aggregate_type: string;
  aggregate_id: string;
  todo_id?: string;
  revision?: number;
  topics: string[];
  reminder_due?: ReminderDueEvent[];
  affected_todo_ids?: string[];
  occurred_at_ms: number;
  emitted_at_ms: number;
  event_ids: string[];
  cursor: string;
}

export interface EventEnvelope {
  batches: EventBatch[];
  cursor?: string;
}

export interface EventRecord {
  id: string;
  workspace_id: string;
  topic: string;
  aggregate_type: string;
  aggregate_id: string;
  payload: unknown;
  occurred_at_ms: number;
  cursor: string;
}

export interface EventsSyncResponse {
  events: EventRecord[];
  batches: EventBatch[];
  next_cursor: string;
  has_more: boolean;
}

export interface EventsAckResponse {
  consumer_id: string;
  cursor: string;
  advanced: boolean;
}

export function isEventEnvelope(value: unknown): value is EventEnvelope {
  if (typeof value !== "object" || value === null || !("batches" in value)) {
    return false;
  }
  if (!Array.isArray(value.batches)) {
    return false;
  }
  if ("cursor" in value && typeof value.cursor !== "string") {
    return false;
  }
  return value.batches.every((batch) => {
    if (typeof batch !== "object" || batch === null) {
      return false;
    }
    const candidate = batch as Record<string, unknown>;
    return (
      typeof candidate.workspace_id === "string" &&
      Array.isArray(candidate.topics) &&
      Array.isArray(candidate.event_ids) &&
      typeof candidate.cursor === "string"
    );
  });
}

export function isEventsSyncResponse(value: unknown): value is EventsSyncResponse {
  if (typeof value !== "object" || value === null) {
    return false;
  }
  const candidate = value as Record<string, unknown>;
  return (
    Array.isArray(candidate.events) &&
    Array.isArray(candidate.batches) &&
    typeof candidate.next_cursor === "string" &&
    typeof candidate.has_more === "boolean"
  );
}
