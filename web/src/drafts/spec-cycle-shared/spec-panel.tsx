import { useState, type ReactNode } from "react";

import type { LaneTabsItem } from "@compozy/ui";

import { SessionPanelFrame } from "@/systems/session-panels/components/session-panel-frame";

import { goToDraft } from "./go-to-state";
import type { SpecCycleSnapshot, SpecCycleTabId } from "./model";
import { SpecCycleHeader } from "./spec-header";

const TAB_TO_DRAFT: Record<SpecCycleTabId, string> = {
  overview: "spec-cycle-01-overview",
  slices: "spec-cycle-02-slices",
  activity: "spec-cycle-03-activity",
  integration: "spec-cycle-04-integration",
  review: "spec-cycle-05-review",
  delivery: "spec-cycle-06-delivery",
};

export interface SpecCyclePanelProps {
  snapshot: SpecCycleSnapshot;
  activeTab: SpecCycleTabId;
  onTabChange?: (tab: SpecCycleTabId) => void;
  onClose: () => void;
  onOpenFiles: () => void;
  titleAccessory?: ReactNode;
  children: ReactNode;
}

/**
 * Quiet tab strip: plain everyday labels, showing numeric counts only on tabs that
 * carry unresolved issues (open review blockers or failing checks).
 */
function buildPanelTabs(snapshot: SpecCycleSnapshot): readonly LaneTabsItem<SpecCycleTabId>[] {
  const redChecks = snapshot.delivery.checksFailed;
  const openBlockers = snapshot.delivery.openBlockers;

  return [
    { value: "overview", label: "Overview", testId: "spec-tab-overview" },
    { value: "slices", label: "Parts", testId: "spec-tab-slices" },
    { value: "activity", label: "Activity", testId: "spec-tab-activity" },
    { value: "integration", label: "Integration", testId: "spec-tab-integration" },
    {
      value: "review",
      label: "Review",
      count: openBlockers > 0 ? openBlockers : undefined,
      testId: "spec-tab-review",
    },
    {
      value: "delivery",
      label: "Delivery",
      count: redChecks > 0 ? redChecks : undefined,
      testId: "spec-tab-delivery",
    },
  ];
}

/**
 * Production `SessionPanelFrame` configured for the `spec-cycle` extension:
 * 44 px host chrome (`list-checks` icon), quiet Overview header / condensed 44 px
 * secondary header with in-place expand, six horizontally scrollable `LaneTabs`, and body.
 */
export function SpecCyclePanel({
  snapshot,
  activeTab,
  onTabChange,
  onClose,
  onOpenFiles,
  titleAccessory,
  children,
}: SpecCyclePanelProps) {
  const [headerExpanded, setHeaderExpanded] = useState(false);

  const handleTabChange = (next: string) => {
    const tab = next as SpecCycleTabId;
    if (onTabChange) {
      onTabChange(tab);
      return;
    }
    if (tab !== activeTab) {
      goToDraft(TAB_TO_DRAFT[tab]);
    }
  };

  return (
    <SessionPanelFrame
      activeTab={activeTab}
      header={
        <SpecCycleHeader
          condensed={false}
          expanded={headerExpanded}
          onOpenFiles={onOpenFiles}
          onToggleExpand={() => setHeaderExpanded(prev => !prev)}
          snapshot={snapshot}
        />
      }
      icon="list-checks"
      onClose={onClose}
      onTabChange={handleTabChange}
      tabs={buildPanelTabs(snapshot)}
      title="Spec Cycle"
      titleAccessory={titleAccessory}
    >
      {children}
    </SessionPanelFrame>
  );
}
