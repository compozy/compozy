/** How many sessions of a team are in each state: what shows, and how wide it is. */
import type { StateGlyphState } from "@compozy/ui";

import type { FleetSessionState } from "../contract";
import type { StateCounts } from "../lib/selectors";
import { textWidth } from "./text-width";

const FONT_SIZE = 12;
/** A glyph with the air after it, and the air between two counts. */
const GLYPH = 16;
const GAP = 8;

export interface TeamCount {
  state: FleetSessionState;
  glyph: StateGlyphState;
  count: number;
}

const GLYPHS: readonly (readonly [FleetSessionState, StateGlyphState])[] = [
  ["needs_you", "attention"],
  ["failed", "failed"],
  ["working", "running"],
  ["waiting", "queued"],
  ["done", "done"],
];

/** The states with at least one session, the important one first. As on the sign, idle is quiet. */
export const teamCounts = (counts: StateCounts): readonly TeamCount[] =>
  GLYPHS.flatMap(([state, glyph]) =>
    counts[state] > 0 ? [{ state, glyph, count: counts[state] }] : []
  );

export function teamCountsWidth(counts: StateCounts): number {
  const shown = teamCounts(counts);
  const words = shown.reduce(
    (sum, { count }) => sum + GLYPH + textWidth(String(count), FONT_SIZE),
    0
  );
  return words + Math.max(0, shown.length - 1) * GAP;
}
