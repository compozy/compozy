/** Animals: 16 heads, each with its own silhouette. No fox: it is the mark of another product. */
import type { CharacterDefinition } from "../../contract";
import { inset } from "../people/inset";
import { Bear, Deer, Hedgehog, Owl, Parrot } from "./forest";
import { Cat, Dog, Elephant, Lion, Rabbit, Sheep } from "./land";
import { Axolotl, Frog, Narwhal, Octopus, Penguin } from "./water";

/** Values of the color step of the chooser. */
const AMBER = "#e8b04a";
const BROWN = "#b58e5f";

export const ANIMALS: readonly CharacterDefinition[] = [
  {
    id: "animals/cat",
    name: "Cat",
    color: "#8d93a8",
    /** An amber cat looks like a fox at 16 px. */
    avoidColors: [AMBER],
    Drawing: inset(Cat),
  },
  { id: "animals/owl", name: "Owl", color: "#a9764a", Drawing: inset(Owl) },
  { id: "animals/frog", name: "Frog", color: "#6cbf5a", Drawing: inset(Frog) },
  { id: "animals/axolotl", name: "Axolotl", color: "#f29bb4", Drawing: inset(Axolotl) },
  { id: "animals/bear", name: "Bear", color: "#b5784a", Drawing: inset(Bear) },
  { id: "animals/penguin", name: "Penguin", color: "#5377b8", Drawing: inset(Penguin) },
  { id: "animals/rabbit", name: "Rabbit", color: "#e3d6cb", Drawing: inset(Rabbit) },
  { id: "animals/octopus", name: "Octopus", color: "#e8705c", Drawing: inset(Octopus) },
  { id: "animals/elephant", name: "Elephant", color: "#8fa9c4", Drawing: inset(Elephant) },
  { id: "animals/deer", name: "Deer", color: "#cf8a4f", Drawing: inset(Deer) },
  {
    id: "animals/sheep",
    name: "Sheep",
    color: "#efe8dc",
    avoidColors: [BROWN],
    Drawing: inset(Sheep),
  },
  { id: "animals/dog", name: "Dog", color: "#d9a35c", Drawing: inset(Dog) },
  { id: "animals/lion", name: "Lion", color: "#eeb04a", Drawing: inset(Lion) },
  { id: "animals/hedgehog", name: "Hedgehog", color: "#8f6b58", Drawing: inset(Hedgehog) },
  { id: "animals/parrot", name: "Parrot", color: "#35b08c", Drawing: inset(Parrot) },
  { id: "animals/narwhal", name: "Narwhal", color: "#7aa7e6", Drawing: inset(Narwhal) },
];
