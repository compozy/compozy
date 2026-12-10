// Suite: on-device dictation engine helpers
// Invariant: Whisper receives a bare language code, the configured one before the browser's.
// Boundary IN: whisperLanguage.
// Boundary OUT: model loading and inference, which need WebGPU.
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
