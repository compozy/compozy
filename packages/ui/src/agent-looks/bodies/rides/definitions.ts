/** The bodies that move: rigs and drawings. */
import type { BodyArt } from "../contract";
import { rigOf } from "./poses";
import {
  SAUCER_LAPTOP,
  SAUCER_PLACE,
  ROCKET_LAPTOP,
  ROCKET_PLACE,
  WALKER_LAPTOP,
  WALKER_PLACE,
  ROVER_LAPTOP,
  ROVER_PLACE,
  UNICYCLE_LAPTOP,
  UNICYCLE_PLACE,
  DUCK_LAPTOP,
  DUCK_PLACE,
  SUB_LAPTOP,
  SUB_PLACE,
} from "./places";
import { SaucerBack, SaucerFront, RocketBack, RocketFront } from "./air";
import {
  WalkerBack,
  WalkerFront,
  RoverBack,
  RoverFront,
  UnicycleBack,
  UnicycleFront,
} from "./land";
import { DuckBack, DuckFront, SubmarineBack, SubmarineFront } from "./water";

export const saucer: BodyArt = {
  rig: rigOf({
    chin: { wait: { x: 120, y: 162 } },
    lamp: { wait: { x: 120, y: 180 } },
    laptop: SAUCER_LAPTOP,
    place: SAUCER_PLACE,
  }),
  Back: SaucerBack,
  Front: SaucerFront,
};

export const rocket: BodyArt = {
  rig: rigOf({
    chin: { wait: { x: 120, y: 160 } },
    lamp: { wait: { x: 120, y: 187 } },
    laptop: ROCKET_LAPTOP,
    place: ROCKET_PLACE,
    tilt: { failed: 4 },
  }),
  Back: RocketBack,
  Front: RocketFront,
};

export const walker: BodyArt = {
  rig: rigOf({
    chin: { wait: { x: 120, y: 152 } },
    lamp: { wait: { x: 120, y: 161 } },
    laptop: WALKER_LAPTOP,
    place: WALKER_PLACE,
  }),
  Back: WalkerBack,
  Front: WalkerFront,
};

export const rover: BodyArt = {
  rig: rigOf({
    chin: { wait: { x: 120, y: 152 } },
    lamp: { wait: { x: 120, y: 164 } },
    laptop: ROVER_LAPTOP,
    place: ROVER_PLACE,
    tilt: { failed: 2 },
  }),
  Back: RoverBack,
  Front: RoverFront,
};

export const unicycle: BodyArt = {
  rig: rigOf({
    chin: { wait: { x: 120, y: 138 } },
    lamp: { wait: { x: 120, y: 149 } },
    laptop: UNICYCLE_LAPTOP,
    place: UNICYCLE_PLACE,
  }),
  Back: UnicycleBack,
  Front: UnicycleFront,
};

export const duck: BodyArt = {
  rig: rigOf({
    chin: { wait: { x: 104, y: 172 }, sleep: { x: 104, y: 178 } },
    lamp: { wait: { x: 128, y: 198 } },
    laptop: DUCK_LAPTOP,
    place: DUCK_PLACE,
    tilt: { ask: 4, done: 3, failed: -3 },
  }),
  Back: DuckBack,
  Front: DuckFront,
};

export const submarine: BodyArt = {
  rig: rigOf({
    chin: { wait: { x: 116, y: 158 } },
    lamp: { wait: { x: 118, y: 191 } },
    laptop: SUB_LAPTOP,
    place: SUB_PLACE,
    tilt: { ask: 4, done: 3, failed: -2 },
  }),
  Back: SubmarineBack,
  Front: SubmarineFront,
};
