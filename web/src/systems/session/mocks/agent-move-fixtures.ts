/**
 * The move of the always-on agent "Assistant" from the MacBook to devbox, as the daemon of each
 * computer records it. Shared by the stories and the tests of the move.
 */
import type { AgentMove } from "@/systems/agent/companion-view";

import { MOVE_DEVBOX_COMPUTER } from "./session-move-fixtures";

export const AGENT_MOVE_NAME = "Assistant";
export const AGENT_MOVE_MAIN = "sess-main-assistant";
const MACBOOK_ID = "cmp_macbook";
const DEVBOX_ID = MOVE_DEVBOX_COMPUTER.id;

export function agentMoveFixture(overrides: Partial<AgentMove> = {}): AgentMove {
  return {
    move_id: "im_01JZ0000000000000000000000",
    instance_id: "ainst-assistant",
    agent_name: "assistant",
    role: "source",
    phase: "preflight",
    generation: 1,
    eligible: true,
    can_cancel: false,
    can_restore: false,
    can_retry: false,
    source: {
      computer_id: MACBOOK_ID,
      computer_name: "MacBook",
      profile_id: "default",
      workspace_id: "ws-storefront",
    },
    target: {
      computer_id: DEVBOX_ID,
      computer_name: MOVE_DEVBOX_COMPUTER.name,
      profile_id: "default",
      workspace_id: "ws-storefront-devbox",
    },
    moves: [
      { code: "identity" },
      { code: "definition" },
      { code: "limits" },
      { code: "skills", count: 2 },
      { code: "memory", count: 84 },
      { code: "follow_ups", count: 3 },
      { code: "timers", count: 1 },
      { code: "checks", detail: "2027-01-02T16:00:00Z" },
      { code: "jobs", name: "Morning summary", count: 1 },
      { code: "jobs", name: "Weekly review", count: 1 },
      { code: "reports", count: 12 },
      { code: "day_cards" },
      { code: "cases", count: 1 },
    ],
    missing: [
      { code: "vault", name: "SENTRY_TOKEN" },
      { code: "mcp_logins", name: "Gmail" },
      { code: "browser_logins", detail: "check_on_target" },
    ],
    stays: [{ code: "transcripts" }, { code: "vault" }, { code: "script_approvals" }],
    blockers: [],
    usage: {
      day: { tokens: 184_000, usd: "1.20", unpriced: false, usd_limit: "5" },
      month: { tokens: 2_400_000, usd: "18.40", unpriced: false, usd_limit: "60" },
    },
    ...overrides,
  };
}

export const AGENT_MOVE_PLAN = agentMoveFixture();

/** One blocker of each place that can end it: a session, its panel, a Loop and the schedules. */
export const AGENT_MOVE_BLOCKED = agentMoveFixture({
  eligible: false,
  error_code: "move_blocked",
  blockers: [
    { code: "approval", count: 1, session_id: AGENT_MOVE_MAIN },
    { code: "child_session", count: 2, session_id: "sess-child" },
    { code: "action_in_flight", count: 1, session_id: AGENT_MOVE_MAIN },
    { code: "loop", count: 1, resource_id: "run-nightly" },
    { code: "uncommitted_work", count: 4, session_id: "sess-child", resource_id: "wt-1" },
    { code: "automation_conflict", name: "Morning summary" },
  ],
});

export const AGENT_MOVE_DEFINITION = agentMoveFixture({
  eligible: false,
  error_code: "move_blocked",
  blockers: [
    { code: "definition_conflict", name: "AGENT.md", detail: "changed" },
    { code: "definition_conflict", name: "HEARTBEAT.md", detail: "source_only" },
  ],
});

export const AGENT_MOVE_COPYING = agentMoveFixture({ phase: "prepare", can_cancel: true });
export const AGENT_MOVE_STARTING = agentMoveFixture({ phase: "activate" });
export const AGENT_MOVE_NO_ANSWER = agentMoveFixture({
  phase: "activate",
  can_retry: true,
  error_code: "move_target_unavailable",
});
export const AGENT_MOVE_FAILED = agentMoveFixture({ phase: "failed", error_code: "move_timeout" });
export const AGENT_MOVE_CANCELED = agentMoveFixture({
  phase: "canceled",
  error_code: "move_aborted",
});
export const AGENT_MOVE_DONE = agentMoveFixture({
  phase: "completed",
  owner_computer_id: DEVBOX_ID,
  owner_computer_name: MOVE_DEVBOX_COMPUTER.name,
  copy_at: "2027-01-01T18:04:00Z",
});

/** The agent moved to devbox, and devbox left the account. */
export const AGENT_MOVE_LOST = agentMoveFixture({
  phase: "completed",
  can_restore: true,
  copy_at: "2027-01-01T18:04:00Z",
});

/** A first move: the copy arrived here, and the source left the account before the confirmation. */
export const AGENT_MOVE_PREPARED = agentMoveFixture({
  role: "target",
  phase: "prepared",
  can_restore: true,
  copy_at: "2027-01-01T18:04:00Z",
});

/** The agent moved again, from devbox to studio. */
export const AGENT_MOVE_ELSEWHERE = agentMoveFixture({
  phase: "superseded",
  owner_computer_id: "cmp_studio",
  owner_computer_name: "studio",
});
