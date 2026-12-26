import { describe, expect, it, vi } from "vitest";
import {
  AVAILABLE_SETTINGS_CATEGORIES,
  AVAILABLE_WORKBENCH_VIEWS,
} from "./navigation";
import {
  DEFAULT_PREFERENCES,
  PREFERENCES_STORAGE_KEY,
  loadPreferences,
  savePreferences,
  type WorkbenchPreferences,
} from "./preferences";

describe("workbench preferences", () => {
  it("returns todos and general as defaults when no saved value exists", () => {
    expect(loadPreferences()).toEqual(DEFAULT_PREFERENCES);
    expect(DEFAULT_PREFERENCES.theme).toBe("system");
    expect(DEFAULT_PREFERENCES.activeView).toBe("todos");
    expect(DEFAULT_PREFERENCES.previousWorkbenchView).toBe("todos");
    expect(DEFAULT_PREFERENCES.selectedSettingsCategory).toBe("general");
  });

  it("exposes only implemented views and settings", () => {
    expect(AVAILABLE_WORKBENCH_VIEWS.map((view) => view.id)).toEqual(["todos"]);
    expect(AVAILABLE_SETTINGS_CATEGORIES.map((category) => category.id)).toEqual([
      "general",
      "about",
    ]);
  });

  it("validates each saved field and falls back unavailable entries", () => {
    window.localStorage.setItem(
      PREFERENCES_STORAGE_KEY,
      JSON.stringify({
        theme: "dark",
        navCollapsed: "yes",
        conversationCollapsed: true,
        settingsCollapsed: 1,
        activeView: "unknown",
        selectedSettingsCategory: "models",
        previousWorkbenchView: "todos",
      }),
    );

    expect(loadPreferences()).toEqual({
      theme: "dark",
      navCollapsed: false,
      conversationCollapsed: true,
      settingsCollapsed: false,
      activeView: "todos",
      selectedSettingsCategory: "general",
      previousWorkbenchView: "todos",
    });
  });

  it("migrates old persisted views and categories without losing collapse flags", () => {
    window.localStorage.setItem(
      PREFERENCES_STORAGE_KEY,
      JSON.stringify({
        theme: "unknown",
        navCollapsed: true,
        conversationCollapsed: true,
        settingsCollapsed: true,
        activeView: "conversation",
        selectedSettingsCategory: "models",
        previousWorkbenchView: "knowledge",
      }),
    );

    expect(loadPreferences()).toEqual({
      theme: "system",
      navCollapsed: true,
      conversationCollapsed: true,
      settingsCollapsed: true,
      activeView: "todos",
      selectedSettingsCategory: "general",
      previousWorkbenchView: "todos",
    });
  });

  it("falls back from invalid JSON and ignores storage failures safely", () => {
    window.localStorage.setItem(PREFERENCES_STORAGE_KEY, "{not-json");
    expect(loadPreferences()).toEqual(DEFAULT_PREFERENCES);

    const brokenStorage = {
      getItem: vi.fn(() => {
        throw new Error("read failed");
      }),
      setItem: vi.fn(() => {
        throw new Error("write failed");
      }),
    } as unknown as Storage;

    expect(loadPreferences(brokenStorage)).toEqual(DEFAULT_PREFERENCES);
    expect(() =>
      savePreferences({ ...DEFAULT_PREFERENCES } satisfies WorkbenchPreferences, brokenStorage),
    ).not.toThrow();
  });

  it("round-trips available preferences and collapse flags", () => {
    const preferences: WorkbenchPreferences = {
      theme: "light",
      navCollapsed: true,
      conversationCollapsed: true,
      settingsCollapsed: true,
      activeView: "todos",
      selectedSettingsCategory: "general",
      previousWorkbenchView: "todos",
    };

    savePreferences(preferences);

    expect(loadPreferences()).toEqual(preferences);
  });
});
