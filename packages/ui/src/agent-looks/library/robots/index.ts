import type { CharacterDefinition } from "../../contract";
import { AMBER } from "../swatches";
import { Bolt, Hex, Visor } from "./classic";
import { Boom, Buzz, Claw, Dial, Dish, Tread, Twig } from "./machines";
import { Magnet } from "./magnet";
import { Dome, Kite, Pail, PillHead, Tee } from "./shapes";

export const ROBOTS: readonly CharacterDefinition[] = [
  { id: "robots/magnet", name: "Magnet", color: "#bf62cf", Drawing: Magnet },
  { id: "robots/bolt", name: "Bolt", color: "#4f8fe0", Drawing: Bolt },
  { id: "robots/pill", name: "Pill", color: "#5cc8a8", Drawing: PillHead },
  { id: "robots/visor", name: "Visor", color: "#d8475c", avoidColors: [AMBER], Drawing: Visor },
  { id: "robots/tread", name: "Tread", color: "#e6b93c", Drawing: Tread },
  { id: "robots/boom", name: "Boom", color: "#8f7be0", Drawing: Boom },
  { id: "robots/dish", name: "Dish", color: "#e8dcc6", Drawing: Dish },
  { id: "robots/twig", name: "Twig", color: "#ec7fae", avoidColors: [AMBER], Drawing: Twig },
  { id: "robots/dome", name: "Dome", color: "#2fa79b", Drawing: Dome },
  { id: "robots/dial", name: "Dial", color: "#ee7f6a", Drawing: Dial },
  { id: "robots/buzz", name: "Buzz", color: "#6cc3ea", Drawing: Buzz },
  { id: "robots/pail", name: "Pail", color: "#6cb35a", Drawing: Pail },
  { id: "robots/hex", name: "Hex", color: "#93a4b8", Drawing: Hex },
  { id: "robots/tee", name: "Tee", color: "#5b77c9", avoidColors: [AMBER], Drawing: Tee },
  { id: "robots/kite", name: "Kite", color: "#b4cc46", Drawing: Kite },
  { id: "robots/claw", name: "Claw", color: "#c98a4b", Drawing: Claw },
];
