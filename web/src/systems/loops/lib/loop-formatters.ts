import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import type { StateGlyphState } from "@compozy/ui";

import { LOOP_RUN_STATUSES, LOOP_RUN_TERMINAL_STATUSES } from "@/generated/loop-enums";

import type { LoopRun, LoopRunStatus } from "../types";

/**
 * Run status → canonical `StateGlyph` state: live runs (running, watching)
 * spin, a run waiting on a person reads as attention, finished runs are done,
 * failures (including exhausted and stalled runs) carry the failed mark, paused
 * and canceled runs read as stopped, and a run with nothing to do stays idle.
 */
const LOOP_STATUS_GLYPH = {
  queued: "queued",
  running: "running",
  watching: "running",
  "needs-approval": "attention",
  paused: "stopped",
  done: "done",
  "no-op": "idle",
  blocked: "attention",
  failed: "failed",
  exhausted: "failed",
  stalled: "failed",
  canceled: "stopped",
} as const satisfies Record<LoopRunStatus, StateGlyphState>;

const createLoopStatusLabels = (locale = getLocale()) =>
  ({
    queued: m.loops_queued_2({}, { locale }),
    running: m.loops_running_2({}, { locale }),
    watching: m.loops_watching({}, { locale }),
    "needs-approval": m.loops_needs_approval({}, { locale }),
    paused: m.loops_paused_2({}, { locale }),
    done: m.loops_done({}, { locale }),
    "no-op": m.loops_nothing_to_do({}, { locale }),
    blocked: m.loops_blocked({}, { locale }),
    failed: m.loops_failed_2({}, { locale }),
    exhausted: m.loops_exhausted({}, { locale }),
    stalled: m.loops_stalled({}, { locale }),
    canceled: m.loops_canceled_3({}, { locale }),
  }) as const satisfies Record<LoopRunStatus, string>;

const LOOP_STATUS_SET = new Set<string>(LOOP_RUN_STATUSES);
const LOOP_TERMINAL_STATUS_SET = new Set<LoopRunStatus>(
  LOOP_RUN_TERMINAL_STATUSES satisfies readonly LoopRunStatus[]
);

export function isLoopRunStatus(value: unknown): value is LoopRunStatus {
  // `Object.hasOwn`, not `in`: the latter matches inherited prototype keys
  // (`"toString"`, `"constructor"`), which would misclassify as valid statuses.
  return typeof value === "string" && LOOP_STATUS_SET.has(value);
}

export function isTerminalLoopStatus(status?: string | null): boolean {
  return isLoopRunStatus(status) && LOOP_TERMINAL_STATUS_SET.has(status);
}

/** A daemon-owned run that can still change through runtime execution. */
export function isLiveLoopRun(run?: Pick<LoopRun, "historical" | "status"> | null): boolean {
  return Boolean(
    run && !run.historical && isLoopRunStatus(run.status) && !isTerminalLoopStatus(run.status)
  );
}

/** The run status glyph; unknown statuses stay idle. */
export function loopStatusGlyph(status?: string | null): StateGlyphState {
  return isLoopRunStatus(status) ? LOOP_STATUS_GLYPH[status] : "idle";
}

export function loopStatusLabel(status?: string | null, locale = getLocale()): string {
  if (isLoopRunStatus(status)) {
    return LOOP_STATUS_LABELS(locale)[status];
  }
  const trimmed = typeof status === "string" ? status.trim() : "";
  return trimmed === "" ? m.loops_unknown_2({}, { locale }) : trimmed;
}

export { LOOP_STATUS_GLYPH };

/**
 * The terminal outcome, named for a run that has stopped.
 *
 * Same labels as the status pill, with one deliberate difference: a `no-op` run
 * is described by what happened ("Nothing to do") rather than by the wire word,
 * because the outcome line is a sentence about the run and "No-op" is a term of
 * art. Keeping both readings here stops the pill and the outcome from drifting
 * into two names for the same status.
 */
const loopOutcomeLabelOverridesForLocale = (
  locale = getLocale()
): Partial<Record<LoopRunStatus, string>> => ({
  "no-op": m.loops_nothing_to_do({}, { locale }),
});

export function loopOutcomeLabel(status: string, locale = getLocale()): string {
  if (!isLoopRunStatus(status)) return m.loops_finished({}, { locale });
  return loopOutcomeLabelOverridesForLocale(locale)[status] ?? LOOP_STATUS_LABELS(locale)[status];
}

const loopStatusLabelsByLocale = new Map<string, ReturnType<typeof createLoopStatusLabels>>();
export function LOOP_STATUS_LABELS(locale = getLocale()) {
  let value = loopStatusLabelsByLocale.get(locale);
  if (!value) {
    value = createLoopStatusLabels(locale);
    loopStatusLabelsByLocale.set(locale, value);
  }
  return value;
}
