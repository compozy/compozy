import { useEffect, useLayoutEffect, type RefObject } from "react";

const STOPS = "a[href], button, input, [tabindex='0']";

/** Puts the selected message a third down, with the one before it in view. */
export function useSessionSearchPreviewScroll(
  boxRef: RefObject<HTMLElement | null>,
  /** The messages on screen. A new list is a new position. */
  messages: readonly unknown[],
  active: string | null
): void {
  useLayoutEffect(() => {
    const box = boxRef.current;
    if (box === null || messages.length === 0) return;
    const row =
      active === null ? null : box.querySelector<HTMLElement>(`[data-message-id="${active}"]`);
    box.scrollTop = row === null ? box.scrollHeight : row.offsetTop - box.clientHeight / 3;
  }, [active, boxRef, messages]);
}

/**
 * Keeps the links and the buttons of the messages out of the tab order. The preview follows the
 * field, so `Tab` goes from the field to the filters and not through a conversation.
 */
export function useOutOfTabOrder(boxRef: RefObject<HTMLElement | null>): void {
  useEffect(() => {
    const box = boxRef.current;
    if (box === null) return undefined;
    const leave = () => {
      for (const stop of box.querySelectorAll<HTMLElement>(STOPS)) stop.tabIndex = -1;
    };
    leave();
    const observer = new MutationObserver(leave);
    observer.observe(box, { childList: true, subtree: true });
    return () => observer.disconnect();
  }, [boxRef]);
}
