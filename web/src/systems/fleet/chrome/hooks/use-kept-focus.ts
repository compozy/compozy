import { type RefObject, useRef, useLayoutEffect, type FocusEvent } from "react";

/**
 * Resume, an answer and another session remove the button that has the focus. The panel then takes
 * the focus itself, so Escape still closes it and Tab goes on from here.
 */
export function useKeptFocus(ref: RefObject<HTMLElement | null>) {
  const held = useRef(false);
  useLayoutEffect(() => {
    const lost = document.activeElement === null || document.activeElement === document.body;
    if (held.current && lost) ref.current?.focus({ preventScroll: true });
  });
  return {
    onFocus: () => {
      held.current = true;
    },
    onBlur: (event: FocusEvent<HTMLElement>) => {
      held.current = event.currentTarget.contains(event.relatedTarget);
    },
  };
}
