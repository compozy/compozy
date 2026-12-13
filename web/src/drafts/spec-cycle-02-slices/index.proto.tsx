/**
 * Spec Cycle Slices DAG prototype (`spec-cycle-02-slices`): React Flow dependency graph
 * with `DagNodeCard`, critical-path emphasis, table view toggle, and slice detail drawer.
 */
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import {
  BLOCKED_SPEC,
  PLAN_WAITING_SPEC,
  REVIEW_OPEN_SPEC,
  RUNNING_SPEC,
  SEND_BACK_SPEC,
  VOLUME_24_SPEC,
} from "../spec-cycle-shared/fixtures/snapshots";
import { SlicesScreen, type SlicesPreset } from "./slices-screen";

export const meta = definePrototype({
  title: "Spec Cycle · Slices",
  spec: "spec-cycle-panel",
  surface: "SC2",
  route: "/sessions/$id",
  states: [
    { id: "running", label: "SC2 - Slices - running dependency DAG (9 slices)" },
    { id: "slice-selected", label: "SC2 - Slices - S5 selected with dependency cone & detail" },
    { id: "plan-proposed", label: "SC2 - Slices - proposed slice plan before dispatch" },
    { id: "send-back", label: "SC2 - Slices - send-back counters visible on S2, S4, S5" },
    { id: "blocked", label: "SC2 - Slices - S5 blocked on critical path" },
    { id: "all-integrated", label: "SC2 - Slices - all 9 slices integrated" },
    { id: "table-view", label: "SC2 - Slices - table fallback view" },
    { id: "volume-24", label: "SC2 - Slices - volume DAG (24 slices, critical filter)" },
  ],
});

const BASE: SlicesPreset = {
  snapshot: RUNNING_SPEC,
};

const PRESETS: Record<string, SlicesPreset> = {
  running: BASE,
  "slice-selected": { snapshot: RUNNING_SPEC, defaultSelectedId: "S5" },
  "plan-proposed": { snapshot: PLAN_WAITING_SPEC },
  "send-back": { snapshot: SEND_BACK_SPEC, defaultSelectedId: "S5" },
  blocked: { snapshot: BLOCKED_SPEC, defaultSelectedId: "S5" },
  "all-integrated": { snapshot: REVIEW_OPEN_SPEC },
  "table-view": { snapshot: RUNNING_SPEC, defaultView: "table", defaultSelectedId: "S4" },
  "volume-24": { snapshot: VOLUME_24_SPEC, defaultCriticalOnly: false },
};

export default function SpecCycleSlicesPrototype({ state }: PrototypeProps) {
  return <SlicesScreen key={state} preset={PRESETS[state] ?? BASE} />;
}
