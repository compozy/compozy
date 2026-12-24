import { useLocale } from "@compozy/i18n/react";
import { cn } from "@compozy/ui";
import { useState, type ReactNode } from "react";

import { PanelBlockHostContext } from "../../contexts/panel-block-context";
import type { TeamRun, TeamTabId } from "../../lib/team-run/types";
import { SessionPanelFrame } from "../../components/session-panel-frame";
import { TeamHeader } from "../../components/team/team-header";
import { TEAM_FRAME_CLASS, teamTabItem } from "../../components/team/team-tabs";
import { fixtureHost } from "./host";

const ignore = () => undefined;

export interface TeamSceneProps {
  run: TeamRun;
  tab: TeamTabId;
  /** Width of the panel in px. */
  width?: number;
  finishOpen?: boolean;
  children: ReactNode;
}

/** The frame, the header and the tabs of a team panel around one view, from a fixture. */
export function TeamScene({ run, tab, width = 640, finishOpen, children }: TeamSceneProps) {
  const locale = useLocale();
  const [host] = useState(fixtureHost);
  return (
    <PanelBlockHostContext value={host}>
      <div className="h-dvh max-w-full border-r border-line" style={{ width }}>
        <SessionPanelFrame
          activeTab={tab}
          className={TEAM_FRAME_CLASS}
          header={
            <TeamHeader
              defaultFinishOpen={finishOpen}
              onOpenLimits={ignore}
              onSelectRun={ignore}
              run={run}
            />
          }
          icon="network"
          onClose={ignore}
          tabs={run.tabs.map(item => teamTabItem(item, locale))}
          title="Swarm"
        >
          <div
            className={cn(
              "@container/team-panel flex min-w-0 flex-col",
              tab === "messages" ? "min-h-0 flex-1" : "min-h-full flex-[1_0_auto]"
            )}
          >
            {children}
          </div>
        </SessionPanelFrame>
      </div>
    </PanelBlockHostContext>
  );
}
