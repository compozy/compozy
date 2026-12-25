import * as m from "@compozy/i18n/messages/marketplace";
import { useLocale } from "@compozy/i18n/react";
import { categoryLabel } from "../lib/marketplace-installed-view";
import { Link, useNavigate } from "@tanstack/react-router";
import { useEffect, useRef } from "react";
import { LayoutGrid, SearchX } from "@compozy/ui/icons";

import { Button, Empty, ListingPage, Spinner, useTopbarSlot } from "@compozy/ui";

import { useMarketplaceCategoryPage } from "../hooks/use-marketplace-category-page";
import type { MarketplaceSearch } from "../lib/marketplace-search";
import { MarketplaceCatalogFailure } from "./marketplace-catalog-failure";
import { MarketplaceCatalogRow } from "./marketplace-catalog-row";
import { MARKETPLACE_PAGE_BODY_CLASS, MARKETPLACE_SECTION_GRID_CLASS } from "./marketplace-classes";
import { MarketplaceGrid, MarketplaceGridSkeleton } from "./marketplace-grid";
import { useMarketplaceActionController } from "./use-marketplace-action-controller";
import { useMarketplaceSearchStrip } from "./use-marketplace-search-strip";

interface MarketplaceCategoryPageProps {
  category: string;
  search: MarketplaceSearch;
  liveDataEnabled?: boolean;
}

/**
 * One category (US-002): crumb Marketplace › {label} with the daemon's count, a search scoped to
 * the category, then every entry in daemon order, paged as the end of the list comes into view.
 */
function MarketplaceCategoryPage({
  category,
  search,
  liveDataEnabled = true,
}: MarketplaceCategoryPageProps) {
  const locale = useLocale();

  const query = search.q ?? "";
  const navigate = useNavigate();
  const page = useMarketplaceCategoryPage(category, query, liveDataEnabled);
  const actions = useMarketplaceActionController();
  const label = categoryLabel(category, page.label ?? category, locale);
  const strip = useMarketplaceSearchStrip({
    category,
    label: m.marketplace_search_label_2({ label }, { locale }),
    placeholder: m.marketplace_search_label({ label }, { locale }),
    query,
    testId: "marketplace-category-search",
    to: "/marketplace",
  });
  const back = () => void navigate({ search: {}, to: "/marketplace" });

  useTopbarSlot({
    onBack: back,
    crumbs: [
      { id: "marketplace", label: m.marketplace_marketplace({}, { locale }), onSelect: back },
    ],
    crumb: page.unknownCategory ? m.marketplace_not_found({}, { locale }) : label,
    count: page.unknownCategory ? undefined : page.isLoading ? "–" : page.total,
    toolbar: page.unknownCategory ? undefined : strip.toolbar,
  });

  return (
    <ListingPage data-category={category} data-testid="marketplace-category-page">
      <div className={MARKETPLACE_PAGE_BODY_CLASS}>
        <MarketplaceCategoryBody
          actions={actions}
          category={category}
          label={label}
          onClearSearch={strip.clear}
          page={page}
          query={query}
        />
      </div>
      {actions.dialogs}
      <span aria-live="polite" className="sr-only" data-testid="marketplace-live-region">
        <span>
          {query && !page.isLoading
            ? page.total === 1
              ? m.marketplace_search_updated_one({}, { locale })
              : m.marketplace_search_updated_total_results(
                  { total: page.total.toLocaleString(locale) },
                  { locale }
                )
            : ""}
        </span>
        <span>{actions.announcement}</span>
      </span>
    </ListingPage>
  );
}

function MarketplaceCategoryBody({
  actions,
  category,
  label,
  onClearSearch,
  page,
  query,
}: {
  actions: ReturnType<typeof useMarketplaceActionController>;
  category: string;
  label: string;
  onClearSearch: () => void;
  page: ReturnType<typeof useMarketplaceCategoryPage>;
  query: string;
}) {
  const locale = useLocale();

  if (page.unknownCategory) {
    return (
      <Empty
        action={
          <Button
            render={<Link search={{}} to="/marketplace" />}
            size="sm"
            type="button"
            variant="secondary"
          >
            {m.marketplace_back_to_marketplace_2({}, { locale })}
          </Button>
        }
        data-testid="marketplace-category-not-found"
        description={m.marketplace_browse_every_category_from_the_marketplace({}, { locale })}
        framed
        icon={LayoutGrid}
        title={m.marketplace_this_category_doesnt_exist({}, { locale })}
        titleAs="h2"
      />
    );
  }
  if (page.isLoading) {
    return <MarketplaceGridSkeleton className={MARKETPLACE_SECTION_GRID_CLASS} count={8} />;
  }
  if (page.error && page.items.length === 0) {
    return (
      <MarketplaceCatalogFailure
        error={page.error}
        onRetry={page.retry}
        testId="marketplace-category-error"
        unreachable={page.unreachable}
      />
    );
  }
  if (page.items.length === 0) {
    return (
      <Empty
        action={
          query ? (
            <Button onClick={onClearSearch} size="sm" type="button" variant="secondary">
              {m.marketplace_clear_search({}, { locale })}
            </Button>
          ) : undefined
        }
        data-testid="marketplace-category-empty"
        description={query ? m.marketplace_try_a_different_word({}, { locale }) : undefined}
        icon={SearchX}
        title={
          query
            ? m.marketplace_no_results_for_query_in_label({ query, label }, { locale })
            : m.marketplace_nothing_in_label_yet({ label }, { locale })
        }
      />
    );
  }
  return (
    <>
      <MarketplaceGrid
        className={MARKETPLACE_SECTION_GRID_CLASS}
        data-testid={`marketplace-category-grid-${category}`}
      >
        {page.items.map(entry => (
          <MarketplaceCatalogRow
            actions={actions}
            category={category}
            entry={entry}
            inventory={page.inventory}
            key={`${entry.source_ref ?? entry.source}:${entry.entry_id}`}
            query={query}
          />
        ))}
      </MarketplaceGrid>
      {page.error ? (
        <div className="flex items-center justify-center gap-3 py-3" role="alert">
          <span className="text-small-body text-destructive">
            {m.marketplace_the_next_entries_could_not_be_loaded({}, { locale })}
          </span>
          <Button onClick={page.retryMore} size="sm" type="button" variant="secondary">
            {m.marketplace_retry({}, { locale })}
          </Button>
        </div>
      ) : page.hasMore ? (
        <MarketplaceLoadMore loading={page.isLoadingMore} onLoadMore={page.loadMore} />
      ) : null}
    </>
  );
}

/**
 * The end of the list: it asks for the next page once it scrolls into view, and stays a real
 * button for keyboards and for windows without IntersectionObserver.
 */
function MarketplaceLoadMore({
  loading,
  onLoadMore,
}: {
  loading: boolean;
  onLoadMore: () => Promise<void>;
}) {
  const locale = useLocale();

  const sentinel = useRef<HTMLDivElement>(null);
  const latestLoadMore = useRef(onLoadMore);
  useEffect(() => {
    latestLoadMore.current = onLoadMore;
  });
  // One observer for the sentinel's lifetime; it always asks with the current loader.
  useEffect(() => {
    const node = sentinel.current;
    if (!node || typeof IntersectionObserver === "undefined") return;
    const observer = new IntersectionObserver(entries => {
      if (entries.some(entry => entry.isIntersecting)) void latestLoadMore.current();
    });
    observer.observe(node);
    return () => observer.disconnect();
  }, []);
  return (
    <div
      className="flex justify-center py-3"
      data-testid="marketplace-category-more"
      ref={sentinel}
    >
      <Button
        disabled={loading}
        onClick={() => void onLoadMore()}
        size="sm"
        type="button"
        variant="ghost"
      >
        {loading ? <Spinner aria-hidden="true" className="size-3.5" /> : null}
        {loading ? m.marketplace_loading({}, { locale }) : m.marketplace_load_more({}, { locale })}
      </Button>
    </div>
  );
}

export { MarketplaceCategoryPage };
export type { MarketplaceCategoryPageProps };
