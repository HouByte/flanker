const DEVELOPER_STORAGE_KEY = "flanker.developer.v1";

function readStorage(): Storage | null {
  if (typeof window === "undefined") {
    return null;
  }
  try {
    return window.localStorage;
  } catch {
    return null;
  }
}

export function isDeveloperMode(): boolean {
  if (typeof window === "undefined") {
    return false;
  }
  try {
    const params = new URLSearchParams(window.location.search);
    if (params.get("developer") === "1" || params.get("dev") === "1") {
      return true;
    }
  } catch {
    // Fall back to the stored preference when the URL cannot be parsed.
  }
  return readStorage()?.getItem(DEVELOPER_STORAGE_KEY) === "1";
}

export function setDeveloperMode(enabled: boolean): void {
  const storage = readStorage();
  if (!storage) {
    return;
  }
  try {
    if (enabled) {
      storage.setItem(DEVELOPER_STORAGE_KEY, "1");
      return;
    }
    storage.removeItem(DEVELOPER_STORAGE_KEY);
  } catch {
    // Storage failures must not block the workbench.
  }
}
