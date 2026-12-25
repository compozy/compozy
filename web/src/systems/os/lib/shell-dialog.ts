/**
 * The open dialogs and sheets of the kit. A caller can replace the `data-slot` of a dialog, so the
 * frame identifies it. Desktops Overview is not in the list: the desktop chords act on the content
 * that it shows.
 */
const OPEN_DIALOG_SELECTOR =
  '[data-frame][data-open]:not([data-slot="desktops-overview"]), [data-slot="sheet-content"][data-open]';

function openDialogs(): HTMLElement[] {
  return Array.from(document.querySelectorAll<HTMLElement>(OPEN_DIALOG_SELECTOR));
}

/** An open dialog owns Escape, also a dialog inside an OS window. */
export function hasOpenDialog(): boolean {
  return openDialogs().length > 0;
}

/**
 * The top dialog that covers the complete shell. A dialog inside an OS window is not a shell
 * dialog, because the desktop around that window stays usable.
 */
export function openShellDialog(): HTMLElement | null {
  const dialogs = openDialogs().filter(dialog => dialog.closest("[data-window-id]") === null);
  return dialogs.at(-1) ?? null;
}
