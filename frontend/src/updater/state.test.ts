import { describe, expect, it } from "vitest";
import type { UpdateSnapshot } from "../workbench/client";
import {
  applyUpdateEvent,
  updateProgressPercent,
  updateResultNotice,
} from "./state";

const idle: UpdateSnapshot = { state: "idle" };

describe("update presentation state", () => {
  it("keeps not-available as a normal current state without a ready update", () => {
    const current = applyUpdateEvent(idle, {
      event: "update.not_available",
      version: "1.2.3",
      current_version: "1.2.3",
      channel: "stable",
    });
    expect(current).toMatchObject({
      state: "current",
      version: "1.2.3",
      current_version: "1.2.3",
      channel: "stable",
    });
    expect(current.error).toBeUndefined();
  });

  it("tracks real byte progress and keeps ready separate from complete", () => {
    const available = applyUpdateEvent(idle, {
      event: "update.available",
      version: "2.0.0",
      channel: "stable",
    });
    const downloading = applyUpdateEvent(available, {
      event: "update.progress",
      phase: "downloading",
      downloaded: 25,
      total: 100,
    });
    expect(updateProgressPercent(downloading)).toBe(25);

    const ready = applyUpdateEvent(downloading, {
      event: "update.ready",
      version: "2.0.0",
      release: "/state/prepared.json",
    });
    expect(ready.state).toBe("ready");
    expect(ready).not.toMatchObject({ state: "complete" });

    const complete = applyUpdateEvent(ready, {
      event: "update.complete",
      version: "2.0.0",
    });
    expect(complete.state).toBe("complete");
  });

  it("surfaces timeout errors and restart results with all explanatory fields", () => {
    const failed = applyUpdateEvent(
      { state: "waiting", phase: "waiting" },
      {
        event: "update.error",
        code: "process_timeout",
        message: "timed out waiting for application process to exit",
      },
    );
    expect(failed).toMatchObject({
      state: "error",
      error: { code: "process_timeout", message: "timed out waiting for application process to exit" },
    });
    expect(failed.downloaded).toBeUndefined();
    expect(failed.total).toBeUndefined();

    expect(updateResultNotice({
      schema_version: 1,
      version: "2.0.0",
      previous_version: "1.0.0",
      status: "failed",
      error: { code: "replace_failed", message: "replacement failed" },
      relaunch_error: { code: "previous_relaunch_failed", message: "old launch failed" },
    })).toBeNull();
    expect(updateResultNotice({
      schema_version: 1,
      version: "2.0.0",
      previous_version: "1.0.0",
      status: "updated",
    })).toContain("原版本 1.0.0");
  });
});
