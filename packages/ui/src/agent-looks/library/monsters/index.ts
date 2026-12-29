import type { DrawingsOf } from "../../contract";
import { Duo } from "./duo";
import { Rex, Snoop, Tusk } from "./horned";
import { Boo, Fuzz, Goo, Storm, Yeti } from "./soft";
import { Cactus, Ember, Jack, Pebble, Shroom, Trio, Zog } from "./wild";

export const MONSTERS: DrawingsOf<"monsters"> = {
  "monsters/duo": Duo,
  "monsters/fuzz": Fuzz,
  "monsters/goo": Goo,
  "monsters/boo": Boo,
  "monsters/shroom": Shroom,
  "monsters/snoop": Snoop,
  "monsters/yeti": Yeti,
  "monsters/ember": Ember,
  "monsters/tusk": Tusk,
  "monsters/rex": Rex,
  "monsters/cactus": Cactus,
  "monsters/storm": Storm,
  "monsters/zog": Zog,
  "monsters/pebble": Pebble,
  "monsters/trio": Trio,
  "monsters/jack": Jack,
};
