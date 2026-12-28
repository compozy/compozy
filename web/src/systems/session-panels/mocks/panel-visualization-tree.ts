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

export function visualizationTree(): PanelTree {
  return {
    protocol_version: 1,
    tabs: [
      {
        id: "overview",
        title: "Overview",
        blocks: [STAGE_TRACK_BLOCK, CRITICAL_PATH_BLOCK, BUDGET_METER_BLOCK],
      },
      { id: "parts", title: "Parts", blocks: [DAG_BLOCK] },
      { id: "activity", title: "Activity", blocks: [LANES_BLOCK, ACTIVITY_LOG_BLOCK] },
      {
        id: "integration",
        title: "Integration",
        blocks: [BRANCH_GRAPH_BLOCK, CONFLICT_MATRIX_BLOCK],
      },
      { id: "review", title: "Review", blocks: [FINDINGS_BLOCK] },
      { id: "delivery", title: "Delivery", blocks: [RUN_TRANSIT_BLOCK, CHECKS_BLOCK] },
    ],
  };
}
