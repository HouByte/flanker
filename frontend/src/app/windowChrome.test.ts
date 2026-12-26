import { describe, expect, it, vi } from "vitest";
import {
  createBrowserWindowChrome,
  createWailsWindowChrome,
  type WindowChromeRuntime,
} from "./windowChrome";

function createRuntime(platform = "darwin") {
  let maximised = false;
  const runtime: WindowChromeRuntime = {
    Environment: vi.fn(async () => ({ platform })),
    WindowMinimise: vi.fn(),
    WindowToggleMaximise: vi.fn(),
    WindowIsMaximised: vi.fn(async () => maximised),
    WindowHide: vi.fn(),
    WindowSetBackgroundColour: vi.fn(),
  };
  return {
    runtime,
    setMaximised(value: boolean) {
      maximised = value;
    },
  };
}

describe("windowChrome", () => {
  it("keeps browser preview calls as no-ops", async () => {
    const chrome = createBrowserWindowChrome();
    expect(await chrome.platform()).toBe("browser");
    expect(await chrome.isMaximised()).toBe(false);
    expect(() => {
      chrome.minimise();
      chrome.toggleMaximise();
      chrome.hideToTray();
      chrome.setBackgroundColour(0, 0, 0, 1);
    }).not.toThrow();
    expect(chrome.subscribeState(vi.fn())).toEqual(expect.any(Function));
  });

  it("maps the Wails environment platform instead of using the user agent", async () => {
    const cases = [
      ["darwin", "macos"],
      ["windows", "windows"],
      ["linux", "linux"],
      ["freebsd", "other"],
    ] as const;
    for (const [raw, expected] of cases) {
      const { runtime } = createRuntime(raw);
      await expect(createWailsWindowChrome(runtime).platform()).resolves.toBe(expected);
    }
  });

  it("delegates window and background operations to the Wails runtime", async () => {
    const { runtime } = createRuntime("windows");
    const chrome = createWailsWindowChrome(runtime);

    chrome.minimise();
    chrome.toggleMaximise();
    chrome.hideToTray();
    chrome.setBackgroundColour(0, 0, 0, 1);

    expect(runtime.WindowMinimise).toHaveBeenCalledTimes(1);
    expect(runtime.WindowToggleMaximise).toHaveBeenCalledTimes(1);
    expect(runtime.WindowHide).toHaveBeenCalledTimes(1);
    expect(runtime.WindowSetBackgroundColour).toHaveBeenCalledWith(0, 0, 0, 1);
    await expect(chrome.isMaximised()).resolves.toBe(false);
  });

  it("refreshes maximised state after resize and focus events", async () => {
    const { runtime, setMaximised } = createRuntime("windows");
    const addEventListener = vi.spyOn(window, "addEventListener");
    const removeEventListener = vi.spyOn(window, "removeEventListener");
    const chrome = createWailsWindowChrome(runtime);
    const listener = vi.fn();

    const unsubscribe = chrome.subscribeState(listener);
    await vi.waitFor(() => expect(listener).toHaveBeenLastCalledWith({ maximised: false }));
    expect(addEventListener).toHaveBeenCalledWith("resize", expect.any(Function));
    expect(addEventListener).toHaveBeenCalledWith("focus", expect.any(Function));

    setMaximised(true);
    window.dispatchEvent(new Event("resize"));
    await vi.waitFor(() => expect(listener).toHaveBeenLastCalledWith({ maximised: true }));

    setMaximised(false);
    window.dispatchEvent(new Event("focus"));
    await vi.waitFor(() => expect(listener).toHaveBeenLastCalledWith({ maximised: false }));

    unsubscribe();
    expect(removeEventListener).toHaveBeenCalledWith("resize", expect.any(Function));
    expect(removeEventListener).toHaveBeenCalledWith("focus", expect.any(Function));
    const callsAfterUnsubscribe = listener.mock.calls.length;
    setMaximised(true);
    window.dispatchEvent(new Event("resize"));
    await new Promise((resolve) => window.setTimeout(resolve, 0));
    expect(listener).toHaveBeenCalledTimes(callsAfterUnsubscribe);
    addEventListener.mockRestore();
    removeEventListener.mockRestore();
  });
});
