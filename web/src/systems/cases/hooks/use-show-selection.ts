import { useEffect, useRef } from "react";

import type { CaseViewId } from "../lib/case-search";

/** Brings the selection into sight, also when its view draws it after a read. */
export function useShowSelection(
  view: CaseViewId,
  selectedId: string | null,
  reveals: number,
  /** The case came back with its scroll, so the first selection stays where the reader left it. */
  restored: boolean
) {
  const body = useRef<HTMLDivElement>(null);
  const skip = useRef(restored ? `${view}/${selectedId}/${reveals}` : null);
  useEffect(() => {
    const region = body.current;
    if (!selectedId) {
      skip.current = null;
      return;
    }
    if (!region || skip.current === `${view}/${selectedId}/${reveals}`) return;
    skip.current = null;
    const show = () => {
      const target = region.querySelector(`[data-attempt="${CSS.escape(selectedId)}"]`);
      target?.scrollIntoView({ block: "nearest" });
      return target !== null;
    };
    if (show()) return;
    const late = new MutationObserver(() => {
      if (show()) late.disconnect();
    });
    late.observe(region, { childList: true, subtree: true });
    return () => late.disconnect();
  }, [view, selectedId, reveals]);
  return body;
}
