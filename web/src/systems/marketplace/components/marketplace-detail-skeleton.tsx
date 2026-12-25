import * as m from "@compozy/i18n/messages/marketplace";
import { useLocale } from "@compozy/i18n/react";
import { FileText, Package } from "@compozy/ui/icons";

import { cn, PAGE_CONTENT_GUTTER, Skeleton, SkeletonRegion, SkeletonText } from "@compozy/ui";

import { ExtensionKitInventoryPlaceholder } from "@/systems/extensions";

import {
  MarketplaceDetailColumns,
  MarketplaceDetailRailCardSkeleton,
  MarketplaceDetailSectionSkeleton,
} from "./marketplace-detail-shell";

/**
 * The detail page while the entry loads: the real scroller, gutter and two-column grid, the lede
 * at its large-logo layout, a section of placeholder rows and the About rail card.
 */
export function MarketplaceDetailSkeleton() {
  const locale = useLocale();

  return (
    <div
      className="flex min-h-0 flex-1 flex-col overflow-y-auto"
      data-testid="marketplace-detail-loading"
    >
      <SkeletonRegion
        className={cn(
          PAGE_CONTENT_GUTTER,
          "@container/market-detail flex min-w-0 flex-col pt-6 pb-20"
        )}
        label={m.marketplace_loading_marketplace_entry({}, { locale })}
      >
        <header
          aria-hidden="true"
          className="mb-6 flex min-w-0 items-start gap-3.5 @max-sm/market-detail:flex-col border-b border-line pb-5"
        >
          <Skeleton className="size-14 shrink-0 rounded-lg" />
          <div className="min-w-0 flex-1 @max-sm/market-detail:w-full">
            <div className="text-detail-h1">
              <SkeletonText className="w-56 max-w-full" />
            </div>
            <div className="mt-1.5 text-form-label">
              <SkeletonText className="w-72 max-w-full" />
            </div>
            <div className="mt-2.5 max-w-prose text-small-body leading-relaxed">
              <SkeletonText lines={2} />
            </div>
          </div>
        </header>
        <MarketplaceDetailColumns
          main={
            <MarketplaceDetailSectionSkeleton icon={Package}>
              <ExtensionKitInventoryPlaceholder />
            </MarketplaceDetailSectionSkeleton>
          }
          rail={
            <MarketplaceDetailRailCardSkeleton
              icon={FileText}
              rows={5}
              title={m.marketplace_about({}, { locale })}
            />
          }
        />
      </SkeletonRegion>
    </div>
  );
}
