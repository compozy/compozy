import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_overview";
import { Button, cn, RunTimelineStrip } from "@compozy/ui";
import {
  Activity,
  CircleCheck,
  CircleDashed,
  CircleHelp,
  CircleMinus,
  Hand,
  Hourglass,
  OctagonX,
  Pause,
  RotateCcw,
  Users,
  Zap,
  type LucideIcon,
} from "@compozy/ui/icons";

import { teamCauseText } from "../../../lib/team-run/cause";
import { chartSpans } from "../../../lib/team-run/chart-spans";
import { formatTeamDuration } from "../../../lib/team-run/format";
import { memberChartColor, taskMembers } from "../../../lib/team-run/identity";
import { spansOf } from "../../../lib/team-run/run-facts";
import type { TeamMember, TeamNav, TeamRun, WorkState } from "../../../lib/team-run/types";
import { isOver, workStateWord } from "../../../lib/team-run/work-state";
import { CurrentLine } from "../parts/current-line";
import { MemberMark } from "../parts/member-mark";
import { SectionHead } from "../parts/section-head";

/** Rows before the list points to the Team tab. */
const ROW_LIMIT = 5;

/** The lanes show the last hour, so a short turn is still visible. */
const LANE_MS = 60 * 60_000;

const LIST_ICON: Record<WorkState, LucideIcon> = {
  needs_you: Hand,
  failed: OctagonX,
  working: Zap,
  waiting: Hourglass,
  idle: Pause,
  ready: CircleDashed,
  finished: CircleCheck,
  closed: CircleMinus,
  restarting: RotateCcw,
  unknown: CircleHelp,
};

function memberLine(member: TeamMember, locale: Locale): string {
  if (member.state === "failed" && member.cause) return teamCauseText(member.cause, locale);
  return member.headline || member.task;
}

interface NowRowProps {
  run: TeamRun;
  member: TeamMember;
  now: number;
  onOpen: (name: string) => void;
}

function NowRow({ run, member, now, onOpen }: NowRowProps) {
  const locale = useLocale();
  const timeline = run.overview?.run;
  const edge = run.endedAt ?? now;
  const start = timeline?.from ?? run.startedAt ?? edge;
  const started = member.since !== undefined && member.state !== "ready";
  const from = isOver(member) ? start : Math.max(start, edge - LANE_MS);
  return (
    <li
      className={cn(
        "relative -mx-2 grid min-h-14 grid-cols-[1.75rem_minmax(0,1fr)_auto] items-center gap-x-3 rounded-md px-2 py-2",
        "@min-[34rem]/team-panel:grid-cols-[1.75rem_minmax(0,1fr)_8rem_4.5rem]",
        member.part && "transition-colors duration-fast ease-out hover:bg-surface-2"
      )}
      data-member={member.name}
    >
      <MemberMark name={member.name} provider={member.provider} size={28} />
      <span className="flex min-w-0 flex-col">
        {member.part ? (
          <button
            className="truncate rounded-xs text-left text-small-body font-medium text-fg-strong outline-none after:absolute after:inset-0 after:rounded-md focus-visible:after:shadow-focus-inset"
            onClick={() => onOpen(member.name)}
            title={member.name}
            type="button"
          >
            {member.name}
          </button>
        ) : (
          <span className="truncate text-small-body font-medium text-fg-strong" title={member.name}>
            {member.name}
          </span>
        )}
        <CurrentLine
          className="text-meta text-muted-foreground"
          text={memberLine(member, locale)}
        />
      </span>
      <RunTimelineStrip
        className="hidden h-2.5 @min-[34rem]/team-panel:block"
        color={memberChartColor(run, member.name)}
        live={run.state === "open"}
        range={{ from, to: Math.max(from + 1, edge) }}
        spans={chartSpans(spansOf(timeline, member.name))}
      />
      <span className="text-right text-meta whitespace-nowrap text-subtle tabular-nums">
        {started ? formatTeamDuration(edge - (member.since ?? edge), locale) : null}
      </span>
    </li>
  );
}

export interface NowListProps {
  run: TeamRun;
  nav: TeamNav;
  now: number;
  /** The state of the members in the list. */
  state: WorkState;
}

/** One live line for each member that works now, or for the state that the legend selects. */
export function NowList({ run, nav, now, state }: NowListProps) {
  const locale = useLocale();
  const members = taskMembers(run).filter(member => member.state === state);
  if (members.length === 0) return null;
  const title =
    state === "working"
      ? m.swarm_overview_working_now({}, { locale })
      : workStateWord(state, locale);
  const more = members.length > ROW_LIMIT;
  return (
    <section aria-label={title} className="flex flex-col gap-1" data-testid="team-now">
      <SectionHead
        aside={
          <Button
            onClick={() => (more ? nav.openTab("members") : nav.openActivity({ view: "timeline" }))}
            size="sm"
            type="button"
            variant="quiet"
          >
            {more ? <Users aria-hidden="true" /> : <Activity aria-hidden="true" />}
            {more
              ? m.swarm_overview_see_all_in_team({}, { locale })
              : m.swarm_overview_see_full_run({}, { locale })}
          </Button>
        }
        count={members.length}
        icon={LIST_ICON[state]}
        title={title}
      />
      <ul className="m-0 list-none p-0">
        {members.slice(0, ROW_LIMIT).map(member => (
          <NowRow key={member.name} member={member} now={now} onOpen={nav.openMember} run={run} />
        ))}
      </ul>
    </section>
  );
}
