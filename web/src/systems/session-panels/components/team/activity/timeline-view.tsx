import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_activity";
import { RunTimeline } from "@compozy/ui";

import { useShownTime, type ActivityModel } from "../../../hooks/use-activity-model";
import type { ShownEntries } from "../../../lib/team-run/activity-moment";
import type { ActivityPerson } from "../../../lib/team-run/activity-people";
import { chartSpans } from "../../../lib/team-run/chart-spans";
import type { TeamNav, TeamRun } from "../../../lib/team-run/types";
import type { TeamActivityStore } from "../../../stores/team-activity-store";
import { GroupLegend } from "../parts/group-mark";
import { ActivityMark } from "./activity-mark";

/** Space after the clock, so an open turn does not touch the edge. */
const LIVE_ROOM = 1.03;
const HELD_ROOM = 1.05;

/** One lane for each participant with a turn. A member that left keeps its lane. */
function lanesOf({ spans }: ShownEntries, people: readonly ActivityPerson[]) {
  const active = new Set(spans.map(span => span.member));
  return people.flatMap(person =>
    active.has(person.id)
      ? [
          {
            id: person.id,
            title: person.name,
            color: person.chartColor,
            mark: <ActivityMark id={person.id} people={people} size={22} />,
            canOpen: person.canOpen,
          },
        ]
      : []
  );
}

/** One line for each reader that has a lane. */
function edgesOf({ spans, marks }: ShownEntries) {
  const active = new Set(spans.map(span => span.member));
  return marks.flatMap(mark => {
    if (mark.kind === "system" || !active.has(mark.member)) return [];
    return mark.to.flatMap(target =>
      active.has(target) && target !== mark.member
        ? [
            {
              id: `${mark.number}-${target}`,
              source: mark.member,
              target,
              at: mark.at,
              label: mark.headline,
            },
          ]
        : []
    );
  });
}

export interface TimelineViewProps {
  run: TeamRun;
  model: ActivityModel;
  nav: TeamNav;
  store: TeamActivityStore;
  onPickTurn: (id: string) => void;
  onReadMessage: (number: number) => void;
}

/** Who did what, when it waited, and which message moved the work on. */
export function TimelineView({
  run,
  model,
  nav,
  store,
  onPickTurn,
  onReadMessage,
}: TimelineViewProps) {
  const locale = useLocale();
  const { moment, over, people, range, shown, turn } = model;
  const at = useShownTime(store, model);
  const room = moment.live && !over ? LIVE_ROOM : HELD_ROOM;
  return (
    <>
      <RunTimeline
        edges={edgesOf(shown)}
        lanes={lanesOf(shown, people)}
        live={moment.live && !over}
        onOpenLane={nav.openMember}
        onSelectEdge={id => onReadMessage(Number.parseInt(id, 10))}
        onSelectSpan={onPickTurn}
        position={at}
        range={{ from: range.from, to: range.from + (range.to - range.from) * room }}
        selectedId={turn}
        spans={chartSpans(shown.spans)}
        title={m.swarm_activity_timeline_title({}, { locale })}
      />
      <GroupLegend run={run} />
    </>
  );
}
