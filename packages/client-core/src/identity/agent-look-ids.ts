import { BODY_IDS, CHARACTER_IDS } from "./agent-look-ids.gen";

/**
 * The IDs that a saved look can name. `scripts/sync-agent-looks.mjs` writes the lists from the
 * catalog in `packages/ui/src/agent-looks`, which this package cannot import.
 *
 * The heads that are reserved for normal sessions are not here: an agent cannot save them.
 */
export type AgentCharacterFamily = "robots" | "monsters" | "animals" | "people" | "gadgets";
export type AgentCharacterId = `${AgentCharacterFamily}/${string}`;

export type AgentBodyGroup = "outfits" | "rides" | "odd";
export type AgentBodyId = `${AgentBodyGroup}/${string}`;

export const AGENT_CHARACTER_IDS: ReadonlySet<AgentCharacterId> = new Set(CHARACTER_IDS);
export const AGENT_BODY_IDS: ReadonlySet<AgentBodyId> = new Set(BODY_IDS);

export function isAgentCharacterId(value: unknown): value is AgentCharacterId {
  return (AGENT_CHARACTER_IDS as ReadonlySet<unknown>).has(value);
}

export function isAgentBodyId(value: unknown): value is AgentBodyId {
  return (AGENT_BODY_IDS as ReadonlySet<unknown>).has(value);
}
