import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { Plus, Zap } from "@compozy/ui/icons";

import { Button, ListingPage, useTopbarSlot } from "@compozy/ui";

import { useAutomationsPage } from "../automation/use-automation-page";
import {
  AutomationCard,
  AutomationCatalogShell,
  AutomationDeleteAction,
  AutomationEditorDialog,
  AutomationInspectSheet,
  AutomationRow,
  automationDetailSearchFrom,
  type AutomationItemControls,
  type AutomationsRouteSearch,
} from "@/systems/automation";
import { AutomationListFooter } from "./automations-catalog-parts";
import {
  AutomationsCatalogBanner,
  AutomationsCatalogToolbar,
  AutomationsCatalogSuggestions,
  AutomationsFirstRunActions,
} from "./automations-catalog-sections";

export function AutomationsCatalogLocation({ search }: { search: AutomationsRouteSearch }) {
  const locale = useLocale();
  const page = useAutomationsPage(search);
  const firstRun = page.firstRun;
  const unavailable = page.unavailableMessage !== null;

  useTopbarSlot({
    glyph: <Zap />,
    count: page.total ?? "—",
    actions: (
      <Button
        data-testid="automations-create"
        onClick={() => page.create()}
        size="sm"
        type="button"
        variant="secondary"
      >
        <Plus aria-hidden="true" data-icon="inline-start" />
        {m.shell_apps_new_automation({}, { locale })}
      </Button>
    ),
    // Search, filters and the view toggle are static controls: they stay while the list loads, so
    // the topbar does not grow when the rows arrive. Counts read "—" until both lists answer.
    toolbar: page.loadError || firstRun ? undefined : <AutomationsCatalogToolbar page={page} />,
  });

  const controls: AutomationItemControls = {
    detailSearch: automationDetailSearchFrom(search),
    unavailable,
    isRunPending: page.isRunPending,
    isTogglePending: page.isTogglePending,
    onToggleEnabled: page.toggleEnabled,
    onRunNow: page.runNow,
    onEdit: page.edit,
    onInspect: page.inspect,
    onDelete: page.setDeleteTarget,
  };

  return (
    <>
      <ListingPage
        banner={<AutomationsCatalogBanner page={page} />}
        data-testid="automations-shell"
      >
        {page.items.length > 0 && page.suggestionsSource ? (
          <AutomationsCatalogSuggestions page={page} />
        ) : null}
        <AutomationCatalogShell
          firstRunActions={<AutomationsFirstRunActions />}
          hasActiveFilters={page.hasActiveFilters}
          isLoading={page.isLoading}
          itemCount={page.items.length}
          loadError={
            page.loadError ? { message: page.loadError.message, onRetry: page.retry } : null
          }
          onClearFilters={page.clearFilters}
          pagination={{
            hasNextPage: page.canLoadMore,
            isFetchingNextPage: page.isFetchingMore,
            onLoadMore: page.loadMore,
          }}
          profileScope={page.profileScope}
          unfilteredEmptyPanel={<AutomationsCatalogSuggestions page={page} />}
          view={page.view}
        >
          {page.items.map(view =>
            page.view === "cards" ? (
              <AutomationCard controls={controls} key={`${view.kind}:${view.id}`} view={view} />
            ) : (
              <AutomationRow controls={controls} key={`${view.kind}:${view.id}`} view={view} />
            )
          )}
        </AutomationCatalogShell>
        {page.items.length > 0 ? (
          <AutomationListFooter
            enabledCount={page.enabledCount}
            loadedCount={page.loadedCount}
            nextRunAt={page.nextRunAt}
            total={page.total}
          />
        ) : null}
      </ListingPage>

      <AutomationDeleteAction
        consequence={m.shell_apps_past_runs_stay({}, { locale })}
        hideTrigger
        isPending={page.deletePending}
        name={page.deleteTarget?.name ?? ""}
        onConfirm={page.confirmDelete}
        onOpenChange={open => {
          if (!open) page.setDeleteTarget(null);
        }}
        open={page.deleteTarget !== null}
      />
      {page.inspectEntity ? (
        <AutomationInspectSheet
          entity={page.inspectEntity}
          key={`inspect:${page.inspectEntity.id}`}
          onOpenChange={page.setInspectOpen}
          open={page.inspectOpen}
        />
      ) : null}
      <AutomationEditorDialog {...page.editorDialogProps} />
    </>
  );
}
