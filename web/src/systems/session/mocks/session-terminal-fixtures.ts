/** Terminals of one session, shared by the stories and the tests of its Terminal button. */
import type { TerminalInfo, TerminalInputRequest } from "@/systems/terminal";
import {
  AGENT_IDLE_TERMINAL,
  AGENT_RUNNING_TERMINAL,
  AGENT_SUDO_TERMINAL,
  DETECTED_PASSWORD_REQUEST,
  exitedTerminal,
} from "@/systems/terminal/mocks/terminal-fixtures";

export interface SessionTerminalsFixture {
  terminals: TerminalInfo[];
  requests: TerminalInputRequest[];
}

function ago(seconds: number): string {
  return new Date(Date.now() - seconds * 1_000).toISOString();
}

/** A shell at its prompt. */
export function idleTerminalFixture(
  id: string,
  overrides: Partial<TerminalInfo> = {}
): TerminalInfo {
  return { ...AGENT_IDLE_TERMINAL, id, created_at: ago(1_500), ...overrides };
}

/** A terminal of the session that ended. */
export function endedTerminalFixture(id: string, code = 0): TerminalInfo {
  return {
    ...exitedTerminal({ cause: "exited", code, signal: null, at: ago(240) }),
    id,
    title: code === 0 ? "bun install" : "make gate",
    created_at: ago(600),
    owner: AGENT_IDLE_TERMINAL.owner,
  };
}

const RUNNING: TerminalInfo = {
  ...AGENT_RUNNING_TERMINAL,
  created_at: ago(900),
  foreground: { command: "vitest", started_at: ago(94) },
};
const SUDO: TerminalInfo = {
  ...AGENT_SUDO_TERMINAL,
  created_at: ago(60),
  foreground: { command: "sudo", started_at: ago(21) },
};
const PASSWORD: TerminalInputRequest = { ...DETECTED_PASSWORD_REQUEST, requested_at: ago(18) };
const IDLE = [
  idleTerminalFixture("term-idle-api"),
  idleTerminalFixture("term-idle-web", { cwd: "~/dev/atlas-web", created_at: ago(5_400) }),
];
const ENDED = [
  endedTerminalFixture("term-ended-install"),
  endedTerminalFixture("term-ended-gate", 1),
];

export type SessionTerminalsState = "empty" | "one" | "running" | "input" | "many" | "full";

export const SESSION_TERMINAL_STATES: Record<SessionTerminalsState, SessionTerminalsFixture> = {
  empty: { terminals: [], requests: [] },
  one: { terminals: IDLE.slice(0, 1), requests: [] },
  running: { terminals: [RUNNING], requests: [] },
  many: { terminals: [RUNNING, ...IDLE, ...ENDED], requests: [] },
  input: { terminals: [RUNNING, SUDO, ...IDLE, ...ENDED], requests: [PASSWORD] },
  full: {
    terminals: Array.from({ length: 117 }, (_, index) => idleTerminalFixture(`term-${index}`)),
    requests: [],
  },
};
