/** When each agent worked, for how long and what ran in parallel. The detail opens below. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { LaneChart } from "@compozy/ui";
import type { RefObject } from "react";

import type { CaseViewModel } from "../hooks/use-case-view";
import { usePagerFocus } from "../hooks/use-pager-focus";
import { useRovingRegion } from "../hooks/use-roving-region";
import {
  agentLanes,
  laneArcs,
  laneFolds,
  laneRange,
  laneSpans,
  laneTick,
  stallMarks,
  waitMarks,
  type AgentLane,
} from "../lib/case-lanes";
import { findRow } from "../lib/selectors";
import { AttemptDetail } from "./attempt-detail";
import { laneRows } from "./case-lane-labels";
import type { Case } from "../types";
import { PageNote } from "./outcome-group";

/** The attempt behind a bar or a point of the chart. */
function attemptOfItem(data: Case, id: string): string | undefined {
  if (findRow(data, id)) return id;
  const event = data.events.find(item => item.id === id);
  if (event?.attempt_id) return event.attempt_id;
  return data.steps.find(step => `point-${step.id}` === id)?.attempts[0]?.id;
}

/** The pages of one open lane. A pager that leaves gives its focus to the first new bar. */
function LanePager({
  model,
  lane,
  view,
}: {
  model: CaseViewModel;
  lane: AgentLane;
  /** The new bars are in the chart, not beside the pager, so focus looks in the whole view. */
  view: RefObject<HTMLDivElement | null>;
}) {
  const pager = usePagerFocus(
    lane.rows,
    lane.steps.some(step => step.next_cursor),
    view
  );
  return <PageNote groupId={lane.id} model={model} onLoad={pager.remember} steps={lane.steps} />;
}

export function CaseLanes({ model, now }: { model: CaseViewModel; now: number }) {
  const locale = useLocale();
  const { data, selectedId } = model;
  const { ref, onKeyDown } = useRovingRegion<HTMLDivElement>(() => model.select(null));
  const agents = agentLanes(data);
  const { lanes, marks } = laneRows(data, agents, locale);
  const range = laneRange(data, now);
  const open = new Set(agents.flatMap(lane => (model.openGroups.has(lane.group) ? [lane.id] : [])));
  const selected = findRow(data, selectedId)?.attempt;
  const waits = waitMarks(agents, locale);
  const selectItem = (id: string | null) => {
    const waited = waits.find(mark => mark.id === id)?.attemptId;
    const attemptId = id === null ? null : (waited ?? attemptOfItem(data, id));
    // A point with no attempt behind it keeps the selection; its tooltip says what it is.
    if (attemptId !== undefined) model.select(attemptId);
  };
  return (
    <div className="flex min-w-0 flex-col gap-3" data-lanes="" onKeyDown={onKeyDown} ref={ref}>
      <LaneChart
        arcs={laneArcs(data, agents, locale)}
        decorativeArcs
        folds={laneFolds(data, range, locale)}
        formatTick={laneTick(range, locale)}
        label={m.cases_lanes_label({}, { locale })}
        lanes={lanes}
        marks={[...marks, ...stallMarks(data, agents, locale), ...waits]}
        onSelectSpan={selectItem}
        onToggleLane={laneId => {
          const lane = agents.find(item => item.id === laneId);
          if (lane) model.toggleGroup(lane.group);
        }}
        openLanes={open}
        playhead={false}
        range={range}
        selectedSpanId={selectedId}
        spans={laneSpans(agents, locale)}
        stackNarrow
        wideLabels
      />
      {agents.map(lane =>
        open.has(lane.id) ? <LanePager key={lane.id} lane={lane} model={model} view={ref} /> : null
      )}
      {selected ? (
        <AttemptDetail
          attempt={selected}
          className="rounded-lg bg-sunken p-4"
          data={data}
          owner={selected.id}
        />
      ) : (
        <p className="m-0 text-xs text-muted-foreground">
          {m.cases_select_attempt({}, { locale })}
        </p>
      )}
    </div>
  );
}
