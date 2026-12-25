import {
  ToolbarSearchSkeleton,
  ToolbarSlotSkeleton,
} from "../../components/os-window-toolbar-skeleton";
import type { OsWindowRoute } from "../../lib/os-types";
import {
  parseMarketplaceWindowLocation,
  type MarketplaceWindowLocation,
} from "./marketplace-window-location";
import {
  marketplaceKind,
  MarketplaceBrowseSkeleton,
  MarketplaceCategorySkeleton,
  MarketplaceDetailSkeleton,
  MarketplaceInstalledSkeleton,
  MarketplaceMCPServersSkeleton,
} from "@/systems/marketplace";

/**
 * The marketplace window's body while its code loads. An entry shows its detail frame; the listing
 * pages publish the search-only strip their pages do, over their loading shape. A route that names
 * no surface shows Browse, which is where the window's not-found view leads.
 */
export function MarketplaceWindowFallback({ route }: { route: OsWindowRoute }) {
  const location = parseMarketplaceWindowLocation(route);
  if (location.kind === "detail") return <MarketplaceDetailSkeleton />;
  return (
    <>
      <ToolbarSlotSkeleton leading={<ToolbarSearchSkeleton className="w-full max-w-md" />} />
      <MarketplaceListingFallback location={location} />
    </>
  );
}

function MarketplaceListingFallback({
  location,
}: {
  location: Exclude<MarketplaceWindowLocation, { kind: "detail" }>;
}) {
  if (location.kind === "installed") return <MarketplaceInstalledSkeleton />;
  if (location.kind === "category") return <MarketplaceCategorySkeleton />;
  if (marketplaceKind(location.search) === "mcps") return <MarketplaceMCPServersSkeleton />;
  return <MarketplaceBrowseSkeleton searching={Boolean(location.search.q)} />;
}
