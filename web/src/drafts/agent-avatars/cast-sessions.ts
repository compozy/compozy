/** The main session of each agent of the cast, in the shape that the real lists read. */
import type { AgentAvatarState } from "@compozy/client-core/identity";

import type { AgentPayload } from "@/systems/agent/types";
import { primarySessionFixture, sessionRuntimeWithModel } from "@/systems/session/mocks/fixtures";
import type { SessionPayload } from "@/systems/session/types";

import { CAST, appearanceOf, type CastAgent } from "./cast";

type Summary = NonNullable<SessionPayload["instance_summary"]>;

const MINUTE = 60_000;
const NOW = Date.now();
const at = (minutes: number) => new Date(NOW + minutes * MINUTE).toISOString();

const BADGE: Readonly<Record<AgentAvatarState, SessionPayload["badge"]>> = {
  working: "running",
  "needs-you": "needs-attention",
  failed: "failed",
  paused: "idle",
  idle: "idle",
  starting: "idle",
  unknown: "idle",
};

const COLUMN: Readonly<Record<AgentAvatarState, SessionPayload["board_column"]>> = {
  working: "working",
  "needs-you": "needs_you",
  failed: "done",
  paused: "done",
  idle: "done",
  starting: "done",
  unknown: "done",
};

function summaryOf({ name, state }: CastAgent): Summary {
  return {
    active_schedules_count: 1,
    checks_enabled: true,
    daily_budget_exceeded: false,
    instance_id: `ainst-${name}`,
    last_check_at: at(-4),
    last_check_status: "ok",
    next_wake_at: at(26),
    pause_reason: state === "paused" ? "manual" : "",
    pending_proposals_count: state === "needs-you" ? 1 : 0,
    pending_skill_reviews_count: 0,
    state: state === "paused" ? "paused" : "active",
    unread_failures_count: state === "failed" ? 1 : 0,
  };
}

export function sessionOf(agent: CastAgent): SessionPayload {
  return {
    ...primarySessionFixture,
    id: `main-${agent.name}`,
    name: agent.label,
    agent_name: agent.name,
    runtime: sessionRuntimeWithModel(agent.provider),
    state: "active",
    badge: BADGE[agent.state],
    board_column: COLUMN[agent.state],
    archived_at: null,
    updated_at: at(-4),
    instance_id: `ainst-${agent.name}`,
    instance_summary: summaryOf(agent),
  };
}

/** The catalog that the real views read for names and faces. */
export const CATALOG: AgentPayload[] = CAST.map(agent => ({
  name: agent.name,
  label: agent.label,
  kind: "always_on",
  resolved_appearance: { version: 1, generation: 1, ...appearanceOf(agent) },
  provider: agent.provider,
  prompt: "",
  origin: "global",
  definition_digest: "a".repeat(64),
}));

export interface NormalSession {
  id: string;
  title: string;
  provider: CastAgent["provider"];
}

/** A session without an agent of its own: the lists show only the logo of its provider. */
export function normalSessionOf({ id, title, provider }: NormalSession): SessionPayload {
  return {
    ...primarySessionFixture,
    id,
    name: title,
    agent_name: "",
    runtime: sessionRuntimeWithModel(provider),
    state: "active",
    badge: "running",
    board_column: "working",
    archived_at: null,
    updated_at: at(-4),
  };
}
