/** The rules of the chooser: styles, places, colors and the random look. Nothing here renders. */
import type { AgentAvatarAppearance } from "@compozy/client-core/identity";

import { PROFILE_IDENTITY_SWATCHES } from "@/systems/profiles/lib/profile-identity";

import { BODIES, bodyOf } from "../bodies/library";
import type { BodyGroup, BodyDefinition, BodyLook } from "../bodies/contract";
import type { AgentLook, AvatarFamily, CharacterDefinition, CharacterLook } from "../contract";
import { CHARACTERS, characterOf } from "../library/characters";

export type LookStyle = AvatarFamily | "blobs" | "symbol";
export type BlobLook = Extract<AgentAvatarAppearance, { avatar: "generated" }>;
export type SymbolLook = Extract<AgentAvatarAppearance, { avatar: "icon" | "emoji" }>;

export const FAMILIES = ["robots", "monsters", "animals", "people", "gadgets"] as const;
export const STYLES: readonly LookStyle[] = [...FAMILIES, "blobs", "symbol"];

export const STYLE_NAME: Readonly<Record<LookStyle, string>> = {
  robots: "Robots",
  monsters: "Monsters",
  animals: "Animals",
  people: "People",
  gadgets: "Gadgets",
  blobs: "Blobs",
  symbol: "Icon or emoji",
};

/** The blobs that one page shows. */
export const BLOB_PAGE = 16;
export const SWATCHES = PROFILE_IDENTITY_SWATCHES;
const FIRST_SYMBOL: SymbolLook = { avatar: "icon", icon: "compass", color: "#2aa8a8" };

const SYMBOL_FACES: readonly SymbolLook[] = [
  FIRST_SYMBOL,
  { avatar: "emoji", emoji: "🌵", color: "#4cb782" },
  { avatar: "icon", icon: "rocket", color: "#c26ad6" },
  { avatar: "emoji", emoji: "🚀", color: "#4ea7fc" },
];
const BLOB_FACES = ["orchestrator", "triage", "general", "reviewer"] as const;
const FACES = 4;

const isFamily = (style: LookStyle): style is AvatarFamily =>
  (FAMILIES as readonly string[]).includes(style);

export function styleOf(look: AgentLook): LookStyle {
  if (look.avatar === "character") return look.character.split("/")[0] as AvatarFamily;
  return look.avatar === "generated" ? "blobs" : "symbol";
}

/** Some faces of a style, for its cell. */
export function facesOf(style: LookStyle): readonly AgentLook[] {
  if (style === "symbol") return SYMBOL_FACES;
  if (style === "blobs") return BLOB_FACES.map(seed => ({ avatar: "generated", seed }));
  return CHARACTERS[style].slice(0, FACES).map(lookOf);
}

export const lookOf = (character: CharacterDefinition): CharacterLook => ({
  avatar: "character",
  character: character.id,
});

/** Page 0 starts with the blob that the agent has. */
export function blobsOf(name: string, page: number, own: BlobLook | null): readonly string[] {
  const seeds = Array.from(
    { length: BLOB_PAGE },
    (_, at) => `${name}-${page * BLOB_PAGE + at + 1}`
  );
  if (page > 0 || !own) return seeds;
  return [own.seed, ...seeds.filter(seed => seed !== own.seed)].slice(0, BLOB_PAGE);
}

export function avoids(character: CharacterDefinition | undefined, color: string): boolean {
  return character?.avoidColors?.some(one => one.toLowerCase() === color.toLowerCase()) ?? false;
}

/** The new character keeps the color, unless the color makes it unclear. */
function keepColor(id: CharacterLook["character"], color: string | undefined): CharacterLook {
  const next: CharacterLook = { avatar: "character", character: id };
  return color === undefined || avoids(characterOf(id), color) ? next : { ...next, color };
}

export function withCharacter(look: AgentLook, id: CharacterLook["character"]): CharacterLook {
  return keepColor(id, look.avatar === "character" ? look.color : undefined);
}

export function withColor(look: AgentLook, color: string | undefined): AgentLook {
  if (look.avatar === "character") return { avatar: "character", character: look.character, color };
  if (look.avatar === "generated") return { avatar: "generated", seed: look.seed, color };
  return color === undefined ? look : { ...look, color };
}

/** A new style keeps the place in the grid and the color, as the first pick of the owner. */
export function firstOf(style: LookStyle, from: AgentLook, name: string): AgentLook {
  if (style === "symbol") return FIRST_SYMBOL;
  const color = from.avatar === "character" || from.avatar === "generated" ? from.color : undefined;
  if (!isFamily(style)) return { avatar: "generated", seed: `${name}-1`, color };
  const old = from.avatar === "character" ? placeOf(from) : 0;
  const family = CHARACTERS[style];
  const next = family[Math.min(old, family.length - 1)];
  return next ? keepColor(next.id, color) : from;
}

function placeOf(look: CharacterLook): number {
  const family = CHARACTERS[styleOf(look) as AvatarFamily];
  return Math.max(
    0,
    family.findIndex(one => one.id === look.character)
  );
}

export type LooksInUse = readonly { label: string; look: AgentLook }[];

/** The other agents that have this character. */
export function usersOf(id: string, inUse: LooksInUse): readonly string[] {
  return inUse.flatMap(({ look, label }) =>
    look.avatar === "character" && look.character === id ? [label] : []
  );
}

/** Any character that no other agent has. The result is never the character of now. */
export function randomLook(from: AgentLook | null, inUse: LooksInUse): CharacterLook {
  const now = from?.avatar === "character" ? from.character : null;
  const all = Object.values(CHARACTERS).flat();
  const others = all.filter(one => one.id !== now);
  const free = others.filter(one => usersOf(one.id, inUse).length === 0);
  const pool = [free, others, all].find(list => list.length > 0) ?? all;
  return lookOf(pool[Math.floor(Math.random() * pool.length)]!);
}

/** The words for a look: its name in the library, or the kind of mark. */
export function nameOf(look: AgentLook): string {
  if (look.avatar === "character") return characterOf(look.character)?.name ?? "Character";
  if (look.avatar === "generated") return "Blob";
  return look.avatar === "icon" ? "Icon" : "Emoji";
}

export const GROUPS = ["outfits", "rides", "odd"] as const satisfies readonly BodyGroup[];
export const GROUP_NAME: Readonly<Record<BodyGroup, string>> = {
  outfits: "Outfits",
  rides: "Rides",
  odd: "Odd",
};

export const groupOf = ({ body }: BodyLook): BodyGroup => body.split("/")[0] as BodyGroup;

export const bodiesOf = (group: BodyGroup): readonly BodyDefinition[] =>
  BODIES.filter(one => one.id.startsWith(`${group}/`));

export const bodyName = ({ body }: BodyLook): string => bodyOf(body).name;

/** Any body but the one of now, in its own color. */
export function randomBody(not: readonly BodyLook["body"][]): BodyLook {
  const pool = BODIES.filter(one => !not.includes(one.id));
  const from = pool.length > 0 ? pool : BODIES;
  return { body: from[Math.floor(Math.random() * from.length)]!.id };
}
