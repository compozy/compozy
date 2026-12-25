import type { LaneChartLane } from "./lane-chart-label";
import type { LaneChartSpanTone } from "./lane-chart-span";

export type LaneChartAttributes = Readonly<Record<`data-${string}`, string>>;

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

export interface LaneChartRows {
  /** The lanes to draw: every lane whose parent is absent or open. */
  lanes: readonly LaneChartLane[];
  /** The drawn lane of a lane id: itself, or the closed parent that stands for it. */
  hostOf: (laneId: string) => string;
  /** Lanes that have children, so their label opens them. */
  parents: ReadonlySet<string>;
}

export function laneChartRows(
  lanes: readonly LaneChartLane[],
  openLanes: ReadonlySet<string>
): LaneChartRows {
  const ids = new Set(lanes.map(lane => lane.id));
  const hidden = new Map<string, string>();
  const parents = new Set<string>();
  for (const lane of lanes) {
    if (!lane.parent || !ids.has(lane.parent)) continue;
    parents.add(lane.parent);
    if (!openLanes.has(lane.parent)) hidden.set(lane.id, lane.parent);
  }
  return {
    lanes: lanes.filter(lane => !hidden.has(lane.id)),
    hostOf: laneId => hidden.get(laneId) ?? laneId,
    parents,
  };
}

/** Vertical slots for bars that share one lane: bars that overlap in time each take a share. */
export function laneChartSlots(
  spans: readonly { from: number; to: number }[]
): { index: number; count: number }[] {
  const ends: number[] = [];
  const order = spans.map((_, index) => index).sort((a, b) => spans[a]!.from - spans[b]!.from);
  const slots = spans.map(() => 0);
  for (const index of order) {
    const { from, to } = spans[index]!;
    const free = ends.findIndex(end => end <= from);
    const slot = free === -1 ? ends.length : free;
    ends[slot] = to;
    slots[index] = slot;
  }
  return slots.map(index => ({ index, count: Math.max(1, ends.length) }));
}
