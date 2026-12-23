import { useEffect, useRef } from "react";

import type { GroupRow } from "../lib/selectors";

/** A pager that leaves gives its focus to the first attempt it brought. */
export function usePagerFocus(rows: readonly GroupRow[], paged: boolean) {
  const region = useRef<HTMLDivElement>(null);
  const before = useRef<ReadonlySet<string> | null>(null);
  useEffect(() => {
    const known = before.current;
    if (!known) return;
    const first = rows.find(row => !known.has(row.attempt.id));
    if (!first) return;
    before.current = null;
    if (paged) return;
    region.current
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
