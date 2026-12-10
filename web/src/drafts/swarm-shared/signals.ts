/**
 * Signal table and aggregate urgency ordering from `_uiux.md` §Signal & state mapping
 * and `subagent-format.ts:186-195`. Re-exported from `./model.ts`.
 */
import type { StateGlyphState } from "@compozy/ui";

import type { SwarmLifecycleState, SwarmMemberState, SwarmSignalTone } from "./model";

export interface SwarmStateSignal {
  glyph: StateGlyphState;
  word: string;
  tone: SwarmSignalTone;
}

/**
 * Signal table from `_uiux.md` §Signal & state mapping.
 * No new StateGlyph state; color marks only needs-you (`attn`) and failed/stuck (`destructive`).
 */
export function swarmMemberSignal(state: SwarmMemberState, waitingOn?: string): SwarmStateSignal {
  switch (state) {
    case "working":
      return { glyph: "running", word: "Working", tone: "neutral" };
    case "standing_by":
      return { glyph: "idle", word: "Idle", tone: "neutral" };
    case "waiting_on":
      return {
        glyph: "delegated",
        word: waitingOn ? `Waiting on ${waitingOn}` : "Waiting",
        tone: "neutral",
      };
    case "needs_answer":
      return { glyph: "attention", word: "Needs your answer", tone: "attn" };
    case "needs_approval":
      return { glyph: "attention", word: "Needs your approval", tone: "attn" };
    case "stuck":
      return { glyph: "failed", word: "Stuck", tone: "destructive" };
    case "failed":
      return { glyph: "failed", word: "Failed", tone: "destructive" };
    case "starting":
      return { glyph: "queued", word: "Starting", tone: "neutral" };
    case "retired":
      return { glyph: "stopped", word: "Retired", tone: "neutral" };
  }
}

export function swarmLifecycleSignal(state: SwarmLifecycleState): SwarmStateSignal {
  switch (state) {
    case "open":
      return { glyph: "running", word: "Working", tone: "neutral" };
    case "paused":
      return { glyph: "stopped", word: "Paused", tone: "neutral" };
    case "stalled":
      return { glyph: "attention", word: "Stalled", tone: "attn" };
    case "finished":
      return { glyph: "done", word: "Finished", tone: "neutral" };
  }
}

/** Aggregate urgency order from `subagent-format.ts:186-195` and `_uiux.md:178`. */
export const SWARM_GLYPH_URGENCY: readonly StateGlyphState[] = [
  "attention",
  "failed",
  "running",
  "delegated",
  "queued",
  "done",
  "idle",
  "stopped",
];

export const SWARM_MEMBER_STATE_ORDER: readonly SwarmMemberState[] = [
  "needs_answer",
  "needs_approval",
  "failed",
  "stuck",
  "working",
  "waiting_on",
  "starting",
  "standing_by",
  "retired",
];
