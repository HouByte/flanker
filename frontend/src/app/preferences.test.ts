import { describe, expect, it, vi } from "vitest";
import {
  DEFAULT_PREFERENCES,
  PREFERENCES_STORAGE_KEY,
  loadPreferences,
  savePreferences,
  type WorkbenchPreferences,
} from "./preferences";

describe("workbench preferences", () => {
  it("returns defaults when no saved value exists", () => {
    expect(loadPreferences()).toEqual(DEFAULT_PREFERENCES);
  });

  it("validates each saved field and falls back independently", () => {
    window.localStorage.setItem(
      PREFERENCES_STORAGE_KEY,
      JSON.stringify({
        navCollapsed: "yes",
        conversationCollapsed: true,
        settingsCollapsed: 1,
        activeView: "unknown",
        selectedSettingsCategory: "models",
        previousWorkbenchView: "todos",
      }),
    );

    expect(loadPreferences()).toEqual({
      navCollapsed: false,
      conversationCollapsed: true,
      settingsCollapsed: false,
      activeView: "console",
      selectedSettingsCategory: "models",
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

  it("round-trips typed preferences", () => {
    const preferences: WorkbenchPreferences = {
      navCollapsed: true,
      conversationCollapsed: true,
      settingsCollapsed: true,
      activeView: "conversation",
      selectedSettingsCategory: "security",
      previousWorkbenchView: "knowledge",
    };

    savePreferences(preferences);

    expect(loadPreferences()).toEqual(preferences);
  });
});
