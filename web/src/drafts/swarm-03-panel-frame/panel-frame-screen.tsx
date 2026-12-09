/**
 * S2 Panel frame and right-region exclusivity screen (`_uiux.md` §S2, US-019, ADR-011).
 * Covers default 45%, min 420 px, max 75%, side-chat drawer beside panel, narrow-split
 * drawer fallback, switching from Changes panel (mutual exclusivity), and two synced windows.
 */
import { Network } from "@compozy/ui/icons";
import { useState } from "react";

import { LEAD_TRANSCRIPT_TURNS } from "../swarm-shared/fixtures/sessions";
import { selectCounts } from "../swarm-shared/fixtures/selectors";
import { HostChangesStandIn } from "../swarm-shared/host/host-changes-standin";
import {
  adaptSwarmToRailProps,
  swarmPanelSpec,
} from "../swarm-shared/host/host-example-adapters";
import { ExampleExtensionPanel } from "../swarm-shared/host/host-example-content";
import type { RightRegionActivePanel } from "../swarm-shared/host/host-model";
import {
  DEFAULT_HOST_COMPOSER_PLACEHOLDER,
  HostSessionWindow,
} from "../swarm-shared/host/host-session-window";
import { HostSideChatDrawer } from "../swarm-shared/host/host-side-chat-drawer";
import type { SwarmSnapshot } from "../swarm-shared/model";
import type { PanelSizePreset } from "../swarm-shared/right-region";
import {
  NarrowDrawerSplitScreen,
  TwoWindowsSyncedScreen,
} from "./panel-frame-split-screens";

export interface PanelFramePreset {
  swarm: SwarmSnapshot;
  mode: "default" | "min" | "max" | "with-side-chat" | "drawer" | "from-review" | "two-windows";
}

function panelSizeForMode(mode: PanelFramePreset["mode"]): PanelSizePreset {
  if (mode === "min") return "min";
  if (mode === "max") return "max";
  if (mode === "with-side-chat") return 440;
  return "default";
}

export function PanelFrameScreen({ preset }: { preset: PanelFramePreset }) {
  const [activeRightPanel, setActiveRightPanel] = useState<RightRegionActivePanel>(
    preset.mode === "from-review" ? "review" : "ext.swarm.swarm"
  );
  const [sideChatOpen, setSideChatOpen] = useState(preset.mode === "with-side-chat");

  if (preset.mode === "drawer") {
    return <NarrowDrawerSplitScreen swarm={preset.swarm} />;
  }
  if (preset.mode === "two-windows") {
    return <TwoWindowsSyncedScreen swarm={preset.swarm} />;
  }

  const counts = selectCounts(preset.swarm);
  const spec = swarmPanelSpec(preset.swarm);
  const railProps = adaptSwarmToRailProps(preset.swarm, { defaultExpanded: false });
  const isReviewOpen = activeRightPanel === "review";

  return (
    <HostSessionWindow
      activeRightPanel={activeRightPanel}
      composerPlaceholder={DEFAULT_HOST_COMPOSER_PLACEHOLDER}
      extensionPanels={[spec]}
      notifications={counts.needsOperator}
      onToggleRightPanel={setActiveRightPanel}
      onToggleSideChats={() => setSideChatOpen(prev => !prev)}
      panelSize={panelSizeForMode(preset.mode)}
      rail={railProps}
      railClosed={preset.mode === "max" || preset.mode === "with-side-chat"}
      rightPanelNode={
        isReviewOpen ? (
          <HostChangesStandIn onClose={() => setActiveRightPanel("none")} />
        ) : (
          <ExampleExtensionPanel
            onClose={() => setActiveRightPanel("none")}
            swarm={preset.swarm}
          />
        )
      }
      rightPanelTitle={isReviewOpen ? "Changes" : spec.title}
      sessionBadge={counts.needsOperator}
      sessionIcon={<Network aria-hidden="true" className="size-3.5 text-muted-foreground" />}
      sessionTitle={preset.swarm.title}
      sideChatsCount={preset.mode === "with-side-chat" ? 3 : 0}
      sideChatsOpen={sideChatOpen}
      sideDrawer={
        <HostSideChatDrawer onHide={() => setSideChatOpen(false)} open={sideChatOpen} />
      }
      transcriptTurns={LEAD_TRANSCRIPT_TURNS}
      transcriptWorkingLabel="Lead"
    />
  );
}
