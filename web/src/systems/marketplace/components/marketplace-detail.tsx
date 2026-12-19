import * as m from "@compozy/i18n/messages/marketplace";
import { useLocale } from "@compozy/i18n/react";
import { PackageX } from "@compozy/ui/icons";
import { useRef } from "react";

import { Button, cn, Empty, PAGE_CONTENT_GUTTER } from "@compozy/ui";

import { useMarketplaceSetupFocus } from "../hooks/use-marketplace-setup-focus";
import type { MarketplaceCatalogEntryResponse } from "../types";
import { MarketplaceDetailExtensionView } from "./marketplace-detail-extension";
import { MarketplaceDetailLede } from "./marketplace-detail-lede";

interface MarketplaceDetailProps {
  data: MarketplaceCatalogEntryResponse;
  liveDataEnabled?: boolean;
  /** `?setup=1`: focus the first missing-input control, else the first sign-in action. */
  focusSetup?: boolean;
}

/**
 * Marketplace entry detail: the lede carries identity, the extension body fills the page —
 * provenance and trust when browsing, the kit and its runtime once installed. Window identity
 * and the primary action live in the OS head.
 */
function MarketplaceDetail({
  data,
  liveDataEnabled = true,
  focusSetup = false,
}: MarketplaceDetailProps) {
  const container = useRef<HTMLDivElement>(null);
  useMarketplaceSetupFocus(container, focusSetup);
  return (
    <div
      className="flex min-h-0 flex-1 flex-col overflow-y-auto"
      data-testid="marketplace-detail"
      ref={container}
    >
      <div
        className={cn(
          PAGE_CONTENT_GUTTER,
          "@container/market-detail flex min-w-0 flex-col pt-6 pb-20"
        )}
      >
        <MarketplaceDetailLede data={data} />
        <MarketplaceDetailExtensionView data={data} liveDataEnabled={liveDataEnabled} />
      </div>
    </div>
  );
}

function MarketplaceDetailNotFound({ onBack }: { onBack: () => void }) {
  const locale = useLocale();

  return (
    <div className={cn(PAGE_CONTENT_GUTTER, "flex flex-col pb-20")}>
      <Empty
        fill={false}
        className="py-14"
        titleAs="h2"
        icon={PackageX}
        title={m.marketplace_this_item_is_no_longer_in_the_marketplace({}, { locale })}
        description={m.marketplace_the_catalog_source_no_longer_returns_this_entry({}, { locale })}
        action={
          <Button onClick={onBack} size="sm" type="button" variant="neutral">
            {m.marketplace_back_to_marketplace({}, { locale })}
          </Button>
        }
      />
    </div>
  );
}

export { MarketplaceDetail, MarketplaceDetailNotFound };
export type { MarketplaceDetailProps };
