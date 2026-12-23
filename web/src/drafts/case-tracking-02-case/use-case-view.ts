/** The state that the three views share, so a change of view keeps the place of the reader. */
import { useState } from "react";

import { pageOf } from "../case-tracking-shared/fixtures/build";
import type { Attempt, Case, CaseEvent } from "../case-tracking-shared/model";
import { findRow, pathStops, periodSteps, unlinkedSteps } from "../case-tracking-shared/selectors";
import { withStatements, type StatementLog } from "../case-tracking-shared/fixtures/state-result";
import type { Statement, StatementKind } from "../case-tracking-shared/statement";
import type { CaseStart, CaseView } from "./scenarios";
import { useCaseOptions, type CaseOptionsModel } from "./use-case-options";

export const UNLINKED = "unlinked";
export const periodGroup = (index: number) => `period-${index}`;
const PAGE = 20;
const EVENT_PAGE = 50;

export interface CaseViewModel {
  data: Case;
  /** Every event and attempt. The server filters events before it cuts a page. */
  full: Case;
  view: CaseView;
  setView: (view: CaseView) => void;
  openGroups: ReadonlySet<string>;
  toggleGroup: (groupId: string) => void;
  openAllGroups: () => void;
  options: CaseOptionsModel;
  /** An attempt id. */
  selectedId: string | null;
  select: (attemptId: string | null) => void;
  /** The agent or the connection that the graph shows. */
  graphPick: string | null;
  pickGraph: (id: string | null) => void;
  /** Opens the group that holds an attempt and selects it. */
  reveal: (attemptId: string) => void;
  loadAttempts: (stepId: string) => void;
  failedStep: string | null;
  loadEvents: () => void;
  /** The statement under confirmation. */
  confirming: StatementKind | null;
  confirm: (kind: StatementKind | null) => void;
  /** `false`: the daemon did not save it, so the confirmation stays open with the note. */
  stateResult: (statement: Statement) => boolean;
  withdrawResult: () => void;
  saveFailed: boolean;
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
function groupOf(data: Case, attemptId: string): string | null {
  const row = findRow(data, attemptId);
  if (!row) return null;
  const { step } = row;
  if (step.period !== undefined) return periodGroup(step.period);
  if (step.on_main_path) return step.chosen_attempt_id === attemptId ? null : step.id;
  return step.attached_to ?? UNLINKED;
}

/** The first read, the pages that the reader asked for, and each attempt that another view selected. */
function withPages(
  data: Case,
  pages: Record<string, Attempt[]> | undefined,
  loaded: Readonly<Record<string, number>>,
  pinned: ReadonlySet<string>,
  events: CaseEvent[] | undefined,
  eventCount: number
): Case {
  const steps = data.steps.map(step => {
    const all = pages?.[step.id];
    if (!all) return step;
    const count = loaded[step.id] ?? PAGE;
    return {
      ...step,
      attempts: pageOf(all, count, step.chosen_attempt_id, pinned),
      next_cursor: count < all.length ? String(count) : undefined,
    };
  });
  return { ...data, steps, events: events ? events.slice(0, eventCount) : data.events };
}

function allPages({ data, pages, events }: CaseStart["scenario"]): Case {
  return {
    ...data,
    events: events ?? data.events,
    steps: data.steps.map(step => ({ ...step, attempts: pages?.[step.id] ?? step.attempts })),
  };
}

export function useCaseView({ scenario, view: startView, open }: CaseStart): CaseViewModel {
  const [view, setView] = useState<CaseView>(startView);
  const [openGroups, setOpenGroups] = useState<ReadonlySet<string>>(() => {
    if (open) return new Set(groupIds(scenario.data));
    const group = scenario.selected && groupOf(allPages(scenario), scenario.selected);
    return new Set([scenario.failedStep, group].flatMap(id => id || []));
  });
  const [selectedId, setSelectedId] = useState<string | null>(scenario.selected ?? null);
  const [pinned, setPinned] = useState<ReadonlySet<string>>(
    () => new Set(scenario.selected ? [scenario.selected] : [])
  );
  const [graphPick, pickGraph] = useState<string | null>(scenario.picked ?? null);
  const [loaded, setLoaded] = useState<Readonly<Record<string, number>>>({});
  const [eventCount, setEventCount] = useState(EVENT_PAGE);
  const [failedStep, setFailedStep] = useState<string | null>(scenario.failedStep ?? null);
  const [log, setLog] = useState<StatementLog>({
    current: scenario.statement ?? null,
    withdrawn: scenario.withdrawn ?? [],
  });
  const [confirming, confirm] = useState<StatementKind | null>(scenario.confirming ?? null);
  const [saveFailed, setSaveFailed] = useState(scenario.saveFails ?? false);
  const data = withStatements(
    withPages(scenario.data, scenario.pages, loaded, pinned, scenario.events, eventCount),
    log
  );
  const full = withStatements(allPages(scenario), log);

  const options = useCaseOptions(
    { groups: open ? "expanded" : "collapsed", startOpen: scenario.optionsOpen ?? false },
    groups => setOpenGroups(new Set(groups === "expanded" ? groupIds(data) : []))
  );

  // All events lists attempts whose page is not loaded, so a selection brings its attempt with it.
  const select = (attemptId: string | null) => {
    setSelectedId(attemptId);
    if (attemptId) setPinned(previous => new Set([...previous, attemptId]));
  };
  const openGroupOf = (attemptId: string) => {
    const group = groupOf(full, attemptId);
    if (group) setOpenGroups(previous => new Set([...previous, group]));
  };
  return {
    data,
    full,
    view,
    setView: next => {
      if (selectedId) {
        openGroupOf(selectedId);
        pickGraph(null);
        const place = (scenario.events ?? []).findIndex(event => event.attempt_id === selectedId);
        setEventCount(count => Math.max(count, Math.ceil((place + 1) / EVENT_PAGE) * EVENT_PAGE));
      }
      setView(next);
    },
    openGroups,
    toggleGroup: groupId =>
      setOpenGroups(previous => {
        const next = new Set(previous);
        if (!next.delete(groupId)) next.add(groupId);
        return next;
      }),
    openAllGroups: () => {
      if (view === "events" || view === "graph") setView("path");
      setOpenGroups(new Set(groupIds(data)));
    },
    options,
    selectedId,
    select,
    graphPick,
    pickGraph,
    reveal: attemptId => {
      pickGraph(null);
      openGroupOf(attemptId);
      select(attemptId);
    },
    loadAttempts: stepId => {
      setFailedStep(null);
      setLoaded(previous => ({ ...previous, [stepId]: (previous[stepId] ?? PAGE) + PAGE }));
    },
    failedStep,
    loadEvents: () => setEventCount(count => count + EVENT_PAGE),
    confirming,
    confirm,
    stateResult: statement => {
      setSaveFailed(false);
      setLog(previous => ({ ...previous, current: statement }));
      return true;
    },
    withdrawResult: () =>
      setLog(({ current, withdrawn }) => ({
        current: null,
        withdrawn: current ? [...withdrawn, current] : withdrawn,
      })),
    saveFailed,
  };
}
