import type { PermissionRequest } from "@compozy/client-core";

const EXEC_TOOL = "compozy__terminal_exec";
const OPEN_TOOL = "compozy__terminal_open";
/** A native tool that reaches the agent through the hosted MCP server keeps its own ID. */
const HOSTED_PREFIX = /^mcp(?:__|\.)compozy-hosted-tools(?:__|\.)(?=compozy__)/;

/**
 * Why the computer asks. `irreversible` always asks, and no answer is remembered. It also cannot
 * remember a command that it could not classify.
 */
export type TerminalRisk = "ordinary" | "irreversible" | "unclassifiable";

/** The ID of the tool that asks, or the title that the agent gave it. */
export function permissionToolName(
  request: Pick<PermissionRequest, "toolId" | "toolName"> | null,
  fallback: string
): string {
  return (request?.toolId || request?.toolName || fallback).trim().replace(HOSTED_PREFIX, "");
}

export function isTerminalExec(tool: string): boolean {
  return tool === EXEC_TOOL;
}

export function isTerminalOpen(tool: string): boolean {
  return tool === OPEN_TOOL;
}

/**
 * The computer's own classification. The phone never guesses one from the command. A value that
 * this build does not know is not safe.
 */
export function terminalRisk(tool: string, input: Record<string, unknown>): TerminalRisk {
  if (!isTerminalExec(tool)) return "ordinary";
  const { risk } = input;
  return risk === "ordinary" || risk === "irreversible" ? risk : "unclassifiable";
}

/** Characters that a shell reads literally. */
const PLAIN = /^[A-Za-z0-9_@%+=:,./-]+$/;

/** One argument as a shell reads it. */
export function quoteArgument(argument: string): string {
  if (PLAIN.test(argument)) return argument;
  return `'${argument.replaceAll("'", `'\\''`)}'`;
}

/**
 * The program and its arguments as one exact line, as the desktop shows it. Null when an argument
 * is not text: nobody may allow a command that the card shows only in part.
 */
export function commandLine(command: string, args: unknown): string | null {
  if (args === undefined || args === null) return command.trim();
  if (!Array.isArray(args)) return null;
  const texts = args.filter(argument => typeof argument === "string");
  if (texts.length !== args.length) return null;
  return [command.trim(), ...texts].map(quoteArgument).join(" ");
}
