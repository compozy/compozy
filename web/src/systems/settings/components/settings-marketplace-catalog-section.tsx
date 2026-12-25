import * as m from "@compozy/i18n/messages/settings_forms";
import { useLocale } from "@compozy/i18n/react";
import { Input } from "@compozy/ui";

import type { SettingsMarketplaceCatalogConfig } from "./marketplace-catalog-draft";
import { SettingRow } from "./setting-row";
import { SettingsGroup } from "./settings-group";

export interface SettingsMarketplaceCatalogSectionProps {
  draft: SettingsMarketplaceCatalogConfig;
  onChange: (next: SettingsMarketplaceCatalogConfig) => void;
}

const TEST_ID = "settings-page-marketplace-catalog";

function catalogHelp(key: keyof SettingsMarketplaceCatalogConfig, explanation?: string) {
  return (
    <span className="flex min-w-0 flex-col gap-1">
      {explanation}
      <code className="font-mono text-mono-id wrap-anywhere text-muted-foreground">
        marketplace.catalog.{key}
      </code>
    </span>
  );
}

/**
 * The CompozyOS catalog feed: where it is read from, how often, and how long a read may take. These
 * are the `marketplace.catalog.*` keys, surfaced on the page that owns the catalog.
 */
export function SettingsMarketplaceCatalogSection({
  draft,
  onChange,
}: SettingsMarketplaceCatalogSectionProps) {
  const locale = useLocale();

  return (
    <SettingsGroup data-testid={TEST_ID} title={m.settings_forms_compozyos_catalog({}, { locale })}>
      <SettingRow
        data-testid={`${TEST_ID}-base-url`}
        error={
          draft.base_url.trim() === ""
            ? m.settings_forms_enter_the_feed_url({}, { locale })
            : undefined
        }
        description={m.settings_forms_compozyos_loads_the_extension_list_from_this_url(
          {},
          { locale }
        )}
        help={catalogHelp("base_url")}
        label={m.settings_forms_feed_url({}, { locale })}
        control={
          <Input
            className="w-72 font-mono"
            data-testid={`${TEST_ID}-base-url-input`}
            onChange={event => onChange({ ...draft, base_url: event.target.value })}
            placeholder="https://raw.githubusercontent.com/compozy/compozy/main/catalog"
            spellCheck={false}
            value={draft.base_url}
          />
        }
      />
      <SettingRow
        data-testid={`${TEST_ID}-ttl`}
        error={
          draft.ttl.trim() === "" ? m.settings_forms_enter_a_duration({}, { locale }) : undefined
        }
        description={m.settings_forms_refreshes_the_catalog_and_its_marketplaces({}, { locale })}
        help={catalogHelp("ttl")}
        label={m.settings_forms_refresh_every({}, { locale })}
        control={
          <Input
            className="w-32 font-mono"
            data-testid={`${TEST_ID}-ttl-input`}
            onChange={event => onChange({ ...draft, ttl: event.target.value })}
            placeholder="1h"
            spellCheck={false}
            value={draft.ttl}
          />
        }
      />
      <SettingRow
        data-testid={`${TEST_ID}-timeout`}
        description={m.settings_forms_if_a_source_takes_longer_than_this_compozyos({}, { locale })}
        error={
          draft.timeout.trim() === ""
            ? m.settings_forms_enter_a_duration({}, { locale })
            : undefined
        }
        help={catalogHelp(
          "timeout",
          m.settings_forms_enter_a_duration_such_as_30s_for_30({}, { locale })
        )}
        label={m.settings_forms_timeout({}, { locale })}
        control={
          <Input
            className="w-32 font-mono"
            data-testid={`${TEST_ID}-timeout-input`}
            onChange={event => onChange({ ...draft, timeout: event.target.value })}
            placeholder="30s"
            spellCheck={false}
            value={draft.timeout}
          />
        }
      />
    </SettingsGroup>
  );
}
