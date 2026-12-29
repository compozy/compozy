/** The bodies of the catalog with their drawings, and the body that a name gives. */
import { BODY_CATALOG, bodyIdForName, type BodyEntry, type CatalogBodyId } from "../catalog";
import type { BodyArt, BodyDefinition } from "./contract";
import { ODD } from "./odd";
import { OUTFITS } from "./outfits";
import { RIDES } from "./rides";

const ART: Readonly<Record<CatalogBodyId, BodyArt>> = { ...OUTFITS, ...RIDES, ...ODD };

type DrawnEntry = BodyEntry & { id: CatalogBodyId };

const ENTRIES: readonly DrawnEntry[] = [
  ...BODY_CATALOG.outfits,
  ...BODY_CATALOG.rides,
  ...BODY_CATALOG.odd,
];

/** The order is the order of the chooser. */
export const BODIES: readonly BodyDefinition[] = ENTRIES.map(entry => ({
  ...entry,
  ...ART[entry.id],
}));

const BY_ID: ReadonlyMap<string, BodyDefinition> = new Map(BODIES.map(body => [body.id, body]));

/** A computer with a newer version can send a body that is not here. It gets another one. */
export function bodyOf(id: string): BodyDefinition {
  return BY_ID.get(id) ?? bodyForName(id);
}

/** The body of an agent that never chose one. The same name always gives the same body. */
export function bodyForName(name: string): BodyDefinition {
  return BY_ID.get(bodyIdForName(name))!;
}
