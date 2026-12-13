/**
 * Whole-message `@agent:"command args"` syntax (`SPEC acp-commands` §6).
 * Anything else — a quoted newline, an inner quote, prose, or trailing text —
 * stays ordinary prompt text. The daemon never reinterprets this syntax: the
 * composer claims it and calls the command endpoint.
 */
const AGENT_COMMAND_RE = /^@([a-z][a-z0-9_-]{0,105}):"([^"\n]+)"$/u;
const AGENT_COMMAND_PREFIX_RE = /^@[a-z][a-z0-9_-]{0,105}:"/u;
const AGENT_COMMAND_NAME_RE = /^[a-z][a-z0-9_-]{0,105}$/u;
const WHITESPACE_RE = /\s/u;

export interface AgentCommandMessage {
  /** Canonical agent slug the operator addressed. */
  agent: string;
  /** Bare command name. */
  name: string;
  /** Verbatim arguments after the command name; empty when absent. */
  args: string;
}

/** Parses the whole-message `@agent:"command args"` syntax, or returns null. */
export function parseAgentCommandMessage(text: string): AgentCommandMessage | null {
  const match = AGENT_COMMAND_RE.exec(text.trim());
  if (!match) return null;
  const body = match[2]!;
  const separator = body.search(WHITESPACE_RE);
  const name = separator < 0 ? body : body.slice(0, separator);
  if (!AGENT_COMMAND_NAME_RE.test(name)) return null;
  // Only the separator that ends the command name is consumed; the argument
  // suffix keeps its bytes verbatim, as the `AgentCommandMessage.args` contract
  // promises.
  const args = separator < 0 ? "" : body.slice(separator + 1);
  return { agent: match[1]!, name, args };
}

/**
 * Suppresses the `@` picker once the operator typed the `@agent:"` command
 * prefix, so the mention rows never cover the syntax being authored.
 */
export function isAgentCommandPrefix(text: string, offset: number): boolean {
  return AGENT_COMMAND_PREFIX_RE.test(text.slice(Math.max(0, offset)));
}
