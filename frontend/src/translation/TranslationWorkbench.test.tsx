import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type {
  AgentRun,
  ConnectionState,
  IdempotentRequestOptions,
  LexiconLookupInput,
  LexiconLookupResult,
  TranslateInput,
  TranslationResult,
  WorkbenchClient,
} from "../workbench/client";

import { TranslationWorkbench } from "./TranslationWorkbench";

const connection: ConnectionState = {
  status: "ready",
  session: {
    user: { id: "user_1", display_name: "Lin Chen", locale: "zh-CN", timezone: "Asia/Shanghai" },
    scopes: ["agent.read", "agent.run"],
  },
};

const translatedOutput: TranslationResult = {
  source_lang: "en",
  target_lang: "zh-Hans",
  segments: [
    {
      id: "s1",
      source_text: "Install the driver.",
      translated_text: "安装驱动程序。",
    },
  ],
};

function succeededRun(id: string, output: TranslationResult): AgentRun {
  return {
    id,
    agent_key: "translation",
    agent_version: 1,
    prompt_version: 1,
    status: "succeeded",
    output,
    usage: { input_tokens: 10, output_tokens: 6, total_tokens: 16 },
    created_at_ms: 1,
    revision: 2,
  };
}

function queuedRun(id: string): AgentRun {
  return {
    id,
    agent_key: "translation",
    agent_version: 1,
    prompt_version: 1,
    status: "queued",
    usage: { input_tokens: 0, output_tokens: 0, total_tokens: 0 },
    created_at_ms: 1,
    revision: 1,
  };
}

function failedRun(id: string, errorCode: string): AgentRun {
  return {
    id,
    agent_key: "translation",
    agent_version: 1,
    prompt_version: 1,
    status: "failed",
    error_code: errorCode,
    usage: { input_tokens: 0, output_tokens: 0, total_tokens: 0 },
    created_at_ms: 1,
    revision: 2,
  };
}

interface HarnessOptions {
  lookup?: (input: LexiconLookupInput) => Promise<LexiconLookupResult>;
  translate?: (input: TranslateInput, options?: IdempotentRequestOptions) => Promise<AgentRun>;
  run?: (id: string) => AgentRun;
}

function createHarness(options: HarnessOptions = {}) {
  const lookupTranslation = vi.fn(
    options.lookup ??
      (async (input: LexiconLookupInput): Promise<LexiconLookupResult> => ({
        found: false,
        term: input.term,
        source_lang: input.source_lang,
        target_lang: input.target_lang,
      })),
  );
  const translate = vi.fn(
    options.translate ??
      (async (_input: TranslateInput, _options?: IdempotentRequestOptions) =>
        succeededRun("run_1", translatedOutput)),
  );
  const getAgentRun = vi.fn(async (input: { run_id: string }) =>
    options.run ? options.run(input.run_id) : succeededRun(input.run_id, translatedOutput),
  );
  const copyText = vi.fn(async (_text: string) => undefined);
  const client = {
    lookupTranslation,
    translate,
    getAgentRun,
    copyText,
    subscribe: vi.fn(() => () => undefined),
  } as unknown as WorkbenchClient;
  const notify = vi.fn();
  const onOpenModelSettings = vi.fn();
  return { client, notify, onOpenModelSettings, lookupTranslation, translate, getAgentRun, copyText };
}

function renderWorkbench(harness: ReturnType<typeof createHarness>) {
  return render(
    <TranslationWorkbench
      client={harness.client}
      connection={connection}
      notify={harness.notify}
      onOpenModelSettings={harness.onOpenModelSettings}
    />,
  );
}

describe("TranslationWorkbench", () => {
  it("starts empty and prompts for input once text is present", () => {
    const harness = createHarness();
    renderWorkbench(harness);

    expect(screen.getByRole("heading", { level: 1, name: "翻译" })).toBeInTheDocument();
    expect(screen.getByText("译文会显示在这里")).toBeInTheDocument();

    fireEvent.change(screen.getByLabelText("原文"), { target: { value: "driver" } });
    expect(screen.getByText("按 ⌘↵ 开始翻译")).toBeInTheDocument();
  });

  it("answers a known word from the local lexicon without creating a run", async () => {
    const harness = createHarness({
      lookup: async (input) => ({
        found: true,
        term: input.term,
        translation: "驱动程序",
        source_lang: input.source_lang,
        target_lang: input.target_lang,
        note: "计算机通用术语",
      }),
    });
    renderWorkbench(harness);

    fireEvent.change(screen.getByLabelText("原文"), { target: { value: "driver" } });
    fireEvent.click(screen.getByRole("button", { name: "翻译" }));

    expect(await screen.findByText("驱动程序")).toBeInTheDocument();
    expect(screen.getByText("本地词表 · 未调用模型")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /AI 解析/ })).toBeInTheDocument();
    expect(screen.getByText("来自本地词表")).toBeInTheDocument();
    expect(harness.lookupTranslation).toHaveBeenCalledWith({
      term: "driver",
      source_lang: "en",
      target_lang: "zh-Hans",
    });
    expect(harness.translate).not.toHaveBeenCalled();
  });

  it("creates a translation run when a word misses the lexicon", async () => {
    const harness = createHarness();
    renderWorkbench(harness);

    fireEvent.change(screen.getByLabelText("原文"), { target: { value: "quixotic" } });
    fireEvent.click(screen.getByRole("button", { name: "翻译" }));

    expect(await screen.findByText("安装驱动程序。")).toBeInTheDocument();
    expect(harness.lookupTranslation).toHaveBeenCalledTimes(1);
    expect(harness.translate).toHaveBeenCalledTimes(1);
    expect(harness.translate).toHaveBeenCalledWith(
      {
        segments: [{ id: "s1", text: "quixotic" }],
        source_lang: "en",
        target_lang: "zh-Hans",
        phonetic: "target",
      },
      expect.objectContaining({ idempotencyKey: expect.any(String) }),
    );
    expect(screen.getByText("模型译文")).toBeInTheDocument();
  });

  it("detects Chinese input under the English direction and hits the reverse lexicon", async () => {
    const harness = createHarness({
      lookup: async (input) => ({
        found:
          input.term === "驱动程序" &&
          input.source_lang === "zh-Hans" &&
          input.target_lang === "en",
        term: input.term,
        translation: input.term === "驱动程序" ? "driver" : "",
        source_lang: input.source_lang,
        target_lang: input.target_lang,
        note: "计算机通用术语",
      }),
    });
    renderWorkbench(harness);

    fireEvent.change(screen.getByLabelText("原文"), { target: { value: "驱动程序" } });
    fireEvent.click(screen.getByRole("button", { name: "翻译" }));

    expect(await screen.findByText("driver")).toBeInTheDocument();
    expect(screen.getByText("本地词表 · 未调用模型")).toBeInTheDocument();
    expect(harness.lookupTranslation).toHaveBeenCalledWith({
      term: "驱动程序",
      source_lang: "zh-Hans",
      target_lang: "en",
    });
    expect(harness.translate).not.toHaveBeenCalled();
    expect(screen.getByLabelText("源语言")).toHaveValue("zh-Hans");
    expect(screen.getByLabelText("目标语言")).toHaveValue("en");
  });

  it("flips a Chinese sentence to Chinese to English for the agent", async () => {
    const harness = createHarness({
      translate: async () =>
        succeededRun("run_zh", {
          source_lang: "zh-Hans",
          target_lang: "en",
          segments: [
            {
              id: "s1",
              source_text: "安装驱动程序。",
              translated_text: "Install the driver.",
            },
          ],
        }),
    });
    renderWorkbench(harness);

    fireEvent.change(screen.getByLabelText("原文"), { target: { value: "安装驱动程序。" } });
    fireEvent.click(screen.getByRole("button", { name: "翻译" }));

    expect(await screen.findByText("Install the driver.")).toBeInTheDocument();
    expect(harness.lookupTranslation).not.toHaveBeenCalled();
    expect(harness.translate).toHaveBeenCalledWith(
      expect.objectContaining({ source_lang: "zh-Hans", target_lang: "en" }),
      expect.anything(),
    );
  });

  it("sends sentences straight to the translation agent", async () => {
    const harness = createHarness();
    renderWorkbench(harness);

    fireEvent.change(screen.getByLabelText("原文"), { target: { value: "Install the driver." } });
    fireEvent.click(screen.getByRole("button", { name: "翻译" }));

    expect(await screen.findByText("安装驱动程序。")).toBeInTheDocument();
    expect(harness.lookupTranslation).not.toHaveBeenCalled();
    expect(harness.translate).toHaveBeenCalledTimes(1);
    expect(screen.getAllByText("Install the driver.").length).toBeGreaterThanOrEqual(2);
  });

  it("offers AI analysis only on a local hit and creates a second run", async () => {
    const harness = createHarness({
      lookup: async (input) => ({
        found: true,
        term: input.term,
        translation: "缓存",
        source_lang: input.source_lang,
        target_lang: input.target_lang,
      }),
      translate: async () =>
        succeededRun("run_2", {
          source_lang: "en",
          target_lang: "zh-Hans",
          segments: [
            {
              id: "s1",
              source_text: "cache",
              translated_text: "高速缓存（计算机语境）",
            },
          ],
        }),
    });
    renderWorkbench(harness);

    fireEvent.change(screen.getByLabelText("原文"), { target: { value: "cache" } });
    fireEvent.click(screen.getByRole("button", { name: "翻译" }));
    expect(await screen.findByText("缓存")).toBeInTheDocument();
    expect(harness.translate).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: /AI 解析/ }));

    expect(await screen.findByText("高速缓存（计算机语境）")).toBeInTheDocument();
    expect(harness.translate).toHaveBeenCalledTimes(1);
    expect(screen.getByText("模型译文")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /AI 解析/ })).not.toBeInTheDocument();
  });

  it("waits for a queued run to finish through agent.run.get", async () => {
    const harness = createHarness({
      translate: async () => queuedRun("run_wait"),
      run: (id) => succeededRun(id, translatedOutput),
    });
    renderWorkbench(harness);

    fireEvent.change(screen.getByLabelText("原文"), { target: { value: "Install the driver." } });
    fireEvent.click(screen.getByRole("button", { name: "翻译" }));

    expect(await screen.findByText("安装驱动程序。")).toBeInTheDocument();
    expect(harness.getAgentRun).toHaveBeenCalledWith({ run_id: "run_wait" });
  });

  it("shows the model setup shortcut when no model is configured", async () => {
    const harness = createHarness({
      translate: async () => failedRun("run_missing", "agent_model_unconfigured"),
    });
    renderWorkbench(harness);

    fireEvent.change(screen.getByLabelText("原文"), { target: { value: "Install the driver." } });
    fireEvent.click(screen.getByRole("button", { name: "翻译" }));

    expect(await screen.findByText("翻译失败")).toBeInTheDocument();
    expect(screen.getByText("还没有可用的模型，请先配置并验证模型。")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "去配置模型" }));
    expect(harness.onOpenModelSettings).toHaveBeenCalledTimes(1);
    expect(screen.queryByText(/agent_model_unconfigured/)).not.toBeInTheDocument();
  });

  it("retries a failed run with a fresh request", async () => {
    const translate = vi
      .fn()
      .mockResolvedValueOnce(failedRun("run_1", "agent_timeout"))
      .mockResolvedValueOnce(succeededRun("run_2", translatedOutput));
    const harness = createHarness({
      translate: async (input: TranslateInput, options?: IdempotentRequestOptions) =>
        translate(input, options),
    });
    renderWorkbench(harness);

    fireEvent.change(screen.getByLabelText("原文"), { target: { value: "Install the driver." } });
    fireEvent.click(screen.getByRole("button", { name: "翻译" }));

    expect(await screen.findByText("翻译超时，请重试。")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "去配置模型" })).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "重试" }));
    expect(await screen.findByText("安装驱动程序。")).toBeInTheDocument();
    expect(harness.translate).toHaveBeenCalledTimes(2);
    const firstKey = harness.translate.mock.calls[0]?.[1]?.idempotencyKey;
    const secondKey = harness.translate.mock.calls[1]?.[1]?.idempotencyKey;
    expect(firstKey).not.toBe(secondKey);
  });

  it("invalidates the previous result when the input changes", async () => {
    const harness = createHarness();
    renderWorkbench(harness);

    const input = screen.getByLabelText("原文");
    fireEvent.change(input, { target: { value: "Install the driver." } });
    fireEvent.click(screen.getByRole("button", { name: "翻译" }));
    expect(await screen.findByText("安装驱动程序。")).toBeInTheDocument();

    fireEvent.change(input, { target: { value: "Install the driver. Now" } });
    expect(screen.queryByText("安装驱动程序。")).not.toBeInTheDocument();
    expect(screen.getByText("按 ⌘↵ 开始翻译")).toBeInTheDocument();
  });

  it("requires text before translating", () => {
    const harness = createHarness();
    renderWorkbench(harness);

    fireEvent.click(screen.getByRole("button", { name: "翻译" }));
    expect(harness.notify).toHaveBeenCalledWith("请输入要翻译的文本");
    expect(harness.lookupTranslation).not.toHaveBeenCalled();
    expect(harness.translate).not.toHaveBeenCalled();
  });

  it("copies the translated text and confirms with a toast", async () => {
    const harness = createHarness();
    renderWorkbench(harness);

    fireEvent.change(screen.getByLabelText("原文"), { target: { value: "Install the driver." } });
    fireEvent.click(screen.getByRole("button", { name: "翻译" }));
    expect(await screen.findByText("安装驱动程序。")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: /复制/ }));
    await waitFor(() => expect(harness.copyText).toHaveBeenCalledWith("安装驱动程序。"));
    expect(harness.notify).toHaveBeenCalledWith("译文已复制");
  });
});
