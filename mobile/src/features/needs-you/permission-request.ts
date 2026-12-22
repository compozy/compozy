import type { PermissionRequest } from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_needs_you";

import { pluralForm } from "@/lib/plural";

import { diffLines, replacedLines, splitLines, type DiffLine } from "./line-diff";
import { commandLine, isTerminalExec, isTerminalOpen } from "./terminal-request";

/** What the tool will do, in the form that the card shows (US-018.AC-1). */
export type PermissionSubject =
  | { kind: "command"; text: string }
  | {
      kind: "change";
      path: string;
      lines: readonly DiffLine[];
      added: number;
      removed: number;
      /** The tool replaces the whole file, so the old text is not in the request. */
      wholeFile: boolean;
      /** The tool replaces each match of the old text. */
      everyMatch: boolean;
    }
  /** The tool input as text. */
  | { kind: "text"; text: string }
  /** The file of a request without an input. What the tool does to it is not known. */
  | { kind: "resource"; text: string };

const PATH_KEYS = ["file_path", "path"];
const BEFORE_KEYS = ["old_string", "old_text", "oldText"];
const AFTER_KEYS = ["new_string", "new_text", "newText"];
/** The card shows these, or they do not change what the command does. */
const COMMAND_KEYS = [
  "command",
  "args",
  "cwd",
  "workdir",
  "risk",
  "description",
  "timeout",
  "run_in_background",
  "yield_ms",
  "visible",
  "output",
];

/** False when the input has a field that the card would hide. */
function hasOnly(input: Record<string, unknown>, keys: readonly string[]): boolean {
  const known = new Set(keys);
  return Object.entries(input).every(
    ([key, value]) => value === null || value === undefined || known.has(key)
  );
}

function text(input: Record<string, unknown>, ...keys: string[]): string | null {
  for (const key of keys) {
    const value = input[key];
    if (typeof value === "string") return value;
  }
  return null;
}

interface Replacement {
  before: string;
  after: string;
  everyMatch: boolean;
}

function replacement(input: unknown, otherKeys: readonly string[] = []): Replacement | null {
  if (typeof input !== "object" || input === null) return null;
  const record = input as Record<string, unknown>;
  if (!hasOnly(record, [...otherKeys, ...BEFORE_KEYS, ...AFTER_KEYS, "replace_all"])) return null;
  const before = text(record, ...BEFORE_KEYS);
  const after = text(record, ...AFTER_KEYS);
  if (before === null || after === null) return null;
  return { before, after, everyMatch: record.replace_all === true };
}

/** All replacements of a file tool. Null when one has an unknown form, so no part is hidden. */
function replacements(input: Record<string, unknown>): Replacement[] | null {
  const list = Array.isArray(input.edits) && hasOnly(input, [...PATH_KEYS, "edits"]);
  const items = list
    ? (input.edits as unknown[]).map(edit => replacement(edit))
    : [replacement(input, PATH_KEYS)];
  const known = items.filter(item => item !== null);
  return known.length > 0 && known.length === items.length ? known : null;
}

function fileChange(input: Record<string, unknown>): PermissionSubject | null {
  const path = text(input, ...PATH_KEYS)?.trim();
  if (!path) return null;
  const edits = replacements(input);
  if (!edits && !hasOnly(input, [...PATH_KEYS, "content"])) return null;
  const content = edits ? null : text(input, "content");
  if (!edits && content === null) return null;
  const diff = edits
    ? edits.flatMap((edit, index) => [
        ...diffLines("gap", index === 0 ? [] : [""]),
        ...replacedLines(edit.before, edit.after),
      ])
    : diffLines("added", splitLines(content ?? ""));
  return {
    kind: "change",
    path,
    lines: diff,
    added: diff.filter(line => line.kind === "added").length,
    removed: diff.filter(line => line.kind === "removed").length,
    wholeFile: !edits,
    everyMatch: edits?.some(edit => edit.everyMatch) ?? false,
  };
}

/** The complete tool input, for a form that this file does not know. */
function rawInput(input: Record<string, unknown>): PermissionSubject | null {
  return Object.keys(input).length > 0
    ? { kind: "text", text: JSON.stringify(input, null, 2) }
    : null;
}

/**
 * Describes a permission request. Null when the transcript request is not loaded, because the
 * pending interaction alone does not carry the input. A form that this file does not know shows
 * as the raw input, never as a guess. So does a known form with a field that the card would hide.
 */
export function describePermission(request: PermissionRequest | null): PermissionSubject | null {
  if (!request) return null;
  const { toolInput } = request;
  const { command } = toolInput;
  if (typeof command === "string" && command.trim() !== "") {
    const line = hasOnly(toolInput, COMMAND_KEYS) ? commandLine(command, toolInput.args) : null;
    return line ? { kind: "command", text: line } : rawInput(toolInput);
  }
  return fileChange(toolInput) ?? rawInput(toolInput) ?? requestResource(request);
}

/** The computer sends the title of the tool as the resource when the request names no file. */
function requestResource({ resource, toolName }: PermissionRequest): PermissionSubject | null {
  const name = resource.trim();
  return name !== "" && name !== toolName.trim() ? { kind: "resource", text: name } : null;
}

/** The card shows all that the person allows. If not, it says so and has no main action. */
export function detailsShown(
  request: PermissionRequest | null,
  subject: PermissionSubject | null,
  tool: string
): boolean {
  if (!request) return false;
  // To open a terminal needs no input, so its request is complete without one.
  if (!subject) return isTerminalOpen(tool);
  return subject.kind !== "resource";
}

/** Folder where a command runs, when the request names it. */
export function permissionFolder(request: PermissionRequest | null): string | null {
  if (!request) return null;
  return text(request.toolInput, "cwd", "workdir")?.trim() || null;
}

type Words = (inputs: Record<string, never>, options: { locale: Locale }) => string;

/** Plain words for the tools that every agent names the same way. */
const TOOL_TITLES: Record<string, Words> = {
  Bash: m.mobile_needs_you_tool_run_command,
  Read: m.mobile_needs_you_tool_read_file,
  Write: m.mobile_needs_you_tool_write_file,
  Edit: m.mobile_needs_you_tool_change_file,
  NotebookEdit: m.mobile_needs_you_tool_change_notebook,
  Grep: m.mobile_needs_you_tool_search_files,
  Glob: m.mobile_needs_you_tool_find_files,
  WebFetch: m.mobile_needs_you_tool_open_web_page,
  WebSearch: m.mobile_needs_you_tool_search_web,
  Task: m.mobile_needs_you_tool_start_subagent,
  Agent: m.mobile_needs_you_tool_start_subagent,
  ExitPlanMode: m.mobile_needs_you_tool_start_plan,
};

const TOOL_ID = /^[\w.:-]+$/;

/** "mcp__linear__create_issue" reads "Use create issue (Linear)". */
function toolIdTitle(id: string, locale: Locale): string {
  const [prefix, server, ...rest] = id.split("__");
  const fromServer = prefix === "mcp" && server !== undefined && rest.length > 0;
  const name = fromServer ? rest.join(" ") : id.replace(/^compozy__/, "");
  const tool = name.replace(/[_-]+/g, " ").replace(/\s+/g, " ").trim();
  if (!fromServer) return m.mobile_needs_you_tool_use({ tool }, { locale });
  return m.mobile_needs_you_tool_use_from(
    { tool, server: `${server.charAt(0).toUpperCase()}${server.slice(1)}` },
    { locale }
  );
}

/** What the agent asks for, in plain words. A title that the agent wrote stays as it is. */
export function permissionTitle(
  tool: string,
  subject: PermissionSubject | null,
  locale: Locale
): string {
  if (isTerminalOpen(tool)) return m.mobile_needs_you_tool_open_terminal({}, { locale });
  if (subject?.kind === "command" || isTerminalExec(tool)) {
    return m.mobile_needs_you_tool_run_command({}, { locale });
  }
  if (subject?.kind === "change") {
    return subject.wholeFile
      ? m.mobile_needs_you_tool_write_file({}, { locale })
      : m.mobile_needs_you_tool_change_file({}, { locale });
  }
  const known = TOOL_TITLES[tool];
  if (known) return known({}, { locale });
  const plain = tool.replace(/`/g, "").trim();
  if (plain === "" || plain === "unknown") {
    return m.mobile_needs_you_tool_use_tool({}, { locale });
  }
  return TOOL_ID.test(plain) ? toolIdTitle(plain, locale) : plain;
}

/**
 * The words of the agent under the title. Null when they only repeat the title, the command, or
 * the file, and when they are the ID of a tool.
 */
export function permissionNote(agentTitle: string, subject: PermissionSubject | null) {
  const plain = agentTitle.replace(/`/g, "").trim();
  // Without a command or a change, the title of the card already has these words.
  if (subject?.kind !== "command" && subject?.kind !== "change") return null;
  if (TOOL_ID.test(plain)) return null;
  const shown = subject.kind === "change" ? subject.path : subject.text;
  return shown.includes(plain) || plain.includes(shown) ? null : plain;
}

type FileChange = Extract<PermissionSubject, { kind: "change" }>;

const added = (count: number, locale: Locale) =>
  pluralForm(count, locale) === "one"
    ? m.mobile_needs_you_lines_added_one({ count }, { locale })
    : m.mobile_needs_you_lines_added_other({ count }, { locale });

const removed = (count: number, locale: Locale) =>
  pluralForm(count, locale) === "one"
    ? m.mobile_needs_you_lines_removed_one({ count }, { locale })
    : m.mobile_needs_you_lines_removed_other({ count }, { locale });

/** "2 lines added, 1 line removed". */
export function changeSummary(change: FileChange, locale: Locale): string {
  if (change.wholeFile) {
    const count = change.added;
    return pluralForm(count, locale) === "one"
      ? m.mobile_needs_you_writes_lines_one({ count }, { locale })
      : m.mobile_needs_you_writes_lines_other({ count }, { locale });
  }
  const parts = [
    change.added > 0 && added(change.added, locale),
    change.removed > 0 && removed(change.removed, locale),
  ].filter(Boolean);
  if (parts.length === 0) parts.push(m.mobile_needs_you_no_changed_lines({}, { locale }));
  if (change.everyMatch) parts.push(m.mobile_needs_you_in_every_match({}, { locale }));
  return parts.join(", ");
}

/** Screen rows that monospaced text fills when it wraps at spaces in `columns` characters. */
export function wrappedLineCount(value: string, columns: number): number {
  const width = Math.max(1, Math.floor(columns));
  let count = 0;
  for (const line of value.split("\n")) {
    let used = 0;
    count += 1;
    for (const word of line.split(" ")) {
      const space = used === 0 ? 0 : 1;
      if (used + space + word.length <= width) {
        used += space + word.length;
        continue;
      }
      if (used > 0) count += 1;
      const extraRows = Math.max(0, Math.ceil(word.length / width) - 1);
      count += extraRows;
      used = word.length - extraRows * width;
    }
  }
  return count;
}
