import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";
import type { StateGlyphState } from "@compozy/ui";

import { TerminalApiError } from "../adapters/terminal-api-http";
import type { TerminalEnded, TerminalInfo } from "../types";

/** Why a request to run the command again started nothing. */
export type TerminalRunAgainRefusal =
  | { kind: "unavailable"; reason?: string }
  | { kind: "previous_process" }
  | { kind: "needs_approval" }
  | { kind: "not_allowed" }
  | { kind: "limit"; message: string }
  | { kind: "failed"; message: string };

export function terminalRunAgainRefusal(error: Error): TerminalRunAgainRefusal {
  if (!(error instanceof TerminalApiError)) return { kind: "failed", message: error.message };
  switch (error.code) {
    case "run_again_unavailable":
      // The person can end that process, so the action stays.
      return error.details?.reason === "previous_process_uncertain"
        ? { kind: "previous_process" }
        : { kind: "unavailable", reason: error.details?.reason };
    case "invalid_cwd":
    case "worktree_not_found":
    case "worktree_missing":
      return { kind: "unavailable", reason: error.code };
    case "approval_required":
      return { kind: "needs_approval" };
    case "approval_rejected":
      return { kind: "not_allowed" };
    case "terminal_limit_reached":
      return { kind: "limit", message: error.message };
    default:
      return { kind: "failed", message: error.message };
  }
}

/** What ended the terminal. A reason from a newer daemon gets the general text. */
export function terminalEndedLabel({ reason }: TerminalEnded, locale: Locale): string {
  switch (reason) {
    case "daemon_restarted":
    case "system_stopped":
      return m.terminal_ended_by_restart({}, { locale });
    case "daemon_crashed":
      return m.terminal_ended_with_compozyos({}, { locale });
    case "did_not_start":
      return m.terminal_did_not_start_again({}, { locale });
    default:
      return m.terminal_ended({}, { locale });
  }
}

/** The mark of an ended terminal, the same in the head, on the tab and in the bar. */
export function terminalEndedGlyph({ reason }: TerminalEnded): StateGlyphState {
  return reason === "did_not_start" ? "failed" : "stopped";
}

/** Why the command cannot run again. */
function notRunnableNote(reason: string | undefined, locale: Locale): string {
  switch (reason) {
    case "secret":
      return m.terminal_cannot_run_again_secret({}, { locale });
    case "invalid_cwd":
      return m.terminal_cannot_run_again_directory({}, { locale });
    case "worktree_not_found":
    case "worktree_missing":
      return m.terminal_cannot_run_again_worktree({}, { locale });
    case "sequence_exhausted":
      return m.terminal_cannot_run_again_open_new({}, { locale });
    default:
      return m.terminal_cannot_run_again({}, { locale });
  }
}

/** Why nothing started, in words. */
export function terminalRunAgainRefusalNote(
  refusal: TerminalRunAgainRefusal,
  ended: TerminalEnded,
  locale: Locale
): string {
  switch (refusal.kind) {
    case "unavailable":
      return notRunnableNote(refusal.reason ?? ended.not_runnable_reason, locale);
    case "previous_process":
      return m.terminal_previous_process_may_run({}, { locale });
    case "needs_approval":
      return m.terminal_run_again_approves({}, { locale });
    case "not_allowed":
      return m.terminal_run_again_not_allowed({}, { locale });
    case "limit":
    case "failed":
      return refusal.message;
  }
}

/** An interactive shell has no command. Its action opens a new shell in the same folder. */
export function terminalRunAgainLabel({ command }: TerminalEnded, locale: Locale): string {
  return command === ""
    ? m.terminal_new_shell_here({}, { locale })
    : m.terminal_run_again({}, { locale });
}

export interface TerminalEndedStatus {
  glyph: StateGlyphState;
  label: string;
  /** The bar shows when it ended, and the exit code of a command. */
  facts: "none" | "time" | "time_and_code";
  note?: string;
  /** Absent when the command cannot run again. */
  actionLabel?: string;
}

/** What the bar under an ended terminal says and offers. */
export function terminalEndedStatus(
  ended: TerminalEnded,
  refusal: TerminalRunAgainRefusal | null,
  locale: Locale
): TerminalEndedStatus {
  const base = { glyph: terminalEndedGlyph(ended), label: terminalEndedLabel(ended, locale) };
  if (!ended.can_run_again && refusal?.kind !== "unavailable") {
    return { ...base, facts: "time", note: notRunnableNote(ended.not_runnable_reason, locale) };
  }
  const actionLabel = terminalRunAgainLabel(ended, locale);
  if (!refusal) {
    return { ...base, facts: ended.command === "" ? "time" : "time_and_code", actionLabel };
  }
  const note = terminalRunAgainRefusalNote(refusal, ended, locale);
  if (refusal.kind === "unavailable") return { ...base, facts: "time", note };
  if (refusal.kind === "needs_approval") {
    const label = m.terminal_needs_your_approval({}, { locale });
    return { glyph: "attention", label, facts: "none", note, actionLabel };
  }
  return { ...base, facts: "time", note, actionLabel };
}

/** The line that started the command, the way a prompt shows it. */
export function terminalCommandLine(
  terminal: Pick<TerminalInfo, "cwd">,
  { command }: TerminalEnded
): string | null {
  return command === "" ? null : `${terminal.cwd} $ ${command}`;
}
