import { describe, expect, it } from "vitest";
import indexHtml from "../index.html?raw";
import css from "./styles.css?inline";


function zIndexValues(selector: string): number[] {
  const escaped = selector.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const pattern = new RegExp(`${escaped}\\s*\\{([^}]*)\\}`, "g");
  return Array.from(css.matchAll(pattern)).flatMap((match) => {
    const value = /z-index:\s*(\d+)/.exec(match[1] ?? "");
    return value ? [Number(value[1])] : [];
  });
}

describe("workbench visual tokens", () => {
  it("uses system-following semantic tokens and reduced-motion fallback", () => {
    expect(css).toContain("color-scheme: light dark;");
    expect(css).toMatch(/--bg:\s*#f2f2f7;/i);
    expect(css).toMatch(/@media \(prefers-color-scheme: dark\)/);
    expect(css).toMatch(/@media \(prefers-reduced-motion: reduce\)/);
    expect(css).toContain("--action: #007aff;");
    expect(css).toContain("--content: 1180px;");
    expect(css).toContain("--radius-control: 10px;");
    expect(css).toContain("--radius-card: 14px;");
    expect(css).toContain("--dur-press: 160ms;");
    expect(css).toMatch(/@media \(max-width: 1340px\)/);
    expect(css).toMatch(/@media \(max-width: 960px\)/);
    expect(css).toMatch(/@media \(max-width: 720px\)/);
  });

  it("excludes forbidden visual effects, easing, keyframes and manual theme state", () => {
    expect(css).not.toMatch(/gradient|glow|purple|neon/i);
    expect(css).not.toMatch(/ease-in/i);
    expect(css).not.toMatch(/@keyframes|animation\s*:/i);
    expect(css).not.toContain("data-theme");
  });

  it("keeps account popovers above overlay scrims and side panes", () => {
    const railZ = Math.max(...zIndexValues(".global-rail"));
    const paneZ = Math.max(...zIndexValues(".side-pane"));
    const scrimZ = Math.max(...zIndexValues(".pane-scrim"));
    expect(railZ).toBeGreaterThan(paneZ);
    expect(railZ).toBeGreaterThan(scrimZ);
  });

  it("provides 44px coarse-pointer hit areas around 32px visual controls", () => {
    expect(css).toMatch(/@media \(pointer: coarse\)/);
    const coarse = css.slice(css.indexOf("@media (pointer: coarse)"));
    expect(coarse).toContain(".rail-collapse::after");
    expect(coarse).toContain(".rail-account::after");
    expect(coarse).toContain(".command-trigger::after");
    expect(coarse).toContain("inset: -6px");
    expect(coarse).toContain("inset: -10px");
    expect(coarse).toContain("height: 32px;");
  });

  it("places the collapse control after the expanded brand with an automatic leading margin", () => {
    expect(css).toMatch(/\.rail-collapse\s*\{[^}]*margin-left: auto;/s);
    expect(css).toMatch(
      /\.workbench\.nav-collapsed \.rail-collapse\s*\{[^}]*margin-left: 0;/s,
    );
  });

  it("declares system-following document metadata", () => {
    expect(indexHtml).toContain('<meta name="color-scheme" content="light dark" />');
    expect(indexHtml).toContain(
      '<meta name="theme-color" media="(prefers-color-scheme: light)" content="#F2F2F7" />',
    );
    expect(indexHtml).toContain(
      '<meta name="theme-color" media="(prefers-color-scheme: dark)" content="#000000" />',
    );
    expect(indexHtml).toContain("<title>FLANKER · 个人 Agent 工作台</title>");
  });
});
