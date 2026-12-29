import type { DrawingsOf } from "../../contract";
import { Bolt, Hex, Visor } from "./classic";
import { Boom, Buzz, Claw, Dial, Dish, Tread, Twig } from "./machines";
import { Magnet } from "./magnet";
import { Dome, Kite, Pail, PillHead, Tee } from "./shapes";

export const ROBOTS: DrawingsOf<"robots"> = {
  "robots/magnet": Magnet,
  "robots/bolt": Bolt,
  "robots/pill": PillHead,
  "robots/visor": Visor,
  "robots/tread": Tread,
  "robots/boom": Boom,
  "robots/dish": Dish,
  "robots/twig": Twig,
  "robots/dome": Dome,
  "robots/dial": Dial,
  "robots/buzz": Buzz,
  "robots/pail": Pail,
  "robots/hex": Hex,
  "robots/tee": Tee,
  "robots/kite": Kite,
  "robots/claw": Claw,
};
