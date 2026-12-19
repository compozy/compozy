import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import type { StateGlyphState } from "@compozy/ui";

import { loopStatusGlyph } from "./loop-formatters";

import type { LoopBriefing, LoopBriefingBlocker } from "../types";

/**
 * The briefing strip: the run's verdict, as the daemon decided it.
 *
 * The cascade that picks a tone and writes the headline runs server-side, over
 * the same reads this page renders. Nothing here re-decides it (Safety Invariant
 * 12) — this model chooses a glyph, a weight, and whether there is somewhere to
 * point, and leaves the sentence exactly as it arrived.
 */

export type LoopBriefingTone = "ok" | "needs_you" | "degraded" | "failed";

/** How loudly the strip sits on the page. Only a failure earns the danger fill. */
export type LoopBriefingWeight = "calm" | "lead" | "destructive";

export interface LoopBriefingBlockerView {
  key: string;
  kind: string;
  /** What is being asked, in plain words. */
  label: string;
  nodeId: string | null;
  gateId: string | null;
  waitingSince: string;
  expiresAt: string | null;
  expired: boolean;
  /** The exact command that clears this blocker, for the operator register. */
  unblocker: string;
}

export interface LoopBriefingAction {
  label: string;
  /**
   * Where the strip points. It never carries the decision itself: the needs-you
   * card owns Approve/Reject and is the only primary on the page. Two primaries
   * for one decision in one viewport is a defect, not a convenience.
   */
  target: "needs-you" | "inspect";
}

export interface LoopBriefingView {
  tone: LoopBriefingTone;
  weight: LoopBriefingWeight;
  glyph: StateGlyphState;
  /** Server-authored. Rendered verbatim. */
  headline: string;
  detail: string | null;
  action: LoopBriefingAction | null;
  blockers: LoopBriefingBlockerView[];
  blockerCount: number;
}

const BRIEFING_TONES = new Set<LoopBriefingTone>(["ok", "needs_you", "degraded", "failed"]);

function readTone(tone: string): LoopBriefingTone {
  return BRIEFING_TONES.has(tone as LoopBriefingTone) ? (tone as LoopBriefingTone) : "ok";
}

/**
 * The glyph follows the run's own state (`loopStatusGlyph`), so a watching run
 * spins like any live run; the daemon's verdict overrides it when a person is
 * needed or the run failed.
 */
function briefingGlyph(briefing: LoopBriefing, tone: LoopBriefingTone): StateGlyphState {
  if (tone === "needs_you") return "attention";
  if (tone === "failed") return "failed";
  return loopStatusGlyph(briefing.status);
}

function briefingWeight(tone: LoopBriefingTone): LoopBriefingWeight {
  if (tone === "failed") return "destructive";
  // Needs-you inks warning-family on the page; danger stays with failure and the
  // attention bell. Two danger vocabularies on one surface would flatten both.
  if (tone === "needs_you" || tone === "degraded") return "lead";
  return "calm";
}

/**
 * Blocker kinds in plain words. The daemon's cascade orders them
 * approval > quarantine > request > failure > backoff/quota, so the first entry
 * is always the one the headline is about.
 */
const blockerLabelsForLocale = (locale = getLocale()): Record<string, string> => ({
  approval: m.loops_an_approval_is_waiting_for_you({}, { locale }),
  quarantine: m.loops_a_step_needs_a_decision_2({}, { locale }),
  request: m.loops_a_question_is_waiting_for_your_answer({}, { locale }),
  failure: m.loops_a_step_failed({}, { locale }),
  backoff: m.loops_waiting_to_retry_2({}, { locale }),
  quota: m.loops_waiting_on_capacity({}, { locale }),
});

function blockerLabel(kind: string, locale = getLocale()): string {
  return blockerLabelsForLocale(locale)[kind] ?? m.loops_waiting_on_you_2({}, { locale });
}

function blockerKey(blocker: LoopBriefingBlocker, index: number): string {
  return [blocker.kind, blocker.gate_id ?? "", blocker.node_id ?? "", index].join(":");
}

function projectBlocker(
  blocker: LoopBriefingBlocker,
  index: number,
  locale = getLocale()
): LoopBriefingBlockerView {
  return {
    key: blockerKey(blocker, index),
    kind: blocker.kind,
    label: blockerLabel(blocker.kind, locale),
    nodeId: blocker.node_id ?? null,
    gateId: blocker.gate_id ?? null,
    waitingSince: blocker.waiting_since,
    expiresAt: blocker.expires_at ?? null,
    expired: blocker.expired === true,
    unblocker: blocker.unblocker,
  };
}

/** Blockers a person can answer in place, as opposed to ones they can only watch. */
const ANSWERABLE_KINDS = new Set(["approval", "quarantine", "request"]);

function briefingAction(
  tone: LoopBriefingTone,
  blockers: readonly LoopBriefingBlockerView[],
  locale = getLocale()
): LoopBriefingAction | null {
  if (blockers.some(blocker => ANSWERABLE_KINDS.has(blocker.kind))) {
    // Quiet, and it only leads: the card below owns the decision.
    return { label: m.loops_review_the_request({}, { locale }), target: "needs-you" };
  }
  const hasFailureTarget = blockers.some(
    blocker => blocker.kind === "failure" && Boolean(blocker.nodeId || blocker.gateId)
  );
  if (tone === "failed" && hasFailureTarget) {
    // No invented control. The register is where node verbs live, and the
    // daemon decides there which of them this node will actually accept.
    return { label: m.loops_open_the_failed_step({}, { locale }), target: "inspect" };
  }
  return null;
}

export function buildBriefingView(briefing: LoopBriefing, locale = getLocale()): LoopBriefingView {
  const tone = readTone(briefing.tone);
  const blockers = briefing.blockers.map((item, index) => projectBlocker(item, index, locale));
  const detail = briefing.detail?.trim();
  return {
    tone,
    weight: briefingWeight(tone),
    glyph: briefingGlyph(briefing, tone),
    headline: briefing.headline,
    detail: detail ? detail : null,
    action: briefingAction(tone, blockers, locale),
    blockers,
    blockerCount: blockers.length,
  };
}
