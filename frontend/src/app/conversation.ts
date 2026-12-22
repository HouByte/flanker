export type ConversationStatus = "idle" | "active" | "attention";

export interface ConversationEntry {
  id: string;
  title: string;
  meta?: string;
  status?: ConversationStatus;
}

export interface ConversationFolder {
  id: string;
  name: string;
  conversations: ConversationEntry[];
}

export interface ConversationData {
  folders: ConversationFolder[];
  recent: ConversationEntry[];
}

export interface ConversationLocation {
  groupLabel: string;
  entry: ConversationEntry;
}

export const RECENT_SECTION_ID = "flanker:recent-conversations";

export const EMPTY_CONVERSATION_DATA: ConversationData = {
  folders: [],
  recent: [],
};

export function aggregateConversationStatus(
  entries: readonly ConversationEntry[],
): ConversationStatus | null {
  if (entries.length === 0) {
    return null;
  }
  let active = false;
  for (const entry of entries) {
    const status = entry.status ?? "idle";
    if (status === "attention") {
      return "attention";
    }
    if (status === "active") {
      active = true;
    }
  }
  return active ? "active" : "idle";
}

export function conversationStatusLabel(status: ConversationStatus): string {
  switch (status) {
    case "attention":
      return "待确认";
    case "active":
      return "进行中";
    default:
      return "空闲";
  }
}

export function findConversationLocation(
  data: ConversationData,
  conversationId: string | null,
): ConversationLocation | null {
  if (!conversationId) {
    return null;
  }
  for (const folder of data.folders) {
    const entry = folder.conversations.find((item) => item.id === conversationId);
    if (entry) {
      return { groupLabel: folder.name, entry };
    }
  }
  const recent = data.recent.find((item) => item.id === conversationId);
  return recent ? { groupLabel: "最近会话", entry: recent } : null;
}
