/**
 * The ground that a place needs on the world plane: what it draws, its name above it, and one more
 * strip of seats beside it when it has no free seat.
 */
import type { LabelBox } from "../computers/label-box";
import type { PlaceMetrics, PlacePlan } from "../contract";
import { blockedSteps, boxShape, outlineOf, padded, type Shape } from "./convex";
import type { Point } from "./curve";
import { growthSide, growthStep, placeBounds } from "./ground";
import { hasFreeSeat } from "./keep";
import type { Rect } from "./pack";

/** Screen pixels of the name label of a place. It keeps its size at every zoom. */
export interface LabelSize {
  far: LabelBox;
  mid: LabelBox;
}

/** Shapes and boxes in pixels from the grid origin of the place. */
export interface Footprint {
  box: Rect;
  body: Shape;
  /** Around the body, for the next place. */
  wide: Shape;
  label: Shape | null;
  /** The back corner of the floor, and the art above it. The label stands on that art. */
  top: number;
  rise: number;
  /** The body after it grows, for a place with no free seat. */
  grown: Shape | null;
  /** The left end of the body, now or after it grows. */
  left: number;
}

/** Shares of the gap to the side and up. Across a slanted edge they add up to the full gap. */
const GAP_SHARE = { x: 0.6, y: 0.8 };
/** The part of the gap that stays between a place that grew and its neighbor. */
const GROWN_GAP_SHARE = 0.5;
/** The part of the gap around a label. */
const LABEL_GAP_SHARE = 0.2;

/** Below this zoom the labels are small. */
const FAR_ZOOM = 0.42;
/** Screen pixels from the art to the label. */
const LABEL_AIR = 6;

const gapOf = (gap: number): Point => ({ x: gap * GAP_SHARE.x, y: gap * GAP_SHARE.y });

/** The outline of a place of this size, as tall over its whole ground as its box allows. */
export function bodyOf(width: number, depth: number, metrics: PlaceMetrics): Shape {
  const { overflow, project } = metrics;
  const corners = [0, width].flatMap(u =>
    [0, depth].flatMap(v => {
      const ground = project({ u, v, level: 0 });
      const raised = project({ u, v, level: 1 });
      const left = Math.min(ground.x, raised.x) - overflow.left;
      const right = Math.max(ground.x, raised.x) + overflow.right;
      const top = Math.min(ground.y, raised.y) - overflow.top;
      const bottom = Math.max(ground.y, raised.y) + overflow.bottom;
      return [
        // The space at the sides belongs to the side corners, not to the top and the bottom.
        { x: ground.x, y: top },
        { x: ground.x, y: bottom },
        { x: left, y: ground.y },
        { x: right, y: ground.y },
      ];
    })
  );
  return outlineOf(corners);
}

function labelOf({ box, top, rise }: Footprint, size: LabelSize, zoom: number): Shape {
  const { width, height } = zoom < FAR_ZOOM ? size.far : size.mid;
  const [w, h] = [width / zoom, (height + LABEL_AIR) / zoom];
  return boxShape(box.x + box.width / 2 - w / 2, top - rise - h, w, rise + h);
}

const NO_SEATS: ReadonlySet<string> = new Set();

/**
 * The ground of a place without its label. `twoLines` has the seats with a tall name, and `rise` is
 * the height of the art above the back corner of the floor.
 */
export function footprintOf(
  plan: PlacePlan,
  metrics: PlaceMetrics,
  twoLines: ReadonlySet<string> = NO_SEATS,
  rise = metrics.overflow.top
): Footprint {
  const box = placeBounds(plan.width, plan.depth, metrics);
  const body = bodyOf(plan.width, plan.depth, metrics);
  let grown: Shape | null = null;
  if (!hasFreeSeat(plan, metrics, twoLines)) {
    const side = growthSide(plan);
    const step = growthStep(side, metrics);
    const [width, depth] = side === "u" ? [step, 0] : [0, step];
    grown = bodyOf(plan.width + width, plan.depth + depth, metrics);
  }
  return {
    box,
    body,
    wide: padded(body, gapOf(metrics.placeGap)),
    label: null,
    top: box.y + metrics.overflow.top,
    rise,
    grown,
    left: Math.min(box.x, ...(grown ?? []).map(point => point.x)),
  };
}

/** `zoom` is the zoom that shows the whole world. The label has its size on the screen. */
export function withLabel(foot: Footprint, size: LabelSize | null, zoom: number): Footprint {
  return { ...foot, label: size && labelOf(foot, size, zoom) };
}

/** The steps of `moving` that bring it too near to `fixed`. */
export function blockedBy(fixed: Footprint, moving: Footprint, gap: number): readonly Shape[] {
  const half = gapOf(gap * GROWN_GAP_SHARE);
  const thin = gapOf(gap * LABEL_GAP_SHARE);
  const shapes = [blockedSteps(fixed.wide, moving.body)];
  if (fixed.label) shapes.push(blockedSteps(padded(fixed.label, thin), moving.body));
  if (moving.label) shapes.push(blockedSteps(fixed.body, padded(moving.label, thin)));
  if (fixed.label && moving.label) {
    shapes.push(blockedSteps(padded(fixed.label, thin), moving.label));
  }
  if (fixed.grown) shapes.push(blockedSteps(padded(fixed.grown, half), moving.body));
  if (moving.grown) shapes.push(blockedSteps(fixed.body, padded(moving.grown, half)));
  return shapes;
}

/** The steps that bring two places that exist nearer than a grown place can come. */
export function crowdedBy(fixed: Footprint, moving: Footprint, gap: number): Shape {
  return blockedSteps(padded(fixed.body, gapOf(gap * GROWN_GAP_SHARE)), moving.body);
}
