import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";
import type { StateGlyphState } from "@compozy/ui";

import type { TerminalInfo } from "../types";

export type TerminalRelaunch = NonNullable<TerminalInfo["relaunch"]>;

/** Why CompozyOS did not start a marked command again, for the window and for the lists. */
export interface TerminalRelaunchStop {
  glyph: StateGlyphState;
  label: string;
  /** The label with its cause, where a list has one line for both. */
  line: string;
  facts: "none" | "time" | "code";
  note?: string;
}

/** Starts that did not occur and need no action: the person chose it, or the stop itself is the news. */
const QUIET_REASONS: ReadonlySet<string | undefined> = new Set([
  "operator_stop",
  "disabled",
  "session_unavailable",
  "expired",
  "crash_loop",
]);

/** A marked command that CompozyOS could not start again, so somebody must act. */
export function terminalNeedsPerson({
  ended,
  relaunch,
}: Pick<TerminalInfo, "ended" | "relaunch">): boolean {
  return Boolean(ended) && relaunch?.state === "stopped" && !QUIET_REASONS.has(relaunch.reason);
}

/** A restart ended the command, and CompozyOS starts it again now. */
export function terminalStartsAgainNow({
  ended,
  relaunch,
}: Pick<TerminalInfo, "ended" | "relaunch">): boolean {
  return Boolean(ended) && (relaunch?.state === "pending" || relaunch?.state === "starting");
}

/**
 * The mark of a live command: it starts again after a restart, or a person turned that off. Null
 * for a command that nobody marked, and for a daemon that does not know the mark.
 */
export function terminalRestartMark({
  state,
  restartable,
}: Pick<TerminalInfo, "state" | "restartable">): "on" | "off" | null {
  if (state !== "running" || restartable == null) return null;
  return restartable ? "on" : "off";
}

/** Why a running command has no confirmation that it is ready. Null when there is nothing to say. */
export function terminalNotConfirmedNote(
  { state, relaunch }: Pick<TerminalInfo, "state" | "relaunch">,
  locale: Locale
): string | null {
  if (state !== "running" || relaunch?.state !== "unconfirmed") return null;
  return relaunch.port
    ? m.terminal_port_did_not_answer({ port: String(relaunch.port) }, { locale })
    : m.terminal_ready_text_did_not_appear({}, { locale });
}

/**
 * Reads a start that did not occur. Null when none was due, and when the person chose it: they
 * stopped CompozyOS, turned automatic starts off, or archived the session.
 */
export function terminalRelaunchStop(
  relaunch: TerminalInfo["relaunch"],
  locale: Locale
): TerminalRelaunchStop | null {
  if (relaunch?.state !== "stopped") return null;
  const label = m.terminal_did_not_start_again({}, { locale });
  const blocked = { glyph: "attention", label, line: label, facts: "none" } as const;
  const waits = {
    glyph: "stopped",
    label: m.terminal_ended_by_restart({}, { locale }),
    line: m.terminal_ended_by_restart({}, { locale }),
    facts: "time",
  } as const;
  switch (relaunch.reason) {
    case "operator_stop":
    case "disabled":
    case "session_unavailable":
      return null;
    case "expired":
      return { ...waits, note: m.terminal_ended_over_a_day_ago({}, { locale }) };
    case "crash_loop":
      return { ...waits, note: m.terminal_waits_after_crashes({}, { locale }) };
    case "approval_required": {
      const needs = m.terminal_needs_your_approval({}, { locale });
      return {
        ...blocked,
        label: needs,
        line: needs,
        note: m.terminal_run_again_approves({}, { locale }),
      };
    }
    case "port_in_use":
      return { ...blocked, ...portInUse(relaunch, label, locale) };
    case "previous_process_uncertain":
      return { ...blocked, note: m.terminal_previous_process_may_run({}, { locale }) };
    case "invalid_cwd":
      return { ...blocked, note: m.terminal_folder_is_gone({}, { locale }) };
    case "worktree_not_found":
    case "worktree_missing":
      return { ...blocked, note: m.terminal_worktree_is_gone({}, { locale }) };
    case "terminal_limit_reached":
      return { ...blocked, note: m.terminal_project_at_limit({}, { locale }) };
    case "attempt_limit":
      return {
        ...blocked,
        glyph: "failed",
        facts: "code",
        note: m.terminal_tried_three_times({}, { locale }),
      };
    default:
      return { ...blocked, glyph: "failed", facts: "time" };
  }
}

function portInUse({ port, process }: TerminalRelaunch, label: string, locale: Locale) {
  if (!port) return { line: label };
  const number = String(port);
  return {
    line: m.terminal_did_not_start_port_in_use({ port: number }, { locale }),
    note: process
      ? m.terminal_port_in_use_by({ port: number, process }, { locale })
      : m.terminal_port_in_use({ port: number }, { locale }),
  };
}
