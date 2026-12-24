import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_overview";
import { Button, RunTimeline } from "@compozy/ui";
import { ChartBar } from "@compozy/ui/icons";

import { chartSpans } from "../../../lib/team-run/chart-spans";
import { memberCount } from "../../../lib/team-run/format";
import { memberChartColor, memberOf, taskMembers } from "../../../lib/team-run/identity";
import { mostAtOnce } from "../../../lib/team-run/run-facts";
import type { TeamNav, TeamRun, TeamTimeline } from "../../../lib/team-run/types";
import { GroupLegend } from "../parts/group-mark";
import { MemberMark } from "../parts/member-mark";
import { SectionHead } from "../parts/section-head";

export interface RunStoryProps {
  run: TeamRun;
  timeline: TeamTimeline;
  nav: TeamNav;
}

/** How the work ran: one lane for each member. A selected period opens Activity at its start. */
export function RunStory({ run, timeline, nav }: RunStoryProps) {
  const locale = useLocale();
  const lead = run.members.find(member => member.role === "lead")?.name;
  const title = m.swarm_overview_how_it_ran({}, { locale });
  const lanes = timeline.lanes.map(lane => {
    const member = memberOf(run, lane.id);
    return {
      id: lane.id,
      title: lane.title,
      color: memberChartColor(run, lane.id),
      mark: <MemberMark name={lane.id} provider={member?.provider} size={22} />,
      note: member?.role === "lead" ? m.swarm_overview_lead({}, { locale }) : member?.task,
      canOpen: Boolean(member?.part),
    };
  });
  const openSpan = (id: string) => {
    const at = timeline.spans.find(span => span.id === id)?.from;
    nav.openActivity({ view: "timeline", at });
  };
  return (
    <section aria-label={title} className="flex flex-col gap-2" data-testid="team-run-story">
      <SectionHead
        aside={
          <Button
            onClick={() => nav.openActivity({ view: "timeline" })}
            size="sm"
            type="button"
            variant="quiet"
          >
            {m.swarm_overview_play_in_activity({}, { locale })}
          </Button>
        }
        icon={ChartBar}
        title={title}
      />
      <RunTimeline
        lanes={lanes}
        onOpenLane={nav.openMember}
        onSelectSpan={openSpan}
        range={{ from: timeline.from, to: timeline.to }}
        spans={chartSpans(timeline.spans)}
        summary={m.swarm_overview_run_summary(
          {
            members: memberCount(taskMembers(run).length, locale),
            count: mostAtOnce(timeline, lead).toLocaleString(locale),
          },
          { locale }
        )}
        title={m.swarm_overview_all_members({}, { locale })}
      />
      <GroupLegend run={run} />
    </section>
  );
}
