/** Pure model of the trace axis: a range that snaps to round lengths, and ticks on round clock times. */
const SECOND = 1_000;
const RANGES = [
  5, 10, 15, 20, 30, 45, 60, 90, 120, 180, 240, 300, 420, 600, 900, 1_200, 1_800, 2_700, 3_600,
  5_400, 7_200,
].map(seconds => seconds * SECOND);
const STEPS = [
  1, 2, 5, 10, 15, 30, 60, 120, 300, 600, 900, 1_800, 3_600, 7_200, 10_800, 21_600, 43_200, 86_400,
].map(seconds => seconds * SECOND);
const MIN_RANGE_MS = 5 * SECOND;
/** Free part after the last bar, so its length has a place. */
const HEADROOM = 1.14;
const TICK_WIDTH = 96;
const FALLBACK_WIDTH = 600;

export interface TraceAxis {
  start: number;
  range: number;
  ticks: readonly number[];
  /** The step is shorter than a minute, so the clock needs seconds. */
  seconds: boolean;
}

function zoneOffset(at: number): number {
  return -new Date(at).getTimezoneOffset() * 60 * SECOND;
}

function firstTick(start: number, step: number): number {
  const offset = zoneOffset(start);
  return Math.ceil((start + offset) / step) * step - offset;
}

function snapRange(length: number): number {
  const want = Math.max(MIN_RANGE_MS, length);
  return RANGES.find(range => range >= want && range <= want * 1.3) ?? want;
}

function tickStep(range: number, width: number): number {
  const fit = Math.min(8, Math.max(3, Math.round((width || FALLBACK_WIDTH) / TICK_WIDTH)));
  return STEPS.find(candidate => range / candidate <= fit) ?? range / fit;
}

/** Ticks as lengths from the left edge, for a chart without clock times. The first tick is zero. */
export function lengthTicks(range: number, width: number): number[] {
  const step = tickStep(range, width);
  const ticks: number[] = [];
  for (let at = 0; at < range - 1; at += step) ticks.push(at);
  return ticks;
}

/** `width` is the width of the bars in px. `0` means not measured yet. */
export function traceAxis(start: number, latest: number, width: number): TraceAxis {
  const range = snapRange((latest - start) * HEADROOM);
  const step = tickStep(range, width);
  const ticks: number[] = [];
  for (let at = firstTick(start, step); at < start + range - 1; at += step) ticks.push(at);
  return { start, range, ticks, seconds: step < 60 * SECOND };
}

/** Position on the axis in percent. */
export function axisPercent(axis: Pick<TraceAxis, "start" | "range">, at: number): number {
  return ((at - axis.start) / axis.range) * 100;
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
