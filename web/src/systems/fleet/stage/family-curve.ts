/** The shape of a family line and of its arrow. */
import { type Curve, curveAt, type Point } from "../layout/curve";
import { type SceneSeat, headPoint } from "./scene";

const ARROW_LENGTH = 11;
const ARROW_HALF = 6;

/** A closed triangle at the end of a curve. */
export function arrowPath(curve: Curve, scale = 1): string {
  const end = curveAt(curve, 1);
  const angle = (end.angle * Math.PI) / 180;
  const [cos, sin] = [Math.cos(angle), Math.sin(angle)];
  const at = (along: number, side: number) =>
    `${(end.x + along * cos - side * sin).toFixed(1)} ${(end.y + along * sin + side * cos).toFixed(1)}`;
  const length = ARROW_LENGTH * scale;
  const half = ARROW_HALF * scale;
  return `M ${at(0, 0)} L ${at(-length, half)} L ${at(-length * 0.72, 0)} L ${at(-length, -half)} Z`;
}

/** Pixels under the feet of a leader. Its name covers the start of the lines. */
const START_DROP = 14;

/** The lines of a family leave the name side by side, not from one point. */
const START_SPREAD = 0.16;
const START_LIMIT = 20;

/** A child is beside its leader when it stands more than this share of its size to one side. */
const BESIDE = 0.6;

/** Where a line meets a child from the side: shares of its size from the feet. */
const SHOULDER = { x: 0.4, y: 0.44 };
const HEAD_GAP = 4;
const clamp = (value: number, limit: number) => Math.min(limit, Math.max(-limit, value));

/** From under the name of the leader to the head of the child, or to its side. */
export function familyCurve(leader: SceneSeat, child: SceneSeat): Curve {
  const dx = child.feet.x - leader.feet.x;
  const from: Point = {
    x: leader.feet.x + clamp(dx * START_SPREAD, START_LIMIT),
    y: leader.ground.y + START_DROP,
  };
  const beside = Math.abs(dx) > child.size * BESIDE;
  const head = headPoint(child);
  const to: Point = beside
    ? {
        x: child.feet.x - Math.sign(dx) * child.size * SHOULDER.x,
        y: child.feet.y - child.size * SHOULDER.y,
      }
    : { x: child.feet.x, y: head.y - HEAD_GAP };
  const fall = Math.max(14, (to.y - from.y) * 0.6);
  if (!beside) {
    return [from, { x: from.x, y: from.y + fall }, { x: to.x, y: to.y - fall }, to];
  }
  return [
    from,
    { x: from.x + dx * 0.04, y: from.y + fall },
    { x: to.x - (to.x - from.x) * 0.5, y: to.y - Math.max(4, fall * 0.35) },
    to,
  ];
}
