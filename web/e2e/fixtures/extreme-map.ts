import type { Page } from "@playwright/test";

import type { SessionMessageItem, SessionPayload } from "@/systems/session/types";

import { linkedComputer, serveLinkedComputers } from "./linked-computers";
import type { BrowserRuntime } from "./runtime";

/**
 * The size of the `extreme` scenario of the map prototype: 420 sessions on ten computers. This
 * computer has one real session, and it gives the shape of the others.
 */
const REMOTE_SESSIONS = [90, 70, 65, 55, 50, 45, 30, 13, 1] as const;
const FAMILY = 8;
const MESSAGES_PER_COMPUTER = 3;
const DEVICES = ["mac-studio", "macbook", "pc-tower", "mac-mini", "server", "cloud"] as const;

const computerIdOf = (index: number) => `cmp_perf_${index}`;

/** The sessions that the map must represent, by computer ID. */
export const EXTREME_POPULATION: Readonly<Record<string, number>> = {
  local: 1,
  ...Object.fromEntries(REMOTE_SESSIONS.map((count, index) => [computerIdOf(index), count])),
};

const sessionIdOf = (computer: number, index: number) => `sess-perf-${computer}-${index}`;

function stateOf(index: number): Pick<SessionPayload, "badge" | "board_column"> {
  if (index % 45 === 7) return { badge: "needs-attention", board_column: "needs_you" };
  if (index % 3 === 2) return { badge: "done", board_column: "done" };
  if (index % 5 === 4) return { badge: "waiting", board_column: "waiting" };
  return { badge: "running", board_column: "working" };
}

function sessionsOf(computer: number, count: number, template: SessionPayload): SessionPayload[] {
  return Array.from({ length: count }, (_, index) => {
    const lead = index - (index % FAMILY);
    const startedAt = new Date(Date.now() - (count - index) * 60_000).toISOString();
    return {
      ...template,
      id: sessionIdOf(computer, index),
      name: `Task ${index + 1} of computer ${computer + 1}`,
      ...stateOf(index),
      lineage: null,
      tree_parent_session_id: index === lead ? undefined : sessionIdOf(computer, lead),
      pending_interactions: [],
      created_at: startedAt,
      updated_at: startedAt,
    };
  });
}

/** Messages from the leaders of the computer before this one. */
function messagesOf(computer: number, template: SessionPayload): SessionMessageItem[] {
  const sender = (computer + REMOTE_SESSIONS.length - 1) % REMOTE_SESSIONS.length;
  const pairs = Math.min(REMOTE_SESSIONS[computer]!, REMOTE_SESSIONS[sender]!) / FAMILY;
  const count = Math.min(MESSAGES_PER_COMPUTER, Math.floor(pairs));
  return Array.from({ length: count }, (_, index) => ({
    id: `rcpt_${String(computer * 100 + index).padStart(32, "0")}`,
    kind: "message" as const,
    created_at: new Date().toISOString(),
    from: {
      kind: "computer",
      computer_id: computerIdOf(sender),
      session_id: sessionIdOf(sender, index * FAMILY),
    },
    to: {
      session_id: sessionIdOf(computer, index * FAMILY),
      workspace_id: template.workspace_id ?? "",
    },
  }));
}

/** Serves the scenario to this page: nine linked computers beside this one. */
export async function serveExtremeMap(
  page: Page,
  runtime: BrowserRuntime,
  template: SessionPayload
): Promise<void> {
  await serveLinkedComputers(
    page,
    runtime,
    REMOTE_SESSIONS.map((count, index) => ({
      computer: linkedComputer({
        id: computerIdOf(index),
        name: `Computer ${index + 1}`,
        device_kind: DEVICES[index % DEVICES.length],
      }),
      sessions: sessionsOf(index, count, template),
      messages: () => messagesOf(index, template),
    }))
  );
}
