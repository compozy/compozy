import { describe, expect, it } from "vitest";

import { prepareAssistantSpeech } from "../session-speech-markdown";

describe("assistant speech transcript projection", () => {
  it("reassembles fragments inside words and fenced code across invisible events", () => {
    expect(
      prepareAssistantSpeech({
        id: "message",
        content: [
          { type: "text", text: "Hel" },
          { type: "data-compozy-event", data: { type: "runtime_progress" } },
          { type: "text", text: "lo.\n\n``" },
          { type: "text", text: "`sh\nprivateCode()\n`" },
          { type: "text", text: "``\n\nDone." },
        ],
      })
    ).toEqual({ kind: "ready", text: "Hello.\n\nDone." });
  });

  it("preserves visible work boundaries and excludes reasoning or nested tool text", () => {
    expect(
      prepareAssistantSpeech({
        id: "message",
        content: [
          { type: "text", text: "Before." },
          { type: "reasoning", text: "private reasoning" },
          { type: "tool-call", text: "private tool payload" },
          { type: "text", text: "nested output", parentToolCallId: "tool-1" },
          {
            type: "text",
            text: "also nested",
            providerMetadata: { compozy: { parentToolCallId: "tool-2" } },
          },
          { type: "text", text: "After." },
        ],
      })
    ).toEqual({ kind: "ready", text: "Before.\n\nAfter." });
  });

  it("does not offer non-text, code-only or failed durable responses", () => {
    expect(prepareAssistantSpeech({ content: [{ type: "reasoning", text: "private" }] })).toEqual({
      kind: "empty",
    });
    expect(prepareAssistantSpeech({ content: [{ type: "text", text: "```sh\nls\n```" }] })).toEqual(
      { kind: "empty" }
    );
    expect(prepareAssistantSpeech({ content: { type: "tool-call", text: "private" } })).toEqual({
      kind: "empty",
    });
    expect(
      prepareAssistantSpeech({
        content: [
          { type: "text", text: "Partial answer" },
          {
            type: "data-compozy-event",
            data: {
              type: "error",
              error: "Provider failure",
              failure: { kind: "prompt_failure", summary: "Provider failure" },
            },
          },
        ],
      })
    ).toEqual({ kind: "empty" });
  });

  it("bounds part count and raw Markdown before projection", () => {
    expect(
      prepareAssistantSpeech({ content: [{ type: "text", text: "x".repeat(200_001) }] })
    ).toEqual({ kind: "too-long" });
    expect(
      prepareAssistantSpeech({
        content: Array.from({ length: 4097 }, () => ({ type: "text", text: "x" })),
      })
    ).toEqual({ kind: "too-long" });
  });
});
