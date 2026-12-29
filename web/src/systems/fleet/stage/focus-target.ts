/** Finds the button of a character, which has the keyboard focus for its seat. */
export const hitSelector = (seatId: string) => `.fv-hit[data-seat=${JSON.stringify(seatId)}]`;

/** The seat that an element belongs to: the button of a character, or its question card. */
export function seatIdOf(target: Element): string | null {
  return target.closest<HTMLElement>(".fv-hit, .fv-bubble")?.dataset.seat ?? null;
}
