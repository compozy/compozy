/** Terminals of one session, shared by the stories and the tests of its Terminal button. */
import type { TerminalInfo, TerminalInputRequest } from "@/systems/terminal";
import {
  AGENT_IDLE_TERMINAL,
  AGENT_RUNNING_TERMINAL,
  AGENT_SUDO_TERMINAL,
  DETECTED_PASSWORD_REQUEST,
  endedByRestart,
  exitedTerminal,
  markedServer,
  serverDidNotStart,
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

const RESTARTED = [
  endedByRestart({ at: ago(300) }, { id: "term-restart-tests" }),
  endedByRestart({ at: ago(300), command: "" }, { id: "term-restart-shell", title: "zsh" }),
];
const SERVER = markedServer({
  created_at: ago(720),
  foreground: { command: "bun", started_at: ago(720) },
});
const DAY = 86_400;
const OLDER = [
  ["pnpm build", 2],
  ["pnpm lint", 2],
  ["npx playwright test --shard=1/4 --project=chromium", 3],
  ["python scripts/backfill_orders.py", 3],
  ["pnpm storybook", 4],
].map(([title, days], index) =>
  endedByRestart(
    { at: ago(Number(days) * DAY), command: String(title) },
    { id: `term-restart-old-${index}`, title: String(title) }
  )
);

export type SessionTerminalsState =
  | "empty"
  | "one"
  | "running"
  | "input"
  | "many"
  | "full"
  | "restarted"
  | "restarted_many"
  | "marked"
  | "mark_off"
  | "not_started";

export const SESSION_TERMINAL_STATES: Record<SessionTerminalsState, SessionTerminalsFixture> = {
  empty: { terminals: [], requests: [] },
  one: { terminals: IDLE.slice(0, 1), requests: [] },
  running: { terminals: [RUNNING], requests: [] },
  many: { terminals: [RUNNING, ...IDLE, ...ENDED], requests: [] },
  input: { terminals: [RUNNING, SUDO, ...IDLE, ...ENDED], requests: [PASSWORD] },
  restarted: { terminals: [RUNNING, ...RESTARTED], requests: [] },
  marked: { terminals: [SERVER, RUNNING, IDLE[0]!], requests: [] },
  mark_off: { terminals: [{ ...SERVER, restartable: false }, RUNNING, IDLE[0]!], requests: [] },
  not_started: {
    terminals: [
      RUNNING,
      serverDidNotStart({ reason: "port_in_use", port: 5173, process: "node" }, { at: ago(290) }),
      ...RESTARTED,
    ],
    requests: [],
  },
  restarted_many: { terminals: [RUNNING, ...RESTARTED, ...OLDER], requests: [] },
  full: {
    terminals: Array.from({ length: 117 }, (_, index) => idleTerminalFixture(`term-${index}`)),
    requests: [],
  },
};
