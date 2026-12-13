/**
 * Spec Cycle Block Catalog prototype (`spec-cycle-07-block-catalog`): reference sheet of all
 * 10 proposed generic ADR-006 v2 block kinds with live preview, v1 fallback toggle, and payload schema.
 */
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import type { CatalogFilter } from "./catalog-entries";
import { BlockCatalogScreen } from "./catalog-screen";

export const meta = definePrototype({
  title: "Spec Cycle · Block Catalog",
  spec: "spec-cycle-panel",
  surface: "SC7",
  route: "/sessions/$id",
  states: [
    { id: "all-blocks", label: "SC7 - Catalog - all 10 proposed generic blocks" },
    { id: "stage-track", label: "SC7 - Catalog - stage_track block & progress fallback" },
    { id: "critical-path", label: "SC7 - Catalog - critical_path block & list fallback" },
    { id: "budget-meter", label: "SC7 - Catalog - budget_meter block & metric fallback" },
    { id: "dag", label: "SC7 - Catalog - dag & lanes blocks with fallbacks" },
    { id: "branch-graph", label: "SC7 - Catalog - branch_graph & conflict_matrix blocks" },
    { id: "findings", label: "SC7 - Catalog - findings block & list fallback" },
    { id: "checks-and-transit", label: "SC7 - Catalog - run_transit & checks blocks" },
  ],
});

const FILTER_MAP: Record<string, CatalogFilter> = {
  "all-blocks": "all",
  "stage-track": "stage-track",
  "critical-path": "critical-path",
  "budget-meter": "budget-meter",
  dag: "dag",
  "branch-graph": "branch-graph",
  findings: "findings",
  "checks-and-transit": "checks-and-transit",
};

export default function SpecCycleBlockCatalogPrototype({ state }: PrototypeProps) {
  return <BlockCatalogScreen filter={FILTER_MAP[state] ?? "all"} key={state} />;
}
