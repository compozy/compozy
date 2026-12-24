/** Pure model of the trace axis: a range that grows in steps, with ticks on round clock times. */
import { clockTicks, timeTickStep } from "./shared/time-scale";

const SECOND = 1_000;
const MIN_RANGE_MS = 5 * SECOND;
/** The range grows by this factor, so the bars keep their places between two steps. */
const GROWTH = 1.1;
/** Free part after the last bar, so its length has a place. */
const HEADROOM = 1.16;
const TICK_WIDTH = 80;
/** Room of one clock time next to its line. */
const CLOCK_PX = 38;
/** Width before the first measurement. */
const FALLBACK_WIDTH = 600;

export interface TraceAxis {
  start: number;
  range: number;
  ticks: readonly number[];
  /** Time between two ticks. It sets the precision of the clock. */
  step: number;
}

/** Length of the axis for bars that end at `latest`. It changes only when they leave no free part. */
export function traceRange(start: number, latest: number): number {
  const want = Math.max(MIN_RANGE_MS, (latest - start) * HEADROOM);
  return MIN_RANGE_MS * GROWTH ** Math.ceil(Math.log(want / MIN_RANGE_MS) / Math.log(GROWTH));
}

/** `width` is the width of the bars in px. `0` means not measured yet. */
export function traceAxis(start: number, range: number, width: number): TraceAxis {
  const scale = { from: start, to: start + range, width: width || FALLBACK_WIDTH };
  const ticks = clockTicks(scale, TICK_WIDTH).filter(tick => tick < scale.to);
  return { start, range, ticks, step: timeTickStep(scale, TICK_WIDTH) };
}

/** Position on the axis in percent. */
export function axisPercent(axis: Pick<TraceAxis, "start" | "range">, at: number): number {
  return ((at - axis.start) / axis.range) * 100;
}

/** The clock time at `now` has priority: a tick that would cover it keeps its line but not its text. */
export function clockLabels(
  axis: TraceAxis,
  now: number | null,
  width: number
): { ticks: ReadonlySet<number>; now: boolean } {
  if (now === null || width === 0) return { ticks: new Set(axis.ticks), now: false };
  const pxOf = (at: number) => (axisPercent(axis, at) / 100) * width;
  return {
    ticks: new Set(axis.ticks.filter(tick => Math.abs(pxOf(tick) - pxOf(now)) >= CLOCK_PX)),
    now: width - pxOf(now) >= CLOCK_PX - 2,
  };
}

export type TraceTagSide = "after" | "inside" | "before";

/** Where the length of a bar fits: after it, in it, or before it. */
export function tagSide(
  axis: Pick<TraceAxis, "start" | "range">,
  from: number,
  to: number,
  width: number,
  need: number
): TraceTagSide {
  if (width === 0) return "after";
  const left = (axisPercent(axis, from) / 100) * width;
  const right = (axisPercent(axis, to) / 100) * width;
  if (right + need <= width) return "after";
  if (right - left >= need) return "inside";
  return left >= need ? "before" : "after";
}
