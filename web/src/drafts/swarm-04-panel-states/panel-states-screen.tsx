/**
 * S3 Panel host states screen (`_uiux.md` §S3, US-029 EC-3, US-032, US-033):
 * opening skeleton, open timeout with Retry, provider crashed (last good content dimmed),
 * reconnecting (no band), protocol major mismatch, missing capability, unsupported block
 * placeholder, invalid block error, and extension disabled while open.
 */
import { Network, Unplug } from "@compozy/ui/icons";
import { useState, type ReactNode } from "react";

import { Marker, toast } from "@compozy/ui";

import { LEAD_TRANSCRIPT_TURNS, type LeadTranscriptTurn } from "../swarm-shared/fixtures/sessions";
import { selectCounts } from "../swarm-shared/fixtures/selectors";
import { useHostPanelRecovery } from "../swarm-shared/host/hooks/use-host-panel-recovery";
import { HostChangesStandIn } from "../swarm-shared/host/host-changes-standin";
import { adaptSwarmToRailProps, swarmPanelSpec } from "../swarm-shared/host/host-example-adapters";
import { useExamplePanelFrameSlots } from "../swarm-shared/host/hooks/use-example-panel-frame-slots";
import { ExampleExtensionPanel } from "../swarm-shared/host/host-example-content";
import type {
  ExtensionPanelSpec,
  HostPanelStateKind,
  RightRegionActivePanel,
} from "../swarm-shared/host/host-model";
import {
  HostInvalidBlock,
  HostUnsupportedBlock,
} from "../swarm-shared/host/host-panel-state-blocks";
import { HostPanelStateView } from "../swarm-shared/host/host-panel-states";
import { HostSessionWindow } from "../swarm-shared/host/host-session-window";
import { DEFAULT_HOST_COMPOSER_PLACEHOLDER } from "../swarm-shared/host/host-window-constants";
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

/** The block that replaces the panel's middle block in the block-error states. */
function middleOverrideFor(
  kind: HostPanelStateKind,
  extensionName: string,
  onRetry: () => void
): ReactNode | undefined {
  if (kind === "unsupported-block") {
    return <HostUnsupportedBlock blockType="heatmap_v2" extensionName={extensionName} />;
  }
  if (kind === "invalid-block") {
    return (
      <HostInvalidBlock
        blockType="sparkline"
        expected="an array of numbers"
        fieldPath="blocks[1].points"
        onRetry={onRetry}
        received='"invalid"'
      />
    );
  }
  return undefined;
}

/**
 * Session window props that change once the extension is disabled: the panel, badges, and
 * working line go away, and a transcript notice explains why.
 */
function windowStateProps(isDisabled: boolean, spec: ExtensionPanelSpec, needsOperator: number) {
  if (!isDisabled) {
    return {
      extensionPanels: [spec],
      notifications: needsOperator,
      sessionBadge: needsOperator,
      sessionIcon: <Network aria-hidden="true" className="size-3.5 text-muted-foreground" />,
      transcriptNotice: undefined,
      transcriptTurns: LEAD_TRANSCRIPT_TURNS,
      transcriptWorkingLabel: "Lead",
    };
  }
  return {
    extensionPanels: [],
    notifications: 0,
    sessionBadge: 0,
    sessionIcon: undefined,
    transcriptNotice: (
      <Marker
        data-testid="host-panel-disabled-notice"
        icon={<Unplug aria-hidden="true" />}
        tone="neutral"
      >
        The {spec.title} panel closed because the {spec.extensionName} extension was disabled.
      </Marker>
    ),
    transcriptTurns: DISABLED_TRANSCRIPT_TURNS,
    transcriptWorkingLabel: null,
  };
}

function PanelStatesRightPanel({
  swarm,
  frameSlots,
  spec,
  kind,
  reviewOpen,
  onClose,
  onRetry,
}: {
  swarm: SwarmSnapshot;
  frameSlots: ReturnType<typeof useExamplePanelFrameSlots>;
  spec: ExtensionPanelSpec;
  kind: HostPanelStateKind;
  reviewOpen: boolean;
  onClose: () => void;
  onRetry: () => void;
}) {
  if (reviewOpen) return <HostChangesStandIn onClose={onClose} />;
  return (
    <HostPanelStateView
      activePanelTab={frameSlots.activePanelTab}
      extensionName={spec.extensionName}
      kind={kind}
      loadedPanel={
        <ExampleExtensionPanel
          middleBlockOverride={middleOverrideFor(kind, spec.extensionName, onRetry)}
          onClose={onClose}
          swarm={swarm}
        />
      }
      onClose={onClose}
      onPanelTabChange={frameSlots.onPanelTabChange}
      onRetry={onRetry}
      panelBody={frameSlots.panelBody}
      panelHeader={frameSlots.panelHeader}
      panelIcon={spec.icon}
      panelTabs={frameSlots.panelTabs}
      panelTitle={spec.title}
    />
  );
}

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
    toast.message(`${spec.title} panel reconnected.`);
  };

  return (
    <HostSessionWindow
      {...windowStateProps(isDisabled, spec, counts.needsOperator)}
      activeRightPanel={isDisabled ? "none" : activeRightPanel}
      composerPlaceholder={DEFAULT_HOST_COMPOSER_PLACEHOLDER}
      onToggleRightPanel={setActiveRightPanel}
      onToggleSideChats={() => toast.message("Side chats toggled")}
      rail={railProps}
      rightPanelNode={
        <PanelStatesRightPanel
          frameSlots={frameSlots}
          kind={recovery.kind}
          onClose={() => setActiveRightPanel("none")}
          onRetry={handleRetry}
          reviewOpen={isReviewOpen}
          spec={spec}
          swarm={preset.swarm}
        />
      }
      rightPanelTitle={isReviewOpen ? "Changes" : spec.title}
      sessionTitle={preset.swarm.title}
    />
  );
}
