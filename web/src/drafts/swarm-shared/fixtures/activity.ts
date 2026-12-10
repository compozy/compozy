/**
 * Activity fixtures for S10 (lanes, replay spans, mention edges) and S7 ("Last hour" pulse).
 */
import type { SwarmLaneMark, SwarmLaneSpan, SwarmMentionEdge, SwarmPulseEvent } from "../model";
import { isoAgo } from "./time";

export interface SwarmActivityFixture {
  from: string;
  to: string;
  spans: readonly SwarmLaneSpan[];
  marks: readonly SwarmLaneMark[];
  mentionEdges: readonly SwarmMentionEdge[];
}

/** Normal swarm activity over the last 48 minutes (includes a quiet gap for axis-break testing). */
export const NORMAL_ACTIVITY: SwarmActivityFixture = {
  from: isoAgo(48),
  to: isoAgo(0),
  spans: [
    {
      id: "sp-lead-1",
      laneId: "lead",
      from: isoAgo(48),
      to: isoAgo(40),
      tone: "working",
      label: "Draft plan & briefs",
    },
    { id: "sp-lead-2", laneId: "lead", from: isoAgo(40), to: isoAgo(26), tone: "standing_by" },
    {
      id: "sp-lead-3",
      laneId: "lead",
      from: isoAgo(26),
      to: isoAgo(18),
      tone: "working",
      label: "Review docs & metrics",
    },
    { id: "sp-lead-4", laneId: "lead", from: isoAgo(18), to: isoAgo(6), tone: "standing_by" },
    {
      id: "sp-lead-5",
      laneId: "lead",
      from: isoAgo(6),
      to: isoAgo(0),
      tone: "working",
      label: "Track cutover readiness",
    },

    {
      id: "sp-schema-1",
      laneId: "schema",
      from: isoAgo(45),
      to: isoAgo(30),
      tone: "working",
      label: "Primary key contract",
    },
    { id: "sp-schema-2", laneId: "schema", from: isoAgo(30), to: isoAgo(24), tone: "standing_by" },
    {
      id: "sp-schema-3",
      laneId: "schema",
      from: isoAgo(24),
      to: isoAgo(0),
      tone: "working",
      label: "Concurrent FK & index",
    },

    {
      id: "sp-backfill-1",
      laneId: "backfill",
      from: isoAgo(34),
      to: isoAgo(0),
      tone: "working",
      label: "Dry-run chunks 1–14",
    },

    {
      id: "sp-api-1",
      laneId: "api",
      from: isoAgo(42),
      to: isoAgo(20),
      tone: "working",
      label: "Dual-read queries",
    },
    {
      id: "sp-api-2",
      laneId: "api",
      from: isoAgo(20),
      to: isoAgo(0),
      tone: "waiting",
      label: "Waiting on schema",
    },

    {
      id: "sp-rollout-1",
      laneId: "rollout",
      from: isoAgo(41),
      to: isoAgo(8),
      tone: "working",
      label: "Cutover plan",
    },
    {
      id: "sp-rollout-2",
      laneId: "rollout",
      from: isoAgo(8),
      to: isoAgo(0),
      tone: "needs_you",
      label: "Needs your answer",
    },

    {
      id: "sp-qa-1",
      laneId: "qa-web",
      from: isoAgo(26),
      to: isoAgo(0),
      tone: "working",
      label: "Invoices captures",
    },

    {
      id: "sp-docs-1",
      laneId: "docs",
      from: isoAgo(38),
      to: isoAgo(14),
      tone: "working",
      label: "Migration runbook",
    },
    { id: "sp-docs-2", laneId: "docs", from: isoAgo(14), to: isoAgo(0), tone: "standing_by" },

    {
      id: "sp-metrics-1",
      laneId: "metrics",
      from: isoAgo(29),
      to: isoAgo(11),
      tone: "working",
      label: "Lag alerts",
    },
    { id: "sp-metrics-2", laneId: "metrics", from: isoAgo(11), to: isoAgo(0), tone: "standing_by" },
  ],
  marks: [
    {
      id: "mk-1",
      laneId: "schema",
      at: isoAgo(33),
      kind: "mention",
      refSeq: 12,
      targetLaneId: "api",
      label: "Locked PK contract (#12)",
    },
    {
      id: "mk-2",
      laneId: "schema",
      at: isoAgo(33),
      kind: "mention",
      refSeq: 12,
      targetLaneId: "backfill",
      label: "Shared PK contract (#12)",
    },
    {
      id: "mk-3",
      laneId: "api",
      at: isoAgo(20),
      kind: "mention",
      refSeq: 25,
      targetLaneId: "schema",
      label: "Blocked on composite index (#25)",
    },
    {
      id: "mk-4",
      laneId: "docs",
      at: isoAgo(14),
      kind: "done",
      refSeq: 27,
      label: "Runbook finished (#27)",
    },
    {
      id: "mk-5",
      laneId: "metrics",
      at: isoAgo(11),
      kind: "done",
      refSeq: 28,
      label: "Lag alerts finished (#28)",
    },
    {
      id: "mk-6",
      laneId: "rollout",
      at: isoAgo(8),
      kind: "needs_you",
      refSeq: 38,
      label: "Webhook cutover question (#38)",
    },
  ],
  mentionEdges: [
    { id: "e-lead-schema", from: "lead", to: "schema", weight: 4, messageSeqs: [2, 29, 34, 42] },
    { id: "e-lead-rollout", from: "lead", to: "rollout", weight: 3, messageSeqs: [4, 29, 42] },
    { id: "e-schema-api", from: "schema", to: "api", weight: 5, messageSeqs: [12, 26, 39] },
    { id: "e-api-schema", from: "api", to: "schema", weight: 4, messageSeqs: [7, 13, 25, 37] },
    {
      id: "e-schema-backfill",
      from: "schema",
      to: "backfill",
      weight: 5,
      messageSeqs: [10, 12, 15, 34],
    },
    {
      id: "e-backfill-schema",
      from: "backfill",
      to: "schema",
      weight: 4,
      messageSeqs: [14, 20, 30, 41],
    },
    { id: "e-rollout-qa", from: "rollout", to: "qa-web", weight: 3, messageSeqs: [8, 19, 36] },
    {
      id: "e-rollout-metrics",
      from: "rollout",
      to: "metrics",
      weight: 3,
      messageSeqs: [8, 18, 28],
    },
    { id: "e-rollout-operator", from: "rollout", to: "operator", weight: 2, messageSeqs: [38] },
  ],
};

/** Pulse events for the "Last hour" sparkline in Overview (cross-highlighted with attention rows). */
export const NORMAL_PULSE_EVENTS: readonly SwarmPulseEvent[] = [
  {
    id: "pe-1",
    at: isoAgo(44),
    kind: "note",
    title: "Plan recorded for Billing table migration",
    memberName: "lead",
    messageSeq: 1,
  },
  {
    id: "pe-2",
    at: isoAgo(33),
    kind: "done",
    title: "Locked ledger primary-key contract (#12)",
    memberName: "schema",
    messageSeq: 12,
  },
  {
    id: "pe-3",
    at: isoAgo(25),
    kind: "note",
    title: "Batch pacing tuned to 1,000 rows",
    memberName: "backfill",
    messageSeq: 20,
  },
  {
    id: "pe-4",
    at: isoAgo(20),
    kind: "note",
    title: "api waiting on schema composite index",
    memberName: "api",
    messageSeq: 25,
  },
  {
    id: "pe-5",
    at: isoAgo(14),
    kind: "done",
    title: "Migration runbook finished",
    memberName: "docs",
    messageSeq: 27,
  },
  {
    id: "pe-6",
    at: isoAgo(11),
    kind: "done",
    title: "Replication lag alerts finished",
    memberName: "metrics",
    messageSeq: 28,
  },
  {
    id: "pe-7",
    at: isoAgo(8),
    kind: "needs",
    title: "Cutover webhook policy needs your answer",
    memberName: "rollout",
    attentionId: "attn-q1",
    messageSeq: 38,
  },
  {
    id: "pe-8",
    at: isoAgo(3),
    kind: "note",
    title: "Invoices table pass 4 captured",
    memberName: "qa-web",
    messageSeq: 40,
  },
];

export const MANY_ATTENTION_PULSE_EVENTS: readonly SwarmPulseEvent[] = [
  {
    id: "pe-m1",
    at: isoAgo(19),
    kind: "needs",
    title: "rollout asks about nightly webhooks",
    memberName: "rollout",
    attentionId: "attn-q1",
  },
  {
    id: "pe-m2",
    at: isoAgo(15),
    kind: "needs",
    title: "backfill asks to run backfill-verify.sh",
    memberName: "backfill",
    attentionId: "attn-approval",
  },
  {
    id: "pe-m3",
    at: isoAgo(11),
    kind: "failed",
    title: "qa-web browser runner failed (exit 137)",
    memberName: "qa-web",
    attentionId: "attn-failed-member",
  },
  {
    id: "pe-m4",
    at: isoAgo(8),
    kind: "needs",
    title: "No progress for 10m before pause",
    memberName: "lead",
    attentionId: "attn-stall",
  },
  {
    id: "pe-m5",
    at: isoAgo(5),
    kind: "needs",
    title: "Token spend limit reached (1.0M)",
    memberName: "lead",
    attentionId: "attn-limit",
  },
  {
    id: "pe-m6",
    at: isoAgo(2),
    kind: "failed",
    title: "Could not add tax-audit member",
    memberName: "lead",
    attentionId: "attn-failed-add",
  },
];
