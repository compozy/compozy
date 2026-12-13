// The spec-cycle panel trees (`_uiux.md` S5, S9 parity). `panel-spec-cycle-states.json` is the
// output of the Go producer for one sample run in each prototype state. Regenerate it from
// extensions/spec-cycle with `go run ./scripts/dump-panel.go -out <this folder>/panel-spec-cycle-states.json`.
// Every per-kind fixture stays keyed by its kind for the renderer suites.
// Stories, the e2e entry and parity captures share them.

import type { PanelBlock, PanelTree } from "../types";
import {
  ACTIVITY_LOG_BLOCK,
  BRANCH_GRAPH_BLOCK,
  CONFLICT_MATRIX_BLOCK,
  FINDINGS_BLOCK,
  LANES_BLOCK,
} from "./panel-history-fixtures";
import states from "./panel-spec-cycle-states.json" with { type: "json" };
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

/** The prototype states, in run order, that the Go producer draws for the sample run. */
export const SPEC_CYCLE_STATES = [
  "plan-waiting",
  "running",
  "blocked",
  "conflict",
  "review",
  "ci-red",
  "ready-to-merge",
  "merged",
  "no-forge",
] as const;

export type SpecCycleState = (typeof SPEC_CYCLE_STATES)[number];

const STATE_TREES = states as unknown as Readonly<Record<SpecCycleState, PanelTree>>;

/** The panel tree the Go producer draws for the sample run in one state. */
export function specCycleStateTree(state: SpecCycleState): PanelTree {
  return STATE_TREES[state];
}

function stateTab(state: SpecCycleState, id: string) {
  const tab = STATE_TREES[state].tabs?.find(candidate => candidate.id === id);
  if (!tab) throw new Error(`the ${state} tree has no ${id} tab`);
  return tab;
}

/**
 * One tree that holds every visualization kind, cut from the producer trees: the conflict run for
 * Overview to Integration, the open review for Review and the failed check for Delivery.
 */
export function specCyclePanelTree(): PanelTree {
  const conflict = STATE_TREES.conflict;
  return {
    ...conflict,
    tabs: [
      stateTab("conflict", "overview"),
      stateTab("conflict", "parts"),
      stateTab("conflict", "activity"),
      stateTab("conflict", "integration"),
      stateTab("review", "review"),
      stateTab("ci-red", "delivery"),
    ],
  };
}
