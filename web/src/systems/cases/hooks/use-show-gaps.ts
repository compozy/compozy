/** Takes the reader from "Unknown" to the record that is missing (US-003 EC-3). */
import { useEffect, useRef, type RefObject } from "react";

import type { CaseViewId } from "../lib/case-search";
import { findRow } from "../lib/selectors";
import type { CaseViewModel } from "./use-case-view";

const show = (region: HTMLElement | null) =>
  region?.querySelector("[data-gaps]")?.scrollIntoView({ block: "start" });

export function useShowGaps(
  model: CaseViewModel,
  view: CaseViewId,
  onView: (view: CaseViewId) => void,
  body: RefObject<HTMLDivElement | null>
) {
  /** What the path shows once it is drawn: an attempt, or the list of missing records. */
  const pending = useRef<{ attemptId?: string } | null>(null);
  useEffect(() => {
    const target = pending.current;
    if (!target || view !== "path") return;
    pending.current = null;
    if (target.attemptId) model.reveal(target.attemptId);
    else show(body.current);
  }, [view, body, model]);
  return () => {
    const { data } = model;
    // A gap before a shown attempt sits with that attempt. All events can filter that attempt out.
    const before = data.gaps.find(gap => findRow(data, gap.between?.[1]))?.between?.[1];
    if (before && view !== "events") model.reveal(before);
    else if (view === "path") show(body.current);
    else {
      pending.current = { attemptId: before };
      onView("path");
    }
  };
}
