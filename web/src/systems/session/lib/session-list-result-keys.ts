import type { KeyboardEvent } from "react";

import { sessionListResults } from "./session-list-stops";

export interface SessionListResultKeys {
  /** The list has a text. Without one the arrow keys and Escape keep their usual meaning. */
  searching: boolean;
  /** A bulk selection is open: Escape closes it first. */
  selecting: boolean;
  field: HTMLInputElement | null;
  clear: () => void;
}

/**
 * The keys on a result of the list's search. The arrows go through the sessions and on into the
 * messages, the first result goes back to the field, and Escape empties it.
 */
export function onSessionListResultKey(
  event: KeyboardEvent<HTMLElement>,
  { searching, selecting, field, clear }: SessionListResultKeys
) {
  if (!searching || event.defaultPrevented) return;
  if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
  // A menu of a row sends its keys here through React, but it is not in the list.
  const focused = event.target;
  if (!(focused instanceof HTMLElement) || !event.currentTarget.contains(focused)) return;
  const results = sessionListResults(event.currentTarget);
  const at = results.findIndex(result => result.contains(focused));
  if (at < 0) return;
  if (event.key === "Escape") {
    if (selecting) return;
    event.preventDefault();
    event.stopPropagation();
    clear();
    field?.focus();
    return;
  }
  if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
  event.preventDefault();
  const next = event.key === "ArrowDown" ? (results[at + 1] ?? null) : (results[at - 1] ?? field);
  next?.focus();
}
