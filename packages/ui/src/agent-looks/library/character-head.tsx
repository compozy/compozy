/** The drawing of a library character in its color, for one size. */
import type { CSSProperties } from "react";
import type { CharacterLook, HeadMood } from "../contract";
import "./avatar.css";
import { CHARACTERS, characterOf } from "./characters";
import { darkPageInk, tonesOf } from "./tones";

const SMALL_BELOW = 24;

/** `page`: a list or a panel. `map`: the colored places, where the outline is dark in each theme. */
export type HeadGround = "page" | "map";

export interface CharacterHeadProps {
  look: CharacterLook;
  mood?: HeadMood;
  size: number;
  ground?: HeadGround;
}

export function CharacterHead({ look, mood = "awake", size, ground = "page" }: CharacterHeadProps) {
  const { Drawing, color: own } = characterOf(look.character) ?? CHARACTERS.robots[0]!;
  const color = look.color ?? own;
  const tones = tonesOf(color);
  const inks = {
    "--avatar-ink-dark": tones.ink,
    "--avatar-ink-light": darkPageInk(color),
  } as CSSProperties;
  return (
    <svg
      aria-hidden="true"
      className="avatar-character block shrink-0"
      data-ground={ground}
      data-mood={mood}
      height={size}
      style={inks}
      viewBox="0 0 120 120"
      width={size}
    >
      <Drawing
        mood={mood}
        small={size < SMALL_BELOW}
        tones={{ ...tones, ink: "var(--avatar-ink)" }}
      />
    </svg>
  );
}
