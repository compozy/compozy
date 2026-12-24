import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_activity";
import { TalkKindIcon } from "@compozy/ui";
import { MessageSquare, Zap } from "@compozy/ui/icons";

import { useShownClock, type ActivityModel } from "../../../hooks/use-activity-model";
import { workersAt, type Worker } from "../../../lib/team-run/activity-moment";
import { authorName } from "../../../lib/team-run/activity-texts";
import { formatTeamClock } from "../../../lib/team-run/format";
import type { TeamNav } from "../../../lib/team-run/types";
import type { TeamActivityStore } from "../../../stores/team-activity-store";
import { MemberMark } from "../parts/member-mark";
import { SectionHead } from "../parts/section-head";

const LAST = 5;
const ROW =
  "-mx-2 flex w-[calc(100%+1rem)] items-start gap-2.5 rounded-md px-2 py-2 text-left outline-none transition-colors duration-fast ease-out hover:bg-surface-2 focus-visible:shadow-focus-inset disabled:hover:bg-transparent";

interface WorkerListProps {
  workers: readonly Worker[];
  nav: TeamNav;
}

function WorkerList({ workers, nav }: WorkerListProps) {
  return workers.map(({ person, label }) => (
    <button
      className={ROW}
      disabled={!person.canOpen}
      key={person.id}
      onClick={() => nav.openMember(person.id)}
      type="button"
    >
      <MemberMark name={person.id} size={24} />
      <span className="flex min-w-0 flex-col">
        <span className="text-small-body font-medium break-words text-fg-strong">
          {person.name}
        </span>
        {label ? (
          <span className="line-clamp-2 text-meta text-muted-foreground" title={label}>
            {label}
          </span>
        ) : null}
      </span>
    </button>
  ));
}

interface WhoWorksProps extends WorkerListProps {
  model: ActivityModel;
  store: TeamActivityStore;
}

/** The title follows the clock, and the list changes only with the workers. */
function WhoWorks({ model, store, workers, nav }: WhoWorksProps) {
  const locale = useLocale();
  const time = useShownClock(store, model);
  const title = model.moment.live
    ? m.swarm_activity_working_now({}, { locale })
    : m.swarm_activity_working_at({ time }, { locale });
  return (
    <section aria-label={title} className="flex flex-col gap-1" data-testid="team-moment-workers">
      <SectionHead count={workers.length} icon={Zap} title={title} />
      {workers.length === 0 ? (
        <p className="m-0 py-1 text-small-body text-muted-foreground">
          {m.swarm_activity_nobody_works({}, { locale })}
        </p>
      ) : null}
      <WorkerList nav={nav} workers={workers} />
    </section>
  );
}

function LastMessages({ model, onReadMessage }: Pick<MomentPanelProps, "model" | "onReadMessage">) {
  const locale = useLocale();
  const last = model.moment.marks
    .filter(mark => mark.kind !== "system")
    .slice(-LAST)
    .reverse();
  if (last.length === 0) return null;
  const title = m.swarm_activity_last_messages({}, { locale });
  return (
    <section aria-label={title} className="flex flex-col gap-1" data-testid="team-moment-messages">
      <SectionHead icon={MessageSquare} title={title} />
      {last.map(({ number, kind, headline, member, at }) => (
        <button className={ROW} key={number} onClick={() => onReadMessage(number)} type="button">
          <span className="grid size-6 shrink-0 place-items-center">
            {kind === "system" ? null : <TalkKindIcon className="size-4" kind={kind} />}
          </span>
          <span className="flex min-w-0 flex-col gap-0.5">
            <span className="line-clamp-2 text-small-body text-fg" title={headline}>
              {headline}
            </span>
            <span className="text-meta text-subtle tabular-nums">
              {m.swarm_activity_author_time(
                {
                  author: authorName(member, model.people, locale),
                  time: formatTeamClock(at, locale),
                },
                { locale }
              )}
            </span>
          </span>
        </button>
      ))}
    </section>
  );
}

export interface MomentPanelProps {
  model: ActivityModel;
  nav: TeamNav;
  store: TeamActivityStore;
  onReadMessage: (number: number) => void;
}

/** Beside a chart: who works at the moment, and what was said just before it. */
export function MomentPanel({ model, nav, store, onReadMessage }: MomentPanelProps) {
  // Nobody works after the end of the run.
  const over = model.moment.live && model.over;
  const workers = workersAt(model.people, model.moment);
  return (
    <div className="flex flex-col gap-7">
      {over ? null : <WhoWorks model={model} nav={nav} store={store} workers={workers} />}
      <LastMessages model={model} onReadMessage={onReadMessage} />
    </div>
  );
}
