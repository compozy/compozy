/**
 * Swarm · Activity prototype (`swarm-09-activity`): covers all 11 S10 states
 * (lanes live, replay start/mid/paused, volume 86 members, mention graph small/compact/
 * edge-selected/empty, mention table alternative, and reduced motion).
 */
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import {
  EMPTY_GRAPH_ACTIVITY,
  VOLUME_ACTIVITY,
  VOLUME_RETIRED_PREVIEW_SPANS,
} from "../swarm-shared/activity/activity-fixtures";
import {
  COMPACT_GRAPH_ACTIVITY,
  COMPACT_GRAPH_SWARM,
} from "../swarm-shared/activity/compact-graph-fixtures";
import { NORMAL_ACTIVITY } from "../swarm-shared/fixtures/activity";
import { NORMAL_MESSAGES, VOLUME_MESSAGES } from "../swarm-shared/fixtures/messages";
import { NORMAL_SWARM, STARTING_SWARM, VOLUME_SWARM } from "../swarm-shared/fixtures/swarm";
import { ActivityScreen, type ActivityPreset } from "./activity-screen";

export const meta = definePrototype({
  title: "Swarm · Activity",
  spec: "swarm",
  surface: "S10",
  route: "/sessions/$id",
  states: [
    { id: "lanes-live", label: "S10 - Activity - lanes live (7 live members, now line)" },
    { id: "replay-start", label: "S10 - Activity - replay at start" },
    { id: "replay-mid", label: "S10 - Activity - replay mid-run" },
    { id: "replay-paused", label: "S10 - Activity - replay paused mid-run" },
    { id: "lanes-volume", label: "S10 - Activity - volume (86 members, 82 retired folded)" },
    { id: "graph", label: "S10 - Activity - mention graph (small)" },
    { id: "graph-compact", label: "S10 - Activity - mention graph compact (over 16 members)" },
    { id: "graph-edge-selected", label: "S10 - Activity - mention graph with edge selected" },
    { id: "graph-empty", label: "S10 - Activity - mention graph empty" },
    { id: "graph-table", label: "S10 - Activity - mention matrix table" },
    { id: "reduced-motion", label: "S10 - Activity - lanes with reduced motion" },
  ],
});

const BASE: ActivityPreset = {
  swarm: NORMAL_SWARM,
  activity: NORMAL_ACTIVITY,
  messages: NORMAL_MESSAGES,
  initialView: "lanes",
  initialPlayheadShare: 1,
  initialPlaying: false,
};

const PRESETS: Record<string, ActivityPreset> = {
  "lanes-live": BASE,
  "replay-start": {
    ...BASE,
    initialPlayheadShare: 0,
    initialPlaying: false,
  },
  "replay-mid": {
    ...BASE,
    initialPlayheadShare: 18 / 48,
    initialPlaying: true,
  },
  "replay-paused": {
    ...BASE,
    initialPlayheadShare: 36 / 48,
    initialPlaying: false,
  },
  "lanes-volume": {
    swarm: VOLUME_SWARM,
    activity: VOLUME_ACTIVITY,
    messages: VOLUME_MESSAGES,
    retiredPreviewSpans: VOLUME_RETIRED_PREVIEW_SPANS,
    initialView: "lanes",
    initialPlayheadShare: 1,
    initialPlaying: false,
  },
  graph: {
    ...BASE,
    initialView: "graph",
  },
  "graph-compact": {
    swarm: COMPACT_GRAPH_SWARM,
    activity: COMPACT_GRAPH_ACTIVITY,
    messages: NORMAL_MESSAGES,
    initialView: "graph",
    initialPlayheadShare: 1,
  },
  "graph-edge-selected": {
    ...BASE,
    initialView: "graph",
    initialSelectedEdgeId: "e-schema-api",
  },
  "graph-empty": {
    swarm: STARTING_SWARM,
    activity: EMPTY_GRAPH_ACTIVITY,
    messages: [],
    initialView: "graph",
    railPreset: "empty-members",
  },
  "graph-table": {
    ...BASE,
    initialView: "table",
  },
  "reduced-motion": {
    ...BASE,
    forceReducedMotion: true,
  },
};

export default function SwarmActivityPrototype({ state }: PrototypeProps) {
  return <ActivityScreen key={state} preset={PRESETS[state] ?? BASE} />;
}
