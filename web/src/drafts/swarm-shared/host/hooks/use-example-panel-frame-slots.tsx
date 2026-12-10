import { useState } from "react";

import { selectCounts } from "../../fixtures/selectors";
import type { SwarmSnapshot } from "../../model";
import type { PanelFrameTab } from "../../panel-frame";
import { SwarmHeader } from "../../swarm-header";
import { swarmPanelTabs, type SwarmTabId } from "../../swarm-tabs";
import { ExampleTabContent } from "../host-example-content";

/** Header, tabs, and body slots wired into `PanelFrame` for `crashed` and `reconnecting`. */
export function useExamplePanelFrameSlots(swarm: SwarmSnapshot) {
  const [tab, setTab] = useState<SwarmTabId>("overview");
  const counts = selectCounts(swarm);
  const tabs: readonly PanelFrameTab<string>[] = swarmPanelTabs({
    unreadMessages: swarm.unreadMessages,
    liveMembers: counts.live,
  });

  return {
    panelHeader: <SwarmHeader density={tab === "overview" ? "full" : "condensed"} swarm={swarm} />,
    panelTabs: tabs,
    activePanelTab: tab,
    onPanelTabChange: (next: string) => setTab(next as SwarmTabId),
    panelBody: <ExampleTabContent swarm={swarm} tab={tab} />,
  };
}
