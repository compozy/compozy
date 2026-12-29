/** All characters, and the way to find one. */
import type { AvatarFamily, CharacterDefinition } from "../contract";
import { ANIMALS } from "./animals";
import { GADGETS } from "./gadgets";
import { MONSTERS } from "./monsters";
import { PEOPLE } from "./people";
import { ROBOTS } from "./robots";

/** The order is the order of the chooser. */
export const CHARACTERS: Readonly<Record<AvatarFamily, readonly CharacterDefinition[]>> = {
  robots: ROBOTS,
  monsters: MONSTERS,
  animals: ANIMALS,
  people: PEOPLE,
  gadgets: GADGETS,
};

/** `undefined` for a character that this version does not have. */
export function characterOf(id: string): CharacterDefinition | undefined {
  return Object.values(CHARACTERS)
    .flat()
    .find(character => character.id === id);
}
