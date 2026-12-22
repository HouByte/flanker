import { useState, type FormEvent } from "react";
import { Icon } from "../components/Icons";
import {
  isWorkbenchError,
  toastMessageForError,
} from "../workbench/errors";
import {
  activityChangedFields,
  activityDescription,
  activityKindLabel,
} from "./todoPresentation";
import type { TodoController } from "./useTodoController";

interface TodoTimelineProps {
  controller: TodoController;
  userName?: string;
}

const FIELD_LABELS: Record<string, string> = {
  title: "标题",
  note: "备注",
  next_action: "下一步",
  acceptance_criteria: "验收条件",
  status: "状态",
  priority: "优先级",
  due: "到期",
  remind_at: "提醒",
  tags: "标签",
  links: "关联",
};

function timelineError(error: unknown): string {
  if (isWorkbenchError(error)) {
    return toastMessageForError(error);
  }
  if (error instanceof Error && error.message) {
    return error.message;
  }
  return "评论提交失败，请重试";
}

export function TodoTimeline({ controller, userName }: TodoTimelineProps) {
  const [comment, setComment] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (submitting) {
      return;
    }
    const body = comment.trim();
    if (!body) {
      setError("请输入评论内容");
      return;
    }
    setSubmitting(true);
    setError(null);
    try {
      await controller.addComment(body);
      setComment("");
    } catch (caught) {
      setError(timelineError(caught));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <section className="todo-inspector-section" aria-labelledby="todo-timeline-title">
      <div className="todo-section-heading">
        <h3 id="todo-timeline-title">动态时间线</h3>
        <span className="todo-section-count">{controller.activities.length} 条</span>
      </div>

      {controller.activitiesLoading && controller.activities.length === 0 && (
        <p className="todo-muted-copy">正在加载动态…</p>
      )}
      {controller.activitiesError && (
        <div className="todo-inline-alert" role="alert">
          <span>{controller.activitiesError}</span>
          <button
            className="todo-text-button"
            type="button"
            onClick={() => void controller.reloadActivities()}
          >
            重试
          </button>
        </div>
      )}
      {!controller.activitiesLoading &&
        !controller.activitiesError &&
        controller.activities.length === 0 && (
          <p className="todo-muted-copy">暂无动态</p>
        )}

      {controller.activities.length > 0 && (
        <ol className="todo-timeline">
          {controller.activities.map((activity) => {
            const changedFields = activityChangedFields(activity);
            const hasComment = activity.kind === "comment" && activity.body;
            return (
              <li className="todo-timeline-item" key={activity.id}>
                <span className="todo-timeline-dot" aria-hidden="true" />
                <div className="todo-timeline-copy">
                  <p className="todo-timeline-meta">
                    {activityDescription(
                      activity,
                      userName,
                      controller.timeZone,
                      controller.nowMs,
                    )}
                  </p>
                  {hasComment && (
                    <p className="todo-timeline-comment">{activity.body}</p>
                  )}
                  {!hasComment && changedFields.length > 0 && (
                    <p className="todo-timeline-detail">
                      变更：{changedFields.map((field) => FIELD_LABELS[field] ?? field).join("、")}
                    </p>
                  )}
                  {!hasComment && changedFields.length === 0 && activity.kind !== "created" && (
                    <p className="todo-timeline-detail">{activityKindLabel(activity.kind)}</p>
                  )}
                </div>
              </li>
            );
          })}
        </ol>
      )}

      <form className="todo-comment-form" onSubmit={submit}>
        <label className="sr-only" htmlFor="todo-comment-input">
          添加评论
        </label>
        <textarea
          id="todo-comment-input"
          rows={2}
          value={comment}
          placeholder="写一条评论，记录进展或补充上下文…"
          onChange={(event) => {
            setComment(event.target.value);
            if (error) {
              setError(null);
            }
          }}
        />
        <div className="todo-comment-actions">
          {error && (
            <span className="todo-inline-error" role="alert">
              {error}
            </span>
          )}
          <button
            className="todo-button todo-button-primary"
            type="submit"
            disabled={submitting || comment.trim() === ""}
          >
            <Icon name="plus" size={13} />
            {submitting ? "提交中…" : "添加评论"}
          </button>
        </div>
      </form>
    </section>
  );
}
