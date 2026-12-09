/**
 * Sessions rail fixtures, lead transcript turns, and earlier-swarm references.
 * Uses `primarySessionFixture` with pinned ISO timestamps — never `Date.now()`.
 */
import { primarySessionFixture, sessionRuntimeWithModel } from "@/systems/session/mocks/fixtures";
import type { SessionPayload } from "@/systems/session/types";

import type { EarlierSwarmRef, SwarmMember, SwarmMemberState } from "../model";
import { isoAgo } from "./time";

export interface SwarmAnnotatedSession {
  session: SessionPayload;
  annotation?: {
    namespace: "swarm";
    key: string;
    kind: "lead" | "member" | "helper";
    name: string;
    fold: boolean;
  };
  helperOfSessionId?: string;
}

function memberStateToBadge(state: SwarmMemberState): SessionPayload["badge"] {
  switch (state) {
    case "working":
      return "running";
    case "standing_by":
      return "idle";
    case "waiting_on":
      return "waiting";
    case "needs_answer":
      return "waiting-for-input";
    case "needs_approval":
      return "waiting-for-auth";
    case "stuck":
      return "hung";
    case "failed":
      return "failed";
    case "starting":
      return "running";
    case "retired":
      return "stopped";
  }
}

export function memberToSessionPayload(
  member: SwarmMember,
  swarmId: string,
  parentTitle: string
): SwarmAnnotatedSession {
  const badge = memberStateToBadge(member.state);
  const session: SessionPayload = {
    ...primarySessionFixture,
    id: member.sessionId,
    name: member.name,
    agent_name: member.provider,
    runtime: sessionRuntimeWithModel(member.provider),
    workspace_id: "ws-compozy",
    workspace_path: "/Users/pedronauck/Dev/compozy/compozy",
    state: member.retired ? "stopped" : "active",
    badge,
    waiting_on: member.state === "waiting_on" ? "sessions" : undefined,
    parent_title: parentTitle,
    branch: member.branch?.name,
    archived_at: member.retired ? (member.retiredAt ?? isoAgo(5)) : null,
    created_at: member.startedAt,
    updated_at: member.updatedAt,
    pull_request: null,
    pull_request_lookup: null,
  };
  return {
    session,
    annotation: {
      namespace: "swarm",
      key: swarmId,
      kind: member.role,
      name: member.name,
      fold: member.role !== "lead",
    },
  };
}

export function buildLeadSessionPayload(
  title: string,
  swarmId: string,
  badge: SessionPayload["badge"],
  updatedAt: string
): SwarmAnnotatedSession {
  const session: SessionPayload = {
    ...primarySessionFixture,
    id: "sess-sw-lead",
    name: title,
    agent_name: "claude",
    runtime: sessionRuntimeWithModel("claude"),
    workspace_id: "ws-compozy",
    workspace_path: "/Users/pedronauck/Dev/compozy/compozy",
    state: "active",
    badge,
    branch: "feat/billing-ledger",
    archived_at: null,
    created_at: isoAgo(48),
    updated_at: updatedAt,
    pull_request: null,
    pull_request_lookup: null,
  };
  return {
    session,
    annotation: {
      namespace: "swarm",
      key: swarmId,
      kind: "lead",
      name: "lead",
      fold: false,
    },
  };
}

/** Sibling normal sessions in the same workspace so the sessions rail looks inhabited. */
export const SIBLING_RAIL_SESSIONS: readonly SessionPayload[] = [
  {
    ...primarySessionFixture,
    id: "sess-sib-pr-chip",
    name: "Topbar PR chip (web slice)",
    agent_name: "claude",
    runtime: sessionRuntimeWithModel("claude"),
    workspace_id: "ws-compozy",
    workspace_path: "/Users/pedronauck/Dev/compozy/compozy",
    state: "active",
    badge: "done",
    branch: "feat/session-pr-chip",
    archived_at: null,
    created_at: isoAgo(130),
    updated_at: isoAgo(19),
    pull_request: null,
    pull_request_lookup: null,
  },
  {
    ...primarySessionFixture,
    id: "sess-sib-audit",
    name: "Verify extension manifest validator errors",
    agent_name: "codex",
    runtime: sessionRuntimeWithModel("codex"),
    workspace_id: "ws-compozy",
    workspace_path: "/Users/pedronauck/Dev/compozy/compozy",
    state: "active",
    badge: "idle",
    branch: "fix/manifest-errors",
    archived_at: null,
    created_at: isoAgo(210),
    updated_at: isoAgo(64),
    pull_request: null,
    pull_request_lookup: null,
  },
];

export interface LeadTranscriptTurn {
  id: string;
  role: "user" | "agent";
  text: string;
}

export const LEAD_TRANSCRIPT_TURNS: readonly LeadTranscriptTurn[] = [
  {
    id: "turn-1",
    role: "user",
    text: "/swarm Move invoices and payments to the new ledger tables with no downtime.",
  },
  {
    id: "turn-2",
    role: "agent",
    text: [
      "Started swarm **Billing table migration** and split the work into two groups:",
      "",
      "- **Schema**: `schema` owns `ledger_entries` migrations and foreign keys, `backfill` runs chunked 2024–2026 verification, and `api` builds dual-read endpoints.",
      "- **Rollout**: `rollout` prepares the zero-downtime cutover, `qa-web` captures invoices and payments views, `docs` writes the runbook, and `metrics` tracks replication lag.",
      "",
      "`docs` and `metrics` finished their assignments and are standing by. `rollout` asked one question about nightly partner webhooks during the 90-second cutover window. You can answer directly in the Swarm panel.",
    ].join("\n"),
  },
];

export const STARTING_TRANSCRIPT_TURNS: readonly LeadTranscriptTurn[] = [
  {
    id: "turn-s1",
    role: "user",
    text: "/swarm Move invoices and payments to the new ledger tables with no downtime.",
  },
  {
    id: "turn-s2",
    role: "agent",
    text: "Starting swarm **Billing table migration**. Inspecting `migrations/` and `internal/billing/` to divide the schema and rollout assignments before adding members.",
  },
];

export const FINISHED_TRANSCRIPT_TURNS: readonly LeadTranscriptTurn[] = [
  ...LEAD_TRANSCRIPT_TURNS,
  {
    id: "turn-f3",
    role: "agent",
    text: "All 9 assignments landed cleanly on `feat/billing-ledger`, every live member was retired, and the swarm is now finished. Messages and captures remain readable in the Swarm panel.",
  },
];

export const EARLIER_SWARMS: readonly EarlierSwarmRef[] = [
  {
    id: "sw_3p9x1",
    title: "Auth token rotation",
    finishedAt: "2026-12-07T19:40:00Z",
    assignmentsFinished: 6,
    assignmentsTotal: 6,
  },
  {
    id: "sw_1m4b8",
    title: "Search index rebuild",
    finishedAt: "2026-12-03T14:15:00Z",
    assignmentsFinished: 11,
    assignmentsTotal: 11,
  },
];
