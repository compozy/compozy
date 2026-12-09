/**
 * Lane-local supplemental fixtures for S10 states not yet exported from `fixtures/activity.ts`:
 * - `VOLUME_ACTIVITY`: 3h 14m run matching `VOLUME_SWARM` (86 members: 4 live + 82 retired)
 *   with a genuine 92-minute idle stretch collapsed by `axisBreaks`, plus a failed retry span.
 * - `EMPTY_GRAPH_ACTIVITY`: empty mention edges for `graph-empty`.
 */
import type { SwarmActivityFixture } from "../fixtures/activity";
import { LONG_MEMBER_NAMES } from "../fixtures/members";
import { isoAgo } from "../fixtures/time";
import type { SwarmLaneSpan } from "../model";

/**
 * Volume activity over 194 minutes (`3h 14m`, matching `VOLUME_SWARM`).
 * Includes a 92-minute quiet stretch from 148m ago to 56m ago where no live member worked,
 * exercising the `span-waterfall-axis` idle-break collapse (`+1h 32m`).
 */
export const VOLUME_ACTIVITY: SwarmActivityFixture = {
  from: isoAgo(194),
  to: isoAgo(0),
  spans: [
    {
      id: "vsp-lead-1",
      laneId: "lead",
      from: isoAgo(194),
      to: isoAgo(176),
      tone: "working",
      label: "Split 14 invoice partitions",
    },
    {
      id: "vsp-lead-2",
      laneId: "lead",
      from: isoAgo(176),
      to: isoAgo(56),
      tone: "standing_by",
    },
    {
      id: "vsp-lead-3",
      laneId: "lead",
      from: isoAgo(56),
      to: isoAgo(38),
      tone: "working",
      label: "Review partition digests",
    },
    {
      id: "vsp-lead-4",
      laneId: "lead",
      from: isoAgo(38),
      to: isoAgo(12),
      tone: "standing_by",
    },
    {
      id: "vsp-lead-5",
      laneId: "lead",
      from: isoAgo(12),
      to: isoAgo(0),
      tone: "working",
      label: "Coordinate final cutover",
    },

    {
      id: "vsp-val-1",
      laneId: LONG_MEMBER_NAMES[0],
      from: isoAgo(182),
      to: isoAgo(166),
      tone: "working",
      label: "Verify partitions 1 to 6",
    },
    {
      id: "vsp-val-2",
      laneId: LONG_MEMBER_NAMES[0],
      from: isoAgo(166),
      to: isoAgo(154),
      tone: "failed",
      label: "Staging snapshot lock timeout",
    },
    {
      id: "vsp-val-3",
      laneId: LONG_MEMBER_NAMES[0],
      from: isoAgo(52),
      to: isoAgo(0),
      tone: "working",
      label: "Partitions 11 to 14 checksums",
    },

    {
      id: "vsp-hook-1",
      laneId: LONG_MEMBER_NAMES[1],
      from: isoAgo(174),
      to: isoAgo(148),
      tone: "working",
      label: "Audit webhook retry policies",
    },
    {
      id: "vsp-hook-2",
      laneId: LONG_MEMBER_NAMES[1],
      from: isoAgo(44),
      to: isoAgo(10),
      tone: "working",
      label: "Backoff cap during cutover",
    },
    {
      id: "vsp-hook-3",
      laneId: LONG_MEMBER_NAMES[1],
      from: isoAgo(10),
      to: isoAgo(0),
      tone: "needs_you",
      label: "Needs your answer",
    },

    {
      id: "vsp-pdf-1",
      laneId: LONG_MEMBER_NAMES[2],
      from: isoAgo(31),
      to: isoAgo(16),
      tone: "working",
      label: "Verify PDF download queries",
    },
    {
      id: "vsp-pdf-2",
      laneId: LONG_MEMBER_NAMES[2],
      from: isoAgo(16),
      to: isoAgo(0),
      tone: "waiting",
      label: `Waiting on ${LONG_MEMBER_NAMES[0]}`,
    },

    {
      id: "vsp-roll-1",
      laneId: "rollout",
      from: isoAgo(48),
      to: isoAgo(22),
      tone: "working",
      label: "Final traffic shift checklist",
    },
    {
      id: "vsp-roll-2",
      laneId: "rollout",
      from: isoAgo(22),
      to: isoAgo(0),
      tone: "standing_by",
    },
  ],
  marks: [
    {
      id: "vmk-1",
      laneId: "lead",
      at: isoAgo(176),
      kind: "mention",
      refSeq: 12,
      targetLaneId: LONG_MEMBER_NAMES[0],
      label: "Assigned partition checksum pass (#12)",
    },
    {
      id: "vmk-2",
      laneId: LONG_MEMBER_NAMES[0],
      at: isoAgo(154),
      kind: "failed",
      refSeq: 118,
      label: "Snapshot lock timeout on partition 7 (#118)",
    },
    {
      id: "vmk-3",
      laneId: LONG_MEMBER_NAMES[2],
      at: isoAgo(16),
      kind: "mention",
      refSeq: 268,
      targetLaneId: LONG_MEMBER_NAMES[0],
      label: "Waiting on invoice_id column lock (#268)",
    },
    {
      id: "vmk-4",
      laneId: LONG_MEMBER_NAMES[1],
      at: isoAgo(10),
      kind: "needs_you",
      refSeq: 291,
      label: "Retry cap question for cutover (#291)",
    },
  ],
  mentionEdges: [
    { id: "ve-1", from: "lead", to: LONG_MEMBER_NAMES[0], weight: 6, messageSeqs: [12, 240, 284] },
    { id: "ve-2", from: "lead", to: LONG_MEMBER_NAMES[1], weight: 4, messageSeqs: [244, 291] },
    {
      id: "ve-3",
      from: LONG_MEMBER_NAMES[2],
      to: LONG_MEMBER_NAMES[0],
      weight: 5,
      messageSeqs: [251, 268],
    },
    { id: "ve-4", from: LONG_MEMBER_NAMES[1], to: "operator", weight: 2, messageSeqs: [291] },
    { id: "ve-5", from: "rollout", to: "lead", weight: 3, messageSeqs: [242, 291] },
  ],
};

/** Representative summary spans for the folded "Previous members (82)" lane row. */
export const VOLUME_RETIRED_PREVIEW_SPANS: readonly SwarmLaneSpan[] = [
  {
    id: "vret-1",
    laneId: "ledger-index-01",
    from: isoAgo(188),
    to: isoAgo(158),
    tone: "working",
    label: "Ledger index batch 1",
  },
  {
    id: "vret-2",
    laneId: "invoice-export-01",
    from: isoAgo(180),
    to: isoAgo(152),
    tone: "working",
    label: "Invoice export batch 1",
  },
  {
    id: "vret-3",
    laneId: "tax-lines-01",
    from: isoAgo(54),
    to: isoAgo(28),
    tone: "working",
    label: "Tax lines batch 1",
  },
  {
    id: "vret-4",
    laneId: "refund-audit-01",
    from: isoAgo(46),
    to: isoAgo(18),
    tone: "working",
    label: "Refund audit batch 1",
  },
];

/** Empty mentions fixture for `graph-empty` ("Nobody has mentioned anyone yet."). */
export const EMPTY_GRAPH_ACTIVITY: SwarmActivityFixture = {
  from: isoAgo(1),
  to: isoAgo(0),
  spans: [
    {
      id: "esp-lead-1",
      laneId: "lead",
      from: isoAgo(1),
      to: isoAgo(0),
      tone: "working",
      label: "Drafting initial plan",
    },
  ],
  marks: [],
  mentionEdges: [],
};
