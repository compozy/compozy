/**
 * The rules of the agent look: which head a new agent gets, what a pick keeps, and when a look
 * changed. A look is one appearance, and its head and its body never change each other. Nothing
 * here draws, and nothing here loads the drawings: the app shell has this module.
 */
import {
  AGENT_BODY_IDS,
  type AgentAvatarAppearance,
  type AgentBodyAppearance,
} from "@compozy/client-core/identity";
import {
  CHARACTER_ENTRIES,
  characterEntryOf,
  type AvatarFamily,
  type CharacterEntry,
  type CharacterId,
  type CharacterLook,
} from "@compozy/ui/agent-looks";

import type { AgentAppearancePayload, AgentPayload } from "../types";
import { agentAppearanceFromPayload } from "./agent-appearance";
import { agentIdentityOf, type AgentIdentitySource } from "./agent-identity";

export type LookStyle = AvatarFamily | "blobs" | "symbol";
export type BlobLook = Extract<AgentAvatarAppearance, { avatar: "generated" }>;
export type SymbolLook = Extract<AgentAvatarAppearance, { avatar: "icon" | "emoji" }>;

const FAMILIES = ["robots", "monsters", "animals", "people", "gadgets"] as const;
export const STYLES: readonly LookStyle[] = [...FAMILIES, "blobs", "symbol"];

/** The blobs that one page shows. */
export const BLOB_PAGE = 16;
const FIRST_SYMBOL: SymbolLook = { avatar: "icon", icon: "compass", color: "#2aa8a8" };
const SYMBOL_FACES: readonly SymbolLook[] = [
  FIRST_SYMBOL,
  { avatar: "emoji", emoji: "🌵", color: "#4cb782" },
  { avatar: "icon", icon: "rocket", color: "#c26ad6" },
  { avatar: "emoji", emoji: "🚀", color: "#4ea7fc" },
];
const BLOB_FACES = ["orchestrator", "triage", "general", "reviewer"] as const;
const FACES = 4;
/** The first body of a new agent shows that a body is more than a suit. */
const NOT_FIRST_BODY = "outfits/astronaut";

const isFamily = (style: LookStyle): style is AvatarFamily =>
  (FAMILIES as readonly string[]).includes(style);

const everyCharacter = (): readonly CharacterEntry[] =>
  FAMILIES.flatMap(family => CHARACTER_ENTRIES[family]);

/** The other agents of the profile, as the chooser marks them. */
export type LooksInUse = readonly {
  name: string;
  label: string;
  appearance: AgentAvatarAppearance;
}[];

export const NO_LOOKS: LooksInUse = [];

/** `except` is the agent that the chooser changes. */
export function looksInUseOf(
  agents: readonly AgentIdentitySource[] | null | undefined,
  except?: string
): LooksInUse {
  if (!agents) return NO_LOOKS;
  return agents.flatMap(agent => (agent.name === except ? [] : [agentIdentityOf(agent)]));
}

/** The agents that wear this character. */
export function usersOf(character: string, inUse: LooksInUse): readonly string[] {
  return inUse.flatMap(({ appearance, label }) =>
    appearance.avatar === "character" && appearance.character === character ? [label] : []
  );
}

export function headOnly(appearance: AgentAvatarAppearance): AgentAvatarAppearance {
  const { body: _body, ...head } = appearance;
  return head;
}

/** `undefined` takes the body away: only an always-on agent has one. */
export function withBody(
  appearance: AgentAvatarAppearance,
  body: AgentBodyAppearance | undefined
): AgentAvatarAppearance {
  const head = headOnly(appearance);
  return body ? { ...head, body } : head;
}

/** Another head on the body that the agent has. */
export function withHead(
  appearance: AgentAvatarAppearance,
  head: AgentAvatarAppearance
): AgentAvatarAppearance {
  return withBody(head, appearance.body);
}

/** The body in another color. Without one, it wears its own. */
export function bodyIn(id: AgentBodyAppearance["id"], color: string | undefined) {
  return color === undefined ? { id } : { id, color };
}

const colorKey = (color: string | undefined) => color?.toLowerCase() ?? "";

function headKey(look: AgentAvatarAppearance): readonly (string | number)[] {
  const color = colorKey(look.color);
  switch (look.avatar) {
    case "character":
      return [look.avatar, look.character, color];
    case "generated":
      return [look.avatar, look.seed, look.generation ?? 1, color];
    case "icon":
      return [look.avatar, look.icon, color, look.background ?? "plate"];
    case "emoji":
      return [look.avatar, look.emoji, color, look.background ?? "plate"];
  }
}

/** One text per head, so two equal heads have the same one. */
export const headKeyOf = (look: AgentAvatarAppearance) => JSON.stringify(headKey(look));

export function sameHead(left: AgentAvatarAppearance, right: AgentAvatarAppearance): boolean {
  return headKeyOf(left) === headKeyOf(right);
}

function sameBody(
  left: AgentBodyAppearance | undefined,
  right: AgentBodyAppearance | undefined
): boolean {
  return left?.id === right?.id && colorKey(left?.color) === colorKey(right?.color);
}

export function sameAppearance(left: AgentAvatarAppearance, right: AgentAvatarAppearance): boolean {
  return sameHead(left, right) && sameBody(left.body, right.body);
}

/**
 * What a save of an agent that exists sends for its new look. A part that did not change goes back
 * as CompozyOS gave it, so a new body does not recolor an old face and a new head does not fix a
 * body that comes from the name. The body can also be one that only a newer version knows.
 */
export function appearanceToSave(
  agent: Pick<AgentPayload, "name" | "kind" | "appearance" | "resolved_appearance">,
  next: AgentAvatarAppearance
): AgentAvatarAppearance {
  const shown = agentAppearanceFromPayload(agent.resolved_appearance, agent.name);
  const resolved = agent.resolved_appearance as unknown as AgentAppearancePayload;
  const stored = agent.appearance as AgentAppearancePayload | null | undefined;
  const { version: _version, body: resolvedBody, ...resolvedHead } = resolved;
  const head = sameHead(next, shown) ? (resolvedHead as AgentAvatarAppearance) : next;
  if (agent.kind !== "always_on") return withBody(head, undefined);
  if (!sameBody(next.body, shown.body)) return withBody(head, next.body);
  return withBody(head, stored?.body ? resolvedBody : undefined);
}

export function styleOf(look: AgentAvatarAppearance): LookStyle {
  if (look.avatar === "character") return look.character.split("/")[0] as AvatarFamily;
  return look.avatar === "generated" ? "blobs" : "symbol";
}

export const familyOf = (look: CharacterLook): readonly CharacterEntry[] =>
  CHARACTER_ENTRIES[styleOf(look) as AvatarFamily];

const wear = (character: CharacterId): CharacterLook => ({ avatar: "character", character });

export function blobOf(seed: string, color: string | undefined): BlobLook {
  return { avatar: "generated", seed, generation: 1, ...(color ? { color } : {}) };
}

/** Some faces of a style, for its cell. */
export function facesOf(style: LookStyle): readonly AgentAvatarAppearance[] {
  if (style === "symbol") return SYMBOL_FACES;
  if (style === "blobs") return BLOB_FACES.map(seed => blobOf(seed, undefined));
  return CHARACTER_ENTRIES[style].slice(0, FACES).map(one => wear(one.id));
}

/** Page 0 starts with the blob that the agent has. */
export function blobSeeds(name: string, page: number, own: BlobLook | null): readonly string[] {
  const seeds = Array.from(
    { length: BLOB_PAGE },
    (_, at) => `${name}-${page * BLOB_PAGE + at + 1}`
  );
  if (page > 0 || !own) return seeds;
  return [own.seed, ...seeds.filter(seed => seed !== own.seed)].slice(0, BLOB_PAGE);
}

/** Whether a fixed part of the character has almost this color. */
export function avoids(character: CharacterEntry | undefined, color: string): boolean {
  return character?.avoidColors?.some(one => colorKey(one) === colorKey(color)) ?? false;
}

/** The new character keeps the color, unless the color makes it unclear. */
function keepColor(id: CharacterId, color: string | undefined): CharacterLook {
  return color === undefined || avoids(characterEntryOf(id), color)
    ? wear(id)
    : { ...wear(id), color };
}

export function withCharacter(look: AgentAvatarAppearance, id: CharacterId): CharacterLook {
  return keepColor(id, look.avatar === "character" ? look.color : undefined);
}

/** `undefined` gives the drawing its own color. A symbol always has one. */
export function withColor(
  look: AgentAvatarAppearance,
  color: string | undefined
): AgentAvatarAppearance {
  if (color !== undefined) return { ...look, color };
  if (look.avatar === "icon" || look.avatar === "emoji") return look;
  const { color: _color, ...own } = look;
  return own;
}

/** The first pick in another style. It keeps the place in the grid and the color. */
export function firstOf(
  style: LookStyle,
  from: AgentAvatarAppearance,
  name: string
): AgentAvatarAppearance {
  if (style === "symbol") return FIRST_SYMBOL;
  const color = from.avatar === "character" || from.avatar === "generated" ? from.color : undefined;
  if (!isFamily(style)) return blobOf(`${name}-1`, color);
  const place =
    from.avatar === "character" ? familyOf(from).findIndex(one => one.id === from.character) : 0;
  const family = CHARACTER_ENTRIES[style];
  const next = family[Math.min(Math.max(place, 0), family.length - 1)];
  return next ? keepColor(next.id, color) : from;
}

/** The characters that the fewest agents wear: the free ones, while there are any. */
function leastUsed(
  characters: readonly CharacterEntry[],
  inUse: LooksInUse
): readonly CharacterEntry[] {
  const uses = characters.map(one => usersOf(one.id, inUse).length);
  const fewest = Math.min(...uses);
  return characters.filter((_, at) => uses[at] === fewest);
}

/** `chance` is from 0 up to 1. */
function pickAt<Item>(items: readonly Item[], chance: number): Item | undefined {
  return items[Math.min(Math.floor(chance * items.length), items.length - 1)];
}

/**
 * The head of a new agent. `chance` picks a character, and the first of the least used ones from
 * there is the head. So the head stays when the other agents arrive after the screen opens, unless
 * one of them has it.
 */
export function startingHead(chance: number, inUse: LooksInUse): AgentAvatarAppearance {
  const all = everyCharacter();
  const start = Math.min(Math.floor(chance * all.length), all.length - 1);
  const [first] = leastUsed([...all.slice(start), ...all.slice(0, start)], inUse);
  return first ? wear(first.id) : blobOf("new-agent", undefined);
}

/** The body of a new always-on agent. */
export function startingBody(chance: number): AgentBodyAppearance | undefined {
  const id = pickAt(
    [...AGENT_BODY_IDS].filter(one => one !== NOT_FIRST_BODY),
    chance
  );
  return id ? { id } : undefined;
}

/** Another head that few agents wear and, for an always-on agent, another body. */
export function randomAppearance(
  from: AgentAvatarAppearance,
  inUse: LooksInUse,
  alwaysOn: boolean
): AgentAvatarAppearance {
  const others = everyCharacter().filter(
    one => from.avatar !== "character" || one.id !== from.character
  );
  const head = pickAt(leastUsed(others, inUse), Math.random());
  const body = pickAt(
    [...AGENT_BODY_IDS].filter(one => one !== from.body?.id),
    Math.random()
  );
  return withBody(head ? wear(head.id) : from, alwaysOn && body ? { id: body } : undefined);
}
