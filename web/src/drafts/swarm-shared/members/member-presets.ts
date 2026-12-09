/**
 * Derived SwarmSnapshot presets and runtime fixtures for the Members lane (`swarm-08-members`).
 * Built strictly from `swarm-shared/fixtures/*` so counts, ages, names, and stories agree.
 */
import type {
  RuntimeModelOption,
  RuntimeProviderOption,
  RuntimeSelectorValue,
} from "@/systems/runtime/components/runtime-selector/types";

import {
  LEAD_MEMBER,
  LONG_MEMBER_NAMES,
  NORMAL_MEMBERS,
  VOLUME_LIVE_MEMBERS,
  VOLUME_RETIRED_MEMBERS,
} from "../fixtures/members";
import { NORMAL_MESSAGES, VOLUME_MESSAGES } from "../fixtures/messages";
import {
  NORMAL_SWARM,
  STARTING_SWARM,
  VOLUME_SWARM,
} from "../fixtures/swarm";
import { isoAgo } from "../fixtures/time";
import type { SwarmMember, SwarmMessage, SwarmSnapshot } from "../model";

/**
 * Runtime catalog for the Change Model form (`RuntimeSelector`).
 * Matches the providers and models carried by `members.ts`.
 */
export const SWARM_RUNTIME_PROVIDERS: RuntimeProviderOption[] = [
  { id: "claude", name: "Claude", runtime_provider: "claude", harness: "acp" },
  { id: "codex", name: "Codex", runtime_provider: "codex", harness: "acp" },
];

export const SWARM_RUNTIME_MODELS: RuntimeModelOption[] = [
  {
    id: "claude-opus-5-5",
    provider: "claude",
    name: "Claude Opus 5.5",
    featured: true,
    efforts: ["low", "medium", "high"],
    default_effort: "high",
    availability: "live",
    curated: true,
    supports_tools: true,
    supports_reasoning: true,
  },
  {
    id: "claude-sonnet-5-5",
    provider: "claude",
    name: "Claude Sonnet 5.5",
    featured: true,
    efforts: ["low", "medium", "high"],
    default_effort: "medium",
    availability: "live",
    curated: true,
    supports_tools: true,
    supports_reasoning: true,
  },
  {
    id: "gpt-6-astra",
    provider: "codex",
    name: "GPT-6 Astra",
    featured: true,
    efforts: ["low", "medium", "high"],
    default_effort: "medium",
    availability: "live",
    curated: true,
    supports_tools: true,
    supports_reasoning: true,
  },
];

export function runtimeValueForMember(member: SwarmMember): RuntimeSelectorValue {
  const matched = SWARM_RUNTIME_MODELS.find(
    model => model.name === member.model || model.id === member.model
  );
  return {
    provider: matched?.provider ?? member.provider,
    model: matched?.id ?? SWARM_RUNTIME_MODELS[0]!.id,
    reasoning_effort: member.effort,
  };
}

export function runtimeModelDisplayName(modelId: string): string {
  return SWARM_RUNTIME_MODELS.find(model => model.id === modelId)?.name ?? modelId;
}

/** Lead aligned to the 3h 14m volume swarm age so lead age always equals swarm age. */
const VOLUME_LEAD_MEMBER: SwarmMember = {
  ...LEAD_MEMBER,
  startedAt: VOLUME_SWARM.startedAt,
  elapsedLabel: VOLUME_SWARM.elapsedLabel,
};

/** Volume swarm with lead age matched to the swarm age (3h 14m). */
export const VOLUME_MEMBERS_SWARM: SwarmSnapshot = {
  ...VOLUME_SWARM,
  lead: VOLUME_LEAD_MEMBER,
};

/**
 * Compact mixed roster (`mixed` state) with 1 member per group (2 for Failed and stuck)
 * so every group head — Lead, Needs you, Failed and stuck, Working (with Rate limited),
 * Waiting, and Standing by — lands in the first viewport at 1396x693 with 40 px rows.
 */
const MIXED_LIVE_MEMBERS: readonly SwarmMember[] = [
  NORMAL_MEMBERS[0]!, // rollout: needs_answer
  {
    ...NORMAL_MEMBERS[3]!, // qa-web: failed
    role: "member",
    helperOf: undefined,
    state: "failed",
    statusLine: "Browser runner exited with code 137 during snapshot diff",
  },
  {
    ...NORMAL_MEMBERS[6]!, // metrics: stuck
    role: "member",
    helperOf: undefined,
    state: "stuck",
    statusLine: "No progress reported for 12m while checking SQLite locks",
  },
  {
    ...NORMAL_MEMBERS[2]!, // backfill: working + rateLimited
    role: "member",
    helperOf: undefined,
    state: "working",
    rateLimited: true,
    statusLine: "Retrying chunk 14 of 20 after provider rate limit on gpt-6-astra",
  },
  {
    ...NORMAL_MEMBERS[4]!, // api: waiting_on backfill
    waitingOn: "backfill",
    statusLine: "Dual-read billing endpoints behind ledger_v2 flag",
  },
  NORMAL_MEMBERS[5]!, // docs: standing_by
];

export const MIXED_ROSTER_SWARM: SwarmSnapshot = {
  ...NORMAL_SWARM,
  members: [...MIXED_LIVE_MEMBERS, ...VOLUME_RETIRED_MEMBERS.slice(0, 4)],
};

/** Lead-only swarm (`lead-only` state): swarm just started, no members added yet. */
export const LEAD_ONLY_SWARM: SwarmSnapshot = {
  ...STARTING_SWARM,
  hasPlan: true,
  title: "Billing table migration",
  objective: NORMAL_SWARM.objective,
  lead: {
    ...LEAD_MEMBER,
    startedAt: STARTING_SWARM.startedAt,
    statusLine: "Inspecting migrations/ and dividing assignments before adding members",
    elapsedLabel: STARTING_SWARM.elapsedLabel,
  },
};

/**
 * Helpers showcase (`helpers` state):
 * Every nested helper shares its parent's state bucket so section counts include nested
 * helpers and match the legend 100% (1 needs you, 7 working, 1 waiting, 2 standing by):
 * - `schema` (working, folded): 3 working helpers (`backfill`, `index-audit`, `canary-smoke`)
 * - `qa-web` (working, expanded): 2 working helpers (`visual-diff`, `a11y-check`)
 */
const HELPERS_SHOWCASE_MEMBERS: readonly SwarmMember[] = [
  NORMAL_MEMBERS[0]!, // rollout: needs_answer
  NORMAL_MEMBERS[1]!, // schema: working (parent of 3 folded working helpers)
  NORMAL_MEMBERS[2]!, // backfill: helper of schema (working)
  {
    id: "member-index-audit",
    name: "index-audit",
    role: "helper",
    helperOf: "schema",
    groupId: "schema",
    state: "working",
    retired: false,
    sessionId: "sess-sw-index-audit",
    assignmentId: "asgn-2",
    assignmentTitle: "Verify concurrent index bloat on staging replica",
    statusLine: "Checking pg_stat_progress_create_index on staging replica",
    provider: "claude",
    model: "Claude Sonnet 5.5",
    effort: "low",
    startedAt: isoAgo(22),
    updatedAt: isoAgo(2),
    elapsedLabel: "22m",
    workspaceMode: "shared",
    briefSeq: 26,
    usage: { tokens: 19_400, known: true },
  },
  {
    id: "member-canary-smoke",
    name: "canary-smoke",
    role: "helper",
    helperOf: "schema",
    groupId: "schema",
    state: "working",
    retired: false,
    sessionId: "sess-sw-canary-smoke",
    assignmentId: "asgn-2",
    assignmentTitle: "Staging dual-write smoke probe",
    statusLine: "Checking webhook outbox latency on canary pods",
    provider: "codex",
    model: "GPT-6 Astra",
    effort: "medium",
    startedAt: isoAgo(16),
    updatedAt: isoAgo(1),
    elapsedLabel: "16m",
    workspaceMode: "own",
    branch: { name: "swarm/7k2m9/canary-smoke", ahead: 1, uncommitted: 0 },
    briefSeq: 32,
    usage: { tokens: 27_300, known: true },
  },
  {
    ...NORMAL_MEMBERS[3]!, // qa-web: direct working parent of 2 expanded working helpers
    role: "member",
    helperOf: undefined,
  },
  {
    id: "member-visual-diff",
    name: "visual-diff",
    role: "helper",
    helperOf: "qa-web",
    groupId: "rollout",
    state: "working",
    retired: false,
    sessionId: "sess-sw-visual-diff",
    assignmentId: "asgn-7",
    assignmentTitle: "Compare dark and light invoice table captures",
    statusLine: "Diffing empty and paginated invoice table captures",
    provider: "claude",
    model: "Claude Sonnet 5.5",
    effort: "medium",
    startedAt: isoAgo(19),
    updatedAt: isoAgo(1),
    elapsedLabel: "19m",
    workspaceMode: "own",
    branch: { name: "swarm/7k2m9/visual-diff", ahead: 1, uncommitted: 0 },
    briefSeq: 29,
    usage: { tokens: 21_600, known: true },
  },
  {
    id: "member-a11y-check",
    name: "a11y-check",
    role: "helper",
    helperOf: "qa-web",
    groupId: "rollout",
    state: "working",
    retired: false,
    sessionId: "sess-sw-a11y-check",
    assignmentId: "asgn-7",
    assignmentTitle: "Audit keyboard focus order across billing views",
    statusLine: "Checking tab order and ARIA landmarks on Invoices view",
    provider: "codex",
    model: "GPT-6 Astra",
    effort: "low",
    startedAt: isoAgo(14),
    updatedAt: isoAgo(2),
    elapsedLabel: "14m",
    workspaceMode: "shared",
    briefSeq: 33,
    usage: { tokens: 16_200, known: true },
  },
  NORMAL_MEMBERS[4]!, // api: waiting_on schema
  NORMAL_MEMBERS[5]!, // docs: standing_by
  {
    ...NORMAL_MEMBERS[6]!, // metrics: standing_by
    role: "member",
    helperOf: undefined,
  },
];

export const HELPERS_FOLD_SWARM: SwarmSnapshot = {
  ...NORMAL_SWARM,
  members: HELPERS_SHOWCASE_MEMBERS,
};

/** Long names state (`long-names`): all three exact 32-char live names + synced 3h 14m lead age. */
export const LONG_NAMES_SWARM: SwarmSnapshot = {
  ...VOLUME_MEMBERS_SWARM,
  members: VOLUME_LIVE_MEMBERS,
};

const BASE_DELETED_MEMBER: SwarmMember =
  VOLUME_RETIRED_MEMBERS.find(member => member.sessionDeleted) ?? VOLUME_RETIRED_MEMBERS[2]!;

/** Deleted session member with its own distinct brief sequence (`#11`, distinct from rollout `#4`). */
export const DELETED_SESSION_MEMBER: SwarmMember = {
  ...BASE_DELETED_MEMBER,
  sessionDeleted: true,
  briefSeq: 11,
  statusLine: "Session deleted by operator",
};

/** Swarm preset for `detail-deleted` with synced lead age and distinct briefSeq on deleted member. */
export const DETAIL_DELETED_SWARM: SwarmSnapshot = {
  ...VOLUME_MEMBERS_SWARM,
  members: [
    ...VOLUME_LIVE_MEMBERS,
    ...VOLUME_RETIRED_MEMBERS.map(member =>
      member.id === DELETED_SESSION_MEMBER.id ? DELETED_SESSION_MEMBER : member
    ),
  ],
};

/** Recorded swarm messages for the deleted-session member so its detail view proves messages stay readable. */
const DELETED_MEMBER_MESSAGES: readonly SwarmMessage[] = [
  {
    id: "msg-del-11",
    seq: 11,
    time: isoAgo(96),
    author: { name: "lead", kind: "lead" },
    recipients: [DELETED_SESSION_MEMBER.name],
    kind: "brief",
    text: `Migrate \`tax_lines\` batch 1 into \`ledger_entries\` and verify rounding parity against \`billing_invoices\` (#12).`,
    mentions: [DELETED_SESSION_MEMBER.name],
    cites: [12],
  },
  {
    id: "msg-del-37",
    seq: 37,
    time: isoAgo(24),
    author: { name: DELETED_SESSION_MEMBER.name, kind: "member" },
    recipients: ["lead"],
    kind: "done",
    text: "Verified 48,210 tax-line rows with **0 rounding discrepancies**; landed migration on lead branch.",
    mentions: ["lead"],
    cites: [11],
  },
  {
    id: "msg-del-39",
    seq: 39,
    time: isoAgo(21),
    author: { name: "system", kind: "system" },
    recipients: ["all"],
    kind: "system",
    text: `${DELETED_SESSION_MEMBER.name} retired after landing tax-lines batch 1.`,
    mentions: [],
    cites: [],
  },
];

/** Messages lookup across normal, volume, and deleted-member fixtures. */
export function messagesForMember(
  memberName: string,
  useVolume: boolean
): SwarmMessage[] {
  if (memberName === DELETED_SESSION_MEMBER.name) {
    return [...DELETED_MEMBER_MESSAGES].reverse();
  }
  const source = useVolume ? VOLUME_MESSAGES : NORMAL_MESSAGES;
  const matched: SwarmMessage[] = [];
  for (const msg of source) {
    if (msg.author.name === memberName || msg.recipients.includes(memberName)) {
      matched.push(msg);
    }
  }
  return matched.slice(-4).reverse();
}

export { LONG_MEMBER_NAMES };
