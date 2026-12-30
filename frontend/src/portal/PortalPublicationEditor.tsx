import { useCallback, useEffect, useMemo, useState } from "react";
import type { FormEvent } from "react";
import { Icon } from "../components/Icons";
import type {
  ModelSettingsSnapshot,
  PortalPublication,
  PortalQuickLink,
  PortalReasoningEffort,
  PortalVisibility,
  WorkbenchClient,
} from "../workbench/client";
import { createIdempotencyKey } from "../workbench/ids";
import { portalErrorMessage, visibilityLabel } from "./portalFormat";

interface PortalPublicationEditorProps {
  client: WorkbenchClient;
  publication: PortalPublication | null;
  notify: (message: string) => void;
  onCancel: () => void;
  onDone: () => void | Promise<void>;
}

const MAX_PROMPT_LINES = 21;
const MAX_QUICK_LINKS = 20;

function promptLineCount(prompt: string): number {
  if (!prompt) {
    return 0;
  }
  return prompt.replace(/\r\n?/g, "\n").split("\n").length;
}

function validSlug(slug: string): boolean {
  return /^[a-z0-9][a-z0-9-]*$/.test(slug) && slug.length <= 64;
}

export function PortalPublicationEditor({
  client,
  publication,
  notify,
  onCancel,
  onDone,
}: PortalPublicationEditorProps) {
  const editing = publication !== null;
  const initialKnowledgeDirs = publication?.knowledge_dirs ?? [];
  const [portalName, setPortalName] = useState(publication?.portal_name ?? "");
  const [portalDesc, setPortalDesc] = useState(publication?.portal_desc ?? "");
  const [slug, setSlug] = useState(publication?.slug ?? "");
  const [visibility, setVisibility] = useState<PortalVisibility>(
    publication?.visibility ?? "open",
  );
  const [modelBindingId, setModelBindingId] = useState(
    publication?.model_binding_id ?? "",
  );
  const [reasoningEffort, setReasoningEffort] = useState<PortalReasoningEffort>(
    publication?.reasoning_effort ?? "medium",
  );
  const [projectDir, setProjectDir] = useState(initialKnowledgeDirs[0] ?? "");
  const [quickLinks, setQuickLinks] = useState<PortalQuickLink[]>(() =>
    (publication?.quick_links ?? []).map((item) => ({ ...item })),
  );
  const [prompt, setPrompt] = useState(publication?.prompt ?? "");
  const [models, setModels] = useState<ModelSettingsSnapshot | null>(null);
  const [modelsLoading, setModelsLoading] = useState(true);
  const [modelsError, setModelsError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);
  const [confirmDelete, setConfirmDelete] = useState(false);

  const loadModels = useCallback(async () => {
    setModelsLoading(true);
    setModelsError(null);
    try {
      setModels(await client.modelSettings());
    } catch (error) {
      setModelsError(portalErrorMessage(error));
    } finally {
      setModelsLoading(false);
    }
  }, [client]);

  useEffect(() => {
    void Promise.resolve().then(loadModels);
  }, [loadModels]);

  const modelChoices = useMemo(() => {
    if (!models) {
      return [];
    }
    const connections = new Map(
      models.connections.map((connection) => [connection.id, connection]),
    );
    return models.bindings
      .filter((binding) => {
        const connection = connections.get(binding.connection_id);
        return Boolean(
          connection?.enabled &&
            binding.verify_status === "verified" &&
            binding.supports_tools,
        );
      })
      .map((binding) => {
        const connection = connections.get(binding.connection_id);
        return {
          id: binding.id,
          label: `${connection?.name ?? "未知连接"} · ${binding.display_name}`,
        };
      });
  }, [models]);

  const selectedBinding = models?.bindings.find(
    (binding) => binding.id === modelBindingId,
  );
  const selectedConnection = selectedBinding
    ? models?.connections.find((item) => item.id === selectedBinding.connection_id)
    : null;
  const selectedUnavailable =
    modelBindingId !== "" &&
    !modelChoices.some((choice) => choice.id === modelBindingId);
  const lines = promptLineCount(prompt);
  const showMultipleDirsHint =
    editing &&
    initialKnowledgeDirs.length > 1 &&
    projectDir.trim() === initialKnowledgeDirs[0];

  const chooseDirectory = async () => {
    if (!client.selectDirectory) {
      return;
    }
    try {
      const selected = await client.selectDirectory("选择项目目录");
      if (selected) {
        setProjectDir(selected);
      }
    } catch (error) {
      notify(portalErrorMessage(error));
    }
  };

  const updateQuickLink = (
    index: number,
    field: keyof PortalQuickLink,
    value: string,
  ) => {
    setQuickLinks((current) =>
      current.map((item, itemIndex) =>
        itemIndex === index ? { ...item, [field]: value } : item,
      ),
    );
  };

  const normalizedQuickLinks = (): PortalQuickLink[] | null => {
    const result: PortalQuickLink[] = [];
    for (const item of quickLinks) {
      const name = item.name.trim();
      const url = item.url.trim();
      if (!name && !url) {
        continue;
      }
      if (!name || !url) {
        setActionError("快捷链接需要同时填写名称和地址");
        return null;
      }
      result.push({ name, url });
    }
    return result;
  };

  const knowledgeDirsForSubmit = (): string[] => {
    const dir = projectDir.trim();
    if (showMultipleDirsHint) {
      return [...initialKnowledgeDirs];
    }
    return dir ? [dir] : [];
  };

  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setActionError(null);
    const name = portalName.trim();
    const desc = portalDesc.trim();
    const promptValue = prompt;
    if (!name) {
      setActionError("请填写 Agent 名称");
      return;
    }
    if (!editing && !validSlug(slug.trim())) {
      setActionError("路径只能使用小写字母、数字和连字符");
      return;
    }
    if (!modelBindingId) {
      setActionError("请选择模型");
      return;
    }
    if (lines > MAX_PROMPT_LINES) {
      setActionError("规则提示词不能超过 21 行");
      return;
    }
    const links = normalizedQuickLinks();
    if (!links) {
      return;
    }
    const knowledgeDirs = knowledgeDirsForSubmit();
    setBusy(true);
    try {
      if (publication) {
        const updated = await client.updatePortalPublication(
          {
            publication_id: publication.id,
            expected_revision: publication.revision,
            portal_name: name,
            portal_desc: desc,
            prompt: promptValue,
            visibility,
            model_binding_id: modelBindingId,
            reasoning_effort: reasoningEffort,
            knowledge_dirs: knowledgeDirs,
            quick_links: links,
          },
          { idempotencyKey: createIdempotencyKey() },
        );
        notify("发布项已保存");
        await onDone();
        return updated;
      }
      const created = await client.createPortalPublication(
        {
          portal_name: name,
          portal_desc: desc,
          slug: slug.trim(),
          prompt: promptValue,
          visibility,
          model_binding_id: modelBindingId,
          reasoning_effort: reasoningEffort,
          knowledge_dirs: knowledgeDirs,
          quick_links: links,
        },
        { idempotencyKey: createIdempotencyKey() },
      );
      notify("Portal 已发布");
      await onDone();
      return created;
    } catch (error) {
      const message = portalErrorMessage(error);
      setActionError(message);
      notify(message);
      return null;
    } finally {
      setBusy(false);
    }
  };

  const remove = async () => {
    if (!publication) {
      return;
    }
    setBusy(true);
    setActionError(null);
    try {
      await client.deletePortalPublication(
        {
          publication_id: publication.id,
          expected_revision: publication.revision,
        },
        { idempotencyKey: createIdempotencyKey() },
      );
      notify("已删除发布，历史外部提问保留");
      await onDone();
    } catch (error) {
      const message = portalErrorMessage(error);
      setActionError(message);
      notify(message);
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="view-page settings-view portal-page" aria-labelledby="portal-editor-title">
      <header className="portal-editor-header">
        <button className="portal-back-button" type="button" onClick={onCancel}>
          <Icon name="arrow-left" size={14} />
          <span>返回发布记录</span>
        </button>
        <p className="view-eyebrow">Portal</p>
        <h1 id="portal-editor-title">{editing ? "编辑 Portal Agent" : "发布 Portal Agent"}</h1>
      </header>

      <form className="portal-editor-form" onSubmit={(event) => void submit(event)}>
        <fieldset className="portal-fieldset" disabled={busy}>
          <section className="settings-panel portal-form-section">
            <h2>基础信息</h2>
            <div className="portal-form-grid">
              <div className="portal-field">
                <label htmlFor="portal-publication-name">Agent 名称</label>
                <input
                  id="portal-publication-name"
                  className="portal-input"
                  value={portalName}
                  maxLength={120}
                  onChange={(event) => setPortalName(event.target.value)}
                />
              </div>
              <div className="portal-field">
                <label htmlFor="portal-publication-slug">路径</label>
                <div className="portal-slug-input">
                  <span>/portal/</span>
                  <input
                    id="portal-publication-slug"
                    className="portal-input"
                    value={slug}
                    readOnly={editing}
                    maxLength={64}
                    onChange={(event) => setSlug(event.target.value)}
                  />
                  <span>/</span>
                </div>
                {editing && <p className="portal-field-hint">路径创建后不可修改</p>}
              </div>
            </div>
            <div className="portal-field">
              <label htmlFor="portal-publication-desc">门户描述</label>
              <textarea
                id="portal-publication-desc"
                className="portal-textarea"
                rows={2}
                maxLength={1000}
                value={portalDesc}
                onChange={(event) => setPortalDesc(event.target.value)}
              />
            </div>
            <div className="portal-form-grid portal-form-grid-three">
              <div className="portal-field">
                <label htmlFor="portal-publication-visibility">可见范围</label>
                <select
                  id="portal-publication-visibility"
                  className="portal-select"
                  value={visibility}
                  onChange={(event) => setVisibility(event.target.value as PortalVisibility)}
                >
                  <option value="open">{visibilityLabel("open")}</option>
                  <option value="local">{visibilityLabel("local")}</option>
                </select>
              </div>
              <div className="portal-field">
                <label htmlFor="portal-publication-model">模型</label>
                <select
                  id="portal-publication-model"
                  className="portal-select"
                  value={modelBindingId}
                  disabled={modelsLoading || busy}
                  onChange={(event) => setModelBindingId(event.target.value)}
                >
                  <option value="">请选择模型</option>
                  {selectedUnavailable && (
                    <option value={modelBindingId}>
                      {selectedConnection?.name
                        ? `${selectedConnection.name} · ${selectedBinding?.display_name ?? modelBindingId}（当前不可用）`
                        : `当前模型（不可用）`}
                    </option>
                  )}
                  {modelChoices.map((choice) => (
                    <option key={choice.id} value={choice.id}>
                      {choice.label}
                    </option>
                  ))}
                </select>
                {modelsLoading && <p className="portal-field-hint">正在读取模型…</p>}
                {modelsError && (
                  <p className="portal-field-error" role="alert">
                    {modelsError}
                    <button className="portal-inline-button" type="button" onClick={() => void loadModels()}>
                      重试
                    </button>
                  </p>
                )}
                {!modelsLoading && !modelsError && modelChoices.length === 0 && (
                  <p className="portal-field-hint">请先在模型设置中准备已验证且支持工具调用的模型。</p>
                )}
              </div>
              <div className="portal-field">
                <label htmlFor="portal-publication-effort">思考等级</label>
                <select
                  id="portal-publication-effort"
                  className="portal-select"
                  value={reasoningEffort}
                  onChange={(event) =>
                    setReasoningEffort(event.target.value as PortalReasoningEffort)
                  }
                >
                  <option value="low">低</option>
                  <option value="medium">中</option>
                  <option value="high">高</option>
                </select>
              </div>
            </div>
          </section>

          <section className="settings-panel portal-form-section">
            <div className="portal-section-heading">
              <h2>项目目录</h2>
              <span>留空则不读取本地文件</span>
            </div>
            <div className="portal-directory-row">
              <input
                id="portal-publication-directory"
                className="portal-input"
                aria-label="项目目录"
                value={projectDir}
                placeholder="选择一个项目目录"
                onChange={(event) => setProjectDir(event.target.value)}
              />
              {client.selectDirectory && (
                <button
                  className="btn"
                  type="button"
                  onClick={() => void chooseDirectory()}
                >
                  <Icon name="folder" size={14} />
                  <span>选择目录</span>
                </button>
              )}
            </div>
            {showMultipleDirsHint && (
              <p className="portal-field-hint">当前发布项保存了多个目录；门户运行时只使用第一个目录。</p>
            )}
          </section>

          <section className="settings-panel portal-form-section">
            <div className="portal-section-heading">
              <h2>快捷链接</h2>
              <span>显示在访客对话页侧栏</span>
            </div>
            <div className="portal-quick-links">
              {quickLinks.length === 0 && (
                <p className="portal-empty-inline">尚未添加快捷链接。</p>
              )}
              {quickLinks.map((item, index) => (
                <div className="portal-quick-link-row" key={index}>
                  <input
                    className="portal-input"
                    aria-label={`快捷链接名称 ${index + 1}`}
                    placeholder="名称"
                    value={item.name}
                    maxLength={80}
                    onChange={(event) => updateQuickLink(index, "name", event.target.value)}
                  />
                  <input
                    className="portal-input"
                    aria-label={`快捷链接地址 ${index + 1}`}
                    placeholder="https://"
                    value={item.url}
                    maxLength={2048}
                    onChange={(event) => updateQuickLink(index, "url", event.target.value)}
                  />
                  <button
                    className="portal-icon-button"
                    type="button"
                    aria-label={`移除快捷链接 ${index + 1}`}
                    onClick={() =>
                      setQuickLinks((current) =>
                        current.filter((_, itemIndex) => itemIndex !== index),
                      )
                    }
                  >
                    <Icon name="trash" size={14} />
                  </button>
                </div>
              ))}
            </div>
            <button
              className="btn portal-add-link"
              type="button"
              disabled={quickLinks.length >= MAX_QUICK_LINKS}
              onClick={() => setQuickLinks((current) => [...current, { name: "", url: "" }])}
            >
              <Icon name="plus" size={13} />
              <span>添加链接</span>
            </button>
          </section>

          <section className="settings-panel portal-form-section">
            <div className="portal-section-heading">
              <h2>规则提示词（可选）</h2>
              <span className={lines > MAX_PROMPT_LINES ? "is-over" : undefined}>
                {lines} / {MAX_PROMPT_LINES} 行
              </span>
            </div>
            <p className="portal-field-hint">
              留空时使用系统内置规则；填写后与内置规则合并，冲突时以这里为准。
            </p>
            <textarea
              id="portal-publication-prompt"
              className="portal-textarea portal-prompt"
              aria-label="规则提示词"
              rows={10}
              value={prompt}
              placeholder="例如：回答用中文，先给结论。"
              onChange={(event) => setPrompt(event.target.value)}
            />
          </section>
        </fieldset>

        {actionError && (
          <p className="portal-action-error" role="alert">
            {actionError}
          </p>
        )}

        {confirmDelete && publication && (
          <section className="portal-delete-confirm" role="alert">
            <div>
              <strong>删除发布</strong>
              <p>删除后 /portal/{publication.slug}/ 不再可访问，外部提问记录保留。</p>
            </div>
            <div className="portal-delete-actions">
              <button className="btn" type="button" disabled={busy} onClick={() => setConfirmDelete(false)}>
                取消
              </button>
              <button className="btn danger" type="button" disabled={busy} onClick={() => void remove()}>
                确认删除
              </button>
            </div>
          </section>
        )}

        <footer className="portal-editor-actions">
          {editing && !confirmDelete && (
            <button
              className="btn danger portal-delete-trigger"
              type="button"
              disabled={busy}
              onClick={() => setConfirmDelete(true)}
            >
              <Icon name="trash" size={14} />
              <span>删除发布</span>
            </button>
          )}
          <span className="portal-actions-spacer" />
          <button className="btn" type="button" disabled={busy} onClick={onCancel}>
            取消
          </button>
          <button
            className="btn primary"
            type="submit"
            disabled={
              busy ||
              modelsLoading ||
              Boolean(modelsError) ||
              (modelChoices.length === 0 && !modelBindingId) ||
              lines > MAX_PROMPT_LINES
            }
          >
            {busy ? "正在保存…" : editing ? "保存" : "发布"}
          </button>
        </footer>
      </form>
    </section>
  );
}
