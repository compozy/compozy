import * as m from "@compozy/i18n/messages/settings_providers";
import { useLocale } from "@compozy/i18n/react";

import { Switch } from "@compozy/ui";

import {
  useSettingsProviderAdapters,
  useUpdateSettingsProviderAdapters,
} from "../hooks/use-settings-provider-adapters";
import { SettingRow } from "./setting-row";
import { SettingsGroup } from "./settings-group";

/** The switch for automatic adapter updates. It saves at once and reverts when the save fails. */
export function ProviderAdaptersGroup() {
  const locale = useLocale();
  const section = useSettingsProviderAdapters();
  const mutation = useUpdateSettingsProviderAdapters();
  const saved = section.data?.config.auto_update;
  const label = m.settings_providers_adapter_auto_update({}, { locale });
  return (
    <SettingsGroup title={m.settings_providers_adapter_group({}, { locale })}>
      <SettingRow
        control={
          <Switch
            aria-busy={mutation.isPending || undefined}
            aria-label={label}
            checked={mutation.isPending ? mutation.variables : (saved ?? true)}
            data-testid="settings-provider-adapters-auto-update"
            disabled={saved === undefined || mutation.isPending}
            onCheckedChange={autoUpdate => mutation.mutate(autoUpdate)}
          />
        }
        data-testid="settings-provider-adapters-auto-update-row"
        description={m.settings_providers_adapter_auto_update_description({}, { locale })}
        error={(mutation.error ?? section.error)?.message}
        label={label}
      />
    </SettingsGroup>
  );
}
