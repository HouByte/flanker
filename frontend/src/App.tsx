import { useEffect, useState } from "react";
import type { Session, WorkbenchClient } from "./workbench/client";
import { wailsClient } from "./workbench/wailsClient";

type ShellConnection =
  | { kind: "connecting" }
  | { kind: "ready"; session: Session }
  | { kind: "error" };

interface AppProps {
  client?: WorkbenchClient;
}

export function App({ client = wailsClient }: AppProps) {
  const [connection, setConnection] = useState<ShellConnection>({ kind: "connecting" });

  useEffect(() => {
    let active = true;

    client.session().then(
      (session) => {
        if (active) {
          setConnection({ kind: "ready", session });
        }
      },
      () => {
        if (active) {
          setConnection({ kind: "error" });
        }
      },
    );

    return () => {
      active = false;
    };
  }, [client]);

  const status =
    connection.kind === "ready"
      ? `本地核心已连接 · ${connection.session.workspace.name}`
      : connection.kind === "error"
        ? "无法连接本地核心"
        : "正在连接本地核心…";

  return (
    <main className="shell">
      <section className="identity" aria-labelledby="app-title">
        <div className="mark" aria-hidden="true">
          F
        </div>
        <p className="eyebrow">个人 Agent 工作台</p>
        <h1 id="app-title">FLANKER</h1>
        <p className="subtitle">本地桌面工作台</p>
        <p className="status" data-state={connection.kind} role="status" aria-live="polite">
          {status}
        </p>
      </section>
    </main>
  );
}
