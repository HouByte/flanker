import { describe, expect, it } from "vitest";
import { fitVisibleTagCount } from "./tagOverflow";

describe("fitVisibleTagCount", () => {
  it("keeps every tag visible when the strip has enough room", () => {
    expect(fitVisibleTagCount([44, 60, 52], 200, 5, 72)).toBe(3);
  });

  it("reserves room for the overflow trigger and keeps complete chips", () => {
    expect(fitVisibleTagCount([44, 60, 52, 48, 44], 190, 5, 72)).toBe(2);
    expect(fitVisibleTagCount([44, 60, 52, 48, 44], 250, 5, 72)).toBe(3);
  });

  it("does not report a zero-width layout as overflow", () => {
    expect(fitVisibleTagCount([44, 60, 52], 0, 5, 72)).toBe(3);
  });
});
