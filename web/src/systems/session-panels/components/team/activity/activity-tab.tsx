import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_activity";
import { Skeleton } from "@compozy/ui";
import { useStore } from "@xstate/store-react";
import { useEffect } from "react";

import { useActivityPages } from "../../../hooks/use-activity-pages";
import { useActivityPairs } from "../../../hooks/use-activity-pairs";
import type { TeamActivity, TeamTabProps } from "../../../lib/team-run/types";
import { teamActivityLogic } from "../../../stores/team-activity-store";
import { ActivityView } from "./activity-view";
import { TraceReaders } from "./trace-readers";

interface OpenActivityProps extends TeamTabProps {
  activity: TeamActivity;
}

/** The tab with its own clock, its loaded entries and the calls of the lanes on the screen. */
function OpenActivity({ run, activity, nav, now, focus }: OpenActivityProps) {
  const request = focus?.tab === "activity" ? focus : undefined;
  const store = useStore(teamActivityLogic, { activity, focus: request });
  const pages = useActivityPages(store, activity);
  const morePairs = useActivityPairs(store, activity);
  useEffect(() => {
    if (request) store.trigger.focusRequested({ focus: request });
  }, [store, request]);
  return (
    <>
      <TraceReaders run={run} store={store} />
      <ActivityView
        activity={activity}
        morePairs={morePairs}
        nav={nav}
        now={now}
        pages={pages}
        run={run}
        store={store}
      />
    </>
  );
}

/** Activity: the run on one clock. */
export function ActivityTab(props: TeamTabProps) {
  const locale = useLocale();
  const { activity, id } = props.run;
  if (activity) return <OpenActivity {...props} activity={activity} key={id} />;
  return (
    <div
      aria-label={m.swarm_activity_loading({}, { locale })}
      className="flex flex-col gap-4 px-5 py-4"
      data-testid="team-activity"
      role="status"
    >
      <Skeleton className="h-28 rounded-lg" />
      <Skeleton className="h-8 w-80 max-w-full rounded-md" />
      <Skeleton className="h-96 rounded-lg" />
    </div>
  );
}
