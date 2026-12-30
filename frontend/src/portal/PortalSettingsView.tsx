import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Icon } from "../components/Icons";
import type {
  PortalPublication,
  PortalQuestionSummary,
  PortalSettings,
  SettingsFeature,
  WorkbenchClient,
} from "../workbench/client";
import { createIdempotencyKey } from "../workbench/ids";
import { PortalPublicationEditor } from "./PortalPublicationEditor";
import { PortalQuestionReplay } from "./PortalQuestionReplay";
import {
  formatPortalTime,
  portalBaseURL,
  portalErrorMessage,
  portalRunStatusLabel,
  visibilityLabel,
} from "./portalFormat";

interface PortalSettingsViewProps {
  client: WorkbenchClient;
  notify: (message: string) => void;
}

type PortalSection = "publications" | "questions";
type PortalEditorState =
  | { mode: "create" }
  | { mode: "edit"; publication: PortalPublication }
  | null;

const EMPTY_PAGE_CURSOR: string | null = null;

export function PortalSettingsView({
  client,
  notify,
}: PortalSettingsViewProps) {
  const [section, setSection] = useState<PortalSection>("publications");
  const [editor, setEditor] = useState<PortalEditorState>(null);
  const [publications, setPublications] = useState<PortalPublication[]>([]);
  const [publicationsCursor, setPublicationsCursor] = useState<string | null>(
    EMPTY_PAGE_CURSOR,
  );
  const [publicationsHasMore, setPublicationsHasMore] = useState(false);
  const [publicationsLoading, setPublicationsLoading] = useState(true);
  const [publicationsLoadingMore, setPublicationsLoadingMore] = useState(false);
  const [publicationsError, setPublicationsError] = useState<string | null>(null);
  const [openingPublicationId, setOpeningPublicationId] = useState<string | null>(null);

  const [serviceFeature, setServiceFeature] = useState<SettingsFeature | null>(null);
  const [serviceLoading, setServiceLoading] = useState(true);
  const [serviceError, setServiceError] = useState(false);
  const [settings, setSettings] = useState<PortalSettings | null>(null);
  const [settingsDraft, setSettingsDraft] = useState("");
  const [settingsLoading, setSettingsLoading] = useState(true);
  const [settingsSaving, setSettingsSaving] = useState(false);
  const [settingsError, setSettingsError] = useState<string | null>(null);

  const [questionFilter, setQuestionFilter] = useState("");
  const [questions, setQuestions] = useState<PortalQuestionSummary[]>([]);
  const [questionsCursor, setQuestionsCursor] = useState<string | null>(null);
  const [questionsHasMore, setQuestionsHasMore] = useState(false);
  const [questionsLoading, setQuestionsLoading] = useState(false);
  const [questionsLoadingMore, setQuestionsLoadingMore] = useState(false);
  const [questionsError, setQuestionsError] = useState<string | null>(null);
  const [selectedQuestionId, setSelectedQuestionId] = useState<string | null>(null);
  const questionRequest = useRef(0);

  const portalBase = portalBaseURL(serviceFeature?.endpoint);
  const serviceReady =
    !serviceLoading &&
    !serviceError &&
    Boolean(
      serviceFeature?.enabled &&
        serviceFeature.status === "running" &&
        portalBase,
    );

  const fetchPublications = useCallback(
    async (cursor?: string, append = false) => {
      if (append) {
        setPublicationsLoadingMore(true);
      } else {
        setPublicationsLoading(true);
      }
      setPublicationsError(null);
      try {
        const page = await client.listPortalPublications(
          cursor ? { cursor } : {},
        );
        setPublications((current) =>
          append ? [...current, ...page.items] : page.items,
        );
        setPublicationsCursor(page.next_cursor);
        setPublicationsHasMore(page.has_more);
      } catch (error) {
        setPublicationsError(portalErrorMessage(error));
      } finally {
        setPublicationsLoading(false);
        setPublicationsLoadingMore(false);
      }
    },
    [client],
  );

  const fetchService = useCallback(async () => {
    setServiceLoading(true);
    setServiceError(false);
    try {
      const snapshot = await client.settings();
      setServiceFeature(
        snapshot.features.find((feature) => feature.id === "local_service") ?? null,
      );
    } catch {
      setServiceFeature(null);
      setServiceError(true);
    } finally {
      setServiceLoading(false);
    }
  }, [client]);

  const fetchSettings = useCallback(async () => {
    setSettingsLoading(true);
    setSettingsError(null);
    try {
      const current = await client.portalSettings();
      setSettings(current);
      setSettingsDraft(current.portal_name);
    } catch (error) {
      setSettingsError(portalErrorMessage(error));
    } finally {
      setSettingsLoading(false);
    }
  }, [client]);

  const fetchQuestions = useCallback(
    async (publicationId: string, cursor?: string, append = false) => {
      const sequence = ++questionRequest.current;
      if (append) {
        setQuestionsLoadingMore(true);
      } else {
        setQuestions([]);
        setQuestionsCursor(null);
        setQuestionsHasMore(false);
        setQuestionsLoading(true);
      }
      setQuestionsError(null);
      try {
        const page = await client.listPortalQuestions({
          ...(publicationId ? { publication_id: publicationId } : {}),
          ...(cursor ? { cursor } : {}),
        });
        if (sequence !== questionRequest.current) {
          return;
        }
        setQuestions((current) =>
          append ? [...current, ...page.items] : page.items,
        );
        setQuestionsCursor(page.next_cursor);
        setQuestionsHasMore(page.has_more);
      } catch (error) {
        if (sequence === questionRequest.current) {
          setQuestionsError(portalErrorMessage(error));
        }
      } finally {
        if (sequence === questionRequest.current) {
          setQuestionsLoading(false);
          setQuestionsLoadingMore(false);
        }
      }
    },
    [client],
  );

  useEffect(() => {
    void Promise.resolve().then(() => fetchPublications());
    void Promise.resolve().then(fetchService);
    void Promise.resolve().then(fetchSettings);
  }, [fetchPublications, fetchService, fetchSettings]);

  useEffect(() => {
    if (section !== "questions") {
      return;
    }
    void Promise.resolve().then(() => fetchQuestions(questionFilter));
  }, [fetchQuestions, questionFilter, section]);

  const publicationOptions = useMemo(
    () => publications.map((item) => ({ id: item.id, name: item.portal_name })),
    [publications],
  );

  const openPublication = async (publication: PortalPublication) => {
    setOpeningPublicationId(publication.id);
    try {
      const fresh = await client.getPortalPublication({
        publication_id: publication.id,
      });
      setEditor({ mode: "edit", publication: fresh });
    } catch (error) {
      notify(portalErrorMessage(error));
      await fetchPublications();
    } finally {
      setOpeningPublicationId(null);
    }
  };

  const savePortalName = async () => {
    if (!settings) {
      return;
    }
    const name = settingsDraft.trim();
    if (!name) {
      setSettingsError("门户名称不能为空");
      return;
    }
    setSettingsSaving(true);
    setSettingsError(null);
    try {
      const updated = await client.updatePortalSettings(
        { portal_name: name, expected_revision: settings.revision },
        { idempotencyKey: createIdempotencyKey() },
      );
      setSettings(updated);
      setSettingsDraft(updated.portal_name);
      notify("门户名称已保存");
    } catch (error) {
      setSettingsError(portalErrorMessage(error));
    } finally {
      setSettingsSaving(false);
    }
  };

  const copyPortalBase = async () => {
    if (!portalBase || !serviceReady) {
      return;
    }
    try {
      await client.copyText(`${portalBase}/portal/`);
      notify("已复制门户地址");
    } catch (error) {
      notify(portalErrorMessage(error));
    }
  };

  const copyPublicationLink = async (publication: PortalPublication) => {
    if (!portalBase || !serviceReady) {
      notify("请先在「常规」中开启本地服务");
      return;
    }
    try {
      await client.copyText(`${portalBase}/portal/${publication.slug}/`);
      notify("已复制 Portal 链接");
    } catch (error) {
      notify(portalErrorMessage(error));
    }
  };

  const finishEditor = useCallback(async () => {
    setEditor(null);
    await Promise.all([fetchPublications(), fetchService()]);
  }, [fetchPublications, fetchService]);

  if (editor) {
    return (
      <PortalPublicationEditor
        key={editor.mode === "edit" ? editor.publication.id : "new"}
        client={client}
        publication={editor.mode === "edit" ? editor.publication : null}
        notify={notify}
        onCancel={() => setEditor(null)}
        onDone={finishEditor}
      />
    );
  }

  return (
    <section className="view-page settings-view portal-page" aria-labelledby="portal-view-title">
      <header className="view-header">
        <p className="view-eyebrow">设置</p>
        <h1 id="portal-view-title">Portal</h1>
        <p className="view-description">管理门户发布与外部提问。</p>
      </header>

      <section className="settings-panel portal-global-card" aria-label="门户设置">
        <div className="portal-global-copy">
          <h2>门户名称</h2>
          <p>显示在门户首页标题和浏览器标题中。</p>
        </div>
        <form
          className="portal-global-form"
          onSubmit={(event) => {
            event.preventDefault();
            void savePortalName();
          }}
        >
          <input
            className="portal-input"
            aria-label="门户名称"
            value={settingsDraft}
            maxLength={120}
            disabled={settingsLoading || settingsSaving || !settings}
            placeholder={settingsLoading ? "正在读取…" : "输入门户名称"}
            onChange={(event) => setSettingsDraft(event.target.value)}
          />
          <button
            className="btn primary"
            type="submit"
            disabled={
              settingsLoading ||
              settingsSaving ||
              !settings ||
              !settingsDraft.trim() ||
              settingsDraft.trim() === settings.portal_name
            }
          >
            {settingsSaving ? "正在保存…" : "保存"}
          </button>
        </form>
        {settingsError && (
          <div className="portal-inline-error" role="alert">
            <span>{settingsError}</span>
            {!settings && (
              <button className="btn" type="button" onClick={() => void fetchSettings()}>
                重试
              </button>
            )}
          </div>
        )}
      </section>

      <div className={`portal-service-status${serviceReady ? " is-ready" : " is-off"}`} role="status">
        <Icon name="link" size={14} />
        <span>
          {serviceLoading
            ? "正在读取本地服务状态…"
            : serviceError
              ? "无法读取本地服务状态"
              : serviceReady
                ? `本地服务已开启 · ${portalBase}/portal/`
                : "本地服务已关闭，外部访客无法访问。请到「常规」开启。"}
        </span>
        {serviceReady && (
          <button
            className="portal-service-copy"
            type="button"
            aria-label="复制门户地址"
            title="复制门户地址"
            onClick={() => void copyPortalBase()}
          >
            <Icon name="copy" size={13} />
          </button>
        )}
      </div>

      <div className="portal-tabs" role="tablist" aria-label="Portal 管理">
        <button
          className={`portal-tab${section === "publications" ? " is-current" : ""}`}
          type="button"
          role="tab"
          aria-selected={section === "publications"}
          onClick={() => setSection("publications")}
        >
          发布记录
        </button>
        <button
          className={`portal-tab${section === "questions" ? " is-current" : ""}`}
          type="button"
          role="tab"
          aria-selected={section === "questions"}
          onClick={() => setSection("questions")}
        >
          外部提问
        </button>
      </div>

      {section === "publications" ? (
        <section className="portal-section" aria-label="发布记录">
          <div className="portal-section-toolbar">
            <div>
              <h2>发布记录</h2>
              <p>发布 Agent 后，访客可以通过专属路径直接提问。</p>
            </div>
            <button
              className="btn primary"
              type="button"
              onClick={() => setEditor({ mode: "create" })}
            >
              <Icon name="plus" size={13} />
              <span>发布 Agent</span>
            </button>
          </div>

          {publicationsLoading && publications.length === 0 ? (
            <div className="settings-panel settings-panel-message">正在读取发布记录…</div>
          ) : publicationsError && publications.length === 0 ? (
            <div className="settings-panel settings-panel-message" role="alert">
              <span>{publicationsError}</span>
              <button className="btn" type="button" onClick={() => void fetchPublications()}>
                重试
              </button>
            </div>
          ) : publications.length === 0 ? (
            <div className="portal-empty-state">
              <Icon name="link" size={22} />
              <h2>还没有发布 Agent</h2>
              <p>先发布一个 Agent，再把 Portal 链接发给需要提问的人。</p>
              <button
                className="btn primary"
                type="button"
                onClick={() => setEditor({ mode: "create" })}
              >
                <Icon name="plus" size={13} />
                <span>发布 Agent</span>
              </button>
            </div>
          ) : (
            <div className="portal-publication-list">
              {publications.map((publication) => (
                <article className="portal-publication-row" key={publication.id}>
                  <button
                    className="portal-publication-main"
                    type="button"
                    disabled={openingPublicationId === publication.id}
                    onClick={() => void openPublication(publication)}
                  >
                    <span className="portal-publication-title-row">
                      <strong>{publication.portal_name}</strong>
                      <span className={`portal-chip is-${publication.visibility}`}>
                        {visibilityLabel(publication.visibility)}
                      </span>
                    </span>
                    <span className="portal-publication-path">
                      /portal/{publication.slug}/
                    </span>
                    {publication.portal_desc && (
                      <span className="portal-publication-desc">
                        {publication.portal_desc}
                      </span>
                    )}
                  </button>
                  <div className="portal-publication-actions">
                    <button
                      className="portal-icon-button"
                      type="button"
                      aria-label={`复制 ${publication.portal_name} 链接`}
                      title={serviceReady ? "复制链接" : "先开启本地服务"}
                      disabled={!serviceReady}
                      onClick={() => void copyPublicationLink(publication)}
                    >
                      <Icon name="copy" size={14} />
                    </button>
                    <button
                      className="btn"
                      type="button"
                      disabled={openingPublicationId === publication.id}
                      onClick={() => void openPublication(publication)}
                    >
                      编辑
                    </button>
                  </div>
                </article>
              ))}
              {publicationsError && (
                <div className="portal-inline-error" role="alert">
                  <span>{publicationsError}</span>
                  <button className="btn" type="button" onClick={() => void fetchPublications()}>
                    重试
                  </button>
                </div>
              )}
              {publicationsHasMore && (
                <button
                  className="btn portal-load-more"
                  type="button"
                  disabled={publicationsLoadingMore}
                  onClick={() =>
                    void fetchPublications(publicationsCursor ?? undefined, true)
                  }
                >
                  {publicationsLoadingMore ? "正在加载…" : "加载更多"}
                </button>
              )}
            </div>
          )}
        </section>
      ) : (
        <section className="portal-section" aria-label="外部提问">
          <div className="portal-section-toolbar">
            <div>
              <h2>外部提问</h2>
              <p>查看访客在 Portal 中提出的问题与运行结果。</p>
            </div>
            <div className="portal-question-tools">
              <label className="portal-select-label" htmlFor="portal-question-filter">
                发布项
              </label>
              <select
                id="portal-question-filter"
                className="portal-select"
                value={questionFilter}
                onChange={(event) => setQuestionFilter(event.target.value)}
              >
                <option value="">全部发布项</option>
                {publicationOptions.map((item) => (
                  <option key={item.id} value={item.id}>
                    {item.name}
                  </option>
                ))}
              </select>
              <button
                className="btn"
                type="button"
                disabled={questionsLoading}
                onClick={() => void fetchQuestions(questionFilter)}
              >
                <Icon name="refresh" size={13} />
                <span>刷新</span>
              </button>
            </div>
          </div>

          {questionsLoading && questions.length === 0 ? (
            <div className="settings-panel settings-panel-message">正在读取外部提问…</div>
          ) : questionsError && questions.length === 0 ? (
            <div className="settings-panel settings-panel-message" role="alert">
              <span>{questionsError}</span>
              <button
                className="btn"
                type="button"
                onClick={() => void fetchQuestions(questionFilter)}
              >
                重试
              </button>
            </div>
          ) : questions.length === 0 ? (
            <div className="portal-empty-state">
              <Icon name="conversation" size={22} />
              <h2>还没有外部提问</h2>
              <p>开启本地服务并发出 Portal 链接后，访客提问会出现在这里。</p>
            </div>
          ) : (
            <div className="portal-question-list">
              {questions.map((question) => (
                <button
                  className="portal-question-row"
                  type="button"
                  key={question.id}
                  onClick={() => setSelectedQuestionId(question.id)}
                >
                  <span className="portal-question-main">
                    <strong>{question.question}</strong>
                    <span className="portal-question-sub">
                      {question.agent_name}
                      {question.question_count > 1
                        ? ` · ${question.question_count} 个提问`
                        : ""}
                    </span>
                  </span>
                  <span className="portal-question-meta">
                    <span className={`portal-chip is-${question.status}`}>
                      {portalRunStatusLabel(question.status)}
                    </span>
                    <span>{question.visitor_ip ?? "未知 IP"}</span>
                    <time>{formatPortalTime(question.asked_at_ms)}</time>
                  </span>
                </button>
              ))}
              {questionsError && (
                <div className="portal-inline-error" role="alert">
                  <span>{questionsError}</span>
                  <button
                    className="btn"
                    type="button"
                    onClick={() => void fetchQuestions(questionFilter)}
                  >
                    重试
                  </button>
                </div>
              )}
              {questionsHasMore && (
                <button
                  className="btn portal-load-more"
                  type="button"
                  disabled={questionsLoadingMore}
                  onClick={() =>
                    void fetchQuestions(
                      questionFilter,
                      questionsCursor ?? undefined,
                      true,
                    )
                  }
                >
                  {questionsLoadingMore ? "正在加载…" : "加载更多"}
                </button>
              )}
            </div>
          )}
        </section>
      )}

      {selectedQuestionId && (
        <PortalQuestionReplay
          key={selectedQuestionId}
          client={client}
          questionId={selectedQuestionId}
          notify={notify}
          onClose={() => setSelectedQuestionId(null)}
        />
      )}
    </section>
  );
}
