import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_work";

import {
  sessionTerminalTitle,
  terminalStartsAgainNow,
  type SessionTerminal,
  type TerminalEnded,
  type TerminalInfo,
} from "@/systems/terminal/parts";

import { restartWhen } from "./session-restart-line";

export interface SessionEndedTerminal {
  terminal: TerminalInfo;
  ended: TerminalEnded;
}

/** One restart ends its terminals within seconds. A wider spread is more than one restart. */
const ONE_RESTART_MS = 60_000;
/** More names than this read as a number. */
const MAX_NAMES = 3;

/**
 * The terminals of this session that ended with the daemon, the last to end first. One that
 * starts again on its own is no loss. A subagent shows its own terminals in its own conversation.
 */
export function sessionEndedTerminals(
  rows: readonly SessionTerminal[],
  sessionId: string
): SessionEndedTerminal[] {
  return rows
    .flatMap(({ terminal }) =>
      terminal.ended &&
      terminal.ended.reason !== "did_not_start" &&
      !terminalStartsAgainNow(terminal) &&
      terminal.owner?.session_id === sessionId
        ? [{ terminal, ended: terminal.ended }]
        : []
    )
    .sort((left, right) => Date.parse(right.ended.at) - Date.parse(left.ended.at));
}

function terminalNames(terminals: readonly SessionEndedTerminal[], locale: Locale): string {
  const names = terminals
    .slice(0, MAX_NAMES)
    .map(({ terminal }) => sessionTerminalTitle(terminal, locale));
  const more = terminals.length - names.length;
  if (more > 0) {
    names.push(
      m.session_work_terminal_more_names({ count: more.toLocaleString(locale) }, { locale })
    );
  }
  return new Intl.ListFormat(locale, { type: "conjunction" }).format(names);
}

/** What the conversation says about terminals that ended. Null when there are none. */
export function endedTerminalsNotice(
  terminals: readonly SessionEndedTerminal[],
  { agentKnows, nowMs, locale }: { agentKnows: boolean; nowMs: number; locale: Locale }
): { title: string; reason: string } | null {
  const [first] = terminals;
  if (!first) return null;
  const when = restartWhen(Date.parse(first.ended.at), nowMs, locale);
  const crashed = terminals.every(({ ended }) => ended.reason === "daemon_crashed");
  const next = agentKnows ? "" : m.session_work_terminal_agent_knows_next({}, { locale });
  if (terminals.length === 1) {
    const name = sessionTerminalTitle(first.terminal, locale);
    const cause = crashed
      ? m.session_work_terminal_cut_by_crash({ when }, { locale })
      : m.session_work_terminal_cut_by_restart({ when }, { locale });
    return {
      // A shell has no end of its own, so nothing stopped halfway.
      title:
        first.ended.command === ""
          ? m.session_work_terminal_shell_ended({ name }, { locale })
          : m.session_work_terminal_cut({ name }, { locale }),
      reason: [cause, next].filter(Boolean).join(" "),
    };
  }
  const names = terminalNames(terminals, locale);
  const last = terminals.at(-1) ?? first;
  const together = Date.parse(first.ended.at) - Date.parse(last.ended.at) < ONE_RESTART_MS;
  let cause = m.session_work_terminal_ended_by_restarts({ names }, { locale });
  if (together) {
    cause = crashed
      ? m.session_work_terminal_ended_by_crash_many({ when, names }, { locale })
      : m.session_work_terminal_ended_by_restart_many({ when, names }, { locale });
  }
  const count = terminals.length.toLocaleString(locale);
  return {
    title: m.session_work_terminal_ended_many({ count }, { locale }),
    reason: [cause, next].filter(Boolean).join(" "),
  };
}

/** True when the agent worked after the terminal ended. Its turn carried the note about it. */
export function agentWorkedSince(
  workedAtMs: number | null,
  terminal: SessionEndedTerminal
): boolean {
  return workedAtMs !== null && workedAtMs > Date.parse(terminal.ended.at);
}
