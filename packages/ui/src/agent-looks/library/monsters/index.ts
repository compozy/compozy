import type { CharacterDefinition } from "../../contract";
import { AMBER, BROWN, PINK } from "../swatches";
import { Duo } from "./duo";
import { Rex, Snoop, Tusk } from "./horned";
import { Boo, Fuzz, Goo, Storm, Yeti } from "./soft";
import { Cactus, Ember, Jack, Pebble, Shroom, Trio, Zog } from "./wild";

export const MONSTERS: readonly CharacterDefinition[] = [
  { id: "monsters/duo", name: "Duo", color: "#cc9660", Drawing: Duo },
  { id: "monsters/fuzz", name: "Fuzz", color: "#f06fa0", Drawing: Fuzz },
  { id: "monsters/goo", name: "Goo", color: "#4cc9a0", Drawing: Goo },
  { id: "monsters/boo", name: "Boo", color: "#d9d6f0", Drawing: Boo },
  { id: "monsters/shroom", name: "Shroom", color: "#d9434f", Drawing: Shroom },
  { id: "monsters/snoop", name: "Snoop", color: "#f2b84b", Drawing: Snoop },
  { id: "monsters/yeti", name: "Yeti", color: "#6fa8dc", Drawing: Yeti },
  {
    id: "monsters/ember",
    name: "Ember",
    color: "#f4703a",
    avoidColors: [AMBER, BROWN],
    Drawing: Ember,
  },
  { id: "monsters/tusk", name: "Tusk", color: "#4fa3a5", Drawing: Tusk },
  { id: "monsters/rex", name: "Rex", color: "#7180dc", avoidColors: [AMBER], Drawing: Rex },
  { id: "monsters/cactus", name: "Cactus", color: "#58a85c", avoidColors: [PINK], Drawing: Cactus },
  { id: "monsters/storm", name: "Storm", color: "#8ea4cc", avoidColors: [AMBER], Drawing: Storm },
  { id: "monsters/zog", name: "Zog", color: "#9fdcea", Drawing: Zog },
  { id: "monsters/pebble", name: "Pebble", color: "#a39c94", Drawing: Pebble },
  { id: "monsters/trio", name: "Trio", color: "#b9cf3f", Drawing: Trio },
  { id: "monsters/jack", name: "Jack", color: "#ef8b2c", Drawing: Jack },
];
