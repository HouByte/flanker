import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { UpdateEvent, UpdateSnapshot, WorkbenchClient } from "../workbench/client";
import { UpdateSettings } from "./UpdateSettings";

function createClient(snapshot: UpdateSnapshot) {
  let listener: ((event: UpdateEvent) => void) | undefined;
  const checkForUpdate = vi.fn(async () => undefined);
  const restartForUpdate = vi.fn(async () => undefined);
  const client = {
    updateStatus: vi.fn(async () => snapshot),
    checkForUpdate,
    restartForUpdate,
    subscribeUpdate: vi.fn((next: (event: UpdateEvent) => void) => {
      listener = next;
      return () => {
        listener = undefined;
      };
    }),
  } as unknown as WorkbenchClient;
  return { client, checkForUpdate, restartForUpdate, emit: (event: UpdateEvent) => listener?.(event) };
}

describe("UpdateSettings", () => {
  it("does not offer updates when the running copy is unmanaged", async () => {
    const client = {
      subscribeUpdate: vi.fn(() => () => undefined),
    } as unknown as WorkbenchClient;
    render(<UpdateSettings client={client} />);
    expect(screen.getByText("当前运行方式不支持应用内更新。")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "检查更新" })).not.toBeInTheDocument();
  });

  it("shows byte progress and only restarts after explicit confirmation", async () => {
    const harness = createClient({
      state: "downloading",
      version: "2.0.0",
      phase: "downloading",
      downloaded: 40,
      total: 100,
    });
    render(<UpdateSettings client={harness.client} />);

    expect(await screen.findByText("准备版本 2.0.0")).toBeInTheDocument();
    expect(screen.getByRole("progressbar", { name: "更新进度" })).toHaveAttribute("aria-valuenow", "40");

    harness.emit({ event: "update.ready", version: "2.0.0", release: "/prepared.json" });
    expect(await screen.findByText("版本 2.0.0 已就绪")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "重启并更新" }));
    expect(screen.getByText(/请先保存工作/)).toBeInTheDocument();
    expect(harness.restartForUpdate).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "确认重启并更新" }));
    await waitFor(() => expect(harness.restartForUpdate).toHaveBeenCalledTimes(1));
  });

  it("shows current status without offering a restart", async () => {
    const harness = createClient({
      state: "current",
      version: "1.2.3",
      current_version: "1.2.3",
    });
    render(<UpdateSettings client={harness.client} />);
    expect(await screen.findByText("已是最新版本")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "重启并更新" })).not.toBeInTheDocument();
  });

  it("keeps helper diagnostics out of the about page and clears failed progress", async () => {
    const harness = createClient({ state: "downloading", downloaded: 9, total: 10 });
    render(<UpdateSettings client={harness.client} />);
    expect(await screen.findByRole("progressbar", { name: "更新进度" })).toBeInTheDocument();

    harness.emit({
      event: "update.error",
      code: "checksum_mismatch",
      message: "archive sha256 mismatch: raw diagnostic",
    });
    expect(await screen.findByText("更新未完成")).toBeInTheDocument();
    expect(screen.getByText("可以稍后重试。")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "重试" })).toBeInTheDocument();
    expect(screen.queryByText(/checksum|sha256|diagnostic/i)).not.toBeInTheDocument();
    expect(screen.queryByRole("progressbar", { name: "更新进度" })).not.toBeInTheDocument();
  });

  it("does not keep a consumed result card in the about page", async () => {
    const harness = createClient({
      state: "idle",
      result: {
        schema_version: 1,
        version: "2.0.0",
        previous_version: "1.0.0",
        status: "failed",
        error: { code: "replace_failed", message: "安装目录替换失败" },
        relaunch_error: {
          code: "previous_relaunch_failed",
          message: "旧版本未能重新启动",
        },
      },
    });
    render(<UpdateSettings client={harness.client} />);
    expect(await screen.findByRole("button", { name: "检查更新" })).toBeInTheDocument();
    expect(screen.queryByText("上次更新")).not.toBeInTheDocument();
    expect(screen.queryByText("安装目录替换失败")).not.toBeInTheDocument();
  });
});
