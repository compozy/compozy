/**
 * S3 Panel host states screen (`_uiux.md` §S3, US-029 EC-3, US-032, US-033):
 * opening skeleton, open timeout with Retry, provider crashed (last good content dimmed),
 * reconnecting (no band), protocol major mismatch, missing capability, unsupported block
 * placeholder, invalid block error, and extension disabled while open.
 */
import { Network, Unplug } from "@compozy/ui/icons";
import { useState } from "react";

import { Marker, toast } from "@compozy/ui";

import { LEAD_TRANSCRIPT_TURNS, type LeadTranscriptTurn } from "../swarm-shared/fixtures/sessions";
import { selectCounts } from "../swarm-shared/fixtures/selectors";
import { useHostPanelRecovery } from "../swarm-shared/host/hooks/use-host-panel-recovery";
import { HostChangesStandIn } from "../swarm-shared/host/host-changes-standin";
import {
  adaptSwarmToRailProps,
  swarmPanelSpec,
} from "../swarm-shared/host/host-example-adapters";
import {
  ExampleExtensionPanel,
  useExamplePanelFrameSlots,
} from "../swarm-shared/host/host-example-content";
import type { HostPanelStateKind, RightRegionActivePanel } from "../swarm-shared/host/host-model";
import {
  HostInvalidBlock,
  HostUnsupportedBlock,
} from "../swarm-shared/host/host-panel-state-blocks";
import { HostPanelStateView } from "../swarm-shared/host/host-panel-states";
import {
  DEFAULT_HOST_COMPOSER_PLACEHOLDER,
  HostSessionWindow,
} from "../swarm-shared/host/host-session-window";
import type { SwarmSnapshot } from "../swarm-shared/model";

export interface PanelStatesPreset {
  swarm: SwarmSnapshot;
  kind: HostPanelStateKind;
}

const DISABLED_TRANSCRIPT_TURNS: readonly LeadTranscriptTurn[] = [
  {
    id: "turn-disabled-1",
    role: "user",
    text: "/swarm Move invoices and payments to the new ledger tables with no downtime.",
  },
  {
    id: "turn-disabled-2",
    role: "agent",
    text: "Started **Billing table migration** with 7 live members across Schema and Rollout.",
  },
];

export function PanelStatesScreen({ preset }: { preset: PanelStatesPreset }) {
  const recovery = useHostPanelRecovery(preset.kind);
  const isDisabled = recovery.kind === "disabled";
  const [activeRightPanel, setActiveRightPanel] = useState<RightRegionActivePanel>(
    isDisabled ? "none" : "ext.swarm.swarm"
  );

  const counts = selectCounts(preset.swarm);
  const spec = swarmPanelSpec(preset.swarm);
  const railProps = adaptSwarmToRailProps(preset.swarm, {
    defaultExpanded: false,
    plainParent: isDisabled,
    parentBadgeOverride: isDisabled ? "idle" : undefined,
  });
  const frameSlots = useExamplePanelFrameSlots(preset.swarm);
  const isReviewOpen = activeRightPanel === "review";

  const handleRetry = () => {
    recovery.retry();
    toast(`${spec.title} panel reconnected.`);
  };

  const middleOverride =
    recovery.kind === "unsupported-block" ? (
      <HostUnsupportedBlock blockType="heatmap_v2" extensionName={spec.extensionName} />
    ) : recovery.kind === "invalid-block" ? (
      <HostInvalidBlock
        blockType="sparkline"
        expected="an array of numbers"
        fieldPath="blocks[1].points"
        onRetry={handleRetry}
        received='"invalid"'
      />
    ) : undefined;

  const panelNode = isReviewOpen ? (
    <HostChangesStandIn onClose={() => setActiveRightPanel("none")} />
  ) : (
    <HostPanelStateView
      activePanelTab={frameSlots.activePanelTab}
      extensionName={spec.extensionName}
      kind={recovery.kind}
      loadedPanel={
        <ExampleExtensionPanel
          middleBlockOverride={middleOverride}
          onClose={() => setActiveRightPanel("none")}
          swarm={preset.swarm}
        />
      }
      onClose={() => setActiveRightPanel("none")}
      onPanelTabChange={frameSlots.onPanelTabChange}
      onRetry={handleRetry}
      panelBody={frameSlots.panelBody}
      panelHeader={frameSlots.panelHeader}
      panelIcon={spec.icon}
      panelTabs={frameSlots.panelTabs}
      panelTitle={spec.title}
    />
  );

  return (
    <HostSessionWindow
      activeRightPanel={isDisabled ? "none" : activeRightPanel}
      composerPlaceholder={DEFAULT_HOST_COMPOSER_PLACEHOLDER}
      extensionPanels={isDisabled ? [] : [spec]}
      notifications={isDisabled ? 0 : counts.needsOperator}
      onToggleRightPanel={setActiveRightPanel}
      onToggleSideChats={() => toast("Side chats toggled")}
      rail={railProps}
      rightPanelNode={panelNode}
      rightPanelTitle={isReviewOpen ? "Changes" : spec.title}
      sessionBadge={isDisabled ? 0 : counts.needsOperator}
      sessionIcon={
        isDisabled ? undefined : (
          <Network aria-hidden="true" className="size-3.5 text-muted-foreground" />
        )
      }
      sessionTitle={preset.swarm.title}
      transcriptNotice={
        isDisabled ? (
          <Marker
            data-testid="host-panel-disabled-notice"
            icon={<Unplug aria-hidden="true" />}
            tone="neutral"
          >
            The {spec.title} panel closed because the {spec.extensionName} extension was disabled.
          </Marker>
        ) : undefined
      }
      transcriptTurns={isDisabled ? DISABLED_TRANSCRIPT_TURNS : LEAD_TRANSCRIPT_TURNS}
      transcriptWorkingLabel={isDisabled ? null : "Lead"}
    />
  );
}
