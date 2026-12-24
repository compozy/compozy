import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as overview from "@compozy/i18n/messages/swarm_overview";
import * as m from "@compozy/i18n/messages/swarm_team";
import { Button, RunCurve } from "@compozy/ui";
import { RotateCcw } from "@compozy/ui/icons";

import { useTeamTimeline } from "../../../hooks/use-team-timeline";
import { formatTeamClock, formatTeamList } from "../../../lib/team-run/format";
import { LEAD_GROUP_ID, taskMembers } from "../../../lib/team-run/identity";
import { teamSections } from "../../../lib/team-run/team-order";
import { teamSentence } from "../../../lib/team-run/team-sentence";
import type { TeamMember, TeamNav, TeamRun, TeamTimeline } from "../../../lib/team-run/types";
import { GroupMark } from "../parts/group-mark";
import { TeamTimelineRow, type TeamTimelineRowProps } from "./team-timeline-row";

function headline(run: TeamRun, count: number, moment: number | null, locale: Locale): string {
  const one = count === 1;
  if (moment !== null) {
    const time = formatTeamClock(moment, locale);
    return one
      ? m.swarm_team_worked_at_one({ time }, { locale })
      : m.swarm_team_worked_at({ time }, { locale });
  }
  if (run.state === "finished") {
    return one
      ? m.swarm_team_took_part_one({}, { locale })
      : m.swarm_team_took_part({}, { locale });
  }
  return one ? m.swarm_team_is_working({}, { locale }) : m.swarm_team_are_working({}, { locale });
}

function momentText(at: number, count: number, locale: Locale): string {
  const time = formatTeamClock(at, locale);
  return count === 1
    ? m.swarm_team_curve_value_one({ time }, { locale })
    : m.swarm_team_curve_value({ time, count: count.toLocaleString(locale) }, { locale });
}

interface TimelineHeadProps {
  run: TeamRun;
  clock: ReturnType<typeof useTeamTimeline>;
  now: number;
}

/** How many worked at once, with the curve that moves the clock. */
function TimelineHead({ run, clock, now }: TimelineHeadProps) {
  const locale = useLocale();
  const { moment, working, range } = clock;
  const members = taskMembers(run);
  const finished = run.state === "finished";
  const workingNow = members.filter(member => member.state === "working").length;
  const count = moment === null ? (finished ? members.length : workingNow) : working.length;
  const names = formatTeamList(working, locale);
  return (
    <section
      aria-label={m.swarm_team_over_time({}, { locale })}
      className="flex flex-col gap-3 rounded-lg bg-card p-4 shadow-card"
    >
      <div className="flex items-start gap-3">
        <div className="flex min-w-0 flex-1 flex-col gap-0.5">
          <p className="m-0 flex flex-wrap items-baseline gap-x-2">
            <span className="text-heading font-medium text-fg-strong tabular-nums">
              {count.toLocaleString(locale)}
            </span>
            <span className="text-small-body text-fg-2">
              {headline(run, count, moment, locale)}
            </span>
          </p>
          <p
            className="m-0 line-clamp-2 min-h-[2lh] text-meta text-muted-foreground"
            title={names || undefined}
          >
            {moment === null
              ? teamSentence(run, clock.most, now, locale)
              : names || m.swarm_team_nobody_worked({}, { locale })}
          </p>
        </div>
        {clock.held === null ? null : (
          <Button
            className="shrink-0"
            onClick={clock.release}
            size="sm"
            type="button"
            variant="secondary"
          >
            <RotateCcw aria-hidden="true" />
            {finished
              ? m.swarm_team_show_all({}, { locale })
              : m.swarm_team_back_to_now({}, { locale })}
          </Button>
        )}
      </div>
      <RunCurve
        counts={clock.counts}
        label={m.swarm_team_curve_label({}, { locale })}
        live={!finished}
        onLive={clock.release}
        onPreview={clock.preview}
        onSeek={clock.seek}
        position={moment}
        range={range}
        valueText={momentText(
          moment ?? range.to,
          moment === null ? workingNow : working.length,
          locale
        )}
      />
    </section>
  );
}

function TimelineGroup({
  title,
  groupId,
  members,
  ...row
}: Omit<TeamTimelineRowProps, "member"> & {
  title: string;
  groupId: string | undefined;
  members: readonly TeamMember[];
}) {
  const locale = useLocale();
  const lead = groupId === LEAD_GROUP_ID;
  return (
    <section aria-label={title} className="flex flex-col gap-1">
      <header className="flex min-h-7 items-center gap-2">
        <GroupMark groupId={groupId} run={row.run} />
        <h3 className="m-0 min-w-0 truncate text-small-body font-medium text-fg-strong">{title}</h3>
        {lead ? null : (
          <span className="text-meta text-subtle tabular-nums">
            {members.length.toLocaleString(locale)}
          </span>
        )}
      </header>
      <ul className="m-0 flex list-none flex-col p-0">
        {members.map(member => (
          <TeamTimelineRow key={member.name} member={member} {...row} />
        ))}
      </ul>
    </section>
  );
}

export interface TeamTimelineViewProps {
  run: TeamRun;
  timeline: TeamTimeline;
  nav: TeamNav;
  now: number;
  defaultMoment?: number;
}

/** The team on one clock: how many worked at once, then every member with its own lane. */
export function TeamTimelineView({
  run,
  timeline,
  nav,
  now,
  defaultMoment,
}: TeamTimelineViewProps) {
  const locale = useLocale();
  const clock = useTeamTimeline({ run, timeline, now, defaultMoment });
  const row = { run, timeline, nav, range: clock.range, moment: clock.moment };
  const lead = run.members.filter(member => member.role === "lead");
  return (
    <div className="flex flex-col gap-6" data-testid="team-timeline">
      <TimelineHead clock={clock} now={now} run={run} />
      {lead.length > 0 ? (
        <TimelineGroup
          groupId={LEAD_GROUP_ID}
          members={lead}
          title={overview.swarm_overview_lead({}, { locale })}
          {...row}
        />
      ) : null}
      {teamSections(run).map(section => (
        <TimelineGroup
          groupId={section.group?.id}
          key={section.group?.id ?? ""}
          members={section.members}
          title={section.group?.title ?? overview.swarm_overview_no_group({}, { locale })}
          {...row}
        />
      ))}
      <p className="sr-only" role="status">
        {clock.held === null ? "" : momentText(clock.held, clock.working.length, locale)}
      </p>
    </div>
  );
}
