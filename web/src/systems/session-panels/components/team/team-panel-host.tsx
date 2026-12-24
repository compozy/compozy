import { useLocale } from "@compozy/i18n/react";
import { cn } from "@compozy/ui";
import type { ReactNode } from "react";

import { TeamPartsContext } from "../../contexts/team-parts-context";
import type { PanelHostView } from "../../hooks/use-panel-host-view";
import { useTeamNav } from "../../hooks/use-team-nav";
import { useTeamNow } from "../../hooks/use-team-now";
import { useTeamParts } from "../../hooks/use-team-parts";
import { panelTabItem } from "../../lib/panel-tree";
import { teamLimitsForm } from "../../lib/team-run/to-team-run";
import type { TeamRun } from "../../lib/team-run/types";
import { isTeamTabId } from "../../lib/team-run/wire";
import type { PanelTree } from "../../types";
import { PanelBlockDialog } from "../blocks/panel-block-dialog";
import { SessionPanelFrame, type SessionPanelFrameProps } from "../session-panel-frame";
import { PanelDimmed, PanelHeaderSlot } from "../session-panel-states";
import { TeamNews } from "./parts/team-news";
import { TeamHeader } from "./team-header";
import { TeamPanel, type TeamPanelProps } from "./team-panel";
import { TEAM_FRAME_CLASS, teamTabItem } from "./team-tabs";

/** The program answers a new selection in the history with the tree of that swarm. */
const HISTORY_HANDLER = "filter";

/** Only the body follows the clock. The frame and the header draw again with a new tree only. */
function LiveTeamPanel(props: Omit<TeamPanelProps, "now">) {
  const now = useTeamNow(props.run, props.tab);
  return <TeamPanel {...props} now={now} />;
}

export interface TeamPanelHostProps {
  run: TeamRun;
  tree: PanelTree;
  view: PanelHostView;
  frame: Pick<
    SessionPanelFrameProps,
    "title" | "icon" | "onClose" | "titleAccessory" | "className"
  >;
  /** The program stopped. The last tree stays, and it is not active. */
  crash?: ReactNode;
  /** The selected tab in the standard renderer. */
  children: ReactNode;
}

/**
 * The team presentation of a live panel. A tab that has no team view keeps its place in the row and
 * uses the standard renderer. Mount it again for another swarm.
 */
export function TeamPanelHost({ run, tree, view, frame, crash, children }: TeamPanelHostProps) {
  const locale = useLocale();
  const { connection, currentTab, host } = view;
  const { state, viewSession } = connection;
  const parts = useTeamParts({
    view: state.phase === "open" ? viewSession : undefined,
    tree,
    send: connection.trySendEvent,
  });
  const form = teamLimitsForm(state.heldTabs.tabs.get("overview"));
  const { limitsOpen, closeLimits, leaveViews, ...navigation } = useTeamNav({
    selectTab: view.selectTab,
    openSession: host.onOpenSession,
    hasLimits: form !== undefined && run.state !== "finished" && run.pauseCause !== "finishing",
  });
  const { nav } = navigation;
  const selected = run.tabs.find(tab => tab.id === currentTab?.id);
  const body =
    selected && selected.status !== "standard" ? (
      <LiveTeamPanel {...navigation} run={run} tab={selected.id} />
    ) : (
      children
    );
  return (
    <TeamPartsContext value={parts}>
      <SessionPanelFrame
        {...frame}
        activeTab={currentTab?.id}
        className={cn(TEAM_FRAME_CLASS, frame.className)}
        header={
          <PanelHeaderSlot
            crash={crash}
            header={
              <TeamHeader
                onOpenLimits={nav.openLimits}
                onSelectRun={
                  state.handlers.includes(HISTORY_HANDLER)
                    ? id => connection.sendEvent(HISTORY_HANDLER, ["history", id])
                    : undefined
                }
                run={run}
              />
            }
          />
        }
        onTabChange={tab => {
          if (isTeamTabId(tab)) {
            nav.openTab(tab);
            return;
          }
          leaveViews();
          view.selectTab(tab);
        }}
        tabs={view.tabs.map(tab => {
          const info = run.tabs.find(entry => entry.id === tab.id);
          return info ? teamTabItem(info, locale) : panelTabItem(tab);
        })}
      >
        {crash ? (
          <PanelDimmed className="flex min-h-0 flex-[1_0_auto] flex-col has-[[data-fill]]:flex-1">
            {body}
          </PanelDimmed>
        ) : (
          body
        )}
      </SessionPanelFrame>
      <TeamNews run={run} />
      {limitsOpen && form && selected?.id === "overview" && selected.status === "ready" ? (
        <PanelBlockDialog block={form} onClose={closeLimits} />
      ) : null}
    </TeamPartsContext>
  );
}
