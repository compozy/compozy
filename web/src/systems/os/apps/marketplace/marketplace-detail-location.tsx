import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { useNavigate } from "@tanstack/react-router";
import { AlertCircle } from "@compozy/ui/icons";

import { Button, Empty, useTopbarSlot } from "@compozy/ui";

import { useMarketplaceDetailScope } from "./hooks/use-marketplace-detail-scope";
import type { MarketplaceDetailSearch } from "./marketplace-detail-search";
import {
  MarketplaceApiError,
  MarketplaceCatalogTrail,
  MarketplaceDetail,
  MarketplaceDetailNotFound,
  MarketplaceDetailSkeleton,
  useMarketplaceActionController,
  useMarketplaceCatalogEntry,
} from "@/systems/marketplace";

export function MarketplaceDetailLocation({
  entryId,
  search,
  liveDataEnabled,
}: {
  entryId: string;
  search: MarketplaceDetailSearch;
  liveDataEnabled: boolean;
}) {
  const locale = useLocale();
  const navigate = useNavigate();
  const { profileName, workspaceId } = useMarketplaceDetailScope(search);
  const query = useMarketplaceCatalogEntry(
    {
      entryId,
      installedName: search.installed_name,
      profileName,
      source: search.source,
      workspaceId,
    },
    liveDataEnabled
  );
  const actions = useMarketplaceActionController({ profileName, workspaceId });
  const entry = query.data?.entry;
  const entryName = entry?.name ?? entryId;
  const referrer =
    search.from === "installed"
      ? m.shell_apps_installed({}, { locale })
      : m.shell_apps_marketplace({}, { locale });
  const back = () => {
    if (search.category && search.from !== "installed") {
      void navigate({
        params: { category: search.category },
        search: { q: search.q },
        to: "/marketplace/categories/$category",
      });
      return;
    }
    void navigate({
      search: { q: search.q },
      to: search.from === "installed" ? "/marketplace/installed" : "/marketplace",
    });
  };

  useTopbarSlot({
    onBack: back,
    crumbs: [{ id: "marketplace", label: referrer, onSelect: back }],
    crumb: entryName,
    actions: entry ? (
      <MarketplaceCatalogTrail
        entry={entry}
        onInstall={actions.install}
        onUpdate={actions.update}
        pending={actions.isEntryPending(entry)}
      />
    ) : undefined,
  });

  if (query.isLoading) return <MarketplaceDetailSkeleton />;
  if (query.error instanceof MarketplaceApiError && query.error.status === 404) {
    return <MarketplaceDetailNotFound onBack={back} />;
  }
  if (query.error || !query.data) {
    return (
      <div className="flex min-h-0 flex-1 items-center justify-center px-6 py-10">
        <Empty
          framed
          titleAs="h2"
          icon={AlertCircle}
          title={m.shell_apps_unable_to_load_this_item({}, { locale })}
          description={m.shell_apps_the_marketplace_entry_could_not_be_loaded({}, { locale })}
          cause={query.error?.message}
          action={
            <Button
              onClick={() => void query.refetch()}
              size="sm"
              type="button"
              variant="secondary"
            >
              {m.shell_apps_retry({}, { locale })}
            </Button>
          }
        />
      </div>
    );
  }
  return (
    <>
      <MarketplaceDetail
        data={query.data}
        focusSetup={search.setup === 1}
        liveDataEnabled={liveDataEnabled}
      />
      {actions.dialogs}
    </>
  );
}
