// Suite: tool results of transcript parts
// Invariant: a tool result keeps every valid image reference, an image alone is output, and the
// emptied image blocks never stand in for text output.
// Owning layer: unit (client-core messages). No existing suite owned these reads.

import { describe, expect, it } from "vitest";

import {
  deriveToolRowStatus,
  fileDiffStatForTool,
  toolCardDetails,
  isToolImagePayload,
  resolveToolResult,
  toolResultIsEmpty,
} from "../../index";

const image = { mime: "image/png", bytes: 1200, digest: "a".repeat(64) };
const emptied = { type: "image", source: { type: "base64", media_type: "image/png", data: "" } };

describe("resolveToolResult with image references", () => {
  it("Should keep the references and drop the JSON copy of the emptied blocks", () => {
    const result = resolveToolResult({
      type: "tool_result",
      tool_images: [image],
      raw: { content: JSON.stringify([emptied]), raw_output: [emptied] },
    });

    expect(result?.images).toEqual([image]);
    expect(result?.content).toBeUndefined();
    expect(result?.rawOutput).toEqual({
      content: JSON.stringify([emptied]),
      raw_output: [emptied],
    });
  });

  it("Should keep the text that a tool returned beside an image", () => {
    const result = resolveToolResult({
      type: "tool_result",
      tool_images: [image],
      raw: { content: "Captured the page", raw_output: [emptied] },
    });

    expect(result).toMatchObject({ content: "Captured the page", images: [image] });
  });

  it("Should ignore a reference that has no usable address", () => {
    const result = resolveToolResult({
      type: "tool_result",
      tool_images: [{ ...image, digest: "../secret" }, { mime: "image/png" }, null],
      raw: { content: JSON.stringify([emptied]) },
    });

    expect(result?.images).toBeUndefined();
    expect(result?.content).toBe(JSON.stringify([emptied]));
  });

  it("Should settle a call that returned only an image as a success", () => {
    const toolResult = resolveToolResult({ type: "tool_result", tool_images: [image], raw: {} });

    expect(toolResultIsEmpty(toolResult)).toBe(false);
    expect(deriveToolRowStatus({ toolResult, hasInput: true, turnSettled: false }).status).toBe(
      "success"
    );
  });
});

describe("isToolImagePayload", () => {
  it.each([
    ["an MCP result", { content: [{ type: "image", mimeType: "image/png", data: "" }] }, true],
    ["a resource", { type: "resource", resource: { mimeType: "image/png", blob: "" } }, true],
    ["a Claude file", { type: "image", file: { type: "image/png", base64: "" } }, true],
    ["text beside an image", [{ type: "text", text: "Done" }, emptied], false],
    ["structured data beside an image", { content: [emptied], structuredContent: {} }, false],
    ["an empty list", [], false],
    ["other data", { status: "ok" }, false],
  ])("Should tell whether %s holds only images", (_name, value, expected) => {
    expect(isToolImagePayload(value)).toBe(expected);
  });
});

// A missing count must stay unknown even when a shortened edit looks like a complete edit.
describe("tool card facts", () => {
  it("Should prefer the settled outcome and exact counts over shortened input and absent output", () => {
    const details = toolCardDetails({
      omitted: true,
      bytes: 8192,
      outcome: "failed",
      expandable: true,
      exit_code: 27,
      updated_sequence: 15,
      images: [image],
      input_shortened: ["new_string"],
    });
    expect(details?.updated_sequence).toBe(15);
    expect(deriveToolRowStatus({ details, hasInput: true, turnSettled: true }).status).toBe(
      "failed"
    );
    expect(resolveToolResult(undefined, details)?.images).toEqual([image]);
    const args = { file_path: "index.ts", new_string: "short" };
    expect(fileDiffStatForTool("Edit", args, details)).toBeNull();
    expect(fileDiffStatForTool("Edit", args, { ...details!, additions: 42, deletions: 0 })).toEqual(
      {
        path: "index.ts",
        additions: 42,
        deletions: 0,
      }
    );
  });
  it("Should keep empty output neutral until the turn settles", () => {
    const details = toolCardDetails({
      omitted: true,
      bytes: 8192,
      outcome: "empty",
      expandable: false,
    });
    expect(deriveToolRowStatus({ details, hasInput: true, turnSettled: false }).status).toBe(
      "empty"
    );
    expect(deriveToolRowStatus({ details, hasInput: true, turnSettled: true }).status).toBe(
      "success"
    );
    expect(toolCardDetails({ omitted: false })).toBeUndefined();
  });
});
