import * as m from "@compozy/i18n/messages/settings_forms";
import { useLocale } from "@compozy/i18n/react";
import { AlertCircle } from "@compozy/ui/icons";

import { Button, ConfirmDialog, Pill, SkeletonRegion } from "@compozy/ui";

import { useMarketplaceSources } from "@/systems/marketplace";

import { MarketplaceSourceRow, MarketplaceSourceRowSkeletons } from "./marketplace-source-row";
import { SettingsGroup } from "./settings-group";
import { useMarketplaceSourceActions } from "./use-marketplace-source-actions";

const TEST_ID = "settings-page-marketplace-sources";

export interface SettingsMarketplaceSourcesSectionProps {
  /** Opens the shared Add plugin marketplace dialog (the page owns it). */
  onAdd: () => void;
}

/**
 * Plugin marketplaces in the daemon's authoritative order: the CompozyOS catalog first and always
 * on, presets with a switch, custom sources with a `custom` pill and Remove inside the fold. The
 * group title carries the surface's stability label for this release.
 */
export function SettingsMarketplaceSourcesSection({
  onAdd,
}: SettingsMarketplaceSourcesSectionProps) {
  const locale = useLocale();

  const query = useMarketplaceSources();
  const actions = useMarketplaceSourceActions();
  const sources = query.data?.sources ?? [];

  return (
    <SettingsGroup
      action={
        <Button
          data-testid={`${TEST_ID}-add`}
          onClick={onAdd}
          size="sm"
          type="button"
          variant="secondary"
        >
          {m.settings_forms_add_plugin_marketplace({}, { locale })}
        </Button>
      }
      data-testid={TEST_ID}
      description={m.settings_forms_marketplaces_you_turn_on_list_their_plugins_in({}, { locale })}
      title={
        <span className="inline-flex items-center gap-2">
          {m.settings_forms_plugin_marketplaces({}, { locale })}
          <Pill data-testid={`${TEST_ID}-experimental`} form="hollow" size="xs">
            {m.settings_forms_experimental({}, { locale })}
          </Pill>
        </span>
      }
    >
      {query.isPending ? (
        <SkeletonRegion
          className="flex min-w-0 flex-col"
          data-testid={`${TEST_ID}-loading`}
          label={m.settings_forms_loading_plugin_marketplaces({}, { locale })}
        >
          <MarketplaceSourceRowSkeletons />
        </SkeletonRegion>
      ) : query.isError ? (
        <div
          className="flex min-h-11 flex-wrap items-center gap-2 px-3 py-2 text-form-hint text-destructive"
          data-testid={`${TEST_ID}-error`}
          role="alert"
        >
          <AlertCircle aria-hidden="true" className="size-3.5 shrink-0" />
          <span className="min-w-0 flex-1 wrap-anywhere">{query.error.message}</span>
          <Button onClick={() => void query.refetch()} size="sm" type="button" variant="ghost">
            {m.settings_forms_retry({}, { locale })}
          </Button>
        </div>
      ) : (
        <div className="flex min-w-0 flex-col" data-testid={`${TEST_ID}-list`}>
          {sources.map(source => (
            <MarketplaceSourceRow
              key={source.name}
              onRefresh={() => actions.refresh(source.name)}
              onRemove={source.kind === "custom" ? () => actions.askRemove(source.name) : undefined}
              onToggle={
                source.kind === "feed" ? undefined : enabled => actions.toggle(source.name, enabled)
              }
              pending={actions.isPending(source.name)}
              source={source}
            />
          ))}
        </div>
      )}
      <ConfirmDialog
        cancelLabel={m.settings_forms_cancel({}, { locale })}
        confirmButtonProps={{ "data-testid": `${TEST_ID}-remove-confirm` }}
        confirmLabel={m.settings_forms_remove({}, { locale })}
        contentProps={{ "data-testid": `${TEST_ID}-remove-dialog` }}
        description={m.settings_forms_its_section_leaves_the_marketplace_extensions_you_installed(
          {},
          { locale }
        )}
        error={actions.removeError}
        isPending={actions.isRemoving}
        onConfirm={actions.confirmRemove}
        onOpenChange={open => {
          if (!open) actions.cancelRemove();
        }}
        open={actions.removing !== null}
        title={
          actions.removing
            ? m.settings_forms_remove_removing({ removing: actions.removing }, { locale })
            : m.settings_forms_remove_marketplace({}, { locale })
        }
        tone="destructive"
      />
    </SettingsGroup>
  );
}
