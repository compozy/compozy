import { useState } from "react";

import type { CaseView } from "./case-header";
import { BATCH_CASE } from "./fixtures/batch";
import { HANDOFF_CASE } from "./fixtures/handoff";
import type { Case } from "./model";
import { pathStops } from "./selectors";

/** The six states that every direction renders from the same two fixtures. */
export type DirectionState =
  | "handoff"
  | "handoff-open"
  | "handoff-all"
  | "batch"
  | "batch-open"
  | "batch-all";

export interface CaseViewModel {
  data: Case;
  view: CaseView;
  setView: (view: CaseView) => void;
  openGroups: ReadonlySet<string>;
  toggleGroup: (stepId: string) => void;
  openAllGroups: () => void;
  selectedId: string | null;
  select: (attemptId: string | null) => void;
  /** Opens the group that holds an attempt and selects it. */
  reveal: (attemptId: string) => void;
}

function groupIds(data: Case): string[] {
  return pathStops(data).flatMap(stop => (stop.group.length > 0 ? [stop.step.id] : []));
}

export function useCaseView(state: string): CaseViewModel {
  const data = state.startsWith("batch") ? BATCH_CASE : HANDOFF_CASE;
  const [view, setView] = useState<CaseView>(state.endsWith("-all") ? "all" : "path");
  const [openGroups, setOpenGroups] = useState<ReadonlySet<string>>(
    () => new Set(state.endsWith("-open") ? groupIds(data) : [])
  );
  const [selectedId, select] = useState<string | null>(null);
  const openAllGroups = () => {
    setView("path");
    setOpenGroups(new Set(groupIds(data)));
  };
  return {
    data,
    view,
    setView,
    openGroups,
    toggleGroup: stepId =>
      setOpenGroups(previous => {
        const next = new Set(previous);
        if (!next.delete(stepId)) next.add(stepId);
        return next;
      }),
    openAllGroups,
    selectedId,
    select,
    reveal: attemptId => {
      openAllGroups();
      select(attemptId);
    },
  };
}
