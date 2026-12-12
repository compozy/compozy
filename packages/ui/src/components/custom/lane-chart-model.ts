import type { LaneChartLane } from "./lane-chart-lane";
import type { LaneChartSpanTone } from "./lane-chart-span";

/**
 * Fill and border of each tone, shared by the bars and the legend swatches so a swatch always
 * reads like its bar. Active work is the strongest neutral fill, done work a clear mid fill, and
 * needs-you an outline with no fill; only the small glyph carries amber or red.
 */
export const LANE_SPAN_SURFACE: Record<LaneChartSpanTone, string> = {
  done: "border-line-strong bg-viz-other/50",
  running: "border-fg-2 bg-viz-bar",
  waiting:
    "border-dashed border-line-strong bg-[repeating-linear-gradient(135deg,var(--color-surface-2)_0_4px,transparent_4px_8px)]",
  attention: "border-fg-2 bg-transparent",
  failed: "border-destructive bg-surface-2",
};

/** The lane's face name: `shortTitle` when present, else the full title. */
export function laneChartShortTitle(lane: LaneChartLane): string {
  return lane.shortTitle?.trim() || lane.title;
}
