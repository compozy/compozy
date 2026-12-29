import type { BodyArtOf } from "../contract";
import { hoodie, overalls, skater } from "./street";
import { astronaut, bee, dino, diver } from "./suits";
import { hero, king, knight, ninja, wizard } from "./tales";

export const OUTFITS: BodyArtOf<"outfits"> = {
  "outfits/hoodie": hoodie,
  "outfits/overalls": overalls,
  "outfits/hero": hero,
  "outfits/wizard": wizard,
  "outfits/knight": knight,
  "outfits/dino": dino,
  "outfits/astronaut": astronaut,
  "outfits/bee": bee,
  "outfits/diver": diver,
  "outfits/ninja": ninja,
  "outfits/skater": skater,
  "outfits/king": king,
};
