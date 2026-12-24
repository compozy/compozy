import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_team";
import { cn, PillGroup } from "@compozy/ui";
import { ChartBar, ListTree, type LucideIcon } from "@compozy/ui/icons";
import { useState } from "react";

import { memberCount } from "../../../lib/team-run/format";
import { taskMembers } from "../../../lib/team-run/identity";
import type { TeamTabProps } from "../../../lib/team-run/types";
import { isOver } from "../../../lib/team-run/work-state";
import { WaitsChart } from "../overview/waits-chart";
import { TeamGroups } from "./team-groups";
import { TeamTimelineView } from "./team-timeline";

export type TeamLayout = "groups" | "timeline";

function LayoutLabel({ icon: Icon, text }: { icon: LucideIcon; text: string }) {
  return (
    <span className="flex items-center gap-1.5">
      <Icon aria-hidden="true" className="size-3.5" />
      {text}
    </span>
  );
}

export interface TeamViewProps extends TeamTabProps {
  defaultLayout?: TeamLayout;
  /** The moment that the timeline holds when it opens. */
  defaultMoment?: number;
}

/** Team: the lead with its groups and members, or the same team on one clock. */
export function TeamTab({ run, nav, now, defaultLayout = "groups", defaultMoment }: TeamViewProps) {
  const locale = useLocale();
  const [layout, setLayout] = useState<TeamLayout>(defaultLayout);
  const members = taskMembers(run);
  const finished = run.state === "finished";
  const timeline = run.team?.run;
  const waits = finished ? [] : (run.team?.waits ?? []);

  if (members.length === 0) {
    return (
      <p className="m-0 px-5 py-6 text-small-body text-muted-foreground" data-testid="team-members">
        {finished ? m.swarm_team_no_members({}, { locale }) : m.swarm_team_planning({}, { locale })}
      </p>
    );
  }

  const working = members.filter(member => member.state === "working").length;
  // A run that ended has nothing live for the cards, so its members are on the clock.
  const onClock = timeline && (finished || layout === "timeline");
  return (
    <section
      className="flex flex-col gap-5 px-5 py-5 @min-[56rem]/team-panel:px-8 @min-[56rem]/team-panel:py-7"
      data-testid="team-members"
    >
      {finished ? null : (
        <div className="flex min-h-7 flex-wrap items-center justify-between gap-x-4 gap-y-2">
          <p className="m-0 text-small-body text-muted-foreground tabular-nums">
            <span className="font-medium text-fg-strong">
              {memberCount(members.filter(member => !isOver(member)).length, locale)}
            </span>{" "}
            {m.swarm_team_in_team({ count: working.toLocaleString(locale) }, { locale })}
          </p>
          {timeline ? (
            <PillGroup
              aria-label={m.swarm_team_layout({}, { locale })}
              items={[
                {
                  value: "groups",
                  label: (
                    <LayoutLabel
                      icon={ListTree}
                      text={m.swarm_team_layout_groups({}, { locale })}
                    />
                  ),
                },
                {
                  value: "timeline",
                  label: (
                    <LayoutLabel
                      icon={ChartBar}
                      text={m.swarm_team_layout_timeline({}, { locale })}
                    />
                  ),
                },
              ]}
              onChange={setLayout}
              size="sm"
              value={layout}
            />
          ) : null}
        </div>
      )}
      {onClock ? (
        <TeamTimelineView
          defaultMoment={defaultMoment}
          nav={nav}
          now={now}
          run={run}
          timeline={timeline}
        />
      ) : (
        <div
          className={cn(
            "flex flex-col gap-7",
            waits.length > 0 &&
              "@min-[64rem]/team-panel:grid @min-[64rem]/team-panel:grid-cols-[minmax(0,1fr)_19rem] @min-[64rem]/team-panel:items-start @min-[64rem]/team-panel:gap-8"
          )}
        >
          {waits.length > 0 ? (
            <div className="min-w-0 @min-[64rem]/team-panel:order-last">
              <WaitsChart nav={nav} now={now} run={run} waits={waits} />
            </div>
          ) : null}
          <TeamGroups nav={nav} now={now} run={run} />
        </div>
      )}
    </section>
  );
}
