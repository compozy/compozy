import { Link } from "@tanstack/react-router";
import { AlertCircle, Puzzle, RefreshCw, SearchX, Store } from "@compozy/ui/icons";
import { useState } from "react";

import {
  Button,
  Empty,
  ListingPage,
  Spinner,
  StatusDot,
  toast,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  useTopbarSlot,
} from "@compozy/ui";

import {
  extensionUpdateScope,
  RemovedBuiltinsSection,
  type InstalledExtensionView,
} from "@/systems/extensions";

import type { ExtensionBatchUpdateRequest } from "../types";
import { useUpdateMarketplaceExtensions } from "../hooks/use-marketplace-actions";
import type { useMarketplaceInstalledPage } from "../hooks/use-marketplace-page";
import {
  formatExtensionContents,
  installedDetailSearch,
  installedDisplayName,
  installedEntryId,
  installedExtensionKey,
  installedLogoEntry,
  installedOriginWord,
  installedScopeWord,
} from "../lib/marketplace-installed-view";
import type { MarketplaceSearch } from "../lib/marketplace-search";
import { useAddMarketplaceDialog } from "./use-add-marketplace-dialog";
import { MarketplaceAddMenu } from "./marketplace-add-menu";
import { MarketplaceEntryCard } from "./marketplace-entry-card";
import { MarketplaceInstalledTrail } from "./marketplace-entry-trail";
import { MarketplaceGrid, MarketplaceGridSkeleton } from "./marketplace-grid";
import { formatMarketplaceVersion, marketplaceErrorMessage } from "./marketplace-ui";
import {
  MARKETPLACE_INSTALLED_GRID_CLASS,
  MARKETPLACE_PAGE_BODY_CLASS,
} from "./marketplace-classes";
import type { useMarketplaceActionController } from "./use-marketplace-action-controller";
import { useMarketplaceInstalled } from "./use-marketplace-installed";

interface MarketplaceInstalledPageProps {
  search: MarketplaceSearch;
  liveDataEnabled?: boolean;
}

/**
 * Installed: the drill-in from the shelf. One flat list of everything installed with contents
 * after the name and the management controls on the row; an updates line above when n > 0.
 */
function MarketplaceInstalledPage({
  search,
  liveDataEnabled = true,
}: MarketplaceInstalledPageProps) {
  const { actions, backToBrowse, install, page, query, strip } = useMarketplaceInstalled(
    search,
    liveDataEnabled
  );

  const addMarketplace = useAddMarketplaceDialog();

  useTopbarSlot({
    onBack: backToBrowse,
    crumbs: [{ id: "marketplace", label: "Marketplace", onSelect: backToBrowse }],
    crumb: "Installed",
    count: page.isPending ? "–" : page.installedCount,
    actions: (
      <>
        <Tooltip>
          <TooltipTrigger
            render={
              <Button
                aria-label="Refresh"
                data-testid="marketplace-installed-refresh"
                disabled={page.isFetching}
                onClick={() => void page.refetch()}
                size="icon-sm"
                type="button"
                variant="quiet"
              />
            }
          >
            {page.isFetching ? (
              <Spinner aria-hidden="true" className="size-3.5" />
            ) : (
              <RefreshCw aria-hidden="true" className="size-3.5" />
            )}
          </TooltipTrigger>
          <TooltipContent>Refresh installed extensions</TooltipContent>
        </Tooltip>
        <MarketplaceAddMenu onInstall={install.open} onAddMarketplace={addMarketplace.open} />
      </>
    ),
    toolbar: strip.toolbar,
  });

  return (
    <ListingPage data-testid="marketplace-installed-page">
      <div className={MARKETPLACE_PAGE_BODY_CLASS}>
        {page.updates.length > 0 ? (
          <MarketplaceUpdatesLine actions={actions} updates={page.updates} />
        ) : null}
        <MarketplaceInstalledBody
          actions={actions}
          liveDataEnabled={liveDataEnabled}
          onClearSearch={strip.clear}
          page={page}
          query={query}
        />
        <RemovedBuiltinsSection canRestore />
      </div>
      {actions.dialogs}
      {install.dialogs}
      {addMarketplace.dialog}
      <span aria-live="polite" className="sr-only">
        {query ? `Search updated · ${page.items.length} results` : ""}
      </span>
    </ListingPage>
  );
}

type InstalledPageModel = ReturnType<typeof useMarketplaceInstalledPage>;

function MarketplaceInstalledBody({
  actions,
  liveDataEnabled,
  onClearSearch,
  page,
  query,
}: {
  actions: ReturnType<typeof useMarketplaceActionController>;
  liveDataEnabled: boolean;
  onClearSearch: () => void;
  page: InstalledPageModel;
  query: string;
}) {
  if (page.isPending)
    return <MarketplaceGridSkeleton className={MARKETPLACE_INSTALLED_GRID_CLASS} count={4} />;

  if (page.error && page.installedCount === 0) {
    return (
      <Empty
        action={
          <Button onClick={() => void page.refetch()} size="sm" type="button" variant="secondary">
            Retry
          </Button>
        }
        cause={page.error.message}
        data-testid="marketplace-installed-error"
        description="The installed inventory could not be loaded."
        framed
        icon={AlertCircle}
        title="Installed extensions are unavailable"
        titleAs="h2"
      />
    );
  }

  if (page.items.length === 0) {
    return query ? (
      <Empty
        action={
          <Button onClick={onClearSearch} size="sm" type="button" variant="secondary">
            Clear search
          </Button>
        }
        data-testid="marketplace-installed-query-empty"
        description="Try a different word."
        icon={SearchX}
        title={`No results for "${query}"`}
      />
    ) : (
      <Empty
        action={
          <Button
            data-testid="marketplace-browse"
            nativeButton={false}
            render={<Link search={{}} to="/marketplace" />}
            size="sm"
          >
            <Store aria-hidden="true" />
            Browse the marketplace
          </Button>
        }
        data-testid="marketplace-installed-empty"
        description="Extensions you install from the Marketplace show up here."
        icon={Puzzle}
        title="No extensions installed yet"
      />
    );
  }

  return (
    <MarketplaceGrid
      className={MARKETPLACE_INSTALLED_GRID_CLASS}
      data-testid="marketplace-installed-grid"
    >
      {page.items.map(item => {
        const pending = actions.isItemPending(item);
        return (
          <MarketplaceEntryCard
            query={query}
            contents={formatExtensionContents(item.extension.contents)}
            data-testid={`marketplace-installed-card-${item.extension.name}`}
            description={item.listing?.description ?? item.extension.description}
            entry={installedLogoEntry(item)}
            flashing={actions.isItemFlashing(item)}
            key={installedExtensionKey(item)}
            link={{
              params: { entryId: installedEntryId(item) },
              search: { ...installedDetailSearch(item), from: "installed", q: query || undefined },
              to: "/marketplace/$entryId",
            }}
            onFlashEnd={() => actions.endItemFlash(item)}
            pending={pending}
            title={installedDisplayName(item)}
            trail={
              <MarketplaceInstalledTrail
                item={item}
                liveDataEnabled={liveDataEnabled}
                onToggleEnabled={actions.toggleEnabled}
                onUpdate={actions.updateInstalled}
                pending={pending}
                query={query}
              />
            }
            words={[installedOriginWord(item), installedScopeWord(item.extension)].filter(
              (word): word is string => word !== null
            )}
          />
        );
      })}
    </MarketplaceGrid>
  );
}

function updateSummary(item: InstalledExtensionView): string {
  const from = formatMarketplaceVersion(item.extension.version);
  const to = formatMarketplaceVersion(item.listing?.version ?? item.extension.remote_version);
  const name = installedDisplayName(item);
  return from && to ? `${name} ${from} → ${to}` : name;
}

/**
 * Updates line: warning dot, the count, the names when n ≤ 2, and Update all through the batch
 * endpoint. The daemon answers per extension; each failure is named while the rest land.
 */
function MarketplaceUpdatesLine({
  actions,
  updates,
}: {
  actions: ReturnType<typeof useMarketplaceActionController>;
  updates: readonly InstalledExtensionView[];
}) {
  const batch = useUpdateMarketplaceExtensions();
  const [progress, setProgress] = useState<{ done: number; total: number } | null>(null);
  const count = updates.length;
  const label = `${count} ${count === 1 ? "update" : "updates"} available`;

  const updateAll = async () => {
    const names = updates.map(item => item.extension.name);
    setProgress({ done: 0, total: names.length });
    const runBatch = async () => {
      const groups = new Map<
        string,
        { request: ExtensionBatchUpdateRequest; items: InstalledExtensionView[] }
      >();
      for (const item of updates) {
        const scope = extensionUpdateScope(item.extension);
        const key = JSON.stringify([scope.profile, scope.workspace_id]);
        const group = groups.get(key) ?? { request: { ...scope, names: [] }, items: [] };
        group.request.names = [...(group.request.names ?? []), item.extension.name];
        group.items.push(item);
        groups.set(key, group);
      }
      const results = await Promise.allSettled(
        [...groups.values()].map(group =>
          actions.trackInstalledItems(group.items, async () => {
            const itemsByName = new Map(group.items.map(item => [item.extension.name, item]));
            return batch
              .mutateAsync(group.request)
              .then(result => {
                for (const update of result.updates) {
                  if (update.status !== "updated" || update.error) continue;
                  const item = itemsByName.get(update.name);
                  if (item) actions.flashItem(item);
                }
                return result;
              })
              .finally(() => {
                setProgress(current =>
                  current ? { ...current, done: current.done + group.items.length } : current
                );
              });
          })
        )
      );
      const result = {
        updates: results.flatMap(outcome => {
          if (outcome.status === "fulfilled") return outcome.value.updates;
          toast.error(marketplaceErrorMessage(outcome.reason, "Failed to update extensions"));
          return [];
        }),
      };
      const failed = result.updates.filter(update => update.error || update.status === "failed");
      for (const update of failed) {
        toast.error(`${update.name}: ${update.error?.message ?? "update failed"}`);
      }
      const landed = result.updates.length - failed.length;
      if (landed > 0) {
        toast.success(`${landed} of ${names.length} updated`);
      }
    };
    await runBatch()
      .catch(error => toast.error(marketplaceErrorMessage(error, "Failed to update extensions")))
      .finally(() => setProgress(null));
  };

  const busy = batch.isPending || progress !== null;
  const pendingSomewhere = updates.some(item => actions.isItemPending(item));

  return (
    <div
      className="-mx-1 @container/updates flex min-h-8 flex-wrap items-center gap-x-2 gap-y-1 px-1 text-eyebrow text-muted-foreground"
      data-testid="marketplace-updates-line"
    >
      <StatusDot aria-hidden="true" size="sm" tone="faint" />
      <b className="font-medium text-fg" data-testid="marketplace-updates-count">
        {label}
      </b>
      {progress ? (
        <span aria-live="polite">
          {progress.done} of {progress.total} done
        </span>
      ) : count <= 2 ? (
        <span className="min-w-0 flex-1 wrap-anywhere @max-md/updates:order-last @max-md/updates:basis-full">
          {updates.map(updateSummary).join(" · ")}
        </span>
      ) : null}
      <Button
        className="ms-auto"
        data-testid="marketplace-update-all"
        disabled={busy || pendingSomewhere}
        onClick={() => void updateAll()}
        size="xs"
        type="button"
        variant="ghost"
      >
        {busy ? <Spinner aria-hidden="true" className="size-3" /> : null}
        {busy ? "Updating…" : "Update all"}
      </Button>
    </div>
  );
}

export { MarketplaceInstalledPage };
export type { MarketplaceInstalledPageProps };
