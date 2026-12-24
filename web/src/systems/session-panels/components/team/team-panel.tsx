import { Activity, type ComponentType } from "react";

import type { UseTeamNavResult } from "../../hooks/use-team-nav";
import { memberOf } from "../../lib/team-run/identity";
import type { TeamRun, TeamTabId, TeamTabProps } from "../../lib/team-run/types";
import { ActivityTab } from "./activity/activity-tab";
import { ConversationTab } from "./conversation/conversation-tab";
import { MemberView } from "./member/member-view";
import { OverviewTab } from "./overview/overview-tab";
import { TeamTab } from "./team/team-tab";

const TAB_VIEW: Record<TeamTabId, ComponentType<TeamTabProps>> = {
  overview: OverviewTab,
  activity: ActivityTab,
  messages: ConversationTab,
  members: TeamTab,
};

export interface TeamPanelProps extends UseTeamNavResult {
  run: TeamRun;
  tab: TeamTabId;
  now: number;
}

/**
 * The body of the team presentation. Its width is the `team-panel` container: a view gets its second
 * column from 56rem of the panel, not of the window. The tab stays mounted behind a member, so its
 * filters and its selection are still there after Back.
 */
export function TeamPanel({ run, tab, now, nav, member, focus, closeMember }: TeamPanelProps) {
  const View = TAB_VIEW[tab];
  const open = member === null ? undefined : memberOf(run, member);
  return (
    <div className="@container/team-panel flex min-h-full min-w-0 flex-[1_0_auto] flex-col">
      {open ? (
        <MemberView
          from={tab}
          key={open.name}
          member={open}
          nav={nav}
          now={now}
          onBack={closeMember}
          run={run}
        />
      ) : null}
      <Activity mode={open ? "hidden" : "visible"}>
        <View focus={focus?.tab === tab ? focus : undefined} nav={nav} now={now} run={run} />
      </Activity>
    </div>
  );
}
