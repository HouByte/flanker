import * as wailsRuntime from "../../wailsjs/runtime/runtime";

export type WindowPlatform = "macos" | "windows" | "linux" | "browser" | "other";

export interface WindowChromeState {
  maximised: boolean;
}

export interface WindowChromeRuntime {
  Environment(): Promise<{ platform: string }>;
  WindowMinimise(): void;
  WindowToggleMaximise(): void;
  WindowIsMaximised(): Promise<boolean>;
  WindowHide(): void;
  WindowSetBackgroundColour(red: number, green: number, blue: number, alpha: number): void;
}

export interface WindowChrome {
  platform(): Promise<WindowPlatform>;
  minimise(): void;
  toggleMaximise(): void;
  isMaximised(): Promise<boolean>;
  hideToTray(): void;
  setBackgroundColour(red: number, green: number, blue: number, alpha: number): void;
  subscribeState(listener: (state: WindowChromeState) => void): () => void;
}

function normalisePlatform(platform: string): WindowPlatform {
  switch (platform.trim().toLowerCase()) {
    case "darwin":
      return "macos";
    case "windows":
      return "windows";
    case "linux":
      return "linux";
    default:
      return "other";
  }
}

export function createBrowserWindowChrome(): WindowChrome {
  return {
    async platform() {
      return "browser";
    },
    minimise() {},
    toggleMaximise() {},
    async isMaximised() {
      return false;
    },
    hideToTray() {},
    setBackgroundColour() {},
    subscribeState() {
      return () => undefined;
    },
  };
}

export function createWailsWindowChrome(runtime: WindowChromeRuntime): WindowChrome {
  const listeners = new Set<(state: WindowChromeState) => void>();
  let detachWindowListeners: (() => void) | null = null;
  let syncRequest = 0;

  const stopWindowListeners = () => {
    detachWindowListeners?.();
    detachWindowListeners = null;
  };

  const syncMaximised = () => {
    const request = ++syncRequest;
    runtime.WindowIsMaximised().then(
      (maximised) => {
        if (request !== syncRequest) {
          return;
        }
        for (const listener of listeners) {
          try {
            listener({ maximised });
          } catch {
            // State listeners are isolated from one another.
          }
        }
      },
      () => undefined,
    );
  };

  const startWindowListeners = () => {
    if (detachWindowListeners || typeof window === "undefined") {
      return;
    }
    const handleStateRefresh = () => syncMaximised();
    window.addEventListener("resize", handleStateRefresh);
    window.addEventListener("focus", handleStateRefresh);
    detachWindowListeners = () => {
      window.removeEventListener("resize", handleStateRefresh);
      window.removeEventListener("focus", handleStateRefresh);
    };
  };

  return {
    async platform() {
      const environment = await runtime.Environment();
      return normalisePlatform(environment.platform);
    },
    minimise() {
      runtime.WindowMinimise();
    },
    toggleMaximise() {
      runtime.WindowToggleMaximise();
      if (listeners.size === 0) {
        return;
      }
      if (typeof window !== "undefined") {
        window.setTimeout(syncMaximised, 0);
      } else {
        syncMaximised();
      }
    },
    async isMaximised() {
      return runtime.WindowIsMaximised();
    },
    hideToTray() {
      runtime.WindowHide();
    },
    setBackgroundColour(red, green, blue, alpha) {
      runtime.WindowSetBackgroundColour(red, green, blue, alpha);
    },
    subscribeState(listener) {
      listeners.add(listener);
      startWindowListeners();
      syncMaximised();
      return () => {
        listeners.delete(listener);
        if (listeners.size === 0) {
          syncRequest += 1;
          stopWindowListeners();
        }
      };
    },
  };
}

function hasWailsRuntime(): boolean {
  if (typeof window === "undefined") {
    return false;
  }
  return "runtime" in window && Boolean((window as Window & { runtime?: unknown }).runtime);
}

export const windowChrome: WindowChrome = hasWailsRuntime()
  ? createWailsWindowChrome(wailsRuntime)
  : createBrowserWindowChrome();
