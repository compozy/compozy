import * as m from "@compozy/i18n/messages/marketplace";
import { useLocale } from "@compozy/i18n/react";
import { ClockAlert, Puzzle, SearchX, Store } from "@compozy/ui/icons";

import { Button, Empty, Skeleton, SkeletonRegion, Spinner, Time } from "@compozy/ui";
import { GithubLogo } from "@compozy/ui/logos";

import { isMarketplaceCursorStale } from "../adapters/marketplace-api-error";
import type { useMarketplacePage } from "../hooks/use-marketplace-page";
import { MarketplaceCatalogFailure } from "./marketplace-catalog-failure";
import { MarketplaceCatalogRow } from "./marketplace-catalog-row";
import { MarketplaceCategorySection } from "./marketplace-category-section";
import { MARKETPLACE_SECTION_GRID_CLASS } from "./marketplace-classes";
import { MarketplaceGrid, MarketplaceGridPlaceholder } from "./marketplace-grid";
import { MarketplaceInstalledShelf } from "./marketplace-installed-shelf";
import { MarketplaceInstalledShelfSkeleton } from "./marketplace-installed-shelf-skeleton";
import type { MarketplaceActionController } from "./use-marketplace-action-controller";

type MarketplacePageModel = ReturnType<typeof useMarketplacePage>;

interface MarketplaceResultsProps {
  actions: MarketplaceActionController;
  onClearSearch: () => void;
  onInstallFromGitHub: () => void;
  onAddMarketplace: () => void;
  page: MarketplacePageModel;
  query: string;
}

/**
 * Browse body: shelf → Featured → one section per non-empty category (no search), or the flat
 * search results, with truthful loading, stale, unreachable, empty, and continuation states from
 * the daemon envelope.
 */
function MarketplaceResults({
  actions,
  onClearSearch,
  onInstallFromGitHub,
  onAddMarketplace,
  page,
  query,
}: MarketplaceResultsProps) {
  const locale = useLocale();

  const shelf = page.isInstalledLoading ? (
    <MarketplaceInstalledShelfSkeleton />
  ) : (
    <MarketplaceInstalledShelf
      items={page.installedItems}
      query={query}
      updates={page.updates.length}
    />
  );

  if (page.isLoading) {
    return (
      <>
        {shelf}
        <MarketplaceResultsSkeleton searching={query !== ""} />
      </>
    );
  }

  const hasItems = page.hasItems;

  if (page.catalogError && !hasItems) {
    return (
      <>
        {shelf}
        <MarketplaceCatalogFailure
          error={page.catalogError}
          onRetry={() => void page.refresh()}
          retryTestId="marketplace-retry"
          testId="marketplace-unreachable"
          unreachable={page.catalogUnreachable}
        />
      </>
    );
  }

  if (!hasItems) {
    return (
      <>
        {shelf}
        {query ? (
          <Empty
            action={
              <Button onClick={onClearSearch} size="sm" type="button" variant="secondary">
                {m.marketplace_clear_search({}, { locale })}
              </Button>
            }
            data-testid="marketplace-query-empty"
            description={m.marketplace_try_a_different_word({}, { locale })}
            icon={SearchX}
            title={m.marketplace_no_results_for_query({ query }, { locale })}
          />
        ) : (
          <Empty
            action={
              <>
                <Button onClick={onAddMarketplace} size="sm" type="button">
                  <Store aria-hidden="true" />
                  {m.marketplace_add_plugin_marketplace({}, { locale })}
                </Button>
                <Button onClick={onInstallFromGitHub} size="sm" type="button" variant="ghost">
                  <GithubLogo aria-hidden="true" className="size-3.5" />
                  {m.marketplace_install_from_github({}, { locale })}
                </Button>
              </>
            }
            data-testid="marketplace-empty"
            description={m.marketplace_no_extensions_are_available_from_your_sources_add(
              {},
              { locale }
            )}
            icon={Puzzle}
            title={m.marketplace_no_extensions_yet({}, { locale })}
          />
        )}
      </>
    );
  }

  const inventory = { items: page.installedItems, pending: page.isInstalledLoading };

  return (
    <>
      {shelf}
      {page.stale ? <MarketplaceStaleLine page={page} /> : null}
      {query ? (
        <MarketplaceGrid data-testid="marketplace-search-results">
          {page.catalogItems.map(entry => (
            <MarketplaceCatalogRow
              actions={actions}
              entry={entry}
              inventory={inventory}
              key={`${entry.source_ref ?? entry.source}:${entry.entry_id}`}
              query={query}
            />
          ))}
        </MarketplaceGrid>
      ) : (
        <div className="flex min-w-0 flex-col gap-8" data-testid="marketplace-sections">
          {page.sections.map(section => (
            <MarketplaceCategorySection
              actions={actions}
              inventory={inventory}
              key={section.id}
              section={section}
            />
          ))}
        </div>
      )}
      <MarketplaceContinuation page={page} />
    </>
  );
}

const SECTION_SKELETONS = ["section-skeleton-1", "section-skeleton-2", "section-skeleton-3"];

/** Loading: three sections of six rows on the home, one result grid under a search. */
function MarketplaceResultsSkeleton({ searching }: { searching: boolean }) {
  const locale = useLocale();

  return (
    <SkeletonRegion label={m.marketplace_loading_marketplace_entries({}, { locale })}>
      {searching ? (
        <MarketplaceGridPlaceholder count={8} />
      ) : (
        <div className="flex min-w-0 flex-col gap-8">
          {SECTION_SKELETONS.map(id => (
            <div className="flex flex-col gap-3" key={id}>
              <Skeleton className="h-5 w-32" />
              <MarketplaceGridPlaceholder className={MARKETPLACE_SECTION_GRID_CLASS} count={6} />
            </div>
          ))}
        </div>
      )}
    </SkeletonRegion>
  );
}

/** The last projection the daemon could load, under one 12px line that says so — never a banner. */
/** Attribute failed refreshes and cached timestamps to the degraded sources reported by the daemon. */
function MarketplaceStaleLine({ page }: { page: MarketplacePageModel }) {
  const locale = useLocale();

  const degraded = page.sources.filter(source => source.state === "degraded");
  const failed = degraded.length > 0 || Boolean(page.diagnostic);
  const lastRead = (failed ? degraded : page.sources)
    .map(source => source.last_read_at)
    .filter((value): value is string => typeof value === "string" && value !== "")
    .sort()
    .at(-1);
  return (
    <p
      className="flex items-center gap-2 text-eyebrow text-subtle"
      data-testid="marketplace-stale"
      role="status"
    >
      {failed ? (
        <ClockAlert aria-hidden="true" className="size-3 shrink-0 text-warning" />
      ) : (
        <Spinner aria-hidden="true" className="size-3 shrink-0" />
      )}
      <span>
        {failed ? (
          <>
            {degraded.length > 0
              ? m.marketplace_could_not_refresh_value_2(
                  { value: degraded.map(source => source.name).join(", ") },
                  { locale }
                )
              : m.marketplace_could_not_refresh_the_catalog({}, { locale })}
            {degraded.some(source => source.count > 0) ? (
              <>
                {" "}
                {m.marketplace_showing_cached_entries({}, { locale })}
                {lastRead ? (
                  <>
                    {" "}
                    {m.marketplace_from({}, { locale })} <Time iso={lastRead} />
                  </>
                ) : null}
                .
              </>
            ) : null}
          </>
        ) : (
          <>
            {m.marketplace_refreshing_the_catalog_from({}, { locale })}{" "}
            {lastRead ? <Time iso={lastRead} /> : m.marketplace_the_last_refresh({}, { locale })}…
          </>
        )}
      </span>
      {failed ? (
        <Button
          disabled={page.isRefreshing}
          onClick={() => void page.refresh()}
          size="xs"
          type="button"
          variant="ghost"
        >
          {m.marketplace_retry({}, { locale })}
        </Button>
      ) : null}
    </p>
  );
}

function MarketplaceContinuation({ page }: { page: MarketplacePageModel }) {
  const locale = useLocale();

  if (page.catalogError) {
    const restarting = isMarketplaceCursorStale(page.catalogError);
    return (
      <div className="flex items-center justify-center gap-3 py-3" role="alert">
        <span className="text-small-body text-destructive">
          {restarting
            ? m.marketplace_the_catalog_changed_while_loading_showing_the_last({}, { locale })
            : m.marketplace_the_catalog_could_not_be_refreshed({}, { locale })}
        </span>
        <Button onClick={() => void page.refresh()} size="sm" type="button" variant="secondary">
          {m.marketplace_retry({}, { locale })}
        </Button>
      </div>
    );
  }

  return null;
}

export { MarketplaceResults };
export type { MarketplaceResultsProps };
