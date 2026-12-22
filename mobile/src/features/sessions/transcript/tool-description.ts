import { commandPreview, inferShellIntent } from "@compozy/client-core";
import * as m from "@compozy/i18n/messages/mobile_tools";

import type { TranscriptMessagePart } from "@/data/sessions";

import { humanizeToolName, isExternalTool, isNativeTool, toolWords } from "./tool-identity";
import type { ToolWords } from "./tool-words";
import { firstText, textOf, type UnknownRecord } from "./values";

/** What a call does. It picks the glyph of its line. */
export type ToolKind =
  | "command"
  | "read"
  | "list"
  | "search"
  | "edit"
  | "web"
  | "agent"
  | "skill"
  | "plug"
  | "other";

export interface ToolDescription {
  kind: ToolKind;
  verb: ToolWords;
  /** What the call works on, short enough for one line. */
  target: string | null;
  /** The target before the cut. It is the identity of a file. */
  fullTarget: string | null;
  targetKind: "file" | "code" | "text";
}

const VERB = {
  run: {
    active: m.mobile_tools_run_active,
    past: m.mobile_tools_run_past,
    declined: m.mobile_tools_run_declined,
  },
  read: {
    active: m.mobile_tools_read_active,
    past: m.mobile_tools_read_past,
    declined: m.mobile_tools_read_declined,
  },
  list: {
    active: m.mobile_tools_list_active,
    past: m.mobile_tools_list_past,
    declined: m.mobile_tools_list_declined,
  },
  search: {
    active: m.mobile_tools_search_active,
    past: m.mobile_tools_search_past,
    declined: m.mobile_tools_search_declined,
  },
  find: {
    active: m.mobile_tools_find_active,
    past: m.mobile_tools_find_past,
    declined: m.mobile_tools_find_declined,
  },
  searchWeb: {
    active: m.mobile_tools_search_web_active,
    past: m.mobile_tools_search_web_past,
    declined: m.mobile_tools_search_web_declined,
  },
  fetch: {
    active: m.mobile_tools_fetch_active,
    past: m.mobile_tools_fetch_past,
    declined: m.mobile_tools_fetch_declined,
  },
  edit: {
    active: m.mobile_tools_edit_active,
    past: m.mobile_tools_edit_past,
    declined: m.mobile_tools_edit_declined,
  },
  write: {
    active: m.mobile_tools_write_active,
    past: m.mobile_tools_write_past,
    declined: m.mobile_tools_write_declined,
  },
  delete: {
    active: m.mobile_tools_delete_active,
    past: m.mobile_tools_delete_past,
    declined: m.mobile_tools_delete_declined,
  },
  move: {
    active: m.mobile_tools_move_active,
    past: m.mobile_tools_move_past,
    declined: m.mobile_tools_move_declined,
  },
  agent: {
    active: m.mobile_tools_run_agent_active,
    past: m.mobile_tools_run_agent_past,
    declined: m.mobile_tools_run_agent_declined,
  },
  skill: {
    active: m.mobile_tools_load_skill_active,
    past: m.mobile_tools_load_skill_past,
    declined: m.mobile_tools_load_skill_declined,
  },
  use: {
    active: m.mobile_tools_use_active,
    past: m.mobile_tools_use_past,
    declined: m.mobile_tools_use_declined,
  },
  useTool: {
    active: m.mobile_tools_use_tool_active,
    past: m.mobile_tools_use_tool_past,
    declined: m.mobile_tools_use_tool_declined,
  },
} as const satisfies Record<string, ToolWords>;

/** "Using search code (Github)": a tool that has only its name. */
function useNamed(name: string): ToolWords {
  return {
    active: (_, { locale }) => m.mobile_tools_use_name_active({ name }, { locale }),
    past: (_, { locale }) => m.mobile_tools_use_name_past({ name }, { locale }),
    declined: (_, { locale }) => m.mobile_tools_use_name_declined({ name }, { locale }),
    tried: (_, { locale }) => m.mobile_tools_use_name_tried({ name }, { locale }),
  };
}

/** The label that the tool gives itself. It is the same in each tense and in each language. */
function ownLabel(label: string): ToolWords {
  const text = () => label;
  return { active: text, past: text, declined: text };
}

const TARGET_LIMIT = 120;
const PATH_TAIL = 3;
const COMMAND_FIELDS = ["command", "cmd", "CommandLine"];
const PATH_FIELDS = [
  "file_path",
  "filePath",
  "notebook_path",
  "path",
  "Path",
  "AbsolutePath",
  "TargetFile",
];
const FOLDER_FIELDS = ["dir", "directory", "dir_path"];
const LISTING_TOOLS = new Set(["list_directory", "list_dir", "ls"]);

/** A long path keeps its last segments: `…/internal/partners/import.go`. */
function compactPath(path: string): string {
  const segments = path.split("/").filter(Boolean);
  return segments.length <= PATH_TAIL ? path : `…/${segments.slice(-PATH_TAIL).join("/")}`;
}

function oneLine(text: string): string {
  const line = text.replace(/\s+/gu, " ").trim();
  return line.length > TARGET_LIMIT ? `${line.slice(0, TARGET_LIMIT - 1)}…` : line;
}

function toolDescription(
  kind: ToolKind,
  verb: ToolWords,
  target: string | null,
  targetKind: ToolDescription["targetKind"] = "code"
): ToolDescription {
  const shown = target && targetKind === "file" ? compactPath(target) : target;
  return { kind, verb, target: shown && oneLine(shown), fullTarget: target, targetKind };
}

/** A shell command that only reads, lists, or searches says so. */
function describeCommand(command: string): ToolDescription {
  const intent = inferShellIntent(command);
  switch (intent?.action) {
    case "read":
      return toolDescription("read", VERB.read, intent.target, "file");
    case "list":
      return toolDescription("list", VERB.list, intent.target, "file");
    case "search":
      return toolDescription("search", VERB.search, intent.target);
    default:
      return toolDescription("command", VERB.run, commandPreview(command));
  }
}

function describeRegistered(name: string, input: UnknownRecord): ToolDescription | null {
  const path = () => firstText(input, ...PATH_FIELDS);
  switch (name) {
    case "Bash": {
      const command = firstText(input, ...COMMAND_FIELDS);
      return command ? describeCommand(command) : toolDescription("command", VERB.run, null);
    }
    case "Read":
      return toolDescription("read", VERB.read, path(), "file");
    case "Write":
      return toolDescription("edit", VERB.write, path(), "file");
    case "Edit":
    case "NotebookEdit":
      return toolDescription("edit", VERB.edit, path(), "file");
    case "Delete":
      return toolDescription("edit", VERB.delete, path(), "file");
    case "Move": {
      const ends = [
        firstText(input, "source", "from") ?? path(),
        firstText(input, "destination", "to"),
      ];
      return toolDescription("edit", VERB.move, ends.filter(Boolean).join(" → ") || null, "text");
    }
    case "Grep":
      return toolDescription("search", VERB.search, textOf(input.pattern));
    case "Glob":
      return toolDescription("search", VERB.find, textOf(input.pattern));
    case "WebSearch":
      return toolDescription("web", VERB.searchWeb, textOf(input.query), "text");
    case "WebFetch":
      return toolDescription("web", VERB.fetch, textOf(input.url));
    case "Task":
    case "Agent":
      return toolDescription(
        "agent",
        VERB.agent,
        firstText(input, "description", "prompt"),
        "text"
      );
    case "Skill":
      return toolDescription("skill", VERB.skill, firstText(input, "skill", "name"));
    default:
      return null;
  }
}

/** A tool with no known name says what its input shows. */
function describeByInput(name: string, input: UnknownRecord): ToolDescription | null {
  const command = firstText(input, "command", "cmd");
  if (command) return describeCommand(command);
  const path = firstText(input, ...PATH_FIELDS);
  if (path) {
    if ("old_string" in input || "new_string" in input || "edits" in input) {
      return toolDescription("edit", VERB.edit, path, "file");
    }
    return "content" in input
      ? toolDescription("edit", VERB.write, path, "file")
      : toolDescription("read", VERB.read, path, "file");
  }
  const pattern = textOf(input.pattern);
  if (pattern) return toolDescription("search", VERB.search, pattern);
  const url = textOf(input.url);
  return url && /fetch|browse|open|url/iu.test(name)
    ? toolDescription("web", VERB.fetch, url)
    : null;
}

const NATIVE_KIND: readonly (readonly [RegExp, ToolKind])[] = [
  [/^compozy__terminal/u, "command"],
  [/^compozy__(?:browser|marketplace)/u, "web"],
  [/^compozy__(?:agent|subagent|session|swarm)/u, "agent"],
  [/^compozy__skill/u, "skill"],
];

function describeNative(name: string, input: UnknownRecord): ToolDescription {
  const kind = NATIVE_KIND.find(([pattern]) => pattern.test(name))?.[1] ?? "other";
  const verb = toolWords(name) ?? useNamed(humanizeToolName(name));
  const titled = name === "compozy__terminal_exec" || name === "compozy__terminal_open";
  return toolDescription(kind, verb, titled ? firstText(input, "title", "command") : null, "text");
}

function describeByName(part: TranscriptMessagePart, name: string): ToolDescription {
  // A free-form title ("Run the migration") is what the call works on, and never its verb.
  if (!/^[\w:.-]{1,80}$/u.test(name)) {
    return toolDescription("other", VERB.useTool, name, "text");
  }
  const title = part.title?.trim();
  return title && title !== name && title !== "tool"
    ? toolDescription("other", VERB.useTool, title, "text")
    : toolDescription("other", VERB.use, humanizeToolName(name), "text");
}

function isFolderListing(part: TranscriptMessagePart, name: string, input: UnknownRecord): boolean {
  if (name === "Bash") return false;
  if (LISTING_TOOLS.has(part.toolName?.trim().toLowerCase() ?? "")) return true;
  return (
    name === "Glob" &&
    !textOf(input.pattern) &&
    Boolean(firstText(input, ...PATH_FIELDS, ...FOLDER_FIELDS) ?? part.toolTarget)
  );
}

function describeCall(
  part: TranscriptMessagePart,
  name: string,
  input: UnknownRecord,
  target: string | null
): ToolDescription {
  if (isNativeTool(name)) return describeNative(name, input);
  if (isExternalTool(part, name)) {
    const readable = humanizeToolName(part.mcpTool?.replace(/^ext__/u, "") || name);
    return toolDescription("plug", useNamed(readable), null);
  }
  if (isFolderListing(part, name, input)) {
    const folder = target ?? firstText(input, ...PATH_FIELDS, ...FOLDER_FIELDS);
    return toolDescription("list", VERB.list, folder, "file");
  }
  const command = firstText(input, ...COMMAND_FIELDS);
  const registered = describeRegistered(
    name,
    name === "Bash" && !command && target ? { command: target } : input
  );
  if (registered) return registered;
  const words = toolWords(name);
  if (words) return toolDescription("other", words, null);
  return describeByInput(name, input) ?? describeByName(part, name);
}

const FILE_TOOLS = new Set(["Read", "Edit", "Write", "Delete", "NotebookEdit"]);

/** Reads what a call does and what it works on. The words are the web transcript's words. */
export function describeTool(
  part: TranscriptMessagePart,
  name: string,
  input: UnknownRecord
): ToolDescription {
  const target = textOf(part.toolTarget) ?? textOf(part.toolPresentation?.preview);
  const base = describeCall(part, name, input, target);
  const label = textOf(part.toolPresentation?.label);
  const verb =
    part.toolPresentation?.source === "descriptor" && label ? ownLabel(label) : base.verb;
  // A command that reads as "Read import.go" keeps that target. The raw command is one tap away.
  const inferred = name === "Bash" && base.kind !== "command";
  if (!target || inferred) return { ...base, verb };
  if (base.kind === "list" || FILE_TOOLS.has(name)) {
    return toolDescription(base.kind, verb, target, "file");
  }
  const shown = base.kind === "command" ? commandPreview(target) : target;
  return toolDescription(base.kind, verb, shown, base.targetKind);
}
