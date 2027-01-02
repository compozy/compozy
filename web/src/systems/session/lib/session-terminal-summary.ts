import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_work";

import {
  sessionTerminalTitle,
  terminalEndTime,
  terminalNeedsPerson,
  type SessionTerminal,
  type SessionTerminals,
  type SessionTerminalsResult,
} from "@/systems/terminal/parts";

/** What the session header says about the terminals of one session and its subagents. */
export interface SessionTerminalSummary {
  /** Terminals that still hold a process. */
  count: number;
  mark: SessionTerminals["mark"];
  /** Titles of the terminals that wait for the operator. */
  waiting: readonly string[];
  /** Titles of the marked commands that could not start again. */
  notStarted: readonly string[];
  /** Titles of the terminals that run a program. */
  running: readonly string[];
  /** The last read failed and no terminal is known. */
  unavailable: boolean;
}

const MAX_COUNT = 99;
/** More names than this read as a number. */
const MAX_NAMES = 3;

export function sessionTerminalSummary(
  { terminals, liveCount, mark }: SessionTerminals,
  unavailable: boolean,
  locale: Locale
): SessionTerminalSummary {
  const titles = (shows: (row: SessionTerminal) => boolean) =>
    terminals.flatMap(row => (shows(row) ? [sessionTerminalTitle(row.terminal, locale)] : []));
  return {
    count: liveCount,
    mark,
    waiting: titles(row => row.state === "input"),
    notStarted: titles(row => terminalNeedsPerson(row.terminal)),
    running: titles(row => row.state === "running"),
    unavailable,
  };
}

/** What the header can do with the catalog that it has: the live rows, or no answer yet. */
export function sessionTerminalAvailability({
  terminals,
  pending,
  error,
}: Pick<SessionTerminalsResult, "terminals" | "pending" | "error">) {
  const unavailable = error !== null && terminals.length === 0;
  const status: "loading" | "failed" | "ready" = pending
    ? "loading"
    : unavailable
      ? "failed"
      : "ready";
  return {
    status,
    live: terminals.filter(row => row.state !== "exited"),
    idle: terminals.filter(row => row.state === "idle"),
    /** A restart ended a terminal, and its record waits for a decision. */
    hasRecords: terminals.some(row => row.terminal.ended),
    unavailable,
    unknown: pending || unavailable,
  };
}

/** The terminal that a toggle shows: the last hidden one, else what needs the operator first. */
export function sessionTerminalToToggle(
  live: readonly SessionTerminal[],
  hiddenId: string | null
): string | undefined {
  const row = live.find(({ terminal }) => terminal.id === hiddenId) ?? live[0];
  return row?.terminal.id;
}

/** Every live terminal, then the ones that ended, the last to end first. */
export function listedSessionTerminals(terminals: readonly SessionTerminal[]): SessionTerminal[] {
  const ended = terminals
    .filter(row => row.state === "exited")
    .sort(
      (left, right) =>
        Date.parse(terminalEndTime(right.terminal)) - Date.parse(terminalEndTime(left.terminal))
    );
  return [...terminals.filter(row => row.state !== "exited"), ...ended];
}

/** The number on the button. No terminals show nothing. */
export function sessionTerminalCount(
  { count, unavailable }: SessionTerminalSummary,
  locale: Locale
): string | null {
  if (unavailable || count === 0) return null;
  return count > MAX_COUNT ? `${MAX_COUNT}+` : count.toLocaleString(locale);
}

/** "2 open". The words keep the exact number when the button shows "99+". */
export function sessionTerminalsOpen(
  { count, unavailable }: SessionTerminalSummary,
  locale: Locale
): string | null {
  if (unavailable || count === 0) return null;
  const value = count.toLocaleString(locale);
  return count === 1
    ? m.session_work_terminal_open_one({ count: value }, { locale })
    : m.session_work_terminal_open_many({ count: value }, { locale });
}

function nameList(names: readonly string[], locale: Locale): string {
  return new Intl.ListFormat(locale, { type: "conjunction" }).format(names);
}

/** The states in words, in the order of the marks, for the tooltip and the accessible name. */
export function sessionTerminalLines(
  { waiting, notStarted, running, unavailable }: SessionTerminalSummary,
  locale: Locale
): string[] {
  if (unavailable) return [m.session_work_terminal_unavailable({}, { locale })];
  const lines: string[] = [];
  if (waiting.length > MAX_NAMES) {
    const count = waiting.length.toLocaleString(locale);
    lines.push(m.session_work_terminal_waiting_count({ count }, { locale }));
  } else if (waiting.length > 0) {
    const names = nameList(waiting, locale);
    lines.push(
      waiting.length === 1
        ? m.session_work_terminal_waiting_one({ names }, { locale })
        : m.session_work_terminal_waiting_many({ names }, { locale })
    );
  }
  if (notStarted.length > MAX_NAMES) {
    const count = notStarted.length.toLocaleString(locale);
    lines.push(m.session_work_terminal_not_started_count({ count }, { locale }));
  } else if (notStarted.length > 0) {
    const names = nameList(notStarted, locale);
    lines.push(
      notStarted.length === 1
        ? m.session_work_terminal_not_started_one({ names }, { locale })
        : m.session_work_terminal_not_started_many({ names }, { locale })
    );
  }
  if (running.length > MAX_NAMES) {
    const count = running.length.toLocaleString(locale);
    lines.push(m.session_work_terminal_running_count({ count }, { locale }));
  } else if (running.length > 0) {
    const names = nameList(running, locale);
    lines.push(
      running.length === 1
        ? m.session_work_terminal_running_one({ names }, { locale })
        : m.session_work_terminal_running_many({ names }, { locale })
    );
  }
  return lines;
}
