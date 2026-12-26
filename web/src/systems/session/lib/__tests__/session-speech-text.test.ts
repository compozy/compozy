import { describe, expect, it } from "vitest";

import {
  extractSpeechText,
  prepareSpeechMarkdown,
  segmentSpeechText,
} from "../session-speech-text";

describe("assistant speech text", () => {
  it("skips markup, fenced code, HTML, images and link destinations", () => {
    expect(
      extractSpeechText([
        "# Hello **world**. [Docs](https://secret.test)\n\n`identifier`",
        "```js\nprivateCode()\n```\n\n![secret](image.png)\n\n<div>hidden</div>",
      ])
    ).toBe("Hello world. Docs\n\nidentifier");
  });

  it("returns empty for code-only responses", () => {
    expect(prepareSpeechMarkdown(["```sh\nls\n```"])).toEqual({ kind: "empty" });
  });

  it("rejects oversized raw Markdown before parsing", () => {
    expect(prepareSpeechMarkdown(["x".repeat(200_001)])).toEqual({ kind: "too-long" });
  });

  it("keeps prose in list and table order", () => {
    const text = extractSpeechText([
      "- First\n- Second\n\n| Name | Value |\n| --- | --- |\n| Alpha | Beta |",
    ]);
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
