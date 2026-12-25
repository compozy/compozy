/** What the case screen remembers while its window stays open: open groups and the selection. */
import { useSelector, useStore } from "@xstate/store-react";
import { useEffect, useState } from "react";

import { pickedStepIds } from "../lib/case-graph";
import { agentLanes } from "../lib/case-lanes";
import { caseViewLogic } from "../lib/case-view-store";
import { nestGroup, parentOf } from "../lib/nesting";
import {
  allRows,
  earlierPeriodOf,
  findRow,
  pathStops,
  periodSteps,
  unlinkedSteps,
} from "../lib/selectors";
import { caseMemory, placeKey, placeOf } from "../lib/view-memory";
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
    ...allRows(data).flatMap(row => {
      const parent = parentOf(data, row.attempt.id);
      return parent ? [nestGroup(parent)] : [];
    }),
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

/** Every closed level between the path and an attempt: its group, then each parent of it there. */
function groupsOf(data: Case, attemptId: string): string[] {
  const group = groupOf(data, attemptId);
  if (!group) return [];
  const groups = [group];
  let parent = parentOf(data, attemptId);
  while (parent && groupOf(data, parent) === group && !groups.includes(nestGroup(parent))) {
    groups.push(nestGroup(parent));
    parent = parentOf(data, parent);
  }
  return groups;
}

/** Opens the groups of a new selection once, and keeps what is open for the way back to the case. */
function useKeptGroups(
  store: ReturnType<typeof useStore<typeof caseViewLogic>>,
  place: string,
  openGroups: ReadonlySet<string>,
  selectedId: string | null,
  opening: readonly string[] | null
) {
  useEffect(() => {
    if (opening && selectedId) {
      store.trigger.selectionShown({ attemptId: selectedId, groups: opening });
    }
  }, [store, opening, selectedId]);
  useEffect(() => {
    caseMemory.trigger.groupsKept({ place, groups: [...openGroups], selected: selectedId });
  }, [place, openGroups, selectedId]);
}

/** The groups that hold the attempts of these steps. */
function groupsOfSteps(data: Case, steps: ReadonlySet<string>): string[] {
  const groups: string[] = [];
  for (const step of data.steps) {
    if (!steps.has(step.id)) continue;
    for (const item of step.attempts) {
      const group = groupOf(data, item.id);
      if (group) groups.push(group);
    }
  }
  return groups;
}

export function useCaseView(
  data: Case,
  selectedId: string | null,
  onSelect: (attemptId: string | null) => void,
  paging: AttemptPaging
): CaseViewModel {
  const { window, memory } = useCaseMemory();
  const place = placeKey(window, data.id);
  const selected = selectedId ? groupsOf(data, selectedId) : [];
  // A refetch replaces `data`; the open groups are ids, so they survive it (US-006 EC-3).
  const [initial] = useState(() => {
    const kept = placeOf(place);
    const groups = kept.groups ?? (memory.groups === "expanded" ? groupIds(data) : []);
    // A selection that the reader already saw leaves its groups as the reader left them.
    const added = kept.selected === selectedId ? [] : selected;
    return {
      groups: [...groups, ...added],
      revealed:
        selectedId && selected.length > 0 ? { attemptId: selectedId, groups: selected } : null,
    };
  });
  const store = useStore(caseViewLogic, initial);
  const state = useSelector(store, snapshot => snapshot.context);
  // The groups of a selection open once: from the address, another view or a late read.
  const shown = new Set(state.revealed?.attemptId === selectedId ? state.revealed.groups : []);
  const added = selected.filter(group => !shown.has(group));
  const opening = added.length > 0 ? added : null;
  useKeptGroups(store, place, state.openGroups, selectedId, opening);
  // A later read may no longer have the picked agent or connection.
  const graphPick =
    [...data.graph.nodes, ...data.graph.edges].find(item => item.id === state.graphPick)?.id ??
    null;
  const pickedSteps = pickedStepIds(data, graphPick);
  // An attempt outside the picked agent or connection replaces that selection.
  const releasePick = (attemptId: string | null) => {
    const row = findRow(data, attemptId);
    if (row && !pickedSteps.has(row.step.id)) store.trigger.graphPicked({ id: null, groups: [] });
  };
  return {
    data,
    // The first paint of a new selection already shows its group.
    openGroups: opening ? new Set([...state.openGroups, ...opening]) : state.openGroups,
    toggleGroup: group => store.trigger.groupToggled({ group }),
    openAllGroups: () => store.trigger.groupsReplaced({ groups: groupIds(data) }),
    closeAllGroups: () => store.trigger.groupsReplaced({ groups: [] }),
    paging,
    selectedId,
    select: attemptId => {
      releasePick(attemptId);
      onSelect(attemptId);
    },
    graphPick,
    pickedSteps,
    pickGraph: id =>
      store.trigger.graphPicked({ id, groups: groupsOfSteps(data, pickedStepIds(data, id)) }),
    reveal: attemptId => {
      releasePick(attemptId);
      store.trigger.attemptRevealed({ groups: groupsOf(data, attemptId) });
      onSelect(attemptId);
    },
    reveals: state.reveals,
  };
}
