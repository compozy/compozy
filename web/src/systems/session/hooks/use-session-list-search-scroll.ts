import { useLayoutEffect, useRef, type RefObject } from "react";

import type { SessionListShelf } from "../lib/session-list-shelf";

const SCROLLER = "[data-session-list-scroll]";

/**
 * Keeps the list's place through a search: the results start at the top, and the list without a
 * text returns to where it was. The returned function records that place, and runs when the first
 * text arrives. Another shelf is another list, so a place never moves to it.
 */
export function useSessionListSearchScroll(
  contentRef: RefObject<HTMLElement | null>,
  { searching, shelf }: { searching: boolean; shelf: SessionListShelf }
): () => void {
  const place = useRef<{ top: number; shelf: SessionListShelf } | null>(null);
  useLayoutEffect(() => {
    if (searching || place.current === null) return;
    const saved = place.current;
    place.current = null;
    const scroller = contentRef.current?.querySelector<HTMLElement>(SCROLLER);
    if (scroller && saved.shelf === shelf) scroller.scrollTop = saved.top;
  }, [contentRef, searching, shelf]);
  return () => {
    const scroller = contentRef.current?.querySelector<HTMLElement>(SCROLLER);
    if (!scroller) return;
    if (place.current === null) place.current = { top: scroller.scrollTop, shelf };
    scroller.scrollTop = 0;
  };
}
