import type { LaneChartArc, LaneChartMilestone, LaneChartSpan } from "@compozy/ui";

import { isoAgo } from "./time";

export { REVIEW_ROUND_ACTIVITY, VOLUME_ACTIVITY } from "./activity-extra";

export interface ActivityLaneFixture {
  id: string;
  title: string;
  subtitle: string;
  avatarSeed: string;
  role: "conductor" | "implementer" | "reviewer";
}

export interface ActivityEventRow {
  id: string;
  at: string;
  actor: string;
  summary: string;
  kind: "dispatch" | "send_back" | "integrate" | "review" | "decision";
  sliceId?: string;
}

export interface ActivityDataset {
  range: { from: string; to: string };
  lanes: readonly ActivityLaneFixture[];
  spans: readonly LaneChartSpan[];
  arcs: readonly LaneChartArc[];
  milestones: readonly LaneChartMilestone[];
  events: readonly ActivityEventRow[];
}

/** One lane per child session (one slice each) so labels and models never truncate. */
export const RUNNING_ACTIVITY: ActivityDataset = {
  range: { from: isoAgo(48), to: isoAgo(0) },
  lanes: [
    {
      id: "conductor",
      title: "Conductor",
      subtitle: "Claude Opus 4.5",
      avatarSeed: "spec-conductor",
      role: "conductor",
    },
    {
      id: "s1",
      title: "S1 Schema",
      subtitle: "Claude Sonnet 4.5",
      avatarSeed: "impl-s1-schema",
      role: "implementer",
    },
    {
      id: "s2",
      title: "S2 Writer",
      subtitle: "Claude Opus 4.5",
      avatarSeed: "impl-s2-writer",
      role: "implementer",
    },
    {
      id: "s3",
      title: "S3 Audit",
      subtitle: "GPT-5.3 Codex",
      avatarSeed: "impl-s3-audit",
      role: "implementer",
    },
    {
      id: "s4",
      title: "S4 Endpoints",
      subtitle: "Claude Opus 4.5",
      avatarSeed: "impl-s4-api",
      role: "implementer",
    },
    {
      id: "s5",
      title: "S5 Queue",
      subtitle: "Claude Opus 4.5",
      avatarSeed: "impl-s5-queue",
      role: "implementer",
    },
    {
      id: "s6",
      title: "S6 Dialog",
      subtitle: "Claude Sonnet 4.5",
      avatarSeed: "impl-s6-dialog",
      role: "implementer",
    },
    {
      id: "s8",
      title: "S8 Perms",
      subtitle: "GPT-5.3 Codex",
      avatarSeed: "impl-s8-perms",
      role: "implementer",
    },
  ],
  spans: [
    {
      id: "sp-cond-spec",
      lane: "conductor",
      from: isoAgo(48),
      to: isoAgo(37),
      tone: "done",
      label: "Spec & slices",
      note: "Authored 6 spec docs and accepted 9 slices",
    },
    {
      id: "sp-cond-orch",
      lane: "conductor",
      from: isoAgo(37),
      to: isoAgo(0),
      tone: "running",
      label: "Orchestrating",
      note: "Squashing landed slices and monitoring 3 live sessions",
    },
    {
      id: "sp-s1",
      lane: "s1",
      from: isoAgo(46),
      to: isoAgo(37),
      tone: "done",
      label: "S1 Schema",
      note: "Export job schema and SQLite migration landed (91ab3f2)",
    },
    {
      id: "sp-s2-r1",
      lane: "s2",
      from: isoAgo(36),
      to: isoAgo(27),
      tone: "done",
      label: "Round 1",
      note: "Initial CSV and Parquet streaming writer",
    },
    {
      id: "sp-s2-r2",
      lane: "s2",
      from: isoAgo(26),
      to: isoAgo(22),
      tone: "done",
      label: "Repair",
      note: "Added 16 MiB row-group flush test and squashed (a7c3e10)",
    },
    {
      id: "sp-s3",
      lane: "s3",
      from: isoAgo(36),
      to: isoAgo(25),
      tone: "done",
      label: "S3 Audit",
      note: "Audit ledger emitter squashed (c4d9081)",
    },
    {
      id: "sp-s4-r1",
      lane: "s4",
      from: isoAgo(21),
      to: isoAgo(13),
      tone: "done",
      label: "Round 1",
      note: "HTTP export routes and signed URLs",
    },
    {
      id: "sp-s4-r2",
      lane: "s4",
      from: isoAgo(12),
      to: isoAgo(8),
      tone: "done",
      label: "Repair",
      note: "Added Cache-Control: private, no-store header (e12f94b)",
    },
    {
      id: "sp-s5-r1",
      lane: "s5",
      from: isoAgo(18),
      to: isoAgo(10),
      tone: "done",
      label: "Round 1",
      note: "Async export queue runner and backoff",
    },
    {
      id: "sp-s5-r2",
      lane: "s5",
      from: isoAgo(9),
      to: isoAgo(0),
      tone: "running",
      label: "Repair",
      note: "Guarding idempotency key on transient storage retry",
    },
    {
      id: "sp-s6",
      lane: "s6",
      from: isoAgo(8),
      to: isoAgo(0),
      tone: "running",
      label: "Dialog",
      note: "Wiring CSV and Parquet format controls",
    },
    {
      id: "sp-s8",
      lane: "s8",
      from: isoAgo(6),
      to: isoAgo(0),
      tone: "running",
      label: "Perms",
      note: "Adding workspace export role toggle",
    },
  ],
  arcs: [
    {
      id: "arc-dispatch-s2",
      fromLane: "conductor",
      toLane: "s2",
      at: isoAgo(36),
      label: "Dispatch S2",
      kind: "handoff",
      detail: "Opened worktree s2-writer after S1 landed",
    },
    {
      id: "arc-sb-s2",
      fromLane: "conductor",
      toLane: "s2",
      at: isoAgo(27),
      label: "Send back S2",
      kind: "return",
      detail: "Missing chunk flush test when Parquet row group crosses 16 MiB",
    },
    {
      id: "arc-sb-s4",
      fromLane: "conductor",
      toLane: "s4",
      at: isoAgo(13),
      label: "Send back S4",
      kind: "return",
      detail: "Signed download URL omitted Cache-Control: private, no-store",
    },
    {
      id: "arc-sb-s5",
      fromLane: "conductor",
      toLane: "s5",
      at: isoAgo(10),
      label: "Send back S5",
      kind: "return",
      detail: "Retry runner re-emitted duplicate audit rows on timeout",
    },
    {
      id: "arc-dispatch-s6",
      fromLane: "conductor",
      toLane: "s6",
      at: isoAgo(8),
      label: "Dispatch S6",
      kind: "handoff",
      detail: "Unblocked frontend Export dialog after S4 landed",
    },
  ],
  milestones: [
    { id: "ms-s1", lane: "s1", at: isoAgo(37), label: "Squashed S1", code: "91ab3f2" },
    { id: "ms-s3", lane: "s3", at: isoAgo(25), label: "Squashed S3", code: "c4d9081" },
    { id: "ms-s2", lane: "s2", at: isoAgo(22), label: "Squashed S2", code: "a7c3e10" },
    { id: "ms-s4", lane: "s4", at: isoAgo(8), label: "Squashed S4", code: "e12f94b" },
  ],
  events: [
    {
      id: "ev-1",
      at: isoAgo(46),
      actor: "Conductor",
      summary: "Dispatched Wave 1: S1 Schema in worktree s1-schema",
      kind: "dispatch",
      sliceId: "S1",
    },
    {
      id: "ev-2",
      at: isoAgo(37),
      actor: "Conductor",
      summary: "Squashed S1 onto feat/billing-export (91ab3f2)",
      kind: "integrate",
      sliceId: "S1",
    },
    {
      id: "ev-3",
      at: isoAgo(27),
      actor: "Conductor",
      summary: "Sent S2 Writer back: add 16 MiB row-group flush assertion",
      kind: "send_back",
      sliceId: "S2",
    },
    {
      id: "ev-4",
      at: isoAgo(22),
      actor: "Conductor",
      summary: "Squashed S2 Writer onto feat/billing-export (a7c3e10)",
      kind: "integrate",
      sliceId: "S2",
    },
    {
      id: "ev-5",
      at: isoAgo(13),
      actor: "Conductor",
      summary: "Sent S4 Endpoints back: add Cache-Control header on signed URL",
      kind: "send_back",
      sliceId: "S4",
    },
    {
      id: "ev-6",
      at: isoAgo(10),
      actor: "Conductor",
      summary: "Sent S5 Queue back: deduplicate audit rows on transient retry",
      kind: "send_back",
      sliceId: "S5",
    },
    {
      id: "ev-7",
      at: isoAgo(8),
      actor: "Conductor",
      summary: "Squashed S4 Endpoints (e12f94b) and dispatched S6 Dialog",
      kind: "integrate",
      sliceId: "S4",
    },
  ],
};
