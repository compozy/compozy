import { resolveRegisteredToolName } from "./tool-labels";
import type { ToolMetadata } from "../types";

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

const WRAPPER_KEYS = new Set([
  "Arguments",
  "arguments",
  "ServerName",
  "serverName",
  "server_name",
  "ToolName",
  "toolName",
  "tool_name",
]);

export function toolArguments(args: Record<string, unknown> = {}): Record<string, unknown> {
  const nested = args.Arguments ?? args.arguments;
  if (typeof nested !== "object" || nested === null || Array.isArray(nested)) {
    return args;
  }
  const keys = Object.keys(args);
  if (keys.every(key => WRAPPER_KEYS.has(key))) {
    return nested as Record<string, unknown>;
  }
  return args;
}

export function mcpServerName(input: ToolMetadata & { toolName?: string }) {
  const name = toolIdentity(input);
  return name.startsWith("compozy__")
    ? undefined
    : (input.mcpServer ?? /^mcp__([^_].*?)__/u.exec(name)?.[1]);
}
