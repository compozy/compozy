import { describe, it, expect } from "vitest";
import {
  getToolIcon,
  getToolLabel,
  getToolCompactSummary,
  humanizeToolId,
  resolveRegisteredToolName,
} from "../tool-labels";
import { resolveToolDisplay } from "../tool-display";
import { inferShellIntent } from "../tool-shell-intent";
import {
  Bot,
  FileEdit,
  FileText,
  FolderSearch,
  Globe,
  Search,
  SlidersHorizontal,
  Terminal,
  Wrench,
} from "@compozy/ui/icons";
import type { LucideIcon } from "@compozy/ui/icons";

describe("getToolIcon", () => {
  it("Should map builtin tool ids to their per-tool glyph — never the terminal fallback", () => {
    const cases: Array<[toolId: string, icon: LucideIcon]> = [
      ["Bash", Terminal],
      ["Read", FileText],
      ["Write", FileEdit],
      ["Edit", FileEdit],
      ["Grep", Search],
      ["Glob", FolderSearch],
      ["WebSearch", Globe],
    ];
    for (const [toolId, icon] of cases) {
      expect(getToolIcon(toolId)).toBe(icon);
      if (toolId !== "Bash") expect(getToolIcon(toolId)).not.toBe(Terminal);
    }
  });

  it("Should map CompozyOS native tool families from the compozy__ taxonomy", () => {
    expect(getToolIcon("compozy__edit")).toBe(FileEdit);
    expect(getToolIcon("compozy__config_set")).toBe(SlidersHorizontal);
    // Unmapped native family falls through to the generic tool glyph.
    expect(getToolIcon("compozy__deny_native")).toBe(Wrench);
    expect(getToolIcon("compozy__terminal_exec")).toBe(Terminal);
    expect(getToolIcon("compozy__terminal_open")).toBe(Terminal);
  });

  it("Should return the generic tool fallback for unknown ids", () => {
    expect(getToolIcon("SomeUnknownTool")).toBe(Wrench);
    expect(getToolIcon("")).toBe(Wrench);
  });

  it("Should use semantic input fallbacks for uncatalogued dynamic tools", () => {
    expect(getToolIcon("SomeUnknownTool", { command: "ls -la" })).toBe(Terminal);
    expect(getToolIcon("SomeUnknownTool", { file_path: "/tmp/file.txt" })).toBe(FileText);
    expect(getToolIcon("SomeUnknownTool", { filePath: "/tmp/file.txt" })).toBe(FileText);
    expect(getToolIcon("SomeUnknownTool", { pattern: "TODO" })).toBe(Search);
    expect(getToolIcon("SomeUnknownTool", { url: "https://example.com" })).toBe(Globe);
    expect(getToolIcon("SomeUnknownTool", { query: "search term" })).toBe(Globe);
    expect(getToolIcon("SomeUnknownTool", { other: true })).toBe(Wrench);
  });
});

describe("getToolLabel", () => {
  it("returns active label for known tools", () => {
    expect(getToolLabel("Read", "active")).toBe("Reading…");
    expect(getToolLabel("Bash", "active")).toBe("Running…");
    expect(getToolLabel("Edit", "active")).toBe("Editing…");
    expect(getToolLabel("Write", "active")).toBe("Writing…");
  });

  it("returns past label for known tools", () => {
    expect(getToolLabel("Read", "past")).toBe("Read file");
    expect(getToolLabel("Bash", "past")).toBe("Ran command");
    expect(getToolLabel("Grep", "past")).toBe("Searched content");
    expect(getToolLabel("compozy__terminal_exec", "past")).toBe("Used terminal");
    expect(getToolLabel("compozy__terminal_open", "past")).toBe("Opened terminal");
  });

  it("returns failure label for known tools", () => {
    expect(getToolLabel("Read", "failure")).toBe("read file");
    expect(getToolLabel("Bash", "failure")).toBe("run command");
    expect(getToolLabel("WebSearch", "failure")).toBe("search web");
  });

  it("returns fallback for unknown tool - active", () => {
    expect(getToolLabel("CustomTool", "active")).toBe("Running CustomTool…");
  });

  it("returns fallback for unknown tool - past", () => {
    expect(getToolLabel("CustomTool", "past")).toBe("Used CustomTool");
  });

  it("returns fallback for unknown tool - failure", () => {
    expect(getToolLabel("CustomTool", "failure")).toBe("use CustomTool");
  });
});

// UT-027
describe("browser step labels", () => {
  it.each([
    ["compozy__browser_open", "Opening", "Opened"],
    ["compozy__browser_navigate", "Opening", "Opened"],
  ])("Should read %s as an open of its address", (toolName, active, past) => {
    const input = { toolName, args: { url: "https://ui.example.com/radio" } };
    expect(resolveToolDisplay(input, "active", "en")).toMatchObject({
      verb: active,
      target: "ui.example.com/radio",
      fullTarget: "https://ui.example.com/radio",
    });
    expect(resolveToolDisplay(input, "past", "en")).toMatchObject({ verb: past });
    expect(resolveToolDisplay(input, "past", "pt-BR")).toMatchObject({ verb: "Abriu" });
    expect(resolveToolDisplay({ ...input, toolOutcome: "declined" }, "past", "en").verb).toBe(
      "Open page"
    );
  });

  it("Should keep a complete phrase when the call names no page", () => {
    expect(getToolLabel("compozy__browser_open", "past")).toBe("Opened page");
    expect(getToolLabel("compozy__browser_close", "past")).toBe("Closed browser tab");
    expect(getToolLabel("compozy__browser_reopen", "active")).toBe("Reopening browser tab");
    expect(getToolLabel("compozy__browser_reopen", "past")).toBe("Reopened browser tab");
  });
});

describe("humanizeToolId", () => {
  it("Should read an uncatalogued tool id as plain words, never the raw id", () => {
    expect(humanizeToolId("compozy__config_set")).toBe("config set");
    expect(humanizeToolId("mcp__github__create_issue")).toBe("create issue (Github)");
    expect(humanizeToolId("mcp__compozy__compozy__config_set")).toBe("config set");
    expect(humanizeToolId("CustomTool")).toBe("CustomTool");
    expect(getToolLabel("compozy__config_set", "past")).toBe("Used config set");
    expect(getToolLabel("mcp__github__create_issue", "active")).toBe(
      "Running create issue (Github)…"
    );
  });

  it("Should render a retired native tool id from an old session with the generic glyph and a humanized label", () => {
    expect(getToolIcon("compozy__memory_note")).toBe(Wrench);
    expect(humanizeToolId("compozy__memory_note")).toBe("memory note");
    expect(getToolLabel("compozy__memory_note", "past")).toBe("Used memory note");
  });
});

describe("resolveRegisteredToolName", () => {
  it("resolves exact identities while preserving free-form titles", () => {
    expect(resolveRegisteredToolName("Read")).toBe("Read");
    expect(resolveRegisteredToolName("Read routes.go")).toBe("Read routes.go");
    expect(resolveRegisteredToolName("Bash")).toBe("Bash");
  });

  it("returns the trimmed name for unknown tools", () => {
    expect(resolveRegisteredToolName("compozy__skill_view")).toBe("compozy__skill_view");
    expect(resolveRegisteredToolName("  custom  ")).toBe("custom");
  });

  it("returns tool for empty input", () => {
    expect(resolveRegisteredToolName("")).toBe("tool");
  });
});

describe("getToolCompactSummary", () => {
  it("extracts command from Bash input", () => {
    expect(getToolCompactSummary("Bash", { command: "ls -la" })).toBe("ls -la");
  });

  it("extracts file_path from Read input", () => {
    expect(getToolCompactSummary("Read", { file_path: "/src/index.ts" })).toBe("/src/index.ts");
  });

  it("extracts pattern from Grep input", () => {
    expect(getToolCompactSummary("Grep", { pattern: "TODO|FIXME" })).toBe("TODO|FIXME");
  });

  it("extracts pattern from Glob input", () => {
    expect(getToolCompactSummary("Glob", { pattern: "**/*.ts" })).toBe("**/*.ts");
  });

  it("extracts query from WebSearch input", () => {
    expect(getToolCompactSummary("WebSearch", { query: "React hooks" })).toBe("React hooks");
  });

  it("truncates long strings", () => {
    const longCommand = "a".repeat(100);
    const result = getToolCompactSummary("Bash", { command: longCommand });
    expect(result!.length).toBeLessThanOrEqual(80);
    expect(result!.endsWith("\u2026")).toBe(true);
  });

  it("Should summarize a terminal open by its title and never by an id or argv", () => {
    expect(getToolCompactSummary("compozy__terminal_open", { title: "dev server" })).toBe(
      "dev server"
    );
    expect(
      getToolCompactSummary("compozy__terminal_exec", { command: "bun run dev" })
    ).toBeUndefined();
  });

  it("returns undefined for unknown tools", () => {
    expect(getToolCompactSummary("UnknownTool", { data: "stuff" })).toBeUndefined();
  });

  it("returns undefined when toolInput is undefined", () => {
    expect(getToolCompactSummary("Bash")).toBeUndefined();
  });
});

// Invariant: display-only normalization is one line, grapheme-safe, and never invents tool identity.
// Owner: session presentation; canonical suite: tool-labels.
describe("provider summary presentation", () => {
  it("Should treat a script title as an unknown tool and preserve explicit native identity", () => {
    const title = "python3 - <<'PY'\n" + "print('hello')\n".repeat(30) + "PY";
    expect(getToolLabel(title, "active")).toBe("Running tool…");
    expect(getToolLabel(title, "past")).toBe("Used tool");
    expect(resolveRegisteredToolName(title)).toBe(title);
    expect(resolveRegisteredToolName("mcp__host__compozy__terminal_exec")).toBe(
      "compozy__terminal_exec"
    );
    expect(getToolLabel("Bash dependency investigation", "past")).toBe("Used tool");
  });
  it("Should normalize multiline input and truncate between complete graphemes", () => {
    const emoji = "👩🏽‍💻";
    const command = emoji.repeat(90) + "\nraw-tail";
    expect(getToolCompactSummary("Bash", { command })).toBe(emoji.repeat(79) + "…");
    expect(getToolCompactSummary("Bash", { command: "first\n\tsecond" })).toBe("first second");
    expect(command).toContain("\nraw-tail");
  });
});

describe("subagent tool labels (UT-W09)", () => {
  it("Should speak the subagent family in verbs, per tense", () => {
    expect(getToolLabel("compozy__subagent_delegate", "active")).toBe("Delegating a subagent");
    expect(getToolLabel("compozy__subagent_delegate", "past")).toBe("Delegated a subagent");
    expect(getToolLabel("compozy__subagent_capabilities", "active")).toBe(
      "Checking subagent capabilities"
    );
    expect(getToolLabel("compozy__subagent_status", "past")).toBe("Read subagent status");
    expect(getToolLabel("compozy__subagent_cancel", "past")).toBe("Canceled a subagent");
    expect(getToolIcon("compozy__subagent_delegate")).toBe(Bot);
  });
});

// Invariant: a row reads as verb + object, and its kind follows the registered
// name first, then the input shape — never a provider's display title.
describe("resolveToolDisplay", () => {
  const past = (toolName: string, args: Record<string, unknown> = {}, toolTitle?: string) =>
    resolveToolDisplay({ toolName, args, ...(toolTitle ? { toolTitle } : {}) }, "past");

  it("Should split catalogued tools into a tense-aware verb and a mono object", () => {
    expect(past("Read", { file_path: "web/src/app.tsx" })).toMatchObject({
      kind: "read",
      verb: "Read",
      target: "web/src/app.tsx",
      targetKind: "file",
    });
    expect(past("Bash", { command: "cd /repo && go test ./..." })).toMatchObject({
      kind: "command",
      verb: "Ran",
      target: "go test ./...",
      targetKind: "code",
    });
    expect(
      resolveToolDisplay({ toolName: "Grep", args: { pattern: "TODO" } }, "active")
    ).toMatchObject({ kind: "search", verb: "Searching", target: "TODO" });
  });

  it("Should infer the kind of a title-named or uncatalogued tool from its input", () => {
    expect(past("Terminal", { command: "bun test" })).toMatchObject({
      kind: "command",
      verb: "Ran",
      target: "bun test",
    });
    expect(past("Preparing file…", { file_path: "a.md", content: "# A" })).toMatchObject({
      kind: "edit",
      verb: "Wrote",
      target: "a.md",
    });
    expect(
      past("mcp__compozy-hosted-tools__compozy__skill_view", { name: "compozy" })
    ).toMatchObject({ kind: "other", verb: "Read skill" });
  });

  it("Should read simple read/list/search shell commands as that action", () => {
    expect(past("Bash", { command: "sed -n '1,40p' web/src/app.tsx" })).toMatchObject({
      kind: "read",
      verb: "Read",
      target: "web/src/app.tsx",
    });
    expect(past("Bash", { command: "ls web/src" })).toMatchObject({
      verb: "Listed",
      target: "web/src",
    });
    expect(past("Bash", { command: "rg -n TODO web | head -20" })).toMatchObject({
      kind: "search",
      target: "TODO",
    });
  });

  it("Should keep a long provider title out of the verb and bound the object", () => {
    const title = "Inspect the layout\n" + "x".repeat(400);
    const display = past(title);
    expect(display.verb).toBe("Used tool");
    expect(display.target).toBe(display.target?.slice(0, 120));
    expect(display.target).not.toContain("\n");
  });
});

describe("inferShellIntent", () => {
  it("Should stay the raw command whenever the command does more than read", () => {
    expect(inferShellIntent("cat a.ts > b.ts")).toBeNull();
    expect(inferShellIntent("cat a.ts && rm a.ts")).toBeNull();
    expect(inferShellIntent("sed -i 's/a/b/' a.ts")).toBeNull();
    expect(inferShellIntent("cat $(ls)")).toBeNull();
    expect(inferShellIntent("cat a.ts b.ts")).toBeNull();
    expect(inferShellIntent("git status")).toBeNull();
    expect(inferShellIntent("rg TODO | xargs rm")).toBeNull();
    // Write-capable options and stages never shorten to a read.
    expect(inferShellIntent("sed -n -i.bak 's/a/b/p' a.ts")).toBeNull();
    expect(inferShellIntent("sed -n 'w out.txt' a.ts")).toBeNull();
    expect(inferShellIntent("cat a.ts | sort -o b.ts")).toBeNull();
    expect(inferShellIntent("cat a.ts | uniq - b.ts")).toBeNull();
    // An option whose value could be mistaken for the pattern keeps the raw command.
    expect(inferShellIntent("rg -g '*.ts' TODO web")).toBeNull();
    // An inherited property name is not a command and never throws.
    expect(inferShellIntent("constructor --help")).toBeNull();
    expect(inferShellIntent("cat a.ts | toString -x")).toBeNull();
  });

  it("Should parse each command's options so the object is the real file or pattern", () => {
    expect(inferShellIntent("rg 404 web")).toEqual({ action: "search", target: "404" });
    expect(inferShellIntent("head -n 20 a.ts")).toEqual({ action: "read", target: "a.ts" });
    expect(inferShellIntent("sed -n '3,$p' a.ts")).toEqual({ action: "read", target: "a.ts" });
    expect(inferShellIntent("rg -n TODO web | head -20")).toEqual({
      action: "search",
      target: "TODO",
    });
  });
});

describe("session message tool labels (agent collaboration S3)", () => {
  it("Should name compozy__session_prompt as sending a message, never the generic fallback", () => {
    expect(getToolLabel("compozy__session_prompt", "active")).toBe("Sending a message");
    expect(getToolLabel("compozy__session_prompt", "past")).toBe("Sent a message");
  });
});

describe("canonical tool presentation", () => {
  it("uses product verbs in each locale and preserves authored copy", () => {
    expect(getToolLabel("compozy__worktree_create", "past", "en")).toBe("Created worktree");
    expect(getToolLabel("compozy__worktree_create", "past", "pt-BR")).toBe("Criou a worktree");
    expect(getToolLabel("compozy__session_export", "active", "pt-BR")).toBe(
      "Usando session export"
    );
    expect(getToolLabel("compozy__session_export", "past", "en")).toBe("Used session export");
    expect(getToolLabel("compozy__session_export", "declined", "en")).toBe("Use session export");
    const call = {
      toolName: "MCP Tool",
      mcpServer: "github",
      mcpTool: "create_issue",
      toolTarget: "issue-1",
    };
    expect(resolveToolDisplay(call, "past", "en")).toMatchObject({
      verb: "Used create issue",
      target: "issue-1",
    });
    expect(
      resolveToolDisplay(
        { ...call, toolPresentation: { source: "descriptor", label: "File ticket" } },
        "past",
        "pt-BR"
      ).verb
    ).toBe("File ticket");
    expect(
      resolveToolDisplay({ toolName: "unknown", toolCategory: "delete" }, "past", "pt-BR").verb
    ).toBe("Removeu");
    expect(
      resolveToolDisplay(
        { toolName: "unknown", canonicalToolId: "Move", toolOutcome: "timed_out" },
        "past",
        "en"
      ).verb
    ).toBe("Move");
  });
  it.each([
    ["rg TODO | head -n 20", "Searched", "TODO"],
    ["rg TODO && echo done", "Ran", "rg TODO && echo done"],
    ["cat foo > bar", "Ran", "cat foo > bar"],
    ['python3 -c "\nprint(1)"', "Ran", 'python3 -c "…"'],
  ])("retains the intended target for %s", (command, verb, target) => {
    expect(
      resolveToolDisplay(
        { toolName: "Terminal", canonicalToolId: "Bash", args: { command }, toolOutcome: "failed" },
        "past",
        "en"
      )
    ).toMatchObject({ verb, target });
  });
});
