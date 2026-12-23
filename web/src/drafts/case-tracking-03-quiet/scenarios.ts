/** What each state of the quiet heartbeats shows. */
import {
  QUIET_NOW,
  type QuietFacts,
  type QuietPeriod,
} from "../case-tracking-shared/fixtures/quiet";

export interface QuietScenario {
  facts: QuietFacts;
  period: QuietPeriod;
  /** Prefix of the group that starts open. */
  open?: string;
  /** The list of sources that failed starts open. */
  failuresOpen?: boolean;
  read?: "loading" | "error" | "empty";
  /** The read of the open group. */
  checkIns?: "loading" | "error";
}

const TODAY = QUIET_NOW.slice(0, 10);

const SCENARIOS: Record<string, QuietScenario> = {
  default: { facts: {}, period: "today" },
  "group-open": { facts: {}, period: "today", open: "inst_demo_triage:nothing_found" },
  "group-loading": {
    facts: {},
    period: "today",
    open: "inst_demo_triage:nothing_found",
    checkIns: "loading",
  },
  "group-error": {
    facts: {},
    period: "today",
    open: "inst_demo_triage:nothing_found",
    checkIns: "error",
  },
  "source-failed": {
    facts: { failedDay: TODAY },
    period: "today",
    open: "inst_demo_triage:source_failed",
  },
  // No quiet group holds this failure: the heartbeat called a model for another source.
  "source-failed-model": {
    facts: { calledModel: true, failedWithModel: true },
    period: "today",
    failuresOpen: true,
  },
  "source-failed-both": {
    facts: { failedDay: TODAY, calledModel: true, failedWithModel: true },
    period: "today",
    failuresOpen: true,
  },
  "source-failed-week": { facts: { failedDay: "2026-12-17" }, period: "7d" },
  "called-model": { facts: { calledModel: true }, period: "today" },
  "not-recorded": { facts: { sourcesFrom: "2026-12-19T00:00:00Z" }, period: "7d" },
  history: { facts: { historyFrom: "2026-12-17T00:00:00Z" }, period: "7d" },
  paused: { facts: { paused: true }, period: "today" },
  empty: { facts: {}, period: "today", read: "empty" },
  loading: { facts: {}, period: "today", read: "loading" },
  error: { facts: {}, period: "today", read: "error" },
};

const FIRST: QuietScenario = { facts: {}, period: "today" };

export const scenarioOf = (state: string): QuietScenario =>
  SCENARIOS[state.replace(/-pt$/, "")] ?? FIRST;
