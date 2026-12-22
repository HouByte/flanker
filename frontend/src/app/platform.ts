export function shortcutLabel(key: string): string {
  if (typeof navigator === "undefined") {
    return `Ctrl+${key}`;
  }
  const platform = navigator.platform || navigator.userAgent;
  return /Mac|iPhone|iPad|iPod/i.test(platform) ? `⌘${key}` : `Ctrl+${key}`;
}
