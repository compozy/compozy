import { useEffect, useEffectEvent, type RefObject } from "react";

import { watchShownRows } from "../lib/shown-rows";

/** Tells which rows of a chart are on the screen, and each change after that. */
export function useShownRows(
  ref: RefObject<HTMLElement | null>,
  onShown: (rows: readonly string[] | null) => void
): void {
  const report = useEffectEvent(onShown);
  useEffect(() => {
    const root = ref.current;
    return root ? watchShownRows(root, rows => report(rows)) : undefined;
  }, [ref]);
}
