/** People: 16 heads with different hair, hats, ages and skin. The color never changes the skin. */
import type { DrawingsOf } from "../../contract";
import { Afro, Braids, Headphones, Mohawk, SilverCurls, TopBun } from "./hair";
import { Beanie, Beret, Graduate, Headscarf, Hood, Turban } from "./hats";
import { inset } from "./inset";
import { BallCap, Chef, FlatCap, HardHat } from "./work-hats";

export const PEOPLE: DrawingsOf<"people"> = {
  "people/graduate": inset(Graduate),
  "people/top-bun": inset(TopBun),
  "people/beanie": inset(Beanie),
  "people/afro": inset(Afro),
  "people/headscarf": inset(Headscarf),
  "people/flat-cap": inset(FlatCap),
  "people/mohawk": inset(Mohawk),
  "people/braids": inset(Braids),
  "people/hard-hat": inset(HardHat),
  "people/headphones": inset(Headphones),
  "people/turban": inset(Turban),
  "people/ball-cap": inset(BallCap),
  "people/silver-curls": inset(SilverCurls),
  "people/chef": inset(Chef),
  "people/hood": inset(Hood),
  "people/beret": inset(Beret),
};
