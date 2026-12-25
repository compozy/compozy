import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { ListingRowSkeleton, SkeletonRegion, type ListingViewMode } from "@compozy/ui";

import { AutomationCardSkeleton } from "./automation-card-skeleton";
import { AUTOMATION_CARDS_CLASS, AUTOMATION_ROWS_CLASS } from "./automation-catalog-classes";

/** The listing before its first read, in the containers the loaded rows or cards fill. */
export function AutomationCatalogSkeleton({ view }: { view: ListingViewMode }) {
  const locale = useLocale();

  return (
    <SkeletonRegion
      data-testid="automations-list-loading"
      label={m.automation_loading_automations_as_view(
        {
          view:
            view === "cards"
              ? m.automation_view_cards({}, { locale })
              : m.automation_view_rows({}, { locale }),
        },
        { locale }
      )}
    >
      {view === "cards" ? (
        <div className={AUTOMATION_CARDS_CLASS}>
          <AutomationCardSkeleton count={6} />
        </div>
      ) : (
        <div className={AUTOMATION_ROWS_CLASS}>
          <ListingRowSkeleton actions={2} count={6} description />
        </div>
      )}
    </SkeletonRegion>
  );
}
