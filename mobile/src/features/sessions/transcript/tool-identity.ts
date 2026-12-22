import type { TranscriptMessagePart } from "@/data/sessions";

import { TOOL_WORDS, type ToolWords } from "./tool-words";
import { isRecord, type UnknownRecord } from "./values";

const NATIVE_PREFIX = "compozy__";
/** A hosted MCP name wraps the native one: `mcp__<server>__compozy__terminal_exec`. */
const HOSTED_NATIVE_TOOL = /^mcp__.+?__(compozy__[a-z0-9_]+)$/;

/** Tools whose words come from another tool that does the same. */
const SAME_WORDS: Readonly<Record<string, string>> = {
  compozy__session_spawn: "compozy__session_create",
  compozy__browser_open: "compozy__browser_navigate",
  compozy__browser_get: "compozy__browser_snapshot",
  compozy__browser_screenshot: "compozy__browser_save_screenshot",
  compozy__clarify: "AskUserQuestion",
  compozy__todo_write: "compozy__plan_update",
  compozy__swarm_member_add: "compozy__swarm_add_member",
  compozy__automation_triggers_create: "compozy__automation_jobs_create",
  compozy__automation_triggers_list: "compozy__automation_jobs_list",
  compozy__automation_triggers_update: "compozy__automation_jobs_update",
  compozy__automation_triggers_delete: "compozy__automation_jobs_delete",
};

/** The registered tool for the category that a coding agent reports. */
const NAME_OF_CATEGORY: Readonly<Record<string, string>> = {
  execute: "Bash",
  command: "Bash",
  read: "Read",
  edit: "Edit",
  write: "Write",
  delete: "Delete",
  move: "Move",
  search: "Grep",
  web: "WebFetch",
  fetch: "WebFetch",
  subagent: "Agent",
  agent: "Agent",
  task: "TodoWrite",
  think: "Think",
};

/** Terminals that the agent opened for the user to see. They never fold into other work. */
const VISIBLE_TERMINALS = new Set(["compozy__terminal_exec", "compozy__terminal_open"]);

export function isToolPart(part: TranscriptMessagePart): boolean {
  return part.type === "dynamic-tool" || part.type.startsWith("tool-");
}

export function toolPartName(part: TranscriptMessagePart): string {
  return part.toolName?.trim() || (part.type.startsWith("tool-") ? part.type.slice(5) : "tool");
}

function registeredName(name: string): string {
  const trimmed = name.trim().replace(/^mcp\.compozy-hosted-tools\.(?=compozy__)/u, "");
  return HOSTED_NATIVE_TOOL.exec(trimmed)?.[1] ?? trimmed;
}

/** One name for one tool, whatever name and category the coding agent used. */
export function toolIdentity(part: TranscriptMessagePart): string {
  const name = registeredName(part.canonicalToolId || toolPartName(part));
  if (part.canonicalToolId || /^(?:compozy|mcp|ext)__/u.test(name)) return name;
  if (part.mcpTool) return part.mcpTool;
  const category = part.toolCategory || part.toolKind || "";
  if (category === "search" && (name === "Glob" || name === "WebSearch")) return name;
  return NAME_OF_CATEGORY[category] ?? name;
}

export function isNativeTool(name: string): boolean {
  return name.startsWith(NATIVE_PREFIX);
}

/** A tool of an MCP server or an extension, and not of CompozyOS. */
export function isExternalTool(part: TranscriptMessagePart, name: string): boolean {
  if (isNativeTool(name)) return false;
  return part.toolCategory === "mcp" || Boolean(part.mcpServer) || /^(?:mcp|ext)__/u.test(name);
}

export function isVisibleTerminal(name: string): boolean {
  return VISIBLE_TERMINALS.has(name);
}

/** The words of a registered tool, or null for a tool that the catalog does not know. */
export function toolWords(name: string): ToolWords | null {
  const key = Object.hasOwn(SAME_WORDS, name) ? SAME_WORDS[name]! : name;
  return Object.hasOwn(TOOL_WORDS, key) ? TOOL_WORDS[key]! : null;
}

/** `compozy__config_set` reads "config set", and `mcp__github__search_code` "search code (Github)". */
export function humanizeToolName(name: string): string {
  const words = (text: string) => text.replaceAll(/[_-]+/gu, " ").trim();
  if (name.startsWith("mcp__")) {
    const [server = "", ...rest] = name.slice(5).split("__");
    if (rest.length === 0) return words(server) || name;
    return `${words(rest.join(" "))} (${server.charAt(0).toUpperCase()}${words(server.slice(1))})`;
  }
  return words(name.replace(/^(?:compozy|ext)__/u, "")) || name;
}

const WRAPPER_NAMES = new Set([
  "ServerName",
  "serverName",
  "server_name",
  "ToolName",
  "toolName",
  "tool_name",
]);

/** The arguments of a call. Some coding agents wrap them with the names of the server and tool. */
export function toolArguments(part: TranscriptMessagePart): UnknownRecord {
  const input = isRecord(part.input) ? part.input : {};
  const nested = input.Arguments ?? input.arguments;
  if (!isRecord(nested)) return input;
  const keys = Object.keys(input);
  const wrapped =
    keys.some(key => WRAPPER_NAMES.has(key)) &&
    keys.every(key => WRAPPER_NAMES.has(key) || key === "Arguments" || key === "arguments");
  return wrapped ? nested : input;
}
