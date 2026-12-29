/** Where each body stands and where it has its laptop. Its drawing and its rig use the same values. */
import type { Poses, Place } from "../rides/poses";
import type { Point } from "../pose";

export const CUP_LAPTOP = { x: 114, y: 192 };
export const CUP_PLACE: Poses<Place> = { wait: {}, ask: { turn: -2 }, failed: { y: 0, turn: -13 } };
export const CONE_LAPTOP = { x: 120, y: 194 };
export const CONE_PLACE: Poses<Place> = { wait: {}, sleep: { y: 10 }, failed: { y: 8, turn: 14 } };
export const BOX_LAPTOP = { x: 120, y: 184 };
export const BOX_PLACE: Poses<Place> = { wait: {}, sleep: { y: 15 }, failed: { y: 12, turn: -9 } };
export const POT_LAPTOP = { x: 120, y: 200 };
export const POT_PLACE: Poses<Place> = { wait: {}, failed: { y: 2, turn: 8 } };
export const SPRING_LAPTOP = { x: 120, y: 196 };
export const SPRING_PLACE: Poses<Place> = { wait: {}, failed: { y: 2, turn: -6 } };

export const SPRING_CHIN: Poses<Point> = {
  wait: { x: 120, y: 136 },
  ask: { x: 118, y: 124 },
  done: { x: 120, y: 132 },
  sleep: { x: 120, y: 184 },
  failed: { x: 148, y: 156 },
};

export const SNAIL_LAPTOP = { x: 84, y: 200 };
export const GHOST_LAPTOP = { x: 120, y: 184 };

export const GHOST_PLACE: Poses<Place> = {
  wait: { y: -4 },
  ask: { y: -8 },
  done: { y: -10 },
  sleep: { y: 16 },
  failed: { y: 12, turn: 6 },
};

export const CLOUD_LAPTOP = { x: 120, y: 184 };

export const CLOUD_PLACE: Poses<Place> = {
  wait: { y: -14 },
  ask: { y: -14 },
  done: { y: -16 },
  sleep: { y: 16 },
  failed: { y: -16 },
};

export const CRAB_LAPTOP = { x: 120, y: 190 };

export const CRAB_PLACE: Poses<Place> = {
  wait: { y: -2 },
  ask: { y: -6, turn: -3 },
  done: { y: -8 },
  sleep: { y: 12 },
  failed: { y: 12, turn: 9 },
};
