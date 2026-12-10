/**
 * Swarm panel shell shared across Overview, Messages, Members, Activity, and Progress.
 * Composes generic `PanelFrame`, `SwarmHeader` (full on Overview, condensed 44 px on all
 * other tabs with in-place expand), and the five Swarm tabs wired via `protoHref`.
 */
import { Network } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { toast } from "@compozy/ui";

import { selectCounts } from "./fixtures/selectors";
import { goToDraft } from "./go-to-state";
import type { SwarmSnapshot } from "./model";
import { PanelFrame } from "./panel-frame";
import { SwarmHeader, type SwarmHeaderDensity, type SwarmHeaderProps } from "./swarm-header";
import { swarmPanelTabs, type SwarmTabId } from "./swarm-tabs";

export interface SwarmPanelProps {
  swarm: SwarmSnapshot;
  tab: SwarmTabId;
  /** Defaults to `"full"` on Overview and `"condensed"` on every other tab. */
  headerDensity?: SwarmHeaderDensity;
  /** Optional prop overrides merged into `SwarmHeader`. */
  headerProps?: Partial<Omit<SwarmHeaderProps, "swarm" | "density">>;
  /** Override unread count shown on the Messages tab (defaults to `swarm.unreadMessages`). */
  unreadMessages?: number;
  /** Override live member count shown on the Members tab (defaults to `selectCounts(swarm).live`). */
  liveMembers?: number;
  /** Optional controlled tab switching instead of gallery navigation. */
  onTabChange?: (next: SwarmTabId) => void;
  onClose?: () => void;
  /** False when children own their own scroll container (e.g. a virtualized feed). Defaults to true. */
  scrollBody?: boolean;
  /** Sticky bottom slot rendered below the body (e.g. Messages composer). */
  footer?: ReactNode;
  children: ReactNode;
}

export function SwarmPanel({
  swarm,
  tab,
  headerDensity,
  headerProps,
  unreadMessages,
  liveMembers,
  onTabChange,
  onClose,
  scrollBody = true,
  footer,
  children,
}: SwarmPanelProps) {
  const counts = selectCounts(swarm);
  const density: SwarmHeaderDensity = headerDensity ?? (tab === "overview" ? "full" : "condensed");
  const tabs = swarmPanelTabs({
    unreadMessages: unreadMessages ?? swarm.unreadMessages,
    liveMembers: liveMembers ?? counts.live,
  });

  return (
    <PanelFrame
      activeTab={tab}
      footer={footer}
      header={
        <SwarmHeader
          density={density}
          onFinishSwarm={() => toast.message("Finish confirmation opens in the controls flow.")}
          onMessageEveryone={() => goToDraft("swarm-07-messages", "compose-mention")}
          onOpenLimits={() => toast.message("Limits dialog opens in the controls flow.")}
          onOpenWakes={() => goToDraft("swarm-07-messages", "not-woken")}
          onSelectEarlierSwarm={earlier =>
            toast.message(`Opened read-only snapshot: ${earlier.title}`)
          }
          onSelectMember={() => goToDraft("swarm-08-members")}
          onStopSwarm={() => toast.message("Stop confirmation opens in the controls flow.")}
          {...headerProps}
          swarm={swarm}
        />
      }
      icon={<Network aria-hidden="true" className="size-4" />}
      onClose={onClose}
      onTabChange={onTabChange}
      scrollBody={scrollBody}
      tabs={tabs}
      title="Swarm"
    >
      {children}
    </PanelFrame>
  );
}
