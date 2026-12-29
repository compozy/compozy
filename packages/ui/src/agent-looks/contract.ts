/** The types of the agent heads. */
import type { AgentAvatarAppearance, AgentAvatarState } from "@compozy/client-core/identity";
import type { ReactNode } from "react";

import type { CatalogCharacterId, CharacterEntry } from "./catalog";

export type AvatarFamily = "robots" | "monsters" | "people" | "animals" | "gadgets";
export type CharacterId = `${AvatarFamily}/${string}`;

/** A drawn character of the library. Without a color, it wears its own. */
export interface CharacterLook {
  avatar: "character";
  character: CharacterId;
  /** `#rrggbb`, as in the other looks. The tones come from it. */
  color?: string;
}

/** The looks that agents have now, and the new one. A saved look never changes. */
export type AgentLook = AgentAvatarAppearance | CharacterLook;

/** `awake` is also the face of idle, starting and unknown. */
export type HeadMood = "awake" | "working" | "asks" | "problem" | "asleep";

export const MOOD_OF_STATE: Readonly<Record<AgentAvatarState, HeadMood>> = {
  working: "working",
  "needs-you": "asks",
  failed: "problem",
  paused: "asleep",
  idle: "awake",
  starting: "awake",
  unknown: "awake",
};

export interface CharacterTones {
  base: string;
  light: string;
  dark: string;
  ink: string;
}

export interface CharacterDrawingProps {
  tones: CharacterTones;
  mood: HeadMood;
  /** Below 24 px: fewer parts, larger eyes, thicker lines. */
  small: boolean;
}

/** A character draws SVG children for a box of 120 x 120. Its ink stays inside 4..116. */
export type CharacterDrawing = (props: CharacterDrawingProps) => ReactNode;

/** One drawing for each character of a family in the catalog. */
export type DrawingsOf<Family extends AvatarFamily> = Readonly<
  Record<Extract<CatalogCharacterId, `${Family}/${string}`>, CharacterDrawing>
>;

/** An entry of the catalog with its drawing. `characterName` gives its name on the screen. */
export interface CharacterDefinition extends CharacterEntry {
  Drawing: CharacterDrawing;
}
