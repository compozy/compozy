import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";
import type { StateGlyphState } from "@compozy/ui";

import type { TerminalEnded, TerminalInfo } from "../types";
import { terminalRelaunchStop, terminalStartsAgainNow } from "./terminal-relaunch";

/** Why a request to run the command again started nothing. */
export type TerminalRunAgainRefusal =
  | { kind: "unavailable"; reason?: string }
  | { kind: "previous_process" }
  | { kind: "needs_approval" }
  | { kind: "not_allowed" }
  | { kind: "limit"; message: string }
  | { kind: "failed"; message: string };

/** What ended the terminal. A reason from a newer daemon gets the general text. */
function terminalEndedLabel({ reason }: TerminalEnded, locale: Locale): string {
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

/** The mark of an ended terminal, the same in the head, on the tab, in a list and in the bar. */
export function terminalEndedMark(
  { ended, relaunch }: Pick<TerminalInfo, "relaunch"> & { ended: TerminalEnded },
  locale: Locale
): { glyph: StateGlyphState; label: string; line: string } {
  if (terminalStartsAgainNow({ ended, relaunch })) {
    const label = m.terminal_starting_again({}, { locale });
    return { glyph: "running", label, line: label };
  }
  const stop = terminalRelaunchStop(relaunch, locale);
  if (stop) return { glyph: stop.glyph, label: stop.label, line: stop.line };
  const label = terminalEndedLabel(ended, locale);
  return { glyph: ended.reason === "did_not_start" ? "failed" : "stopped", label, line: label };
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
  /** The bar shows when it ended, and the exit code of a command. `code` is a known code alone. */
  facts: "none" | "time" | "time_and_code" | "code";
  note?: string;
  /** Absent when the command cannot run again. */
  actionLabel?: string;
}

/** What the bar under an ended terminal says and offers. */
export function terminalEndedStatus(
  { ended, relaunch }: Pick<TerminalInfo, "relaunch"> & { ended: TerminalEnded },
  refusal: TerminalRunAgainRefusal | null,
  locale: Locale
): TerminalEndedStatus {
  const { glyph, label } = terminalEndedMark({ ended, relaunch }, locale);
  const base = { glyph, label };
  if (!ended.can_run_again && refusal?.kind !== "unavailable") {
    return { ...base, facts: "time", note: notRunnableNote(ended.not_runnable_reason, locale) };
  }
  const actionLabel = terminalRunAgainLabel(ended, locale);
  // A click is newer than the automatic start, so its refusal says more.
  const stop = refusal ? null : terminalRelaunchStop(relaunch, locale);
  if (stop) return { ...base, facts: stop.facts, note: stop.note, actionLabel };
  if (!refusal) {
    return { ...base, facts: ended.command === "" ? "time" : "time_and_code", actionLabel };
  }
  const note = terminalRunAgainRefusalNote(refusal, ended, locale);
  if (refusal.kind === "unavailable") return { ...base, facts: "time", note };
  if (refusal.kind === "needs_approval") {
    return {
      glyph: "attention",
      label: m.terminal_needs_your_approval({}, { locale }),
      facts: "none",
      note,
      actionLabel,
    };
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
