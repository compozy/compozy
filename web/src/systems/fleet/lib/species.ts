/** The drawn character of a provider. */
import type { Species } from "../contract";

const SPECIES: ReadonlyMap<string, Species> = new Map([
  ["claude", "robot"],
  ["codex", "monster"],
  ["gemini", "worker"],
]);

/** Every other provider sends a visitor. */
export function speciesOf(provider: string): Species {
  return SPECIES.get(provider) ?? "visitor";
}
