import { describe, expect, it } from "vitest";

import { extractSpeechText, segmentSpeechText } from "../session-speech-text";

describe("assistant speech text", () => {
  it("reads only text parts and skips markup, code, HTML, images and link destinations", () => {
    const text = extractSpeechText([
      { type: "reasoning", text: "private reasoning" },
      { type: "tool-call", text: "private tool payload" },
      { type: "text", text: "nested tool output", parentToolCallId: "tool-1" },
      { type: "text", text: "# Hello **world**. [Docs](https://secret.test)\n\n`identifier`" },
      {
        type: "text",
        text: "```js\nprivateCode()\n```\n\n![secret](image.png)\n\n<div>hidden</div>",
      },
    ]);
    expect(text).toBe("Hello world. Docs\n\nidentifier");
  });

  it("does not turn a non-text or code-only answer into speech", () => {
    expect(extractSpeechText([{ type: "reasoning", text: "private" }])).toBe("");
    expect(extractSpeechText([{ type: "text", text: "```sh\nls\n```" }])).toBe("");
    expect(extractSpeechText({ type: "tool-call", text: "private" })).toBe("");
  });

  it("does not offer failed durable responses for speech", () => {
    expect(
      extractSpeechText([
        { type: "text", text: "Partial answer" },
        {
          type: "data-compozy-event",
          data: {
            type: "error",
            error: "Provider failure",
            failure: { kind: "prompt_failure", summary: "Provider failure" },
          },
        },
      ])
    ).toBe("");
  });

  it("keeps prose in list and table order", () => {
    const text = extractSpeechText(
      "- First\n- Second\n\n| Name | Value |\n| --- | --- |\n| Alpha | Beta |"
    );
    expect(text.replace(/\s+/g, " ")).toBe("First Second Name Value Alpha Beta");
  });

  it("bounds segments without splitting Unicode surrogate pairs or dropping text", () => {
    const input = "😀".repeat(601);
    const segments = segmentSpeechText(input, "en");
    expect(segments.map(segment => segment.index)).toEqual([0, 1]);
    expect(segments.map(segment => [...segment.text].length)).toEqual([600, 1]);
    expect(segments.map(segment => segment.text).join("")).toBe(input);
  });

  it("rejects an answer over the explicit limit instead of truncating it", () => {
    expect(() => segmentSpeechText("x".repeat(100_001), "en")).toThrow();
    expect(
      segmentSpeechText("x".repeat(100_000), "en")
        .map(part => part.text)
        .join("")
    ).toHaveLength(100_000);
  });
});
