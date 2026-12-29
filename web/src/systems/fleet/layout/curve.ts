export interface Point {
  x: number;
  y: number;
}

/** A cubic Bezier curve: start, first handle, second handle, end. World pixels. */
export type Curve = readonly [Point, Point, Point, Point];

export interface CurvePoint extends Point {
  /** Direction of travel in degrees, for an arrow head. 0 points to the right. */
  angle: number;
}

/** The point of a curve at `t`, from 0 (start) to 1 (end). */
export function curveAt(curve: Curve, t: number): CurvePoint {
  const [p0, p1, p2, p3] = curve;
  const s = 1 - t;
  const [a, b, c, d] = [s * s * s, 3 * s * s * t, 3 * s * t * t, t * t * t];
  const [da, db, dc] = [s * s, 2 * s * t, t * t];
  const dx = da * (p1.x - p0.x) + db * (p2.x - p1.x) + dc * (p3.x - p2.x);
  const dy = da * (p1.y - p0.y) + db * (p2.y - p1.y) + dc * (p3.y - p2.y);
  return {
    x: a * p0.x + b * p1.x + c * p2.x + d * p3.x,
    y: a * p0.y + b * p1.y + c * p2.y + d * p3.y,
    angle: (Math.atan2(dy, dx) * 180) / Math.PI,
  };
}

const round = (value: number) => Math.round(value * 10) / 10;

/** The `d` attribute of an SVG path. */
export function curvePath(curve: Curve): string {
  const [start, ...rest] = curve;
  const handles = rest.map(point => `${round(point.x)} ${round(point.y)}`).join(", ");
  return `M ${round(start.x)} ${round(start.y)} C ${handles}`;
}
