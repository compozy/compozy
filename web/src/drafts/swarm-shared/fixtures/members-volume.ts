/**
 * Volume member fixtures: 86 members (4 live including all three exact 32-char names,
 * plus 82 retired). Re-exported from `./members.ts`.
 */
import type { SwarmMember } from "../model";
import { isoAgo } from "./time";

export const LONG_MEMBER_NAMES = [
  "invoice-schema-validator-rewrite",
  "webhook-retry-policy-integration",
  "customer-portal-invoice-download",
] as const;

const RETIRED_ROLES = [
  "ledger-index",
  "invoice-export",
  "tax-lines",
  "refund-audit",
  "credit-note",
  "payout-batch",
  "currency-fx",
  "seat-proration",
  "dunning-retry",
  "receipt-pdf",
  "stripe-sync",
  "audit-trail",
] as const;

const RETIRED_REASONS = [
  "Assignment landed on lead branch",
  "Merged and working copy removed",
  "Superseded after schema v2",
  "Kept working copy: 1 unmerged commit",
] as const;

function buildRetiredVolumeMembers(count: number): SwarmMember[] {
  const rows: SwarmMember[] = [];
  for (let i = 0; i < count; i++) {
    const role = RETIRED_ROLES[i % RETIRED_ROLES.length]!;
    const batch = Math.floor(i / RETIRED_ROLES.length) + 1;
    const seq = i + 5;
    const name = `${role}-${String(batch).padStart(2, "0")}`;
    const kept = i % 11 === 0;
    const deleted = i === 2 || i === 19;
    rows.push({
      id: `member-${String(seq).padStart(3, "0")}`,
      name,
      role: i % 5 === 0 ? "helper" : "member",
      helperOf: i % 5 === 0 ? "schema" : undefined,
      groupId: i % 2 === 0 ? "schema" : "rollout",
      state: "retired",
      retired: true,
      retiredAt: isoAgo(15 + i * 3),
      retiredReason: RETIRED_REASONS[i % RETIRED_REASONS.length],
      sessionDeleted: deleted,
      sessionId: `sess-sw-ret-${String(seq).padStart(3, "0")}`,
      assignmentId: `asgn-vol-${String(seq).padStart(3, "0")}`,
      assignmentTitle: `Migrate ${role.replace("-", " ")} batch ${batch}`,
      statusLine: deleted ? "Session deleted by operator" : "Retired after landing changes",
      provider: i % 2 === 0 ? "claude" : "codex",
      model: i % 3 === 0 ? "Claude Opus 5.5" : i % 2 === 0 ? "Claude Sonnet 5.5" : "GPT-6 Astra",
      effort: i % 3 === 0 ? "high" : "medium",
      startedAt: isoAgo(90 + i * 4),
      updatedAt: isoAgo(15 + i * 3),
      elapsedLabel: `${12 + (i % 24)}m`,
      workspaceMode: "own",
      branch: kept
        ? {
            name: `swarm/7k2m9/${name}`,
            ahead: 1,
            uncommitted: 0,
            keptReason: "1 commit not yet merged into lead checkout",
          }
        : undefined,
      briefSeq: 2 + i,
      usage: { tokens: 18_500 + (i % 9) * 4_200, known: true },
    });
  }
  return rows;
}

/** Volume swarm: 4 live members including all three exact 32-char names. */
export const VOLUME_LIVE_MEMBERS: readonly SwarmMember[] = [
  {
    id: "member-001",
    name: LONG_MEMBER_NAMES[0],
    role: "member",
    groupId: "schema",
    state: "working",
    retired: false,
    sessionId: "sess-sw-vol-001",
    assignmentId: "asgn-vol-001",
    assignmentTitle: "Validate ledger foreign keys across all 14 invoice partitions",
    statusLine: "Checking partition 11 of 14 against staging checksums",
    provider: "claude",
    model: "Claude Opus 5.5",
    effort: "high",
    startedAt: isoAgo(52),
    updatedAt: isoAgo(0, 40),
    elapsedLabel: "52m",
    workspaceMode: "own",
    branch: { name: `swarm/7k2m9/${LONG_MEMBER_NAMES[0]}`, ahead: 5, uncommitted: 1 },
    briefSeq: 240,
    usage: { tokens: 142_000, known: true },
  },
  {
    id: "member-002",
    name: LONG_MEMBER_NAMES[1],
    role: "member",
    groupId: "rollout",
    state: "needs_answer",
    retired: false,
    sessionId: "sess-sw-vol-002",
    assignmentId: "asgn-vol-002",
    assignmentTitle: "Configure webhook retry backoff during cutover window",
    statusLine: "Waiting on your answer for cutover retry cap",
    provider: "codex",
    model: "GPT-6 Astra",
    effort: "high",
    startedAt: isoAgo(44),
    updatedAt: isoAgo(3),
    elapsedLabel: "44m",
    workspaceMode: "own",
    branch: { name: `swarm/7k2m9/${LONG_MEMBER_NAMES[1]}`, ahead: 3, uncommitted: 0 },
    briefSeq: 244,
    usage: { tokens: 96_500, known: true },
  },
  {
    id: "member-003",
    name: LONG_MEMBER_NAMES[2],
    role: "helper",
    helperOf: LONG_MEMBER_NAMES[0],
    groupId: "rollout",
    state: "waiting_on",
    waitingOn: LONG_MEMBER_NAMES[0],
    retired: false,
    sessionId: "sess-sw-vol-003",
    assignmentId: "asgn-vol-003",
    assignmentTitle: "Verify PDF download endpoint against new ledger schema",
    statusLine: `Waiting on ${LONG_MEMBER_NAMES[0]} to lock invoice_id column`,
    provider: "claude",
    model: "Claude Sonnet 5.5",
    effort: "medium",
    startedAt: isoAgo(31),
    updatedAt: isoAgo(5),
    elapsedLabel: "31m",
    workspaceMode: "own",
    branch: { name: `swarm/7k2m9/${LONG_MEMBER_NAMES[2]}`, ahead: 2, uncommitted: 0 },
    briefSeq: 251,
    usage: { tokens: 63_200, known: true },
  },
  {
    id: "member-004",
    name: "rollout",
    role: "member",
    groupId: "rollout",
    state: "standing_by",
    retired: false,
    sessionId: "sess-sw-vol-004",
    assignmentId: "asgn-vol-004",
    assignmentTitle: "Final traffic shift checklist",
    statusLine: "Standing by until schema validation finishes",
    provider: "claude",
    model: "Claude Opus 5.5",
    effort: "medium",
    startedAt: isoAgo(48),
    updatedAt: isoAgo(8),
    elapsedLabel: "48m",
    workspaceMode: "shared",
    briefSeq: 242,
    usage: { tokens: 58_400, known: true },
  },
];

export const VOLUME_RETIRED_MEMBERS: readonly SwarmMember[] = buildRetiredVolumeMembers(82);

export const VOLUME_MEMBERS: readonly SwarmMember[] = [
  ...VOLUME_LIVE_MEMBERS,
  ...VOLUME_RETIRED_MEMBERS,
];
