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
  const pending = useRef(false);
  useEffect(() => {
    if (!pending.current || view !== "path") return;
    pending.current = false;
    show(body.current);
  }, [view, body]);
  return () => {
    const { data } = model;
    // A gap before a shown attempt sits with that attempt, in every view.
    const before = data.gaps.find(gap => findRow(data, gap.between?.[1]))?.between?.[1];
    if (before) model.reveal(before);
    else if (view === "path") show(body.current);
    else {
      pending.current = true;
      onView("path");
    }
  };
}
