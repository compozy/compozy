/** Animals: 16 heads, each with its own silhouette. No fox: it is the mark of another product. */
import type { DrawingsOf } from "../../contract";
import { inset } from "../people/inset";
import { Bear, Deer, Hedgehog, Owl, Parrot } from "./forest";
import { Cat, Dog, Elephant, Lion, Rabbit, Sheep } from "./land";
import { Axolotl, Frog, Narwhal, Octopus, Penguin } from "./water";

export const ANIMALS: DrawingsOf<"animals"> = {
  "animals/cat": inset(Cat),
  "animals/owl": inset(Owl),
  "animals/frog": inset(Frog),
  "animals/axolotl": inset(Axolotl),
  "animals/bear": inset(Bear),
  "animals/penguin": inset(Penguin),
  "animals/rabbit": inset(Rabbit),
  "animals/octopus": inset(Octopus),
  "animals/elephant": inset(Elephant),
  "animals/deer": inset(Deer),
  "animals/sheep": inset(Sheep),
  "animals/dog": inset(Dog),
  "animals/lion": inset(Lion),
  "animals/hedgehog": inset(Hedgehog),
  "animals/parrot": inset(Parrot),
  "animals/narwhal": inset(Narwhal),
};
