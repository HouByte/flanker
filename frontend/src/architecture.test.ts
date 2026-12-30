import { describe, expect, it } from "vitest";

const componentSources = import.meta.glob(
  ["./App.tsx", "./components/*.tsx", "./todo/*.tsx", "./portal/*.tsx"],
  { query: "?raw", import: "default", eager: true },
) as Record<string, string>;

describe("frontend architecture boundaries", () => {
  it("keeps generated Wails and runtime bindings out of components", () => {
    expect(Object.keys(componentSources).length).toBeGreaterThan(10);
    for (const [path, source] of Object.entries(componentSources)) {
      expect(source, path).not.toMatch(/window\.(?:go|runtime)\b/);
      expect(source, path).not.toContain("wailsjs/go/");
      expect(source, path).not.toContain("wailsjs/runtime/");
      expect(source, path).not.toMatch(/\bQuit\s*\(/);
    }
  });
});
