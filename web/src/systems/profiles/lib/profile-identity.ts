import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/profiles";

import type { SymbolIconOption, SymbolSwatch, SymbolValue } from "@compozy/ui";

import type { ProfilePayload } from "../types";

// Vite imports the asset URLs here. An SVG use element fetches only the selected group.
const sprites = import.meta.glob<string>("../assets/lucide/*.svg", {
  eager: true,
  query: "?url&no-inline",
  import: "default",
});

export function profileSpriteUrl(name: string): string {
  return sprites[`../assets/lucide/lucide-${name[0]}.svg`] ?? "";
}

/** Emojibase JSON from the local picker mirror (works offline). */
export const PROFILE_EMOJIBASE_URL = "/assets/emojibase";

/**
 * The full Lucide catalog with search keywords, loaded lazily so no icon data
 * rides the app bundle. The daemon validates stored slugs against the same
 * lucide-static release (internal/config/lucide_icons.gen.txt).
 */
export async function loadProfileIconCatalog(): Promise<SymbolIconOption[]> {
  // Hand-typed so tsc never infers the 1.8k-entry JSON literal.
  const { default: tags } = (await import("lucide-static/tags.json")) as unknown as {
    default: Record<string, readonly string[]>;
  };
  return Object.entries(tags).map(([name, keywords]) => ({
    name,
    label: name.replace(/-/g, " "),
    keywords: keywords.join(" "),
  }));
}

/**
 * Suggested colors, deliberately clear of the signal hexes so an identity can
 * never be mistaken for a status. A typed value may still land on one — that is
 * the operator's data, and the picker accepts it.
 */
const PROFILE_COLORS = {
  Gray: { value: "#8a8f98", message: m.profiles_gray },
  Blue: { value: "#4ea7fc", message: m.profiles_blue },
  Teal: { value: "#2aa8a8", message: m.profiles_teal },
  Green: { value: "#4cb782", message: m.profiles_green },
  Violet: { value: "#c26ad6", message: m.profiles_violet },
  Pink: { value: "#e56aa2", message: m.profiles_pink },
  Amber: { value: "#e8b04a", message: m.profiles_amber },
  Brown: { value: "#b58e5f", message: m.profiles_brown },
} as const;

// Prototypes use palette names. The app resolves the display names for the active locale.
export const PROFILE_IDENTITY_SWATCHES: SymbolSwatch[] = Object.entries(PROFILE_COLORS).map(
  ([label, { value }]) => ({ label, value })
);

export function profileIdentitySwatches(locale: Locale): SymbolSwatch[] {
  return Object.values(PROFILE_COLORS).map(({ value, message }) => ({
    value,
    label: message({}, { locale }),
  }));
}

const STARTER_ICONS = [
  "compass",
  "rocket",
  "leaf",
  "sparkles",
  "target",
  "flame",
  "gem",
  "anchor",
] as const;

/**
 * A profile is never born blank (US-001.AC-3): creation pre-picks a distinct
 * pairing so it is recognisable from its first second. The pick rotates off the
 * count of profiles that already exist, so two profiles made back to back do not
 * look alike.
 */
export function starterIdentity(existingCount: number): { color: string; icon: string } {
  const index = Math.max(0, existingCount);
  const swatch = PROFILE_IDENTITY_SWATCHES[index % PROFILE_IDENTITY_SWATCHES.length];
  return {
    color: swatch.value,
    icon: STARTER_ICONS[index % STARTER_ICONS.length],
  };
}

/** The symbol a stored profile renders, normalized for the picker. */
export function symbolOf(profile: Pick<ProfilePayload, "icon" | "emoji">): SymbolValue {
  const emoji = profile.emoji?.trim();
  if (emoji) return { kind: "emoji", value: emoji };
  const icon = profile.icon?.trim();
  return { kind: "icon", value: icon && icon !== "" ? icon : "user-round" };
}

/** Turns a picked symbol back into the mutually exclusive wire fields. */
export function symbolPatch(symbol: SymbolValue): { icon?: string; emoji?: string } {
  return symbol.kind === "emoji" ? { emoji: symbol.value } : { icon: symbol.value };
}
