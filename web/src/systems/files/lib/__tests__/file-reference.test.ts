import { describe, expect, it } from "vitest";

import type { FilesRootRef } from "../../adapters/files-api";
import { pathBelow } from "../file-path";
import { FILE_EXCERPT_LIMIT, lineReferenceText, sourceLines } from "../file-reference";
import {
  hasFileReferenceDrag,
  readFileReferenceDrag,
  treeRowReference,
  writeFileReferenceDrag,
} from "../file-reference-drag";

// Suite: what Add to chat and a drag from the tree write (Files app UX D6).
// Invariant: a reference names one place, its excerpt cannot break out of its fence or grow past
// the bound, and a drag gives back the file it took. Owning layer: the pure functions.
describe("lineReferenceText", () => {
  it("Should name the lines and fence them in the file's language", () => {
    const text = sourceLines("one\r\ntwo\r\nthree\r\n", 2, 3);
    expect(lineReferenceText("src/a.ts", { start: 2, end: 3, text })).toBe(
      "src/a.ts:2-3\n```ts\ntwo\nthree\n```"
    );
    expect(lineReferenceText("Makefile", { start: 7, end: 7, text: "all:" })).toBe(
      "Makefile:7\n```makefile\nall:\n```"
    );
  });

  it("Should use a fence longer than any backtick run in the lines", () => {
    const text = "````md\n```ts\n```\n````";
    expect(lineReferenceText("README.md", { start: 1, end: 4, text })).toBe(
      `README.md:1-4\n\`\`\`\`\`md\n${text}\n\`\`\`\`\``
    );
  });

  it("Should keep whole lines, or whole characters of one long line, within the bound", () => {
    const line = `${"é".repeat(49)}x`;
    const many = lineReferenceText("a.txt", {
      start: 1,
      end: 200,
      text: Array.from({ length: 200 }, () => line).join("\n"),
    });
    const kept = many.split("\n").slice(2, -1);
    expect(kept.at(-1)).toBe("…");
    expect(new Set(kept.slice(0, -1))).toEqual(new Set([line]));
    // 99 bytes and a line break for each line.
    expect(kept).toHaveLength(Math.floor(FILE_EXCERPT_LIMIT / 100) + 1);

    const long = lineReferenceText("a.txt", { start: 1, end: 1, text: `x${"é".repeat(5000)}` });
    const excerpt = long.split("\n")[2] ?? "";
    expect(excerpt).toMatch(/^xé+…$/);
    // The mark of the cut is part of the bound, and the cut takes no more than it must.
    const size = new TextEncoder().encode(excerpt).length;
    expect(size).toBeLessThanOrEqual(FILE_EXCERPT_LIMIT);
    expect(size).toBeGreaterThan(FILE_EXCERPT_LIMIT - 4);

    const fits = "x".repeat(FILE_EXCERPT_LIMIT);
    expect(lineReferenceText("a.txt", { start: 1, end: 1, text: fits })).toContain(`\n${fits}\n`);
  });
});

describe("pathBelow", () => {
  it.each([
    ["/repo", "/repo/src/a.ts", "src/a.ts"],
    ["/repo/", "/repo/src/a.ts", "src/a.ts"],
    ["/repo", "/repo-2/a.ts", null],
    ["/repo", "/repo", null],
    ["C:\\repo", "C:\\repo\\src\\a.ts", "src/a.ts"],
  ])("Should read %s and %s as %s", (base, path, expected) => {
    expect(pathBelow(base, path)).toBe(expected);
  });
});

describe("file reference drag", () => {
  function transferOf(data = new Map<string, string>()) {
    return {
      setData: (type: string, value: string) => data.set(type, value),
      getData: (type: string) => data.get(type) ?? "",
      get types() {
        return [...data.keys()];
      },
    } as unknown as DataTransfer;
  }

  it("Should give back the row that it took", () => {
    const root: FilesRootRef = { kind: "workspace", workspaceId: "ws_1", worktreeId: "wt_1" };
    const transfer = transferOf();
    expect(hasFileReferenceDrag(transfer.types)).toBe(false);
    writeFileReferenceDrag(transfer, treeRowReference(root, "src/lib/"));
    expect(hasFileReferenceDrag(transfer.types)).toBe(true);
    expect(readFileReferenceDrag(transfer)).toEqual({ root, path: "src/lib", directory: true });
  });

  it("Should refuse data without a file or a root", () => {
    const type = "application/x-compozy-file-reference";
    for (const value of ["", "not json", "{}", '{"path":"a.ts","root":{"kind":"workspace"}}']) {
      expect(readFileReferenceDrag(transferOf(new Map([[type, value]])))).toBeNull();
    }
  });
});
