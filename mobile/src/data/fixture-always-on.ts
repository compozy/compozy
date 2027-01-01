import { fixtureSessionSummary } from "./fixture-sessions";
import { FIXTURE_NOW, minutesAgo } from "./fixtures";
import type { SessionSummary } from "./sessions";

type Instance = NonNullable<SessionSummary["instance_summary"]>;

const inMinutes = (minutes: number) =>
  new Date(FIXTURE_NOW.getTime() + minutes * 60_000).toISOString();

/** The main session of an always-on agent that watches quietly. */
export function fixtureAgentSession(
  session: Partial<SessionSummary> & Pick<SessionSummary, "id" | "agent_name">,
  instance: Partial<Instance> = {}
): SessionSummary {
  return fixtureSessionSummary({
    updated_at: minutesAgo(38),
    ...session,
    instance_id: `inst_${session.agent_name}`,
    instance_summary: {
      instance_id: `inst_${session.agent_name}`,
      state: "active",
      pause_reason: "",
      checks_enabled: true,
      active_schedules_count: 1,
      daily_budget_exceeded: false,
      last_check_at: minutesAgo(38),
      last_check_status: "quiet",
      next_wake_at: inMinutes(22),
      pending_proposals_count: 0,
      pending_skill_reviews_count: 0,
      unread_failures_count: 0,
      ...instance,
    },
  });
}

/** One always-on agent for each state of the row: needs you, working, waiting, and paused. */
export const fixtureAlwaysOnSessions: SessionSummary[] = [
  fixtureAgentSession(
    { id: "ses_merge_gate", agent_name: "merge-gate", updated_at: minutesAgo(11) },
    { pending_proposals_count: 2 }
  ),
  fixtureAgentSession(
    {
      id: "ses_canary_watch",
      agent_name: "release-watch",
      name: "Run the nightly canary command",
      badge: "running",
      board_column: "working",
      turn_running: true,
      updated_at: minutesAgo(1),
    },
    { last_check_status: "running" }
  ),
  fixtureAgentSession({ id: "ses_ledger_guard", agent_name: "ledger", provider: "codex" }),
  fixtureAgentSession(
    {
      id: "ses_triage",
      agent_name: "triage",
      workspace_id: "ws_storefront",
      workspace_name: "storefront",
      updated_at: minutesAgo(60 * 30),
    },
    { state: "paused", pause_reason: "manual", next_wake_at: "" }
  ),
];
