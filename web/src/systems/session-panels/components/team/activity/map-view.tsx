import { useLocale } from "@compozy/i18n/react";
import { TalkMap, type TalkPair } from "@compozy/ui";

import { useShownTime, type ActivityModel } from "../../../hooks/use-activity-model";
import { talkNodes } from "../../../lib/team-run/activity-nodes";
import { personById } from "../../../lib/team-run/activity-people";
import { memberTalk, talkMessages } from "../../../lib/team-run/activity-talk";
import type { TeamNav, TeamRun } from "../../../lib/team-run/types";
import type { TeamActivityStore } from "../../../stores/team-activity-store";
import { GroupLegend } from "../parts/group-mark";
import { ActivityMark } from "./activity-mark";

const HEIGHT_PX = 600;
/** A new message travels on its line for this part of the shown time. */
const FRESH_SHARE = 0.01;

export interface MapViewProps {
  run: TeamRun;
  model: ActivityModel;
  /** Counts of the program. Without them the map counts the messages until the moment. */
  pairs: readonly TalkPair[] | undefined;
  nav: TeamNav;
  store: TeamActivityStore;
}

/** Who talks to whom. A line gets stronger with each message. */
export function MapView({ run, model, pairs, nav, store }: MapViewProps) {
  const locale = useLocale();
  const { moment, pair, people, range, shown } = model;
  const now = useShownTime(store, model);
  // All the held talk: the map shows it up to `now`, and its places do not move with the clock.
  const talk = memberTalk(talkMessages(shown.marks));
  return (
    <>
      <TalkMap
        freshMs={moment.live ? undefined : (range.to - range.from) * FRESH_SHARE}
        height={HEIGHT_PX}
        messages={talk}
        nodes={talkNodes(people, moment, shown.spans, locale)}
        now={now}
        onOpenNode={id => {
          if (personById(people, id)?.canOpen) nav.openMember(id);
        }}
        onSelectPair={next => store.trigger.pairPicked({ pair: next })}
        pairs={pairs}
        renderMark={(id, size) => <ActivityMark id={id} people={people} size={size} />}
        selectedPair={pair}
      />
      <GroupLegend run={run} />
    </>
  );
}
