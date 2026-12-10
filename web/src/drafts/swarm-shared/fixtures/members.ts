/**
 * Member fixtures for every Swarm lane: normal (lead + 7 live including 3 helpers),
 * all-states mixed roster, waiting-chain, calm, partial usage, finished, and volume
 * (re-exported from `./members-volume.ts`).
 */
import type { SwarmMember } from "../model";
import { isoAgo } from "./time";

export {
  LONG_MEMBER_NAMES,
  VOLUME_LIVE_MEMBERS,
  VOLUME_MEMBERS,
  VOLUME_RETIRED_MEMBERS,
} from "./members-volume";

export const LEAD_MEMBER: SwarmMember = {
  id: "member-lead",
  name: "lead",
  role: "lead",
  state: "working",
  retired: false,
  sessionId: "sess-sw-lead",
  assignmentTitle: "Billing table migration",
  statusLine: "Tracking Schema and Rollout groups",
  provider: "claude",
  model: "Claude Opus 5.5",
  effort: "high",
  startedAt: isoAgo(48),
  updatedAt: isoAgo(1),
  elapsedLabel: "48m",
  workspaceMode: "shared",
  briefSeq: 1,
  usage: { tokens: 124_000, known: true },
};

/**
 * Normal swarm: 7 live members (4 direct + 3 helpers) across groups "Schema" and "Rollout".
 * Counts: 1 needs_answer (rollout), 3 working (schema, backfill, qa-web),
 * 1 waiting_on (api -> schema), 2 standing_by (docs, metrics).
 */
export const NORMAL_MEMBERS: readonly SwarmMember[] = [
  {
    id: "member-rollout",
    name: "rollout",
    role: "member",
    groupId: "rollout",
    state: "needs_answer",
    retired: false,
    sessionId: "sess-sw-rollout",
    assignmentId: "asgn-6",
    assignmentTitle: "Dual-write cutover plan",
    statusLine: "Asking whether cutover should pause nightly billing webhooks",
    provider: "claude",
    model: "Claude Opus 5.5",
    effort: "high",
    startedAt: isoAgo(41),
    updatedAt: isoAgo(4),
    elapsedLabel: "41m",
    workspaceMode: "own",
    branch: { name: "swarm/7k2m9/rollout", ahead: 2, uncommitted: 1 },
    briefSeq: 4,
    usage: { tokens: 86_400, known: true },
  },
  {
    id: "member-schema",
    name: "schema",
    role: "member",
    groupId: "schema",
    state: "working",
    retired: false,
    sessionId: "sess-sw-schema",
    assignmentId: "asgn-2",
    assignmentTitle: "Ledger foreign-key constraints",
    statusLine: "Validating ledger_entries indexes against staging snapshot",
    provider: "claude",
    model: "Claude Opus 5.5",
    effort: "high",
    startedAt: isoAgo(45),
    updatedAt: isoAgo(0, 25),
    elapsedLabel: "45m",
    workspaceMode: "own",
    branch: { name: "swarm/7k2m9/schema", ahead: 4, uncommitted: 0 },
    briefSeq: 2,
    usage: { tokens: 112_800, known: true },
  },
  {
    id: "member-backfill",
    name: "backfill",
    role: "helper",
    helperOf: "schema",
    groupId: "schema",
    state: "working",
    retired: false,
    sessionId: "sess-sw-backfill",
    assignmentId: "asgn-3",
    assignmentTitle: "Historical invoice backfill job",
    statusLine: "Running batched dry-run on 2024 invoices (chunk 14 of 20)",
    provider: "codex",
    model: "GPT-6 Astra",
    effort: "medium",
    startedAt: isoAgo(34),
    updatedAt: isoAgo(1),
    elapsedLabel: "34m",
    workspaceMode: "own",
    branch: { name: "swarm/7k2m9/backfill", ahead: 3, uncommitted: 2 },
    briefSeq: 15,
    usage: { tokens: 78_200, known: true },
  },
  {
    id: "member-qa-web",
    name: "qa-web",
    role: "helper",
    helperOf: "rollout",
    groupId: "rollout",
    state: "working",
    retired: false,
    sessionId: "sess-sw-qa-web",
    assignmentId: "asgn-7",
    assignmentTitle: "Invoices and payments visual check",
    statusLine: "Capturing empty and paginated states for Invoices table",
    provider: "claude",
    model: "Claude Sonnet 5.5",
    effort: "medium",
    startedAt: isoAgo(26),
    updatedAt: isoAgo(1, 15),
    elapsedLabel: "26m",
    workspaceMode: "own",
    branch: { name: "swarm/7k2m9/qa-web", ahead: 2, uncommitted: 0 },
    briefSeq: 19,
    usage: { tokens: 54_100, known: true },
  },
  {
    id: "member-api",
    name: "api",
    role: "member",
    groupId: "schema",
    state: "waiting_on",
    waitingOn: "schema",
    retired: false,
    sessionId: "sess-sw-api",
    assignmentId: "asgn-4",
    assignmentTitle: "Dual-read billing endpoints",
    statusLine: "Waiting on schema to finalize ledger_entries primary key (#12)",
    provider: "codex",
    model: "GPT-6 Astra",
    effort: "medium",
    startedAt: isoAgo(42),
    updatedAt: isoAgo(7),
    elapsedLabel: "42m",
    workspaceMode: "own",
    branch: { name: "swarm/7k2m9/api", ahead: 1, uncommitted: 0 },
    briefSeq: 3,
    usage: { tokens: 61_500, known: true },
  },
  {
    id: "member-docs",
    name: "docs",
    role: "member",
    groupId: "rollout",
    state: "standing_by",
    retired: false,
    sessionId: "sess-sw-docs",
    assignmentId: "asgn-8",
    assignmentTitle: "Migration runbook and deprecation notes",
    statusLine: "Finished runbook draft and standing by for cutover flag names",
    provider: "claude",
    model: "Claude Sonnet 5.5",
    effort: "low",
    startedAt: isoAgo(38),
    updatedAt: isoAgo(11),
    elapsedLabel: "38m",
    workspaceMode: "own",
    branch: { name: "swarm/7k2m9/docs", ahead: 2, uncommitted: 0 },
    briefSeq: 5,
    usage: { tokens: 29_800, known: true },
  },
  {
    id: "member-metrics",
    name: "metrics",
    role: "helper",
    helperOf: "rollout",
    groupId: "rollout",
    state: "standing_by",
    retired: false,
    sessionId: "sess-sw-metrics",
    assignmentId: "asgn-9",
    assignmentTitle: "Ledger replication lag alerts",
    statusLine: "Added Grafana queries and standing by for smoke check",
    provider: "codex",
    model: "GPT-6 Astra",
    effort: "low",
    startedAt: isoAgo(29),
    updatedAt: isoAgo(9),
    elapsedLabel: "29m",
    workspaceMode: "shared",
    briefSeq: 18,
    usage: { tokens: 24_900, known: true },
  },
];

/** Mixed states preset covering every S9 signal. */
export const ALL_STATES_MEMBERS: readonly SwarmMember[] = [
  ...NORMAL_MEMBERS.slice(0, 2),
  {
    ...NORMAL_MEMBERS[2]!,
    state: "needs_approval",
    statusLine: "Waiting for approval to run scripts/backfill-verify.sh",
  },
  {
    ...NORMAL_MEMBERS[3]!,
    state: "failed",
    statusLine: "Browser runner exited with code 137 during snapshot diff",
  },
  {
    ...NORMAL_MEMBERS[4]!,
    state: "stuck",
    statusLine: "No progress reported for 12m while checking SQLite locks",
  },
  {
    ...NORMAL_MEMBERS[5]!,
    state: "working",
    rateLimited: true,
    statusLine: "Retrying after provider rate limit on claude-sonnet-5-5",
  },
  {
    ...NORMAL_MEMBERS[6]!,
    state: "starting",
    statusLine: "Preparing working copy swarm/7k2m9/metrics",
  },
];

/** Chain of three waiting on each other for Overview `waiting-chain` state. */
export const WAITING_CHAIN_MEMBERS: readonly SwarmMember[] = NORMAL_MEMBERS.map(member => {
  if (member.name === "rollout") {
    return {
      ...member,
      state: "waiting_on",
      waitingOn: "api",
      statusLine: "Waiting on api to expose v2 invoice cursor pagination",
    };
  }
  if (member.name === "qa-web") {
    return {
      ...member,
      state: "waiting_on",
      waitingOn: "rollout",
      statusLine: "Waiting on rollout feature flag before running E2E suite",
    };
  }
  return member;
});

/** Calm preset: no item needs the operator, all live members working or standing by. */
export const CALM_MEMBERS: readonly SwarmMember[] = NORMAL_MEMBERS.map(member =>
  member.name === "rollout"
    ? {
        ...member,
        state: "working",
        statusLine: "Applying rolling cutover window to staging config",
      }
    : member
);

/** Partial usage preset: two providers do not report usage tokens. */
export const PARTIAL_USAGE_MEMBERS: readonly SwarmMember[] = NORMAL_MEMBERS.map(member =>
  member.name === "backfill" || member.name === "api"
    ? { ...member, usage: { tokens: null, known: false } }
    : member
);

/** Finished preset: every member retired cleanly. */
export const FINISHED_MEMBERS: readonly SwarmMember[] = NORMAL_MEMBERS.map((member, index) => ({
  ...member,
  state: "retired",
  retired: true,
  retiredAt: isoAgo(2 + index),
  retiredReason: "Assignment landed on lead branch",
  statusLine: "Retired after landing work",
}));
