/** Pure model of the trace axis: a range that grows in steps, with ticks on round clock times. */
import { clockTicks, timeTickStep } from "./shared/time-scale";

const SECOND = 1_000;
const MINUTE = 60 * SECOND;
const MIN_RANGE_MS = 5 * SECOND;
/** The range grows by this factor, so the bars keep their places between two steps. */
const GROWTH = 1.1;
/** Free part after the last bar, so its length has a place. */
const HEADROOM = 1.16;
const TICK_WIDTH = 80;
/** Room of one clock time next to its line, without and with seconds. */
const CLOCK_PX = 38;
const SECONDS_CLOCK_PX = 56;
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

/**
 * The ticks that keep their text. A tick loses it, but not its line, where the text would not fit
 * before the right edge or would cover the clock time at `now`.
 */
export function clockLabels(
  axis: TraceAxis,
  now: number | null,
  width: number
): { ticks: ReadonlySet<number>; now: boolean } {
  if (width === 0) return { ticks: new Set(axis.ticks), now: false };
  const room = axis.step < MINUTE ? SECONDS_CLOCK_PX : CLOCK_PX;
  const pxOf = (at: number) => (axisPercent(axis, at) / 100) * width;
  const fits = axis.ticks.filter(tick => width - pxOf(tick) >= room);
  if (now === null) return { ticks: new Set(fits), now: false };
  return {
    ticks: new Set(fits.filter(tick => Math.abs(pxOf(tick) - pxOf(now)) >= room)),
    now: width - pxOf(now) >= room - 2,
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
