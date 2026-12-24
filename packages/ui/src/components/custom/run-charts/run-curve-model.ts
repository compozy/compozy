/** The line of the curve, from one count for each step of the range. */
export const CURVE_W = 400;
export const CURVE_H = 72;
/** Room above the highest point, so its line is not cut. */
const TOP = 6;

function smooth(values: readonly number[]): readonly number[] {
  return values.map((_, index) => {
    const around = values.slice(Math.max(0, index - 1), index + 2);
    return around.reduce((sum, value) => sum + value, 0) / around.length;
  });
}

/** The line in a box of `CURVE_W` by `CURVE_H`. It is flat on the baseline without work. */
export function curvePath(counts: readonly number[]): string {
  const values = counts.length > 1 ? counts : [counts[0] ?? 0, counts[0] ?? 0];
  const most = Math.max(1, ...values);
  let path = "";
  let last: { x: number; y: number } | undefined;
  for (const [index, value] of smooth(values).entries()) {
    const x = (index / (values.length - 1)) * CURVE_W;
    const y = CURVE_H - (value / most) * (CURVE_H - TOP);
    if (last) {
      const middle = ((last.x + x) / 2).toFixed(1);
      path += `C${middle},${last.y.toFixed(1)} ${middle},${y.toFixed(1)} ${x.toFixed(1)},${y.toFixed(1)}`;
    } else {
      path = `M${x.toFixed(1)},${y.toFixed(1)}`;
    }
    last = { x, y };
  }
  return path;
}
