import { useEffect, useRef, type RefObject } from "react";

import type { GroupRow } from "../lib/selectors";

/** A pager that leaves gives its focus to the first attempt it brought. */
export function usePagerFocus(
  rows: readonly GroupRow[],
  paged: boolean,
  /** Where the new rows are, when they are not beside the pager. */
  within?: RefObject<HTMLElement | null>
) {
  const region = useRef<HTMLDivElement>(null);
  const before = useRef<ReadonlySet<string> | null>(null);
  useEffect(() => {
    const known = before.current;
    if (!known) return;
    const first = rows.find(row => !known.has(row.attempt.id));
    if (!first) return;
    before.current = null;
    if (paged) return;
    (within ?? region).current
      ?.querySelector<HTMLElement>(`[data-nav="${CSS.escape(first.attempt.id)}"]`)
      ?.focus();
  });
  return {
    region,
    remember: () => {
      before.current = new Set(rows.map(row => row.attempt.id));
    },
  };
}
