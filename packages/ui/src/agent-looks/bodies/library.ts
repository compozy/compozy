/** All bodies of the library, and the body that a name gives. */
import type { BodyDefinition, BodyId } from "./contract";
import { ODD } from "./odd";
import { OUTFITS } from "./outfits";
import { RIDES } from "./rides";

export const BODIES: readonly BodyDefinition[] = [...OUTFITS, ...RIDES, ...ODD];
const BY_ID = new Map(BODIES.map(body => [body.id, body]));

export function bodyOf(id: BodyId): BodyDefinition {
  const body = BY_ID.get(id);
  if (!body) throw new Error(`No body ${id}`);
  return body;
}

/** The body of an agent that never chose one. The same name always gives the same body. */
export function bodyForName(name: string): BodyDefinition {
  let sum = 0;
  for (const letter of name) sum = (sum * 31 + (letter.codePointAt(0) ?? 0)) % 9973;
  return BODIES[sum % BODIES.length] as BodyDefinition;
}
