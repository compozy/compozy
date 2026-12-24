import { useLocale } from "@compozy/i18n/react";
import { cn, RunTimelineStrip } from "@compozy/ui";

import { chartSpans } from "../../../lib/team-run/chart-spans";
import { formatTeamDuration } from "../../../lib/team-run/format";
import { memberChartColor } from "../../../lib/team-run/identity";
import { spansOf } from "../../../lib/team-run/run-facts";
import { memberMoment, workLength } from "../../../lib/team-run/team-moment";
import { doingText } from "../../../lib/team-run/team-sentence";
import type { TeamMember, TeamNav, TeamRun, TeamTimeline } from "../../../lib/team-run/types";
import { isOver, workStateWord } from "../../../lib/team-run/work-state";
import { CurrentLine } from "../parts/current-line";
import { MemberLink } from "../parts/member-link";
import { MemberMark } from "../parts/member-mark";
import { StateMark } from "../parts/state-badge";

export interface TeamTimelineRowProps {
  run: TeamRun;
  timeline: TeamTimeline;
  member: TeamMember;
  nav: TeamNav;
  range: { from: number; to: number };
  /** A past moment, or `null` for now. */
  moment: number | null;
}

/** One member on the clock of the run. At a past moment it tells what the member did then. */
export function TeamTimelineRow({
  run,
  timeline,
  member,
  nav,
  range,
  moment,
}: TeamTimelineRowProps) {
  const locale = useLocale();
  const spans = spansOf(timeline, member.name);
  const then = moment === null ? null : memberMoment(member, spans, moment);
  const state = then?.state ?? member.state;
  const line = (then ? then.line : doingText(member, locale)) || member.task;
  // A member that is over shows how long it worked. The others show how long the state lasts.
  const since = then ? then.since : member.since;
  const time =
    !then && isOver(member)
      ? workLength(spans, range.to)
      : since === undefined || state === "ready"
        ? undefined
        : (moment ?? range.to) - since;
  return (
    <li
      className={cn(
        "relative -mx-2 grid min-h-13 grid-cols-[1.75rem_minmax(0,1fr)_1rem_3.75rem] items-center gap-x-3 rounded-md px-2 py-1.5",
        "@min-[34rem]/team-panel:grid-cols-[1.75rem_minmax(8rem,14rem)_minmax(0,1fr)_1rem_3.75rem]",
        member.part && "transition-colors duration-fast ease-out hover:bg-surface-2"
      )}
      data-member={member.name}
      data-state={state}
    >
      <MemberMark name={member.name} provider={member.provider} size={28} />
      <span className="flex min-w-0 flex-col">
        <span className="flex min-w-0 text-small-body font-medium text-fg-strong">
          <MemberLink member={member} onOpen={nav.openMember} />
        </span>
        <CurrentLine className="text-meta text-muted-foreground" text={line} />
      </span>
      <RunTimelineStrip
        className="hidden h-3 @min-[34rem]/team-panel:block"
        color={memberChartColor(run, member.name)}
        live={run.state === "open" && moment === null}
        position={moment ?? undefined}
        range={range}
        spans={chartSpans(spans)}
      />
      <StateMark
        label={workStateWord(state, locale)}
        live={run.state === "open" && moment === null}
        state={state}
      />
      <span className="text-right text-meta whitespace-nowrap text-subtle tabular-nums">
        {time === undefined ? null : formatTeamDuration(time, locale)}
      </span>
    </li>
  );
}
