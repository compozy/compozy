/** People: 16 heads with different hair, hats, ages and skin. The color never changes the skin. */
import type { CharacterDefinition } from "../../contract";
import { Afro, Braids, Headphones, Mohawk, SilverCurls, TopBun } from "./hair";
import { Beanie, Beret, Graduate, Headscarf, Hood, Turban } from "./hats";
import { inset } from "./inset";
import { BallCap, Chef, FlatCap, HardHat } from "./work-hats";

/** A value of the color step of the chooser. It is too near to some skin and hair. */
const BROWN = "#b58e5f";

export const PEOPLE: readonly CharacterDefinition[] = [
  { id: "people/graduate", name: "Graduate", color: "#4d63c9", Drawing: inset(Graduate) },
  {
    id: "people/top-bun",
    name: "Top bun",
    color: "#e0607e",
    avoidColors: [BROWN],
    Drawing: inset(TopBun),
  },
  { id: "people/beanie", name: "Beanie", color: "#4f9fd8", Drawing: inset(Beanie) },
  { id: "people/afro", name: "Afro", color: "#f2b632", Drawing: inset(Afro) },
  {
    id: "people/headscarf",
    name: "Headscarf",
    color: "#3fa796",
    avoidColors: [BROWN],
    Drawing: inset(Headscarf),
  },
  { id: "people/flat-cap", name: "Flat cap", color: "#8c9a5b", Drawing: inset(FlatCap) },
  { id: "people/mohawk", name: "Mohawk", color: "#e0559c", Drawing: inset(Mohawk) },
  { id: "people/braids", name: "Braids", color: "#ef6a4c", Drawing: inset(Braids) },
  {
    id: "people/hard-hat",
    name: "Hard hat",
    color: "#f5a524",
    avoidColors: [BROWN],
    Drawing: inset(HardHat),
  },
  { id: "people/headphones", name: "Headphones", color: "#5cc08a", Drawing: inset(Headphones) },
  { id: "people/turban", name: "Turban", color: "#6c7fe0", Drawing: inset(Turban) },
  { id: "people/ball-cap", name: "Ball cap", color: "#d9493f", Drawing: inset(BallCap) },
  {
    id: "people/silver-curls",
    name: "Silver curls",
    color: "#a86bd1",
    Drawing: inset(SilverCurls),
  },
  { id: "people/chef", name: "Chef", color: "#ece7dc", Drawing: inset(Chef) },
  { id: "people/hood", name: "Rain hood", color: "#f4c534", Drawing: inset(Hood) },
  { id: "people/beret", name: "Beret", color: "#c8435a", Drawing: inset(Beret) },
];
