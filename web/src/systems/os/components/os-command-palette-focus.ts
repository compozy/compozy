import type { KeyboardEvent } from "react";

/** Restores keyboard entry on the visible stacked frame after a pop unmounts the child. */
export function focusActivePaletteFrame(frame: HTMLElement | null): void {
  const input = frame?.querySelector<HTMLElement>("[data-slot='command-input']");
  input?.focus();
}

/**
 * The palette takes ⏎ for the selected row from anywhere inside it. A button keeps its own ⏎ with
 * this handler.
 */
export function keepEnterKey(event: KeyboardEvent<HTMLElement>): void {
  if (event.key === "Enter") event.stopPropagation();
}

/**
 * The keys of a grid view while its field has the focus: ↓ goes to the tiles and ⏎ opens the
 * selected one. ← and → stay with the text. Returns `true` when the key is handled, so a grid
 * without a tile handles none.
 */
export function handleGridFieldKey(
  event: KeyboardEvent<HTMLInputElement>,
  frame: HTMLElement | null
): boolean {
  if (event.nativeEvent.isComposing) return false;
  const grid = frame?.querySelector<HTMLElement>("[role='grid']");
  if (!grid) return false;
  if (event.key === "ArrowDown") {
    event.preventDefault();
    grid.focus();
    return true;
  }
  if (event.key !== "Enter") return false;
  event.preventDefault();
  grid.querySelector<HTMLElement>("[role='gridcell'][aria-selected='true'] button")?.click();
  return true;
}
