import type { CSSProperties } from "react";
import type { Tag } from "../workbench/client";

const FALLBACK_COLOR = "#3F7FD9";

type RGB = [number, number, number];

function parseHex(value: string): RGB | null {
  const match = /^#?([0-9a-f]{6})$/i.exec(value.trim());
  if (!match) {
    return null;
  }
  const hex = match[1]!;
  return [
    parseInt(hex.slice(0, 2), 16),
    parseInt(hex.slice(2, 4), 16),
    parseInt(hex.slice(4, 6), 16),
  ];
}

function toHex([red, green, blue]: RGB): string {
  return `#${[red, green, blue]
    .map((channel) => Math.round(channel).toString(16).padStart(2, "0"))
    .join("")
    .toUpperCase()}`;
}

function relativeLuminance([red, green, blue]: RGB): number {
  const channels = [red, green, blue].map((channel) => {
    const normalized = channel / 255;
    return normalized <= 0.03928
      ? normalized / 12.92
      : ((normalized + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * channels[0]! + 0.7152 * channels[1]! + 0.0722 * channels[2]!;
}

function contrastText(rgb: RGB): string {
  const luminance = relativeLuminance(rgb);
  const white = 1.05 / (luminance + 0.05);
  return white >= 3.2 ? "#FFFFFF" : "#111214";
}

export function tagVisualStyle(color: string): CSSProperties {
  const base = parseHex(color) ?? parseHex(FALLBACK_COLOR)!;
  return {
    "--tag-color": toHex(base),
    "--tag-contrast": contrastText(base),
  } as CSSProperties;
}

export function orderTagsByWorkspace<T extends Pick<Tag, "id">>(
  items: T[],
  workspaceTags: Pick<Tag, "id">[],
): T[] {
  const order = new Map(workspaceTags.map((tag, index) => [tag.id, index]));
  return [...items].sort((left, right) => {
    const leftIndex = order.get(left.id) ?? Number.MAX_SAFE_INTEGER;
    const rightIndex = order.get(right.id) ?? Number.MAX_SAFE_INTEGER;
    return leftIndex - rightIndex || left.id.localeCompare(right.id);
  });
}
