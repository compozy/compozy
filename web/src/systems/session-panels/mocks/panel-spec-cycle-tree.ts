// The full spec-cycle panel tree (`_uiux.md` S5 parity): six tabs that follow the approved
// prototype in its running state, built from the per-kind visualization fixtures plus the v1
// blocks the prototype shows beside them, and every per-kind fixture keyed by its kind.
// Stories, the e2e entry and parity captures share them.

import type { PanelBlock, PanelTree } from "../types";
import {
  ACTIVITY_LOG_BLOCK,
  BRANCH_GRAPH_BLOCK,
  CONFLICT_MATRIX_BLOCK,
  FINDINGS_BLOCK,
  LANES_BLOCK,
} from "./panel-history-fixtures";
import {
  BUDGET_METER_BLOCK,
  CHECKS_BLOCK,
  CRITICAL_PATH_BLOCK,
  DAG_BLOCK,
  RUN_TRANSIT_BLOCK,
  STAGE_TRACK_BLOCK,
} from "./panel-visualization-fixtures";

/** Every visualization fixture keyed by its kind; the registry draws each one directly. */
export const VISUALIZATION_FIXTURES: Readonly<Record<string, PanelBlock>> = {
  stage_track: STAGE_TRACK_BLOCK,
  critical_path: CRITICAL_PATH_BLOCK,
  budget_meter: BUDGET_METER_BLOCK,
  dag: DAG_BLOCK,
  activity_log: ACTIVITY_LOG_BLOCK,
  lanes: LANES_BLOCK,
  branch_graph: BRANCH_GRAPH_BLOCK,
  conflict_matrix: CONFLICT_MATRIX_BLOCK,
  findings: FINDINGS_BLOCK,
  checks: CHECKS_BLOCK,
  run_transit: RUN_TRANSIT_BLOCK,
};

/** The builders at work right now, as a v1 list (the prototype's "Right now"). */
export const RIGHT_NOW_BLOCK: PanelBlock = {
  type: "list",
  groups: [
    {
      title: "Right now",
      count: 3,
      rows: [
        {
          id: "S5",
          title: "Async export queue runner and retry policy",
          subtitle: "Guarding the idempotency key on storage retries",
        },
        {
          id: "S6",
          title: "Export dialog with format and range controls",
          subtitle: "Wiring CSV and Parquet format controls",
        },
        {
          id: "S8",
          title: "Billing settings export permissions panel",
          subtitle: "Adding the workspace export role toggle",
        },
      ],
    },
  ],
};

/** The review rounds as a stage track: round 1, the fix, round 2 and verification. */
export const REVIEW_CYCLE_BLOCK: PanelBlock = {
  type: "stage_track",
  id: "review-cycle",
  title: "Review cycle",
  subtitle: "Each review round, the fixes it sent back and the final verification.",
  stages: [
    {
      id: "round-1",
      label: "Round 1",
      status: "done",
      detail: "Two reviewers found 2 must-fix issues.",
    },
    { id: "fix", label: "Fix", status: "done", detail: "The conductor sent both issues back." },
    { id: "round-2", label: "Review · round 2", status: "running", progress: 0.8 },
    { id: "verified", label: "Verified", status: "queued" },
  ],
  loops: [{ id: "review-fix", from: "round-2", to: "fix", count: 1, label: "Sent back for a fix" }],
  fallback: {
    type: "progress",
    label: "Review",
    total: 4,
    segments: [{ label: "Done", tone: "neutral", value: 2 }],
  },
};

const story = (text: string): PanelBlock => ({ type: "text", text });

/**
 * The full spec-cycle panel in its running state: six tabs led by a story sentence, the header
 * with phase, one progress fact and attention, and Technical details folded at the bottom.
 */
export function specCyclePanelTree(): PanelTree {
  return {
    protocol_version: 1,
    header: {
      type: "header",
      title: "Billing export",
      subtitle: "4 of 9 parts done",
      state: { tone: "neutral", word: "Building" },
    },
    tabs: [
      {
        id: "overview",
        title: "Overview",
        blocks: [
          story(
            "4 of 9 parts are done and 3 are being built in parallel right now. Everything is moving smoothly."
          ),
          STAGE_TRACK_BLOCK,
          CRITICAL_PATH_BLOCK,
          BUDGET_METER_BLOCK,
          {
            type: "section",
            title: "Technical details",
            collapsed: true,
            blocks: [
              {
                type: "metric_grid",
                metrics: [
                  { label: "Branch", value: "feat/billing-export" },
                  { label: "Latest commit", value: "e12f94b" },
                ],
              },
            ],
          },
        ],
      },
      {
        id: "parts",
        title: "Parts",
        blocks: [story("4 of 9 parts are done and 3 are being built in parallel."), DAG_BLOCK],
      },
      {
        id: "activity",
        title: "Activity",
        blocks: [
          story("3 builders are working in parallel while 4 finished parts have already landed."),
          RIGHT_NOW_BLOCK,
          LANES_BLOCK,
          ACTIVITY_LOG_BLOCK,
        ],
      },
      {
        id: "integration",
        title: "Integration",
        blocks: [
          story("4 of 9 parts have landed cleanly, and one more is combining right now."),
          BRANCH_GRAPH_BLOCK,
          CONFLICT_MATRIX_BLOCK,
        ],
      },
      {
        id: "review",
        title: "Review",
        blocks: [
          story(
            "Two reviewers are checking the combined work (second round). Two must-fix issues are being repaired before shipping."
          ),
          REVIEW_CYCLE_BLOCK,
          FINDINGS_BLOCK,
        ],
      },
      {
        id: "delivery",
        title: "Delivery",
        blocks: [
          story(
            "A check failed before shipping. The conductor sent it back to Export history for a fix."
          ),
          RUN_TRANSIT_BLOCK,
          CHECKS_BLOCK,
        ],
      },
    ],
  };
}
