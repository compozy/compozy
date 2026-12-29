/**
 * The head of a character for a surface that the app shows at start. The drawings of all
 * characters are large, so they have their own chunk. It loads when the first character shows.
 */
import { lazy, Suspense } from "react";

import { CHARACTER_ENTRIES, characterEntryOf } from "./entries";
import type { CharacterHeadProps } from "./library/character-head";

/** The shape of a head in the color of the character. It has the box of the drawing. */
function PlainHead({ look, mood = "awake", size }: CharacterHeadProps) {
  const entry = characterEntryOf(look.character) ?? CHARACTER_ENTRIES.robots[0];
  return (
    <svg
      aria-hidden="true"
      className="block shrink-0"
      data-mood={mood}
      data-slot="agent-head-plain"
      height={size}
      viewBox="0 0 120 120"
      width={size}
    >
      <circle cx="60" cy="62" fill={look.color ?? entry?.color} r="44" />
    </svg>
  );
}

const DrawnHead = lazy(async () => {
  try {
    return { default: (await import("./library/character-head")).CharacterHead };
  } catch {
    // A list must stay usable without its drawings.
    return { default: PlainHead };
  }
});

/** After the drawings load, each head draws in its first render. */
export function LazyCharacterHead(props: CharacterHeadProps) {
  return (
    <Suspense fallback={<PlainHead {...props} />}>
      <DrawnHead {...props} />
    </Suspense>
  );
}
