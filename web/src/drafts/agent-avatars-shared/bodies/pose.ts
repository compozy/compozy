/** Where a person has its laptop, its head and its lamp in each pose. */
import type { BodyPose, BodyRig } from "./contract";

export interface Point {
  x: number;
  y: number;
}

export const LAPTOP: Point = { x: 120, y: 190 };
const LID_LIGHT = -7;

/** The place of the cyan light when a body works: it is the mark on the lid. */
export const lidLight = (x = LAPTOP.x, y = LAPTOP.y): Point => ({ x, y: y + LID_LIGHT });

/** The poses where a body sits or lies. */
export const isDown = (pose: BodyPose) => pose === "sleep" || pose === "failed";
export const DOWN = 16;

/** A head that sleeps falls on the chest. */
const HEAD_FALLS = 8;
const CHIN = 150;
const LAMP = 176;

const TILT: Readonly<Record<BodyPose, number>> = {
  wait: 0,
  work: -2,
  ask: -5,
  done: 4,
  sleep: -13,
  failed: 4,
};

export const personRig = (pose: BodyPose): BodyRig => {
  const down = isDown(pose) ? DOWN : 0;
  return {
    chin: { x: 120, y: CHIN + down + (pose === "sleep" ? HEAD_FALLS : 0) },
    tilt: TILT[pose],
    lamp: pose === "work" ? lidLight() : { x: 120, y: LAMP + down },
  };
};
