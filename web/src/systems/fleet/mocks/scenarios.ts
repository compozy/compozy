import type { FleetSnapshot } from "../contract";
import { DEVBOX, MACBOOK, STUDIO, ready } from "./build";
import { alwaysOnManyScenario, alwaysOnScenario } from "./agents";
import {
  computerProblemsScenario,
  longTextScenario,
  lostParentScenario,
  oneComputerScenario,
} from "./cases";
import {
  bigFamilyScenario,
  busyScenario,
  extremeScenario,
  manyNeedYouScenario,
  noFamiliesScenario,
} from "./crowds";
import { dayScenario, manyMessagesScenario } from "./day";

export const FLEET_STATE_IDS = [
  "day",
  "needs-you-open",
  "family-focus",
  "busy",
  "extreme",
  "one-computer",
  "empty",
  "loading",
  "computer-problems",
  "many-need-you",
  "big-family",
  "no-families",
  "long-text",
  "many-messages",
  "lost-parent",
  "narrow",
  "style-picker",
  "always-on",
  "always-on-many",
] as const;

export type FleetStateId = (typeof FLEET_STATE_IDS)[number];

const SCENARIOS: Readonly<Record<FleetStateId, () => FleetSnapshot>> = {
  day: dayScenario,
  "needs-you-open": dayScenario,
  "family-focus": dayScenario,
  busy: busyScenario,
  extreme: extremeScenario,
  "one-computer": oneComputerScenario,
  empty: () => ready([MACBOOK, STUDIO, DEVBOX], []),
  loading: () => ({ computers: [], sessions: [], messages: [], status: "loading" }),
  "computer-problems": computerProblemsScenario,
  "many-need-you": manyNeedYouScenario,
  "big-family": bigFamilyScenario,
  "no-families": noFamiliesScenario,
  "long-text": longTextScenario,
  "many-messages": manyMessagesScenario,
  "lost-parent": lostParentScenario,
  narrow: dayScenario,
  "style-picker": dayScenario,
  "always-on": alwaysOnScenario,
  "always-on-many": alwaysOnManyScenario,
};

const built = new Map<FleetStateId, FleetSnapshot>();

/** The snapshot of one prototype state. The same id always returns the same object. */
export function fleetScenario(stateId: FleetStateId): FleetSnapshot {
  const known = built.get(stateId);
  if (known) return known;
  const snapshot = SCENARIOS[stateId]();
  built.set(stateId, snapshot);
  return snapshot;
}
