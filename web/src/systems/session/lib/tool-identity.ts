import type { ToolMetadata } from "@compozy/client-core";
import { resolveRegisteredToolName } from "./tool-labels";

const categoryNames = new Map(
  Object.entries({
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
  })
);

export function toolIdentity(input: ToolMetadata & { toolName?: string }) {
  const name = resolveRegisteredToolName(input.canonicalToolId || input.toolName || "tool");
  if (input.canonicalToolId || /^(?:compozy|mcp|ext)__/u.test(name)) return name;
  if (input.mcpTool) return input.mcpTool;
  const category = input.toolCategory || input.toolKind || "";
  if (category === "search" && (name === "Glob" || name === "WebSearch")) return name;
  return categoryNames.get(category) ?? name;
}

const WRAPPER_IDENTITY_KEYS = new Set([
  "ServerName",
  "serverName",
  "server_name",
  "ToolName",
  "toolName",
  "tool_name",
  // Codex sends `{ server, tool, arguments }`.
  "server",
  "tool",
]);

const WRAPPER_KEYS = new Set(["Arguments", "arguments", ...WRAPPER_IDENTITY_KEYS]);

export function toolArguments(args: Record<string, unknown> = {}): Record<string, unknown> {
  const nested = args.Arguments ?? args.arguments;
  if (typeof nested !== "object" || nested === null || Array.isArray(nested)) {
    return args;
  }
  const keys = Object.keys(args);
  if (
    keys.some(key => WRAPPER_IDENTITY_KEYS.has(key)) &&
    keys.every(key => WRAPPER_KEYS.has(key))
  ) {
    return nested as Record<string, unknown>;
  }
  return args;
}

export function mcpServerName(input: ToolMetadata & { toolName?: string }) {
  const name = toolIdentity(input);
  if (name.startsWith("compozy__") || name.startsWith("ext__")) return undefined;
  return input.mcpServer === "compozy-hosted-tools"
    ? undefined
    : (input.mcpServer ?? /^mcp__([^_].*?)__/u.exec(name)?.[1]);
}
