import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import {
  CatalogCardSkeleton,
  ListingRowSkeleton,
  SkeletonRegion,
  type ListingViewMode,
} from "@compozy/ui";

import {
  FLEET_CARDS_CLASS,
  FLEET_ROWS_CLASS,
  FLEET_SKELETON_CARDS,
  FLEET_SKELETON_ROWS,
} from "./agent-fleet-classes";

/** The fleet before its first read: loading rows or cards in the containers the loaded fleet fills. */
export function AgentFleetSkeleton({ view }: { view: ListingViewMode }) {
  const locale = useLocale();

  return (
    <SkeletonRegion
      className="min-h-0 flex-1"
      data-testid="agent-fleet-loading"
      label={m.agent_loading_agents({}, { locale })}
    >
      {view === "cards" ? (
        <div className={FLEET_CARDS_CLASS}>
          <CatalogCardSkeleton count={FLEET_SKELETON_CARDS} facts={false} />
        </div>
      ) : (
        <div className={FLEET_ROWS_CLASS}>
          <ListingRowSkeleton actions={1} count={FLEET_SKELETON_ROWS} trail="pill" />
        </div>
      )}
    </SkeletonRegion>
  );
}
