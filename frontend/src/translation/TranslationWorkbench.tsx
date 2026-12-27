import { useCallback, useEffect, useRef, useState } from "react";
import { Icon } from "../components/Icons";
import type {
  AgentRun,
  ConnectionState,
  TranslationSegmentResult,
  WorkbenchClient,
} from "../workbench/client";
import { isWorkbenchError } from "../workbench/errors";
import { createIdempotencyKey } from "../workbench/ids";

const MAX_TEXT_LENGTH = 4000;

interface LanguageOption {
  code: string;
  label: string;
}

const LANGUAGES: LanguageOption[] = [
  { code: "en", label: "English" },
  { code: "zh-Hans", label: "简体中文" },
  { code: "ja", label: "日本語" },
];

const SOURCE_LANGUAGES: LanguageOption[] = [
  { code: "auto", label: "自动检测" },
  ...LANGUAGES,
];

type Outcome =
  | {
      kind: "lexicon";
      term: string;
      translation: string;
      note?: string;
    }
  | {
      kind: "agent";
      segments: TranslationSegmentResult[];
    };

type Phase = "idle" | "loading" | "success" | "error";

interface FailureState {
  message: string;
  needsModelSetup: boolean;
  forceAgent: boolean;
}

interface TranslationWorkbenchProps {
  client: WorkbenchClient;
  connection: ConnectionState;
  notify: (message: string) => void;
  onOpenModelSettings?: () => void;
}

function isTerminalRun(run: AgentRun): boolean {
  return run.status === "succeeded" || run.status === "failed" || run.status === "canceled";
}

function isSingleTerm(text: string): boolean {
  if (/\s/.test(text)) {
    return false;
  }
  // Chinese has no word spaces: only a short run of Han characters is a term,
  // anything with punctuation or more characters is treated as a sentence.
  if (/[\u3040-\u30ff\u4e00-\u9fff]/.test(text)) {
    return /^[\u4e00-\u9fff]{1,6}$/.test(text);
  }
  return true;
}

function detectLanguage(text: string): string | null {
  if (/[\u3040-\u30ff]/.test(text)) {
    return "ja";
  }
  if (/[\u4e00-\u9fff]/.test(text)) {
    return "zh-Hans";
  }
  if (/[A-Za-z]/.test(text)) {
    return "en";
  }
  return null;
}

function oppositeLanguage(language: string): string {
  return language === "zh-Hans" ? "en" : "zh-Hans";
}

// The typed text decides the direction when the selected source cannot express
// it: a Chinese term entered under English → 简体中文 translates 简体中文 → English.
function resolveLanguagePair(
  text: string,
  sourceLang: string,
  targetLang: string,
): { sourceLang: string; targetLang: string } {
  const detected = detectLanguage(text);
  if (!detected) {
    return { sourceLang, targetLang };
  }
  if (sourceLang === "auto") {
    if (detected === targetLang) {
      return { sourceLang: detected, targetLang: oppositeLanguage(detected) };
    }
    return { sourceLang: detected, targetLang };
  }
  if (detected !== sourceLang) {
    return { sourceLang: detected, targetLang: sourceLang };
  }
  return { sourceLang, targetLang };
}

function isAgentRunEvent(batch: { aggregate_type: string; aggregate_id: string }, runId: string): boolean {
  return batch.aggregate_type === "agent_run" && batch.aggregate_id === runId;
}

function failureForCode(code: string | null | undefined, forceAgent: boolean): FailureState {
  switch (code) {
    case "agent_model_unconfigured":
      return { message: "还没有可用的模型，请先配置并验证模型。", needsModelSetup: true, forceAgent };
    case "agent_model_not_verified":
      return { message: "当前模型还没有通过验证，请先完成模型验证。", needsModelSetup: true, forceAgent };
    case "agent_model_connection_disabled":
      return { message: "模型连接已停用，请先启用。", needsModelSetup: true, forceAgent };
    case "agent_model_credential_missing":
      return { message: "模型凭据缺失，请重新填写 API Key。", needsModelSetup: true, forceAgent };
    case "agent_model_tools_unsupported":
      return { message: "当前模型不支持工具调用，请换一个已验证的模型。", needsModelSetup: true, forceAgent };
    case "agent_model_failed":
      return { message: "模型调用失败，请检查模型配置或稍后重试。", needsModelSetup: false, forceAgent };
    case "agent_output_invalid":
      return { message: "模型返回的结果无法使用，请重试。", needsModelSetup: false, forceAgent };
    case "agent_timeout":
      return { message: "翻译超时，请重试。", needsModelSetup: false, forceAgent };
    case "permission_denied":
      return { message: "当前账户没有运行翻译的权限。", needsModelSetup: false, forceAgent };
    case "validation_failed":
      return { message: "输入内容不符合要求，请检查后重试。", needsModelSetup: false, forceAgent };
    case "unauthenticated":
      return { message: "登录状态已失效，请重新连接本地核心。", needsModelSetup: false, forceAgent };
    case "bridge_unavailable":
      return { message: "无法连接本地核心，请稍后重试。", needsModelSetup: false, forceAgent };
    default:
      return { message: "翻译失败，请稍后重试。", needsModelSetup: false, forceAgent };
  }
}

export function TranslationWorkbench({
  client,
  notify,
  onOpenModelSettings,
}: TranslationWorkbenchProps) {
  const [text, setText] = useState("");
  const [sourceLang, setSourceLang] = useState("en");
  const [targetLang, setTargetLang] = useState("zh-Hans");
  const [showPhonetic, setShowPhonetic] = useState(true);
  const [phase, setPhase] = useState<Phase>("idle");
  const [outcome, setOutcome] = useState<Outcome | null>(null);
  const [failure, setFailure] = useState<FailureState | null>(null);
  const [speaking, setSpeaking] = useState(false);

  const textareaRef = useRef<HTMLTextAreaElement>(null);
  const requestTokenRef = useRef(0);
  const stopWaitingRef = useRef<(() => void) | null>(null);

  useEffect(
    () => () => {
      requestTokenRef.current += 1;
      stopWaitingRef.current?.();
      stopWaitingRef.current = null;
      if (typeof window !== "undefined" && "speechSynthesis" in window) {
        window.speechSynthesis.cancel();
      }
    },
    [],
  );

  const invalidate = useCallback(() => {
    requestTokenRef.current += 1;
    stopWaitingRef.current?.();
    stopWaitingRef.current = null;
    setPhase("idle");
    setOutcome(null);
    setFailure(null);
  }, []);

  const handleTextChange = useCallback(
    (next: string) => {
      setText(next);
      invalidate();
    },
    [invalidate],
  );

  const waitForRun = useCallback(
    (initial: AgentRun, token: number): Promise<AgentRun | null> =>
      new Promise((resolve) => {
        let settled = false;
        let pollTimer: number | undefined;
        let unsubscribe: (() => void) | undefined;
        const finish = (run: AgentRun | null) => {
          if (settled) {
            return;
          }
          settled = true;
          if (pollTimer !== undefined) {
            window.clearInterval(pollTimer);
          }
          unsubscribe?.();
          if (stopWaitingRef.current === stop) {
            stopWaitingRef.current = null;
          }
          resolve(token === requestTokenRef.current ? run : null);
        };
        const stop = () => finish(null);
        stopWaitingRef.current = stop;
        if (isTerminalRun(initial)) {
          finish(initial);
          return;
        }
        const refresh = async () => {
          if (settled) {
            return;
          }
          try {
            const latest = await client.getAgentRun({ run_id: initial.id });
            if (isTerminalRun(latest)) {
              finish(latest);
            }
          } catch {
            // A transient read failure must not end the wait; the next poll retries.
          }
        };
        try {
          unsubscribe = client.subscribe((batch) => {
            if (!isAgentRunEvent(batch, initial.id)) {
              return;
            }
            if (batch.topics.some((topic) => topic === "agent.run.succeeded" || topic === "agent.run.failed")) {
              void refresh();
            }
          });
        } catch {
          unsubscribe = undefined;
        }
        void refresh();
        pollTimer = window.setInterval(() => {
          void refresh();
        }, 400);
      }),
    [client],
  );

  const runTranslate = useCallback(
    async (forceAgent: boolean, inputText?: string) => {
      const source = (inputText ?? text).trim();
      if (!source) {
        notify("请输入要翻译的文本");
        textareaRef.current?.focus();
        return;
      }
      const resolvedPair = resolveLanguagePair(source, sourceLang, targetLang);
      const activeSourceLang = resolvedPair.sourceLang;
      const activeTargetLang = resolvedPair.targetLang;
      if (
        sourceLang !== "auto" &&
        (activeSourceLang !== sourceLang || activeTargetLang !== targetLang)
      ) {
        setSourceLang(activeSourceLang);
        setTargetLang(activeTargetLang);
      }
      requestTokenRef.current += 1;
      const token = requestTokenRef.current;
      stopWaitingRef.current?.();
      stopWaitingRef.current = null;
      setPhase("loading");
      setOutcome(null);
      setFailure(null);

      try {
        if (!forceAgent && isSingleTerm(source)) {
          const lookup = await client.lookupTranslation({
            term: source,
            source_lang: activeSourceLang,
            target_lang: activeTargetLang,
          });
          if (token !== requestTokenRef.current) {
            return;
          }
          if (lookup.found && lookup.translation) {
            setOutcome({
              kind: "lexicon",
              term: lookup.term || source,
              translation: lookup.translation,
              note: lookup.note,
            });
            setPhase("success");
            return;
          }
        }

        const run = await client.translate(
          {
            segments: [{ id: "s1", text: source }],
            source_lang: activeSourceLang,
            target_lang: activeTargetLang,
            phonetic: showPhonetic ? "target" : "none",
          },
          { idempotencyKey: createIdempotencyKey() },
        );
        if (token !== requestTokenRef.current) {
          return;
        }
        const finished = await waitForRun(run, token);
        if (!finished || token !== requestTokenRef.current) {
          return;
        }
        if (finished.status !== "succeeded") {
          setFailure(failureForCode(finished.error_code, forceAgent));
          setPhase("error");
          return;
        }
        const output = finished.output;
        if (!output || !Array.isArray(output.segments) || output.segments.length === 0) {
          setFailure(failureForCode("agent_output_invalid", forceAgent));
          setPhase("error");
          return;
        }
        setOutcome({ kind: "agent", segments: output.segments });
        setPhase("success");
      } catch (error) {
        if (token !== requestTokenRef.current) {
          return;
        }
        const code = isWorkbenchError(error) ? error.code : undefined;
        setFailure(failureForCode(code, forceAgent));
        setPhase("error");
      }
    },
    [client, notify, showPhonetic, sourceLang, targetLang, text, waitForRun],
  );

  const swapLanguages = useCallback(() => {
    const nextSource = targetLang;
    const nextTarget = sourceLang === "auto" ? "en" : sourceLang;
    setSourceLang(nextSource);
    setTargetLang(nextTarget);
    invalidate();
  }, [invalidate, sourceLang, targetLang]);

  const clearInput = useCallback(() => {
    setText("");
    invalidate();
    textareaRef.current?.focus();
  }, [invalidate]);

  const resultText = outcome
    ? outcome.kind === "lexicon"
      ? outcome.translation
      : outcome.segments.map((segment) => segment.translated_text).join("\n")
    : "";

  const copyResult = useCallback(async () => {
    if (!resultText) {
      return;
    }
    try {
      await client.copyText(resultText);
      notify("译文已复制");
    } catch {
      notify("复制失败，请重试");
    }
  }, [client, notify, resultText]);

  const stopSpeaking = useCallback(() => {
    if (typeof window !== "undefined" && "speechSynthesis" in window) {
      window.speechSynthesis.cancel();
    }
    setSpeaking(false);
  }, []);

  const speakResult = useCallback(() => {
    if (speaking) {
      stopSpeaking();
      return;
    }
    if (!resultText) {
      return;
    }
    if (typeof window === "undefined" || !("speechSynthesis" in window)) {
      notify("当前环境不支持系统语音");
      return;
    }
    const utterance = new SpeechSynthesisUtterance(resultText);
    utterance.onend = () => setSpeaking(false);
    utterance.onerror = () => setSpeaking(false);
    setSpeaking(true);
    window.speechSynthesis.speak(utterance);
  }, [notify, resultText, speaking, stopSpeaking]);

  useEffect(() => {
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape" && speaking) {
        stopSpeaking();
      }
    };
    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, [speaking, stopSpeaking]);

  const handleInputKeyDown = (event: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if ((event.metaKey || event.ctrlKey) && event.key === "Enter") {
      event.preventDefault();
      void runTranslate(false);
    }
  };

  const emptyTitle = text.trim() ? "按 ⌘↵ 开始翻译" : "译文会显示在这里";
  const emptyDescription = text.trim()
    ? "单词先查本地词表，未命中或整句会交给翻译 Agent。"
    : "高频词与术语命中本地词表后即时返回；整句翻译由模型完成。";

  return (
    <section className="translation-workbench" aria-labelledby="translation-view-title" tabIndex={-1}>
      <header className="translation-header">
        <div>
          <p className="translation-eyebrow">WORKBENCH · TRANSLATION</p>
          <h1 id="translation-view-title">翻译</h1>
          <p className="translation-sub">
            高频词与计算机术语直接查本地词表；整句由模型翻译，术语保持一致。
          </p>
        </div>
      </header>

      <section className="translation-lang-bar" aria-label="翻译语言">
        <div className="translation-lang-pair">
          <span className="translation-select-wrap">
            <select
              className="translation-select"
              aria-label="源语言"
              value={sourceLang}
              onChange={(event) => {
                setSourceLang(event.target.value);
                invalidate();
              }}
            >
              {SOURCE_LANGUAGES.map((language) => (
                <option key={language.code} value={language.code}>
                  {language.label}
                </option>
              ))}
            </select>
            <Icon name="chevron-down" size={14} />
          </span>
          <button
            className="translation-swap"
            type="button"
            aria-label="互换源语言与目标语言"
            title="互换语言"
            onClick={swapLanguages}
          >
            <Icon name="swap" size={16} />
          </button>
          <span className="translation-select-wrap">
            <select
              className="translation-select"
              aria-label="目标语言"
              value={targetLang}
              onChange={(event) => {
                setTargetLang(event.target.value);
                invalidate();
              }}
            >
              {LANGUAGES.map((language) => (
                <option key={language.code} value={language.code}>
                  {language.label}
                </option>
              ))}
            </select>
            <Icon name="chevron-down" size={14} />
          </span>
        </div>
        <div className="translation-lang-tools">
          <span className="translation-switch-label">
            <span>显示注音</span>
            <button
              className="translation-switch"
              type="button"
              role="switch"
              aria-checked={showPhonetic}
              aria-label="显示注音"
              onClick={() => setShowPhonetic((current) => !current)}
            />
          </span>
        </div>
      </section>

      <section className="translation-panels" aria-label="翻译面板">
        <article className="translation-panel translation-source">
          <div className="translation-panel-head">
            <span>原文</span>
            <span className="translation-count">
              {text.length} / {MAX_TEXT_LENGTH}
            </span>
          </div>
          <textarea
            ref={textareaRef}
            className="translation-input"
            aria-label="原文"
            placeholder="输入或粘贴要翻译的文本…"
            maxLength={MAX_TEXT_LENGTH}
            spellCheck={false}
            value={text}
            onChange={(event) => handleTextChange(event.target.value)}
            onKeyDown={handleInputKeyDown}
          />
          <div className="translation-panel-foot">
            <div className="translation-actions">
              {text && (
                <button className="translation-btn quiet" type="button" onClick={clearInput}>
                  清空
                </button>
              )}
              <button
                className="translation-btn primary"
                type="button"
                disabled={phase === "loading"}
                onClick={() => void runTranslate(false)}
              >
                {phase === "loading" && <span className="translation-spinner" aria-hidden="true" />}
                <Icon name="translate" size={15} />
                <span>{phase === "loading" ? "翻译中…" : "翻译"}</span>
              </button>
            </div>
          </div>
        </article>

        <article className="translation-panel translation-result" aria-live="polite">
          <div className="translation-panel-head">
            <span>译文</span>
            {phase === "success" && outcome && (
              <span className="translation-badge">
                {outcome.kind === "lexicon" ? "本地词表 · 未调用模型" : "模型译文"}
              </span>
            )}
          </div>
          <div className="translation-result-body">
            {phase === "idle" && (
              <div className="translation-empty">
                <span className="translation-empty-glyph" aria-hidden="true">
                  <Icon name="translate" size={22} />
                </span>
                <strong>{emptyTitle}</strong>
                <span>{emptyDescription}</span>
              </div>
            )}
            {phase === "loading" && (
              <div className="translation-loading" role="status">
                <span className="translation-spinner" aria-hidden="true" />
                <span>正在翻译…</span>
              </div>
            )}
            {phase === "error" && failure && (
              <div className="translation-error" role="alert">
                <strong>翻译失败</strong>
                <p>{failure.message}</p>
                <div className="translation-error-actions">
                  {failure.needsModelSetup && onOpenModelSettings && (
                    <button className="translation-btn sm" type="button" onClick={onOpenModelSettings}>
                      去配置模型
                    </button>
                  )}
                  <button
                    className="translation-btn sm"
                    type="button"
                    onClick={() => void runTranslate(failure.forceAgent)}
                  >
                    重试
                  </button>
                </div>
              </div>
            )}
            {phase === "success" && outcome?.kind === "lexicon" && (
              <div className="translation-lexicon">
                <div className="translation-term-card">
                  <div className="translation-term-row">
                    <span className="translation-term">{outcome.term}</span>
                    <span className="translation-term-arrow" aria-hidden="true">
                      →
                    </span>
                    <span className="translation-translation">{outcome.translation}</span>
                  </div>
                  {outcome.note && <p className="translation-note">{outcome.note}</p>}
                </div>
                <div className="translation-lexicon-actions">
                  <button
                    className="translation-btn sm"
                    type="button"
                    onClick={() => void runTranslate(true)}
                  >
                    <Icon name="translate" size={14} />
                    <span>AI 解析</span>
                  </button>
                </div>
              </div>
            )}
            {phase === "success" && outcome?.kind === "agent" && (
              <div className="translation-segments">
                {outcome.segments.map((segment) => (
                  <div className="translation-segment" key={segment.id}>
                    <p className="translation-segment-source">{segment.source_text}</p>
                    <p className="translation-segment-text">{segment.translated_text}</p>
                    {showPhonetic && segment.target_phonetic?.value && (
                      <p className="translation-phonetic">
                        <span className="translation-phonetic-tag">
                          {segment.target_phonetic.scheme}
                        </span>
                        <span>{segment.target_phonetic.value}</span>
                      </p>
                    )}
                  </div>
                ))}
              </div>
            )}
          </div>
          <div className="translation-panel-foot">
            <span className="translation-result-meta">
              {phase === "success" && outcome
                ? outcome.kind === "lexicon"
                  ? "来自本地词表"
                  : "翻译成功"
                : ""}
            </span>
            <div className="translation-actions">
              <button
                className="translation-btn ghost"
                type="button"
                disabled={!resultText}
                onClick={() => void copyResult()}
              >
                <Icon name="copy" size={14} />
                <span>复制</span>
              </button>
              <button
                className="translation-btn ghost"
                type="button"
                disabled={!resultText}
                onClick={speakResult}
              >
                <Icon name={speaking ? "stop" : "volume"} size={14} />
                <span>{speaking ? "停止" : "朗读"}</span>
              </button>
            </div>
          </div>
        </article>
      </section>

      <footer className="translation-hint">
        <span>
          <kbd>⌘</kbd>
          <kbd>↵</kbd> 翻译
        </span>
        <span>本地词表命中不调用模型</span>
        <span>Esc 停止朗读</span>
      </footer>
    </section>
  );
}
