/**
 * Spec Cycle Overview prototype (`spec-cycle-01-overview`): reference screen covering every
 * phase and edge state of a spec run inside the real CompozyOS session window.
 */
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import {
  AUTHORING_SPEC,
  BLOCKED_SPEC,
  CI_RED_SPEC,
  CONFLICT_SPEC,
  DELIVERED_SPEC,
  FAILED_SPEC,
  PLAN_WAITING_SPEC,
  REVIEW_OPEN_SPEC,
  RUNNING_SPEC,
  SEND_BACK_SPEC,
  VOLUME_24_SPEC,
} from "../spec-cycle-shared/fixtures/snapshots";
import { OverviewScreen, type OverviewPreset } from "./overview-screen";

export const meta = definePrototype({
  title: "Spec Cycle · Overview",
  spec: "spec-cycle-panel",
  surface: "SC1",
  route: "/sessions/$id",
  states: [
    { id: "running", label: "SC1 - Overview - running (4 of 9 parts done, no input needed)" },
    { id: "authoring", label: "SC1 - Overview - authoring spec (no parts yet)" },
    { id: "plan-waiting", label: "SC1 - Overview - build plan waiting for chat approval" },
    { id: "send-back", label: "SC1 - Overview - conductor fix round in progress" },
    { id: "blocked", label: "SC1 - Overview - real child blocker waiting on chat reply" },
    { id: "integration-conflict", label: "SC1 - Overview - conductor combining overlapping files" },
    { id: "review-open", label: "SC1 - Overview - review round 2 with conductor fix in progress" },
    { id: "ci-red", label: "SC1 - Overview - failed check sent back by conductor for a fix" },
    { id: "delivered", label: "SC1 - Overview - delivered (PR #418 merged)" },
    { id: "failed", label: "SC1 - Overview - stopped after retry limit with partial usage" },
    { id: "volume-24", label: "SC1 - Overview - volume (24 parts, 60 sessions, no input needed)" },
    { id: "loading", label: "SC1 - Overview - panel opening skeleton" },
    { id: "error", label: "SC1 - Overview - extension stopped with dimmed last update" },
  ],
});

const BASE: OverviewPreset = {
  snapshot: RUNNING_SPEC,
};

const PRESETS: Record<string, OverviewPreset> = {
  running: BASE,
  authoring: {
    snapshot: AUTHORING_SPEC,
    defaultSelectedStageId: "spec",
  },
  "plan-waiting": {
    snapshot: PLAN_WAITING_SPEC,
  },
  "send-back": {
    snapshot: SEND_BACK_SPEC,
    defaultSelectedLoopId: "sb-integrate-build",
  },
  blocked: {
    snapshot: BLOCKED_SPEC,
    defaultSelectedSliceId: "S5",
  },
  "integration-conflict": {
    snapshot: CONFLICT_SPEC,
    defaultSelectedSliceId: "S5",
  },
  "review-open": {
    snapshot: REVIEW_OPEN_SPEC,
  },
  "ci-red": {
    snapshot: CI_RED_SPEC,
  },
  delivered: {
    snapshot: DELIVERED_SPEC,
  },
  failed: {
    snapshot: FAILED_SPEC,
  },
  "volume-24": {
    snapshot: VOLUME_24_SPEC,
    defaultCriticalOnly: true,
    railExpanded: true,
  },
  loading: {
    snapshot: RUNNING_SPEC,
    panelStatus: "loading",
  },
  error: {
    snapshot: RUNNING_SPEC,
    panelStatus: "error",
  },
};

export default function SpecCycleOverviewPrototype({ state }: PrototypeProps) {
  return <OverviewScreen key={state} preset={PRESETS[state] ?? BASE} />;
}
