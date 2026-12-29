/** Marks the content of a question card with its session. */
export const questionMark = (sessionId: string) => ({ "data-question": sessionId });

/**
 * Gives the focus from a card that goes away to the character under it. Without this the keyboard
 * would start again at the top of the page.
 */
export function returnCardFocus(map: HTMLElement | null, sessionId: string): void {
  const card = document.activeElement?.closest<HTMLElement>("[data-question]");
  if (!map || !card || !map.contains(card) || card.dataset.question !== sessionId) return;
  const seatId = card.closest<HTMLElement>("[data-seat]")?.dataset.seat;
  if (!seatId) return;
  map
    .querySelector<HTMLElement>(`.fv-hit[data-seat=${JSON.stringify(seatId)}]`)
    ?.focus({ preventScroll: true });
}
