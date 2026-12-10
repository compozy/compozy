/**
 * Supplemental compact-graph fixture for S10 `graph-compact`:
 * 18 live members (>16 compact threshold) plus 12 retired members hidden by default.
 */
import type { SwarmActivityFixture } from "../fixtures/activity";
import { LEAD_MEMBER } from "../fixtures/members";
import { NORMAL_SWARM } from "../fixtures/swarm";
import { isoAgo } from "../fixtures/time";
import type { SwarmMember, SwarmMentionEdge, SwarmSnapshot } from "../model";

const COMPACT_LIVE_NAMES = [
  "schema",
  "api",
  "backfill",
  "rollout",
  "qa-web",
  "docs",
  "metrics",
  "webhooks",
  "tax-calc",
  "credit-notes",
  "payouts",
  "fx-rates",
  "proration",
  "dunning",
  "pdf-render",
  "audit-log",
  "stripe-sync",
  "ledger-cli",
] as const;

const COMPACT_RETIRED_NAMES = [
  "archive-01",
  "archive-02",
  "archive-03",
  "archive-04",
  "archive-05",
  "archive-06",
  "archive-07",
  "archive-08",
  "archive-09",
  "archive-10",
  "archive-11",
  "archive-12",
] as const;

function buildCompactMembers(): SwarmMember[] {
  const live: SwarmMember[] = COMPACT_LIVE_NAMES.map((name, idx) => ({
    id: `cmp-live-${idx + 1}`,
    name,
    role: idx % 4 === 2 ? "helper" : "member",
    helperOf: idx % 4 === 2 ? COMPACT_LIVE_NAMES[Math.max(0, idx - 2)] : undefined,
    groupId: idx % 2 === 0 ? "schema" : "rollout",
    state:
      idx === 3
        ? "needs_answer"
        : idx % 5 === 4
          ? "standing_by"
          : idx === 1
            ? "waiting_on"
            : "working",
    waitingOn: idx === 1 ? "schema" : undefined,
    retired: false,
    sessionId: `sess-cmp-${idx + 1}`,
    assignmentTitle: `Migrate ${name.replace("-", " ")} surface`,
    statusLine: `Working on ${name.replace("-", " ")} ledger parity`,
    provider: idx % 2 === 0 ? "claude" : "codex",
    model: idx % 2 === 0 ? "Claude Sonnet 5.5" : "GPT-6 Astra",
    effort: "medium",
    startedAt: isoAgo(44 - (idx % 12)),
    updatedAt: isoAgo(1 + (idx % 5)),
    elapsedLabel: `${44 - (idx % 12)}m`,
    workspaceMode: "own",
    briefSeq: idx + 2,
    usage: { tokens: 24_000 + idx * 1_800, known: true },
  }));

  const retired: SwarmMember[] = COMPACT_RETIRED_NAMES.map((name, idx) => ({
    id: `cmp-ret-${idx + 1}`,
    name,
    role: "member",
    groupId: idx % 2 === 0 ? "schema" : "rollout",
    state: "retired",
    retired: true,
    retiredAt: isoAgo(20 + idx * 2),
    retiredReason: "Assignment landed on lead branch",
    sessionId: `sess-cmp-ret-${idx + 1}`,
    assignmentTitle: `Retired migration pass ${idx + 1}`,
    statusLine: "Retired after landing changes",
    provider: "claude",
    model: "Claude Sonnet 5.5",
    effort: "low",
    startedAt: isoAgo(60 + idx),
    updatedAt: isoAgo(20 + idx * 2),
    elapsedLabel: "18m",
    workspaceMode: "own",
    briefSeq: idx + 20,
    usage: { tokens: 16_000, known: true },
  }));

  return [...live, ...retired];
}

const COMPACT_MEMBERS = buildCompactMembers();

/** Swarm preset with 18 live members (>16 threshold) and 12 retired members for `graph-compact`. */
export const COMPACT_GRAPH_SWARM: SwarmSnapshot = {
  ...NORMAL_SWARM,
  lead: LEAD_MEMBER,
  members: COMPACT_MEMBERS,
  limits: { liveMembers: 24, spendTokens: 1_500_000, helpersEnabled: true },
  usage: { totalTokens: 782_000, complete: true, missingMembers: [] },
};

const COMPACT_EDGES: readonly SwarmMentionEdge[] = [
  { id: "ce-1", from: "lead", to: "schema", weight: 5, messageSeqs: [2, 12] },
  { id: "ce-2", from: "lead", to: "rollout", weight: 4, messageSeqs: [4, 29] },
  { id: "ce-3", from: "lead", to: "webhooks", weight: 3, messageSeqs: [8] },
  { id: "ce-4", from: "lead", to: "payouts", weight: 2, messageSeqs: [10] },
  { id: "ce-5", from: "schema", to: "api", weight: 6, messageSeqs: [12, 26] },
  { id: "ce-6", from: "schema", to: "backfill", weight: 5, messageSeqs: [12, 15] },
  { id: "ce-7", from: "schema", to: "tax-calc", weight: 3, messageSeqs: [12] },
  { id: "ce-8", from: "schema", to: "credit-notes", weight: 3, messageSeqs: [12] },
  { id: "ce-9", from: "api", to: "pdf-render", weight: 2, messageSeqs: [25] },
  { id: "ce-10", from: "api", to: "ledger-cli", weight: 2, messageSeqs: [25] },
  { id: "ce-11", from: "rollout", to: "qa-web", weight: 4, messageSeqs: [19, 36] },
  { id: "ce-12", from: "rollout", to: "metrics", weight: 3, messageSeqs: [18, 28] },
  { id: "ce-13", from: "rollout", to: "docs", weight: 2, messageSeqs: [27] },
  { id: "ce-14", from: "webhooks", to: "dunning", weight: 3, messageSeqs: [31] },
  { id: "ce-15", from: "webhooks", to: "stripe-sync", weight: 4, messageSeqs: [31] },
  { id: "ce-16", from: "payouts", to: "fx-rates", weight: 2, messageSeqs: [33] },
  { id: "ce-17", from: "payouts", to: "proration", weight: 2, messageSeqs: [33] },
  { id: "ce-18", from: "audit-log", to: "schema", weight: 3, messageSeqs: [37] },
  { id: "ce-19", from: "rollout", to: "operator", weight: 2, messageSeqs: [38] },
  // Retired member edges (hidden by default in compact mode, shown if operator toggles retired)
  { id: "ce-ret-1", from: "lead", to: "archive-01", weight: 2, messageSeqs: [5] },
  { id: "ce-ret-2", from: "archive-01", to: "schema", weight: 1, messageSeqs: [6] },
  { id: "ce-ret-3", from: "lead", to: "archive-02", weight: 2, messageSeqs: [9] },
];

export const COMPACT_GRAPH_ACTIVITY: SwarmActivityFixture = {
  from: isoAgo(48),
  to: isoAgo(0),
  spans: [],
  marks: [],
  mentionEdges: COMPACT_EDGES,
};
