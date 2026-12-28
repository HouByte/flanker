import { useCallback, useEffect, useRef, useState } from "react";
import {
  applyUpdateEvent,
  updatePhaseLabel,
  updateProgressPercent,
} from "../updater/state";
import type {
  UpdateEvent,
  UpdateSnapshot,
} from "../workbench/client";
import type { WorkbenchClient } from "../workbench/client";

interface UpdateSettingsProps {
  client: WorkbenchClient;
}

const BUSY_STATES = new Set([
  "checking",
  "available",
  "downloading",
  "verifying",
  "installing",
  "applying",
  "waiting",
]);

export function UpdateSettings({ client }: UpdateSettingsProps) {
  const [snapshot, setSnapshot] = useState<UpdateSnapshot | null>(() =>
    client.updateStatus
      ? null
      : {
          state: "unavailable",
          error: { code: "updater_unavailable", message: "当前环境不支持应用更新" },
        },
  );
  const [confirmingRestart, setConfirmingRestart] = useState(false);
  const [restarting, setRestarting] = useState(false);
  const eventSequence = useRef(0);

  useEffect(() => {
    let active = true;
    let unsubscribe: (() => void) | undefined;
    const receive = (event: UpdateEvent) => {
      eventSequence.current += 1;
      setSnapshot((current) =>
        applyUpdateEvent(current ?? { state: "idle" }, event),
      );
    };
    try {
      unsubscribe = client.subscribeUpdate?.(receive);
    } catch {
      unsubscribe = undefined;
    }
    const sequence = eventSequence.current;
    if (client.updateStatus) {
      client.updateStatus().then(
        (next) => {
          if (active && eventSequence.current === sequence) {
            setSnapshot(next);
          }
        },
        () => {
          if (active) {
            setSnapshot({
              state: "unavailable",
              error: { code: "updater_unavailable", message: "无法读取更新状态" },
            });
          }
        },
      );
    }
    return () => {
      active = false;
      unsubscribe?.();
    };
  }, [client]);

  const checkForUpdate = useCallback(async () => {
    if (!client.checkForUpdate) {
      return;
    }
    setConfirmingRestart(false);
    setSnapshot((current) => ({
      ...(current ?? { state: "idle" }),
      state: "checking",
      error: undefined,
    }));
    try {
      await client.checkForUpdate();
    } catch {
      setSnapshot((current) => {
        if (current?.state === "error" && current.error) {
          return current;
        }
        return {
          ...(current ?? { state: "idle" }),
          state: "error",
        };
      });
    }
  }, [client]);

  const restartForUpdate = useCallback(async () => {
    if (!client.restartForUpdate) {
      return;
    }
    setConfirmingRestart(false);
    setRestarting(true);
    try {
      await client.restartForUpdate();
    } catch {
      setRestarting(false);
      setSnapshot((current) => ({
        ...(current ?? { state: "idle" }),
        state: "error",
        phase: undefined,
      }));
    }
  }, [client]);

  const state = snapshot?.state ?? "loading";
  const busy = BUSY_STATES.has(state);
  const percent = snapshot ? updateProgressPercent(snapshot) : null;
  const canCheck = Boolean(client.checkForUpdate) && !busy && state !== "ready";

  let title = "检查 Flanker 的新版本";
  let description = "下载与校验由 Flanker 内置更新完成，确认重启后再安装。";
  if (state === "loading") {
    title = "正在读取更新状态…";
    description = "";
  } else if (state === "checking") {
    title = "正在检查更新";
    description = "正在查询当前渠道的新版本。";
  } else if (state === "available" || state === "downloading" || state === "verifying") {
    title = `准备版本 ${snapshot?.version ?? ""}`.trim();
    description =
      state === "available"
        ? "发现新版本，正在开始下载。"
        : updatePhaseLabel(state);
  } else if (state === "ready") {
    title = `版本 ${snapshot?.version ?? ""} 已就绪`.trim();
    description = "下载与校验已完成，当前版本尚未被替换。重启后才会完成更新。";
  } else if (state === "applying" || state === "waiting") {
    title = updatePhaseLabel(snapshot?.phase);
    description = "Flanker 将在正常关闭后由系统安装程序替换并重新启动。";
  } else if (state === "installing") {
    title = "正在安装更新";
    description = "系统安装程序正在安装更新，完成后 Flanker 会自动重新启动。";
  } else if (state === "current") {
    title = "已是最新版本";
    description = snapshot?.version ? `当前渠道最新版本为 ${snapshot.version}。` : "当前没有可用更新。";
  } else if (state === "complete") {
    title = "更新已完成";
    description = snapshot?.version ? `Flanker 已更新到 ${snapshot.version}。` : "更新已完成。";
  } else if (state === "unavailable") {
    title = "应用更新不可用";
    description = "当前运行方式不支持应用内更新。";
  } else if (state === "error") {
    title = "更新未完成";
    description = "可以稍后重试。";
  }

  return (
    <div className="settings-stack">
      <section className="settings-panel update-panel" aria-labelledby="update-settings-title">
        <div className="update-panel-copy">
          <div>
            <h2 id="update-settings-title">应用更新</h2>
            <p>{description}</p>
          </div>
          {canCheck && (
            <button
              className="settings-button settings-button-primary"
              type="button"
              onClick={() => void checkForUpdate()}
            >
              {state === "error" ? "重试" : "检查更新"}
            </button>
          )}
        </div>
        <div className="update-state" aria-live="polite">
          <strong>{title}</strong>
          {busy && state !== "checking" && (
            <span>{state === "applying" ? updatePhaseLabel(snapshot?.phase) : updatePhaseLabel(state)}</span>
          )}
        </div>
        {percent !== null && (
          <div className="update-progress">
            <div
              className="update-progress-track"
              role="progressbar"
              aria-label="更新进度"
              aria-valuemin={0}
              aria-valuemax={100}
              aria-valuenow={percent}
            >
              <span className="update-progress-fill" style={{ width: `${percent}%` }} />
            </div>
            <span>{percent}%</span>
          </div>
        )}
        {state === "ready" && (
          <div className="update-ready">
            <div>
              <strong>版本 {snapshot?.version} 更新说明</strong>
              <p>重启 Flanker 后安装此版本。未保存的工作请先保存。</p>
            </div>
            {!confirmingRestart && (
              <button
                className="settings-button settings-button-primary"
                type="button"
                disabled={restarting}
                onClick={() => setConfirmingRestart(true)}
              >
                {restarting ? "正在启动更新…" : "重启并更新"}
              </button>
            )}
          </div>
        )}
        {state === "ready" && confirmingRestart && (
          <div className="settings-confirm update-confirm" role="alert">
            <p>请先保存工作。Flanker 将正常退出，然后由系统安装程序安装版本 {snapshot?.version} 并重新启动。</p>
            <div className="settings-confirm-actions">
              <button
                className="settings-button settings-button-primary"
                type="button"
                onClick={() => void restartForUpdate()}
              >
                确认重启并更新
              </button>
              <button
                className="settings-button"
                type="button"
                onClick={() => setConfirmingRestart(false)}
              >
                取消
              </button>
            </div>
          </div>
        )}
      </section>
    </div>
  );
}
