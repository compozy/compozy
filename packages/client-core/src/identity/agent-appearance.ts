export type AgentAvatarState =
  | "working"
  | "needs-you"
  | "failed"
  | "paused"
  | "idle"
  | "starting"
  | "unknown";

/**
 * Whether a symbol sits on its tinted plate (`plate`, the default when absent) or stands alone
 * with the color as its ink (`none`).
 */
export type AgentAvatarBackground = "plate" | "none";

export type AgentAvatarAppearance =
  | { avatar: "generated"; seed: string; generation?: number; color?: string }
  | { avatar: "icon"; icon: string; color?: string; background?: AgentAvatarBackground }
  | { avatar: "emoji"; emoji: string; color?: string; background?: AgentAvatarBackground };

/** The stored or resolved identity block of an agent; open on the wire, closed here. */
export interface AgentAppearance {
  version: number;
  avatar: "generated" | "icon" | "emoji";
  seed?: string;
  generation?: number;
  icon?: string;
  emoji?: string;
  color?: string;
  /** An icon or emoji on its tinted plate (`plate`, the default) or standing alone (`none`). */
  background?: AgentAvatarBackground;
}

const AVATAR_KINDS: ReadonlySet<unknown> = new Set(["generated", "icon", "emoji"]);

function optional<T extends "string" | "number">(value: unknown, type: T) {
  return (typeof value === type ? value : undefined) as
    | (T extends "string" ? string : number)
    | undefined;
}

/** Reads the open `resolved_appearance` object of the wire. Anything else means no appearance. */
export function parseAgentAppearance(value: unknown): AgentAppearance | null {
  if (typeof value !== "object" || value === null) return null;
  const wire = value as Record<string, unknown>;
  if (!AVATAR_KINDS.has(wire.avatar)) return null;
  return {
    version: optional(wire.version, "number") ?? 1,
    avatar: wire.avatar as AgentAppearance["avatar"],
    seed: optional(wire.seed, "string"),
    generation: optional(wire.generation, "number"),
    icon: optional(wire.icon, "string"),
    emoji: optional(wire.emoji, "string"),
    color: optional(wire.color, "string"),
    background: wire.background === "none" ? "none" : undefined,
  };
}

/** The Blobatar expression that a generated face wears in each state. */
export const AGENT_AVATAR_EXPRESSION = {
  working: "thinking",
  "needs-you": "surprised",
  failed: "sad",
  paused: "sleepy",
  idle: "idle",
  starting: "idle",
  unknown: "idle",
} as const satisfies Record<AgentAvatarState, string>;

/** What the daemon resolves for an agent that saved no appearance. */
const DERIVED_APPEARANCE_COLOR = "#7c5cff";

/** The ink of an icon or emoji that saved no color. */
export const FALLBACK_SYMBOL_COLOR = DERIVED_APPEARANCE_COLOR;

/** Share of the box a symbol fills on its plate; alone, it grows by `BARE_SYMBOL_GROWTH`. */
export const ICON_SCALE = 0.56;
export const EMOJI_SCALE = 0.6;
export const BARE_SYMBOL_GROWTH = 1.4;

/** The body sits inside the Blobatar 100-unit frame, so a face is drawn past its box to fill it. */
export const BODY_FILL = 1.34;

const GENERAL_AGENT_NAME = "general";

/**
 * The bootstrap General agent's default face, `defaultAppearance` in `internal/config`; keep them
 * in step. A row draws it before the catalog answers, so no generated face flashes first.
 */
const GENERAL_AGENT_APPEARANCE: AgentAppearance = {
  version: 1,
  avatar: "icon",
  icon: "sparkles",
  color: "#8a8f98",
  background: "none",
};

/** The saved identity of an agent, or the default one that its name owns. */
export function defaultedAgentAppearance(
  appearance: AgentAppearance | null | undefined,
  name: string
): AgentAppearance | undefined {
  return appearance ?? (name === GENERAL_AGENT_NAME ? GENERAL_AGENT_APPEARANCE : undefined);
}

/**
 * The wire block as an avatar reads it. An agent that saved no appearance resolves to the
 * daemon's one fallback color; dropping it lets the seed pick the hue, so unsaved agents differ.
 */
export function agentAvatarAppearance(
  appearance: AgentAppearance | null | undefined,
  name: string
): AgentAvatarAppearance {
  const color = appearance?.color;
  // Only `none` changes the mark; any other value keeps the plate.
  const background = appearance?.background === "none" ? { background: "none" as const } : {};
  if (appearance?.avatar === "icon" && appearance.icon) {
    return { avatar: "icon", icon: appearance.icon, color, ...background };
  }
  if (appearance?.avatar === "emoji" && appearance.emoji) {
    return { avatar: "emoji", emoji: appearance.emoji, color, ...background };
  }
  const seed = appearance?.seed || name;
  const derived = seed === name && color === DERIVED_APPEARANCE_COLOR;
  return {
    avatar: "generated",
    seed,
    generation: appearance?.generation,
    ...(color && !derived ? { color } : {}),
  };
}

/** `AgentDef.Label` in `internal/config` for an agent with no display name; keep them in step. */
export function humanizeAgentSlug(slug: string): string {
  return slug
    .split(/[-_.\s]+/u)
    .filter(Boolean)
    .map(word => {
      const [first = "", ...rest] = Array.from(word);
      return first.toUpperCase() + rest.join("");
    })
    .join(" ");
}
