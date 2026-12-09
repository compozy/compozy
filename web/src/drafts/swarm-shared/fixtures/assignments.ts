/**
 * Group, assignment, and attention item fixtures for Overview and Volume states.
 * Re-exported from `./swarm.ts`.
 */
import type { PermissionRequest } from "@/systems/session/types";

import type { SwarmAssignment, SwarmAttentionItem, SwarmGroup } from "../model";
import { LONG_MEMBER_NAMES, VOLUME_MEMBERS } from "./members-volume";
import { isoAgo } from "./time";

export const NORMAL_GROUPS: readonly SwarmGroup[] = [
  { id: "schema", name: "Schema", title: "Schema" },
  { id: "rollout", name: "Rollout", title: "Rollout" },
];

/** 9 assignments across 2 groups ("Schema": 5, "Rollout": 4). 4 finished, 5 active. */
export const NORMAL_ASSIGNMENTS: readonly SwarmAssignment[] = [
  {
    id: "asgn-1",
    groupId: "schema",
    title: "Create ledger_entries table and UUID v7 primary key",
    memberName: "schema",
    state: "finished",
    statusLine: "Landed in 20261209_01_ledger_entries.sql (#12)",
    updatedAt: isoAgo(33),
  },
  {
    id: "asgn-2",
    groupId: "schema",
    title: "Ledger foreign-key constraints and composite index",
    memberName: "schema",
    state: "open",
    statusLine: "Validating ledger_entries indexes against staging snapshot",
    updatedAt: isoAgo(0, 25),
  },
  {
    id: "asgn-3",
    groupId: "schema",
    title: "Historical invoice backfill dry-run (2024–2026)",
    memberName: "backfill",
    state: "open",
    statusLine: "Running batched dry-run (chunk 14 of 20)",
    updatedAt: isoAgo(1),
  },
  {
    id: "asgn-4",
    groupId: "schema",
    title: "Dual-read billing endpoints behind ledger_v2 flag",
    memberName: "api",
    state: "waiting",
    waitingOn: "schema",
    statusLine: "Waiting on schema composite index (#25)",
    updatedAt: isoAgo(7),
  },
  {
    id: "asgn-5",
    groupId: "schema",
    title: "Verify zero digest drift on 2024 invoice archive",
    memberName: "backfill",
    state: "finished",
    statusLine: "310k rows verified with 0 mismatches (#20)",
    updatedAt: isoAgo(24),
  },
  {
    id: "asgn-6",
    groupId: "rollout",
    title: "Dual-write cutover plan and webhook pause policy",
    memberName: "rollout",
    state: "needs_you",
    statusLine: "Needs your answer on nightly partner webhooks (#38)",
    updatedAt: isoAgo(4),
  },
  {
    id: "asgn-7",
    groupId: "rollout",
    title: "Invoices and payments visual regression pass",
    memberName: "qa-web",
    state: "open",
    statusLine: "Capturing empty and paginated states for Invoices table",
    updatedAt: isoAgo(1, 15),
  },
  {
    id: "asgn-8",
    groupId: "rollout",
    title: "Migration runbook and API deprecation notes",
    memberName: "docs",
    state: "finished",
    statusLine: "Landed 2 commits on swarm/7k2m9/docs (#27)",
    updatedAt: isoAgo(14),
  },
  {
    id: "asgn-9",
    groupId: "rollout",
    title: "Ledger replication lag panel and alerts",
    memberName: "metrics",
    state: "finished",
    statusLine: "Added Grafana queries, steady 18ms p95 (#28)",
    updatedAt: isoAgo(11),
  },
];

export const QUESTION_CUTOVER_ITEM: SwarmAttentionItem = {
  id: "attn-q1",
  kind: "question",
  since: isoAgo(8),
  memberName: "rollout",
  sessionId: "sess-sw-rollout",
  title: "How should nightly partner webhooks behave during the 90-second cutover?",
  detail: "Cutover switches writes from billing_invoices to ledger_entries at 02:00 UTC.",
  status: "open",
  allowOwnWords: true,
  choices: [
    {
      id: "queue-outbox",
      title: "Queue webhooks in the outbox and flush after cutover",
      summary: "Zero dropped partner deliveries; adds up to 90s latency during the switch.",
      recommended: true,
    },
    {
      id: "pause-window",
      title: "Pause nightly webhooks for a 5-minute maintenance window",
      summary: "Simpler rollback path; partners see a scheduled pause notice.",
    },
    {
      id: "dual-deliver",
      title: "Keep webhooks live with idempotency keys on both tables",
      summary: "No delivery delay, but requires backfilling webhook_events before cutover.",
    },
  ],
};

const BACKFILL_PERMISSION: PermissionRequest = {
  requestId: "perm-sw-backfill-1",
  toolId: "compozy__terminal_exec",
  toolName: "compozy__terminal_exec",
  toolInput: {
    command: "bash",
    args: ["scripts/backfill-verify.sh", "--staging", "--batch-size=1000"],
    cwd: "~/Dev/compozy",
    risk: "ordinary",
  },
  action: "execute",
  resource: "",
};

/** Six distinct attention kinds, oldest first, for `needs-you-many`. */
export const MANY_ATTENTION_ITEMS: readonly SwarmAttentionItem[] = [
  { ...QUESTION_CUTOVER_ITEM, since: isoAgo(19) },
  {
    id: "attn-approval",
    kind: "approval",
    since: isoAgo(15),
    memberName: "backfill",
    sessionId: "sess-sw-backfill",
    title: "Allow backfill to run staging checksum verification?",
    detail: "Reads billing_invoices and ledger_entries on staging replica (read-only).",
    status: "open",
    permission: BACKFILL_PERMISSION,
    permissionSubject: null,
  },
  {
    id: "attn-failed-member",
    kind: "failed_member",
    since: isoAgo(11),
    memberName: "qa-web",
    sessionId: "sess-sw-qa-web",
    title: "qa-web failed while capturing payment history",
    detail: "Headless browser process exited with code 137 (out of memory) on pass 4.",
    status: "open",
    primaryActionLabel: "Open conversation",
    secondaryActionLabel: "Retire member",
  },
  {
    id: "attn-stall",
    kind: "stall",
    since: isoAgo(8),
    memberName: "lead",
    sessionId: "sess-sw-lead",
    title: "No progress for 10m before pause",
    detail: "No member completed a turn for 10 minutes while api waited on SQLite locks.",
    status: "open",
    primaryActionLabel: "Message lead",
  },
  {
    id: "attn-limit",
    kind: "limit_reached",
    since: isoAgo(5),
    memberName: "lead",
    title: "Spend limit reached (1.0M of 1.0M tokens)",
    detail: "The swarm paused automatically. Raise or remove the spend limit to resume.",
    status: "open",
    primaryActionLabel: "Raise limit",
  },
  {
    id: "attn-failed-add",
    kind: "failed_add",
    since: isoAgo(2),
    memberName: "lead",
    title: "Could not add member tax-audit",
    detail:
      "Live-member limit reached (7 of 7 live members). Retire a standing-by member or raise the limit.",
    status: "open",
    primaryActionLabel: "Adjust limits",
  },
];

/** Coherent cutover retry-cap question for `VOLUME_SWARM`. */
export const VOLUME_RETRY_CAP_ITEM: SwarmAttentionItem = {
  id: "attn-vol-q1",
  kind: "question",
  since: isoAgo(8),
  memberName: LONG_MEMBER_NAMES[1],
  sessionId: "sess-sw-vol-002",
  title: "Should the cutover webhook retry cap stay at 5 attempts?",
  detail:
    "webhook-retry-policy-integration measured transient 502 spikes during staging replay.",
  status: "open",
  allowOwnWords: true,
  choices: [
    {
      id: "keep-five",
      title: "Keep the 5-attempt cap with exponential backoff",
      summary: "Bounds replay window to 4 minutes before routing stragglers to dead-letter.",
      recommended: true,
    },
    {
      id: "raise-eight",
      title: "Raise the cap to 8 attempts during cutover",
      summary: "Absorbs longer partner outages; delays dead-letter alerts by 11 minutes.",
    },
    {
      id: "hold-manual",
      title: "Hold retries for manual replay after cutover",
      summary: "Zero failed deliveries, but requires an operator replay once traffic settles.",
    },
  ],
};

export const VOLUME_GROUPS: readonly SwarmGroup[] = [
  { id: "schema", name: "Schema", title: "Schema" },
  { id: "backfill", name: "Backfill", title: "Backfill" },
  { id: "endpoints", name: "Endpoints", title: "Endpoints" },
  { id: "rollout", name: "Rollout", title: "Rollout" },
];

function buildVolumeAssignments(total = 80): SwarmAssignment[] {
  const list: SwarmAssignment[] = [];
  for (let i = 1; i <= total; i++) {
    const group = VOLUME_GROUPS[(i - 1) % VOLUME_GROUPS.length]!;
    const isLive = i <= 4;
    const memberName = isLive
      ? i === 1
        ? LONG_MEMBER_NAMES[0]
        : i === 2
          ? LONG_MEMBER_NAMES[1]
          : i === 3
            ? LONG_MEMBER_NAMES[2]
            : "rollout"
      : VOLUME_MEMBERS[Math.min(VOLUME_MEMBERS.length - 1, 3 + i)]!.name;
    const state =
      i === 1
        ? "open"
        : i === 2
          ? "needs_you"
          : i === 3
            ? "waiting"
            : i === 4
              ? "open"
              : "finished";
    list.push({
      id: `asgn-vol-${String(i).padStart(3, "0")}`,
      groupId: group.id,
      title:
        i === 1
          ? "Validate ledger foreign keys across all 14 invoice partitions"
          : i === 2
            ? "Configure webhook retry backoff during cutover window"
            : i === 3
              ? "Verify PDF download endpoint against new ledger schema"
              : i === 4
                ? "Final traffic shift checklist and smoke verification"
                : `${group.title} batch ${String(i).padStart(2, "0")}: verify parity and land commit`,
      memberName,
      state,
      waitingOn: i === 3 ? LONG_MEMBER_NAMES[0] : undefined,
      statusLine:
        state === "finished"
          ? "Landed and verified on lead branch"
          : state === "needs_you"
            ? "Waiting on your answer for cutover retry cap"
            : state === "waiting"
              ? `Waiting on ${LONG_MEMBER_NAMES[0]}`
              : "Running staging verification pass",
      updatedAt: isoAgo(isLive ? i : 12 + i * 2),
    });
  }
  return list;
}

export const VOLUME_ASSIGNMENTS: readonly SwarmAssignment[] = buildVolumeAssignments(80);
