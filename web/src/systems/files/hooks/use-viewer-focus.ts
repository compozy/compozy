import type { FocusEvent } from "react";
import { useEffect, useRef } from "react";

/** How long the menu that closed a tab may keep focus before the viewer stops waiting for it. */
const MENU_WAIT_MS = 16;
const MENU_WAIT_LIMIT = 30;

/**
 * Keeps focus in the viewer when the focused element goes away with its file or its tab, so the
 * explorer's shortcuts still work. Focus that moved to another place is never taken back.
 */
export function useViewerFocus(view: string) {
  const frame = useRef<HTMLDivElement>(null);
  const held = useRef(false);

  useEffect(() => {
    if (!held.current) return;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let waits = 0;
    const handOff = () => {
      const holder = document.activeElement;
      if (holder?.closest('[role="menu"]') && waits < MENU_WAIT_LIMIT) {
        waits += 1;
        timer = setTimeout(handOff, MENU_WAIT_MS);
        return;
      }
      if (holder === null || holder === document.body) {
        frame.current?.focus({ preventScroll: true });
      }
    };
    handOff();
    return () => clearTimeout(timer);
  }, [view]);

  const focusProps = {
    // React also reports the focus of a menu, which stands outside the frame in the page.
    onFocus: (event: FocusEvent<HTMLElement>) => {
      if (event.currentTarget.contains(event.target)) held.current = true;
    },
    onBlur: (event: FocusEvent<HTMLElement>) => {
      const { currentTarget, target, relatedTarget: next } = event;
      if (!currentTarget.contains(target)) return;
      // A menu of the viewer and an inactive window both give the focus back.
      held.current =
        next instanceof Element
          ? currentTarget.contains(next) || next.closest('[role="menu"]') !== null
          : !document.hasFocus();
    },
  };
  return { frame, focusProps };
}
