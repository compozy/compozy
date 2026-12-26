// Suite: line diff of file-modifying tool calls
// Invariant: a diff keeps unchanged lines as context, puts removed lines before the lines that
// replace them, and its counts agree with its lines.
// Boundary IN: canonical tool name and tool arguments.
// Boundary OUT: provider tool names (each client resolves them) and per-turn aggregation.

import { describe, expect, it } from "vitest";

import { alignLines, fileDiffStatForTool, splitLines } from "../line-diff";

describe("splitLines", () => {
  it.each<[string, string[]]>([
    ["", []],
    ["\n", [""]],
    ["a\nb\n", ["a", "b"]],
    ["a\r\nb\r\n", ["a", "b"]],
    ["a\r\n\r\n", ["a", ""]],
  ])("Should preserve blank lines without counting a final delimiter in %j", (text, expected) => {
    expect(splitLines(text)).toEqual(expected);
  });
});

describe("alignLines", () => {
  it("Should keep shared lines as context around the replaced one", () => {
    const lines = alignLines(splitLines("a\nold\nc"), splitLines("a\nnew\nc"));

    expect(lines).toEqual([
      { kind: "context", text: "a", oldIndex: 0, newIndex: 0 },
      { kind: "del", text: "old", oldIndex: 1 },
      { kind: "add", text: "new", newIndex: 1 },
      { kind: "context", text: "c", oldIndex: 2, newIndex: 2 },
    ]);
  });
});

describe("fileDiffStatForTool", () => {
  it("Should count only the changed lines of an edit and every line of a write", () => {
    expect(
      fileDiffStatForTool("Edit", { file_path: "a.go", old_string: "a\nb", new_string: "a\nc\nd" })
    ).toEqual({ path: "a.go", additions: 2, deletions: 1 });
    expect(fileDiffStatForTool("Write", { file_path: "b.go", content: "a\nb" })).toEqual({
      path: "b.go",
      additions: 2,
      deletions: 0,
    });
  });

  it("Should count a terminated file and the same lines in an edit consistently", () => {
    expect(fileDiffStatForTool("Write", { file_path: "a.go", content: "a\nb\n" })).toEqual({
      path: "a.go",
      additions: 2,
      deletions: 0,
    });
    expect(
      fileDiffStatForTool("Edit", { file_path: "a.go", old_string: "a\n", new_string: "a\nb\n" })
    ).toEqual({
      path: "a.go",
      additions: 1,
      deletions: 0,
    });
  });

  it("Should give no stat to a call that names no file or changes none", () => {
    expect(fileDiffStatForTool("Edit", { old_string: "a", new_string: "b" })).toBeNull();
    expect(fileDiffStatForTool("Read", { file_path: "a.go" })).toBeNull();
  });
});
