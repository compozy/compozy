import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_providers";
import { useLocale } from "@compozy/i18n/react";
import { AlertCircle } from "@compozy/ui/icons";

import { Button, Empty, NativeSelect, NativeSelectOption, Switch } from "@compozy/ui";

import {
  PROVIDER_USAGE_INTERVAL_OPTIONS,
  PROVIDER_USAGE_KEYCHAIN_PROVIDERS,
  providerUsageIntervalValue,
  providerUsageKeychainAccess,
  providerUsageProviderEnabled,
  withProviderUsageKeychainAccess,
  withProviderUsageProviderEnabled,
  type ProviderUsageSettingsConfig,
} from "../lib/provider-usage-settings";
import type { ProviderUsageSettingsProvider } from "../hooks/use-settings-provider-usage-page";
import { ProviderLogo } from "./provider-logo";
import { SettingRow } from "./setting-row";
import { SettingsGroup } from "./settings-group";

interface DraftProps {
  draft: ProviderUsageSettingsConfig;
  onChange: (next: ProviderUsageSettingsConfig) => void;
  disabled?: boolean;
}

function intervalOptions(current: string, locale: Locale) {
  const options = PROVIDER_USAGE_INTERVAL_OPTIONS.map(({ value, label }) => ({
    value,
    label: label({}, { locale }),
  }));
  return options.some(option => option.value === current)
    ? options
    : [...options, { value: current, label: current }];
}

/** Master switch and background cadence. */
export function ProviderUsageCollectionSection({ draft, onChange, disabled }: DraftProps) {
  const locale = useLocale();

  const interval = providerUsageIntervalValue(draft.refresh_interval);
  return (
    <SettingsGroup title={m.settings_providers_collection({}, { locale })}>
      <SettingRow
        data-testid="settings-provider-usage-enabled-row"
        label={m.settings_providers_show_provider_usage({}, { locale })}
        description={m.settings_providers_off_hides_the_topbar_meter_and_stops_contacting(
          {},
          { locale }
        )}
        control={
          <Switch
            aria-label={m.settings_providers_show_provider_usage({}, { locale })}
            checked={draft.enabled}
            data-testid="settings-provider-usage-enabled"
            disabled={disabled}
            onCheckedChange={enabled => onChange({ ...draft, enabled })}
          />
        }
      />
      {draft.enabled ? (
        <SettingRow
          data-testid="settings-provider-usage-interval-row"
          label={m.settings_providers_refresh_in_the_background({}, { locale })}
          description={m.settings_providers_opening_the_usage_popover_also_checks_for_stale(
            {},
            { locale }
          )}
          help={m.settings_providers_select_refresh_in_the_popover_to_request_an({}, { locale })}
          helpLabel={m.settings_providers_about_background_refresh({}, { locale })}
          control={
            <NativeSelect
              aria-label={m.settings_providers_refresh_in_the_background({}, { locale })}
              data-testid="settings-provider-usage-interval"
              disabled={disabled}
              onChange={event => onChange({ ...draft, refresh_interval: event.target.value })}
              size="sm"
              value={interval}
            >
              {intervalOptions(interval, locale).map(option => (
                <NativeSelectOption key={option.value} value={option.value}>
                  {option.label}
                </NativeSelectOption>
              ))}
            </NativeSelect>
          }
        />
      ) : null}
    </SettingsGroup>
  );
}

/**
 * One switch per configured provider that has a usage collector. Stays
 * editable while collection is off so providers can be chosen before it starts.
 * A failed provider list is reported here, so the rest of the page stays usable.
 */
export function ProviderUsageProvidersSection({
  draft,
  onChange,
  disabled,
  providers,
  error,
  onRetry,
}: DraftProps & {
  providers: readonly ProviderUsageSettingsProvider[];
  error?: Error | null;
  onRetry?: () => void;
}) {
  const locale = useLocale();

  if (providers.length === 0 && !error) return null;
  return (
    <SettingsGroup
      title={m.settings_providers_providers({}, { locale })}
      data-testid="settings-provider-usage-providers"
    >
      {error ? (
        <Empty
          action={
            onRetry ? (
              <Button onClick={onRetry} size="sm" type="button" variant="secondary">
                {m.settings_providers_try_again({}, { locale })}
              </Button>
            ) : undefined
          }
          cause={error.message}
          data-testid="settings-provider-usage-providers-error"
          description={m.settings_providers_check_that_compozyos_is_running_then_try_again(
            {},
            { locale }
          )}
          framed
          icon={AlertCircle}
          title={m.settings_providers_couldnt_load_providers({}, { locale })}
          titleAs="h3"
        />
      ) : null}
      {providers.map(provider => (
        <SettingRow
          key={provider.id}
          data-testid={`settings-provider-usage-provider-${provider.id}-row`}
          label={
            <span className="flex items-center gap-2">
              <ProviderLogo aria-hidden="true" provider={provider.logo} />
              {provider.name}
            </span>
          }
          control={
            provider.disabled ? (
              // The stored opt-in stays as it is; it applies again once the provider is back on.
              <span
                className="text-small-body text-muted-foreground"
                data-testid={`settings-provider-usage-provider-${provider.id}-disabled`}
              >
                {m.settings_providers_provider_disabled({}, { locale })}
              </span>
            ) : (
              <Switch
                aria-label={m.settings_providers_collect_name_usage(
                  { name: provider.name },
                  { locale }
                )}
                checked={providerUsageProviderEnabled(draft, provider.id)}
                data-testid={`settings-provider-usage-provider-${provider.id}`}
                disabled={disabled}
                onCheckedChange={enabled =>
                  onChange(withProviderUsageProviderEnabled(draft, provider.id, enabled))
                }
              />
            )
          }
        />
      ))}
    </SettingsGroup>
  );
}

const KEYCHAIN_PROVIDER_COPY = (
  locale: Locale
): Record<string, { label: string; description: string }> => ({
  claude: {
    get label() {
      return m.settings_providers_claude_keychain_access({}, { locale });
    },
    get description() {
      return m.settings_providers_reads_claude_codes_login_from_your_keychain_only({}, { locale });
    },
  },
  agy: {
    get label() {
      return m.settings_providers_antigravity_credential_access({}, { locale });
    },
    get description() {
      return m.settings_providers_reads_the_antigravity_cli_login_from_the_system({}, { locale });
    },
  },
});

/**
 * Consent to read a stored CLI login. Claude uses the macOS Keychain.
 * Show saved consent on any host so the operator can withdraw it.
 */
export function ProviderUsageKeychainSection({
  draft,
  onChange,
  disabled,
  keychainSupported,
}: DraftProps & { keychainSupported: boolean }) {
  const locale = useLocale();

  if (!draft.enabled) return null;
  const rows = PROVIDER_USAGE_KEYCHAIN_PROVIDERS.filter(
    id => id === "agy" || keychainSupported || providerUsageKeychainAccess(draft, id)
  );
  if (rows.length === 0) return null;
  return (
    <SettingsGroup
      title={m.settings_providers_privacy({}, { locale })}
      data-testid="settings-provider-usage-privacy"
    >
      {rows.map(id => {
        const copy = KEYCHAIN_PROVIDER_COPY(locale)[id] ?? {
          label: m.settings_providers_id_keychain_access({ id }, { locale }),
          description: "",
        };
        return (
          <SettingRow
            data-testid={`settings-provider-usage-keychain-${id}-row`}
            description={copy.description}
            key={id}
            label={copy.label}
            control={
              <Switch
                aria-label={copy.label}
                checked={providerUsageKeychainAccess(draft, id)}
                data-testid={`settings-provider-usage-keychain-${id}`}
                disabled={disabled}
                onCheckedChange={checked =>
                  onChange(withProviderUsageKeychainAccess(draft, id, checked))
                }
              />
            }
          />
        );
      })}
    </SettingsGroup>
  );
}
