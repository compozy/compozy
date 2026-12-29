/** The bodies that are things: rigs and drawings. */
import type { BodyArt } from "../contract";
import { rigOf, type Poses, type Place } from "../rides/poses";
import {
  CUP_LAPTOP,
  CUP_PLACE,
  CONE_LAPTOP,
  CONE_PLACE,
  BOX_LAPTOP,
  BOX_PLACE,
  POT_LAPTOP,
  POT_PLACE,
  SPRING_CHIN,
  SPRING_LAPTOP,
  SPRING_PLACE,
  SNAIL_LAPTOP,
  GHOST_LAPTOP,
  GHOST_PLACE,
  CLOUD_LAPTOP,
  CLOUD_PLACE,
  CRAB_LAPTOP,
  CRAB_PLACE,
} from "./places";
import { TeacupBack, TeacupFront, ConeBack, ConeFront } from "./food";
import { BoxBack, BoxFront, PotBack, PotFront, SpringBack, SpringFront } from "./home";
import {
  SnailBack,
  SnailFront,
  GhostBack,
  GhostFront,
  CloudBack,
  CloudFront,
  CrabBack,
  CrabFront,
} from "./wild";

export const teacup: BodyArt = {
  rig: rigOf({
    chin: { wait: { x: 114, y: 168 }, sleep: { x: 114, y: 186 } },
    lamp: { wait: { x: 114, y: 192 } },
    laptop: CUP_LAPTOP,
    place: CUP_PLACE,
    tilt: { failed: -4 },
  }),
  Back: TeacupBack,
  Front: TeacupFront,
};

export const cone: BodyArt = {
  rig: rigOf({
    chin: { wait: { x: 120, y: 152 } },
    lamp: { wait: { x: 120, y: 160 } },
    laptop: CONE_LAPTOP,
    place: CONE_PLACE,
  }),
  Back: ConeBack,
  Front: ConeFront,
};

export const box: BodyArt = {
  rig: rigOf({
    chin: { wait: { x: 120, y: 158 }, sleep: { x: 120, y: 168 } },
    lamp: { wait: { x: 120, y: 187 } },
    laptop: BOX_LAPTOP,
    place: BOX_PLACE,
  }),
  Back: BoxBack,
  Front: BoxFront,
};

export const pot: BodyArt = {
  rig: rigOf({
    chin: { wait: { x: 120, y: 148 }, sleep: { x: 114, y: 154 }, failed: { x: 130, y: 156 } },
    lamp: { wait: { x: 120, y: 206 } },
    laptop: POT_LAPTOP,
    place: POT_PLACE,
    tilt: { ask: -4, done: -6, sleep: -16, failed: 12 },
  }),
  Back: PotBack,
  Front: PotFront,
};

export const spring: BodyArt = {
  rig: rigOf({
    chin: SPRING_CHIN,
    lamp: { wait: { x: 120, y: 200 } },
    laptop: SPRING_LAPTOP,
    place: SPRING_PLACE,
    tilt: { ask: -8, sleep: -6, failed: 28 },
  }),
  Back: SpringBack,
  Front: SpringFront,
};

const SNAIL_PLACE: Poses<Place> = { wait: {} };

export const snail: BodyArt = {
  rig: rigOf({
    chin: { wait: { x: 84, y: 170 }, sleep: { x: 82, y: 192 }, failed: { x: 84, y: 184 } },
    lamp: { wait: { x: 84, y: 200 }, sleep: { x: 106, y: 210 }, failed: { x: 106, y: 210 } },
    laptop: SNAIL_LAPTOP,
    place: SNAIL_PLACE,
    tilt: { ask: -4, sleep: -12, failed: -8 },
  }),
  Back: SnailBack,
  Front: SnailFront,
};

export const ghost: BodyArt = {
  rig: rigOf({
    chin: { wait: { x: 120, y: 150 } },
    lamp: { wait: { x: 120, y: 178 } },
    laptop: GHOST_LAPTOP,
    place: GHOST_PLACE,
  }),
  Back: GhostBack,
  Front: GhostFront,
};

export const cloud: BodyArt = {
  rig: rigOf({
    chin: { wait: { x: 120, y: 164 } },
    lamp: { wait: { x: 120, y: 184 } },
    laptop: CLOUD_LAPTOP,
    place: CLOUD_PLACE,
  }),
  Back: CloudBack,
  Front: CloudFront,
};

export const crab: BodyArt = {
  rig: rigOf({
    chin: { wait: { x: 120, y: 164 } },
    lamp: { wait: { x: 120, y: 192 } },
    laptop: CRAB_LAPTOP,
    place: CRAB_PLACE,
  }),
  Back: CrabBack,
  Front: CrabFront,
};
