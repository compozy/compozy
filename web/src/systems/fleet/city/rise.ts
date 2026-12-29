/** How high the drawing of a block goes over the back corner of its floor. */
import { CHILD_SIZE, LEADER_SIZE } from "../characters/poses";
import { perPlan, type DrawnPlan } from "./drawn-plan";
import { CURB, metrics, onStreet, project, rise } from "./geometry";
import { PROP_BOXES } from "./prop-boxes";
import { sceneryOf } from "./scenery";
import { blocksOf } from "./view";

/** The trees at the back curb. */
const TREES = 24;
/** Air between a crown and the sky line. */
const AIR = 4;
/** The highest sky that the box of a place holds. */
const MOST = rise(1) + metrics.overflow.top;

/**
 * World pixels from the back corner of the floor up to the top of the sky. The sky is half an
 * ellipse over the two side corners, and every sleeping character fits under it.
 */
export function skyRise(plan: DrawnPlan): number {
  const left = onStreet(0, plan.depth, -CURB);
  const right = onStreet(plan.width, 0, -CURB);
  const middle = (left.x + right.x) / 2;
  const base = Math.max(left.y, right.y);
  const tops = plan.seats.map(({ kind, at }) => {
    const { x, y } = project(at);
    const head = y - (kind === "leader" ? LEADER_SIZE : CHILD_SIZE);
    const aside = Math.min(0.9, Math.abs(x - middle) / (right.x - middle));
    return (base - head) / Math.sqrt(1 - aside ** 2) - base + AIR;
  });
  return Math.min(MOST, Math.max(TREES, ...tops));
}

/** Half of the label above a block, in world pixels at a zoom of 60 %. */
const LABEL_HALF = 150;

/** The top of everything that stands under the label, so the label covers no roof and no tree. */
export const artRise = perPlan((plan): number => {
  const middle = (onStreet(plan.width, 0).x + onStreet(0, plan.depth).x) / 2;
  const { ground, bySeat } = sceneryOf(plan);
  const things = [ground, ...bySeat.values()].flat().map(({ name, at }) => {
    const [left, top, width] = PROP_BOXES[name];
    return { left: at.x + left, right: at.x + left + width, top: at.y + top };
  });
  const tops = [...things, ...blocksOf(plan).map(block => block.bounds)].flatMap(
    ({ left, right, top }) =>
      left < middle + LABEL_HALF && right > middle - LABEL_HALF ? [-top] : []
  );
  return Math.max(skyRise(plan), ...tops);
});
