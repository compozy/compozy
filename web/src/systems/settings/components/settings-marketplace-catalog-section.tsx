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
  return (
    <SettingsGroup data-testid={TEST_ID} title="CompozyOS catalog">
      <SettingRow
        data-testid={`${TEST_ID}-base-url`}
        error={draft.base_url.trim() === "" ? "Enter the feed URL." : undefined}
        description="CompozyOS loads the extension list from this URL."
        help={catalogHelp("base_url")}
        label="Feed URL"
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
        error={draft.ttl.trim() === "" ? "Enter a duration." : undefined}
        description="Refreshes the catalog and its marketplaces."
        help={catalogHelp("ttl")}
        label="Refresh every"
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
        description="If a source takes longer than this, CompozyOS keeps the last list it loaded."
        error={draft.timeout.trim() === "" ? "Enter a duration." : undefined}
        help={catalogHelp("timeout", "Enter a duration, such as 30s for 30 seconds.")}
        label="Timeout"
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
