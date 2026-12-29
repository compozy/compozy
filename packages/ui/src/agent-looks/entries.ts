/** The data of the characters: IDs, own colors and families. It loads without the drawings. */
import { CHARACTER_CATALOG, type CharacterEntry } from "./catalog";
import type { AvatarFamily } from "./contract";

/** The order is the order of the chooser. Reserved heads are not here. */
export const CHARACTER_ENTRIES: Readonly<Record<AvatarFamily, readonly CharacterEntry[]>> =
  CHARACTER_CATALOG;

const BY_ID: ReadonlyMap<string, CharacterEntry> = new Map(
  Object.values(CHARACTER_ENTRIES)
    .flat()
    .map(entry => [entry.id, entry])
);

/** `undefined` for a character that this version does not have, and for a reserved head. */
export function characterEntryOf(id: string): CharacterEntry | undefined {
  return BY_ID.get(id);
}
