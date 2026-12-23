import { describe, expect, it } from "vitest";

import {
  directoryViewerTarget,
  fileViewerTarget,
  outsideViewerTarget,
} from "../file-viewer-target";
import {
  activePath,
  canStep,
  closeTabs,
  FILES_TAB_LIMIT,
  filesPlaceOf,
  keepTab,
  openFile,
  openTabs,
  parseSavedPlace,
  recordScroll,
  requestPlace,
  restorePlace,
  selectRoot,
  selectTab,
  serializePlace,
  step,
  tabFolders,
  type FilesPlaceState,
} from "../files-place";

// Suite: the Files window's place, tabs and history.
// Invariant: one click never grows the strip, no file loses its line or scroll on the way back,
// and a stored place of any release opens without loss.
// Owning layer: the pure model in lib/files-place.ts.
const EMPTY = restorePlace({ worktreeId: null, path: null });

/** `*` marks the preview tab. */
const strip = (state: FilesPlaceState) =>
  openTabs(state).map(tab => (tab.kept ? tab.path : `*${tab.path}`));

const open = (state: FilesPlaceState, ...paths: string[]) =>
  paths.reduce((next, path) => openFile(next, { path }), state);

const openKept = (state: FilesPlaceState, ...paths: string[]) =>
  paths.reduce((next, path) => openFile(next, { path, keep: true }), state);

describe("files place: tabs", () => {
  it("Should reuse the preview tab until it is kept", () => {
    const first = open(EMPTY, "a.ts", "b.ts");
    expect(strip(first)).toEqual(["*b.ts"]);
    const kept = open(keepTab(first, "b.ts"), "c.ts", "d.ts");
    expect(strip(kept)).toEqual(["b.ts", "*d.ts"]);
    expect(activePath(kept)).toBe("d.ts");
    // A file that has a tab shows in that tab, and stays kept.
    expect(strip(open(kept, "b.ts"))).toEqual(["b.ts", "*d.ts"]);
  });

  it("Should put a new tab after the active one and drop the oldest past the limit", () => {
    const three = selectTab(openKept(EMPTY, "a", "b", "c"), "a");
    expect(strip(openKept(three, "d"))).toEqual(["a", "d", "b", "c"]);

    const names = Array.from({ length: FILES_TAB_LIMIT }, (_, at) => `f${at}`);
    const full = openKept(selectTab(openKept(EMPTY, ...names), "f0"), "new");
    expect(openTabs(full)).toHaveLength(FILES_TAB_LIMIT);
    expect(strip(full).slice(0, 3)).toEqual(["f0", "new", "f2"]);
  });

  it("Should show the right neighbour of a closed tab, then the left one, then nothing", () => {
    const three = selectTab(openKept(EMPTY, "a", "b", "c"), "b");
    const right = closeTabs(three, ["b"]);
    expect(activePath(right)).toBe("c");
    const left = closeTabs(right, ["c"]);
    expect(activePath(left)).toBe("a");
    expect(closeTabs(left, ["a"]).view).toBeNull();
    // A tab in the background closes without a change on screen.
    expect(closeTabs(three, ["a"]).view).toBe(three.view);
  });

  it("Should tell equal names apart by the shortest folder", () => {
    const folders = tabFolders(["index.ts", "a/lib/index.ts", "b/lib/index.ts", "c/index.ts", "x"]);
    expect(Object.fromEntries(folders)).toEqual({
      "a/lib/index.ts": "a/lib",
      "b/lib/index.ts": "b/lib",
      "c/index.ts": "c",
    });
  });
});

describe("files place: history", () => {
  it("Should go back to the file, the line and the scroll", () => {
    const atLine = openFile(EMPTY, { path: "a", line: 40 });
    const scrolled = recordScroll(atLine, atLine.nonce, 900);
    const back = step(open(scrolled, "b"), -1);
    expect(back.view).toMatchObject({ kind: "file", path: "a", line: 40 });
    expect(back.restoreTop).toBe(900);
    expect(canStep(back, -1)).toBe(false);
    expect(activePath(step(back, 1))).toBe("b");
    // A new file cuts the way forward.
    expect(canStep(open(back, "c"), 1)).toBe(false);
  });

  it("Should record a scroll that arrives after its view left", () => {
    const first = openKept(EMPTY, "a");
    const second = recordScroll(openKept(first, "b"), first.nonce, 320);
    expect(second.restoreTop).toBeUndefined();
    expect(selectTab(second, "a").restoreTop).toBe(320);
    // A later view of the same file owns the position.
    const again = openFile(second, { path: "a", line: 5 });
    expect(openTabs(recordScroll(again, first.nonce, 10))[0]?.scrollTop).toBeUndefined();
  });

  it("Should return to a closed file with Back, in the preview tab", () => {
    const closed = closeTabs(openKept(EMPTY, "a"), ["a"]);
    expect(canStep(closed, -1)).toBe(true);
    const back = step(closed, -1);
    expect(activePath(back)).toBe("a");
    expect(strip(back)).toEqual(["*a"]);
  });

  it("Should give each open a new view, and keep the history short for the same place", () => {
    const once = open(EMPTY, "a");
    const twice = open(once, "a");
    expect(twice.view?.nonce).toBeGreaterThan(once.view?.nonce ?? 0);
    expect(canStep(twice, -1)).toBe(false);
  });

  it("Should keep the last scroll of a file that opens again at once", () => {
    const once = open(EMPTY, "a");
    const again = recordScroll(open(once, "a"), once.nonce, 480);
    expect(again.restoreTop).toBe(480);
    expect(openTabs(again)[0]?.scrollTop).toBe(480);
    // A view that goes to a line does not move from it.
    const atLine = openFile(EMPTY, { path: "a", line: 5 });
    const sameLine = openFile(atLine, { path: "a", line: 5 });
    expect(recordScroll(sameLine, atLine.nonce, 480)).toBe(sameLine);
  });
});

describe("files place: roots and requests", () => {
  it("Should keep the tabs of each root and carry the open file across", () => {
    const main = openKept(EMPTY, "a", "b");
    const worktree = selectRoot(main, "wt-1");
    expect(strip(worktree)).toEqual(["*b"]);
    expect(filesPlaceOf(worktree)).toEqual({ worktreeId: "wt-1", path: "b" });
    const back = selectRoot(open(worktree, "a"), null);
    expect(strip(back)).toEqual(["a", "b"]);
    expect(activePath(back)).toBe("a");
  });

  it("Should open a request in the preview tab at its line, and never save a folder or an outside path", () => {
    const kept = openKept(EMPTY, "a");
    const place = { worktreeId: null, path: "b" };
    const asked = requestPlace(kept, place, fileViewerTarget("b", 12));
    expect(strip(asked)).toEqual(["a", "*b"]);
    expect(asked.view).toMatchObject({ path: "b", line: 12 });
    for (const target of [outsideViewerTarget("/etc/hosts"), directoryViewerTarget("docs")]) {
      const other = requestPlace(asked, { worktreeId: null, path: null }, target);
      expect(other.view).toMatchObject({ kind: target.kind, path: target.path });
      expect(filesPlaceOf(other).path).toBeNull();
      expect(strip(other)).toEqual(["a", "*b"]);
    }
  });
});

describe("files place: storage", () => {
  it("Should read the first releases' record and keep its fields for them", () => {
    const old = JSON.stringify({ worktreeId: "wt-1", path: "docs/a.md", other: 1 });
    const state = restorePlace(parseSavedPlace(old));
    expect(filesPlaceOf(state)).toEqual({ worktreeId: "wt-1", path: "docs/a.md" });
    expect(strip(state)).toEqual(["*docs/a.md"]);
    expect(JSON.parse(serializePlace(state, old))).toEqual({
      other: 1,
      worktreeId: "wt-1",
      path: "docs/a.md",
      roots: { "wt-1": { tabs: [{ path: "docs/a.md", kept: false }] } },
    });
  });

  it("Should restore the tabs, lines and scroll of every root", () => {
    const main = openFile(openKept(EMPTY, "a"), { path: "b", line: 7 });
    const both = openKept(selectRoot(recordScroll(main, main.nonce, 64), "wt-1"), "c");
    const restored = restorePlace(parseSavedPlace(serializePlace(both, null)));
    expect(restored.roots["wt-1"]?.tabs).toEqual(both.roots["wt-1"]?.tabs);
    expect(restored.roots[""]?.tabs).toEqual([
      { path: "a", kept: true },
      { path: "b", kept: false, line: 7, scrollTop: 64 },
    ]);
    expect(activePath(restored)).toBe("c");
  });

  it("Should open a root whose id is the name of an inherited property, with its tabs", () => {
    for (const id of ["constructor", "__proto__"]) {
      const bare = restorePlace(parseSavedPlace(`{"worktreeId":"${id}","path":"a"}`));
      expect(strip(bare)).toEqual(["*a"]);
      const saved = serializePlace(openKept(bare, "b"), null);
      expect(strip(restorePlace(parseSavedPlace(saved)))).toEqual(["*a", "b"]);
    }
  });

  it("Should read a damaged record as an empty place, and skip only its bad tabs", () => {
    for (const raw of [null, "{", "[]", "3", '{"path":4,"roots":[1]}']) {
      expect(parseSavedPlace(raw)).toEqual({ worktreeId: null, path: null });
    }
    const tabs = [{ path: "a", line: -1, scrollTop: "9" }, null, { path: "" }, { path: "a" }];
    expect(parseSavedPlace(JSON.stringify({ roots: { "": { tabs } } })).roots).toEqual({
      "": { tabs: [{ path: "a", kept: false }] },
    });
  });
});
