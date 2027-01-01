import type { TerminalViewHandle } from "@compozy/ui";
import { useEffect, useEffectEvent, useRef, type RefObject } from "react";

/** True when no control holds the focus: it is on the page, or on a frame around `element`. */
function keyboardIsFree(element: HTMLElement): boolean {
  const active = element.ownerDocument.activeElement;
  return active === null || (active !== element && active.contains(element));
}

/**
 * Gives one control the keyboard when its window has the focus and nothing else holds it.
 *
 * `quiet` leaves the focus ring out. A screen that fills its window needs no ring to say where the
 * keyboard is, until the person moves there with the keyboard.
 */
export function useWindowAutofocus<T extends HTMLElement>(
  focused: boolean,
  { quiet = false }: { quiet?: boolean } = {}
): RefObject<T | null> {
  const ref = useRef<T | null>(null);
  useEffect(() => {
    if (focused && ref.current && keyboardIsFree(ref.current)) {
      ref.current.focus({ preventScroll: true, ...(quiet ? { focusVisible: false } : {}) });
    }
  }, [focused, quiet]);
  return ref;
}

/**
 * Puts the keyboard in the grid when its window has the focus and nothing else holds it.
 *
 * A new window gives the focus to its own root. The grid takes it from there, so a person can
 * type at once. A field that already has the focus keeps it.
 */
export function useTerminalAutofocus(
  handleRef: RefObject<TerminalViewHandle | null>,
  focused: boolean,
  ended: boolean
): { paneRef: RefObject<HTMLDivElement | null>; claimFocus: () => void } {
  const paneRef = useRef<HTMLDivElement | null>(null);

  function claimFocus() {
    const pane = paneRef.current;
    if (!focused || !pane || !keyboardIsFree(pane)) return;
    // The emulator refuses the focus while it takes no input. Its container still answers Enter.
    if (ended) {
      pane
        .querySelector<HTMLElement>('[data-slot="terminal-view"]')
        ?.focus({ preventScroll: true });
    } else handleRef.current?.focus();
  }
  const claim = useEffectEvent(claimFocus);
  useEffect(() => {
    // react-doctor-disable-next-line react-doctor/no-pass-data-to-parent -- This only moves the DOM focus into the emulator. No data goes to a parent.
    if (focused) claim();
  }, [focused, ended]);

  return { paneRef, claimFocus };
}
