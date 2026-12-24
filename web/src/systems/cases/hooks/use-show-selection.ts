import { useEffect, useRef } from "react";

import type { CaseViewId } from "../lib/case-search";

/** Brings the selection into sight, also when its view draws it after a read. */
export function useShowSelection(view: CaseViewId, selectedId: string | null, reveals: number) {
  const body = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const region = body.current;
    if (!selectedId || !region) return;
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
