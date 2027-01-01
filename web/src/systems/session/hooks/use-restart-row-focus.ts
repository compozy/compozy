import { type RefObject, useEffect, useRef } from "react";

/**
 * Keeps the place of a keyboard user. The Continue button goes away after it works, and the row
 * then takes the focus that the button had.
 */
export function useRestartRowFocus(hasAction: boolean): {
  rowRef: RefObject<HTMLDivElement | null>;
  onAction: () => void;
} {
  const rowRef = useRef<HTMLDivElement>(null);
  const acted = useRef(false);

  useEffect(() => {
    if (hasAction || !acted.current) return;
    acted.current = false;
    if (document.activeElement === document.body) rowRef.current?.focus({ preventScroll: true });
  }, [hasAction]);

  return {
    rowRef,
    onAction: () => {
      acted.current = true;
    },
  };
}
