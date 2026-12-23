/** What the case screen remembers while its window stays open: open groups and the selection. */
import { useState } from "react";

import { earlierPeriodOf, findRow, pathStops, periodSteps, unlinkedSteps } from "../lib/selectors";
import type { Case } from "../types";

export const UNLINKED = "unlinked";
export const periodGroup = (index: number) => `period-${index}`;

export interface CaseViewModel {
  data: Case;
  openGroups: ReadonlySet<string>;
  toggleGroup: (groupId: string) => void;
  /** "On the way": every group opens, so nothing behind the path stays hidden. */
  openAllGroups: () => void;
  /** An attempt id. The address owns it, so Back and a shared link restore it. */
  selectedId: string | null;
  select: (attemptId: string | null) => void;
  /** Opens the group that holds an attempt and selects it. */
  reveal: (attemptId: string) => void;
  /** How many times the reader asked where an attempt is. The same attempt counts again. */
  reveals: number;
}

function groupIds(data: Case): string[] {
  return [
    ...pathStops(data).flatMap(stop => (stop.total > 0 ? [stop.step.id] : [])),
    ...(unlinkedSteps(data).length > 0 ? [UNLINKED] : []),
    ...(data.periods ?? []).flatMap(period =>
      periodSteps(data, period.index).length > 0 ? [periodGroup(period.index)] : []
    ),
  ];
}

/** The group that shows an attempt, or `null` when the path shows it. */
export function groupOf(data: Case, attemptId: string): string | null {
  const row = findRow(data, attemptId);
  if (!row) return null;
  const { step } = row;
  if (step.on_main_path) return step.chosen_attempt_id === attemptId ? null : step.id;
  if (step.attached_to) return step.attached_to;
  const period = earlierPeriodOf(data, step);
  return period === undefined ? UNLINKED : periodGroup(period);
}

export function useCaseView(
  data: Case,
  selectedId: string | null,
  onSelect: (attemptId: string | null) => void
): CaseViewModel {
  // A refetch replaces `data`; the open groups are ids, so they survive it (US-006 EC-3).
  const [openGroups, setOpenGroups] = useState<ReadonlySet<string>>(() => {
    const group = selectedId ? groupOf(data, selectedId) : null;
    return new Set(group ? [group] : []);
  });
  const [reveals, setReveals] = useState(0);
  const openGroupOf = (attemptId: string) => {
    const group = groupOf(data, attemptId);
    if (group) setOpenGroups(previous => new Set([...previous, group]));
  };
  return {
    data,
    openGroups,
    toggleGroup: groupId =>
      setOpenGroups(previous => {
        const next = new Set(previous);
        if (!next.delete(groupId)) next.add(groupId);
        return next;
      }),
    openAllGroups: () => setOpenGroups(new Set(groupIds(data))),
    selectedId,
    select: onSelect,
    reveal: attemptId => {
      openGroupOf(attemptId);
      onSelect(attemptId);
      setReveals(count => count + 1);
    },
    reveals,
  };
}
