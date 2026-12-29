/**
 * The head of a character for a surface that the app shows at start. The drawings of all
 * characters are large, so they have their own chunk. It loads when the first character shows.
 */
import { useSyncExternalStore } from "react";

import { CHARACTER_ENTRIES, characterEntryOf } from "./entries";
import type { CharacterHead, CharacterHeadProps } from "./library/character-head";

let drawn: typeof CharacterHead | null = null;
let loading = false;
const listeners = new Set<() => void>();

async function load() {
  if (drawn || loading) return;
  loading = true;
  try {
    drawn = (await import("./library/character-head")).CharacterHead;
    for (const listener of listeners) listener();
  } catch {
    // The plain head stays, and the next head that shows tries again.
  } finally {
    loading = false;
  }
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  void load();
  return () => {
    listeners.delete(listener);
  };
}

const drawnHead = () => drawn;
const noHead = () => null;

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

/** After the drawings load, each head draws in its first render. */
export function LazyCharacterHead(props: CharacterHeadProps) {
  const Head = useSyncExternalStore(subscribe, drawnHead, noHead);
  return Head ? <Head {...props} /> : <PlainHead {...props} />;
}
