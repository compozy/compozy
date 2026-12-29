/** The characters of the catalog with their drawings, and the way to find one. */
import { CHARACTER_CATALOG, type CatalogCharacterId, type CharacterEntry } from "../catalog";
import type { AvatarFamily, CharacterDefinition, CharacterDrawing } from "../contract";
import { ANIMALS } from "./animals";
import { GADGETS } from "./gadgets";
import { MONSTERS } from "./monsters";
import { PEOPLE } from "./people";
import { ROBOTS } from "./robots";

const DRAWINGS: Readonly<Record<CatalogCharacterId, CharacterDrawing>> = {
  ...ROBOTS,
  ...MONSTERS,
  ...ANIMALS,
  ...PEOPLE,
  ...GADGETS,
};

type DrawnEntry = CharacterEntry & { id: CatalogCharacterId };

const drawn = (entries: readonly DrawnEntry[]): readonly CharacterDefinition[] =>
  entries.map(entry => ({ ...entry, Drawing: DRAWINGS[entry.id] }));

/** The order is the order of the chooser. Reserved heads are not here. */
export const CHARACTERS: Readonly<Record<AvatarFamily, readonly CharacterDefinition[]>> = {
  robots: drawn(CHARACTER_CATALOG.robots),
  monsters: drawn(CHARACTER_CATALOG.monsters),
  animals: drawn(CHARACTER_CATALOG.animals),
  people: drawn(CHARACTER_CATALOG.people),
  gadgets: drawn(CHARACTER_CATALOG.gadgets),
};

const BY_ID: ReadonlyMap<string, CharacterDefinition> = new Map(
  Object.values(CHARACTERS)
    .flat()
    .map(character => [character.id, character])
);

/** `undefined` for a character that this version does not have, and for a reserved head. */
export function characterOf(id: string): CharacterDefinition | undefined {
  return BY_ID.get(id);
}
