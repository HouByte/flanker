import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { App } from "./App";
import type { Session, WorkbenchClient } from "./workbench/client";

const session: Session = {
  workspace: {
    id: "01ARZ3NDEKTSV4RRFFQ69G5FAV",
    name: "FLANKER",
    slug: "default",
    status: "active",
    default_timezone: "UTC",
  },
  user: {
    id: "01ARZ3NDEKTSV4RRFFQ69G5FAW",
    display_name: "Local User",
    locale: "zh-CN",
    timezone: null,
  },
  role: "owner",
  scopes: ["workspace.todo.read"],
};

describe("App", () => {
  it("shows the connected workspace after loading the session", async () => {
    const client = {
      session: vi.fn().mockResolvedValue(session),
    } as unknown as WorkbenchClient;

    render(<App client={client} />);

    expect(screen.getByRole("heading", { name: "FLANKER" })).toBeInTheDocument();
    expect(await screen.findByText("本地核心已连接 · FLANKER")).toBeInTheDocument();
  });

  it("reports an unavailable local core", async () => {
    const client = {
      session: vi.fn().mockRejectedValue(new Error("bridge unavailable")),
    } as unknown as WorkbenchClient;

    render(<App client={client} />);

    expect(await screen.findByText("无法连接本地核心")).toBeInTheDocument();
  });
});
