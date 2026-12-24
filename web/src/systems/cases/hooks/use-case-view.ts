/** What the case screen remembers while its window stays open: open groups and the selection. */
import { useState } from "react";

import { pickedStepIds } from "../lib/case-graph";
import { agentLanes } from "../lib/case-lanes";
import { earlierPeriodOf, findRow, pathStops, periodSteps, unlinkedSteps } from "../lib/selectors";
import type { Case } from "../types";
import type { AttemptPaging } from "./use-case-attempts";
import { useCaseMemory } from "./use-case-memory";

export const UNLINKED = "unlinked";
export const periodGroup = (index: number) => `period-${index}`;

export interface CaseViewModel {
  data: Case;
  openGroups: ReadonlySet<string>;
  toggleGroup: (groupId: string) => void;
  /** "On the way": every group opens, so nothing behind the path stays hidden. */
  openAllGroups: () => void;
  closeAllGroups: () => void;
  paging: AttemptPaging;
  /** An attempt id. The address owns it, so Back and a shared link restore it. */
  selectedId: string | null;
  select: (attemptId: string | null) => void;
  /** Opens the group that holds an attempt and selects it. */
  reveal: (attemptId: string) => void;
  /** How many times the reader asked where an attempt is. The same attempt counts again. */
  reveals: number;
  /** The agent or connection that the graph view selected. It survives a change of view. */
  graphPick: string | null;
  pickGraph: (id: string | null) => void;
  /** The steps of that selection, which the other views mark. */
  pickedSteps: ReadonlySet<string>;
}

function groupIds(data: Case): string[] {
  return [
    ...pathStops(data).flatMap(stop => (stop.total > 0 ? [stop.step.id] : [])),
    ...agentLanes(data).flatMap(lane => (lane.total > 1 ? [lane.group] : [])),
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
  onSelect: (attemptId: string | null) => void,
  paging: AttemptPaging
): CaseViewModel {
  const { memory } = useCaseMemory();
  const selectedGroup = selectedId ? groupOf(data, selectedId) : null;
  // A refetch replaces `data`; the open groups are ids, so they survive it (US-006 EC-3).
  const [openGroups, setOpenGroups] = useState<ReadonlySet<string>>(() => {
    if (memory.groups === "expanded") return new Set(groupIds(data));
    return new Set(selectedGroup ? [selectedGroup] : []);
  });
  // The group of a selection opens once: from the address, another view or a late read.
  const [revealed, setRevealed] = useState(selectedGroup ? selectedId : null);
  if (selectedGroup && revealed !== selectedId) {
    setRevealed(selectedId);
    setOpenGroups(previous => new Set([...previous, selectedGroup]));
  }
  const [reveals, setReveals] = useState(0);
  const [storedPick, setGraphPick] = useState<string | null>(null);
  // A later read may no longer have the picked agent or connection.
  const graphPick =
    [...data.graph.nodes, ...data.graph.edges].find(item => item.id === storedPick)?.id ?? null;
  const pickedSteps = pickedStepIds(data, graphPick);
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
    closeAllGroups: () => setOpenGroups(new Set()),
    paging,
    selectedId,
    select: attemptId => {
      const row = findRow(data, attemptId);
      // An attempt outside the picked agent or connection replaces that selection.
      if (row && !pickedSteps.has(row.step.id)) setGraphPick(null);
      onSelect(attemptId);
    },
    graphPick,
    pickedSteps,
    pickGraph: id => {
      setGraphPick(id);
      const steps = pickedStepIds(data, id);
      const groups: string[] = [];
      for (const step of data.steps) {
        if (!steps.has(step.id)) continue;
        for (const item of step.attempts) {
          const group = groupOf(data, item.id);
          if (group) groups.push(group);
        }
      }
      setOpenGroups(previous => new Set([...previous, ...groups]));
    },
    reveal: attemptId => {
      openGroupOf(attemptId);
      onSelect(attemptId);
      setReveals(count => count + 1);
    },
    reveals,
  };
}
