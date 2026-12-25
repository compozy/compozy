// Suite: terminal text boundaries. Only explicit local actions can turn printed text into
// a URL or a Files target. A file drop is one quoted input, never a command submission.
import { describe, expect, it, vi } from "vitest";

import {
  terminalDirectoryLabel,
  terminalDirectoryTarget,
  terminalFileRoot,
  terminalFileTarget,
  terminalLinks,
} from "../terminal-links";
import {
  containsTerminalControl,
  pasteNeedsConfirmation,
  pastePreview,
  quoteTerminalPath,
  terminalDropText,
} from "../terminal-paste";

const root = { root: "/work/atlas", worktreeId: null, windows: false };

describe("terminal links", () => {
  it("Should reveal the project root or an in-project directory without accepting sibling prefixes", () => {
    const folder = terminalDirectoryTarget(root, "/work/atlas/src/app shell");
    expect(folder).toEqual({ path: "src/app shell", worktreeId: null });
    expect(terminalDirectoryLabel("/work/atlas/src/app shell", folder)).toBe("src/app shell");
    expect(terminalDirectoryTarget(root, "/work/atlas/")).toEqual({ path: "", worktreeId: null });
    expect(terminalDirectoryTarget(root, "/work/atlas-old")).toBeNull();
    expect(terminalDirectoryTarget(root, "/work/atlas/../../etc")).toBeNull();
    expect(terminalDirectoryTarget(root, "/work/atlas/unsafe\npath")).toBeNull();
    expect(terminalDirectoryTarget(null, "/work/atlas")).toBeNull();
  });

  it("Should keep punctuation outside links and open only explicit HTTP destinations", () => {
    const open = vi.fn();
    vi.stubGlobal("window", { open });
    try {
      const line =
        "See (https://example.org/a(b)). http://localhost:3000/ javascript:bad() file:///tmp/test.ts";
      const links = terminalLinks(line, "en");
      expect(links.map(link => line.slice(link.start, link.end))).toEqual([
        "https://example.org/a(b)",
        "http://localhost:3000/",
      ]);
      expect(open).not.toHaveBeenCalled();
      links[0]!.open();
      expect(open).toHaveBeenCalledWith(
        "https://example.org/a(b)",
        "_blank",
        "noopener,noreferrer"
      );
      expect(
        terminalLinks("https://user:pwd@host/ ftp://host/path https://bad\\host", "en")
      ).toHaveLength(0);
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("Should resolve locations from the current directory and stay in the launch checkout", () => {
    const open = vi.fn();
    const files = { root, cwd: "/work/atlas/src", open };
    const links = terminalLinks(
      "at (./main.ts:12:4) ../README.md:3 ../../secret.ts:2 /work/atlas-old/src.ts:7",
      "en",
      files
    );
    expect(links).toHaveLength(2);
    links[0]!.open();
    expect(open).toHaveBeenCalledWith(
      { path: "src/main.ts", line: 12, column: 4, worktreeId: null },
      "./main.ts:12:4"
    );
    expect(terminalFileTarget("../oops.ts:2", root, root.root)).toBeNull();
    expect(terminalFileTarget("//other/src.ts:3", root, root.root)).toBeNull();
    expect(terminalFileTarget("x.ts:0:3", root, root.root)).toBeNull();
  });

  it("Should require the live directory only for relative file locations", () => {
    const open = vi.fn();
    const links = terminalLinks("./relative.ts:8 /work/atlas/root.ts:4 https://example.org", "en", {
      root,
      open,
    });
    expect(links).toHaveLength(2);
    links[0]!.open();
    expect(open).toHaveBeenCalledWith(
      expect.objectContaining({ path: "root.ts", line: 4 }),
      "/work/atlas/root.ts:4"
    );
    expect(terminalFileTarget("./relative.ts:8", root, "/work/outside")).toBeNull();
    expect(terminalFileTarget("./relative.ts:8", root, "/work/atlas/ src ")).toMatchObject({
      path: " src /relative.ts",
      line: 8,
    });
  });

  it("Should keep the worktree and profile and recognize a Windows drive", () => {
    const checkout = { id: "wt-a", label: "API", profile: "work", path: "C:\\work\\feature" };
    const project = { workspaceRoot: "C:\\work\\project", terminalWorktrees: [checkout] };
    const terminal = { cwd: "C:\\work\\feature\\src", profile_name: "work" };
    const scope = terminalFileRoot(terminal, project);
    expect(scope).toEqual({ root: checkout.path, windows: true, worktreeId: "wt-a" });
    expect(
      terminalFileTarget("c:\\work\\feature\\entry.ts:8:1", scope!, terminal.cwd)
    ).toMatchObject({ path: "entry.ts", line: 8, column: 1 });
    expect(terminalFileRoot({ ...terminal, profile_name: "other" }, project)).toBeNull();
  });
});

describe("terminal input boundaries", () => {
  it("Should quote a drop for the destination shell without appending a newline", () => {
    expect(quoteTerminalPath("a b'c", "/bin/zsh")).toBe("'a b'\\''c'");
    for (const quote of ["'", "‘", "’", "‚", "‛"]) {
      expect(quoteTerminalPath("a" + quote + "b", "pwsh.exe")).toBe("'a" + quote + quote + "b'");
      expect(quoteTerminalPath("a" + quote + "b", "powershell")).toBe("'a" + quote + quote + "b'");
    }
    expect(quoteTerminalPath("a'b", "fish")).toBe("'a\\'b'");
    expect(quoteTerminalPath("a & b", "C:\\Windows\\cmd.exe")).toBe('"a & b"');
    expect(quoteTerminalPath("%TEMP%", "cmd.exe")).toBeNull();
    expect(quoteTerminalPath("a\rb", "bash")).toBeNull();
    const drop = { files: [], getData: () => "file:///work/file%201.txt\r\nfile:///work/test.txt" };
    expect(terminalDropText(drop, "bash")).toBe("'/work/file 1.txt' '/work/test.txt'");
    expect(terminalDropText({ ...drop, getData: () => "file://server/share" }, "bash")).toBeNull();
  });

  it("Should require confirmation for line breaks and large pastes and bound the preview", () => {
    expect(pasteNeedsConfirmation("git status")).toBe(false);
    expect(pasteNeedsConfirmation("git status\r")).toBe(true);
    expect(pasteNeedsConfirmation("a".repeat(1024))).toBe(true);
    expect(containsTerminalControl("text\x1b[201~")).toBe(true);
    const value = pastePreview("a\r\nb\rc\n" + "x".repeat(2048));
    expect(value).toMatchObject({ lines: 4, truncated: true });
    expect(value.preview.length).toBeLessThanOrEqual(600);
  });
});
