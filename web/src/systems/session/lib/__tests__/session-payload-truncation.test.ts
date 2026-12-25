import { describe, expect, it } from "vitest";

import {
  formatPayloadSize,
  PAYLOAD_EXPANDED_MAX_CHARS,
  PAYLOAD_PREVIEW_MAX_CHARS,
  PAYLOAD_PREVIEW_MAX_LINES,
  payloadOverflows,
  payloadTruncationNote,
  truncatePayload,
} from "../session-payload-truncation";

// Suite: payload truncation model (US-019.EC-2, UT-106).
// Invariant: an oversized inline payload renders its head with a truthful note
// ("Showing the first N of M lines · size") and expand/download affordances;
// expanding renders everything that a window can lay out; a payload inside the
// bound is untouched. The bound counts characters too: one line can be megabytes.
describe("payload truncation", () => {
  const lines = Array.from({ length: 12_480 }, (_, index) => `line ${index + 1}`);
  const giant = lines.join("\n");

  it("Should truncate to the preview head and describe the whole", () => {
    const model = truncatePayload(giant);
    expect(model.truncated).toBe(true);
    expect(model.shownLines).toBe(PAYLOAD_PREVIEW_MAX_LINES);
    expect(model.totalLines).toBe(12_480);
    expect(model.text.split("\n")).toHaveLength(PAYLOAD_PREVIEW_MAX_LINES);
    expect(model.text.endsWith("line 200")).toBe(true);
    expect(payloadTruncationNote(model)).toBe("Showing the first 200 of 12,480 lines");
    expect(payloadOverflows(giant)).toBe(true);
  });

  it("Should render everything once expanded and leave small payloads alone", () => {
    expect(truncatePayload(giant, { expanded: true })).toMatchObject({
      truncated: false,
      shownLines: 12_480,
      text: giant,
    });
    const small = "one\ntwo\nthree";
    expect(truncatePayload(small)).toEqual({
      text: small,
      truncated: false,
      shownLines: 3,
      totalLines: 3,
      bytes: 13,
    });
    expect(truncatePayload("")).toMatchObject({ totalLines: 0, truncated: false });
    expect(payloadOverflows(small)).toBe(false);
  });

  it("Should cut one long line by its size and say so in bytes", () => {
    const minified = "x".repeat(5 * 1024 * 1024);
    const preview = truncatePayload(minified);
    expect(preview).toMatchObject({ truncated: true, truncatedBy: "size", totalLines: 1 });
    expect(preview.text).toHaveLength(PAYLOAD_PREVIEW_MAX_CHARS);
    expect(payloadOverflows(minified)).toBe(true);
    expect(payloadTruncationNote(preview, "en")).toBe("Showing the first 64 KB of 5.0 MB");
    expect(payloadTruncationNote(preview, "pt-BR")).toBe("Exibindo os primeiros 64 KB de 5,0 MB");

    const expanded = truncatePayload(minified, { expanded: true });
    expect(expanded.text).toHaveLength(PAYLOAD_EXPANDED_MAX_CHARS);
    expect(payloadTruncationNote(expanded, "en")).toBe("Showing the first 1.0 MB of 5.0 MB");
  });

  it("Should use the limit that comes first", () => {
    const wide = Array.from({ length: 300 }, () => "y".repeat(1_000)).join("\n");
    const bySize = truncatePayload(wide);
    expect(bySize).toMatchObject({ truncatedBy: "size", totalLines: 300, shownLines: 66 });
    expect(wide.startsWith(bySize.text)).toBe(true);
    expect(truncatePayload(wide, { maxLines: 2 })).toMatchObject({
      truncatedBy: "lines",
      shownLines: 2,
    });
  });

  it("Should never cut an emoji in half", () => {
    const text = `${"x".repeat(PAYLOAD_PREVIEW_MAX_CHARS - 1)}😀 tail`;
    expect(truncatePayload(text).text).toBe("x".repeat(PAYLOAD_PREVIEW_MAX_CHARS - 1));
  });

  it("Should size in bytes with one decimal only above a megabyte", () => {
    expect(formatPayloadSize(96)).toBe("96 B");
    expect(formatPayloadSize(421_888)).toBe("412 KB");
    expect(formatPayloadSize(1_887_436)).toBe("1.8 MB");
    expect(truncatePayload("héllo").bytes).toBe(6);
  });
});
