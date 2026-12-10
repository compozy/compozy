/** One named series of points; all series in a chart share one length. */
export interface ChartSeries {
  name: string;
  values: number[];
}

const PLOT_TOP = 4;
const PLOT_BOTTOM = 34;

/** Normalizes values to one shared scale so several series stay comparable. */
export function chartScale(series: ChartSeries[]): { min: number; max: number } {
  let min = 0;
  let max = 1;
  let found = false;
  for (const item of series) {
    for (const value of item.values) {
      if (!Number.isFinite(value)) continue;
      if (!found) {
        min = value;
        max = value;
        found = true;
        continue;
      }
      if (value < min) min = value;
      if (value > max) max = value;
    }
  }
  if (!found) return { min: 0, max: 1 };
  return { min: Math.min(0, min), max: Math.max(1, max) };
}

/** Maps one value to the plot area; exported so the geometry has its own test. */
export function chartY(value: number, scale: { min: number; max: number }): number {
  const span = scale.max - scale.min || 1;
  const ratio = (value - scale.min) / span;
  return PLOT_BOTTOM - ratio * (PLOT_BOTTOM - PLOT_TOP);
}
