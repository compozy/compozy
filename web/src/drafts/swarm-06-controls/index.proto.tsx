/**
 * Swarm · Controls prototype (`swarm-06-controls`): covers every S6 header state and
 * S12 swarm confirmation dialog / limits form (US-020, US-025, US-016).
 */
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import {
  NORMAL_SWARM,
  PARTIAL_USAGE_SWARM,
} from "../swarm-shared/fixtures/swarm";
import {
  LONG_TITLE_SWARM,
  NEAR_LIMIT_SWARM,
  NO_PLAN_CONTROLS_SWARM,
  PAUSED_LEAD_STOPPED_CONTROLS_SWARM,
  PAUSED_LIMIT_CONTROLS_SWARM,
  PAUSED_OPERATOR_CONTROLS_SWARM,
  STALLED_CONTROLS_SWARM,
} from "../swarm-shared/members/controls-presets";
import { validateLimitsDraft } from "../swarm-shared/members/hooks/use-controls-state";
import { ControlsScreen, type ControlsPreset } from "./controls-screen";

export const meta = definePrototype({
  title: "Swarm · Controls",
  spec: "swarm",
  surface: "S6, S12",
  route: "/sessions/$id",
  states: [
    { id: "menu-open", label: "S6 - Controls - working swarm with menu open" },
    { id: "paused-operator", label: "S6 - Controls - paused by operator" },
    { id: "paused-limit", label: "S6 - Controls - paused (limit reached)" },
    { id: "paused-lead-stopped", label: "S6 - Controls - paused (lead stopped)" },
    { id: "stalled", label: "S6 - Controls - stalled banner" },
    { id: "usage-near-limit", label: "S6 - Controls - usage near limit (80%+)" },
    { id: "usage-partial", label: "S6 - Controls - usage partial (no meter)" },
    { id: "no-plan", label: "S6 - Controls - no plan yet (title from objective)" },
    { id: "long-title", label: "S6 - Controls - long title and objective" },
    { id: "earlier-swarms", label: "S6 - Controls - earlier swarms selector open" },
    { id: "stop-dialog", label: "S12 - Controls - stop swarm confirmation" },
    { id: "finish-dialog", label: "S12 - Controls - finish swarm confirmation" },
    { id: "limits-form", label: "S12 - Controls - limits form" },
    { id: "limits-error", label: "S12 - Controls - limits form with range error" },
  ],
});

const INVALID_LIMITS_DRAFT = {
  liveMembers: 0,
  spendTokens: -50_000,
  helpersEnabled: true,
};

const BASE: ControlsPreset = {
  swarm: NORMAL_SWARM,
  openOnMountSelector: '[data-testid="swarm-more-menu"]',
};

const PRESETS: Record<string, ControlsPreset> = {
  "menu-open": BASE,
  "paused-operator": {
    swarm: PAUSED_OPERATOR_CONTROLS_SWARM,
  },
  "paused-limit": {
    swarm: PAUSED_LIMIT_CONTROLS_SWARM,
  },
  "paused-lead-stopped": {
    swarm: PAUSED_LEAD_STOPPED_CONTROLS_SWARM,
  },
  stalled: {
    swarm: STALLED_CONTROLS_SWARM,
  },
  "usage-near-limit": {
    swarm: NEAR_LIMIT_SWARM,
  },
  "usage-partial": {
    swarm: PARTIAL_USAGE_SWARM,
  },
  "no-plan": {
    swarm: NO_PLAN_CONTROLS_SWARM,
    railPreset: "empty-members",
  },
  "long-title": {
    swarm: LONG_TITLE_SWARM,
  },
  "earlier-swarms": {
    swarm: NORMAL_SWARM,
    openOnMountSelector: '[data-testid="swarm-earlier-selector"]',
  },
  "stop-dialog": {
    swarm: NORMAL_SWARM,
    initialDialog: "stop",
  },
  "finish-dialog": {
    swarm: NORMAL_SWARM,
    initialDialog: "finish",
  },
  "limits-form": {
    swarm: NORMAL_SWARM,
    initialDialog: "limits",
  },
  "limits-error": {
    swarm: NORMAL_SWARM,
    initialDialog: "limits",
    initialLimitsDraft: INVALID_LIMITS_DRAFT,
    initialLimitsErrors: validateLimitsDraft(
      INVALID_LIMITS_DRAFT,
      NORMAL_SWARM.members.filter(m => !m.retired).length
    ),
  },
};

export default function SwarmControlsPrototype({ state }: PrototypeProps) {
  return <ControlsScreen key={state} preset={PRESETS[state] ?? BASE} />;
}
