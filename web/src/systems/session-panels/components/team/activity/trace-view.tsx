import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_activity";
import { Button, TraceWaterfall, type TraceTarget } from "@compozy/ui";
import { useRef } from "react";

import type { ActivityModel } from "../../../hooks/use-activity-model";
import { useShownRows } from "../../../hooks/use-shown-rows";
import { personById } from "../../../lib/team-run/activity-people";
import { turnTexts } from "../../../lib/team-run/activity-texts";
import { traceRows } from "../../../lib/team-run/activity-trace";
import type { TeamNav, TeamRun } from "../../../lib/team-run/types";
import type { TeamActivityStore } from "../../../stores/team-activity-store";
import { ActivityMark } from "./activity-mark";

export interface TraceViewProps {
  run: TeamRun;
  model: ActivityModel;
  nav: TeamNav;
  store: TeamActivityStore;
}

/** The run, its members, their turns and their tool calls on one clock. */
export function TraceView({ run, model, nav, store }: TraceViewProps) {
  const locale = useLocale();
  const ref = useRef<HTMLDivElement>(null);
  const { filter, moment, over, people, traces } = model;
  useShownRows(ref, lanes => store.trigger.lanesShown({ lanes }));
  const rows = traceRows({
    people,
    moment,
    traces,
    texts: turnTexts(locale),
    markOf: person => <ActivityMark id={person.id} people={people} size={18} />,
  });
  const earlier = people.flatMap(({ id }) => {
    const trace = traces[id];
    return trace?.hasOlder && !trace.loadingOlder ? [id] : [];
  });
  const renderActions = ({ rowId, turnId }: TraceTarget) => {
    const person = rowId === undefined ? undefined : personById(people, rowId);
    return (
      <>
        {turnId === undefined ? null : (
          <Button
            onClick={() => store.trigger.turnPicked({ turn: turnId })}
            size="sm"
            type="button"
            variant="secondary"
          >
            {m.swarm_activity_look_at_turn({}, { locale })}
          </Button>
        )}
        {person?.canOpen ? (
          <Button onClick={() => nav.openMember(person.id)} size="sm" type="button" variant="quiet">
            {m.swarm_activity_open_member({ member: person.name }, { locale })}
          </Button>
        ) : null}
      </>
    );
  };
  return (
    <div className="flex min-w-0 flex-col gap-3" ref={ref}>
      <TraceWaterfall
        filter={filter}
        now={moment.at}
        onFilterChange={next => store.trigger.filterChanged({ filter: next })}
        renderActions={renderActions}
        root={{ label: run.title, state: over && moment.live ? "done" : "running" }}
        rows={rows}
        start={moment.from}
        title={m.swarm_activity_trace_title({}, { locale })}
      />
      {earlier.length > 0 ? (
        <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1 text-meta text-muted-foreground">
          {m.swarm_activity_earlier_calls({}, { locale })}
          <Button
            onClick={() => store.trigger.earlierCallsRequested({ lanes: earlier })}
            size="sm"
            type="button"
            variant="quiet"
          >
            {m.swarm_activity_load_earlier_calls({}, { locale })}
          </Button>
        </div>
      ) : null}
    </div>
  );
}
