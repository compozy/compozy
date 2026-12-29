/** Cuts the ends of a line, so it leaves and meets a character beside its body. */
import { curveAt, type Curve, type Point } from "../layout/curve";

const STEPS = 48;

const mix = (a: Point, b: Point, t: number): Point => ({
  x: a.x + (b.x - a.x) * t,
  y: a.y + (b.y - a.y) * t,
});

/** The blossom of a cubic curve. Two equal values give a point between its ends. */
function blossom([p0, p1, p2, p3]: Curve, a: number, b: number, c: number): Point {
  const [q0, q1, q2] = [mix(p0, p1, a), mix(p1, p2, a), mix(p2, p3, a)];
  return mix(mix(q0, q1, b), mix(q1, q2, b), c);
}

/** `atStart` and `atEnd` hold the points that belong to the characters at the ends. */
export function trimCurve(
  curve: Curve,
  atStart: (point: Point) => boolean,
  atEnd: (point: Point) => boolean
): Curve {
  const steps = Array.from({ length: STEPS + 1 }, (_, index) => index / STEPS);
  const t0 = steps.find(t => !atStart(curveAt(curve, t))) ?? 0;
  const t1 = [...steps].reverse().find(t => !atEnd(curveAt(curve, t))) ?? 1;
  if (t1 <= t0) return curve;
  return [
    blossom(curve, t0, t0, t0),
    blossom(curve, t0, t0, t1),
    blossom(curve, t0, t1, t1),
    blossom(curve, t1, t1, t1),
  ];
}
