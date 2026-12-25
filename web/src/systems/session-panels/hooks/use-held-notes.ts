import { useState } from "react";

import type { TeamMessage } from "../lib/team-run/conversation-types";

const NO_NOTES: readonly TeamMessage[] = [];

/**
 * The notes of the last answer. A new note changes the reference of the row, so the row keeps its
 * notes until the next answer is here.
 */
export function useHeldNotes(content: readonly TeamMessage[] | undefined): readonly TeamMessage[] {
  const [held, setHeld] = useState(content ?? NO_NOTES);
  const last = content?.at(-1)?.number;
  if (content && (content.length !== held.length || last !== held.at(-1)?.number)) {
    setHeld(content);
    return content;
  }
  return held;
}
