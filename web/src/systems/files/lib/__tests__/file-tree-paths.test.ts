import { describe, expect, it } from "vitest";

import type { FileEntry, FileFindMatch } from "../../adapters/files-api";
import { entriesDecorations } from "../file-tree-paths";
import { folderGlob } from "../search-globs";
import { changedTreePaths, mergeExpansion, unlistedMatches } from "../tree-expansion";

// Suite: tree decorations from listings (file-explorer US-001.AC-4).
// Invariant: a directory the daemon marks `contains_changes` shows the dot while none of its
// changed descendants is loaded; once one is, the tree's own dot takes over, so there is no
// second dot. Owning layer: the bridge's decoration mapping.
function entry(path: string, extra: Partial<FileEntry> = {}): FileEntry {
  return { name: path.split("/").at(-1) ?? path, path, kind: "file", ...extra } as FileEntry;
}

describe("entriesDecorations", () => {
  it("Should mark an unloaded changed directory and hand off once a changed child loads", () => {
    const web = entry("web", { kind: "directory", contains_changes: true });
    const docs = entry("docs", { kind: "directory" });
    expect(entriesDecorations([web, docs])).toEqual({ "web/": { containsChanges: true } });

    const src = entry("web/src", { kind: "directory", contains_changes: true });
    const readme = entry("web/README.md", { git_status: "modified" });
    expect(entriesDecorations([web, src, readme])).toEqual({
      "web/src/": { containsChanges: true },
      "web/README.md": { status: "modified" },
    });
  });
});

// Suite: which rows a view keeps and which folders stay open (Files app UX D4).
// Invariant: a view that hides or has not listed a folder never closes it; only the user, or its
// deletion on disk, does. Owning layer: the pure functions between the listings and the tree.
describe("mergeExpansion", () => {
  it("Should keep folders the tree does not show and drop closed and deleted ones", () => {
    expect(
      mergeExpansion(["docs/", "web/", "web/src/", "gone/", "gone/deep/"], ["docs/"], {
        shown: ["docs/", "README.md"],
        listed: ["docs/", "web/", "README.md"],
        complete: [""],
      })
    ).toEqual(["docs/", "web/", "web/src/"]);
    const rows = { shown: ["docs/"], listed: ["docs/"], complete: [""] };
    expect(mergeExpansion(["docs/"], [], rows)).toEqual([]);
    // A folder that lost its last child is listed without rows.
    expect(
      mergeExpansion(["docs/", "docs/old/"], ["docs/"], { ...rows, complete: ["docs/"] })
    ).toEqual(["docs/"]);
  });

  it("Should keep a folder that a capped or filtered listing leaves out", () => {
    const rows = { shown: ["docs/"], listed: ["docs/"], complete: [] };
    expect(mergeExpansion(["cache/", "cache/deep/"], ["docs/"], rows)).toEqual([
      "docs/",
      "cache/",
      "cache/deep/",
    ]);
  });
});

describe("changedTreePaths", () => {
  it("Should keep each change, what a new folder holds, and the folders above them", () => {
    expect(
      changedTreePaths(
        ["docs/", "new/", "new/a.ts", "web/", "web/b.ts", "web/c.ts", "node_modules/", "api/"],
        {
          "new/": { status: "untracked" },
          "web/b.ts": { status: "modified" },
          "node_modules/": { status: "ignored" },
          "api/": { containsChanges: true },
        }
      )
    ).toEqual(["new/", "new/a.ts", "web/", "web/b.ts", "api/"]);
  });
});

describe("unlistedMatches", () => {
  it("Should add only literal matches the tree lacks, with the folders above them", () => {
    const match = (path: string, extra = {}) =>
      ({ path, kind: "file", score: 1, match_ranges: [], ...extra }) as FileFindMatch;
    expect(
      unlistedMatches(
        [
          match("web/src/Main.tsx"),
          match("web/main.go"),
          match("m/a/i/n.ts"),
          match("keys/main.pem", { sensitive: true }),
        ],
        " main ",
        ["web/", "web/main.go"]
      )
    ).toEqual({
      paths: ["web/src/", "web/src/Main.tsx", "keys/", "keys/main.pem"],
      sensitive: ["keys/main.pem"],
    });
  });
});

describe("folderGlob", () => {
  it("Should scope a search to a folder and refuse a name the glob field cannot say", () => {
    expect(folderGlob("web/src/")).toBe("web/src/**");
    for (const folder of ["", "app/[id]", "a,b", "a*", ":x"]) expect(folderGlob(folder)).toBeNull();
  });
});
