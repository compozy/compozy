import { useState } from "react";

/**
 * Hovered/focused point. `cur` keeps the last shown index after the pointer leaves, so the
 * tooltip fades out in place.
 */
export function useActiveIndex(empty: boolean, count: number) {
  const [hover, setHover] = useState<number | null>(null);
  const [shownIndex, setShownIndex] = useState(0);
  const active = empty ? null : hover;
  if (active !== null && active !== shownIndex) setShownIndex(active);
  const cur = Math.min(shownIndex, Math.max(0, count - 1));
  return { active, cur, setHover };
}
