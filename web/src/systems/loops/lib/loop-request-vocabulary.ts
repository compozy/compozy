import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import type { PillTone, StateGlyphState } from "@compozy/ui";

export const LOOP_REQUEST_KINDS = ["ask", "review"] as const;
export type LoopRequestKind = (typeof LOOP_REQUEST_KINDS)[number];

export const LOOP_REQUEST_STATES = ["pending", "answered", "expired", "canceled"] as const;
export type LoopRequestState = (typeof LOOP_REQUEST_STATES)[number];

export const LOOP_REQUEST_DECISIONS = ["approve", "edit", "reject", "respond"] as const;
export type LoopRequestDecision = (typeof LOOP_REQUEST_DECISIONS)[number];

export const LOOP_DIFF_CHANGES = ["changed", "rerun", "skipped", "carried", "verdict"] as const;
export type LoopDiffChange = (typeof LOOP_DIFF_CHANGES)[number];

function member<T extends string>(values: readonly T[], value: string): value is T {
  return (values as readonly string[]).includes(value);
}

export function isLoopRequestKind(value: string): value is LoopRequestKind {
  return member(LOOP_REQUEST_KINDS, value);
}

export function isLoopRequestState(value: string): value is LoopRequestState {
  return member(LOOP_REQUEST_STATES, value);
}

export function isLoopRequestDecision(value: string): value is LoopRequestDecision {
  return member(LOOP_REQUEST_DECISIONS, value);
}

export function isLoopDiffChange(value: string): value is LoopDiffChange {
  return member(LOOP_DIFF_CHANGES, value);
}

export interface LoopSignal {
  tone: PillTone;
  /** Canonical `StateGlyph` state beside the word. */
  glyph: StateGlyphState;

  word: string;
}

const createLoopRequestStateSignal = (
  locale = getLocale()
): Record<LoopRequestState, LoopSignal> => ({
  pending: { tone: "warning", glyph: "attention", word: m.loops_pending({}, { locale }) },
  answered: { tone: "info", glyph: "done", word: m.loops_answered({}, { locale }) },
  expired: { tone: "destructive", glyph: "stopped", word: m.loops_expired({}, { locale }) },
  canceled: { tone: "neutral", glyph: "stopped", word: m.loops_canceled({}, { locale }) },
});

const createLoopRequestNearExpirySignal = (locale = getLocale()): LoopSignal => ({
  tone: "warning",
  glyph: "attention",
  word: m.loops_expires_soon({}, { locale }),
});

export const LOOP_DIFF_CHANGE_TONE: Record<LoopDiffChange, PillTone> = {
  changed: "brand",
  rerun: "info",
  skipped: "neutral",
  carried: "neutral",
  verdict: "info",
};

export const LOOP_DIFF_CHANGE_LABEL = (locale = getLocale()): Record<LoopDiffChange, string> => ({
  changed: m.loops_changed({}, { locale }),
  rerun: m.loops_rerun_change({}, { locale }),
  skipped: m.loops_skipped_2({}, { locale }),
  carried: m.loops_carried({}, { locale }),
  verdict: m.loops_verdict({}, { locale }),
});

export const LOOP_REQUEST_WAIT_SENTENCE = (
  locale = getLocale()
): Record<LoopRequestKind, string> => ({
  ask: m.loops_is_waiting_for_an_answer({}, { locale }),
  review: m.loops_is_waiting_for_a_decision_on_its_proposed({}, { locale }),
});

export const LOOP_REQUEST_KIND_TITLE = (locale = getLocale()): Record<LoopRequestKind, string> => ({
  ask: m.loops_answer_requested({}, { locale }),
  review: m.loops_decision_requested({}, { locale }),
});

export const LOOP_REQUEST_DECISION_LABEL = (
  locale = getLocale()
): Record<LoopRequestDecision, string> => ({
  approve: m.loops_approve({}, { locale }),
  edit: m.loops_edit_and_approve({}, { locale }),
  reject: m.loops_reject({}, { locale }),
  respond: m.loops_respond({}, { locale }),
});

const loopRequestNearExpirySignalByLocale = new Map<
  string,
  ReturnType<typeof createLoopRequestNearExpirySignal>
>();
export function LOOP_REQUEST_NEAR_EXPIRY_SIGNAL(locale = getLocale()) {
  let value = loopRequestNearExpirySignalByLocale.get(locale);
  if (!value) {
    value = createLoopRequestNearExpirySignal(locale);
    loopRequestNearExpirySignalByLocale.set(locale, value);
  }
  return value;
}

const loopRequestStateSignalByLocale = new Map<
  string,
  ReturnType<typeof createLoopRequestStateSignal>
>();
export function LOOP_REQUEST_STATE_SIGNAL(locale = getLocale()) {
  let value = loopRequestStateSignalByLocale.get(locale);
  if (!value) {
    value = createLoopRequestStateSignal(locale);
    loopRequestStateSignalByLocale.set(locale, value);
  }
  return value;
}
