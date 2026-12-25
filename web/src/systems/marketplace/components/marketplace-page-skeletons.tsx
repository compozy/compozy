import * as m from "@compozy/i18n/messages/marketplace";
import { useLocale } from "@compozy/i18n/react";
import { ListingPage, SkeletonRegion, SkeletonText } from "@compozy/ui";

import { MCPServersByRuntimeSkeleton } from "@/systems/settings";

import { MarketplaceGridPlaceholder, MarketplaceGridSkeleton } from "./marketplace-grid";
import { MarketplaceInstalledShelfPlaceholder } from "./marketplace-installed-shelf-skeleton";
import {
  MARKETPLACE_INSTALLED_GRID_CLASS,
  MARKETPLACE_PAGE_BODY_CLASS,
  MARKETPLACE_SECTION_GRID_CLASS,
} from "./marketplace-classes";

// Loading shapes of the catalog pages in their listing page, for a window that shows them before
// the page's code has loaded. Each is one status region, and the shape that the page then loads.

const SECTION_SKELETONS = ["section-skeleton-1", "section-skeleton-2", "section-skeleton-3"];

interface MarketplaceResultsSkeletonProps {
  /** A search lists its results in one grid; the home groups them in sections. */
  searching: boolean;
}

/** Three sections of six rows on the home, one result grid under a search. The caller owns the region. */
function MarketplaceResultsPlaceholder({ searching }: MarketplaceResultsSkeletonProps) {
  if (searching) {
    return <MarketplaceGridPlaceholder className={MARKETPLACE_SECTION_GRID_CLASS} count={8} />;
  }
  return (
    <div className="flex min-w-0 flex-col gap-8">
      {SECTION_SKELETONS.map(id => (
        <div className="flex flex-col gap-3" key={id}>
          {/* As tall as the View all button that shares the line with the section name. */}
          <div className="flex h-button-sm items-center text-item-title">
            <SkeletonText className="w-32" />
          </div>
          <MarketplaceGridPlaceholder className={MARKETPLACE_SECTION_GRID_CLASS} count={6} />
        </div>
      ))}
    </div>
  );
}

/** The Browse body while the catalog read is pending; the installed shelf has its own region. */
export function MarketplaceResultsSkeleton({ searching }: MarketplaceResultsSkeletonProps) {
  const locale = useLocale();

  return (
    <SkeletonRegion label={m.marketplace_loading_marketplace_entries({}, { locale })}>
      <MarketplaceResultsPlaceholder searching={searching} />
    </SkeletonRegion>
  );
}

/** Browse before its reads answer: the installed shelf's line over the sections or the results. */
export function MarketplaceBrowseSkeleton({ searching }: MarketplaceResultsSkeletonProps) {
  const locale = useLocale();

  return (
    <ListingPage data-testid="marketplace-page">
      <div className={MARKETPLACE_PAGE_BODY_CLASS}>
        <SkeletonRegion
          className="flex flex-col gap-3.5"
          label={m.marketplace_loading_marketplace({}, { locale })}
        >
          <MarketplaceInstalledShelfPlaceholder />
          <MarketplaceResultsPlaceholder searching={searching} />
        </SkeletonRegion>
      </div>
    </ListingPage>
  );
}

/** The MCPs kind of Browse before its servers answer: the server list, never catalog cards. */
export function MarketplaceMCPServersSkeleton() {
  return (
    <ListingPage data-kind="mcps" data-testid="marketplace-page">
      <div className={MARKETPLACE_PAGE_BODY_CLASS}>
        <MCPServersByRuntimeSkeleton />
      </div>
    </ListingPage>
  );
}

/** One category before its page answers: its grid, with no shelf and no section names. */
export function MarketplaceCategorySkeleton() {
  return (
    <ListingPage data-testid="marketplace-category-page">
      <div className={MARKETPLACE_PAGE_BODY_CLASS}>
        <MarketplaceGridSkeleton className={MARKETPLACE_SECTION_GRID_CLASS} count={8} />
      </div>
    </ListingPage>
  );
}

/** Installed before its inventory answers: one card per row from 960px. */
export function MarketplaceInstalledSkeleton() {
  return (
    <ListingPage data-testid="marketplace-installed-page">
      <div className={MARKETPLACE_PAGE_BODY_CLASS}>
        <MarketplaceGridSkeleton className={MARKETPLACE_INSTALLED_GRID_CLASS} count={4} />
      </div>
    </ListingPage>
  );
}
