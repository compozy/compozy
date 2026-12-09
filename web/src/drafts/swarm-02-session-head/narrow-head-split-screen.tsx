/**
 * S1 Narrow-window split screen (`_uiux.md` §S1 `narrow`):
 * Terminal beside a narrow-by-design session window whose head collapses panel toggles
 * into an accessible overflow menu while preserving the attention signal on the trigger.
 */
import { MessageSquare, Network, Terminal } from "@compozy/ui/icons";
import { useState } from "react";

import { toast, useTopbarSlot, type TopbarSlotValue } from "@compozy/ui";

import { OsWindowSurface } from "@/systems/os/components/os-window-surface";
import { WorkspaceBadge } from "@/systems/workspace/components/workspace-badge";

import {
  AgentTurn,
  TranscriptColumn,
  UserTurn,
  WorkingLine,
} from "../always-on-agents-shared/transcript";
import { LEAD_TRANSCRIPT_TURNS } from "../swarm-shared/fixtures/sessions";
import { selectCounts } from "../swarm-shared/fixtures/selectors";
import { HostChangesStandIn } from "../swarm-shared/host/host-changes-standin";
import {
  ExampleExtensionPanel,
  SecondaryExtensionPanel,
} from "../swarm-shared/host/host-example-content";
import type { ExtensionPanelSpec, RightRegionActivePanel } from "../swarm-shared/host/host-model";
import {
  DEFAULT_HOST_COMPOSER_PLACEHOLDER,
  HostComposer,
} from "../swarm-shared/host/host-session-window";
import { HostSplitDeskShell } from "../swarm-shared/host/host-split-desk-shell";
import { SessionHeadActions } from "../swarm-shared/host/session-head-actions";
import type { SwarmSnapshot } from "../swarm-shared/model";

function NarrowTopbarPublisher({ value }: { value: TopbarSlotValue }) {
  useTopbarSlot(value);
  return null;
}

function NarrowHeadWindowBody({
  swarm,
  topbar,
  activeRightPanel,
  onClosePanel,
}: {
  swarm: SwarmSnapshot;
  topbar: TopbarSlotValue;
  activeRightPanel: RightRegionActivePanel;
  onClosePanel: () => void;
}) {
  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
      <NarrowTopbarPublisher value={topbar} />
      {activeRightPanel === "ext.swarm.swarm" ? (
        <ExampleExtensionPanel onClose={onClosePanel} swarm={swarm} />
      ) : activeRightPanel === "ext.metrics.trace" ? (
        <SecondaryExtensionPanel onClose={onClosePanel} />
      ) : activeRightPanel === "review" ? (
        <HostChangesStandIn onClose={onClosePanel} />
      ) : (
        <>
          <TranscriptColumn className="px-4 py-4">
            {LEAD_TRANSCRIPT_TURNS.map(turn =>
              turn.role === "user" ? (
                <UserTurn key={turn.id}>{turn.text}</UserTurn>
              ) : (
                <AgentTurn key={turn.id}>{turn.text}</AgentTurn>
              )
            )}
            <WorkingLine who="Lead" />
          </TranscriptColumn>
          <HostComposer placeholder={DEFAULT_HOST_COMPOSER_PLACEHOLDER} />
        </>
      )}
    </div>
  );
}

export function NarrowHeadSplitScreen({
  swarm,
  panels,
}: {
  swarm: SwarmSnapshot;
  panels: readonly ExtensionPanelSpec[];
}) {
  const [activeRightPanel, setActiveRightPanel] = useState<RightRegionActivePanel>("none");
  const counts = selectCounts(swarm);

  const narrowTopbar: TopbarSlotValue = {
    actions: (
      <SessionHeadActions
        activeRightPanel={activeRightPanel}
        defaultOverflowOpen
        extensionPanels={panels}
        narrowMode
        onToggleRightPanel={setActiveRightPanel}
        onToggleSideChats={() => toast("Side chats toggled")}
        railOpen={false}
        sideChatsCount={2}
      />
    ),
  };

  return (
    <HostSplitDeskShell
      activeTabId="split-tab"
      leftWindow={
        <OsWindowSurface
          focused={false}
          glyph={<Terminal />}
          leading={<WorkspaceBadge identity={{ kind: "project", name: "compozy" }} variant="chrome" />}
          onClose={() => undefined}
          onUnsplit={() => undefined}
          title="Terminal"
        >
          <div className="flex min-h-0 flex-1 flex-col gap-1.5 bg-terminal-bg p-4 font-mono text-terminal text-terminal-fg">
            <span className="text-terminal-ansi-2">
              ~/Dev/compozy/compozy (feat/billing-ledger)
            </span>
            <span>$ compozy session panel list sess-sw-lead -o json</span>
            <span className="text-muted-foreground">
              {`{"panels":[{"id":"ext.metrics.trace","title":"Trace","badge":{"count":2}},{"id":"ext.swarm.swarm","title":"Swarm","badge":{"count":1,"tone":"attention"}}]}`}
            </span>
          </div>
        </OsWindowSurface>
      }
      notifications={counts.needsOperator}
      rightDefaultSizePx={540}
      rightMaxSizePx={640}
      rightWindow={
        <OsWindowSurface
          focused
          glyph={<MessageSquare />}
          leading={<WorkspaceBadge identity={{ kind: "project", name: "compozy" }} variant="chrome" />}
          onClose={() => undefined}
          onUnsplit={() => undefined}
          title={swarm.title}
        >
          <NarrowHeadWindowBody
            activeRightPanel={activeRightPanel}
            onClosePanel={() => setActiveRightPanel("none")}
            swarm={swarm}
            topbar={narrowTopbar}
          />
        </OsWindowSurface>
      }
      sessionBadge={counts.needsOperator}
      tabs={[
        {
          id: "split-tab",
          title: `Terminal · ${swarm.title}`,
          glyph: <Network aria-hidden="true" className="size-3.5 text-muted-foreground" />,
          pending: counts.needsOperator,
        },
      ]}
    />
  );
}
