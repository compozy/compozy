import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";
/**
 * Plain-language words for a terminal permission.
 *
 * The session dock and the grants list share this register so a prompt, a
 * receipt, and a remembered row say the same promise. Nothing here invents a
 * command shape, a terminal name, or a digest reading.
 */

import type { TerminalGrant } from "./terminal-grant";
import type { TerminalPermissionDetail } from "./terminal-permission";

const EXEC_TOOL = "compozy__terminal_exec";
const OPEN_TOOL = "compozy__terminal_open";

const attentionByIdForLocale = (locale = getLocale()): Record<string, string> => ({
  [EXEC_TOOL]: m.terminal_wants_to_run({}, { locale }),
  [OPEN_TOOL]: m.terminal_wants_to_open_a_terminal({}, { locale }),
});

const attentionByTitleForLocale = (locale = getLocale()): Record<string, string> => ({
  "Terminal Exec": m.terminal_wants_to_run({}, { locale }),
  "Terminal Open": m.terminal_wants_to_open_a_terminal({}, { locale }),
});

function askVerb(detail: TerminalPermissionDetail, locale = getLocale()): string {
  if (detail.kind === "open") return m.terminal_wants_to_open_a_terminal({}, { locale });
  return m.terminal_wants_to_run({}, { locale });
}

/** Title on the decision surface: agent + verb, and a live catalog title when known. */
export function terminalAskTitle(
  detail: TerminalPermissionDetail,
  agentName: string,
  terminalTitle?: string,
  locale = getLocale()
): string {
  const known = terminalTitle?.trim();
  const head = `${agentName} ${askVerb(detail, locale)}`;
  return known ? `${head} · ${known}` : head;
}

/** Durable-allow label. Exec remembers one hashed input, never a class of commands. */
export function terminalAlwaysAllowLabel(
  detail: TerminalPermissionDetail,
  locale = getLocale()
): string {
  if (detail.kind === "exec") return m.terminal_always_allow_this_exact_command({}, { locale });
  return m.terminal_always_allow({}, { locale });
}

export function terminalRejectOnceLabel(locale = getLocale()): string {
  return m.terminal_dont_allow({}, { locale });
}

export function terminalGrantLabel(_grant: TerminalGrant, locale = getLocale()): string {
  return m.terminal_always_allowed_this_exact_command({}, { locale });
}

/**
 * Rewrites a tool-id title into the board's verb. Human titles stay untouched.
 * Does not invent the command — a pending interaction does not carry argv.
 */
export function terminalAttentionReason(
  title?: string,
  toolId?: string,
  locale = getLocale()
): string | null {
  const id = toolId?.trim();
  if (id && attentionByIdForLocale(locale)[id]) return attentionByIdForLocale(locale)[id] ?? null;
  const labeled = title?.trim();
  if (!labeled) return null;
  if (attentionByIdForLocale(locale)[labeled])
    return attentionByIdForLocale(locale)[labeled] ?? null;
  if (attentionByTitleForLocale(locale)[labeled])
    return attentionByTitleForLocale(locale)[labeled] ?? null;
  return null;
}

export function terminalIdFromDetail(detail: TerminalPermissionDetail): string | null {
  if (detail.kind === "open") return null;
  return detail.terminalId;
}
