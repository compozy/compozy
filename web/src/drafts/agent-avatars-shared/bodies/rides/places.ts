/** Where each body stands and where it has its laptop. Its drawing and its rig use the same values. */
import type { Poses, Place } from "./poses";

export const SAUCER_LAPTOP = { x: 120, y: 184 };

export const SAUCER_PLACE: Poses<Place> = {
  wait: { y: -8 },
  ask: { y: -8, turn: -4 },
  done: { y: -12, turn: 4 },
  sleep: { y: 10 },
  failed: { y: 12, turn: 12 },
};

export const ROCKET_LAPTOP = { x: 120, y: 184 };

export const ROCKET_PLACE: Poses<Place> = {
  wait: { y: -14 },
  ask: { y: -14, turn: -3 },
  done: { y: -20 },
  sleep: { y: 8 },
  failed: { y: 4, turn: 15 },
};

export const WALKER_LAPTOP = { x: 120, y: 172 };

export const WALKER_PLACE: Poses<Place> = {
  wait: {},
  sleep: { y: 24 },
  failed: { y: 14, turn: 13 },
};

export const ROVER_LAPTOP = { x: 120, y: 174 };
export const ROVER_PLACE: Poses<Place> = { wait: {}, sleep: { y: 9 }, failed: { y: 6, turn: -9 } };
export const UNICYCLE_LAPTOP = { x: 120, y: 160 };

export const UNICYCLE_PLACE: Poses<Place> = {
  wait: {},
  ask: { turn: -4 },
  done: { turn: 3 },
  sleep: { y: 40 },
  failed: { y: 40, turn: 4 },
};

export const DUCK_LAPTOP = { x: 104, y: 186 };

export const DUCK_PLACE: Poses<Place> = {
  wait: {},
  ask: { turn: 3 },
  done: { turn: -3 },
  sleep: { y: 4 },
  failed: { y: 8, turn: -7 },
};

export const SUB_LAPTOP = { x: 120, y: 188 };

export const SUB_PLACE: Poses<Place> = {
  wait: {},
  ask: { turn: -2 },
  sleep: { y: 6 },
  failed: { y: 2, turn: 11 },
};
