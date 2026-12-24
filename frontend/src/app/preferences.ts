import {
  DEFAULT_SETTINGS_CATEGORY_ID,
  DEFAULT_WORKBENCH_VIEW_ID,
  isAvailableSettingsCategory,
  isAvailableWorkbenchView,
  type SettingsCategory,
  type WorkbenchView,
} from "./navigation";

export type ThemeMode = "system" | "light" | "dark";

export interface WorkbenchPreferences {
  theme: ThemeMode;
  navCollapsed: boolean;
  conversationCollapsed: boolean;
  settingsCollapsed: boolean;
  activeView: WorkbenchView;
  selectedSettingsCategory: SettingsCategory;
  previousWorkbenchView: WorkbenchView;
}

export const PREFERENCES_STORAGE_KEY = "flanker.workbench.preferences.v1";

export const DEFAULT_PREFERENCES: WorkbenchPreferences = {
  theme: "system",
  navCollapsed: false,
  conversationCollapsed: false,
  settingsCollapsed: false,
  activeView: DEFAULT_WORKBENCH_VIEW_ID,
  selectedSettingsCategory: DEFAULT_SETTINGS_CATEGORY_ID,
  previousWorkbenchView: DEFAULT_WORKBENCH_VIEW_ID,
};

function resolveStorage(storage?: Storage): Storage | null {
  if (storage) {
    return storage;
  }
  if (typeof window === "undefined") {
    return null;
  }
  try {
    return window.localStorage;
  } catch {
    return null;
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function pickBoolean(value: unknown, fallback: boolean): boolean {
  return typeof value === "boolean" ? value : fallback;
}

export function isThemeMode(value: unknown): value is ThemeMode {
  return value === "system" || value === "light" || value === "dark";
}

export function loadPreferences(storage?: Storage): WorkbenchPreferences {
  const target = resolveStorage(storage);
  if (!target) {
    return { ...DEFAULT_PREFERENCES };
  }

  try {
    const raw = target.getItem(PREFERENCES_STORAGE_KEY);
    if (!raw) {
      return { ...DEFAULT_PREFERENCES };
    }
    const parsed: unknown = JSON.parse(raw);
    if (!isRecord(parsed)) {
      return { ...DEFAULT_PREFERENCES };
    }
    return {
      theme: isThemeMode(parsed.theme) ? parsed.theme : DEFAULT_PREFERENCES.theme,
      navCollapsed: pickBoolean(parsed.navCollapsed, DEFAULT_PREFERENCES.navCollapsed),
      conversationCollapsed: pickBoolean(
        parsed.conversationCollapsed,
        DEFAULT_PREFERENCES.conversationCollapsed,
      ),
      settingsCollapsed: pickBoolean(
        parsed.settingsCollapsed,
        DEFAULT_PREFERENCES.settingsCollapsed,
      ),
      activeView: isAvailableWorkbenchView(parsed.activeView)
        ? parsed.activeView
        : DEFAULT_PREFERENCES.activeView,
      selectedSettingsCategory: isAvailableSettingsCategory(
        parsed.selectedSettingsCategory,
      )
        ? parsed.selectedSettingsCategory
        : DEFAULT_PREFERENCES.selectedSettingsCategory,
      previousWorkbenchView: isAvailableWorkbenchView(parsed.previousWorkbenchView)
        ? parsed.previousWorkbenchView
        : DEFAULT_PREFERENCES.previousWorkbenchView,
    };
  } catch {
    return { ...DEFAULT_PREFERENCES };
  }
}

export function savePreferences(preferences: WorkbenchPreferences, storage?: Storage): void {
  const target = resolveStorage(storage);
  if (!target) {
    return;
  }
  try {
    target.setItem(PREFERENCES_STORAGE_KEY, JSON.stringify(preferences));
  } catch {
    // Storage failures must not block local workbench navigation.
  }
}
