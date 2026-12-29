/** Values for each pose of a body without legs, and the rig that they give. */
import type { BodyPose, BodyRig } from "../contract";
import { type Point, lidLight } from "../pose";

/** One value for each pose. A pose without its own value uses `wait`. */
export type Poses<T> = { wait: T } & Partial<Record<BodyPose, T>>;

export const inPose = <T>(poses: Poses<T>, pose: BodyPose): T => poses[pose] ?? poses.wait;

/** How a pose moves the whole body: up, down, and around the middle of its foot. */
export interface Place {
  y?: number;
  turn?: number;
}

export const FOOT: Point = { x: 120, y: 205 };

function placed({ x, y }: Point, { y: down = 0, turn = 0 }: Place): Point {
  const angle = (turn * Math.PI) / 180;
  const [dx, dy] = [x - FOOT.x, y - FOOT.y];
  return {
    x: FOOT.x + dx * Math.cos(angle) - dy * Math.sin(angle),
    y: FOOT.y + dx * Math.sin(angle) + dy * Math.cos(angle) + down,
  };
}

const TILT: Poses<number> = { wait: 0, work: -2, ask: -5, done: -4, sleep: -10, failed: 6 };

/** The points are in the body before it moves, so the head and the lamp always go with it. */
export function rigOf(rig: {
  chin: Poses<Point>;
  lamp: Poses<Point>;
  /** The place of the laptop. The lamp is the light on its lid. */
  laptop: Point;
  place: Poses<Place>;
  tilt?: Partial<Record<BodyPose, number>>;
}): (pose: BodyPose) => BodyRig {
  return pose => {
    const place = inPose(rig.place, pose);
    const lamp = pose === "work" ? lidLight(rig.laptop.x, rig.laptop.y) : inPose(rig.lamp, pose);
    return {
      chin: placed(inPose(rig.chin, pose), place),
      lamp: placed(lamp, place),
      tilt: (rig.tilt?.[pose] ?? inPose(TILT, pose)) + (place.turn ?? 0),
    };
  };
}
