import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { App } from "./App";
import type { WorkbenchClient } from "./workbench/client";

describe("App", () => {
  it("shows the connected core version", async () => {
    const client: WorkbenchClient = {
      info: vi.fn().mockResolvedValue({ name: "FLANKER", version: "0.1.0" }),
    };

    render(<App client={client} />);

    expect(screen.getByRole("heading", { name: "FLANKER" })).toBeInTheDocument();
    expect(await screen.findByText("本地核心已连接 · v0.1.0")).toBeInTheDocument();
  });

  it("reports an unavailable local core", async () => {
    const client: WorkbenchClient = {
      info: vi.fn().mockRejectedValue(new Error("bridge unavailable")),
    };

    render(<App client={client} />);

    expect(await screen.findByText("无法连接本地核心")).toBeInTheDocument();
  });
});
