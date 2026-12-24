import { useLocale } from "@compozy/i18n/react";
import { cn } from "@compozy/ui";
import { useState, type ReactNode } from "react";

import { PanelBlockList } from "../../components/blocks/panel-block-view";
import { PanelActionConfirm } from "../../components/panel-action-confirm";
import { PanelBlockHostContext, type PanelBlockHost } from "../../contexts/panel-block-context";
import type { TeamRun, TeamTabId } from "../../lib/team-run/types";
import type { PanelAction } from "../../types";
import { SessionPanelFrame } from "../../components/session-panel-frame";
import { TeamHeader } from "../../components/team/team-header";
import { TEAM_FRAME_CLASS, teamTabItem } from "../../components/team/team-tabs";
import { fixtureHost } from "./host";

const ignore = () => undefined;

/** The state of the actions at the start of a scene. */
export interface SceneActions {
  /** The confirmation of this action is open. */
  confirming?: PanelAction;
  failed?: { actionId: string; message: string };
}

/** A host with the block renderers of the panel. An action with a confirmation opens it first. */
function sceneHost({ confirming, failed }: SceneActions = {}): PanelBlockHost {
  const host = fixtureHost({ renderBlocks: blocks => <PanelBlockList blocks={blocks} /> });
  const { trigger } = host.actions;
  const confirm = (action: PanelAction) => trigger.confirmRequested({ action, revision: "" });
  if (confirming) confirm(confirming);
  if (failed) {
    const { actionId, message } = failed;
    trigger.failed({ actionId, failure: { kind: "failed", message } });
  }
  return {
    ...host,
    runAction: async (action, options) => {
      if (!action.confirm || options?.confirmed) return true;
      confirm(action);
      return false;
    },
  };
}

export interface TeamSceneProps {
  run: TeamRun;
  tab: TeamTabId;
  /** Width of the panel in px. */
  width?: number;
  finishOpen?: boolean;
  historyOpen?: boolean;
  actions?: SceneActions;
  children: ReactNode;
}

/** The frame, the header and the tabs of a team panel around one view, from a fixture. */
export function TeamScene({
  run,
  tab,
  width = 640,
  finishOpen,
  historyOpen,
  actions,
  children,
}: TeamSceneProps) {
  const locale = useLocale();
  const [host] = useState(() => sceneHost(actions));
  const closeConfirm = () => host.actions.trigger.confirmClosed();
  return (
    <PanelBlockHostContext value={host}>
      <div className="h-dvh max-w-full border-r border-line" style={{ width }}>
        <SessionPanelFrame
          activeTab={tab}
          className={TEAM_FRAME_CLASS}
          header={
            <TeamHeader
              defaultFinishOpen={finishOpen}
              defaultHistoryOpen={historyOpen}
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
      <PanelActionConfirm
        actions={{ store: host.actions, confirm: closeConfirm, cancelConfirm: closeConfirm }}
      />
    </PanelBlockHostContext>
  );
}
