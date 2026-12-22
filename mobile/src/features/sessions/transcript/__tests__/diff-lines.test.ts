import type { CodeLine } from "@/components/ui";

import { colorDiff, patchLines, type DiffLine } from "../diff-lines";

const RENAME = `diff --git a/old.sql b/new.sql
similarity index 82%
rename from old.sql
rename to new.sql
--- a/old.sql
+++ b/new.sql
`;

describe("patchLines", () => {
  it("keeps the signs, and names the place of each hunk that is not at the start", () => {
    const patch = `${RENAME}@@ -1,2 +1,2 @@
 SELECT id
-FROM a
+FROM b
@@ -40,2 +40,3 @@ CREATE TABLE refunds (
 id INTEGER

+partner TEXT
`;

    expect(patchLines(patch, "en")).toEqual([
      { kind: "context", text: "SELECT id" },
      { kind: "del", text: "FROM a" },
      { kind: "add", text: "FROM b" },
      { kind: "gap", text: "Line 40 · CREATE TABLE refunds (" },
      { kind: "context", text: "id INTEGER" },
      { kind: "context", text: "" },
      { kind: "add", text: "partner TEXT" },
    ]);
  });

  it("reads a changed line that looks like a file header as a changed line", () => {
    const patch = `--- a/q.sql
+++ b/q.sql
@@ -1 +1 @@
--- old comment
\\ No newline at end of file
+++ new comment
\\ No newline at end of file
`;

    expect(patchLines(patch, "en")).toEqual([
      { kind: "del", text: "-- old comment" },
      { kind: "add", text: "++ new comment" },
    ]);
  });

  it("has no lines for a rename without a change", () => {
    expect(patchLines(RENAME, "en")).toEqual([]);
  });
});

describe("colorDiff", () => {
  it("colors each side of a hunk as one text, so a line gets the color of its own version", () => {
    const lines: DiffLine[] = [
      { kind: "context", text: "/* start" },
      { kind: "del", text: "old" },
      { kind: "add", text: "new" },
      { kind: "context", text: "end */" },
      { kind: "gap", text: "Line 40" },
      { kind: "context", text: "next" },
    ];
    const read: string[] = [];
    // Names each line by the text that it was colored with.
    const highlight = (code: string): CodeLine[] => {
      read.push(code);
      return code.split("\n").map(text => [{ text, color: `side ${read.length}` }]);
    };

    const colored = colorDiff(lines, highlight);

    expect(read).toEqual(["/* start\nold\nend */", "/* start\nnew\nend */", "next"]);
    expect(colored).toEqual([
      [{ text: "/* start", color: "side 2" }],
      [{ text: "old", color: "side 1" }],
      [{ text: "new", color: "side 2" }],
      [{ text: "end */", color: "side 2" }],
      undefined,
      [{ text: "next", color: "side 3" }],
    ]);
  });
});
