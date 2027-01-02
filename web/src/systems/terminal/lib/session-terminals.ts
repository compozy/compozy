import { getLocale, type Locale } from "@compozy/i18n";

import type { TerminalInfo, TerminalInputRequest } from "../types";
import { terminalDisplayTitle } from "./terminal-copy";
import { terminalSessionOwner } from "./terminal-owner";
import { terminalNeedsPerson } from "./terminal-relaunch";

/** What one terminal needs from the person who watches it, most urgent first. */
export type SessionTerminalState = "input" | "running" | "idle" | "exited";

export interface SessionTerminal {
  terminal: TerminalInfo;
  state: SessionTerminalState;
  /** The oldest open question of this terminal. Set exactly when `state` is `input`. */
  request?: TerminalInputRequest;
}

export interface SessionTerminals {
  /** Needs input first, then running, idle and exited. */
  terminals: SessionTerminal[];
  /** Terminals that still hold a process. */
  liveCount: number;
  /**
   * The most urgent state, or null when nothing runs and nothing waits. A command that could not
   * start again waits for a person too. An idle shell gives no mark.
   */
  mark: "input" | "running" | null;
}

const STATE_ORDER: Record<SessionTerminalState, number> = {
  input: 0,
  running: 1,
  idle: 2,
  exited: 3,
};

export function sessionTerminalState(
  terminal: TerminalInfo,
  request: TerminalInputRequest | undefined
): SessionTerminalState {
  if (terminal.state === "exited") return "exited";
  if (request) return "input";
  // A pipe terminal is one command, so it runs until it exits.
  return terminal.foreground || terminal.mode === "pipe" ? "running" : "idle";
}

/** When the terminal ended. A terminal that still runs gives its start. */
export function terminalEndTime({
  ended,
  exit,
  created_at,
}: Pick<TerminalInfo, "ended" | "exit" | "created_at">): string {
  return ended?.at ?? exit?.at ?? created_at;
}

/** The last folder of the working directory, on any computer. */
export function terminalFolderName({ cwd }: Pick<TerminalInfo, "cwd">): string | undefined {
  return cwd
    .split(/[\\/]/u)
    .filter(segment => segment !== "")
    .at(-1);
}

/** The program on screen, else the given title, else the folder, else the shell. */
export function sessionTerminalTitle(terminal: TerminalInfo, locale: Locale = getLocale()): string {
  const command = terminal.state === "running" ? terminal.foreground?.command.trim() : undefined;
  if (command) return command;
  if (terminal.title.trim()) return terminal.title.trim();
  return terminalFolderName(terminal) ?? terminalDisplayTitle(terminal, locale);
}

/** True when the session, or one of its subagents, opened the terminal. */
export function terminalBelongsToSession(terminal: TerminalInfo, sessionId: string): boolean {
  const owner = terminalSessionOwner(terminal);
  return owner !== undefined && [owner.session_id, owner.home_session_id].includes(sessionId);
}

/** Joins catalog rows with their open questions and puts what needs a person first. */
export function projectTerminals(
  terminals: readonly TerminalInfo[],
  requests: readonly TerminalInputRequest[]
): SessionTerminal[] {
  const oldest = new Map<string, TerminalInputRequest>();
  for (const request of requests) {
    const current = oldest.get(request.terminal_id);
    if (!current || Date.parse(request.requested_at) < Date.parse(current.requested_at)) {
      oldest.set(request.terminal_id, request);
    }
  }
  return terminals
    .map((terminal): SessionTerminal => {
      const request = oldest.get(terminal.id);
      const state = sessionTerminalState(terminal, request);
      return state === "input" ? { terminal, state, request } : { terminal, state };
    })
    .sort(
      (left, right) =>
        STATE_ORDER[left.state] - STATE_ORDER[right.state] ||
        Date.parse(right.terminal.created_at) - Date.parse(left.terminal.created_at)
    );
}

export function sessionTerminals(
  terminals: readonly TerminalInfo[],
  requests: readonly TerminalInputRequest[],
  sessionId: string
): SessionTerminals {
  const rows = projectTerminals(
    terminals.filter(terminal => terminalBelongsToSession(terminal, sessionId)),
    requests
  );
  const first = rows[0]?.state;
  const waits = first === "input" || rows.some(row => terminalNeedsPerson(row.terminal));
  return {
    terminals: rows,
    liveCount: rows.filter(row => row.state !== "exited").length,
    mark: waits ? "input" : first === "running" ? first : null,
  };
}
