import { useEffect, useRef, type RefObject } from "react";

/**
 * Moves the focus to the heading when the first run shows another screen, because the control that
 * the person used is gone. The first screen takes no focus.
 */
export function useFirstRunFocus(screen: string | null): RefObject<HTMLHeadingElement | null> {
  const heading = useRef<HTMLHeadingElement>(null);
  const shown = useRef<string | null>(null);
  useEffect(() => {
    if (screen === null || shown.current === screen) return;
    const moved = shown.current !== null;
    shown.current = screen;
    if (moved) heading.current?.focus();
  }, [screen]);
  return heading;
}
