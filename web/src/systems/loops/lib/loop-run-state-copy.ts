import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import type { PillTone, StateGlyphState } from "@compozy/ui";

/**
 * The roster's closed projection vocabulary and the copy every chip renders.
 *
 * The daemon types these as bare strings on the wire, so the closed set is
 * authored here from the roster contract (`_spec.md` "Roster projection
 * contract": 14 persisted output states plus derived `not_taken`). Nothing else
 * in the web may spell a roster state — a raw enum reaching a component is the
 * leak UT-044 forbids.
 *
 * Colour never travels alone: every entry pairs a state glyph with a literal
 * state word, which is the accessibility floor E2E-019 asserts.
 */
export const LOOP_ROSTER_STATES = [
  "pending",
  "queued",
  "running",
  "retrying",
  "waiting",
  "paused",
  "awaiting_child",
  "control_pending",
  "awaiting_goal",
  "succeeded",
  "partial",
  "failed",
  "canceled",
  "quarantined",
  "not_taken",
] as const;

export type LoopRosterState = (typeof LOOP_ROSTER_STATES)[number];

/**
 * The `state` values the roster route accepts as a FILTER — wire vocabulary, so
 * it is declared once in the adapter layer and re-exported here for the UI.
 */
export {
  LOOP_ROSTER_STATE_FILTERS,
  type LoopRosterStateFilter,
} from "../adapters/loop-roster-filters";

/**
 * How a state occupies its chip.
 *
 * `solid` is the ordinary tinted chip. `hollow` is reachable-but-unstarted —
 * an outline that reads as "nothing has happened here yet". `absent` is durable
 * route evidence: the run provably went elsewhere. Pending and not-taken must
 * stay distinguishable at a glance (Safety Invariant 14), and neither uses
 * opacity, which would drop the node name under the contrast floor.
 */
export type LoopStateChipForm = "solid" | "hollow" | "absent";

export interface LoopStateChip {
  state: LoopRosterState;
  /** The literal state word. Never a raw enum — no underscores reach the DOM. */
  label: string;
  /** Severity ramp; ranks states (DAG representative worker, roster duration bar). */
  tone: PillTone;
  /** Canonical `StateGlyph` state rendered beside the word. */
  glyph: StateGlyphState;
  form: LoopStateChipForm;
}

const createLoopRosterStateLabels = (locale = getLocale()) =>
  ({
    pending: m.loops_pending({}, { locale }),
    queued: m.loops_queued({}, { locale }),
    running: m.loops_running({}, { locale }),
    retrying: m.loops_retrying({}, { locale }),
    waiting: m.loops_waiting({}, { locale }),
    paused: m.loops_paused({}, { locale }),
    awaiting_child: m.loops_awaiting_child({}, { locale }),
    // A gate holding for a human answer. The literal word is "pending"; warning
    // tone plus the alert glyph is what separates it from a calm roster `pending`.
    control_pending: m.loops_pending({}, { locale }),
    awaiting_goal: m.loops_awaiting_goal({}, { locale }),
    succeeded: m.loops_succeeded({}, { locale }),
    partial: m.loops_partial({}, { locale }),
    failed: m.loops_failed({}, { locale }),
    canceled: m.loops_canceled({}, { locale }),
    quarantined: m.loops_needs_a_decision({}, { locale }),
    not_taken: m.loops_not_taken({}, { locale }),
  }) as const satisfies Record<LoopRosterState, string>;

const LOOP_ROSTER_STATE_TONES = {
  // Absence is calm: nothing reachable-but-unstarted, canceled, or never taken
  // is allowed an alarm colour.
  pending: "neutral",
  queued: "neutral",
  canceled: "neutral",
  not_taken: "neutral",
  // The single live accent on the page.
  running: "brand",
  // Parked on something — warning family, each carrying its own word.
  retrying: "warning",
  waiting: "warning",
  paused: "warning",
  awaiting_child: "warning",
  control_pending: "warning",
  awaiting_goal: "warning",
  partial: "warning",
  succeeded: "success",
  // Danger is reserved for failure on the page; a step needing a decision uses warning.
  failed: "destructive",
  quarantined: "warning",
} as const satisfies Record<LoopRosterState, PillTone>;

/**
 * The shell-rail state glyphs: queued and parked-on-another-node work is a
 * dashed ring, work parked inside a child run it started is the delegated ring
 * (so it never reads as `pending`), the live state spins, a gate holding for a person is the
 * attention dot, and the settled-but-not-cleanly states carry the failed mark.
 * Paused and canceled read as stopped; a branch the run declined stays idle.
 */
const LOOP_ROSTER_STATE_GLYPHS = {
  pending: "queued",
  queued: "queued",
  running: "running",
  retrying: "queued",
  waiting: "queued",
  paused: "stopped",
  awaiting_child: "delegated",
  control_pending: "attention",
  awaiting_goal: "queued",
  succeeded: "done",
  partial: "failed",
  failed: "failed",
  canceled: "stopped",
  quarantined: "attention",
  not_taken: "idle",
} as const satisfies Record<LoopRosterState, StateGlyphState>;

const LOOP_ROSTER_STATE_FORMS = {
  pending: "hollow",
  queued: "hollow",
  not_taken: "absent",
} as const satisfies Partial<Record<LoopRosterState, LoopStateChipForm>>;

const LOOP_ROSTER_STATE_SET = new Set<string>(LOOP_ROSTER_STATES);

export function isLoopRosterState(value: unknown): value is LoopRosterState {
  return typeof value === "string" && LOOP_ROSTER_STATE_SET.has(value);
}

/**
 * The one place a roster state becomes something renderable. An unrecognised
 * state degrades to a neutral `unknown` chip rather than printing the raw wire
 * value — truthful about not knowing, without leaking mechanics.
 */
export function loopRosterStateChip(state: string, locale = getLocale()): LoopStateChip {
  if (!isLoopRosterState(state)) {
    return {
      state: "pending",
      label: m.loops_unknown({}, { locale }),
      tone: "neutral",
      glyph: "idle",
      form: "hollow",
    };
  }
  return {
    state,
    label: loopRosterStateLabelsForLocale(locale)[state],
    tone: LOOP_ROSTER_STATE_TONES[state],
    glyph: LOOP_ROSTER_STATE_GLYPHS[state],
    form:
      (LOOP_ROSTER_STATE_FORMS as Partial<Record<LoopRosterState, LoopStateChipForm>>)[state] ??
      "solid",
  };
}

/** States that have settled for this round — the numerator's population. */
const LOOP_SETTLED_STATES = new Set<LoopRosterState>([
  "succeeded",
  "partial",
  "failed",
  "canceled",
  "quarantined",
]);

export function isSettledRosterState(state: string): boolean {
  return isLoopRosterState(state) && LOOP_SETTLED_STATES.has(state);
}

/**
 * Still owed work this round: neither settled nor durable route evidence.
 *
 * `not_taken` is deliberately excluded. A branch the run provably declined is
 * not unfinished business — it is a decision, and counting it as outstanding
 * would keep a completed round reading as in flight.
 */
export function isUnsettledRosterState(state: string): boolean {
  return isLoopRosterState(state) && !LOOP_SETTLED_STATES.has(state) && state !== "not_taken";
}

/** Settled, but not cleanly: the states a round has to answer for. */
const LOOP_FAILED_STATES = new Set<LoopRosterState>([
  "failed",
  "canceled",
  "quarantined",
  "partial",
]);

export function isFailedRosterState(state: string): boolean {
  return isLoopRosterState(state) && LOOP_FAILED_STATES.has(state);
}

/**
 * States in which a node provably never ran.
 *
 * There is no session, no execution record and no timing behind one of these, so
 * nothing downstream is safe to link and no verb is safe to offer. Both the node
 * panel and the verb bridge read this, and they must never disagree about
 * whether a cell exists.
 */
const LOOP_NEVER_MATERIALIZED_STATES = new Set<LoopRosterState>(["not_taken", "pending"]);

export function isNeverMaterializedRosterState(state: string): boolean {
  return isLoopRosterState(state) && LOOP_NEVER_MATERIALIZED_STATES.has(state);
}

/** Parked on something a human or another node owes it. */
export const LOOP_PARKED_STATES = [
  "retrying",
  "waiting",
  "paused",
  "awaiting_child",
  "control_pending",
  "awaiting_goal",
] as const satisfies readonly LoopRosterState[];

export type LoopParkedState = (typeof LOOP_PARKED_STATES)[number];

const LOOP_PARKED_STATE_SET = new Set<string>(LOOP_PARKED_STATES);

export function isParkedRosterState(state: string): state is LoopParkedState {
  return LOOP_PARKED_STATE_SET.has(state);
}

/**
 * Why a round is parked, in plain words. The progress label states the dominant
 * reason rather than freezing a percentage that has stopped meaning anything.
 *
 * Keyed by the parked union, so a new parked state cannot reach the page without
 * its explanation — the compiler asks for the sentence before the state ships.
 */
const loopParkReasonsForLocale = (locale = getLocale()): Record<LoopParkedState, string> => ({
  retrying: m.loops_waiting_to_retry({}, { locale }),
  waiting: m.loops_waiting_on_something({}, { locale }),
  paused: "paused",
  awaiting_child: m.loops_waiting_on_a_child_run({}, { locale }),
  control_pending: m.loops_waiting_for_your_decision({}, { locale }),
  awaiting_goal: m.loops_waiting_on_its_goal({}, { locale }),
});

export function loopParkReason(state: string, locale = getLocale()): string | null {
  return isParkedRosterState(state) ? loopParkReasonsForLocale(locale)[state] : null;
}

export { LOOP_ROSTER_STATE_LABELS, LOOP_ROSTER_STATE_TONES };

const loopRosterStateLabelsByLocale = new Map<
  string,
  ReturnType<typeof createLoopRosterStateLabels>
>();
function loopRosterStateLabelsForLocale(locale = getLocale()) {
  let value = loopRosterStateLabelsByLocale.get(locale);
  if (!value) {
    value = createLoopRosterStateLabels(locale);
    loopRosterStateLabelsByLocale.set(locale, value);
  }
  return value;
}
