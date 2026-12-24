/** Time axis of the run charts. Every value is an epoch time in milliseconds. */
export interface RunChartRange {
  from: number;
  to: number;
}

export interface TimeScale extends RunChartRange {
  /** Width of the plot in pixels. */
  width: number;
}

const SECOND = 1_000;
const MINUTE = 60 * SECOND;
const HOUR = 60 * MINUTE;
export const DAY_MS = 24 * HOUR;

const STEPS = [
  SECOND,
  2 * SECOND,
  5 * SECOND,
  10 * SECOND,
  15 * SECOND,
  30 * SECOND,
  MINUTE,
  2 * MINUTE,
  5 * MINUTE,
  10 * MINUTE,
  15 * MINUTE,
  30 * MINUTE,
  HOUR,
  2 * HOUR,
  4 * HOUR,
  6 * HOUR,
  12 * HOUR,
  DAY_MS,
  2 * DAY_MS,
  7 * DAY_MS,
  14 * DAY_MS,
  28 * DAY_MS,
] as const;

const MAX_TICKS = 200;

export function clampToRange(at: number, { from, to }: RunChartRange): number {
  return Math.min(to, Math.max(from, at));
}

/** Pixel position of a time. A time outside the range sits on the nearest edge. */
export function timeToX(scale: TimeScale, at: number): number {
  const length = scale.to - scale.from;
  if (length <= 0) return 0;
  return ((clampToRange(at, scale) - scale.from) / length) * scale.width;
}

/** The time under a pixel position. */
export function xToTime(scale: TimeScale, x: number): number {
  if (scale.width <= 0) return scale.from;
  const share = Math.min(1, Math.max(0, x / scale.width));
  return scale.from + share * (scale.to - scale.from);
}

/** The shortest round step that keeps two ticks at least `minGapPx` apart. */
export function timeTickStep(scale: TimeScale, minGapPx = 90): number {
  const length = scale.to - scale.from;
  const longest = STEPS[STEPS.length - 1] ?? DAY_MS;
  if (length <= 0 || scale.width <= 0) return longest;
  return STEPS.find(step => (step / length) * scale.width >= minGapPx) ?? longest;
}

/** Ticks on round clock times of the reader's time zone. */
export function clockTicks(scale: TimeScale, minGapPx = 90): readonly number[] {
  if (scale.to <= scale.from) return [];
  const step = timeTickStep(scale, minGapPx);
  const zone = new Date(scale.from).getTimezoneOffset() * MINUTE;
  const ticks: number[] = [];
  let at = Math.ceil((scale.from - zone) / step) * step + zone;
  while (at <= scale.to && ticks.length < MAX_TICKS) {
    ticks.push(at);
    at += step;
  }
  return ticks;
}

/** Ticks on round lengths from the start of the range, for a chart that counts from zero. */
export function lengthTicks(scale: TimeScale, minGapPx = 90): readonly number[] {
  if (scale.to <= scale.from) return [];
  const step = timeTickStep(scale, minGapPx);
  const ticks: number[] = [];
  for (let at = scale.from; at <= scale.to && ticks.length < MAX_TICKS; at += step) ticks.push(at);
  return ticks;
}
