/**
 * S2 Narrow-split drawer fallback and two-windows synced screens
 * (`_uiux.md` §S2, US-019 AC-6, EC-1):
 * - `NarrowDrawerSplitScreen`: Terminal beside a narrow-by-design (< 900 px) session window
 *   whose panel switches to drawer form purely from its measured window width.
 * - `TwoWindowsSyncedScreen`: two windows of the same session; each window measures its own
 *   width via `ResizeObserver` — below 900 px (e.g. 1396/1440 px split) both render drawer
 *   form, and at 900 px and above (e.g. 2084 px split) both render docked inline form
 *   (>= 420 px min) synced in open state, size, and active tab.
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
import { useSyncTwoWindows } from "../swarm-shared/host/hooks/use-sync-two-windows";
import { swarmPanelSpec } from "../swarm-shared/host/host-example-adapters";
import { ExampleExtensionPanel } from "../swarm-shared/host/host-example-content";
import type { RightRegionActivePanel } from "../swarm-shared/host/host-model";
import { HostRightRegion } from "../swarm-shared/host/host-right-region";
import {
  DEFAULT_HOST_COMPOSER_PLACEHOLDER,
  HostComposer,
} from "../swarm-shared/host/host-session-window";
import { HostSplitDeskShell } from "../swarm-shared/host/host-split-desk-shell";
import { SessionHeadActions } from "../swarm-shared/host/session-head-actions";
import type { SwarmSnapshot } from "../swarm-shared/model";
import type { SwarmTabId } from "../swarm-shared/swarm-tabs";

function WindowTopbarSlot({ value }: { value: TopbarSlotValue }) {
  useTopbarSlot(value);
  return null;
}

function CompactLeadTranscript() {
  return (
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
  );
}

export function NarrowDrawerSplitScreen({ swarm }: { swarm: SwarmSnapshot }) {
  const [activeRightPanel, setActiveRightPanel] =
    useState<RightRegionActivePanel>("ext.swarm.swarm");
  const counts = selectCounts(swarm);
  const spec = swarmPanelSpec(swarm);

  const sessionTopbar: TopbarSlotValue = {
    actions: (
      <SessionHeadActions
        activeRightPanel={activeRightPanel}
        extensionPanels={[spec]}
        onToggleRightPanel={setActiveRightPanel}
        onToggleSideChats={() => toast("Side chats toggled")}
        railOpen={false}
      />
    ),
  };

  return (
    <HostSplitDeskShell
      activeTabId="narrow-drawer-split"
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
            <span>$ go test ./internal/billing/...</span>
            <span className="text-muted-foreground">ok  compozy/internal/billing  0.412s</span>
          </div>
        </OsWindowSurface>
      }
      notifications={counts.needsOperator}
      rightDefaultSizePx={700}
      rightMaxSizePx={820}
      rightWindow={
        <OsWindowSurface
          focused
          glyph={<MessageSquare />}
          leading={<WorkspaceBadge identity={{ kind: "project", name: "compozy" }} variant="chrome" />}
          onClose={() => undefined}
          onUnsplit={() => undefined}
          title={swarm.title}
        >
          <WindowTopbarSlot value={sessionTopbar} />
          <HostRightRegion
            drawerWidth={500}
            onPanelOpenChange={open => {
              if (!open) setActiveRightPanel("none");
            }}
            panel={
              <ExampleExtensionPanel
                onClose={() => setActiveRightPanel("none")}
                swarm={swarm}
              />
            }
            panelOpen={activeRightPanel !== "none"}
            panelTitle={spec.title}
          >
            <CompactLeadTranscript />
          </HostRightRegion>
        </OsWindowSurface>
      }
      sessionBadge={counts.needsOperator}
      tabs={[
        {
          id: "narrow-drawer-split",
          title: `Terminal · ${swarm.title}`,
          glyph: <Network aria-hidden="true" className="size-3.5 text-muted-foreground" />,
          pending: counts.needsOperator,
        },
      ]}
    />
  );
}

function SyncedSessionPane({
  windowId,
  windowLabel,
  focused,
  swarm,
  open,
  sizePercent,
  syncedSizeRevision,
  drawerWidth,
  activeTab,
  onToggleOpen,
  onDockedSizeChange,
  onDrawerWidthChange,
  onTabChange,
}: {
  windowId: string;
  windowLabel: string;
  focused: boolean;
  swarm: SwarmSnapshot;
  open: boolean;
  sizePercent: number;
  syncedSizeRevision: number;
  drawerWidth: number;
  activeTab: SwarmTabId;
  onToggleOpen: (next: boolean) => void;
  onDockedSizeChange: (percent: number, sourceId: string) => void;
  onDrawerWidthChange: (width: number) => void;
  onTabChange: (tab: SwarmTabId) => void;
}) {
  const spec = swarmPanelSpec(swarm);
  const topbar: TopbarSlotValue = {
    actions: (
      <SessionHeadActions
        activeRightPanel={open ? spec.id : "none"}
        extensionPanels={[spec]}
        onToggleRightPanel={next => onToggleOpen(next === spec.id)}
        onToggleSideChats={() => toast("Side chats toggled")}
        railOpen={false}
      />
    ),
  };

  return (
    <OsWindowSurface
      aria-label={windowLabel}
      focused={focused}
      glyph={<MessageSquare />}
      leading={<WorkspaceBadge identity={{ kind: "project", name: "compozy" }} variant="chrome" />}
      onClose={() => undefined}
      onUnsplit={() => undefined}
      title={swarm.title}
    >
      <WindowTopbarSlot value={topbar} />
      <HostRightRegion
        drawerWidth={drawerWidth}
        onDockedSizeChange={percent => onDockedSizeChange(percent, windowId)}
        onDrawerWidthChange={onDrawerWidthChange}
        onPanelOpenChange={onToggleOpen}
        panel={
          <ExampleExtensionPanel
            activeTab={activeTab}
            onClose={() => onToggleOpen(false)}
            onTabChange={onTabChange}
            swarm={swarm}
          />
        }
        panelOpen={open}
        panelTitle={spec.title}
        syncedSizePercent={sizePercent}
        syncedSizeRevision={syncedSizeRevision}
      >
        <CompactLeadTranscript />
      </HostRightRegion>
    </OsWindowSurface>
  );
}

export function TwoWindowsSyncedScreen({ swarm }: { swarm: SwarmSnapshot }) {
  const sync = useSyncTwoWindows({
    open: true,
    sizePercent: 45,
    drawerWidth: 500,
    activeTab: "overview",
  });
  const counts = selectCounts(swarm);

  return (
    <HostSplitDeskShell
      activeTabId="synced-split"
      focusedSide="left"
      leftFlex={1}
      leftWindow={
        <SyncedSessionPane
          activeTab={sync.activeTab as SwarmTabId}
          drawerWidth={sync.drawerWidth}
          focused
          onDockedSizeChange={sync.setDockedSize}
          onDrawerWidthChange={sync.setDrawerWidth}
          onTabChange={sync.setActiveTab}
          onToggleOpen={sync.setOpen}
          open={sync.open}
          sizePercent={sync.sizePercent}
          swarm={swarm}
          syncedSizeRevision={sync.revisionFor("win-1")}
          windowId="win-1"
          windowLabel="Session window 1"
        />
      }
      notifications={counts.needsOperator}
      rightFlex={1}
      rightWindow={
        <SyncedSessionPane
          activeTab={sync.activeTab as SwarmTabId}
          drawerWidth={sync.drawerWidth}
          focused={false}
          onDockedSizeChange={sync.setDockedSize}
          onDrawerWidthChange={sync.setDrawerWidth}
          onTabChange={sync.setActiveTab}
          onToggleOpen={sync.setOpen}
          open={sync.open}
          sizePercent={sync.sizePercent}
          swarm={swarm}
          syncedSizeRevision={sync.revisionFor("win-2")}
          windowId="win-2"
          windowLabel="Session window 2"
        />
      }
      sessionBadge={counts.needsOperator}
      tabs={[
        {
          id: "synced-split",
          title: `${swarm.title} (2 windows)`,
          glyph: <Network aria-hidden="true" className="size-3.5 text-muted-foreground" />,
          pending: counts.needsOperator,
        },
      ]}
    />
  );
}
