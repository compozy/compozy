/**
 * Spec Cycle Activity prototype (`spec-cycle-03-activity`): session swimlanes with
 * dispatch and send-back arcs, squash milestones, interactive replay scrubber, and event log.
 */
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import {
  REVIEW_ROUND_ACTIVITY,
  RUNNING_ACTIVITY,
  VOLUME_ACTIVITY,
} from "../spec-cycle-shared/fixtures/activity";
import {
  AUTHORING_SPEC,
  DELIVERED_SPEC,
  REVIEW_OPEN_SPEC,
  RUNNING_SPEC,
  SEND_BACK_SPEC,
  VOLUME_24_SPEC,
} from "../spec-cycle-shared/fixtures/snapshots";
import { ActivityScreen, type ActivityPreset } from "./activity-screen";

export const meta = definePrototype({
  title: "Spec Cycle · Activity",
  spec: "spec-cycle-panel",
  surface: "SC3",
  route: "/sessions/$id",
  states: [
    { id: "running", label: "SC3 - Activity - running swimlanes with send-back arcs" },
    { id: "send-back-arc", label: "SC3 - Activity - send-back repair arc highlighted" },
    { id: "replay-mid", label: "SC3 - Activity - replay scrubbed to midpoint (55%)" },
    { id: "span-inspected", label: "SC3 - Activity - S5 repair span detail" },
    { id: "review-round", label: "SC3 - Activity - reviewer round 2 handoff and repair" },
    { id: "empty-authoring", label: "SC3 - Activity - empty while authoring spec" },
    { id: "delivered", label: "SC3 - Activity - completed timeline after delivery" },
    { id: "volume-60", label: "SC3 - Activity - volume (60 sessions, long names)" },
  ],
});

const DELIVERED_ACTIVITY = {
  ...RUNNING_ACTIVITY,
  spans: RUNNING_ACTIVITY.spans.map(span =>
    span.tone === "running" ? { ...span, tone: "done" as const } : span
  ),
};

const BASE: ActivityPreset = {
  snapshot: RUNNING_SPEC,
  dataset: RUNNING_ACTIVITY,
  initialCursor: 1,
};

const PRESETS: Record<string, ActivityPreset> = {
  running: BASE,
  "send-back-arc": {
    snapshot: SEND_BACK_SPEC,
    dataset: RUNNING_ACTIVITY,
    initialCursor: 0.85,
    highlightNote: "Dashed connectors show where finished parts returned for follow-up fixes.",
  },
  "replay-mid": {
    snapshot: RUNNING_SPEC,
    dataset: RUNNING_ACTIVITY,
    initialCursor: 0.55,
  },
  "span-inspected": {
    snapshot: RUNNING_SPEC,
    dataset: RUNNING_ACTIVITY,
    initialCursor: 1,
    defaultInspectedSpanId: "sp-s5-r2",
    highlightNote: "Click any bar, milestone, or connector to inspect models and notes.",
  },
  "review-round": {
    snapshot: REVIEW_OPEN_SPEC,
    dataset: REVIEW_ROUND_ACTIVITY,
    initialCursor: 1,
  },
  "empty-authoring": {
    snapshot: AUTHORING_SPEC,
    dataset: null,
  },
  delivered: {
    snapshot: DELIVERED_SPEC,
    dataset: DELIVERED_ACTIVITY,
    initialCursor: 1,
  },
  "volume-60": {
    snapshot: VOLUME_24_SPEC,
    dataset: VOLUME_ACTIVITY,
    initialCursor: 1,
  },
};

export default function SpecCycleActivityPrototype({ state }: PrototypeProps) {
  return <ActivityScreen key={state} preset={PRESETS[state] ?? BASE} />;
}
