import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_activity";
import { Button } from "@compozy/ui";
import { Gavel, Network, Waypoints } from "@compozy/ui/icons";

import type { ActivityModel } from "../../../hooks/use-activity-model";
import { threadsOf } from "../../../lib/team-run/activity-talk";
import { authorName, messageCount } from "../../../lib/team-run/activity-texts";
import { formatTeamClock } from "../../../lib/team-run/format";
import type { TeamActivityStore } from "../../../stores/team-activity-store";
import { SectionHead } from "../parts/section-head";
import { ActivityMark } from "./activity-mark";

const ROW =
  "-mx-2 flex w-[calc(100%+1rem)] flex-col gap-1.5 rounded-md px-2 py-2.5 text-left outline-none transition-colors duration-fast ease-out hover:bg-surface-2 focus-visible:shadow-focus-inset";

export interface TalkSummaryProps {
  model: ActivityModel;
  store: TeamActivityStore;
}

/** Beside the messages: what was decided, and the threads that are longer than one answer. */
export function TalkSummary({ model, store }: TalkSummaryProps) {
  const locale = useLocale();
  const { moment, people } = model;
  const decisions = moment.marks.filter(mark => mark.kind === "decision").reverse();
  const threads = threadsOf(moment.marks.filter(mark => mark.kind !== "system"));
  const decided = m.swarm_activity_decided({}, { locale });
  const threadsTitle = m.swarm_activity_threads({}, { locale });
  const pick = (message: number) => store.trigger.messagePicked({ message });
  return (
    <div className="flex flex-col gap-7" data-testid="team-talk-summary">
      {decisions.length > 0 ? (
        <section aria-label={decided} className="flex flex-col gap-1">
          <SectionHead count={decisions.length} icon={Gavel} title={decided} />
          {decisions.map(({ number, headline, member, at }) => (
            <button className={ROW} key={number} onClick={() => pick(number)} type="button">
              <span className="text-small-body text-fg">{headline}</span>
              <span className="flex items-center gap-1.5 text-meta text-subtle tabular-nums">
                <ActivityMark id={member} people={people} size={16} />
                {m.swarm_activity_author_time(
                  {
                    author: authorName(member, people, locale),
                    time: formatTeamClock(at, locale),
                  },
                  { locale }
                )}
              </span>
            </button>
          ))}
        </section>
      ) : null}
      {threads.length > 0 ? (
        <section aria-label={threadsTitle} className="flex flex-col gap-1">
          <SectionHead count={threads.length} icon={Waypoints} title={threadsTitle} />
          {threads.map(thread => {
            const first = thread[0]!;
            const last = thread.at(-1)!;
            const authors = [...new Set(thread.map(mark => mark.member))];
            return (
              <button
                className={ROW}
                key={first.number}
                onClick={() => pick(last.number)}
                type="button"
              >
                <span className="text-small-body text-fg">{first.headline}</span>
                <span className="flex items-center gap-2 text-meta text-subtle tabular-nums">
                  <span className="flex -space-x-1">
                    {authors.map(id => (
                      <ActivityMark id={id} key={id} people={people} size={16} />
                    ))}
                  </span>
                  {m.swarm_activity_thread_facts(
                    {
                      messages: messageCount(thread.length, locale),
                      time: formatTeamClock(last.at, locale),
                    },
                    { locale }
                  )}
                </span>
              </button>
            );
          })}
        </section>
      ) : null}
      <Button
        className="self-start"
        onClick={() => store.trigger.viewChanged({ view: "map" })}
        size="sm"
        type="button"
        variant="secondary"
      >
        <Network aria-hidden="true" />
        {m.swarm_activity_see_map({}, { locale })}
      </Button>
    </div>
  );
}
