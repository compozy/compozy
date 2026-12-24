import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_overview";
import { Clock } from "@compozy/ui/icons";

import { formatTeamDuration } from "../../../lib/team-run/format";
import { runLength } from "../../../lib/team-run/run-facts";
import { stateSentence, type PendingNeeds } from "../../../lib/team-run/state-sentence";
import type { TeamNav, TeamRun, WorkState } from "../../../lib/team-run/types";
import { GroupBars } from "./group-bars";

/** Makes the member name strong inside a finished sentence. */
function SentenceText({ text, member }: { text: string; member?: string }) {
  const at = member ? text.indexOf(member) : -1;
  if (!member || at < 0) return text;
  return (
    <>
      {text.slice(0, at)}
      <strong className="font-medium text-fg-strong">{member}</strong>
      {text.slice(at + member.length)}
    </>
  );
}

export interface ProgressHeroProps {
  run: TeamRun;
  nav: TeamNav;
  now: number;
  needs: PendingNeeds;
  filter: WorkState | null;
  onFilter: (next: WorkState | null) => void;
}

/** The number, the sentence and one bar for each group. */
export function ProgressHero({ run, nav, now, needs, filter, onFilter }: ProgressHeroProps) {
  const locale = useLocale();
  const { finished, total } = run.tasks;
  const length = runLength(run, now);
  const sentence = stateSentence(run, needs, locale);
  return (
    <section
      aria-label={m.swarm_overview_progress({}, { locale })}
      className="flex flex-col gap-4 rounded-lg bg-card p-4 shadow-card"
      data-testid="team-progress"
    >
      <div className="flex flex-col gap-1">
        <div className="flex items-baseline justify-between gap-3">
          <p className="m-0 flex min-w-0 flex-wrap items-baseline gap-x-2">
            {total > 0 ? (
              <>
                <span className="text-display-2xl font-medium tracking-tight text-fg-strong tabular-nums">
                  {finished.toLocaleString(locale)}
                  <span className="text-muted-foreground">
                    {" "}
                    {m.swarm_overview_of_total({ total: total.toLocaleString(locale) }, { locale })}
                  </span>
                </span>{" "}
                <span className="text-small-body text-muted-foreground">
                  {total === 1
                    ? m.swarm_overview_task_finished({}, { locale })
                    : m.swarm_overview_tasks_finished({}, { locale })}
                </span>
              </>
            ) : (
              <span className="text-detail-h1 font-medium text-fg-strong">
                {m.swarm_overview_planning({}, { locale })}
              </span>
            )}
          </p>
          {length === undefined ? null : (
            <span
              className="flex shrink-0 items-center gap-1.5 self-center text-meta text-muted-foreground tabular-nums"
              title={m.swarm_overview_time_since_start({}, { locale })}
            >
              <Clock aria-hidden="true" className="size-3.5" />
              {formatTeamDuration(length, locale)}
            </span>
          )}
        </div>
        {sentence.text ? (
          <p className="m-0 text-small-body text-fg-2" data-testid="team-sentence">
            <SentenceText {...sentence} />
          </p>
        ) : null}
      </div>
      {total > 0 ? <GroupBars filter={filter} nav={nav} onFilter={onFilter} run={run} /> : null}
    </section>
  );
}
