import type { FleetSession } from "../contract";
import { ownerIdOf, seatId } from "../layout/ids";
import { hitSelector } from "../stage/focus-target";

/** Marks the content of a question card with its session. */
export const questionMark = (sessionId: string) => ({ "data-question": sessionId });

/**
 * Gives the focus from a card that goes away to the character under it. Without this the keyboard
 * would start again at the top of the page.
 */
export function returnCardFocus(map: HTMLElement | null, sessionId: string): void {
  const card = document.activeElement?.closest<HTMLElement>("[data-question]");
  if (!map || !card || !map.contains(card) || card.dataset.question !== sessionId) return;
  const seat = card.closest<HTMLElement>("[data-seat]")?.dataset.seat;
  if (!seat) return;
  map.querySelector<HTMLElement>(hitSelector(seat))?.focus({ preventScroll: true });
}

/**
 * The element that takes the focus when the owner leaves a session: its character, or the map when
 * the character is not drawn.
 */
export function mapFocusTarget(
  map: HTMLElement | null,
  session: FleetSession | undefined
): HTMLElement | null {
  const seat = session && map?.querySelector<HTMLElement>(hitSelector(seatId(ownerIdOf(session))));
  return seat ?? map?.querySelector<HTMLElement>(".fv-stage") ?? null;
}
