import type { ConnectionState, Session } from "../workbench/client";
import {
  connectionDescription,
  connectionLabel,
  connectionTone,
} from "../app/format";
import { Icon } from "./Icons";

interface ContextAsideProps {
  session: Session | null;
  connection: ConnectionState;
}

export function ContextAside({ session, connection }: ContextAsideProps) {
  const user = session?.user;
  return (
    <aside className="context-aside" aria-label="当前上下文">
      <div className="context-header">
        <span className="context-kicker">上下文</span>
        <h2>{user?.display_name ?? "本地工作台"}</h2>
      </div>

      <section className="context-section">
        <h3>
          <Icon name="link" size={14} />
          <span>连接</span>
        </h3>
        <div className="context-connection" data-state={connectionTone(connection)}>
          <span
            className="status-dot"
            data-state={connectionTone(connection)}
            aria-hidden="true"
          />
          <span>{connectionLabel(connection)}</span>
        </div>
        <p>{connectionDescription(connection)}</p>
      </section>

      <section className="context-section">
        <h3>
          <Icon name="user" size={14} />
          <span>当前账户</span>
        </h3>
        <dl className="context-list">
          <div>
            <dt>名称</dt>
            <dd>{user?.display_name ?? "尚未读取"}</dd>
          </div>
          <div>
            <dt>语言</dt>
            <dd>{user?.locale ?? "尚未读取"}</dd>
          </div>
        </dl>
      </section>
    </aside>
  );
}
