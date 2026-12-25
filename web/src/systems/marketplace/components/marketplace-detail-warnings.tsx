import * as m from "@compozy/i18n/messages/marketplace";
import { useLocale } from "@compozy/i18n/react";
import { TriangleAlert } from "@compozy/ui/icons";

import type { MarketplaceCatalogEntryResponse } from "../types";
import { MarketplaceDetailSection } from "./marketplace-detail-shell";
import { MarketplaceTrustWarningList } from "./marketplace-trust-warning-list";

type TrustWarnings = NonNullable<
  NonNullable<MarketplaceCatalogEntryResponse["entry"]["trust"]>["warnings"]
>;

interface MarketplaceDetailWarningsProps {
  warnings: TrustWarnings | undefined;
}

/** Trust warnings from the catalog join, one severity-toned alert per finding. */
function MarketplaceDetailWarnings({ warnings }: MarketplaceDetailWarningsProps) {
  const locale = useLocale();

  if (!warnings || warnings.length === 0) return null;
  return (
    <MarketplaceDetailSection
      data-testid="marketplace-detail-warnings"
      icon={TriangleAlert}
      summary={`${warnings.length} ${warnings.length === 1 ? m.marketplace_warning({}, { locale }) : m.marketplace_warnings_2({}, { locale })}`}
      title={m.marketplace_warnings({}, { locale })}
    >
      <MarketplaceTrustWarningList className="p-3" items={warnings} />
    </MarketplaceDetailSection>
  );
}

export { MarketplaceDetailWarnings };
export type { MarketplaceDetailWarningsProps };
