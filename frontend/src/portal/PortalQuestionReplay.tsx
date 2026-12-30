import { useCallback, useEffect, useState } from "react";
import { Icon } from "../components/Icons";
import type { PortalQuestionDetail, WorkbenchClient } from "../workbench/client";
import {
  formatPortalTime,
  portalErrorMessage,
  portalRunStatusLabel,
  portalTodoTitle,
  truncateRunes,
} from "./portalFormat";

interface PortalQuestionReplayProps {
  client: WorkbenchClient;
  questionId: string;
  notify: (message: string) => void;
  onClose: () => void;
}

function assistantFallback(status: string): string {
  switch (status) {
    case "queued":
      return "正在排队…";
    case "running":
      return "正在回答…";
    case "failed":
      return "回答失败";
    case "canceled":
      return "回答已取消";
    default:
      return "未返回文本内容";
  }
}

export function PortalQuestionReplay({
  client,
  questionId,
  notify,
  onClose,
}: PortalQuestionReplayProps) {
  const [detail, setDetail] = useState<PortalQuestionDetail | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [converted, setConverted] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      setDetail(await client.getPortalQuestion({ question_id: questionId }));
    } catch (nextError) {
      setError(portalErrorMessage(nextError));
    } finally {
      setLoading(false);
    }
  }, [client, questionId]);

  useEffect(() => {
    void Promise.resolve().then(load);
  }, [load]);

  useEffect(() => {
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        onClose();
      }
    };
    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, [onClose]);

  const convertToTodo = async () => {
    if (!detail || busy) {
      return;
    }
    setBusy(true);
    try {
      const noteLines = [
        `来自 Portal「${detail.agent_name}」。`,
        "",
        `问题：${truncateRunes(detail.question.trim(), 1000)}`,
      ];
      if (detail.visitor_ip) {
        noteLines.push("", `访客 IP：${detail.visitor_ip}`);
      }
      const created = await client.createTodo(
        {
          title: portalTodoTitle(detail.question),
          note: noteLines.join("\n"),
          source_type: "agent",
          source_id: detail.latest_run_id,
        },
        { idempotencyKey: `portal_todo_${detail.latest_run_id}` },
      );
      await client.linkTodo(
        {
          todo_id: created.id,
          expected_revision: created.revision,
          relation: "source",
          target_type: "portal_session",
          target_id: detail.id,
          label_snapshot: detail.agent_name,
        },
        { idempotencyKey: `portal_link_${detail.latest_run_id}` },
      );
      setConverted(true);
      notify("已转为待办");
    } catch (nextError) {
      notify(portalErrorMessage(nextError));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="portal-replay-layer">
      <div className="portal-replay-scrim" aria-hidden="true" onClick={onClose} />
      <section
        className="portal-replay-dialog"
        role="dialog"
        aria-modal="true"
        aria-labelledby="portal-replay-title"
      >
        <header className="portal-replay-header">
          <div>
            <p className="portal-replay-eyebrow">外部提问</p>
            <h2 id="portal-replay-title">
              {detail ? detail.agent_name : "正在读取会话…"}
            </h2>
          </div>
          <button
            className="portal-icon-button"
            type="button"
            aria-label="关闭外部提问回放"
            onClick={onClose}
          >
            <Icon name="close" size={15} />
          </button>
        </header>

        {loading && <p className="portal-replay-state">正在读取提问记录…</p>}

        {!loading && error && (
          <div className="portal-replay-state" role="alert">
            <span>{error}</span>
            <button className="btn" type="button" onClick={() => void load()}>
              重试
            </button>
          </div>
        )}

        {!loading && detail && (
          <>
            <dl className="portal-replay-facts">
              <div>
                <dt>访客 IP</dt>
                <dd>{detail.visitor_ip ?? "未知"}</dd>
              </div>
              <div>
                <dt>状态</dt>
                <dd>{portalRunStatusLabel(detail.status)}</dd>
              </div>
              <div>
                <dt>提问时间</dt>
                <dd>{formatPortalTime(detail.asked_at_ms)}</dd>
              </div>
              <div>
                <dt>提问数</dt>
                <dd>{detail.question_count}</dd>
              </div>
            </dl>

            <div className="portal-replay-body">
              <section aria-label="会话消息">
                <h3>对话回放</h3>
                <div className="portal-message-list">
                  {detail.messages.map((message) => (
                    <article
                      className={`portal-message is-${message.role}`}
                      key={message.id}
                    >
                      <div className="portal-message-meta">
                        <span>{message.role === "user" ? "访客" : "Agent"}</span>
                        <time>{formatPortalTime(message.created_at_ms)}</time>
                      </div>
                      <p>
                        {message.content ||
                          (message.role === "assistant"
                            ? assistantFallback(message.status)
                            : "")}
                      </p>
                      {message.error_code && (
                        <code className="portal-message-error">
                          {message.error_code}
                        </code>
                      )}
                    </article>
                  ))}
                </div>
              </section>

              {detail.steps.length > 0 && (
                <section className="portal-replay-steps" aria-label="运行步骤">
                  <h3>运行步骤</h3>
                  <ol>
                    {detail.steps.map((step) => (
                      <li key={`${step.run_id}-${step.sequence_no}`}>
                        <div className="portal-step-head">
                          <span>{step.label}</span>
                          <time>{formatPortalTime(step.created_at_ms)}</time>
                        </div>
                        {step.content && <p>{step.content}</p>}
                        {step.error_code && <code>{step.error_code}</code>}
                      </li>
                    ))}
                  </ol>
                </section>
              )}
            </div>

            <footer className="portal-replay-actions">
              <button className="btn" type="button" onClick={onClose}>
                关闭
              </button>
              <button
                className="btn primary"
                type="button"
                disabled={busy || converted}
                onClick={() => void convertToTodo()}
              >
                {converted ? "已转为待办" : busy ? "正在创建…" : "转为待办"}
              </button>
            </footer>
          </>
        )}
      </section>
    </div>
  );
}
