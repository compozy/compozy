// Suite: on-device dictation engine helpers
// Invariant: Whisper receives a bare language code, the configured one before the browser's.
// Boundary IN: whisperLanguage.
// Boundary OUT: model loading and inference, which need WebGPU; the browser runtime's run queue is
// exercised from the shipped bundle, with a fake session.
import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { dirname, join } from "node:path";
import { describe, expect, it } from "vitest";

import { whisperLanguage } from "../voice-local-engine";

describe("whisperLanguage", () => {
  it("Should prefer the configured language over the browser language", () => {
    expect(whisperLanguage(" es ", "pt-BR")).toBe("es");
  });

  it("Should reduce a browser locale to its language code", () => {
    expect(whisperLanguage("", "pt-BR")).toBe("pt");
    expect(whisperLanguage("", "zh_Hant")).toBe("zh");
  });

  it("Should leave the language empty when nothing is known", () => {
    expect(whisperLanguage("", "")).toBe("");
  });
});

/** The browser bundle's inference queue, evaluated on its own with a fake session. */
function browserRunQueue(): (session: { run: () => Promise<string> }) => Promise<string> {
  const entry = createRequire(import.meta.url).resolve("@huggingface/transformers");
  const bundle = readFileSync(join(dirname(entry), "transformers.web.js"), "utf8");
  const start = bundle.indexOf("var webInferenceChain");
  const end = bundle.indexOf("function isONNXTensor", start);
  expect(start).toBeGreaterThan(-1);
  expect(end).toBeGreaterThan(start);
  const source = bundle.slice(start, end);
  // oxlint-disable-next-line typescript/no-implied-eval -- runs the shipped queue, not test code
  return new Function("apis", `${source}; return runInferenceSession;`)({ IS_WEB_ENV: true });
}

describe("on-device inference queue", () => {
  it("Should run the next transcription after one inference fails", async () => {
    const run = browserRunQueue();
    let calls = 0;
    const session = {
      run: () => {
        calls += 1;
        return calls === 1
          ? Promise.reject(new Error("unsupported language"))
          : Promise.resolve("ok");
      },
    };

    await expect(run(session)).rejects.toThrow("unsupported language");
    await expect(run(session)).resolves.toBe("ok");
    expect(calls).toBe(2);
  });
});
