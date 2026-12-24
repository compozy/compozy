import * as m from "@compozy/i18n/messages/swarm_overview";
import { useLocale } from "@compozy/i18n/react";
import { cn, Skeleton, SkeletonRegion, SkeletonText } from "@compozy/ui";
import { Activity, type ComponentType } from "react";

import { PanelBlockHostContext } from "../../contexts/panel-block-context";
import { usePanelBlockHost } from "../../hooks/use-panel-block-host";
import type { UseTeamNavResult } from "../../hooks/use-team-nav";
import { memberOf } from "../../lib/team-run/identity";
import type { TeamRun, TeamTabId, TeamTabProps } from "../../lib/team-run/types";
import { ActivityTab } from "./activity/activity-tab";
import { ConversationTab } from "./conversation/conversation-tab";
import { MemberView } from "./member/member-view";
import { OverviewTab } from "./overview/overview-tab";
import { TabNotice } from "./parts/tab-notice";
import { TeamTab } from "./team/team-tab";
import { teamTabTitle } from "./team-tabs";

const TAB_VIEW: Record<TeamTabId, ComponentType<TeamTabProps>> = {
  overview: OverviewTab,
  activity: ActivityTab,
  messages: ConversationTab,
  members: TeamTab,
};

/** A tab before its first content. */
function TabSkeleton({ title }: { title: string }) {
  const locale = useLocale();
  return (
    <SkeletonRegion
      className="flex flex-col gap-4 px-4 py-4"
      data-testid="team-tab-loading"
      label={m.swarm_overview_loading_tab({ title }, { locale })}
    >
      <Skeleton className="h-24 w-full rounded-md" />
      <SkeletonText className="w-2/5 text-body" />
      <Skeleton className="h-40 w-full rounded-md" />
    </SkeletonRegion>
  );
}

/** The notice of the program stays with the content of its tab. Without that content, it is alone. */
function TabContent({ tab, ...props }: TeamTabProps & { tab: TeamTabId }) {
  const locale = useLocale();
  const host = usePanelBlockHost();
  const View = TAB_VIEW[tab];
  const info = props.run.tabs.find(entry => entry.id === tab);
  if (info?.status === "loading") return <TabSkeleton title={teamTabTitle(info, locale)} />;
  return (
    <PanelBlockHostContext
      value={{ ...host, actionsDisabled: host.actionsDisabled || info?.status === "stale" }}
    >
      {info?.notice ? <TabNotice text={info.notice} /> : null}
      {info?.status === "cut" ? null : <View {...props} />}
    </PanelBlockHostContext>
  );
}

export interface TeamPanelProps extends Pick<
  UseTeamNavResult,
  "nav" | "member" | "focus" | "closeMember"
> {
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
  const open = member === null ? undefined : memberOf(run, member);
  // The chat scrolls between its filters and its text field. The other views scroll in the frame.
  const fill = tab === "messages" && !open;
  return (
    <div
      className={cn(
        "@container/team-panel flex min-w-0 flex-col",
        fill ? "min-h-0 flex-1" : "min-h-full flex-[1_0_auto]"
      )}
      data-fill={fill || undefined}
    >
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
        <TabContent
          focus={focus?.tab === tab ? focus : undefined}
          nav={nav}
          now={now}
          run={run}
          tab={tab}
        />
      </Activity>
    </div>
  );
}
