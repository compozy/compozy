/** The members on the map of the messages. */
import type { TalkNode, TalkNodeState } from "@compozy/ui";
import type { Locale } from "@compozy/i18n";

import { currentSpans, stateAt, type ActivityMoment } from "./activity-moment";
import type { ActivityPerson } from "./activity-people";
import { personStateText } from "./activity-texts";
import type { TeamSpan, WorkState } from "./types";

const NODE_STATE: Record<WorkState, TalkNodeState> = {
  needs_you: "attention",
  failed: "failed",
  working: "working",
  waiting: "waiting",
  idle: "idle",
  restarting: "waiting",
  unknown: "idle",
  ready: "idle",
  finished: "done",
  closed: "done",
};

export function talkNodes(
  people: readonly ActivityPerson[],
  moment: ActivityMoment,
  all: readonly TeamSpan[],
  locale: Locale
): readonly TalkNode[] {
  const current = currentSpans(moment);
  return people.map(person => {
    const state = stateAt(person, moment, all);
    const label = current.get(person.id)?.label;
    return {
      id: person.id,
      name: person.name,
      color: person.color,
      state: state === undefined ? "done" : NODE_STATE[state],
      stateText: personStateText(person, state, moment.live, locale),
      detail: person.task,
      doing: state === "working" ? (moment.live && person.headline) || label : undefined,
      center: person.lead,
    };
  });
}
