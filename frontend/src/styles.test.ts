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
  it("uses cool-neutral light tokens and keeps dark tokens unchanged", () => {
    expect(css).toContain("color-scheme: light;");
    expect(css).toContain(':root[data-theme="dark"]');
    expect(css).toContain(':root:not([data-theme="light"])');
    expect(css).toContain("--bg: #ffffff;");
    expect(css).toContain("--sidebar: #f3f3f4;");
    expect(css).toContain("--surface: #ffffff;");
    expect(css).toContain("--surface-2: #f6f6f7;");
    expect(css).toContain("--surface-3: #ebebee;");
    expect(css).toContain("--border: #e7e7e9;");
    expect(css).toContain("--border-2: #d6d6d9;");
    expect(css).toContain("--separator: rgba(26, 28, 31, 0.08);");
    expect(css).toContain("--text: #1a1c1f;");
    expect(css).toContain("--text-2: rgba(26, 28, 31, 0.64);");
    expect(css).toContain("--text-3: rgba(26, 28, 31, 0.5);");
    expect(css).toContain("--action: #007aff;");
    expect(css).toContain("--action-strong: #0069de;");
    expect(css).toContain("--action-soft: rgba(0, 122, 255, 0.1);");
    expect(css).toContain("--action-line: rgba(0, 122, 255, 0.28);");
    expect(css).toContain("--success: #248a3d;");
    expect(css).toContain("--warning: #b25000;");
    expect(css).toContain("--danger: #d70015;");
    expect(css).toContain("--fill: rgba(26, 28, 31, 0.055);");
    expect(css).toContain("--fill-2: rgba(26, 28, 31, 0.03);");
    expect(css).toContain("--fill-3: rgba(26, 28, 31, 0.1);");
    expect(css).toContain("--material: rgba(255, 255, 255, 0.88);");
    expect(css).toContain("--bg: #000000;");
    expect(css).toContain("--sidebar: #1c1c1e;");
    expect(css).toContain("--success: #30d158;");
    expect(css).toContain("--warning: #ff9f0a;");
    expect(css).toContain("--danger: #ff453a;");
    expect(css).toMatch(/@media \(prefers-color-scheme: dark\)/);
    expect(css).toMatch(/@media \(prefers-reduced-motion: reduce\)/);
    expect(css).toContain("--content: 1180px;");
    expect(css).toContain("--radius-control: 10px;");
    expect(css).toContain("--radius-card: 14px;");
    expect(css).toContain("--dur-press: 160ms;");
    expect(css).toMatch(/@media \(max-width: 1340px\)/);
    expect(css).toMatch(/@media \(max-width: 960px\)/);
    expect(css).toMatch(/@media \(max-width: 720px\)/);
  });

  it("uses the cool gray sidebar token and keeps healthy connection chrome neutral", () => {
    expect(css).toMatch(/\.global-rail\s*\{[^}]*background:\s*var\(--sidebar\);/s);
    expect(css).toMatch(/\.side-pane\s*\{[^}]*background:\s*var\(--sidebar\);/s);
    expect(css).not.toMatch(/\.connection-pill\[data-state="ready"\]/);
  });

  it("excludes forbidden visual effects, easing and keyframes while supporting theme overrides", () => {
    expect(css).not.toMatch(/gradient|glow|purple|neon/i);
    expect(css).not.toMatch(/ease-in/i);
    expect(css).not.toMatch(/@keyframes|animation\s*:/i);
    expect(css).toContain(':root[data-theme="dark"]');
    expect(css).toContain(':root:not([data-theme="light"])');
  });

  it("keeps settings in a single column with compact global controls", () => {
    expect(css).toMatch(/\.settings-stack\s*\{[^}]*flex-direction:\s*column;/s);
    expect(css).toMatch(/\.settings-switch\s*\{[^}]*width:\s*36px;[^}]*height:\s*20px;/s);
    expect(css).toMatch(/\.settings-switch-thumb\s*\{[^}]*width:\s*16px;[^}]*height:\s*16px;/s);
    expect(css).toMatch(/\.btn,[\s\S]*?\.settings-button,[\s\S]*?\.todo-button,[\s\S]*?\.todo-secondary-button\s*\{[^}]*height:\s*var\(--control-height\);/s);
    expect(css).not.toContain(".settings-card-grid");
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

  it("renders the rail collapse control as an icon without a persistent ring", () => {
    expect(css).toMatch(
      /\.rail-collapse\s*\{[^}]*border:\s*0;[^}]*background:\s*transparent;/s,
    );
    expect(css).toMatch(/\.rail-collapse:hover\s*\{[^}]*color:\s*var\(--text\);/s);
    expect(css).not.toMatch(
      /\.workbench\.nav-collapsed \.rail-collapse\s*\{[^}]*(?:border-color|background):/s,
    );
    expect(css).not.toMatch(
      /\.workbench\.is-narrow \.rail-collapse\s*\{[^}]*(?:border-color|background):/s,
    );
  });

  it("uses draggable chrome regions and platform-specific macOS titlebar spacing", () => {
    expect(css).toMatch(/\.rail-header\s*\{[^}]*--wails-draggable:\s*drag;/s);
    expect(css).toMatch(/\.topbar\s*\{[^}]*--wails-draggable:\s*drag;/s);
    expect(css).toMatch(
      /button,\s*input,\s*textarea,\s*select,[\s\S]*?\{\s*--wails-draggable:\s*no-drag;/,
    );
    expect(css).toMatch(
      /\.workbench\[data-platform="macos"\] \.rail-header\s*\{[^}]*padding-left:\s*76px;/s,
    );
    expect(css).toMatch(
      /\.workbench\[data-platform="macos"\] \.rail-brand\s*\{[^}]*display:\s*none;/s,
    );
    expect(css).toMatch(
      /\.workbench\[data-platform="macos"\]\.nav-collapsed \.rail-header,[\s\S]*?\.workbench\[data-platform="macos"\]\.is-narrow \.rail-header\s*\{[^}]*width:\s*120px;[\s\S]*?padding-left:\s*76px;/,
    );
    expect(css).toMatch(
      /\.workbench\[data-platform="macos"\]\.nav-collapsed \.topbar,[\s\S]*?\.workbench\[data-platform="macos"\]\.is-narrow \.topbar\s*\{[^}]*padding-left:\s*60px;/,
    );
  });

  it("styles 46x56 Windows controls and compacts the topbar at narrow widths", () => {
    expect(css).toMatch(
      /\.window-control\s*\{[^}]*width:\s*46px;[^}]*height:\s*56px;/s,
    );
    expect(css).toMatch(
      /\.window-controls\s*\{[^}]*--wails-draggable:\s*no-drag;/s,
    );
    expect(css).toMatch(
      /\.topbar-leading\s*\{[^}]*flex:\s*1 1 auto;[\s\S]*?min-width:\s*0;/s,
    );
    expect(css).toMatch(/\.topbar-actions\s*\{[^}]*flex:\s*0 0 auto;/s);
    const narrow = css.slice(
      css.indexOf("@media (max-width: 720px)"),
      css.indexOf("@media (max-width: 480px)"),
    );
    expect(narrow).toMatch(/\.connection-pill\s*\{[^}]*display:\s*none;/s);
    const veryNarrow = css.slice(css.indexOf("@media (max-width: 480px)"));
    expect(veryNarrow).toMatch(/\.topbar-breadcrumb\s*\{[^}]*display:\s*none;/s);
    expect(veryNarrow).toMatch(/\.topbar-return\s*\{[^}]*width:\s*32px;/s);
    expect(veryNarrow).toMatch(/\.topbar-return span\s*\{[^}]*display:\s*none;/s);
  });

  it("styles website links as clickable text with a hover color change", () => {
    expect(css).toMatch(/\.todo-website-link\s*\{[^}]*color:\s*var\(--action\);/s);
    expect(css).toMatch(/\.todo-website-link:hover\s*\{[^}]*color:\s*var\(--action-strong\);/s);
    expect(css).toMatch(/\.todo-row-title-link:hover\s*\{[^}]*color:\s*var\(--action-strong\);/s);
    expect(css).toMatch(/\.todo-row-meta-link\s*\{[^}]*color:\s*var\(--action\);/s);
    expect(css).toMatch(/\.todo-row-meta-link:hover\s*\{[^}]*color:\s*var\(--action-strong\);/s);
    expect(css).toMatch(/\.todo-link-list li\.todo-website-link-row\s*\{[^}]*flex-direction:\s*row;/s);
  });

  it("keeps Todo controls compact and uses non-overlapping 44px coarse-pointer layout units", () => {
    const todoStart = css.indexOf("/* Todo workbench */");
    const reducedMotion = css.indexOf("@media (prefers-reduced-motion: reduce)");
    const todoCss = css.slice(todoStart, reducedMotion);
    const todoCoarse = css.slice(css.lastIndexOf("@media (pointer: coarse)"), reducedMotion);
    expect(todoCss).not.toMatch(/animation|transition|@keyframes/i);
    expect(todoCss).toMatch(/\.todo-text-button,[\s\S]*?height: var\(--control-height\);/);
    expect(todoCss).toMatch(/\.todo-inspector\.is-overlay\s*\{[^}]*position: fixed;/s);
    expect(css).toMatch(/\.workbench\.has-aside\s*\{[^}]*var\(--aside-width\)/s);
    expect(todoCoarse).not.toContain("::after");
    expect(todoCoarse).not.toMatch(/inset:\s*-/);
    expect(todoCoarse).toMatch(/min-height:\s*44px/);
    expect(todoCoarse).toMatch(/\.todo-autocomplete\s*\{[^}]*gap:\s*6px;/s);
    expect(todoCoarse).toMatch(/\.tag-manager-actions,[\s\S]*?\{[^}]*gap:\s*8px;/s);
  });

  it("keeps the Todo inspector scrim full-viewport and above the global rail stacking context", () => {
    const railZ = Math.max(...zIndexValues(".global-rail"));
    const scrimZ = Math.max(...zIndexValues(".todo-inspector-scrim"));
    const inspectorZ = Math.max(...zIndexValues(".todo-inspector.is-overlay"));
    expect(scrimZ).toBeGreaterThan(railZ);
    expect(inspectorZ).toBeGreaterThan(scrimZ);
    expect(css).toMatch(/\.todo-inspector-scrim\s*\{[^}]*inset:\s*0;/s);
  });

  it("shows a systemBlue focus ring around the Todo search field", () => {
    expect(css).toMatch(
      /\.todo-search:focus-within\s*\{[^}]*border-color:\s*var\(--action\);[^}]*box-shadow:\s*0 0 0 2px var\(--action\);/s,
    );
  });

  it("bounds 390px layouts, focus-visible outlines, and reduced-motion transitions", () => {
    const minWidths = Array.from(css.matchAll(/min-width:\s*(\d+)px/g), (match) =>
      Number(match[1]),
    );
    expect(Math.max(...minWidths)).toBeLessThanOrEqual(390);
    expect(css).not.toMatch(/(?<!max-)(?<!min-)\bwidth:\s*(?:3[9][1-9]|[4-9]\d\d|\d{4,})px/);
    expect(css).toMatch(/\.workbench\s*\{[^}]*overflow:\s*hidden;/s);
    expect(css).toMatch(
      /\.workspace-scroll\s*\{[^}]*overflow-x:\s*hidden;[^}]*overflow-y:\s*auto;/s,
    );
    expect(css).toMatch(
      /@media \(max-width: 720px\)[\s\S]*grid-template-columns:\s*var\(--rail\) minmax\(0, 1fr\);/,
    );
    expect(css).toMatch(/\.side-pane\s*\{[^}]*max-width:\s*calc\(100vw - var\(--rail\)\);/s);
    expect(css).toMatch(
      /:where\(button, input, \[tabindex\]\):focus-visible\s*\{[^}]*outline:\s*2px solid var\(--action\);/s,
    );
    expect(css).toMatch(
      /@media \(prefers-reduced-motion: reduce\)[\s\S]*transition-duration:\s*0\.01ms !important;/,
    );
  });

  it("declares system-following document metadata", () => {
    expect(indexHtml).toContain('<meta name="color-scheme" content="light dark" />');
    expect(indexHtml).toContain(
      '<meta name="theme-color" media="(prefers-color-scheme: light)" content="#FFFFFF" />',
    );
    expect(indexHtml).toContain(
      '<meta name="theme-color" media="(prefers-color-scheme: dark)" content="#000000" />',
    );
    expect(indexHtml).toContain("<title>Flanker · 个人 Agent 工作台</title>");
  });
});
