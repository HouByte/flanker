import type { ConnectionState, Session } from "../workbench/client";
import {
  connectionDescription,
  connectionLabel,
  connectionTone,
  roleLabel,
  workspaceStatusLabel,
} from "../app/format";
import { Icon } from "./Icons";

interface ContextAsideProps {
  session: Session | null;
  connection: ConnectionState;
}

export function ContextAside({ session, connection }: ContextAsideProps) {
  const workspace = session?.workspace;
  const user = session?.user;
  return (
    <aside className="context-aside" aria-label="当前上下文">
      <div className="context-header">
        <span className="context-kicker">上下文</span>
        <h2>{workspace?.name ?? "本地工作台"}</h2>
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
          <Icon name="workspace" size={14} />
          <span>工作空间</span>
        </h3>
        <dl className="context-list">
          <div>
            <dt>名称</dt>
            <dd>{workspace?.name ?? "尚未读取"}</dd>
          </div>
          <div>
            <dt>标识</dt>
            <dd>{workspace?.slug ?? "尚未读取"}</dd>
          </div>
          <div>
            <dt>时区</dt>
            <dd>{workspace?.default_timezone ?? "尚未读取"}</dd>
          </div>
          <div>
            <dt>状态</dt>
            <dd>{workspace ? workspaceStatusLabel(workspace.status) : "尚未读取"}</dd>
          </div>
        </dl>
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
            <dt>角色</dt>
            <dd>{session ? roleLabel(session.role) : "尚未读取"}</dd>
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
