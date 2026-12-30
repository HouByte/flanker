import type { ReactNode } from "react";

export type IconName =
  | "chevrons-left"
  | "chevrons-right"
  | "console"
  | "todo"
  | "conversation"
  | "knowledge"
  | "routine"
  | "settings"
  | "help"
  | "panel-left"
  | "panel-collapse"
  | "panel-expand"
  | "search"
  | "close"
  | "window-minimise"
  | "window-maximise"
  | "window-restore"
  | "copy"
  | "eye"
  | "eye-off"
  | "folder"
  | "chevron-down"
  | "chevron-right"
  | "chevron-left"
  | "chevron-up"
  | "grip"
  | "arrow-left"
  | "cpu"
  | "bolt"
  | "link"
  | "globe"
  | "chart"
  | "shield"
  | "database"
  | "user"
  | "layers"
  | "plus"
  | "minus"
  | "check"
  | "calendar"
  | "clock"
  | "bell"
  | "tag"
  | "edit"
  | "trash"
  | "merge"
  | "refresh"
  | "flag"
  | "info"
  | "translate"
  | "swap"
  | "volume"
  | "stop"
  | "arrow-up-right";

const ICON_PATHS: Record<IconName, ReactNode> = {
  "chevrons-left": (
    <>
      <path d="m14 6-6 6 6 6" />
      <path d="m20 6-6 6 6 6" />
    </>
  ),
  "chevrons-right": (
    <>
      <path d="m10 6 6 6-6 6" />
      <path d="m4 6 6 6-6 6" />
    </>
  ),
  console: (
    <>
      <rect x="3" y="3" width="7" height="7" rx="1.7" />
      <rect x="14" y="3" width="7" height="7" rx="1.7" />
      <rect x="3" y="14" width="7" height="7" rx="1.7" />
      <rect x="14" y="14" width="7" height="7" rx="1.7" />
    </>
  ),
  todo: (
    <>
      <rect x="4" y="4" width="16" height="16" rx="3" />
      <path d="m8 12 2.5 2.5L16 9" />
    </>
  ),
  conversation: (
    <path d="M20 11.5a8 8 0 0 1-8 8H5l-2 2v-6.3A8 8 0 1 1 20 11.5Z" />
  ),
  knowledge: (
    <>
      <path d="M4 5.5A2.5 2.5 0 0 1 6.5 3H20v17H6.5A2.5 2.5 0 0 1 4 17.5Z" />
      <path d="M4 17.5A2.5 2.5 0 0 1 6.5 15H20" />
    </>
  ),
  routine: (
    <>
      <circle cx="12" cy="12" r="9" />
      <path d="M12 7v5l3.5 2" />
    </>
  ),
  settings: (
    <>
      <circle cx="12" cy="12" r="3" />
      <path d="M19.4 15a1.7 1.7 0 0 0 .34 1.87l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.7 1.7 0 0 0-1.87-.34 1.7 1.7 0 0 0-1.03 1.56V21a2 2 0 1 1-4 0v-.09a1.7 1.7 0 0 0-1.11-1.56 1.7 1.7 0 0 0-1.87.34l-.06.06A2 2 0 1 1 3.17 17l.06-.06a1.7 1.7 0 0 0 .34-1.87 1.7 1.7 0 0 0-1.56-1.03H2a2 2 0 1 1 0-4h.09a1.7 1.7 0 0 0 1.56-1.11 1.7 1.7 0 0 0-.34-1.87l-.06-.06A2 2 0 1 1 6.08 3.17l.06.06a1.7 1.7 0 0 0 1.87.34H8a1.7 1.7 0 0 0 1-1.56V2a2 2 0 1 1 4 0v.09a1.7 1.7 0 0 0 1.03 1.56 1.7 1.7 0 0 0 1.87-.34l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.7 1.7 0 0 0-.34 1.87V8a1.7 1.7 0 0 0 1.56 1H21a2 2 0 1 1 0 4h-.09a1.7 1.7 0 0 0-1.51 1.03Z" />
    </>
  ),
  help: (
    <>
      <circle cx="12" cy="12" r="9" />
      <path d="M9.8 9a2.3 2.3 0 1 1 3.8 1.8c-.9.7-1.6 1.2-1.6 2.4" />
      <path d="M12 17h.01" />
    </>
  ),
  "panel-left": (
    <>
      <rect x="3" y="4" width="18" height="16" rx="2.5" />
      <path d="M9 4v16" />
    </>
  ),
  "panel-collapse": (
    <>
      <rect x="3" y="4" width="18" height="16" rx="2.5" />
      <path d="M9 4v16" />
      <path d="m16 9-3 3 3 3" />
    </>
  ),
  "panel-expand": (
    <>
      <rect x="3" y="4" width="18" height="16" rx="2.5" />
      <path d="M9 4v16" />
      <path d="m13 9 3 3-3 3" />
    </>
  ),
  search: (
    <>
      <circle cx="11" cy="11" r="6.5" />
      <path d="m16 16 4 4" />
    </>
  ),
  close: (
    <>
      <path d="m6 6 12 12" />
      <path d="m18 6-12 12" />
    </>
  ),
  "window-minimise": <path d="M5 12h14" />,
  "window-maximise": <rect x="5" y="5" width="14" height="14" rx="1" />,
  "window-restore": (
    <>
      <rect x="5" y="8" width="11" height="11" rx="1" />
      <path d="M9 8V6a1 1 0 0 1 1-1h8a1 1 0 0 1 1 1v8a1 1 0 0 1-1 1h-2" />
    </>
  ),
  copy: (
    <>
      <rect x="8" y="8" width="11" height="11" rx="2" />
      <path d="M16 8V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h2" />
    </>
  ),
  eye: (
    <>
      <path d="M2.5 12s3.5-6 9.5-6 9.5 6 9.5 6-3.5 6-9.5 6-9.5-6-9.5-6Z" />
      <circle cx="12" cy="12" r="2.5" />
    </>
  ),
  "eye-off": (
    <>
      <path d="M4 4l16 16" />
      <path d="M9.5 5.7A10.7 10.7 0 0 1 12 5.4c6 0 9.5 6.6 9.5 6.6a17 17 0 0 1-3 3.9" />
      <path d="M14.6 14.6A3.7 3.7 0 0 1 9.4 9.4" />
      <path d="M6.2 7.4A17.4 17.4 0 0 0 2.5 12s3.5 6.6 9.5 6.6c1.2 0 2.3-.2 3.3-.6" />
    </>
  ),
  folder: (
    <path d="M3 6.5A2.5 2.5 0 0 1 5.5 4H9l2 2h7.5A2.5 2.5 0 0 1 21 8.5v8A2.5 2.5 0 0 1 18.5 19h-13A2.5 2.5 0 0 1 3 16.5Z" />
  ),
  "chevron-down": <path d="m7 9 5 5 5-5" />,
  "chevron-right": <path d="m9 6 6 6-6 6" />,
  "chevron-left": <path d="m15 6-6 6 6 6" />,
  "chevron-up": <path d="m7 15 5-5 5 5" />,
  grip: (
    <>
      <circle cx="9" cy="7" r="1" />
      <circle cx="15" cy="7" r="1" />
      <circle cx="9" cy="12" r="1" />
      <circle cx="15" cy="12" r="1" />
      <circle cx="9" cy="17" r="1" />
      <circle cx="15" cy="17" r="1" />
    </>
  ),
  "arrow-left": (
    <>
      <path d="M19 12H5" />
      <path d="m11 6-6 6 6 6" />
    </>
  ),
  cpu: (
    <>
      <rect x="7" y="7" width="10" height="10" rx="2" />
      <path d="M9 2v3M15 2v3M9 19v3M15 19v3M2 9h3M2 15h3M19 9h3M19 15h3" />
    </>
  ),
  bolt: <path d="M13 2 4.5 13H11l-1 9 8.5-11H12Z" />,
  link: (
    <>
      <path d="M10 13a5 5 0 0 0 7.1 0l2-2a5 5 0 0 0-7.1-7.1l-1.1 1.1" />
      <path d="M14 11a5 5 0 0 0-7.1 0l-2 2A5 5 0 0 0 12 20.1l1.1-1.1" />
    </>
  ),
  globe: (
    <>
      <circle cx="12" cy="12" r="9" />
      <path d="M3 12h18" />
      <path d="M12 3a14 14 0 0 1 0 18" />
      <path d="M12 3a14 14 0 0 0 0 18" />
    </>
  ),
  chart: (
    <>
      <path d="M4 20V10M10 20V4M16 20v-7M22 20H2" />
    </>
  ),
  shield: (
    <path d="M12 3 4.5 6v5.5c0 4.5 3.1 7.8 7.5 9.5 4.4-1.7 7.5-5 7.5-9.5V6Z" />
  ),
  database: (
    <>
      <ellipse cx="12" cy="5" rx="8" ry="3" />
      <path d="M4 5v6c0 1.7 3.6 3 8 3s8-1.3 8-3V5" />
      <path d="M4 11v6c0 1.7 3.6 3 8 3s8-1.3 8-3v-6" />
    </>
  ),
  user: (
    <>
      <circle cx="12" cy="8" r="4" />
      <path d="M4.5 21a7.5 7.5 0 0 1 15 0" />
    </>
  ),
  layers: (
    <>
      <path d="m12 3 9 5-9 5-9-5Z" />
      <path d="m3 12 9 5 9-5" />
      <path d="m3 16 9 5 9-5" />
    </>
  ),
  plus: (
    <>
      <path d="M12 5v14" />
      <path d="M5 12h14" />
    </>
  ),
  minus: <path d="M5 12h14" />,
  check: <path d="m5 12.5 4.2 4.2L19 7" />,
  calendar: (
    <>
      <rect x="3.5" y="5" width="17" height="15" rx="2.5" />
      <path d="M7.5 3v4M16.5 3v4M3.5 10h17" />
    </>
  ),
  clock: (
    <>
      <circle cx="12" cy="12" r="8.5" />
      <path d="M12 7.5V12l3 2" />
    </>
  ),
  bell: (
    <>
      <path d="M6.5 9.5a5.5 5.5 0 0 1 11 0c0 5 2 6 2 6h-15s2-1 2-6Z" />
      <path d="M10 19a2.2 2.2 0 0 0 4 0" />
    </>
  ),
  tag: (
    <>
      <path d="M4 5.5V11l8.2 8.2a1.5 1.5 0 0 0 2.1 0l3.4-3.4a1.5 1.5 0 0 0 0-2.1L9.5 5.5H4Z" />
      <circle cx="7.4" cy="8.9" r="1" fill="currentColor" stroke="none" />
    </>
  ),
  edit: (
    <>
      <path d="m4 20 4.2-1 10.4-10.4-3.2-3.2L5 15.8Z" />
      <path d="m13.8 6.8 3.2 3.2" />
    </>
  ),
  trash: (
    <>
      <path d="M4.5 7h15" />
      <path d="M9 7V4.5h6V7" />
      <path d="m6.5 7 .8 12h9.4l.8-12" />
      <path d="M10 10.5v5M14 10.5v5" />
    </>
  ),
  merge: (
    <>
      <path d="M5 5v3.5a4 4 0 0 0 4 4h6a4 4 0 0 1 4 4V19" />
      <path d="m15.5 6 3.5 3.5L15.5 13" />
      <path d="M5 12v7" />
    </>
  ),
  refresh: (
    <>
      <path d="M20 12a8 8 0 1 1-2.4-5.7" />
      <path d="M20 4v5h-5" />
    </>
  ),
  info: (
    <>
      <circle cx="12" cy="12" r="9" />
      <path d="M12 11v5.5" />
      <circle cx="12" cy="7.5" r="0.9" fill="currentColor" stroke="none" />
    </>
  ),
  "arrow-up-right": (
    <>
      <path d="M7 17 17 7" />
      <path d="M8 7h9v9" />
    </>
  ),
  flag: (
    <>
      <path d="M5 21V4" />
      <path d="M5 5h11l-1.5 3.5L16 12H5" />
    </>
  ),
  translate: (
    <>
      <path d="M4 6h8" />
      <path d="M8 4v2c0 3.2-1.8 5.8-4 7" />
      <path d="M6 9.5c1 1.8 2.6 3.2 4.6 3.9" />
      <path d="M13 19l3.6-8 3.6 8" />
      <path d="M14.4 16.2h4.4" />
    </>
  ),
  swap: (
    <>
      <path d="M5 8h14" />
      <path d="M15.5 4.5 19 8l-3.5 3.5" />
      <path d="M19 16H5" />
      <path d="M8.5 12.5 5 16l3.5 3.5" />
    </>
  ),
  volume: (
    <>
      <path d="M4 9.5v5h3.2L12 18.5v-13L7.2 9.5z" />
      <path d="M15.5 9.2a4 4 0 0 1 0 5.6" />
      <path d="M18 6.6a7.6 7.6 0 0 1 0 10.8" />
    </>
  ),
  stop: <rect x="6.5" y="6.5" width="11" height="11" rx="2" />,
};

interface IconProps {
  name: IconName;
  className?: string;
  size?: number;
}

export function Icon({ name, className, size = 16 }: IconProps) {
  return (
    <svg
      className={className}
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.75"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      focusable="false"
    >
      {ICON_PATHS[name]}
    </svg>
  );
}
