/**
 * Swarm Overview prototype (`swarm-05-overview`): covers S6 normal header and every S7 state.
 */
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import {
  ANSWER_FAILED_SWARM,
  ANSWER_SENDING_SWARM,
  CALM_SWARM,
  FINISHED_SWARM,
  NEEDS_YOU_MANY_SWARM,
  NORMAL_SWARM,
  STARTING_SWARM,
  VOLUME_SWARM,
  WAITING_CHAIN_SWARM,
} from "../swarm-shared/fixtures/swarm";
import { OverviewScreen, type OverviewPreset } from "./overview-screen";

export const meta = definePrototype({
  title: "Swarm · Overview",
  spec: "swarm",
  surface: "S6, S7",
  route: "/sessions/$id",
  states: [
    { id: "working", label: "S7 - Overview - working (7 live members, 1 question)" },
    { id: "calm", label: "S7 - Overview - calm (nothing needs you)" },
    { id: "needs-you-one", label: "S7 - Overview - one question open with choices" },
    { id: "needs-you-many", label: "S7 - Overview - several items need you (oldest first)" },
    { id: "answer-sending", label: "S7 - Overview - answer sending" },
    { id: "answer-failed", label: "S7 - Overview - answer failed to send with Retry" },
    { id: "waiting-chain", label: "S7 - Overview - waiting chain of three" },
    { id: "starting", label: "S7 - Overview - starting (lead only, no member yet)" },
    { id: "finished", label: "S7 - Overview - finished (totals, no live controls)" },
    { id: "volume-80", label: "S7 - Overview - volume (86 members, 80 assignments)" },
  ],
});

const BASE: OverviewPreset = {
  swarm: NORMAL_SWARM,
  startAttentionOpen: false,
};

const PRESETS: Record<string, OverviewPreset> = {
  working: BASE,
  calm: { swarm: CALM_SWARM },
  "needs-you-one": { swarm: NORMAL_SWARM, startAttentionOpen: true },
  "needs-you-many": { swarm: NEEDS_YOU_MANY_SWARM, startAttentionOpen: false },
  "answer-sending": { swarm: ANSWER_SENDING_SWARM },
  "answer-failed": { swarm: ANSWER_FAILED_SWARM },
  "waiting-chain": { swarm: WAITING_CHAIN_SWARM },
  starting: { swarm: STARTING_SWARM },
  finished: { swarm: FINISHED_SWARM },
  "volume-80": {
    swarm: VOLUME_SWARM,
    startAttentionOpen: false,
    defaultFoldedGroups: true,
    hideFinishedByDefault: true,
  },
};

export default function SwarmOverviewPrototype({ state }: PrototypeProps) {
  return <OverviewScreen key={state} preset={PRESETS[state] ?? BASE} />;
}
