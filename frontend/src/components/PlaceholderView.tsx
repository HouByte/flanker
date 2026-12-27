import type { ConnectionState, Session } from "../workbench/client";
import { getWorkbenchView, type WorkbenchView } from "../app/navigation";
import {
  connectionDescription,
  connectionLabel,
  connectionTone,
} from "../app/format";
import { Icon } from "./Icons";

interface PlaceholderViewProps {
  view: WorkbenchView;
  session: Session | null;
  connection: ConnectionState;
}

const VIEW_EMPTY_COPY: Record<
  Exclude<WorkbenchView, "console">,
  { title: string; body: string }
> = {
  todos: {
    title: "Todo 工作台尚未接入",
    body: "下一阶段将在此接入快速记录、筛选、搜索、提醒和完成撤销；当前版本不展示演示待办。",
  },
  conversation: {
    title: "会话记录尚未接入",
    body: "项目文件夹与最近会话栏已经预留，但本地核心暂未提供会话数据，因此这里不展示虚构对话。",
  },
  knowledge: {
    title: "资料库尚未接入",
    body: "文档导入、版本、索引与引用将在后续阶段接入；当前页面只显示真实连接与账户信息。",
  },
  routines: {
    title: "例程尚未接入",
    body: "按计划运行的本地任务将在后续阶段接入；当前版本不提供演示例程或假开关。",
  },
  translate: {
    title: "翻译工作台",
    body: "高频词与计算机术语直接查本地词表，整句由翻译 Agent 完成。",
  },
};

function ConsoleView({
  session,
  connection,
}: {
  session: Session | null;
  connection: ConnectionState;
}) {
  const user = session?.user;
  return (
    <div className="console-grid">
      <section className="panel-card">
        <div className="panel-card-heading">
          <Icon name="link" size={16} />
          <h2>本地核心</h2>
        </div>
        <div className="console-status" data-state={connectionTone(connection)}>
          <span
            className="status-dot"
            data-state={connectionTone(connection)}
            aria-hidden="true"
          />
          <strong>{connectionLabel(connection)}</strong>
        </div>
        <p className="panel-card-note">{connectionDescription(connection)}</p>
      </section>

      <section className="panel-card">
        <div className="panel-card-heading">
          <Icon name="user" size={16} />
          <h2>当前账户</h2>
        </div>
        <dl className="property-list">
          <div className="property-row">
            <dt>名称</dt>
            <dd>{user?.display_name ?? "等待连接后显示"}</dd>
          </div>
          <div className="property-row">
            <dt>语言</dt>
            <dd>{user?.locale ?? "等待连接后显示"}</dd>
          </div>
        </dl>
      </section>

      <section className="panel-card panel-card-muted">
        <div className="panel-card-heading">
          <Icon name="todo" size={16} />
          <h2>下一阶段</h2>
        </div>
        <p className="panel-card-note">
          Todo 交互将在后续阶段接入。当前主控台只展示真实会话与连接状态，不包含演示任务、假统计或虚构 Agent。
        </p>
      </section>
    </div>
  );
}

export function PlaceholderView({ view, session, connection }: PlaceholderViewProps) {
  const meta = getWorkbenchView(view);
  const empty = view === "console" ? null : VIEW_EMPTY_COPY[view];

  return (
    <section className="view-page" aria-labelledby="view-title">
      <header className="view-header">
        <p className="view-eyebrow">
          {session?.user.display_name ?? "本地工作台"} · 工作台
        </p>
        <h1 id="view-title">{meta.label}</h1>
        <p className="view-description">{meta.description}</p>
      </header>

      {view === "console" ? (
        <ConsoleView session={session} connection={connection} />
      ) : (
        empty && (
          <div className="empty-panel">
            <div className="empty-panel-icon">
              <Icon name={meta.icon} size={24} />
            </div>
            <h2>{empty.title}</h2>
            <p>{empty.body}</p>
            <span>当前版本仅交付交互骨架，所有展示信息均来自真实连接或本机状态。</span>
          </div>
        )
      )}
    </section>
  );
}
